package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRefreshSubscriptionPreservesSettingsAndMergesNodes(t *testing.T) {
	subYAML := `mixed-port: 7890
proxies:
  - name: JP-Sub-01
    type: hysteria2
    server: jp-sub.example.com
    port: 443
    password: secret
    sni: jp-sub.example.com
  - name: SG-Sub-02
    type: trojan
    server: sg-sub.example.com
    port: 443
    password: secret
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - JP-Sub-01
      - SG-Sub-02
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte(subYAML))
	}))
	defer srv.Close()

	d, err := New(Options{
		DataDir:  t.TempDir(),
		Isolated: true,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	ctx := context.Background()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer d.Stop()

	res, err := d.RefreshSubscription(ctx, srv.URL)
	if err != nil {
		t.Fatalf("RefreshSubscription: %v", err)
	}
	if !res.Apply.Applied {
		t.Fatalf("expected Applied=true, got %+v", res.Apply)
	}
	if res.NodeCount != 2 {
		t.Fatalf("expected 2 nodes, got %d", res.NodeCount)
	}

	d.mu.RLock()
	gotProviders := d.cfg.Providers
	gotNodes := d.cfg.Nodes
	d.mu.RUnlock()
	if len(gotProviders) == 0 || gotProviders[0].URL != srv.URL {
		t.Fatalf("expected provider URL persisted, got %+v", gotProviders)
	}
	if len(gotNodes) != 2 || gotNodes[0].Tag != "JP-Sub-01" {
		t.Fatalf("expected refreshed nodes, got %+v", gotNodes)
	}
}
