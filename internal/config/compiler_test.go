package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDefaultConfigCompilesValidSingBoxJSON(t *testing.T) {
	cfg := DefaultConfig()
	res := Compile(cfg, "home", "")
	if !res.Valid {
		t.Fatalf("expected valid default config, got errors: %v", res.Errors)
	}
	for _, inv := range res.Invariants {
		if !inv.Passed {
			t.Fatalf("expected invariant %q to pass, got: %s", inv.Name, inv.Message)
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.CompiledJSON), &parsed); err != nil {
		t.Fatalf("compiled json invalid: %v", err)
	}
	for _, key := range []string{"dns", "inbounds", "outbounds", "route", "experimental"} {
		if _, ok := parsed[key]; !ok {
			t.Fatalf("expected key %q in compiled sing-box config", key)
		}
	}
}

func TestInvariantsCatchOverlapMissingUTLSAndBadWildcard(t *testing.T) {
	cfg := DefaultConfig()
	// 1. Overlap with forbidden 198.18.0.0/16 (aTrust)
	cfg.Base.TUN.FakeIPInet4Pool = "198.18.0.1/16"
	// 2. Strip uTLS fingerprint on Reality node
	cfg.Nodes[0].Fingerprint = ""
	// 3. Invalid partial-label wildcard
	cfg.Base.DNS.FakeIPFilter = append(cfg.Base.DNS.FakeIPFilter, "uat-*.example.com")

	res := Compile(cfg, "home", "")
	if res.Valid {
		t.Fatal("expected invalid config when invariants are violated")
	}

	failed := map[string]bool{}
	for _, inv := range res.Invariants {
		if !inv.Passed {
			failed[inv.Name] = true
		}
	}
	for _, expected := range []string{"tun-cidr-isolation", "reality-utls-fingerprint", "fake-ip-filter-syntax"} {
		if !failed[expected] {
			t.Fatalf("expected invariant %q to fail, failed=%v", expected, failed)
		}
	}
}

func TestUnifiedDiffHighlightsChanges(t *testing.T) {
	cfgA := DefaultConfig()
	resA := Compile(cfgA, "home", "")

	cfgB := DefaultConfig()
	cfgB.Base.MixedPort = 17899
	resB := Compile(cfgB, "home", resA.CompiledJSON)

	if !strings.Contains(resB.Diff, "17890") || !strings.Contains(resB.Diff, "17899") {
		t.Fatalf("expected diff to mention port change, got:\n%s", resB.Diff)
	}
}
