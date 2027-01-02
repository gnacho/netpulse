package httpapi

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/rintegration"
)

// How often GitHub is asked for the published versions, and how long to wait
// after a failure.
const (
	integrationLatestTTL   = 6 * time.Hour
	integrationLatestRetry = 15 * time.Minute
)

// integrationLatest remembers the newest published version of each installed
// integration, so the list can say that there is an update (#2668).
type integrationLatest struct {
	mu       sync.Mutex
	versions map[string]string // vendor/arch -> version
	next     time.Time
	running  bool
}

func latestKey(vendor, arch string) string { return vendor + "/" + arch }

func (l *integrationLatest) get(vendor, arch string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.versions[latestKey(vendor, arch)]
}

func (l *integrationLatest) set(vendor, arch, version string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.versions == nil {
		l.versions = map[string]string{}
	}
	l.versions[latestKey(vendor, arch)] = version
}

// begin reports whether the caller has to refresh now.
func (l *integrationLatest) begin(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running || now.Before(l.next) {
		return false
	}
	l.running = true
	return true
}

func (l *integrationLatest) end(next time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.running, l.next = false, next
}

// refreshLatestIntegrations looks up the published versions in the background
// and broadcasts the list when it has them. Opening the page is what triggers
// it: a server without integrations never asks.
func (s *server) refreshLatestIntegrations() {
	if s.db == nil || s.vendorCatalog == nil {
		return
	}
	rows, err := s.integrationsStore().List()
	if err != nil || len(rows) == 0 || !s.integrationLatest.begin(time.Now()) {
		return
	}
	go func() {
		wait := integrationLatestTTL
		defer func() { s.integrationLatest.end(time.Now().Add(wait)) }()
		fetch := s.integrationFetcher()
		byRepo := map[string][]rintegration.Release{}
		for _, row := range rows {
			vendor, ok := s.vendorCatalog.Lookup(row.Vendor)
			if !ok {
				continue
			}
			releases, seen := byRepo[vendor.Repo]
			if !seen {
				if releases, err = fetch.Releases(vendor.Repo); err != nil {
					log.Printf("[netpulse] integrations: could not read the published versions: %v", err)
					wait = integrationLatestRetry
				}
				byRepo[vendor.Repo] = releases
			}
			if v := rintegration.LatestVersion(releases, vendor, row.Arch); v != "" {
				s.integrationLatest.set(row.Vendor, row.Arch, v)
			}
		}
		s.broadcastIntegrations()
	}()
}

// integrationUpdateAvailable returns the published version when it is not the
// installed one. In node mode the operator installs the pusher, so what counts
// is the version it reports, not the one saved in the row.
func (s *server) integrationUpdateAvailable(row rintegration.Row) string {
	installed := row.Version
	if row.Mode == rintegration.ModeNode {
		installed = ""
		if s.agents != nil {
			_, installed, _, _, _ = s.agents.Info(row.Slug)
			installed = strings.TrimPrefix(installed, "v")
		}
	}
	latest := s.integrationLatest.get(row.Vendor, row.Arch)
	if installed == "" || latest == "" || latest == installed {
		return ""
	}
	return latest
}
