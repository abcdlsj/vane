//go:build darwin

package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/abcdlsj/vane/internal/engine"
)

const (
	defaultApplicationsBundle = "/Applications/Vane.app"
	expectedAppBundleID       = "com.abcdlsj.vane"
	installedDaemonDir        = "/usr/local/libexec/vane"
)

var errRequiresAdminAuth = errors.New("self-upgrade requires administrator authorization")

func (d *Daemon) canSelfUpgrade() bool {
	if !d.opts.AllowSelfUpgrade || os.Geteuid() != 0 {
		return false
	}
	if d.execPath == "" || !strings.HasPrefix(d.execPath, installedDaemonDir+"/") {
		return false
	}
	return d.signingAuthority != ""
}

func detectSigningAuthority(path string) string {
	if path == "" {
		return ""
	}
	out, err := exec.Command("/usr/bin/codesign", "-dvv", path).CombinedOutput()
	if err != nil {
		return ""
	}
	return parseCodesignAuthority(string(out))
}

func parseCodesignAuthority(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "Signature=adhoc" {
			return ""
		}
		if strings.HasPrefix(trim, "Authority=") {
			auth := strings.TrimSpace(strings.TrimPrefix(trim, "Authority="))
			if auth != "" {
				return auth
			}
		}
	}
	return ""
}

func verifyCodeSignatureStrict(path string, deep bool) error {
	args := []string{"--verify", "--strict"}
	if deep {
		args = []string{"--verify", "--deep", "--strict"}
	}
	args = append(args, path)
	if out, err := exec.Command("/usr/bin/codesign", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("codesign verify %s: %s (%w)", filepath.Base(path), strings.TrimSpace(string(out)), err)
	}
	return nil
}

func resolveAllowedBundlePath(requested string) (string, error) {
	cand := strings.TrimSpace(requested)
	if cand == "" {
		cand = defaultApplicationsBundle
	}
	resolved, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return "", fmt.Errorf("resolve app bundle %q: %w", cand, err)
	}
	resolved = filepath.Clean(resolved)
	if !strings.HasPrefix(resolved, "/Applications/") || !strings.HasSuffix(resolved, ".app") {
		return "", fmt.Errorf("app bundle must reside under /Applications/*.app (got %q)", resolved)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("app bundle %q is not a directory", resolved)
	}
	return resolved, nil
}

func resolveBundleResourceBinary(bundleDir, relPath string) (string, error) {
	full := filepath.Join(bundleDir, relPath)
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	prefix := filepath.Clean(bundleDir) + string(filepath.Separator)
	if !strings.HasPrefix(resolved, prefix) {
		return "", fmt.Errorf("resource %q escapes bundle %q", relPath, bundleDir)
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("resource %q is not an executable file", relPath)
	}
	return resolved, nil
}

func verifyUpgradeBundle(bundlePath, selfAuthority string) (vanedSrc, singBoxSrc string, err error) {
	if selfAuthority == "" {
		return "", "", fmt.Errorf("%w: running daemon is ad-hoc signed", errRequiresAdminAuth)
	}
	resolvedBundle, err := resolveAllowedBundlePath(bundlePath)
	if err != nil {
		return "", "", err
	}
	plistPath := filepath.Join(resolvedBundle, "Contents", "Info.plist")
	out, err := exec.Command("/usr/libexec/PlistBuddy", "-c", "Print :CFBundleIdentifier", plistPath).Output()
	if err != nil {
		return "", "", fmt.Errorf("read Info.plist: %w", err)
	}
	if gotID := strings.TrimSpace(string(out)); gotID != expectedAppBundleID {
		return "", "", fmt.Errorf("bundle identifier mismatch: got %q, want %q", gotID, expectedAppBundleID)
	}

	vanedSrc, err = resolveBundleResourceBinary(resolvedBundle, filepath.Join("Contents", "Resources", "vaned"))
	if err != nil {
		return "", "", fmt.Errorf("bundled vaned: %w", err)
	}
	if err := verifyCodeSignatureStrict(resolvedBundle, true); err != nil {
		return "", "", fmt.Errorf("%w: %v", errRequiresAdminAuth, err)
	}
	if err := verifyCodeSignatureStrict(vanedSrc, false); err != nil {
		return "", "", fmt.Errorf("%w: %v", errRequiresAdminAuth, err)
	}
	if appAuth := detectSigningAuthority(resolvedBundle); appAuth != selfAuthority {
		return "", "", fmt.Errorf("%w: app signing authority %q does not match daemon %q", errRequiresAdminAuth, appAuth, selfAuthority)
	}
	if vanedAuth := detectSigningAuthority(vanedSrc); vanedAuth != selfAuthority {
		return "", "", fmt.Errorf("%w: vaned signing authority %q does not match daemon %q", errRequiresAdminAuth, vanedAuth, selfAuthority)
	}

	if candSB, err := resolveBundleResourceBinary(resolvedBundle, filepath.Join("Contents", "Resources", "sing-box")); err == nil {
		if err := verifyCodeSignatureStrict(candSB, false); err == nil && detectSigningAuthority(candSB) == selfAuthority {
			singBoxSrc = candSB
		}
	}
	return vanedSrc, singBoxSrc, nil
}

func atomicInstallBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	dir := filepath.Dir(dst)
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.new.%d", filepath.Base(dst), os.Getpid()))
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o755)
	_ = os.Chown(tmp, 0, 0)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// SelfUpgrade verifies the candidate Vane.app bundle, atomically installs the
// updated vaned (and sing-box if changed), and schedules an in-place execve()
// with sing-box handoff so active connections experience zero interruption.
func (d *Daemon) SelfUpgrade(req UpgradeRequest) (UpgradeResponse, int) {
	if !d.opts.AllowSelfUpgrade || os.Geteuid() != 0 {
		return UpgradeResponse{
			RequiresAdminAuth: true,
			Error:             "self-upgrade is only enabled on the privileged vaned LaunchDaemon",
		}, http.StatusForbidden
	}
	if d.execPath == "" || !strings.HasPrefix(d.execPath, installedDaemonDir+"/") {
		return UpgradeResponse{
			RequiresAdminAuth: true,
			Error:             "vaned is not running from " + installedDaemonDir,
		}, http.StatusForbidden
	}

	vanedSrc, singBoxSrc, err := verifyUpgradeBundle(req.AppBundlePath, d.signingAuthority)
	if err != nil {
		if errors.Is(err, errRequiresAdminAuth) {
			return UpgradeResponse{
				RequiresAdminAuth: true,
				Error:             err.Error(),
			}, http.StatusForbidden
		}
		return UpgradeResponse{Error: err.Error()}, http.StatusBadRequest
	}

	vanedSrcSHA, err := engine.FileSHA256(vanedSrc)
	if err != nil {
		return UpgradeResponse{Error: fmt.Sprintf("hash vaned: %v", err)}, http.StatusInternalServerError
	}
	needVaned := vanedSrcSHA != d.binarySHA256

	needSingBox := false
	if singBoxSrc != "" && d.singBoxPath != "" && strings.HasPrefix(d.singBoxPath, installedDaemonDir+"/") {
		if sbSHA, err := engine.FileSHA256(singBoxSrc); err == nil && sbSHA != d.singBoxSHA256 {
			needSingBox = true
		}
	}

	if !needVaned && !needSingBox {
		return UpgradeResponse{Upgraded: false, UpToDate: true}, http.StatusOK
	}

	if needVaned {
		if err := atomicInstallBinary(vanedSrc, d.execPath); err != nil {
			return UpgradeResponse{Error: fmt.Sprintf("install vaned: %v", err)}, http.StatusInternalServerError
		}
	}
	if needSingBox {
		if err := atomicInstallBinary(singBoxSrc, d.singBoxPath); err != nil {
			return UpgradeResponse{Error: fmt.Sprintf("install sing-box: %v", err)}, http.StatusInternalServerError
		}
	}

	go func(target string) {
		// Allow the HTTP 200 response to flush over the Unix socket before execve.
		time.Sleep(60 * time.Millisecond)
		d.prepareHandoffAndExec(target)
	}(d.execPath)

	return UpgradeResponse{Upgraded: true, Reexecing: true}, http.StatusOK
}

func (d *Daemon) prepareHandoffAndExec(execPath string) {
	d.shutdownOnce.Do(func() {
		log.Printf("vaned: preparing zero-downtime handoff and in-place exec (%s)", execPath)
		if d.cancel != nil {
			d.cancel()
		}
		if d.srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			_ = d.srv.Shutdown(ctx)
			cancel()
		}
		if d.ln != nil {
			_ = d.ln.Close()
		}
		if he, ok := d.eng.(engine.HandoffEngine); ok {
			if err := he.DetachForHandoff(); err != nil {
				log.Printf("vaned: handoff detach warning: %v", err)
			}
		}
		_ = d.store.Close()

		argv := append([]string(nil), os.Args...)
		if len(argv) == 0 {
			argv = []string{execPath}
		} else {
			argv[0] = execPath
		}
		if err := syscall.Exec(execPath, argv, os.Environ()); err != nil {
			log.Printf("vaned: execve(%s) failed: %v; exiting for launchd respawn", execPath, err)
			os.Exit(1)
		}
	})
}

var _ = strconv.Itoa // keep strconv available if needed
