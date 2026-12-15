//go:build !windows

package engine

import (
	"slices"
	"testing"
)

func TestIsVaneManagedSingBoxPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/usr/local/libexec/vane/sing-box", true},
		{"/Applications/Vane.app/Contents/Resources/sing-box", true},
		{"/opt/homebrew/bin/sing-box", false},
		{"/usr/local/bin/sing-box", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isVaneManagedSingBoxPath(tc.path); got != tc.want {
			t.Errorf("isVaneManagedSingBoxPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestParseOrphanSingBoxPIDs(t *testing.T) {
	psOut := `
  100 /usr/local/libexec/vane/vaned --data-dir /Users/u/.config/vane
  201 /usr/local/libexec/vane/sing-box run -c /Users/u/.config/vane/state/runtime/sing-box.json -D /Users/u/.config/vane/state/runtime
  202 /usr/local/libexec/vane/sing-box run -c /Users/u/Library/Application Support/Vane/runtime/sing-box.json -D /Users/u/Library/Application Support/Vane/runtime
  303 /opt/homebrew/bin/sing-box run -c /Users/u/custom/sing-box.json
  404 /Applications/Clash Party.app/Contents/Resources/sidecar/mihomo-smart -d /Users/u/mihomo
`
	got := parseOrphanSingBoxPIDs(
		psOut,
		"/usr/local/libexec/vane/sing-box",
		"/Users/u/.config/vane/state/runtime/sing-box.json",
		100,
	)
	want := []int{201, 202}
	if !slices.Equal(got, want) {
		t.Fatalf("parseOrphanSingBoxPIDs() = %v, want %v", got, want)
	}

	// Non-Vane binary path must only match exact cfgPath, never other sing-box processes.
	got2 := parseOrphanSingBoxPIDs(
		psOut,
		"/opt/homebrew/bin/sing-box",
		"/Users/u/.config/vane/state/runtime/sing-box.json",
		100,
	)
	want2 := []int{201}
	if !slices.Equal(got2, want2) {
		t.Fatalf("parseOrphanSingBoxPIDs(homebrew) = %v, want %v", got2, want2)
	}
}
