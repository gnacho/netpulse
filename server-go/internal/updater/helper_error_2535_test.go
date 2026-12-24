package updater

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// #2535: el motivo que deja el helper root llega al historial.
func TestHistoryHelperError(t *testing.T) {
	cases := []struct {
		name, content, version string
		age                    time.Duration // antigüedad del fichero
		status, errStr         string        // cómo quedó la fila
		wantStatus, wantErr    string
	}{
		{"rollback tras confirmarse", "stable_healthcheck_failed\n", "2.0.0", 0, "success", "restarted_by_update", "failed", "stable_healthcheck_failed"},
		{"rollback sin confirmar", "stable_healthcheck_failed\n", "2.0.0", 0, "failed", "interrupted_by_restart", "failed", "stable_healthcheck_failed"},
		{"de un intento anterior", "stable_healthcheck_failed\n", "2.0.0", time.Hour, "failed", "stable_download_failed", "failed", "stable_download_failed"},
		{"la versión nueva corre", "stable_healthcheck_failed\n", "9.9.9", 0, "success", "restarted_by_update", "success", "restarted_by_update"},
		{"contenido que no es un código", "<b>x</b>\n", "2.0.0", 0, "failed", "interrupted_by_restart", "failed", "interrupted_by_restart"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dbh, dir := openDB(t), t.TempDir()
			u := New(t.TempDir(), "owner/netpulse", "", c.version, dbh).WithDataDir(dir)
			u.mode = "stable"
			to := "v9.9.9"
			id := u.recordStart("2.0.0", &to, "admin")
			u.finishHistory(id, c.status, c.errStr, time.Second)
			path := filepath.Join(dir, stableErrorName)
			if err := os.WriteFile(path, []byte(c.content), 0o644); err != nil {
				t.Fatal(err)
			}
			at := time.Now().Add(time.Second - c.age)
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
			h, err := u.History(10)
			if err != nil || len(h) != 1 || h[0].Error == nil {
				t.Fatalf("historial: %+v (%v)", h, err)
			}
			if h[0].Status != c.wantStatus || *h[0].Error != c.wantErr {
				t.Fatalf("%s/%s, esperaba %s/%s", h[0].Status, *h[0].Error, c.wantStatus, c.wantErr)
			}
		})
	}
}

// Si el helper falla antes de reiniciar, el servidor sigue vivo: el motivo se
// recoge en el momento, sin esperar a stable_restart_timeout.
func TestStableApplyReportsHelperError(t *testing.T) {
	overrideStableUnit(t, true)
	tgz, sum := fakeReleaseAsset(t, "x")
	serveStableRelease(t, "v9.9.9", stableAssetName("9.9.9", runtime.GOARCH), sum, tgz, sum)
	dir, dbh := t.TempDir(), openDB(t)
	u := New(t.TempDir(), "owner/netpulse", "", "2.0.0", dbh).WithDataDir(dir)
	t.Cleanup(u.Stop)
	u.Check(context.Background())
	if !u.Apply() {
		t.Fatal("apply debería arrancar")
	}
	waitStableMarker(t, dir)
	if err := os.WriteFile(filepath.Join(dir, stableErrorName), []byte("stable_install_failed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		h, err := ListHistory(dbh, 1)
		if err == nil && len(h) == 1 && h[0].Status == "failed" {
			if h[0].Error == nil || *h[0].Error != "stable_install_failed" {
				t.Fatalf("motivo: %+v", h[0])
			}
			return
		}
	}
	t.Fatal("el fallo del helper no llegó al historial")
}
