package poller

import (
	"context"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/baselines"
)

// blockingAdapter embebe el adaptador demo (Snapshotter completo) y bloquea
// GetOverview hasta que release se cierre: simula un sondeo SNMP/SSH colgado
// (issue #481).
type blockingAdapter struct {
	*adapters.Demo
	release chan struct{}
}

func (b *blockingAdapter) GetOverview(context.Context) (*adapters.Overview, error) {
	<-b.release
	return nil, nil
}

func newBlockingPoller() (*Poller, *blockingAdapter) {
	a := &blockingAdapter{Demo: adapters.NewDemo(), release: make(chan struct{})}
	return New(a, nil, nil, 0), a
}

// TestInjectedInterval verifica que Start respeta el intervalo pasado a New:
// con un intervalo corto, el ticker dispara más ticks además del inmediato
// (el contador AdGuard de la demo crece en cada tick).
func TestInjectedInterval(t *testing.T) {
	a := adapters.NewDemo()
	p := New(a, nil, nil, 20*time.Millisecond)
	p.Start()
	defer p.Stop()

	// Primer tick inmediato.
	deadline := time.Now().Add(time.Second)
	for p.LastOverview() == nil {
		if time.Now().After(deadline) {
			t.Fatal("el primer tick inmediato no pobló LastOverview")
		}
		time.Sleep(5 * time.Millisecond)
	}
	before := p.LastOverview().Adguard.Queries24h

	// Tras ~120 ms con ticker de 20 ms deben haber ocurrido varios ticks más.
	time.Sleep(120 * time.Millisecond)
	after := p.LastOverview().Adguard.Queries24h
	if after <= before {
		t.Fatalf("Adguard.Queries24h no avanzó (%d -> %d): el ticker no usa el intervalo inyectado", before, after)
	}
}

func TestStopDoesNotHangOnSlowTick(t *testing.T) {
	old := stopWait
	stopWait = 150 * time.Millisecond
	defer func() { stopWait = old }()

	p, a := newBlockingPoller()
	p.Start()
	// espera a que el primer tick entre en GetOverview (bloqueado)
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	p.Stop()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Stop se bloqueó %v con un tick colgado; se esperaba <= ~150ms", elapsed)
	}
	close(a.release)
	time.Sleep(50 * time.Millisecond)
}

func TestStopWaitsForFinishedTick(t *testing.T) {
	old := stopWait
	stopWait = 150 * time.Millisecond
	defer func() { stopWait = old }()

	p, a := newBlockingPoller()
	p.Start()
	time.Sleep(50 * time.Millisecond)
	close(a.release) // el tick termina solo

	start := time.Now()
	p.Stop()
	if elapsed := time.Since(start); elapsed > stopWait {
		t.Fatalf("Stop tardó %v con un tick que ya terminó; se esperaba < %v", elapsed, stopWait)
	}
}

func TestObserveBaselinesFeedsEveryScalarMetric(t *testing.T) {
	b := baselines.NewStore(nil)
	p := New(adapters.NewDemo(), nil, nil, 0)
	p.SetBaselines(b)

	cpu, ram, temp, lat, rx, tx := 60.0, 70.0, 55.0, 120.0, 2e6, 1e6
	p.observeBaselines([]adapters.MetricsRow{{
		RouterID: "gw", CPU: &cpu, RAM: &ram, Temp: &temp,
		LatencyMs: &lat, RxBps: &rx, TxBps: &tx,
	}}, time.Now().UnixMilli())

	snap := b.Snapshot()
	for _, metric := range []string{
		baselines.MetricCPU, baselines.MetricRAM, baselines.MetricTemp,
		baselines.MetricWANLatency, baselines.MetricWANRxBps, baselines.MetricWANTxBps,
	} {
		if snap["gw"][metric] == nil {
			t.Fatalf("%s not fed: %+v", metric, snap)
		}
	}
}

func TestObserveBaselinesSkipsMissingValues(t *testing.T) {
	b := baselines.NewStore(nil)
	p := New(adapters.NewDemo(), nil, nil, 0)
	p.SetBaselines(b)

	cpu := 60.0
	p.observeBaselines([]adapters.MetricsRow{{RouterID: "gw", CPU: &cpu}}, time.Now().UnixMilli())

	snap := b.Snapshot()
	if snap["gw"][baselines.MetricCPU] == nil {
		t.Fatal("cpu should be fed")
	}
	if snap["gw"][baselines.MetricRAM] != nil {
		t.Fatal("a nil metric must not be recorded as zero")
	}
}
