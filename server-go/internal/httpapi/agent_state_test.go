// agent_state_test.go - estado por agente expuesto en GET /api/agents (#2267):
// el alta graba el enrolamiento (pending), un 401 lo marca rechazado y un push
// válido lo deja online.
package httpapi_test

import "testing"

func agentBySlug(t *testing.T, body map[string]any, slug string) map[string]any {
	t.Helper()
	agents, _ := body["agents"].([]any)
	for _, a := range agents {
		m, _ := a.(map[string]any)
		if m["slug"] == slug {
			return m
		}
	}
	t.Fatalf("agente %q no aparece en la lista: %v", slug, body)
	return nil
}

func TestAgentsList(t *testing.T) {
	ts := makeAgentTestServer(t)
	_, token, _ := createAgentToken(t, ts, "patio")

	// Enrolado pero sin push: pending, con stateSince = enrolamiento.
	res := get(t, ts.URL, "/api/agents", ts.cookie)
	patio := agentBySlug(t, readJSON(t, res), "patio")
	if patio["state"] != "pending" {
		t.Fatalf("estado tras el alta: %v", patio)
	}
	if s, ok := patio["stateSince"].(float64); !ok || s <= 0 {
		t.Fatalf("stateSince tras el alta: %v", patio["stateSince"])
	}

	// Un push con token inválido (sin push válido previo) lo marca rechazado.
	res3 := ingest(t, ts, "wrong-token", "10.0.3.2", validPayload())
	res3.Body.Close()
	if res3.StatusCode != 401 {
		t.Fatalf("push con token inválido: %d", res3.StatusCode)
	}
	patio = agentBySlug(t, readJSON(t, get(t, ts.URL, "/api/agents", ts.cookie)), "patio")
	if patio["state"] != "rejected" {
		t.Fatalf("estado tras rechazo: %v", patio)
	}

	// El primer push válido limpia el rechazo y lo deja online.
	res2 := ingest(t, ts, token, "10.0.3.1", validPayload())
	res2.Body.Close()
	patio = agentBySlug(t, readJSON(t, get(t, ts.URL, "/api/agents", ts.cookie)), "patio")
	if patio["state"] != "online" {
		t.Fatalf("estado tras push válido: %v", patio)
	}
}
