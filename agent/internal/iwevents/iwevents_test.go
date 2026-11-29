package iwevents

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestListenNoPanicOnExit regression para #448: el agente no debe hacer panic
// cuando el proceso `iw event` termina y Listen vuelve de cmd.Wait.
// Antes el código hacía una aserción de tipo inválida sobre cmd.Stderr.
func TestListenNoPanicOnExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("iw no corre en Windows")
	}

	// Crear un `iw` falso que salga inmediatamente.
	tmpDir := t.TempDir()
	iwPath := filepath.Join(tmpDir, "iw")
	if err := os.WriteFile(iwPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("escribir iw falso: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Setenv("PATH", tmpDir+":"+os.Getenv("PATH"))

	done := make(chan struct{})
	go func() {
		defer close(done)
		// Si vuelve a surgir el panic de #448, esta llamada lo lanzará y
		// matará la goroutine de test en vez de propagarse al proceso.
		if err := Listen(ctx, func(Event) {}); err != nil {
			// Un error por ctx cancelado es aceptable; lo importante es no
			// panicar.
		}
	}()

	select {
	case <-done:
		// OK
	case <-time.After(3 * time.Second):
		t.Fatal("Listen no terminó a tiempo")
	}
}

// #2231: la interfaz se descartaba siempre con el formato de `iw event -t`,
// porque el resto tras el timestamp empieza por ": " y el índice 0 no pasaba
// la condición. El campo vacío dejaba el log del agente sin radio.
func TestParseLineFillsIface(t *testing.T) {
	cases := []struct {
		name      string
		line      string
		connected bool
		mac       string
		iface     string
	}{
		{
			name:      "new station",
			line:      "1726000000.123456: phy2-ap0: new station 5c:cf:7f:1c:0b:06",
			connected: true,
			mac:       "5c:cf:7f:1c:0b:06",
			iface:     "phy2-ap0",
		},
		{
			name:      "del station",
			line:      "1726000001.654321: phy3-ap0: del station 88:13:bf:68:06:3c",
			connected: false,
			mac:       "88:13:bf:68:06:3c",
			iface:     "phy3-ap0",
		},
		{
			name:      "no interface in the line",
			line:      "1726000002.000001: new station aa:bb:cc:dd:ee:ff",
			connected: true,
			mac:       "aa:bb:cc:dd:ee:ff",
			iface:     "",
		},
	}
	for _, c := range cases {
		ev, ok := parseLine(c.line)
		if !ok {
			t.Errorf("%s: line not parsed", c.name)
			continue
		}
		if ev.Connected != c.connected || ev.MAC != c.mac || ev.Iface != c.iface {
			t.Errorf("%s: got %+v, want connected=%v mac=%s iface=%q", c.name, ev, c.connected, c.mac, c.iface)
		}
	}
}
