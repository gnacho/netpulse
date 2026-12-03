//go:build linux || darwin

package db

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// vacuumRSSChildEnv marca el subproceso que mide la RSS del VACUUM.
const vacuumRSSChildEnv = "NETPULSE_TEST_VACUUM_RSS_CHILD"

// maxRSSKB es el pico de RSS del proceso en KB (Linux da KB, macOS bytes).
func maxRSSKB(t *testing.T) int64 {
	t.Helper()
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		t.Fatalf("getrusage: %v", err)
	}
	if runtime.GOOS == "darwin" {
		return ru.Maxrss / 1024
	}
	return ru.Maxrss
}

// TestNightlyJobVacuumKeepsCopyOutOfRAM: con la configuración por defecto
// (temp_store=MEMORY) el VACUUM nocturno no puede subir la RSS en lo que
// ocupa la BD. Con la copia en RAM el pico crece unos 40 MB con estos
// datos; con la copia en un temporal en disco no crece. El pico de RSS es
// de todo el proceso, así que la medida corre en un subproceso limpio
// (este mismo binario de test con vacuumRSSChildEnv).
func TestNightlyJobVacuumKeepsCopyOutOfRAM(t *testing.T) {
	if os.Getenv(vacuumRSSChildEnv) == "1" {
		vacuumRSSChild(t)
		return
	}
	if testing.Short() {
		t.Skip("subproceso con ~80 MB de BD")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestNightlyJobVacuumKeepsCopyOutOfRAM$", "-test.v")
	cmd.Env = append(os.Environ(), vacuumRSSChildEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subproceso: %v\n%s", err, out)
	}
	var growth, live int64
	if _, err := fmt.Sscanf(lineWith(string(out), "vacuum-rss"), "vacuum-rss growth_kb=%d live_kb=%d", &growth, &live); err != nil {
		t.Fatalf("salida del subproceso sin medida: %v\n%s", err, out)
	}
	t.Logf("pico de RSS +%d KB con %d KB vivos", growth, live)
	if growth > live/2 {
		t.Fatalf("el VACUUM subió el pico de RSS %d KB con %d KB vivos: la copia fue a RAM", growth, live)
	}
}

// vacuumRSSChild llena una BD con ~40 MB vivos y ~40 MB libres, corre el
// job nocturno y escribe cuánto subió el pico de RSS.
func vacuumRSSChild(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	const rows = 20000
	fillFreelist(t, d, rows)
	before := maxRSSKB(t)

	d.NightlyJob()

	if n := freelistCount(t, d); n != 0 {
		t.Fatalf("freelist tras NightlyJob = %d, esperaba 0 (VACUUM)", n)
	}
	fmt.Printf("vacuum-rss growth_kb=%d live_kb=%d\n", maxRSSKB(t)-before, int64(rows/2*4))
}

// lineWith devuelve la primera línea de s que empieza por prefix.
func lineWith(s, prefix string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}
