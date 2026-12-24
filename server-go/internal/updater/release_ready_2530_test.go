package updater

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

// #2530: una release publicada antes de subir sus binarios no se ofrece.
func TestCheckReleasePending(t *testing.T) {
	bin := stableAssetName("2.1.0", runtime.GOARCH)
	up := func(n string) string { return fmt.Sprintf(`{"name":%q,"state":"uploaded"}`, n) }
	cases := []struct {
		name, current, assets string
		ready                 bool
	}{
		{"sin ficheros", "2.0.0", "", false},
		{"sin checksums", "2.0.0", up(bin), false},
		{"sin binario", "2.0.0", up("checksums.txt"), false},
		{"subida a medias", "2.0.0", up("checksums.txt") + fmt.Sprintf(`,{"name":%q,"state":"starter"}`, bin), false},
		{"completa", "2.0.0", up("checksums.txt") + "," + up(bin), true},
		{"ya instalada", "2.1.0", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withAPI(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/releases/latest") {
					fmt.Fprintf(w, `{"tag_name":"v2.1.0","assets":[%s]}`, c.assets)
					return
				}
				fmt.Fprint(w, `{}`)
			})
			st := New(t.TempDir(), "owner/netpulse", "", c.current, nil).WithDataDir(t.TempDir()).Check(context.Background())
			if c.ready {
				if st.CheckFailed || st.UpdateAvailable != (c.current == "2.0.0") {
					t.Fatalf("esperaba un chequeo normal: %+v", st)
				}
				return
			}
			if st.UpdateAvailable || st.CheckErr != errReleasePending {
				t.Fatalf("no debe ofrecerse: %+v", st)
			}
		})
	}
}

// goreleaser publica GOARCH=arm como armv7: pedir "arm" daba 404 siempre.
func TestStableAssetName(t *testing.T) {
	for arch, want := range map[string]string{
		"amd64": "netpulse_2.61.0_linux_amd64.tar.gz",
		"arm64": "netpulse_2.61.0_linux_arm64.tar.gz",
		"arm":   "netpulse_2.61.0_linux_armv7.tar.gz",
	} {
		if got := stableAssetName("2.61.0", arch); got != want {
			t.Errorf("%s: %s, esperaba %s", arch, got, want)
		}
	}
}
