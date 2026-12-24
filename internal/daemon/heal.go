package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/abcdlsj/vane/internal/model"
	"github.com/abcdlsj/vane/internal/netwatch"
)

// Egress self-heal.
//
// sing-box can end up in a state where every outbound dial fails locally
// (delay tests return in ~1ms) after the uplink flaps, e.g. Wi-Fi dropping in
// an elevator and re-joining with the same lease. Nothing in Vane's config
// changes, so no reload happens, and with TUN on the whole machine stays
// offline until the user toggles TUN. Restarting sing-box with the same
// compiled config is what that toggle does, so Vane does it on its own when
// egress is down while a primary interface is up.

const (
	egressCheckInterval = 30 * time.Second
	egressFailThreshold = 2
	networkSettleDelay  = 3 * time.Second
	maxHealBackoff      = 5 * time.Minute
)

// outboundProber is implemented by engines that can run a single delay test
// through a named outbound (SingBoxEngine).
type outboundProber interface {
	ProbeOutbound(ctx context.Context, tag, target string) (int, error)
}

// egressHealthy reports whether any outbound can reach the internet. It first
// tests the currently selected exits, and only falls back to a full node
// benchmark when all of those fail, so the steady-state cost is one request.
func (d *Daemon) egressHealthy(ctx context.Context) bool {
	if d.opts.EgressCheckFn != nil {
		return d.opts.EgressCheckFn(ctx)
	}
	if p, ok := d.eng.(outboundProber); ok {
		seen := map[string]bool{}
		for _, sel := range d.eng.GroupSelections() {
			if sel == "" || seen[sel] {
				continue
			}
			seen[sel] = true
			pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			_, err := p.ProbeOutbound(pctx, sel, "")
			cancel()
			if err == nil {
				return true
			}
		}
	}
	bctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, r := range d.eng.BenchmarkNodes(bctx, "") {
		if r.Health != model.HealthError {
			return true
		}
	}
	return false
}

// primaryInterfaceUp reports whether the host has a primary physical uplink.
// When it has none, the outage is local to the machine and restarting the
// engine cannot help.
func (d *Daemon) primaryInterfaceUp() bool {
	if d.opts.PrimaryUpFn != nil {
		return d.opts.PrimaryUpFn()
	}
	d.mu.RLock()
	excludes := d.cfg.Base.TUN.ExcludeAddress
	d.mu.RUnlock()
	ifaces, _ := netwatch.Observe(excludes)
	for _, i := range ifaces {
		if i.Primary && i.IPv4 != "" {
			return true
		}
	}
	return false
}

// noteEgressOK resets the heal backoff once traffic flows again.
func (d *Daemon) noteEgressOK() {
	d.mu.Lock()
	d.healBackoff = 0
	d.mu.Unlock()
}

// healEngine restarts the engine with the current compiled config, without
// creating a revision. Consecutive heals with no recovery in between back off
// exponentially (min_reload_sec, doubling, capped at 5 minutes) so a real
// upstream outage does not turn into a restart loop.
func (d *Daemon) healEngine(ctx context.Context, reason string) bool {
	d.mu.Lock()
	minGap := time.Duration(max(15, d.cfg.Base.AutoHeal.MinReloadSec)) * time.Second
	gap := max(minGap, d.healBackoff)
	if !d.lastHeal.IsZero() && time.Since(d.lastHeal) < gap {
		d.mu.Unlock()
		return false
	}
	d.lastHeal = time.Now()
	if d.healBackoff == 0 {
		d.healBackoff = minGap
	} else {
		d.healBackoff = min(d.healBackoff*2, maxHealBackoff)
	}
	cfg := d.cfg
	compiled := d.compiledJSON
	_, err := d.eng.Reload(ctx, cfg, compiled)
	if err == nil {
		for grp, exit := range d.appState.SelectedExits {
			if groupContainsOutbound(cfg.Groups, grp, exit) {
				_ = d.eng.SwitchGroup(ctx, grp, exit)
			}
		}
	}
	d.mu.Unlock()

	if err != nil {
		_ = d.store.AddEvent("error", "heal", fmt.Sprintf("Engine restart failed (%s): %v", reason, err), "")
	} else {
		_ = d.store.AddEvent("warn", "heal", fmt.Sprintf("Restarted engine: %s", reason), "")
	}
	d.notify("heal")
	return err == nil
}

// verifyEgressAfterNetworkChange runs once the uplink changed or came back
// without a scene switch (which would already have restarted the engine).
// It gives the new link a moment to settle, then restarts the engine if
// nothing gets out.
func (d *Daemon) verifyEgressAfterNetworkChange(ctx context.Context) {
	for attempt := 0; attempt < egressFailThreshold; attempt++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(d.settleDelay()):
		}
		if d.egressHealthy(ctx) {
			d.noteEgressOK()
			return
		}
	}
	if d.primaryInterfaceUp() {
		d.healEngine(ctx, "no egress after network change")
	}
}

// egressWatchdog covers flaps the interface watcher cannot see (Wi-Fi keeps
// its address but the path breaks): when egress fails on consecutive checks
// while a primary interface is up, restart the engine.
func (d *Daemon) egressWatchdog(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	fails := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if d.egressHealthy(ctx) {
			fails = 0
			d.noteEgressOK()
			continue
		}
		if !d.primaryInterfaceUp() {
			fails = 0
			continue
		}
		fails++
		if fails >= egressFailThreshold {
			fails = 0
			d.healEngine(ctx, "all outbounds failing while network is up")
		}
	}
}

func (d *Daemon) settleDelay() time.Duration {
	if d.opts.NetworkSettleDelay > 0 {
		return d.opts.NetworkSettleDelay
	}
	return networkSettleDelay
}
