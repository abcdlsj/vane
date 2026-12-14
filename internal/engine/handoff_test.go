//go:build !windows

package engine

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/model"
)

func TestHandoffStateOneShotAndExpiry(t *testing.T) {
	dir := t.TempDir()
	st := handoffState{
		PID:          os.Getpid(),
		BinPath:      "/usr/local/libexec/vane/sing-box",
		BinSHA256:    "abc123",
		ConfigSHA256: "def456",
		ClashAddr:    "127.0.0.1:19090",
		TUNEnabled:   true,
		CreatedAt:    time.Now().Unix(),
	}
	if err := writeHandoffState(dir, st); err != nil {
		t.Fatalf("writeHandoffState: %v", err)
	}
	got := consumeHandoffState(dir)
	if got == nil || got.PID != st.PID || got.BinSHA256 != st.BinSHA256 {
		t.Fatalf("unexpected handoff state: %+v", got)
	}
	// Second consume must be nil (one-shot).
	if again := consumeHandoffState(dir); again != nil {
		t.Fatalf("expected second consume to return nil, got %+v", again)
	}

	// Expired handoff state must be ignored.
	st.CreatedAt = time.Now().Add(-2 * handoffMaxAge).Unix()
	if err := writeHandoffState(dir, st); err != nil {
		t.Fatalf("write expired handoff: %v", err)
	}
	if expired := consumeHandoffState(dir); expired != nil {
		t.Fatalf("expected expired handoff to return nil, got %+v", expired)
	}
}

func writeFakeSingBoxScript(t *testing.T, dir string, port int) string {
	t.Helper()
	bin := filepath.Join(dir, "fake-sing-box")
	// Uses python3 to serve a minimal Clash API /version endpoint and handle SIGINT cleanly.
	script := fmt.Sprintf(`#!/usr/bin/env bash
set -e
if [[ "$1" == "check" ]]; then
  exit 0
fi
if [[ "$1" == "version" ]]; then
  echo "sing-box version 1.11.4-test"
  exit 0
fi
exec python3 -u -c '
import http.server, signal, sys

class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        if self.path == "/version":
            self.wfile.write(b"{\"version\":\"1.11.4\"}")
        elif self.path == "/connections":
            self.wfile.write(b"{\"memory\":1048576,\"connections\":[]}")
        elif self.path == "/proxies":
            self.wfile.write(b"{\"proxies\":{}}")
        else:
            self.wfile.write(b"{}")
    def log_message(self, *args):
        pass

srv = http.server.HTTPServer(("127.0.0.1", %d), H)
def stop(*_):
    sys.exit(0)
signal.signal(signal.SIGINT, stop)
signal.signal(signal.SIGTERM, stop)
srv.serve_forever()
'
`, port)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake sing-box: %v", err)
	}
	return bin
}

func allocFreeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("alloc port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestSingBoxEngineZeroDowntimeHandoffAdoptAndSwap(t *testing.T) {
	workDir := t.TempDir()
	port := allocFreeLoopbackPort(t)
	clashAddr := fmt.Sprintf("127.0.0.1:%d", port)
	fakeBin := writeFakeSingBoxScript(t, workDir, port)

	cfg := model.VaneConfig{
		Base: model.BaseConfig{ClashAPI: clashAddr},
	}
	compiled1 := `{"log":{"level":"info"},"tag":"v1"}`

	// 1. Start engine #1
	eng1 := NewSingBoxEngine(fakeBin, workDir)
	ctx := context.Background()
	if err := eng1.Start(ctx, cfg, compiled1); err != nil {
		t.Fatalf("eng1.Start: %v", err)
	}
	if eng1.cmd == nil || eng1.cmd.Process == nil {
		t.Fatalf("expected eng1 to own a spawned process")
	}
	pid1 := eng1.cmd.Process.Pid

	// 2. Detach for handoff — PID1 must remain alive!
	if err := eng1.DetachForHandoff(); err != nil {
		t.Fatalf("DetachForHandoff: %v", err)
	}
	if !isProcessAlive(pid1) {
		t.Fatalf("expected pid %d to stay alive after DetachForHandoff", pid1)
	}

	// 3. Start engine #2 with identical binary + compiled config -> MUST adopt PID1 (0ms drop)
	eng2 := NewSingBoxEngine(fakeBin, workDir)
	if err := eng2.Start(ctx, cfg, compiled1); err != nil {
		t.Fatalf("eng2.Start (adopt): %v", err)
	}
	defer func() { _ = eng2.Stop() }()

	if eng2.adoptedPID != pid1 {
		t.Fatalf("expected eng2 to adopt pid %d, got adoptedPID=%d cmd=%v", pid1, eng2.adoptedPID, eng2.cmd)
	}
	if !isProcessAlive(pid1) {
		t.Fatalf("adopted pid %d is not alive", pid1)
	}

	// 4. Detach engine #2 and start engine #3 with CHANGED config -> MUST replace PID1 with a new PID
	if err := eng2.DetachForHandoff(); err != nil {
		t.Fatalf("eng2.DetachForHandoff: %v", err)
	}
	compiled2 := `{"log":{"level":"warn"},"tag":"v2"}`
	eng3 := NewSingBoxEngine(fakeBin, workDir)
	if err := eng3.Start(ctx, cfg, compiled2); err != nil {
		t.Fatalf("eng3.Start (config changed): %v", err)
	}
	defer func() { _ = eng3.Stop() }()

	if eng3.cmd == nil || eng3.cmd.Process == nil {
		t.Fatalf("expected eng3 to spawn a new process when config changed")
	}
	if eng3.cmd.Process.Pid == pid1 {
		t.Fatalf("expected new PID when config changed, still got %d", pid1)
	}
	if isProcessAlive(pid1) {
		t.Fatalf("expected old pid %d to be terminated after config-changed swap", pid1)
	}
}
