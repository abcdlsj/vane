package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/model"
)

func TestVaneCLIEndToEndIsolated(t *testing.T) {
	dir := t.TempDir()
	sockPath := fmt.Sprintf("/tmp/vane-e2e-%d.sock", time.Now().UnixNano())
	t.Cleanup(func() { _ = os.Remove(sockPath) })
	sock := "unix://" + sockPath

	d, err := daemon.New(daemon.Options{
		DataDir:  dir,
		Endpoint: sock,
		Isolated: true,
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

	// Build CLI binary into temp dir so test is self-contained
	cliBin := filepath.Join(dir, "vane")
	build := exec.Command("go", "build", "-o", cliBin, "../../cmd/vane")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build vane cli: %v\n%s", err, string(out))
	}

	runCLI := func(args ...string) []byte {
		t.Helper()
		full := append([]string{"--socket", sock}, args...)
		cmd := exec.Command(cliBin, full...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("vane %v failed: %v\n%s", args, err, string(out))
		}
		return out
	}

	// 1. status --json
	var snap model.TopologySnapshot
	if err := json.Unmarshal(runCLI("status", "--json"), &snap); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	if snap.Mode != model.ModeSimulated || snap.Revision != 1 {
		t.Fatalf("unexpected status: %+v", snap)
	}

	// 2. switch PROXY hk-vless
	runCLI("switch", "PROXY", "hk-vless", "--json")

	// 3. trace api.github.com --json
	var tr model.TraceResult
	if err := json.Unmarshal(runCLI("trace", "api.github.com", "--json"), &tr); err != nil {
		t.Fatalf("unmarshal trace: %v", err)
	}
	if tr.Exit != "hk-vless" || tr.TotalMs <= 0 {
		t.Fatalf("expected trace via hk-vless, got: %+v", tr)
	}

	// 4. bench --json
	var bench model.BenchmarkReport
	if err := json.Unmarshal(runCLI("bench", "--json"), &bench); err != nil {
		t.Fatalf("unmarshal bench: %v", err)
	}
	if len(bench.Results) < 3 {
		t.Fatalf("expected benchmark results, got %d", len(bench.Results))
	}

	// 5. doctor --json
	var doc model.DoctorReport
	if err := json.Unmarshal(runCLI("doctor", "--json"), &doc); err != nil {
		t.Fatalf("unmarshal doctor: %v", err)
	}
	if len(doc.Checks) < 5 {
		t.Fatalf("expected >= 5 doctor invariant checks, got %d", len(doc.Checks))
	}

	// 6. scene office + history --json + events --json
	runCLI("scene", "office", "--json")
	var revs []model.RevisionRecord
	if err := json.Unmarshal(runCLI("history", "--json"), &revs); err != nil {
		t.Fatalf("unmarshal history: %v", err)
	}
	if len(revs) < 2 {
		t.Fatalf("expected >= 2 revisions after scene switch, got %d", len(revs))
	}

	var evts []model.EventRecord
	if err := json.Unmarshal(runCLI("events", "--json"), &evts); err != nil {
		t.Fatalf("unmarshal events: %v", err)
	}
	if len(evts) == 0 {
		t.Fatal("expected operational events recorded")
	}
}
