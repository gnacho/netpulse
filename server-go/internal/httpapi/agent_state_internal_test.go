// agent_state_internal_test.go - máquina de estados por agente (#2267):
// función pura agentState, tabla con los seis estados, bordes de los 15 min
// y prioridad del rechazo sobre el pulso.
package httpapi

import "testing"

func i64p(v int64) *int64 { return &v }

func TestAgentState(t *testing.T) {
	now := int64(1_700_000_000)
	recent := now - 10
	under15 := now - agentStateFreshWindow + 1
	at15 := now - agentStateFreshWindow
	over15 := now - agentStateFreshWindow - 1
	enrolledRecent := now - 60
	enrolledOld := now - agentStateFreshWindow - 1
	rejectedAfter := now - 5
	rejectedBefore := now - 30

	cases := []struct {
		name       string
		lastSeen   *int64
		rejectedAt *int64
		enrolledAt *int64
		fresh      bool
		connected  bool
		wantState  string
		wantSince  int64
	}{
		{
			name:       "rejected posterior a lastSeen",
			lastSeen:   i64p(over15),
			rejectedAt: i64p(rejectedAfter),
			wantState:  agentStateRejected,
			wantSince:  rejectedAfter,
		},
		{
			name:       "rejected sin lastSeen",
			rejectedAt: i64p(rejectedAfter),
			wantState:  agentStateRejected,
			wantSince:  rejectedAfter,
		},
		{
			name:       "rejected anterior a lastSeen no cuenta",
			lastSeen:   i64p(recent),
			rejectedAt: i64p(rejectedBefore),
			wantState:  agentStateReconnecting,
			wantSince:  recent,
		},
		{
			name:       "rejected gana a fresh",
			lastSeen:   i64p(over15),
			rejectedAt: i64p(rejectedAfter),
			fresh:      true,
			wantState:  agentStateRejected,
			wantSince:  rejectedAfter,
		},
		{
			name:      "online por fresh",
			lastSeen:  i64p(recent),
			fresh:     true,
			wantState: agentStateOnline,
			wantSince: recent,
		},
		{
			name:      "online por conectado con lastSeen",
			lastSeen:  i64p(recent),
			connected: true,
			wantState: agentStateOnline,
			wantSince: recent,
		},
		{
			name:      "online por conectado sin lastSeen",
			connected: true,
			wantState: agentStateOnline,
			wantSince: 0,
		},
		{
			name:      "reconnecting bajo 15 min",
			lastSeen:  i64p(under15),
			wantState: agentStateReconnecting,
			wantSince: under15,
		},
		{
			name:      "stale a 15 min exactos",
			lastSeen:  i64p(at15),
			wantState: agentStateStale,
			wantSince: at15,
		},
		{
			name:      "stale sobre 15 min",
			lastSeen:  i64p(over15),
			wantState: agentStateStale,
			wantSince: over15,
		},
		{
			name:       "pending enrolado hace poco",
			enrolledAt: i64p(enrolledRecent),
			wantState:  agentStatePending,
			wantSince:  enrolledRecent,
		},
		{
			name:      "never_seen sin enrolledAt",
			wantState: agentStateNeverSeen,
			wantSince: 0,
		},
		{
			name:       "never_seen enrolado hace 15 min",
			enrolledAt: i64p(enrolledOld),
			wantState:  agentStateNeverSeen,
			wantSince:  0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			state, since := agentState(c.lastSeen, c.rejectedAt, c.enrolledAt, c.fresh, c.connected, now)
			if state != c.wantState || since != c.wantSince {
				t.Fatalf("agentState = (%q, %d), want (%q, %d)", state, since, c.wantState, c.wantSince)
			}
		})
	}
}
