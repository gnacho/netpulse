// Package sse — hub Server-Sent Events para /api/stream (paridad src/sse.js).
//   - X-Accel-Buffering: no + Cache-Control: no-cache (sobrescribe no-store).
//   - NUNCA Content-Encoding manual.
//   - Primer evento `snapshot` inmediato; heartbeat `:hb` cada 30 s.
//   - MAX_SSE_CLIENTS → 503 {error:'too_many_clients'}.
//   - Sesión o token API revocados o caducados (detectado en broadcast) → evento `bye` y cierre.
//   - Formato de evento: `event: <nombre>\ndata: <JSON>\n\n`.
package sse

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// Heartbeat = 30 s (HEARTBEAT_MS de sse.js:16).
const Heartbeat = 30 * time.Second

// idleDeadline is the write deadline left on a stream between writes. FORK:
// under HTTP/2 a write deadline that passes resets the stream even when no
// write is pending, so the 10 s deadline a write needs cannot be left in
// place: every stream served over HTTPS died 10 s after its last event. Two
// missed heartbeats and a margin still end a stream nobody reads.
const idleDeadline = 3 * Heartbeat

type client struct {
	id        int
	sessionID string
	w         http.ResponseWriter
	flusher   http.Flusher
	wmu       sync.Mutex
	done      chan struct{}
	once      sync.Once
	// FORK: finished is set, under wmu, before HandleStream returns. After
	// that the ResponseWriter is dead - writing to it panics inside
	// net/http and takes the whole server down - yet a Broadcast that
	// listed this client just before it left can still reach write.
	finished bool
	// tokenValid is set instead of sessionID when the client uses an API token.
	tokenValid func() bool
}

// errFinished is returned for a write to a client whose request is over.
var errFinished = errors.New("sse: client gone")

// finish marks the client's request as over; see client.finished.
func (c *client) finish() {
	c.wmu.Lock()
	c.finished = true
	c.wmu.Unlock()
}

func (c *client) write(payload string) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.finished {
		return errFinished
	}
	rc := http.NewResponseController(c.w)
	_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprint(c.w, payload); err != nil {
		return err
	}
	if err := rc.Flush(); err != nil {
		return err
	}
	_ = rc.SetWriteDeadline(time.Now().Add(idleDeadline))
	return nil
}

func (c *client) close() { c.once.Do(func() { close(c.done) }) }

// Hub gestiona los clientes SSE conectados.
type Hub struct {
	db          *db.DB
	maxClients  int
	getOverview func() any

	mu      sync.Mutex
	clients map[int]*client
	nextID  int
}

// NewHub crea el hub. getOverview devuelve el último overview del poller
// (o nil si aún no hay) para el snapshot inicial.
func NewHub(d *db.DB, maxClients int, getOverview func() any) *Hub {
	return &Hub{db: d, maxClients: maxClients, getOverview: getOverview, clients: map[int]*client{}, nextID: 1}
}

// Size es el número de clientes conectados.
func (h *Hub) Size() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c.id)
	h.mu.Unlock()
	c.close()
}

// authorized dice si la sesión o el token API del cliente siguen valiendo.
func (h *Hub) authorized(c *client) bool {
	if c.tokenValid != nil {
		return c.tokenValid()
	}
	return auth.GetSession(h.db, c.sessionID) != nil
}

// Broadcast envía `event` con `data` (JSON) a todos los clientes. Si la
// sesión o el token API de un cliente ya no existe/expiró → evento `bye` y cierre (la
// comprobación solo ocurre durante un broadcast, como en Node).
//
// Cada escritura corre en su propia goroutine: el broadcast se lanza desde
// el tick del poller y un cliente lento (ventana TCP llena) no debe
// bloquear la entrega a los demás ni el ciclo de sondeo (issue #200).
func (h *Hub) Broadcast(event string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	payload := fmt.Sprintf("event: %s\ndata: %s\n\n", event, raw)

	h.mu.Lock()
	list := make([]*client, 0, len(h.clients))
	for _, c := range h.clients {
		list = append(list, c)
	}
	h.mu.Unlock()

	for _, c := range list {
		go func(c *client) {
			if !h.authorized(c) {
				_ = c.write("event: bye\ndata: {}\n\n")
				h.remove(c)
				return
			}
			if err := c.write(payload); err != nil {
				h.remove(c)
			}
		}(c)
	}
}

// NotifyShutdown envía el evento `shutdown` a todos los clientes.
func (h *Hub) NotifyShutdown() {
	h.mu.Lock()
	list := make([]*client, 0, len(h.clients))
	for _, c := range h.clients {
		list = append(list, c)
	}
	h.mu.Unlock()
	for _, c := range list {
		_ = c.write("event: shutdown\ndata: {}\n\n")
	}
}

// HandleStream sirve GET /api/stream (requiere sesión o token API: RequireAuth antes).
func (h *Hub) HandleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		auth.WriteError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	sessionID := auth.SessionIDFromContext(r.Context())
	tokenValid := auth.APITokenValidFromContext(r.Context())

	h.mu.Lock()
	if len(h.clients) >= h.maxClients {
		h.mu.Unlock()
		auth.WriteError(w, http.StatusServiceUnavailable, "too_many_clients")
		return
	}
	c := &client{id: h.nextID, sessionID: sessionID, tokenValid: tokenValid, w: w, flusher: flusher, done: make(chan struct{})}
	h.nextID++
	h.clients[c.id] = c
	h.mu.Unlock()
	defer h.remove(c)
	defer c.finish() // FORK: runs first, before the handler returns

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Cache-Control", "no-cache") // sobrescribe el no-store
	// Deliberadamente SIN Content-Encoding (ver sse.js:3-6).
	w.WriteHeader(http.StatusOK)

	// Primer snapshot inmediato al conectar
	if h.getOverview != nil {
		if ov := h.getOverview(); ov != nil {
			if raw, err := json.Marshal(ov); err == nil {
				if err := c.write(fmt.Sprintf("event: snapshot\ndata: %s\n\n", raw)); err != nil {
					return
				}
			}
		}
	}

	heartbeat := time.NewTicker(Heartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-c.done:
			return
		case <-heartbeat.C:
			if err := c.write(":hb\n\n"); err != nil {
				return
			}
		}
	}
}
