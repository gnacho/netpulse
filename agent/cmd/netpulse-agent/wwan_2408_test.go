package main

// #2408: the doctor line a CPE owner reads before any of this reaches a chart.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// modemsReales parses the reporter's own captures, the same files the probe
// tests use, so the doctor line is built from a real device rather than from a
// struct written to make the assertion pass.
func modemsReales(t *testing.T, status, cells string) []probe.Modem {
	t.Helper()
	base := filepath.Join("..", "..", "probe", "testdata")
	st, err := os.ReadFile(filepath.Join(base, status))
	if err != nil {
		t.Fatal(err)
	}
	ce, err := os.ReadFile(filepath.Join(base, cells))
	if err != nil {
		t.Fatal(err)
	}
	mods := probe.ParseWwandStatus(string(st))
	if len(mods) != 1 {
		t.Fatalf("%d modems", len(mods))
	}
	probe.ApplyModemCells(&mods[0], string(ce))
	return mods
}

func TestWwanDetailNsa(t *testing.T) {
	detail, ok := wwanDetail(modemsReales(t, "wwand-status-nsa.json", "wwand-cells-nsa.json"))
	if !ok {
		t.Error("a modem with a serving cell must not read as a failure")
	}
	for _, want := range []string{
		"wwmodem_auto",
		"5G-NSA",
		"on WINDTRE",
		// Both cells: in NSA the LTE anchor is half the link.
		"nr=b78/-89dBm",
		"lte=b3/-80dBm",
		// Four carriers, 70 MHz aggregated.
		"ca=4x70MHz",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("missing %q in %q", want, detail)
		}
	}
	if strings.Contains(detail, "detached") || strings.Contains(detail, "THROTTLED") {
		t.Errorf("this capture is attached and not throttled: %q", detail)
	}
}

func TestWwanDetailLteSinNr(t *testing.T) {
	detail, ok := wwanDetail(modemsReales(t, "wwand-status-lte.json", "wwand-cells-lte.json"))
	if !ok {
		t.Error("LTE only is a working modem")
	}
	if strings.Contains(detail, "nr=") {
		t.Errorf("no 5G cell in this capture: %q", detail)
	}
	if !strings.Contains(detail, "lte=b7/-95dBm") {
		t.Errorf("LTE cell: %q", detail)
	}
}

// A modem that answers with no serving cell is the shape of an antenna problem,
// and also of a parser reading the wrong keys. Either way the owner should not
// read it as a clean bill of health.
func TestWwanDetailSinCeldaEsFallo(t *testing.T) {
	mods := modemsReales(t, "wwand-status-nsa.json", "wwand-cells-nsa.json")
	mods[0].Serving = nil
	mods[0].Carriers = nil
	detail, ok := wwanDetail(mods)
	if ok {
		t.Errorf("reported healthy with no cell: %q", detail)
	}
}

func TestWwanDetailAvisaDeThrottleYSinSesion(t *testing.T) {
	mods := modemsReales(t, "wwand-status-nsa.json", "wwand-cells-nsa.json")
	mods[0].ThermalMitigated = true
	mods[0].Attached = false
	detail, _ := wwanDetail(mods)
	// A throttled modem is the explanation for a slow link that the signal
	// numbers do not show, so it has to be on the line.
	if !strings.Contains(detail, "THROTTLED") || !strings.Contains(detail, "detached") {
		t.Errorf("detail: %q", detail)
	}
}

// --json has to carry the parsed section, which is what makes a pasted capture
// comparable against the raw ubus output.
func TestDoctorJSONLlevaLosModems(t *testing.T) {
	res := doctorResult{Modems: modemsReales(t, "wwand-status-nsa.json", "wwand-cells-nsa.json")}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Modems []probe.Modem `json:"modems"`
	}
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Modems) != 1 || back.Modems[0].Serving == nil || back.Modems[0].Serving.Nr == nil {
		t.Fatalf("round trip lost the modem: %s", b)
	}
	// And it must not carry subscriber identity, in a report people paste into
	// public issues.
	for _, forbidden := range []string{"imei", "imsi", "iccid", "msisdn"} {
		if strings.Contains(strings.ToLower(string(b)), forbidden) {
			t.Errorf("the report mentions %q", forbidden)
		}
	}
}

// An equipment without wwand: every unit in every installation today. It is not
// a failure and it must not print an empty modem list.
func TestWwanSinModemsNoEsFallo(t *testing.T) {
	res := doctorResult{Modems: probe.ParseWwandStatus("")}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "modems") {
		t.Errorf("empty section serialised: %s", b)
	}
}
