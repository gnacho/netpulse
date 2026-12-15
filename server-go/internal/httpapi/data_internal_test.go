// data_internal_test.go — EnrichOverview (#849): el campo plan del overview
// (que pinta la topología en el enlace WAN) se rellena con la velocidad
// contratada cuando el poller lo dejó vacío ("—"), típico del modo live.
package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// TestEnrichOverviewPlanFromContract: sin plan pero con contrato → plan
// formateado "600/100 Mbps".
func TestEnrichOverviewPlanFromContract(t *testing.T) {
	db := newTestKV(t)
	if err := kvSetFloat(db, wanSpeedDownKey, 600); err != nil {
		t.Fatalf("set down: %v", err)
	}
	if err := kvSetFloat(db, wanSpeedUpKey, 100); err != nil {
		t.Fatalf("set up: %v", err)
	}
	out := &adapters.Overview{WAN: adapters.WAN{Plan: "—"}}
	EnrichOverview(db, nil, out, nil)
	if out.WAN.Plan != "600/100 Mbps" {
		t.Fatalf("plan = %q, esperado %q", out.WAN.Plan, "600/100 Mbps")
	}
	if out.WAN.ContractDownMbps == nil || *out.WAN.ContractDownMbps != 600 {
		t.Fatalf("ContractDownMbps = %v", out.WAN.ContractDownMbps)
	}
}

// TestEnrichOverviewPlanKeepsDecimals: decimales con un solo decimal.
func TestEnrichOverviewPlanKeepsDecimals(t *testing.T) {
	db := newTestKV(t)
	_ = kvSetFloat(db, wanSpeedDownKey, 94.9)
	_ = kvSetFloat(db, wanSpeedUpKey, 9.4)
	out := &adapters.Overview{WAN: adapters.WAN{Plan: "—"}}
	EnrichOverview(db, nil, out, nil)
	if out.WAN.Plan != "94.9/9.4 Mbps" {
		t.Fatalf("plan = %q, esperado %q", out.WAN.Plan, "94.9/9.4 Mbps")
	}
}

// TestEnrichOverviewPlanNotClobbered: si el poller ya trajo un plan (demo o
// futuro autodetección), no se pisa con el contrato.
func TestEnrichOverviewPlanNotClobbered(t *testing.T) {
	db := newTestKV(t)
	_ = kvSetFloat(db, wanSpeedDownKey, 600)
	_ = kvSetFloat(db, wanSpeedUpKey, 100)
	out := &adapters.Overview{WAN: adapters.WAN{Plan: "600/600 Mbps"}}
	EnrichOverview(db, nil, out, nil)
	if out.WAN.Plan != "600/600 Mbps" {
		t.Fatalf("plan = %q, no debe pisarse con el contrato", out.WAN.Plan)
	}
}

// TestEnrichOverviewPlanSinContrato: sin velocidad contratada configurada,
// el plan se queda como estaba.
func TestEnrichOverviewPlanSinContrato(t *testing.T) {
	db := newTestKV(t)
	out := &adapters.Overview{WAN: adapters.WAN{Plan: "—"}}
	EnrichOverview(db, nil, out, nil)
	if out.WAN.Plan != "—" {
		t.Fatalf("plan = %q, esperado sin cambios", out.WAN.Plan)
	}
}

// TestEnrichOverviewWanIdentity (#2371): el ISP y el tipo de conexión
// declarados por el admin se inyectan en el overview.
func TestEnrichOverviewWanIdentity(t *testing.T) {
	db := newTestKV(t)
	_ = kvSetStr(db, wanIspKey, "Digi")
	_ = kvSetStr(db, wanConnectionTypeKey, "fiber")
	out := &adapters.Overview{WAN: adapters.WAN{}}
	EnrichOverview(db, nil, out, nil)
	if out.WAN.Isp != "Digi" || out.WAN.ConnectionType != "fiber" {
		t.Fatalf("WAN = %+v, esperado Isp=Digi ConnectionType=fiber", out.WAN)
	}
}

// TestEnrichOverviewWanIdentityEmpty: sin configurar no se inventa nada y el
// ISP que trajera el adapter (p. ej. el demo) no se pisa.
func TestEnrichOverviewWanIdentityEmpty(t *testing.T) {
	db := newTestKV(t)
	out := &adapters.Overview{WAN: adapters.WAN{Isp: "Digi"}}
	EnrichOverview(db, nil, out, nil)
	if out.WAN.Isp != "Digi" || out.WAN.ConnectionType != "" {
		t.Fatalf("WAN = %+v, esperado Isp=Digi (sin pisar) y ConnectionType vacío", out.WAN)
	}
}

// TestHandleUsteerKickRejectsInvalidMAC verifica que POST /api/usteer/{mac}/kick
// valida la MAC en la frontera HTTP y devuelve 400 invalid_mac tanto en Demo
// como en Live.
func TestHandleUsteerKickRejectsInvalidMAC(t *testing.T) {
	modes := []struct {
		name    string
		adapter adapters.Snapshotter
	}{
		{"demo", adapters.NewDemo()},
		{"live", &adapters.Live{}},
	}
	cases := []struct {
		name string
		raw  string
	}{
		{"MAC vacía", ""},
		{"MAC mal formada", "no-es-mac"},
	}
	for _, m := range modes {
		s := &server{adapter: m.adapter}
		for _, tc := range cases {
			t.Run(m.name+"/"+tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPost, "/api/usteer/"+tc.raw+"/kick", nil)
				req.SetPathValue("mac", tc.raw)
				rec := httptest.NewRecorder()
				s.handleUsteerKick(rec, req)
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_mac") {
					t.Fatalf("modo=%s mac=%q: esperaba 400 invalid_mac, obtuve %d: %s", m.name, tc.raw, rec.Code, rec.Body.String())
				}
			})
		}
	}
}

// TestHandleAlertsImpostorApproveRejectsNonEthernet verifica que aprobar un
// BSSID con formato EUI-64 o Cisco con puntos se rechaza conservando el código
// HTTP 400 invalid_input.
func TestHandleAlertsImpostorApproveRejectsNonEthernet(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s := &server{adapter: adapters.NewLive(nil, d, nil, nil), db: d}

	for _, tc := range []struct {
		name  string
		bssid string
	}{
		{"EUI-64 de 8 bytes", "02:00:00:00:00:00:00:01"},
		{"Cisco con puntos", "0200.0000.0001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/alerts/impostor-approve", strings.NewReader(`{"bssid":"`+tc.bssid+`"}`))
			rec := httptest.NewRecorder()
			s.handleAlertsImpostorApprove(rec, req)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_input") {
				t.Fatalf("bssid=%q: esperaba 400 invalid_input, obtuve %d: %s", tc.bssid, rec.Code, rec.Body.String())
			}
		})
	}
}
