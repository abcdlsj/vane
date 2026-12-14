//go:build darwin

package daemon

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCodesignAuthority(t *testing.T) {
	signed := `Executable=/Applications/Vane.app/Contents/MacOS/Vane
Identifier=com.abcdlsj.vane
Format=app bundle with Mach-O thin (arm64)
Authority=Local Codesign Identity
Authority=Local Root CA
`
	if got := parseCodesignAuthority(signed); got != "Local Codesign Identity" {
		t.Fatalf("expected Local Codesign Identity, got %q", got)
	}

	adhoc := `Executable=/Applications/Vane.app/Contents/MacOS/Vane
Identifier=com.abcdlsj.vane
Signature=adhoc
`
	if got := parseCodesignAuthority(adhoc); got != "" {
		t.Fatalf("expected empty authority for adhoc, got %q", got)
	}
}

func TestResolveAllowedBundlePathRejectsOutsideApplications(t *testing.T) {
	tmp := t.TempDir()
	evil := filepath.Join(tmp, "Vane.app")
	if err := os.MkdirAll(evil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveAllowedBundlePath(evil); err == nil {
		t.Fatalf("expected bundle outside /Applications to be rejected")
	}
}

func TestResolveBundleResourceBinaryRejectsSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	bundle := filepath.Join(tmp, "Vane.app")
	resDir := filepath.Join(bundle, "Contents", "Resources")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(tmp, "evil-bin")
	if err := os.WriteFile(outside, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(resDir, "vaned")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveBundleResourceBinary(bundle, filepath.Join("Contents", "Resources", "vaned")); err == nil {
		t.Fatalf("expected symlink escaping bundle to be rejected")
	}
}

func TestDaemonInfoAndSelfUpgradeRequiresPrivilege(t *testing.T) {
	d, err := New(Options{
		Version:  "0.9.9-test",
		DataDir:  t.TempDir(),
		Isolated: true,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	defer func() { _ = d.Stop() }()

	info := d.Info()
	if info.Version != "0.9.9-test" {
		t.Fatalf("unexpected version: %q", info.Version)
	}
	if info.BinarySHA256 == "" {
		t.Fatalf("expected non-empty BinarySHA256")
	}
	if info.SelfUpgradeReady {
		t.Fatalf("expected SelfUpgradeReady=false in unprivileged test daemon")
	}

	resp, code := d.SelfUpgrade(UpgradeRequest{})
	if code != http.StatusForbidden || !resp.RequiresAdminAuth {
		t.Fatalf("expected 403 RequiresAdminAuth, got code=%d resp=%+v", code, resp)
	}
}
