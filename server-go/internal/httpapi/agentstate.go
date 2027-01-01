// agentstate.go — Persistencia del registry de agentes (Fase 8.2, R8).
//
// El registry vive en RAM; sin persistir, lastSeen/versión/payload de cada
// agente se pierden al reiniciar el servidor. Aquí se vuelca el último push
// a la tabla kv (clave "agent.state.<slug>") en cada ingesta y se restaura
// al arrancar. La BD (kv) es la única fuente de verdad del estado previo;
// el siguiente push del agente la refresca igualmente (self-healing).
package httpapi

import (
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// agentStateKeyPrefix: kv agent.state.<slug> = último push serializado.
const agentStateKeyPrefix = "agent.state."

// persistedAgentState es el formato en kv: el payload + cuándo llegó.
// Host/BridgeMAC (#852) conservan la identidad de match entre reinicios
// aunque el último push persisted sea wireless-only.
type persistedAgentState struct {
	Payload   *probe.Payload `json:"payload"`
	LastSeen  int64          `json:"lastSeen"` // unix segundos
	Version   string         `json:"version"`
	Host      string         `json:"host,omitempty"`
	BridgeMAC string         `json:"bridgeMAC,omitempty"`
}

// stripPayloadSecrets drops the Wi-Fi secrets that agents older than 3.0.66
// still send (#2660). It reports whether there was anything to drop.
func stripPayloadSecrets(p *probe.Payload) bool {
	if p == nil || p.Data.Wireless == nil {
		return false
	}
	clean := probe.StripWirelessSecrets(p.Data.Wireless.UciWirelessRaw)
	if clean == p.Data.Wireless.UciWirelessRaw {
		return false
	}
	p.Data.Wireless.UciWirelessRaw = clean
	return true
}

func agentStateKey(slug string) string { return agentStateKeyPrefix + slug }

// persistAgentState vuelca el último push del slug a kv. Best-effort: si la
// escritura falla se loguea y se sigue (el agente reintentará su push).
func (s *server) persistAgentState(slug string, st *adapters.AgentState) {
	if st == nil || st.Payload == nil {
		return
	}
	raw, err := json.Marshal(persistedAgentState{
		Payload:   st.Payload,
		LastSeen:  st.LastSeen.Unix(),
		Version:   st.Version,
		Host:      st.Host,
		BridgeMAC: st.BridgeMAC.String(),
	})
	if err != nil {
		log.Printf("[netpulse] warning: could not serialize state for agent %s: %v", slug, err)
		return
	}
	_, err = s.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		agentStateKey(slug), string(raw),
	)
	if err != nil {
		log.Printf("[netpulse] warning: could not persist state for agent %s: %v", slug, err)
	}
}

// NewStateRestorer devuelve una función que restaura en el registry los
// estados persistidos de kv (agent.state.<slug>). Se invoca en el arranque
// del servidor, antes de construir el handler (no hay server todavía).
func NewStateRestorer(d *db.DB) func(*adapters.AgentRegistry) {
	return func(reg *adapters.AgentRegistry) {
		rows, err := d.Query("SELECT key, value FROM kv WHERE key LIKE '" + agentStateKeyPrefix + "%'")
		if err != nil {
			log.Printf("[netpulse] warning: could not restore agent states: %v", err)
			return
		}
		defer rows.Close()
		// States saved with Wi-Fi secrets (#2660), rewritten once the rows are
		// closed: a unit that no longer reports would keep them for good.
		cleaned := map[string]string{}
		for rows.Next() {
			var key, raw string
			if err := rows.Scan(&key, &raw); err != nil {
				continue
			}
			slug := strings.TrimPrefix(key, agentStateKeyPrefix)
			if slug == "" {
				continue
			}
			var ps persistedAgentState
			if err := json.Unmarshal([]byte(raw), &ps); err != nil || ps.Payload == nil {
				continue
			}
			// Un estado guardado antes de que el push normalizara las MAC
			// (#2134) puede traerlas en minúsculas o con guiones. Ingest no
			// normaliza, así que se hace aquí, una vez, al restaurarlo.
			normalizePayloadMACs(ps.Payload)
			if stripPayloadSecrets(ps.Payload) {
				if b, err := json.Marshal(ps); err == nil {
					cleaned[key] = string(b)
				}
			}
			bridgeMAC, _ := macaddr.ParseOrWarn(macWarn, "agentstate.bridge_mac router="+slug, ps.BridgeMAC)
			reg.Restore(slug, &adapters.AgentState{
				Payload:   ps.Payload,
				LastSeen:  time.Unix(ps.LastSeen, 0),
				Version:   ps.Version,
				Host:      ps.Host,
				BridgeMAC: bridgeMAC,
			})
		}
		rows.Close()
		for key, value := range cleaned {
			if _, err := d.Exec("UPDATE kv SET value = ? WHERE key = ?", value, key); err != nil {
				log.Printf("[netpulse] warning: could not remove the Wi-Fi secrets from %s: %v", key, err)
			}
		}
	}
}
