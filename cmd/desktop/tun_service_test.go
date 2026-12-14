//go:build darwin

package main

import (
	"strings"
	"testing"
)

func TestBuildTUNServiceInstallScript(t *testing.T) {
	script := buildTUNServiceInstallScript(
		"/Applications/Vane.app/Contents/Resources/vaned",
		"/Applications/Vane.app/Contents/Resources/sing-box",
		"/Users/alice/Library/Application Support/Vane",
		"alice",
	)

	checks := []string{
		"set -euo pipefail",
		"'/Users/alice/Library/Application Support/Vane'",
		"install -m 755 '/Applications/Vane.app/Contents/Resources/vaned' '/usr/local/libexec/vane/vaned'",
		"install -m 755 '/Applications/Vane.app/Contents/Resources/sing-box' '/usr/local/libexec/vane/sing-box'",
		"<string>com.abcdlsj.vaned</string>",
		"<string>unix:///var/run/vane/vaned.sock</string>",
		"launchctl bootout system '/Library/LaunchDaemons/com.abcdlsj.vaned.plist'",
		"pkill -TERM -f '^/usr/local/libexec/vane/(vaned|sing-box)([[:space:]]|$)'",
		"pkill -KILL -f '^/usr/local/libexec/vane/(vaned|sing-box)([[:space:]]|$)'",
		"launchctl bootstrap system '/Library/LaunchDaemons/com.abcdlsj.vaned.plist'",
		"launchctl enable system/com.abcdlsj.vaned",
	}
	for _, want := range checks {
		if !strings.Contains(script, want) {
			t.Errorf("install script missing %q\nscript:\n%s", want, script)
		}
	}
}

func TestBuildTUNServiceUninstallScript(t *testing.T) {
	script := buildTUNServiceUninstallScript()
	for _, want := range []string{
		"launchctl bootout system '/Library/LaunchDaemons/com.abcdlsj.vaned.plist'",
		"rm -f '/Library/LaunchDaemons/com.abcdlsj.vaned.plist' '/var/run/vane/vaned.sock'",
		"rm -rf '/usr/local/libexec/vane'",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("uninstall script missing %q", want)
		}
	}
}

func TestShellQuote(t *testing.T) {
	got := shellQuote("/Users/o'connor/Application Support/Vane")
	want := `'/Users/o'\''connor/Application Support/Vane'`
	if got != want {
		t.Fatalf("shellQuote mismatch: got %q, want %q", got, want)
	}
}
