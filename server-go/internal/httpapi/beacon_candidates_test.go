package httpapi

import (
	"fmt"
	"testing"
	"time"
)

func TestBeaconCandidatesAreCapped(t *testing.T) {
	s := &server{}
	for i := 0; i < beaconCandidateMax+50; i++ {
		s.recordBeaconCandidate(fmt.Sprintf("192.0.2.%d-%d", i%250, i), beaconPacket{Dev: "sw"})
	}
	if n := len(s.beaconCand); n != beaconCandidateMax {
		t.Fatalf("stored candidates = %d, want %d", n, beaconCandidateMax)
	}

	// A known switch keeps refreshing while the list is full.
	known := "192.0.2.0-0"
	s.recordBeaconCandidate(known, beaconPacket{Dev: "renamed"})
	if got := s.beaconCand[known].Dev; got != "renamed" {
		t.Errorf("known candidate not refreshed: %q", got)
	}

	// Expired ones make room without anybody listing them.
	old := time.Now().Add(-2 * beaconCandidateTTL).Unix()
	for ip, c := range s.beaconCand {
		c.LastSeen = old
		s.beaconCand[ip] = c
	}
	s.recordBeaconCandidate("198.51.100.1", beaconPacket{Dev: "new"})
	if _, ok := s.beaconCand["198.51.100.1"]; !ok || len(s.beaconCand) != 1 {
		t.Errorf("want only the new candidate, got %d", len(s.beaconCand))
	}
}
