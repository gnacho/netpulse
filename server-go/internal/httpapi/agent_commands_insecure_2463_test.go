package httpapi_test

import (
	"strings"
	"testing"
	"time"
)

// #2463: el recuento de upgrade-all no tenía case para "insecure_transport",
// así que una unidad rechazada por hablar HTTP no entraba en ningún contador y
// el resumen salía "upgrade enviado a 0 de N agentes" sin decir por qué. Todos
// los demás desenlaces (en cola, externos, reinstalados, fallos) sí tenían su
// cláusula en el mensaje.

func TestUpgradeAllCuentaYExplicaElRechazoPorHTTP(t *testing.T) {
	// allowInsecure=false: el default de producción. El servidor de test habla
	// HTTP, así que el agente conectado queda en transporte inseguro.
	ts := makeUpgradeTestServerWithOptions(t, false)

	if _, err := ts.db.Exec(
		`INSERT INTO routers (id, name, host, type, is_gateway, created_at) VALUES (?,?,?,?,?,?)`,
		"patio", "patio", "10.0.0.9", "openwrt", 0, time.Now().UnixMilli(),
	); err != nil {
		t.Fatalf("insert patio: %v", err)
	}
	st, tok := createUpgradeToken(t, ts, "patio")
	if st != 201 {
		t.Fatalf("create: %d", st)
	}
	upgradeIngest(t, ts, tok, upgradePayloadFor("patio", "0.0.9"))
	cancel, done := openStream(t, ts, "patio", tok)
	defer func() { cancel(); <-done }()

	res := doReq(t, "POST", ts.URL+"/api/agents/upgrade-all", ts.cookie, "")
	if res.StatusCode != 200 {
		t.Fatalf("upgrade-all: got %d", res.StatusCode)
	}
	body := readJSON(t, res)

	agents, ok := body["agents"].([]any)
	if !ok || len(agents) != 1 {
		t.Fatalf("se esperaba una unidad en la respuesta: %v", body["agents"])
	}
	if got := agents[0].(map[string]any)["status"].(string); got != "insecure_transport" {
		t.Fatalf("status = %q, want \"insecure_transport\": el agente está conectado, el comando se rechaza por el transporte", got)
	}
	if got := body["sent"].(float64); got != 0 {
		t.Errorf("sent = %v, want 0: un rechazo no es un envío", got)
	}

	msg, _ := body["message"].(string)
	if !strings.Contains(msg, "HTTP") {
		t.Fatalf("message = %q: el resumen tiene que decir que el rechazo fue por seguir en HTTP, o el operador ve un 0 de 1 sin explicación", msg)
	}
}

func TestUpgradeAllNoInventaRechazosCuandoElComandoSale(t *testing.T) {
	// Control: con el opt-in puesto, la misma flota envía y el resumen NO
	// puede hablar de rechazos. Sin esto, una cláusula incondicional pasaría
	// el test de arriba sin arreglar nada.
	ts := makeUpgradeTestServer(t)

	if _, err := ts.db.Exec(
		`INSERT INTO routers (id, name, host, type, is_gateway, created_at) VALUES (?,?,?,?,?,?)`,
		"patio", "patio", "10.0.0.9", "openwrt", 0, time.Now().UnixMilli(),
	); err != nil {
		t.Fatalf("insert patio: %v", err)
	}
	st, tok := createUpgradeToken(t, ts, "patio")
	if st != 201 {
		t.Fatalf("create: %d", st)
	}
	upgradeIngest(t, ts, tok, upgradePayloadFor("patio", "0.0.9"))
	cancel, done := openStream(t, ts, "patio", tok)
	defer func() { cancel(); <-done }()

	res := doReq(t, "POST", ts.URL+"/api/agents/upgrade-all", ts.cookie, "")
	if res.StatusCode != 200 {
		t.Fatalf("upgrade-all: got %d", res.StatusCode)
	}
	body := readJSON(t, res)
	if got := agentsStatusOf(t, body, "patio"); got != "sent" {
		t.Fatalf("status = %q, want \"sent\" con el opt-in puesto", got)
	}
	if msg, _ := body["message"].(string); strings.Contains(msg, "HTTP") {
		t.Errorf("message = %q: sin rechazos el resumen no puede mencionarlos", msg)
	}
}

func agentsStatusOf(t *testing.T, body map[string]any, slug string) string {
	t.Helper()
	for _, a := range body["agents"].([]any) {
		m := a.(map[string]any)
		if m["slug"].(string) == slug {
			return m["status"].(string)
		}
	}
	t.Fatalf("la unidad %q no está en la respuesta", slug)
	return ""
}

func TestBackupRechazadoPorHTTPDaSuPropioCodigo(t *testing.T) {
	// El frontend distingue los dos 409 por este código exacto, así que el
	// contrato merece una aserción propia: ya existía para "not_connected"
	// (TestBackupNoConectado409) y para el upgrade inseguro
	// (TestUpgradeRejectsHTTPTransportWithoutOptIn), pero no para el backup
	// rechazado por transporte, que es la mitad que el botón de copia leía mal.
	ts := makeUpgradeTestServerWithOptions(t, false)
	st, tok := createUpgradeToken(t, ts, "patio")
	if st != 201 || tok == "" {
		t.Fatalf("create: %d", st)
	}
	cancel, done := openStream(t, ts, "patio", tok)
	defer func() { cancel(); <-done }()

	status, body := postBackup(t, ts, "patio", ts.cookie)
	if status != 409 || body["error"] != "insecure_agent_transport" {
		t.Fatalf("backup sobre HTTP: got %d %v, want 409 insecure_agent_transport", status, body)
	}
}
