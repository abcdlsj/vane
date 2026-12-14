//go:build darwin

package main

import (
	"strings"
	"testing"
)

func TestRenderLaunchAgentPlist(t *testing.T) {
	got := renderLaunchAgentPlist("/Applications/Vane.app/Contents/MacOS/Vane")
	for _, want := range []string{
		"<string>com.abcdlsj.vane</string>",
		"<string>/Applications/Vane.app/Contents/MacOS/Vane</string>",
		"<key>RunAtLoad</key>",
		"<true/>",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plist missing %q:\n%s", want, got)
		}
	}
}
