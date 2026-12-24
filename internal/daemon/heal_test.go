package daemon

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/engine"
	"github.com/abcdlsj/vane/internal/model"
)

type reloadCountingEngine struct {
	*engine.IsolatedEngine
	reloads atomic.Int32
}

func (e *reloadCountingEngine) Mode() model.EngineMode { return model.ModeSingBox }
func (e *reloadCountingEngine) Reload(ctx context.Context, cfg model.VaneConfig, compiled string) (string, error) {
	e.reloads.Add(1)
	return e.IsolatedEngine.Reload(ctx, cfg, compiled)
}

func newHealTestDaemon(t *testing.T, egressOK, primaryUp *atomic.Bool) (*Daemon, *reloadCountingEngine) {
	t.Helper()
	eng := &reloadCountingEngine{IsolatedEngine: engine.NewIsolatedEngine()}
	d, err := New(Options{
		DataDir:            t.TempDir(),
		Engine:             eng,
		EgressCheckFn:      func(context.Context) bool { return egressOK.Load() },
		PrimaryUpFn:        func() bool { return primaryUp.Load() },
		NetworkSettleDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := d.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop() })
	eng.reloads.Store(0)
	return d, eng
}

func TestVerifyEgressRestartsEngineWhenNothingGetsOut(t *testing.T) {
	var egressOK, primaryUp atomic.Bool
	primaryUp.Store(true)
	d, eng := newHealTestDaemon(t, &egressOK, &primaryUp)
	ctx := context.Background()

	d.verifyEgressAfterNetworkChange(ctx)
	if got := eng.reloads.Load(); got != 1 {
		t.Fatalf("reloads = %d, want 1", got)
	}
	evts, _ := d.ListEvents(20, "heal")
	if len(evts) != 1 || !strings.Contains(evts[0].Message, "Restarted engine") {
		t.Fatalf("heal events = %+v", evts)
	}

	// A second failure right away is throttled, not a restart loop.
	d.verifyEgressAfterNetworkChange(ctx)
	if got := eng.reloads.Load(); got != 1 {
		t.Fatalf("reloads after throttled retry = %d, want 1", got)
	}

	// Backoff doubles while recovery has not been observed.
	d.mu.Lock()
	d.lastHeal = time.Now().Add(-time.Hour)
	d.mu.Unlock()
	d.verifyEgressAfterNetworkChange(ctx)
	d.mu.RLock()
	backoff := d.healBackoff
	d.mu.RUnlock()
	if backoff != 30*time.Second {
		t.Fatalf("healBackoff = %v, want 30s", backoff)
	}

	// Once egress works again the backoff resets.
	egressOK.Store(true)
	d.verifyEgressAfterNetworkChange(ctx)
	d.mu.RLock()
	backoff = d.healBackoff
	d.mu.RUnlock()
	if backoff != 0 || eng.reloads.Load() != 2 {
		t.Fatalf("after recovery: backoff=%v reloads=%d, want 0 and 2", backoff, eng.reloads.Load())
	}
}

func TestVerifyEgressSkipsRestartWithoutUplink(t *testing.T) {
	var egressOK, primaryUp atomic.Bool
	d, eng := newHealTestDaemon(t, &egressOK, &primaryUp)

	d.verifyEgressAfterNetworkChange(context.Background())
	if got := eng.reloads.Load(); got != 0 {
		t.Fatalf("reloads = %d, want 0 when no primary interface is up", got)
	}
}
