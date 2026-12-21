// upgrade_all_summary_2494_test.go — #2494: el resumen de upgrade-all decía lo
// mismo con la flota al día que con la única unidad del sitio fuera del envío.
// `not_connected` y `up_to_date` eran los dos desenlaces que #2463 dejó sin
// cláusula, y son justo los dos que producen un "0 de N" sin motivo.
package httpapi_test

import (
	"strings"
	"testing"
)

// upgradeAllMessage lanza upgrade-all y devuelve el resumen y los estados.
func upgradeAllMessage(t *testing.T, ts *upgradeTestServer) (string, map[string]string) {
	t.Helper()
	res := doReq(t, "POST", ts.URL+"/api/agents/upgrade-all", ts.cookie, "")
	if res.StatusCode != 200 {
		t.Fatalf("upgrade-all: got %d", res.StatusCode)
	}
	body := readJSON(t, res)
	bySlug := map[string]string{}
	for _, a := range body["agents"].([]any) {
		m := a.(map[string]any)
		bySlug[m["slug"].(string)] = m["status"].(string)
	}
	msg, _ := body["message"].(string)
	return msg, bySlug
}

// TestUpgradeAllSummaryTellsTheTwoApart — el defecto medido: dos desenlaces
// opuestos, la misma frase byte por byte.
func TestUpgradeAllSummaryTellsTheTwoApart(t *testing.T) {
	// Flota al día: un agente con la versión embebida.
	fine := makeUpgradeTestServer(t)
	st, tok := createUpgradeToken(t, fine, "aldia")
	if st != 201 {
		t.Fatalf("create aldia: %d", st)
	}
	upgradeIngest(t, fine, tok, upgradePayloadFor("aldia", "0.1.0"))
	fineMsg, fineStatus := upgradeAllMessage(t, fine)
	if fineStatus["aldia"] != "up_to_date" {
		t.Fatalf("aldia debería ser up_to_date: %v", fineStatus)
	}

	// Registrado y mudo: token creado, ningún push nunca.
	mute := makeUpgradeTestServer(t)
	if st, _ := createUpgradeToken(t, mute, "mudo"); st != 201 {
		t.Fatalf("create mudo: %d", st)
	}
	muteMsg, muteStatus := upgradeAllMessage(t, mute)
	if muteStatus["mudo"] != "not_connected" {
		t.Fatalf("mudo debería ser not_connected: %v", muteStatus)
	}

	if fineMsg == muteMsg {
		t.Fatalf("una flota al día y una unidad que nunca reportó dan el mismo resumen: %q", fineMsg)
	}
	// Lo que el operador necesita saber en cada caso, no solo que son
	// distintos: que no se quedó nada fuera, o cuántas y por qué.
	if strings.Contains(fineMsg, "0") {
		t.Fatalf("una flota sin problemas se resume con un cero: %q", fineMsg)
	}
	if !strings.Contains(muteMsg, "sin haber reportado") {
		t.Fatalf("la unidad que nunca reportó no sale en el resumen: %q", muteMsg)
	}
}

// TestUpgradeAllSummaryCountsEveryOutcome — ninguna unidad puede desaparecer
// del resumen: cada desenlace que no es un envío tiene que contarse en alguna
// cláusula, que es la regla que #2463 estableció y #2494 completa.
func TestUpgradeAllSummaryCountsEveryOutcome(t *testing.T) {
	ts := makeUpgradeTestServer(t)
	// "mudo" nunca reporta (not_connected) y "otro" reporta viejo sin SSE
	// abierto (queued): dos razones distintas para no enviar nada.
	if st, _ := createUpgradeToken(t, ts, "mudo"); st != 201 {
		t.Fatalf("create mudo")
	}
	if st, tok := createUpgradeToken(t, ts, "otro"); st != 201 {
		t.Fatalf("create otro")
	} else {
		upgradeIngest(t, ts, tok, upgradePayloadFor("otro", "0.0.9"))
	}
	msg, status := upgradeAllMessage(t, ts)
	if status["mudo"] != "not_connected" || status["otro"] != "queued" {
		t.Fatalf("estados inesperados: %v", status)
	}
	if !strings.Contains(msg, "en cola") {
		t.Fatalf("falta la cláusula de los encolados: %q", msg)
	}
	if !strings.Contains(msg, "sin haber reportado") {
		t.Fatalf("falta la cláusula de los que nunca reportaron: %q", msg)
	}
}
