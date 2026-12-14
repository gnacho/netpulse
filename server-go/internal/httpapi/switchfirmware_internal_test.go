// switchfirmware_internal_test.go — flujo de flasheo completo (#2354) contra
// un switch falso. Interno porque necesita apuntar switchFwBase a un puerto
// efímero: en producción la consola siempre está en http://<host>:80.
package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/switchfw"
)

type fakeSwitchConsole struct {
	version atomic.Value
	uploads atomic.Int32
	pwdOK   atomic.Value // bool: si el login debe aceptar
}

func newFakeSwitchConsole(t *testing.T, version string) (*fakeSwitchConsole, *httptest.Server) {
	t.Helper()
	fs := &fakeSwitchConsole{}
	fs.version.Store(version)
	fs.pwdOK.Store(true)
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, r *http.Request) bool {
		if c, err := r.Cookie("session"); err != nil || c.Value != "ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if !fs.pwdOK.Load().(bool) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok"})
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/information.json", func(w http.ResponseWriter, r *http.Request) {
		if !ok(w, r) {
			return
		}
		_, _ = io.WriteString(w, `{"sw_ver":"`+fs.version.Load().(string)+`"}`)
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if !ok(w, r) {
			return
		}
		if err := r.ParseMultipartForm(1 << 21); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f, _, err := r.FormFile("uploadedfile")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		data, _ := io.ReadAll(f)
		fs.uploads.Add(1)
		if _, err := switchfw.Inspect(data); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "NO: checksum failed, not applied\n")
			return
		}
		if v := switchfw.ExtractVersion(data); v != "" {
			fs.version.Store(v)
		}
		_, _ = io.WriteString(w, "OK: checksum verified, rebooting\n")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return fs, srv
}

// switchFlashServer: server mínimo, solo con el manager de flasheo.
func switchFlashServer(t *testing.T) *server {
	t.Helper()
	return &server{switchFw: newSwitchFwManager("1234")}
}

// staticImage devuelve una imagen válida con la versión pedida.
func staticImage(t *testing.T, version string) []byte {
	t.Helper()
	img := make([]byte, 512)
	copy(img[100:], version)
	for i := 0; i < 90; i++ {
		img[i] = byte(i * 5)
	}
	step := func(crc uint16, b byte) uint16 {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
		return crc
	}
	base := switchfw.CRC16(img[:510])
	for x := 0; x < 256; x++ {
		c1 := step(base, byte(x))
		for y := 0; y < 256; y++ {
			if step(c1, byte(y)) == 0xb001 {
				img[510], img[511] = byte(x), byte(y)
				return img
			}
		}
	}
	t.Fatal("no se pudo construir la imagen")
	return nil
}

func TestRunSwitchFlashHappyPath(t *testing.T) {
	old := switchFwBase
	t.Cleanup(func() { switchFwBase = old })

	fs, hw := newFakeSwitchConsole(t, "v0.1.0-6177fc6")
	switchFwBase = func(string) string { return hw.URL }

	s := switchFlashServer(t)
	img := staticImage(t, "v0.1.0-8b49d69")
	info, err := switchfw.Inspect(img)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	finish, err := s.switchFw.claim("switch-ms108gs", "v0.1.0-6177fc6", "v0.1.0-8b49d69.bin")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if st := s.switchFw.state("switch-ms108gs"); st.Status != "uploading" {
		t.Fatalf("estado inicial = %q", st.Status)
	}

	s.runSwitchFlash("switch-ms108gs", "192.168.1.5", "v0.1.0-8b49d69.bin", info, img, finish)

	st := s.switchFw.state("switch-ms108gs")
	if st.Status != "done" {
		t.Fatalf("estado = %q (error %q)", st.Status, st.Error)
	}
	if st.Version != "v0.1.0-8b49d69" {
		t.Errorf("version = %q", st.Version)
	}
	if st.From != "v0.1.0-6177fc6" {
		t.Errorf("from = %q", st.From)
	}
	if fs.uploads.Load() != 1 {
		t.Errorf("uploads = %d", fs.uploads.Load())
	}
	if st.FinishedAt == 0 {
		t.Error("finishedAt sin rellenar")
	}
}

func TestRunSwitchFlashLoginFailure(t *testing.T) {
	old := switchFwBase
	t.Cleanup(func() { switchFwBase = old })

	fs, hw := newFakeSwitchConsole(t, "v0.1.0-6177fc6")
	fs.pwdOK.Store(false)
	switchFwBase = func(string) string { return hw.URL }

	s := switchFlashServer(t)
	finish, err := s.switchFw.claim("sw", "", "x.bin")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	s.runSwitchFlash("sw", "192.168.1.5", "x.bin", switchfw.Info{}, staticImage(t, "v0.1.0-8b49d69"), finish)

	st := s.switchFw.state("sw")
	if st.Status != "failed" {
		t.Fatalf("estado = %q, esperaba failed", st.Status)
	}
	if fs.uploads.Load() != 0 {
		t.Errorf("uploads = %d, esperaba 0", fs.uploads.Load())
	}
}

func TestSwitchFwClaimRejectsConcurrentFlash(t *testing.T) {
	s := switchFlashServer(t)
	if _, err := s.switchFw.claim("sw", "", "a.bin"); err != nil {
		t.Fatalf("primer claim: %v", err)
	}
	if _, err := s.switchFw.claim("sw", "", "b.bin"); err == nil {
		t.Fatal("segundo claim concurrente aceptado")
	}
}

func TestRtlConsolePauseBlocksPoll(t *testing.T) {
	c := newRtlConsoleCache("1234", 300)
	c.pause("sw")
	c.mu.Lock()
	paused := c.paused["sw"]
	c.mu.Unlock()
	if !paused {
		t.Fatal("pause no marcó el slug")
	}
	c.resume("sw")
	c.mu.Lock()
	_, still := c.paused["sw"]
	c.mu.Unlock()
	if still {
		t.Fatal("resume no limpió el slug")
	}
}
