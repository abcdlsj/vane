//go:build darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/engine"
	"github.com/abcdlsj/vane/internal/ipc"
)

const (
	tunServiceLabel      = "com.abcdlsj.vaned"
	tunServicePlistPath  = "/Library/LaunchDaemons/com.abcdlsj.vaned.plist"
	tunServiceInstallDir = "/usr/local/libexec/vane"
	tunServiceSocketPath = "/var/run/vane/vaned.sock"
	tunServiceEndpoint   = "unix://" + tunServiceSocketPath
)

var errTUNServiceCancelled = errors.New("administrator authorization cancelled")

type TUNServiceStatus struct {
	Supported        bool   `json:"supported"`
	Installed        bool   `json:"installed"`
	Running          bool   `json:"running"`
	Attached         bool   `json:"attached"`
	UpdateAvailable  bool   `json:"update_available"`
	SelfUpgradeReady bool   `json:"self_upgrade_ready"`
	RunningVersion   string `json:"running_version,omitempty"`
	BundledVersion   string `json:"bundled_version,omitempty"`
	PlistPath        string `json:"plist_path,omitempty"`
	SocketPath       string `json:"socket_path,omitempty"`
}

func currentAppBundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		resolved = exe
	}
	macosDir := filepath.Dir(resolved)
	contentsDir := filepath.Dir(macosDir)
	appDir := filepath.Dir(contentsDir)
	if filepath.Base(macosDir) != "MacOS" || filepath.Base(contentsDir) != "Contents" || !strings.HasSuffix(appDir, ".app") {
		return ""
	}
	return appDir
}

func resolveBundledResourceBinary(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exeDir := filepath.Dir(exe)
	for _, c := range []string{
		filepath.Join(exeDir, "..", "Resources", name),
		filepath.Join(exeDir, name),
	} {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

func bundledBinaryDiffers(bundledPath, targetSHA, installedFallbackPath string) bool {
	if bundledPath == "" {
		return false
	}
	bundledSHA, err := engine.FileSHA256(bundledPath)
	if err != nil || bundledSHA == "" {
		return false
	}
	if targetSHA != "" {
		return bundledSHA != targetSHA
	}
	if installedFallbackPath != "" {
		if instSHA, err := engine.FileSHA256(installedFallbackPath); err == nil && instSHA != "" {
			return bundledSHA != instSHA
		}
	}
	return false
}

func probeTUNServiceStatus(ctx context.Context, attached bool) TUNServiceStatus {
	st := TUNServiceStatus{
		Supported:      true,
		BundledVersion: version,
		PlistPath:      tunServicePlistPath,
		SocketPath:     tunServiceSocketPath,
		Attached:       attached,
	}
	if _, err := os.Stat(tunServicePlistPath); err == nil {
		st.Installed = true
	}
	bundledVaned := resolveBundledResourceBinary("vaned")
	bundledSingBox := resolveBundledResourceBinary("sing-box")
	if _, err := os.Stat(tunServiceSocketPath); err == nil {
		probeCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		defer cancel()
		cli := ipc.NewClient(tunServiceEndpoint)
		var info daemon.DaemonInfo
		if err := cli.Get(probeCtx, "/v1/daemon/info", &info); err == nil && info.BinarySHA256 != "" {
			st.Running = true
			st.RunningVersion = info.Version
			st.SelfUpgradeReady = info.SelfUpgradeReady
			if bundledBinaryDiffers(bundledVaned, info.BinarySHA256, filepath.Join(tunServiceInstallDir, "vaned")) ||
				bundledBinaryDiffers(bundledSingBox, info.SingBoxSHA256, filepath.Join(tunServiceInstallDir, "sing-box")) {
				st.UpdateAvailable = true
			}
		} else {
			var out map[string]any
			if err := cli.Get(probeCtx, "/v1/status", &out); err == nil {
				st.Running = true
				// Older vaned without /v1/daemon/info: compare bundled vs installed files on disk.
				if bundledBinaryDiffers(bundledVaned, "", filepath.Join(tunServiceInstallDir, "vaned")) ||
					bundledBinaryDiffers(bundledSingBox, "", filepath.Join(tunServiceInstallDir, "sing-box")) {
					st.UpdateAvailable = true
				}
			}
		}
	}
	return st
}

func trySilentTUNServiceUpgrade(ctx context.Context) (upgraded bool, err error) {
	bundledVaned := resolveBundledResourceBinary("vaned")
	if bundledVaned == "" {
		return false, nil
	}
	wantVanedSHA, err := engine.FileSHA256(bundledVaned)
	if err != nil {
		return false, err
	}
	var wantSingBoxSHA string
	if bundledSB := resolveBundledResourceBinary("sing-box"); bundledSB != "" {
		wantSingBoxSHA, _ = engine.FileSHA256(bundledSB)
	}

	cli := ipc.NewClient(tunServiceEndpoint)
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var resp daemon.UpgradeResponse
	if err := cli.Post(reqCtx, "/v1/daemon/upgrade", daemon.UpgradeRequest{
		AppBundlePath: currentAppBundlePath(),
	}, &resp); err != nil {
		return false, err
	}
	if resp.UpToDate || !resp.Upgraded {
		return false, nil
	}

	// Wait past vaned's 60ms response flush window before polling for the new image.
	select {
	case <-ctx.Done():
		return true, ctx.Err()
	case <-time.After(140 * time.Millisecond):
	}
	if err := waitForTUNServiceUpgraded(ctx, wantVanedSHA, wantSingBoxSHA, 8*time.Second); err != nil {
		return true, err
	}
	return true, nil
}

func waitForTUNServiceUpgraded(ctx context.Context, wantVanedSHA, wantSingBoxSHA string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	cli := ipc.NewClient(tunServiceEndpoint)
	for time.Now().Before(deadline) {
		probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		var info daemon.DaemonInfo
		err := cli.Get(probeCtx, "/v1/daemon/info", &info)
		cancel()
		if err == nil && info.BinarySHA256 != "" {
			vanedOK := wantVanedSHA == "" || info.BinarySHA256 == wantVanedSHA
			sbOK := wantSingBoxSHA == "" || info.SingBoxSHA256 == "" || info.SingBoxSHA256 == wantSingBoxSHA
			if vanedOK && sbOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return fmt.Errorf("timed out waiting for %s upgrade to complete", tunServiceLabel)
}

func resolveVanedBinary() (string, error) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "Resources", "vaned"),
			filepath.Join(exeDir, "vaned"),
		)
	}
	candidates = append(candidates, filepath.Join(tunServiceInstallDir, "vaned"))
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if abs, err := filepath.Abs(c); err == nil {
				return abs, nil
			}
			return c, nil
		}
	}
	if p, err := exec.LookPath("vaned"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("vaned binary not found inside Vane.app bundle or PATH")
}

