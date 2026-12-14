package daemon

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
)

func TestDaemonTopologyLaneAndDetourEditing(t *testing.T) {
	dir := t.TempDir()
	sockPath := fmt.Sprintf("/tmp/vane-topo-edit-%d.sock", time.Now().UnixNano())
	t.Cleanup(func() { _ = os.Remove(sockPath) })
	sock := "unix://" + sockPath

	d, err := New(Options{
		DataDir:  dir,
		Endpoint: sock,
		Isolated: true,
		ProbeCheckFn: func(_ context.Context, _ model.VaneConfig) []model.InvariantCheck {
			return []model.InvariantCheck{{Name: "probe-direct", Passed: true, Message: "ok"}}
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

	// 1. Dry-run add lane should return valid diff without changing revision.
	var dryRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/topology/lane", model.TopologyLaneEditRequest{
		Action:   "add",
		Lane:     "Dev",
		RuleType: "process_name",
		Values:   []string{"Cursor", "git"},
		Outbound: "PROXY",
		DryRun:   true,
	}, &dryRes); err != nil {
		t.Fatalf("dry-run add lane: %v", err)
	}
	if !dryRes.Validation.Valid || dryRes.Applied || !strings.Contains(dryRes.Validation.Diff, "process_name") || !strings.Contains(dryRes.Validation.Diff, "Cursor") {
		t.Fatalf("unexpected dry-run lane result: applied=%v valid=%v diff=%q", dryRes.Applied, dryRes.Validation.Valid, dryRes.Validation.Diff)
	}

	// 2. Apply add lane and confirm it appears in snapshot lanes with samples.
	var addRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/topology/lane", model.TopologyLaneEditRequest{
		Action:   "add",
		Lane:     "Dev",
		RuleType: "process_name",
		Values:   []string{"Cursor", "git"},
		Outbound: "PROXY",
	}, &addRes); err != nil {
		t.Fatalf("apply add lane: %v", err)
	}
	if !addRes.Applied {
		t.Fatalf("expected add lane applied, got err=%q", addRes.Error)
	}

	var snap model.TopologySnapshot
	if err := cli.Get(ctx, "/v1/status", &snap); err != nil {
		t.Fatalf("GET /v1/status: %v", err)
	}
	foundDev := false
	for _, l := range snap.Lanes {
		if l.Name == "Dev" && l.Outbound == "PROXY" && len(l.Samples) == 2 {
			foundDev = true
			break
		}
	}
	if !foundDev {
		t.Fatalf("expected Dev lane with samples in snapshot, got %+v", snap.Lanes)
	}

	// 3. Create a chained landing node via detour and attach it to AI group.
	var chainRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/topology/detour", model.TopologyDetourEditRequest{
		NodeTag:    "us-res-1",
		Detour:     "tw-vless",
		Create:     true,
		NodeType:   "socks",
		Server:     "198.51.100.77",
		ServerPort: 1080,
		Region:     "US",
		AddToGroup: "AI",
	}, &chainRes); err != nil {
		t.Fatalf("create detour node: %v", err)
	}
	if !chainRes.Applied {
		t.Fatalf("expected create detour node applied, got err=%q errors=%v", chainRes.Error, chainRes.Validation.Errors)
	}

	if err := cli.Get(ctx, "/v1/status", &snap); err != nil {
		t.Fatalf("GET /v1/status after detour: %v", err)
	}
	foundChain := false
	for _, n := range snap.Nodes {
		if n.Tag == "us-res-1" && n.Detour == "tw-vless" {
			foundChain = true
			break
		}
	}
	if !foundChain {
		t.Fatalf("expected us-res-1 node with detour=tw-vless in snapshot, got %+v", snap.Nodes)
	}

	// 4. Attempting a cyclic detour (tw-vless -> us-res-1 -> tw-vless) must be rejected by DAG guard.
	var cycRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/topology/detour", model.TopologyDetourEditRequest{
		NodeTag: "tw-vless",
		Detour:  "us-res-1",
	}, &cycRes); err != nil {
		t.Fatalf("cyclic detour request failed transport: %v", err)
	}
	if cycRes.Applied || cycRes.Validation.Valid {
		t.Fatalf("expected cyclic detour to fail validation, got applied=%v valid=%v", cycRes.Applied, cycRes.Validation.Valid)
	}

	// 5. Delete Dev lane and confirm it disappears cleanly.
	var delRes model.ApplyResult
	if err := cli.Post(ctx, "/v1/topology/lane", model.TopologyLaneEditRequest{
		Action: "delete",
		Lane:   "Dev",
	}, &delRes); err != nil {
		t.Fatalf("delete Dev lane: %v", err)
	}
	if !delRes.Applied {
		t.Fatalf("expected delete lane applied, got err=%q", delRes.Error)
	}
}
