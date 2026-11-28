// agent_reject_unknown_slug_2219_test.go — #2219: el ingest público escribe
// una huella de rechazo por cada 401, sin comprobar que el slug exista. Un
// slug inventado deja dos filas en kv que nada poda, y el listado de agentes
// paga un LIKE sobre esa tabla.
package httpapi_test

import "testing"

func rejectRowsFor(t *testing.T, ts *agentTestServer, slug string) int {
	t.Helper()
	var n int
	if err := ts.db.QueryRow(
		"SELECT COUNT(*) FROM kv WHERE key IN ('agent.reject_ts."+slug+"','agent.reject_reason."+slug+"')",
	).Scan(&n); err != nil {
		t.Fatalf("contar kv: %v", err)
	}
	return n
}

// Un slug sin token registrado no puede dejar rastro en kv: el endpoint solo
// pide un Bearer que acaba de fallar.
func TestIngestRejectUnknownSlugWritesNoKV(t *testing.T) {
	ts := makeAgentTestServer(t)

	res := ingest(t, ts, "deadbeef", "10.9.9.9", validPayloadFor("ghost-slug-unknown"))
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("token inválido: %d, esperaba 401", res.StatusCode)
	}
	if n := rejectRowsFor(t, ts, "ghost-slug-unknown"); n != 0 {
		t.Fatalf("un slug desconocido dejó %d filas en kv", n)
	}
}

// El badge sigue funcionando para un agente real con el token mal: la huella
// es justo lo que el operador necesita ver.
func TestIngestRejectRegisteredSlugStillWritesKV(t *testing.T) {
	ts := makeAgentTestServer(t)
	if status, token, _ := createAgentToken(t, ts, "patio"); status != 201 || token == "" {
		t.Fatalf("create: %d", status)
	}

	res := ingest(t, ts, "deadbeef", "10.9.9.10", validPayloadFor("patio"))
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("token inválido: %d, esperaba 401", res.StatusCode)
	}
	if n := rejectRowsFor(t, ts, "patio"); n == 0 {
		t.Fatal("un agente registrado con token malo debe dejar su badge")
	}
}