func resolveSingBoxBinaryForService(explicit string) (string, error) {
	candidates := []string{}
	if explicit != "" {
		candidates = append(candidates, explicit)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "Resources", "sing-box"),
			filepath.Join(exeDir, "sing-box"),
		)
	}
	candidates = append(candidates,
		"/opt/homebrew/bin/sing-box",
		"/usr/local/bin/sing-box",
		filepath.Join(tunServiceInstallDir, "sing-box"),
	)
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if abs, err := filepath.Abs(c); err == nil {
				return abs, nil
			}
			return c, nil
		}
	}
	if p, err := exec.LookPath("sing-box"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("sing-box binary not found inside Vane.app bundle or PATH")
}

func resolveDataDirForService(explicit string) (string, error) {
	if explicit != "" {
		return filepath.Abs(explicit)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Vane"), nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func buildTUNServicePlist(installDir, dataDir string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s/vaned</string>
    <string>--data-dir</string>
    <string>%s</string>
    <string>--socket</string>
    <string>%s</string>
    <string>--sing-box</string>
    <string>%s/sing-box</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/var/log/vane/vaned.log</string>
  <key>StandardErrorPath</key>
  <string>/var/log/vane/vaned.err.log</string>
</dict>
</plist>
`, tunServiceLabel, installDir, dataDir, tunServiceEndpoint, installDir)
}

func buildTUNServiceStopLines() []string {
	// Anchor to argv[0] so pkill/pgrep only matches the installed vaned/sing-box
	// binaries and never kills the parent osascript / sh -c process whose argv
	// contains the install script text itself.
	pattern := fmt.Sprintf("^%s/(vaned|sing-box)([[:space:]]|$)", tunServiceInstallDir)
	return []string{
		fmt.Sprintf("launchctl bootout system %s 2>/dev/null || true", shellQuote(tunServicePlistPath)),
		fmt.Sprintf("launchctl bootout system/%s 2>/dev/null || true", tunServiceLabel),
		fmt.Sprintf("pkill -TERM -f %s 2>/dev/null || true", shellQuote(pattern)),
		fmt.Sprintf("for _ in 1 2 3 4 5 6 7 8 9 10; do pgrep -f %s >/dev/null 2>&1 || break; sleep 0.15; done", shellQuote(pattern)),
		fmt.Sprintf("pkill -KILL -f %s 2>/dev/null || true", shellQuote(pattern)),
	}
}

func buildTUNServiceInstallScript(vanedSrc, singBoxSrc, dataDir, realUser string) string {
	plist := buildTUNServicePlist(tunServiceInstallDir, dataDir)
	lines := []string{
		"set -euo pipefail",
	}
	lines = append(lines, buildTUNServiceStopLines()...)
	lines = append(lines,
		fmt.Sprintf("mkdir -p %s /var/run/vane /var/log/vane %s", shellQuote(tunServiceInstallDir), shellQuote(dataDir)),
		fmt.Sprintf("chown -R %s:staff %s", shellQuote(realUser), shellQuote(dataDir)),
		fmt.Sprintf("install -m 755 %s %s", shellQuote(vanedSrc), shellQuote(filepath.Join(tunServiceInstallDir, "vaned"))),
		fmt.Sprintf("install -m 755 %s %s", shellQuote(singBoxSrc), shellQuote(filepath.Join(tunServiceInstallDir, "sing-box"))),
		fmt.Sprintf("cat > %s <<'VANE_PLIST_EOF'\n%sVANE_PLIST_EOF", shellQuote(tunServicePlistPath), plist),
		fmt.Sprintf("chmod 644 %s", shellQuote(tunServicePlistPath)),
		fmt.Sprintf("chown root:wheel %s", shellQuote(tunServicePlistPath)),
		fmt.Sprintf("launchctl bootstrap system %s", shellQuote(tunServicePlistPath)),
		fmt.Sprintf("launchctl enable system/%s", tunServiceLabel),
	)
	return strings.Join(lines, "\n")
}

func buildTUNServiceUninstallScript() string {
	lines := []string{
		"set -euo pipefail",
	}
	lines = append(lines, buildTUNServiceStopLines()...)
	lines = append(lines,
		fmt.Sprintf("rm -f %s %s", shellQuote(tunServicePlistPath), shellQuote(tunServiceSocketPath)),
		fmt.Sprintf("rm -rf %s", shellQuote(tunServiceInstallDir)),
	)
	return strings.Join(lines, "\n")
}

func runPrivilegedShellScript(ctx context.Context, script, prompt string) error {
	// Pass the shell script as argv[1] to osascript so quotes/newlines inside
	// the script never need AppleScript escaping.
	appleScript := fmt.Sprintf(
		`on run argv
do shell script (item 1 of argv) with administrator privileges with prompt %q
end run`,
		prompt,
	)
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", appleScript, "--", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "User canceled") || strings.Contains(msg, "(-128)") {
			return errTUNServiceCancelled
		}
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}

func installTUNService(ctx context.Context, explicitDataDir, explicitSingBox string) error {
	vanedSrc, err := resolveVanedBinary()
	if err != nil {
		return err
	}
	singBoxSrc, err := resolveSingBoxBinaryForService(explicitSingBox)
	if err != nil {
		return err
	}
	dataDir, err := resolveDataDirForService(explicitDataDir)
	if err != nil {
		return err
	}
	u, err := user.Current()
	if err != nil {
		return fmt.Errorf("resolve current user: %w", err)
	}
	script := buildTUNServiceInstallScript(vanedSrc, singBoxSrc, dataDir, u.Username)
	return runPrivilegedShellScript(
		ctx,
		script,
		"Vane needs administrator privileges to install the TUN background service.",
	)
}

func uninstallTUNService(ctx context.Context) error {
	script := buildTUNServiceUninstallScript()
	return runPrivilegedShellScript(
		ctx,
		script,
		"Vane needs administrator privileges to uninstall the TUN background service.",
	)
}

func waitForTUNServiceReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	cli := ipc.NewClient(tunServiceEndpoint)
	for time.Now().Before(deadline) {
		probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		var out map[string]any
		err := cli.Get(probeCtx, "/v1/status", &out)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return fmt.Errorf("timed out waiting for %s to start", tunServiceLabel)
}
