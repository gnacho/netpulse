// adguard.go — Cliente AdGuard Home estándar (API HTTP /control con Basic
// auth; port de src/adapters/adguard.js, SPEC §7.3). Timeout corto y errores
// controlados: si AdGuard no responde, el caller degrada y el poller sigue.
package adapters

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const adguardHTTPTimeout = 4 * time.Second

// AdGuardClient es el cliente estándar (ADGUARD_URL/USER/PASS).
type AdGuardClient struct {
	url  string // sin barra final
	auth string // "Basic …"
	hc   *http.Client
}

// NewAdGuardClient crea el cliente estándar con verificación TLS estricta.
func NewAdGuardClient(rawURL, user, pass string) *AdGuardClient {
	return NewAdGuardClientWithTLS(rawURL, user, pass, false)
}

// NewAdGuardClientWithTLS permite autofirmados solo con consentimiento explícito.
func NewAdGuardClientWithTLS(rawURL, user, pass string, insecure bool) *AdGuardClient {
	hc := &http.Client{Timeout: adguardHTTPTimeout}
	if insecure {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // Explicit user opt-in for a private AdGuard instance.
		}
		hc.Transport = transport
	}
	return &AdGuardClient{
		url:  rawURL,
		auth: "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)),
		hc:   hc,
	}
}

