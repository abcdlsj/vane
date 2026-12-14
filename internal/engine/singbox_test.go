package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/model"
)

func TestSingBoxEngineLiveParallelLifecycle(t *testing.T) {
	bin := FindSingBoxBinary("")
	if bin == "" {
		t.Skip("sing-box binary not available")
	}

	// Spin up a local loopback HTTP target so we can verify real proxy forwarding
	// through sing-box mixed-in without touching external networks or host proxy settings.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("vane-direct-ok"))
	}))
	defer ts.Close()

	cfg := config.DefaultConfig()
	cfg.Base.SystemProxy = false
	cfg.Base.TUN.Enabled = false
	cfg.Base.MixedPort = 18890
	cfg.Base.ClashAPI = "127.0.0.1:19890"
	// Keep rules local-only (no remote rule_set download needed for offline unit test)
	cfg.Rules = []model.RuleConfig{
		{Type: "ip_cidr", Values: []string{"127.0.0.0/8"}, Outbound: "DIRECT"},
		{Type: "final", Outbound: "DIRECT"},
	}

	compiled := config.Compile(cfg, "home", "")
	if !compiled.Valid {
		t.Fatalf("compile failed: %v", compiled.Errors)
	}

	eng := NewSingBoxEngine(bin, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := eng.Start(ctx, cfg, compiled.CompiledJSON); err != nil {
		t.Fatalf("SingBoxEngine.Start: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	if err := eng.ProbeAlive(ctx); err != nil {
		t.Fatalf("ProbeAlive failed: %v", err)
	}

	// Verify real HTTP proxy forwarding through sing-box mixed-in -> DIRECT -> local httptest server
	proxyURL, _ := url.Parse("http://127.0.0.1:18890")
	cli := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			DialContext: (&net.Dialer{
				Timeout: 3 * time.Second,
			}).DialContext,
		},
		Timeout: 5 * time.Second,
	}
	resp, err := cli.Get(ts.URL)
	if err != nil {
		t.Fatalf("HTTP GET via sing-box mixed proxy failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 via mixed proxy, got %d", resp.StatusCode)
	}

	// Verify zero-downtime group switch via real Clash API
	if err := eng.SwitchGroup(ctx, "PROXY", "DIRECT"); err != nil {
		t.Fatalf("SwitchGroup via Clash API failed: %v", err)
	}
	if got := eng.GroupSelections()["PROXY"]; got != "DIRECT" {
		t.Fatalf("expected PROXY selection DIRECT, got %q", got)
	}

	// Wait briefly for /traffic stream to deliver at least one telemetry sample
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, _, _, _, series := eng.TrafficStats()
		if len(series) > 0 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	_, _, _, _, series := eng.TrafficStats()
	if len(series) == 0 {
		t.Fatalf("expected at least 1 real /traffic telemetry sample from sing-box")
	}
}

func TestStripANSIAndOmitBusyTUNInterfaceName(t *testing.T) {
	raw := "\x1b[33mWARN\x1b[0m[0000] test \x1b[31mFATAL\x1b[0m[0000] configure tun interface: Connect: resource busy"
	want := "WARN[0000] test FATAL[0000] configure tun interface: Connect: resource busy"
	if got := stripANSI(raw); got != want {
		t.Fatalf("stripANSI mismatch:\ngot:  %q\nwant: %q", got, want)
	}

	p := filepath.Join(t.TempDir(), "sing-box.json")
	src := `{"inbounds":[{"type":"mixed","tag":"mixed-in"},{"type":"tun","tag":"tun-in","interface_name":"utun1500"}]}`
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := omitTUNInterfaceName(p); err != nil {
		t.Fatalf("omitTUNInterfaceName: %v", err)
	}
	after, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), "interface_name") {
		t.Fatalf("expected interface_name to be removed, got: %s", string(after))
	}
	if !strings.Contains(string(after), `"tun-in"`) {
		t.Fatalf("expected tun-in to remain, got: %s", string(after))
	}
}

func TestRotatingLogWriterCapsSize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sing-box.log")
	w, err := newRotatingLogWriter(p, 64)
	if err != nil {
		t.Fatalf("newRotatingLogWriter: %v", err)
	}
	defer w.Close()

	chunk := []byte("0123456789abcdef0123456789abcdef\n") // 33 bytes
	for i := 0; i < 4; i++ {
		if _, err := w.Write(chunk); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	cur, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat active log: %v", err)
	}
	bak, err := os.Stat(p + ".1")
	if err != nil {
		t.Fatalf("expected rotated backup log: %v", err)
	}
	if cur.Size() > 64 || bak.Size() > 64 {
		t.Fatalf("expected both active (%d) and backup (%d) <= 64 bytes", cur.Size(), bak.Size())
	}
}
