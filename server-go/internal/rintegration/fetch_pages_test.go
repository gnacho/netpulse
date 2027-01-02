package rintegration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// #2668: all vendors share a repository. One whose last release is older than
// the 30 newest of the others could not be installed or updated.
func TestResolveLatestFindsAVendorBeyondTheFirst30Releases(t *testing.T) {
	v := Vendor{ID: "quiet", Repo: "o/r", TagPrefix: "quiet/v", Binary: "quiet"}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var all []map[string]any
	for i := range 40 {
		all = append(all, map[string]any{"tag_name": fmt.Sprintf("busy/v0.0.%d", 40-i)})
	}
	asset := v.AssetName("0.1.2", "amd64")
	all = append(all, map[string]any{"tag_name": "quiet/v0.1.2", "assets": []map[string]any{
		{"name": asset, "browser_download_url": srv.URL + "/a"},
		{"name": asset + ".sha256", "browser_download_url": srv.URL + "/sum"},
	}})
	mux.HandleFunc("/repos/o/r/releases", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.URL.Query().Get("per_page"))
		if err != nil {
			n = 30 // GitHub's default
		}
		_ = json.NewEncoder(w).Encode(all[:min(n, len(all))])
	})
	mux.HandleFunc("/sum", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%064d", 0)
	})
	f := &Fetcher{Client: srv.Client(), APIBase: srv.URL}
	res, err := f.ResolveLatest(v, "amd64")
	if err != nil || res.Version != "0.1.2" {
		t.Fatalf("ResolveLatest = %+v, %v", res, err)
	}
}
