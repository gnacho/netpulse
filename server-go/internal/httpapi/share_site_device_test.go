package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/channelplan"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/configbackup"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/enroll"
	"github.com/gnacho/netpulse/server-go/internal/httpapi"
	"github.com/gnacho/netpulse/server-go/internal/orchestr"
	"github.com/gnacho/netpulse/server-go/internal/sharelink"
	"github.com/gnacho/netpulse/server-go/internal/sse"
)

// scopedShareAdapter sustituye las unidades y dispositivos del adapter demo
// para probar los alcances site y device (#2266).
type scopedShareAdapter struct {
	adapters.Snapshotter
	routers []adapters.Router
	devices []adapters.Device
}

func (a *scopedShareAdapter) GetRouters(context.Context) []adapters.Router { return a.routers }
func (a *scopedShareAdapter) GetDevices(context.Context) []adapters.Device { return a.devices }

func makeSiteDeviceShareServer(t *testing.T) *testServer {
	t.Helper()
	dataDir := t.TempDir()
	cfg, err := config.Load(map[string]string{
		"AUTH_USER": "admin", "AUTH_PASS": "test123456",
		"DEMO_MODE": "0", "DATA_DIR": dataDir, "NODE_ENV": "test",
	}, dataDir)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	d, err := db.Open(dataDir)
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	secret, err := auth.EnsureSessionSecret(d, cfg)
	if err != nil {
		t.Fatalf("secret: %v", err)
	}
	if err := auth.EnsureUsers(d, cfg); err != nil {
		t.Fatalf("users: %v", err)
	}
	if err := apitoken.EnsureSchema(d); err != nil {
		t.Fatalf("api_tokens schema: %v", err)
	}
	if err := sharelink.EnsureSchema(d); err != nil {
		t.Fatalf("share schema: %v", err)
	}
	if err := enroll.EnsureSchema(d); err != nil {
		t.Fatalf("enroll schema: %v", err)
	}
	configBackup, err := configbackup.NewStore(d)
	if err != nil {
		t.Fatalf("backup store: %v", err)
	}
	base := adapters.NewDemo()
	adapter := &scopedShareAdapter{
		Snapshotter: base,
		routers: []adapters.Router{
			{ID: "gwA", Name: "GW A", Site: "casa"},
			{ID: "apA", Name: "AP A", Site: "casa"},
			{ID: "gwB", Name: "GW B", Site: "oficina"},
		},
		devices: []adapters.Device{
			{MAC: macaddr.MustParse("AA:BB:CC:DD:EE:01"), Name: "dev1", RouterID: "gwA", IP: "192.168.1.10"},
			{MAC: macaddr.MustParse("AA:BB:CC:DD:EE:02"), Name: "dev2", RouterID: "gwB", IP: "192.168.2.10"},
		},
	}
	handler := httpapi.NewHandler(httpapi.Deps{
		Config: cfg, DB: d, Adapter: adapter, Hub: sse.NewHub(d, cfg.MaxSSEClients, func() any { return nil }),
		Secret: secret, Started: time.Now(), TokenStore: apitoken.NewStore(d, secret),
		ShareStore: sharelink.NewStore(d, secret), EnrollStore: enroll.NewStore(d, secret),
		ConfigBackup: configBackup, Orchestr: orchestr.New(d), Agents: adapters.NewAgentRegistry(0),
		ChannelPlan: channelplan.NewStore(d.DB),
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(func() { srv.Close(); d.Close() })
	return &testServer{Server: srv, db: d, secret: secret}
}

func createShareStatus(t *testing.T, srv *testServer, body string) int {
	t.Helper()
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	req, _ := http.NewRequest("POST", srv.URL+"/api/share", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create share: %v", err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestShareSiteScope(t *testing.T) {
	srv := makeSiteDeviceShareServer(t)
	token := createScopedShare(t, srv, "site", "casa")

	res := shareReq(t, srv.URL, http.MethodGet, "/api/routers", token)
	var rr struct {
		Routers []struct {
			ID string `json:"id"`
		} `json:"routers"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rr); err != nil {
		t.Fatalf("decode routers: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || len(rr.Routers) != 2 {
		t.Fatalf("routers del sitio: status %d, %d routers (%v)", res.StatusCode, len(rr.Routers), rr)
	}
	for _, rt := range rr.Routers {
		if rt.ID != "gwA" && rt.ID != "apA" {
			t.Fatalf("router fuera del sitio: %q", rt.ID)
		}
	}

	res = shareReq(t, srv.URL, http.MethodGet, "/api/devices", token)
	var dr struct {
		Devices []struct {
			MAC      string `json:"mac"`
			RouterID string `json:"routerId"`
		} `json:"items"`
	}
	if err := json.NewDecoder(res.Body).Decode(&dr); err != nil {
		t.Fatalf("decode devices: %v", err)
	}
	res.Body.Close()
	if len(dr.Devices) != 1 || dr.Devices[0].MAC != "AA:BB:CC:DD:EE:01" {
		t.Fatalf("devices del sitio = %v, quiero solo dev1", dr.Devices)
	}

	if r := shareReq(t, srv.URL, http.MethodGet, "/api/devices?routerId=gwB", token); r.StatusCode != http.StatusForbidden {
		t.Fatalf("dispositivos de otra unidad: got %d want 403", r.StatusCode)
	} else {
		r.Body.Close()
	}
	if r := shareReq(t, srv.URL, http.MethodGet, "/api/routers/gwA", token); r.StatusCode != http.StatusForbidden {
		t.Fatalf("detalle de unidad en alcance site: got %d want 403", r.StatusCode)
	} else {
		r.Body.Close()
	}
	if r := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token); r.StatusCode != http.StatusForbidden {
		t.Fatalf("overview en alcance site: got %d want 403", r.StatusCode)
	} else {
		r.Body.Close()
	}
	if code := createShareStatus(t, srv, `{"hours":24,"scopeKind":"site","scopeId":"nope"}`); code != http.StatusBadRequest {
		t.Fatalf("sitio inexistente: got %d want 400", code)
	}
}

func TestShareDeviceScope(t *testing.T) {
	srv := makeSiteDeviceShareServer(t)
	// MAC en minusculas: el servidor la guarda canonica.
	token := createScopedShare(t, srv, "device", "aa:bb:cc:dd:ee:01")

	for _, path := range []string{"/api/devices", "/api/devices?routerId=gwB", "/api/devices?q=dev2"} {
		res := shareReq(t, srv.URL, http.MethodGet, path, token)
		var dr struct {
			Devices []struct {
				MAC string `json:"mac"`
			} `json:"items"`
		}
		_ = json.NewDecoder(res.Body).Decode(&dr)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d want 200", path, res.StatusCode)
		}
		for _, d := range dr.Devices {
			if d.MAC != "AA:BB:CC:DD:EE:01" {
				t.Fatalf("%s devolvio %q, solo puede ver su MAC", path, d.MAC)
			}
		}
	}
	res := shareReq(t, srv.URL, http.MethodGet, "/api/devices", token)
	var dr struct {
		Devices []struct {
			MAC string `json:"mac"`
		} `json:"items"`
	}
	_ = json.NewDecoder(res.Body).Decode(&dr)
	res.Body.Close()
	if len(dr.Devices) != 1 || dr.Devices[0].MAC != "AA:BB:CC:DD:EE:01" {
		t.Fatalf("devices sin filtros = %v, quiero solo la MAC del enlace", dr.Devices)
	}

	res = shareReq(t, srv.URL, http.MethodGet, "/api/routers", token)
	var rr struct {
		Routers []any `json:"routers"`
	}
	_ = json.NewDecoder(res.Body).Decode(&rr)
	res.Body.Close()
	if len(rr.Routers) != 0 {
		t.Fatalf("un enlace de dispositivo no debe listar routers: %v", rr.Routers)
	}
	if r := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token); r.StatusCode != http.StatusForbidden {
		t.Fatalf("overview en alcance device: got %d want 403", r.StatusCode)
	} else {
		r.Body.Close()
	}
	for _, body := range []string{
		`{"hours":24,"scopeKind":"device","scopeId":"AA:BB:CC:DD:EE:99"}`,
		`{"hours":24,"scopeKind":"device","scopeId":"no-es-mac"}`,
	} {
		if code := createShareStatus(t, srv, body); code != http.StatusBadRequest {
			t.Fatalf("device invalido (%s): got %d want 400", fmt.Sprint(body), code)
		}
	}
}
