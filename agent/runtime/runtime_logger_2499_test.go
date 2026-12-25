package runtime

import (
	"bytes"
	"log/slog"
	"testing"
)

// TestProberOptionsCarriesTheLogger covers the wiring half of #2499: the probe
// grew a Logger field, but nothing stops a future edit to proberOptions from
// dropping it on the floor, and the probe's own tests build the Prober by
// hand so they would not notice.
func TestProberOptionsCarriesTheLogger(t *testing.T) {
	var buf bytes.Buffer
	propio := slog.New(slog.NewTextHandler(&buf, nil))

	got := proberOptions(Options{Logger: propio}, nil, nil)
	if got.Logger != propio {
		t.Fatalf("el logger del embebedor no llega a la sonda: %v", got.Logger)
	}

	// Sin logger en Options, la sonda recibe el default resuelto y no un nil
	// que la obligue a resolverlo por su cuenta cada vez.
	if got := proberOptions(Options{}, nil, nil); got.Logger == nil {
		t.Fatal("la sonda se queda sin logger cuando el embebedor no pasa uno")
	}
}
