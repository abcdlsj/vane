package daemon_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/engine"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
)

func TestMutationAuditProvenance(t *testing.T) {
	dir := t.TempDir()
	sock := "unix://" + filepath.Join(dir, "vaned.sock")
	d, err := daemon.New(daemon.Options{
		Version:  "test",
		DataDir:  dir,
		Endpoint: sock,
		Isolated: true,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	ctx := context.Background()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer func() { _ = d.Stop() }()

	cli := ipc.NewClient(sock).SetClientName("cli")
	var tunRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/tun", map[string]bool{"enabled": true}, &tunRes); err != nil {
		t.Fatalf("POST /v1/tun: %v", err)
	}
	if !tunRes.Applied {
		t.Fatalf("expected TUN apply success, got %+v", tunRes)
	}

	popCtx := ipc.WithClient(ctx, "desktop-popover")
	if err := cli.Post(popCtx, "/v1/switch", map[string]string{
		"group":    "PROXY",
		"outbound": "hk-vless",
	}, nil); err != nil {
		t.Fatalf("POST /v1/switch: %v", err)
	}

	evts, err := d.ListEvents(20, "")
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	var sawReloadByCLI, sawSwitchByPopover bool
	for _, e := range evts {
		if e.Kind == "reload" && strings.Contains(e.Meta, "Enable TUN [by=cli]") {
			sawReloadByCLI = true
		}
		if e.Kind == "switch" && strings.Contains(e.Meta, "by=desktop-popover") {
			sawSwitchByPopover = true
		}
	}
	if !sawReloadByCLI {
		t.Fatalf("expected reload event meta with [by=cli], got events=%+v", evts)
	}
	if !sawSwitchByPopover {
		t.Fatalf("expected switch event meta with by=desktop-popover, got events=%+v", evts)
	}
}

type fakeSingBoxEngine struct {
	*engine.IsolatedEngine
	mu      sync.RWMutex
	alive   bool
	onCrash func(error)
}

func (f *fakeSingBoxEngine) Mode() model.EngineMode { return model.ModeSingBox }
func (f *fakeSingBoxEngine) IsAlive() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.alive
}
func (f *fakeSingBoxEngine) SetOnUnexpectedExit(fn func(error)) {
	f.mu.Lock()
	f.onCrash = fn
	f.mu.Unlock()
}
func (f *fakeSingBoxEngine) simulateCrash(err error) {
	f.mu.Lock()
	f.alive = false
	fn := f.onCrash
	f.mu.Unlock()
	if fn != nil {
		fn(err)
	}
}

func TestSnapshotRuntimeTUNHealthAndCrashEvent(t *testing.T) {
	dir := t.TempDir()
	fake := &fakeSingBoxEngine{
		IsolatedEngine: engine.NewIsolatedEngine(),
		alive:          true,
	}
	d, err := daemon.New(daemon.Options{
		Version: "test",
		DataDir: dir,
		Engine:  fake,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	ctx := context.Background()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer func() { _ = d.Stop() }()

	// Enable TUN on an unused /30 CIDR so ObserveTUNPeers is deterministically empty
	// even on hosts currently running Vane TUN on 198.19.0.1/30.
	cfg := config.DefaultConfig()
	cfg.Base.TUN.Enabled = true
	cfg.Base.TUN.Inet4Address = "198.19.250.1/30"
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		t.Fatalf("MarshalYAML: %v", err)
	}
	res := d.ApplyConfig(ctx, model.ApplyRequest{YAML: raw, Comment: "Enable TUN test"})
	if !res.Applied {
		t.Fatalf("ApplyConfig failed: %+v", res)
	}
	snap := d.Snapshot()
	if !snap.TUNEnabled {
		t.Fatalf("expected TUNEnabled=true")
	}
	if snap.TUNActive {
		t.Fatalf("expected TUNActive=false when no interface matches %s", cfg.Base.TUN.Inet4Address)
	}
	foundTunDown := false
	for _, a := range snap.Alerts {
		if a.ID == "tun-down" {
			foundTunDown = true
			break
		}
	}
	if !foundTunDown {
		t.Fatalf("expected tun-down alert when TUNEnabled=true and TUNActive=false, got alerts=%+v", snap.Alerts)
	}

	// Simulate unexpected sing-box crash -> engine-down alert + engine-crash event.
	fake.simulateCrash(errors.New("signal: killed"))
	snapAfter := d.Snapshot()
	if snapAfter.TUNActive {
		t.Fatalf("expected TUNActive=false after engine crash")
	}
	foundEngineDown := false
	for _, a := range snapAfter.Alerts {
		if a.ID == "engine-down" {
			foundEngineDown = true
			break
		}
	}
	if !foundEngineDown {
		t.Fatalf("expected engine-down alert after crash, got alerts=%+v", snapAfter.Alerts)
	}
	evts, err := d.ListEvents(10, "engine-crash")
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(evts) == 0 || !strings.Contains(evts[0].Message, "signal: killed") {
		t.Fatalf("expected engine-crash event recording exit error, got %+v", evts)
	}
}
