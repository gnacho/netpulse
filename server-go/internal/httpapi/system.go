// system.go — GET /api/system/info (SPEC-65 D65-6): datos REALES del
// proceso/servidor (nunca hardcodeados), autenticado (cualquier usuario).
// Las lecturas de /proc y /etc tienen fallback amable ("" / 0) si no son
// legibles (p.ej. contenedor sin /proc completo); los parseadores son
// funciones puras para testearlas con fixtures.
package httpapi

import (
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// systemInfo es la respuesta de GET /api/system/info.
type systemInfo struct {
	Version    string `json:"version"`    // versión de la app (const Version, la de update.go)
	GoVersion  string `json:"goVersion"`  // runtime.Version()
	OS         string `json:"os"`         // runtime.GOOS
	Arch       string `json:"arch"`       // runtime.GOARCH
	Distro     string `json:"distro"`     // /etc/os-release PRETTY_NAME ("" si no legible)
	Kernel     string `json:"kernel"`     // /proc/sys/kernel/osrelease ("" si no legible)
	CPUModel   string `json:"cpuModel"`   // /proc/cpuinfo "model name" (o "Model" en ARM)
	CPUCores   int    `json:"cpuCores"`   // runtime.NumCPU()
	MemTotalMb int64  `json:"memTotalMb"` // /proc/meminfo MemTotal → MiB
	UptimeS    int64  `json:"uptimeS"`    // uptime del PROCESO netpulse, segundos
	Demo       bool   `json:"demo"`       // DEMO_MODE activo
	// Colector sidecar (#2419). Solo presentes cuando hay uno configurado.
	// Un colector sin vía de actualización se quedaba en el build con el que
	// nació y nada lo decía: el auditado llevaba cuatro meses de retraso.
	// Sin omitempty a propósito: este endpoint tiene un contrato de forma
	// exacta (system_api_test.go), y campos que aparecen y desaparecen según
	// haya colector o no lo convertirían en dos formas distintas.
	CollectorPresent   bool   `json:"collectorPresent"`   // hay colector configurado y su BD se puede leer
	CollectorVersion   string `json:"collectorVersion"`   // "" = lo hay pero no dice su versión (build anterior a #2419)
	CollectorStartedAt int64  `json:"collectorStartedAt"` // epoch s del arranque del colector (0 si se desconoce)
	CollectorStale     bool   `json:"collectorStale"`     // su versión es anterior a la del servidor, o no la dice
}

// collectorStale compara la versión del colector con la del servidor. Pura
// para poder probarla: es la regla que decide si se enseña un aviso.
//
// Los dos formatos no coinciden de serie, y por eso no vale un ==: el servidor
// reporta "v2.59.0" y el colector "2.59.0+9ad87d0c" (el sufijo lo pone
// -X main.Version al compilar). Se normaliza quitando la "v" y el metadato
// tras el "+", y se comparan los tres números.
//
// Vacío cuenta como desactualizado: un colector que no dice su versión es,
// por construcción, anterior al cambio que la publica.
func collectorStale(serverVersion, collectorVersion string) bool {
	if strings.TrimSpace(collectorVersion) == "" {
		return true
	}
	srv, okS := parseSemver(serverVersion)
	col, okC := parseSemver(collectorVersion)
	if !okS || !okC {
		// Sin poder comparar como números, cualquier diferencia es sospechosa,
		// pero una igualdad literal no lo es.
		return normalizeVersion(serverVersion) != normalizeVersion(collectorVersion)
	}
	for i := range srv {
		if col[i] != srv[i] {
			return col[i] < srv[i]
		}
	}
	return false
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "+-"); i >= 0 {
		v = v[:i]
	}
	return v
}

func parseSemver(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(normalizeVersion(v), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// parseOsReleasePretty extrae PRETTY_NAME de un contenido de os-release
// ("" si ausente). Tolera comillas y espacios.
func parseOsReleasePretty(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "PRETTY_NAME=") {
			continue
		}
		v := strings.TrimPrefix(line, "PRETTY_NAME=")
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"`)
		return v
	}
	return ""
}

// parseCPUModel devuelve la primera entrada "model name" (x86) o "Model"
// (ARM/DeviceTree) de un contenido de /proc/cpuinfo ("" si ninguna).
func parseCPUModel(content string) string {
	for _, line := range strings.Split(content, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "model name", "Model":
			return strings.TrimSpace(val)
		}
	}
	return ""
}

// parseMemTotalMB convierte MemTotal (kB) de un contenido de /proc/meminfo a
// MiB (0 si ausente o inválido).
func parseMemTotalMB(content string) int64 {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return kb / 1024
	}
	return 0
}

// readFileOrEmpty lee un fichero de texto del sistema ("" si no legible).
func readFileOrEmpty(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// handleSystemInfo: 200 con los datos del proceso/servidor (sesión).
func (s *server) handleSystemInfo(w http.ResponseWriter, _ *http.Request) {
	started := s.started
	if started.IsZero() {
		started = time.Now() // tests sin Started: uptime ~0 en vez de negativo
	}
	// La versión del colector sale de su propia BD, que el servidor ya lee:
	// no se abre ningún canal nuevo y funciona aunque su /healthz escuche en
	// el loopback de otra máquina (#2419).
	var colVersion string
	var colStarted int64
	colPresent := s.collectorReader != nil
	if colPresent {
		if info, err := s.collectorReader.Info(); err == nil {
			colVersion, colStarted = info.Version, info.StartedAt
		}
	}
	writeJSON(w, http.StatusOK, systemInfo{
		Version:    Version,
		GoVersion:  runtime.Version(),
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Distro:     parseOsReleasePretty(readFileOrEmpty("/etc/os-release")),
		Kernel:     strings.TrimSpace(readFileOrEmpty("/proc/sys/kernel/osrelease")),
		CPUModel:   parseCPUModel(readFileOrEmpty("/proc/cpuinfo")),
		CPUCores:   runtime.NumCPU(),
		MemTotalMb: parseMemTotalMB(readFileOrEmpty("/proc/meminfo")),
		UptimeS:    int64(time.Since(started).Seconds()),
		Demo:       s.adapter.Mode() == "demo",

		CollectorPresent:   colPresent,
		CollectorVersion:   colVersion,
		CollectorStartedAt: colStarted,
		CollectorStale:     colPresent && collectorStale(Version, colVersion),
	})
}