func (c *AdGuardClient) endpoint() (scheme, host string, port int) {
	scheme, port = "http", 80
	u, err := url.Parse(c.url)
	if err != nil {
		return scheme, "", port
	}
	if u.Scheme == "https" {
		scheme, port = "https", 443
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	return scheme, u.Hostname(), port
}

func (c *AdGuardClient) get(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.url+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Accept", "application/json")
	res, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("AdGuard %s → HTTP %d", path, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(dst)
}

// adGuardStatus: /control/status
type adGuardStatus struct {
	ProtectionEnabled bool `json:"protection_enabled"`
	Running           bool `json:"running"`
}

// adGuardStatsRaw: /control/stats (top_blocked_domains acepta los dos
// formatos: [{domain:count}] o [["domain",count]]).
type adGuardStatsRaw struct {
	NumDNSQueries        int64           `json:"num_dns_queries"`
	NumBlockedFiltering  int64           `json:"num_blocked_filtering"`
	NumReplacedSafebrows *int64          `json:"num_replaced_safebrowsing"`
	NumReplacedParental  int64           `json:"num_replaced_parental"`
	AvgProcessingTime    float64         `json:"avg_processing_time"`
	TopClients           json.RawMessage `json:"top_clients"`
	TopBlockedDomains    json.RawMessage `json:"top_blocked_domains"`
}

// GetStats devuelve AdGuardStats (shape del contrato). Error si caído.
func (c *AdGuardClient) GetStats(ctx context.Context) (*AdGuardStats, error) {
	ctx, cancel := context.WithTimeout(ctx, adguardHTTPTimeout)
	defer cancel()

	var status adGuardStatus
	if err := c.get(ctx, "/control/status", &status); err != nil {
		return nil, err
	}
	var stats adGuardStatsRaw
	if err := c.get(ctx, "/control/stats", &stats); err != nil {
		return nil, err
	}
	var filtering struct {
		Filters []struct {
			Enabled    bool `json:"enabled"`
			RulesCount int  `json:"rules_count"`
		} `json:"filters"`
	}
	_ = c.get(ctx, "/control/filtering/status", &filtering) // best-effort (null en JS)

	queries := stats.NumDNSQueries
	blocked := stats.NumBlockedFiltering

	scheme, host, port := c.endpoint()
	clients := len(parseTopClients(stats.TopClients))

	blockedPct := 0.0
	if queries > 0 {
		blockedPct = math.Round(float64(blocked)/float64(queries)*100*10) / 10
	}

	trackers := blocked
	if stats.NumReplacedSafebrows != nil {
		trackers = blocked - (*stats.NumReplacedSafebrows + stats.NumReplacedParental)
	}

	status2 := "inactive"
	if status.ProtectionEnabled && status.Running {
		status2 = "active"
	}

	filterLists := 0
	rules := 0
	for _, f := range filtering.Filters {
		if f.Enabled {
			filterLists++
			rules += f.RulesCount
		}
	}

	return &AdGuardStats{
		Scheme: scheme, Host: host, Port: port, Status: status2,
		Queries24h: queries, Blocked24h: blocked, BlockedPct: blockedPct,
		TrackersBlocked: trackers,
		DNSLatencyMs:    int(math.Round(stats.AvgProcessingTime * 1000)),
		ClientsUsing:    clients, ClientsTotal: clients,
		TopBlocked:  parseTopBlocked(stats.TopBlockedDomains, 5),
		FilterLists: filterLists, Rules: rules,
	}, nil
}

// parseTopClients returns the client ids (an IP or a ClientID) that sent
// queries in the statistics window, busiest first. AdGuard Home has no client
// total in /control/stats: this list is the count, and it stops at 100 (#2596).
func parseTopClients(raw json.RawMessage) []string {
	var arr []map[string]json.Number
	if len(raw) == 0 || json.Unmarshal(raw, &arr) != nil {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, m := range arr {
		for id := range m {
			out = append(out, id)
		}
	}
	return out
}

// QueryClients lists the clients that GetStats counts, with the name AdGuard
// Home knows them by (#2596). Names are best-effort: without them the client
// is listed by its id.
func (c *AdGuardClient) QueryClients(ctx context.Context) ([]AdguardClient, error) {
	ctx, cancel := context.WithTimeout(ctx, adguardHTTPTimeout)
	defer cancel()

	var stats adGuardStatsRaw
	if err := c.get(ctx, "/control/stats", &stats); err != nil {
		return nil, err
	}
	var known struct {
		Clients []struct {
			Name              string   `json:"name"`
			IDs               []string `json:"ids"`
			UseGlobalSettings bool     `json:"use_global_settings"`
			BlockedServices   []string `json:"blocked_services"`
		} `json:"clients"`
		AutoClients []struct {
			IP   string `json:"ip"`
			Name string `json:"name"`
		} `json:"auto_clients"`
	}
	_ = c.get(ctx, "/control/clients", &known)

	byID := map[string]AdguardClient{}
	for _, a := range known.AutoClients {
		byID[a.IP] = AdguardClient{Name: a.Name, UseGlobalSettings: true}
	}
	// Clients set up by hand win over the ones AdGuard Home discovered.
	for _, k := range known.Clients {
		for _, id := range k.IDs {
			byID[id] = AdguardClient{
				Name: k.Name, UseGlobalSettings: k.UseGlobalSettings,
				BlockedServices: len(k.BlockedServices),
			}
		}
	}

	ids := parseTopClients(stats.TopClients)
	out := make([]AdguardClient, 0, len(ids))
	for _, id := range ids {
		cl, ok := byID[id]
		if !ok {
			cl.UseGlobalSettings = true
		}
		if cl.Name == "" {
			cl.Name = id
		}
		cl.IP = id
		out = append(out, cl)
	}
	return out, nil
}

// parseTopBlocked: top 5; acepta [{domain: count}] y [["domain", count]].
func parseTopBlocked(raw json.RawMessage, limit int) []TopBlocked {
	out := []TopBlocked{}
	if len(raw) == 0 {
		return out
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return out
	}
	for i, item := range arr {
		if i >= limit {
			break
		}
		// Formato viejo: ["domain", count]
		var pair []json.RawMessage
		if err := json.Unmarshal(item, &pair); err == nil && len(pair) == 2 {
			var domain string
			var count int64
			if json.Unmarshal(pair[0], &domain) == nil && json.Unmarshal(pair[1], &count) == nil {
				out = append(out, TopBlocked{Domain: domain, Count: count})
				continue
			}
		}
		// Formato nuevo: {domain: count}
		var m map[string]int64
		if err := json.Unmarshal(item, &m); err == nil {
			for k, v := range m { // una sola clave por objeto
				out = append(out, TopBlocked{Domain: k, Count: v})
				break
			}
		}
	}
	return out
}
