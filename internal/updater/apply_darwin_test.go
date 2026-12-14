//go:build darwin

package updater

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectAppBundlePath(t *testing.T) {
	if dir, ok := inspectAppBundlePath("/Volumes/Vane/Vane.app/Contents/MacOS/Vane"); ok || dir != "" {
		t.Fatalf("expected DMG path to be rejected, got dir=%q ok=%v", dir, ok)
	}

	tmp := t.TempDir()
	devExe := filepath.Join(tmp, "Vane.dev.app", "Contents", "MacOS", "Vane")
	if err := os.MkdirAll(filepath.Dir(devExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(devExe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if dir, ok := inspectAppBundlePath(devExe); ok || dir != "" {
		t.Fatalf("expected .dev.app bundle to be rejected, got dir=%q ok=%v", dir, ok)
	}

	exe := filepath.Join(tmp, "Vane.app", "Contents", "MacOS", "Vane")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	appDir, ok := inspectAppBundlePath(exe)
	if !ok || filepath.Base(appDir) != "Vane.app" {
		t.Fatalf("expected writable Vane.app bundle, got dir=%q ok=%v", appDir, ok)
	}
}
