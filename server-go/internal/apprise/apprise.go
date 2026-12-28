// Package apprise delivers NetPulse alerts through a saved Apprise configuration.
package apprise

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

const (
	EnabledKey    = "apprise.enabled"
	UrgentOnlyKey = "apprise.urgent_only"
	urlKey        = "apprise.url"
	tagKey        = "apprise.tag"

	sendTimeout = 10 * time.Second
	maxRetries  = 3
)

type kvStore interface {
	Get(key string) (string, bool)
	Set(key, value string) error
}

// Config is a complete settings snapshot. The entire endpoint is a credential.
type Config struct {
	URL        string `json:"-"`
	Tag        string `json:"tag"`
	Enabled    bool   `json:"enabled"`
	UrgentOnly bool   `json:"urgentOnly"`
}

func LoadConfig(kv kvStore) Config {
	endpoint, _ := kv.Get(urlKey)
	tag, _ := kv.Get(tagKey)
	enabled, _ := kv.Get(EnabledKey)
	urgent, _ := kv.Get(UrgentOnlyKey)
	return Config{URL: endpoint, Tag: tag, Enabled: enabled == "true", UrgentOnly: urgent != "false"}
}

var (
	configID   = regexp.MustCompile(`^[\pL\pN_-]{1,128}$`)
	errInvalid = errors.New("expected an HTTP(S) /notify/<key> endpoint without credentials, query, or fragment")
)

func validEndpoint(raw string) bool {
	if len(raw) > 4096 || strings.ContainsAny(raw, "?#\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return false
	}
	p := strings.TrimSuffix(u.Path, "/")
	if path.Clean(p) != p || strings.Contains(u.Path, "\\") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return false
	}
	dir, key := path.Split(p)
	return strings.HasSuffix(dir, "/notify/") && configID.MatchString(key)
}

// SaveConfig validates before replacing settings. The HTTP handler merges
// partial updates, so an empty URL here means the credential should be removed.
func SaveConfig(kv kvStore, cfg Config) error {
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Tag = strings.TrimSpace(cfg.Tag)
	if (cfg.URL != "" && !validEndpoint(cfg.URL)) || (cfg.Enabled && cfg.URL == "") {
		return errInvalid
	}
	if len(cfg.Tag) > 512 || strings.ContainsAny(cfg.Tag, "\r\n\x00") {
		return errors.New("invalid Apprise tag")
	}
	for _, setting := range [...]struct{ key, value string }{
		{urlKey, cfg.URL}, {tagKey, cfg.Tag}, {UrgentOnlyKey, strconv.FormatBool(cfg.UrgentOnly)}, {EnabledKey, strconv.FormatBool(cfg.Enabled)},
	} {
		if err := kv.Set(setting.key, setting.value); err != nil {
			// Storage errors may include the attempted value.
			return errors.New("could not save Apprise settings")
		}
	}
	return nil
}

type message struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Type   string `json:"type"`
	Tag    string `json:"tag,omitempty"`
	Format string `json:"format"`
}

func clip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	n := limit - len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func alertMessage(ev alerts.AlertEvent) message {
	title := strings.TrimSpace(ev.Title)
	if title == "" {
		title = "NetPulse"
	}
	body := strings.TrimSpace(ev.Description)
	if body == "" {
		body = title
	}
	body = clip(body, 4096)
	if ev.RouterID != "" {
		body += "\n" + clip(ev.RouterID, 256)
	}
	kind := "info"
	switch ev.Severity {
	case "critical":
		kind = "failure"
	case "warn":
		kind = "warning"
	case "ok":
		kind = "success"
	}
	return message{Title: clip(title, 256), Body: body, Type: kind, Format: "text"}
}

