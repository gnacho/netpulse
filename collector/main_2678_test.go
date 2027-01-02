package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

// #2678: si la primera lectura falla, los targets llegan con el reintento
// corto y no un ciclo entero después.
func TestReloadTargetsRetriesSoonAfterAFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	load := func() ([]Target, error) {
		calls++
		if calls < 3 {
			return nil, errors.New("unable to open database file")
		}
		return []Target{{Name: "gateway"}}, nil
	}
	out := make(chan []Target, 1)
	go reloadTargets(ctx, load, out, time.Hour, time.Millisecond)
	select {
	case got := <-out:
		if len(got) != 1 || got[0].Name != "gateway" {
			t.Fatalf("targets = %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no retry after a failed load")
	}
}
