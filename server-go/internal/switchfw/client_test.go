// client_test.go — cliente HTTP de la consola del switch (#2354).
package switchfw

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSwitch imita lo justo del firmware: login con cookie, information.json y
// POST /upload con el mismo contrato de respuesta.
type fakeSwitch struct {
	version   atomic.Value // string, versión que reporta information.json
	uploads   atomic.Int32
	rejectCRC bool
}

func newFakeSwitch(t *testing.T, version string) (*fakeSwitch, *httptest.Server) {
	t.Helper()
	fs := &fakeSwitch{}
	fs.version.Store(version)
	mux := http.NewServeMux()
	authed := func(w http.ResponseWriter, r *http.Request) bool {
		if c, err := r.Cookie("session"); err != nil || c.Value != "ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("pwd") != "1234" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok"})
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/information.json", func(w http.ResponseWriter, r *http.Request) {
		if !authed(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"sw_ver":"`+fs.version.Load().(string)+`","hw_ver":"MERCUSYS MS108GS-M2","mac_address":"06:00:11:dd:24:2a"}`)
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if !authed(w, r) {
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
		if fs.rejectCRC {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "NO: checksum failed, not applied\n")
			return
		}
		if _, err := Inspect(data); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "NO: checksum failed, not applied\n")
			return
		}
		// El switch real resetea y vuelve con la versión de la imagen.
		if v := ExtractVersion(data); v != "" {
			fs.version.Store(v)
		}
		_, _ = io.WriteString(w, "OK: checksum verified, rebooting\n")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return fs, srv
}

func TestLoginAndFetchInfo(t *testing.T) {
	_, srv := newFakeSwitch(t, "v0.1.0-6177fc6")
	c := New("")
	cookie, err := c.Login(srv.URL)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if !strings.HasPrefix(cookie, "session=") {
		t.Fatalf("cookie = %q", cookie)
	}
	info, err := c.FetchInfo(srv.URL, cookie)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if info.Version != "v0.1.0-6177fc6" {
		t.Errorf("version = %q", info.Version)
	}
	if info.Model != "MERCUSYS MS108GS-M2" {
		t.Errorf("model = %q", info.Model)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	_, srv := newFakeSwitch(t, "v0.1.0-6177fc6")
	if _, err := New("malo").Login(srv.URL); err == nil {
		t.Fatal("esperaba error de login")
	}
}

func TestFetchInfoWithoutSession(t *testing.T) {
	_, srv := newFakeSwitch(t, "v0.1.0-6177fc6")
	if _, err := New("").FetchInfo(srv.URL, "session=otra"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("esperaba ErrUnauthorized, got %v", err)
	}
}

func TestUploadValidImage(t *testing.T) {
	fs, srv := newFakeSwitch(t, "v0.1.0-6177fc6")
	c := New("")
	cookie, err := c.Login(srv.URL)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	img := makeImage(t, "v0.1.0-8b49d69")
	if err := c.Upload(srv.URL, cookie, "v0.1.0-8b49d69.bin", img); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if fs.uploads.Load() != 1 {
		t.Errorf("uploads = %d", fs.uploads.Load())
	}
	got, err := c.WaitForVersion(srv.URL, "v0.1.0-8b49d69", 10*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if got != "v0.1.0-8b49d69" {
		t.Errorf("version = %q", got)
	}
}

func TestUploadRejectedBySwitch(t *testing.T) {
	fs, srv := newFakeSwitch(t, "v0.1.0-6177fc6")
	fs.rejectCRC = true
	c := New("")
	cookie, _ := c.Login(srv.URL)
	err := c.Upload(srv.URL, cookie, "x.bin", makeImage(t, "v0.1.0-8b49d69"))
	if !errors.Is(err, ErrChecksumRejected) {
		t.Fatalf("esperaba ErrChecksumRejected, got %v", err)
	}
}

func TestWaitForVersionReportsMismatch(t *testing.T) {
	_, srv := newFakeSwitch(t, "v0.1.0-6177fc6")
	c := New("")
	c.LoginTimeout = 2 * time.Second
	// El switch no cambia de versión: WaitForVersion debe devolver la observada
	// con error, no un éxito silencioso.
	got, err := c.WaitForVersion(srv.URL, "v0.1.0-8b49d69", 4*time.Second)
	if err == nil {
		t.Fatal("esperaba error por versión distinta")
	}
	if got != "v0.1.0-6177fc6" {
		t.Errorf("version observada = %q", got)
	}
}