// Notifier owns one bounded queue. Notification policy and translation run
// upstream; only the rendered strings cross the async boundary.
type Notifier struct {
	kv     kvStore
	queue  chan message
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func NewNotifier(kv kvStore) *Notifier {
	ctx, cancel := context.WithCancel(context.Background())
	n := &Notifier{kv: kv, queue: make(chan message, 64), ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go n.worker()
	return n
}

func (n *Notifier) Notify(ev alerts.AlertEvent) {
	select {
	case n.queue <- alertMessage(ev):
	case <-n.ctx.Done():
	default:
		slog.Warn("apprise: queue full, dropping alert")
	}
}

func (n *Notifier) Close() {
	n.cancel()
	<-n.done
}

func (n *Notifier) worker() {
	defer close(n.done)
	for {
		select {
		case <-n.ctx.Done():
			return
		case m := <-n.queue:
			cfg := LoadConfig(n.kv)
			if !cfg.Enabled || cfg.URL == "" {
				continue
			}
			if err := deliver(n.ctx, n.kv, cfg, m, maxRetries); err != nil && n.ctx.Err() == nil {
				slog.Warn("apprise: send failed", "error", err)
			}
		}
	}
}

var client = &http.Client{
	Timeout: sendTimeout,
	// Even a GET redirect can disclose the secret via Referer. Never follow.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func deliver(ctx context.Context, kv kvStore, cfg Config, m message, retries int) error {
	if !validEndpoint(cfg.URL) {
		return errInvalid
	}
	m.Tag = cfg.Tag
	payload, err := json.Marshal(m)
	if err != nil {
		return errors.New("could not encode Apprise notification")
	}
	for attempt := 0; ; attempt++ {
		delay, err := post(ctx, cfg.URL, payload, (2*time.Second)<<attempt)
		if err == nil || delay == 0 || attempt >= retries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		// During backoff an admin can disable the channel or change the
		// recipients. Don't send a pending alert to stale or new recipients.
		current := LoadConfig(kv)
		if !current.Enabled || current.URL != cfg.URL || current.Tag != cfg.Tag {
			return errors.New("Apprise settings changed during retry")
		}
	}
}

// Only retry definite pre-delivery failures. Apprise may already have sent to
// some destinations on HTTP 424, upstream 5xx, a reset, or a response timeout.
func post(ctx context.Context, endpoint string, payload []byte, backoff time.Duration) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, errInvalid
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		// Never wrap the transport error: url.Error contains the full key.
		if errors.Is(err, syscall.ECONNREFUSED) {
			return backoff, errors.New("Apprise connection refused")
		}
		return 0, errors.New("Apprise request failed; delivery unknown")
	}
	defer resp.Body.Close()
	// Apprise documents 200 for successful notification. Do not use response
	// bodies, reason phrases, or Location in errors: all can contain secrets.
	if resp.StatusCode == http.StatusOK {
		return 0, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		backoff = retryDelay(resp.Header.Get("Retry-After"), backoff)
	} else {
		backoff = 0
	}
	return backoff, fmt.Errorf("Apprise returned HTTP %d", resp.StatusCode)
}

// Respect Retry-After without stalling the queue indefinitely. If the server
// asks us to wait longer than one minute, don't retry this notification.
func retryDelay(header string, backoff time.Duration) time.Duration {
	const maxWait = time.Minute
	var delay time.Duration
	if seconds, err := strconv.ParseUint(header, 10, 64); err == nil {
		if seconds > uint64(maxWait/time.Second) {
			return 0
		}
		delay = time.Duration(seconds) * time.Second
	} else if date, err := http.ParseTime(header); err == nil {
		delay = time.Until(date)
	}
	if delay > maxWait {
		return 0
	}
	return max(delay, backoff)
}

// SendTest sends one request synchronously using the saved, enabled channel.
func SendTest(kv kvStore) error {
	cfg := LoadConfig(kv)
	if !cfg.Enabled {
		return errors.New("the Apprise channel is disabled")
	}
	return deliver(context.Background(), kv, cfg, message{
		Title: "NetPulse", Body: "Test notification from NetPulse.", Type: "info", Format: "text",
	}, 0)
}
