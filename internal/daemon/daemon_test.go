package daemon

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
)

func TestDaemonIPCTransactionalApplyAndAutoRollback(t *testing.T) {
	dir := t.TempDir()
	sockPath := fmt.Sprintf("/tmp/vane-test-%d.sock", time.Now().UnixNano())
	t.Cleanup(func() { _ = os.Remove(sockPath) })
	sock := "unix://" + sockPath

	failNextProbe := false
	d, err := New(Options{
		DataDir:  dir,
		Endpoint: sock,
		Isolated: true,
		ProbeCheckFn: func(_ context.Context, _ model.VaneConfig) []model.InvariantCheck {
			if failNextProbe {
				return []model.InvariantCheck{
					{Name: "probe-direct", Passed: false, Message: "simulated probe outage"},
				}
			}
			return []model.InvariantCheck{
				{Name: "probe-direct", Passed: true, Message: "ok"},
			}
		},
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer func() { _ = d.Stop() }()

	cli := ipc.NewClient(sock)

	// 1. Status & Doctor over IPC
	var snap model.TopologySnapshot
	if err := cli.Get(ctx, "/v1/status", &snap); err != nil {
		t.Fatalf("GET /v1/status: %v", err)
	}
	if snap.Revision != 1 || snap.Mode != model.ModeSimulated {
		t.Fatalf("unexpected initial snapshot: rev=%d mode=%s", snap.Revision, snap.Mode)
	}

	var doc model.DoctorReport
	if err := cli.Get(ctx, "/v1/doctor", &doc); err != nil {
		t.Fatalf("GET /v1/doctor: %v", err)
	}
	if len(doc.Benchmarks) == 0 || len(doc.Checks) == 0 {
		t.Fatalf("expected doctor benchmarks and checks, got %d / %d", len(doc.Benchmarks), len(doc.Checks))
	}

	// 2. Seamless 0ms switch
	if err := cli.Post(ctx, "/v1/switch", map[string]string{"group": "PROXY", "outbound": "hk-vless"}, nil); err != nil {
		t.Fatalf("POST /v1/switch: %v", err)
	}
	if err := cli.Get(ctx, "/v1/status", &snap); err != nil {
		t.Fatalf("GET /v1/status after switch: %v", err)
	}
	foundHK := false
	for _, g := range snap.Groups {
		if g.Tag == "PROXY" && g.Selected == "hk-vless" {
			foundHK = true
		}
	}
	if !foundHK {
		t.Fatalf("expected PROXY selected=hk-vless, got groups=%+v", snap.Groups)
	}

	// 3. Apply valid config -> advances revision to #2
	cfg2 := config.DefaultConfig()
	cfg2.Base.MixedPort = 17899
	raw2, err := config.MarshalYAML(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	var applyRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/config/apply", model.ApplyRequest{
		YAML:    raw2,
		Comment: "Update mixed port",
	}, &applyRes); err != nil {
		t.Fatalf("POST /v1/config/apply: %v", err)
	}
	if !applyRes.Applied || applyRes.RolledBack || applyRes.Revision != 2 {
		t.Fatalf("unexpected apply result: %+v", applyRes)
	}

	// 4. Trigger probe failure -> must auto-rollback and preserve rev #2!
	failNextProbe = true
	cfg3 := config.DefaultConfig()
	cfg3.Base.MixedPort = 17900
	raw3, _ := config.MarshalYAML(cfg3)
	var rbRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/config/apply", model.ApplyRequest{
		YAML:    raw3,
		Comment: "Should rollback",
	}, &rbRes); err != nil {
		t.Fatalf("POST /v1/config/apply (rollback case): %v", err)
	}
	if rbRes.Applied || !rbRes.RolledBack || rbRes.Revision != 2 {
		t.Fatalf("expected auto-rollback preserving rev #2, got: %+v", rbRes)
	}

	// 5. Restore probe health & manually rollback to rev #1
	failNextProbe = false
	var manualRB model.ApplyResult
	if err := cli.Post(ctx, "/v1/config/rollback", map[string]int{"revision": 1}, &manualRB); err != nil {
		t.Fatalf("POST /v1/config/rollback: %v", err)
	}
	if !manualRB.Applied || manualRB.Revision != 3 {
		t.Fatalf("expected manual rollback to create rev #3, got: %+v", manualRB)
	}

	// 6. Trace domain & persist UI prefs (font=geist, lang=zh)
	var tr model.TraceResult
	if err := cli.Post(ctx, "/v1/trace", map[string]any{"domain": "antigravity.google", "live": false}, &tr); err != nil {
		t.Fatalf("POST /v1/trace: %v", err)
	}
	if tr.Group != "AI" || tr.TotalMs <= 0 {
		t.Fatalf("unexpected trace result: %+v", tr)
	}

	wantPrefs := model.UIPreferences{Theme: "dark", Language: "zh", MenuBar: "speed"}
	if err := cli.Put(ctx, "/v1/prefs", wantPrefs, nil); err != nil {
		t.Fatalf("PUT /v1/prefs: %v", err)
	}
	var gotPrefs model.UIPreferences
	if err := cli.Get(ctx, "/v1/prefs", &gotPrefs); err != nil {
		t.Fatalf("GET /v1/prefs: %v", err)
	}
	if gotPrefs != wantPrefs {
		t.Fatalf("prefs mismatch: got %+v want %+v", gotPrefs, wantPrefs)
	}
}

func TestReconcileSceneForNetwork(t *testing.T) {
	dir := t.TempDir()
	d, err := New(Options{
		DataDir: dir,
		Demo:    true,
	})
	if err != nil {
		t.Fatalf("New daemon: %v", err)
	}
	ctx := context.Background()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Start daemon: %v", err)
	}
	defer d.Stop()

	// Ensure we start in home scene.
	if _, err := d.SetScene(ctx, "home"); err != nil {
		t.Fatalf("SetScene home: %v", err)
	}
	if got := d.Snapshot().ActiveScene; got != "home" {
		t.Fatalf("expected initial scene home, got %q", got)
	}

	// Office Ethernet interface appears -> auto-switch to office.
	officeIfaces := []model.InterfaceInfo{
		{Name: "en8", Kind: "ethernet", Status: "up", IPv4: "10.23.32.21", Primary: true},
	}
	if !d.reconcileSceneForNetwork(ctx, officeIfaces, nil) {
		t.Fatal("expected reconcileSceneForNetwork to switch home -> office")
	}
	if got := d.Snapshot().ActiveScene; got != "office" {
		t.Fatalf("expected active scene office, got %q", got)
	}

	// Immediate flap back to Wi-Fi is throttled by MinReloadSec.
	homeIfaces := []model.InterfaceInfo{
		{Name: "en0", Kind: "wifi", Status: "up", IPv4: "192.168.1.20", Primary: true},
	}
	if d.reconcileSceneForNetwork(ctx, homeIfaces, nil) {
		t.Fatal("expected immediate scene switch to be throttled by MinReloadSec")
	}

	// Once cooldown elapses, moving back to Home Wi-Fi switches back to home.
	d.mu.Lock()
	d.lastSceneAutoSwitch = time.Time{}
	d.mu.Unlock()
	if !d.reconcileSceneForNetwork(ctx, homeIfaces, nil) {
		t.Fatal("expected reconcileSceneForNetwork to switch office -> home after cooldown")
	}
	if got := d.Snapshot().ActiveScene; got != "home" {
		t.Fatalf("expected active scene home, got %q", got)
	}
}
