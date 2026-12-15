//go:build !windows

package engine

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func hideSubprocessWindow(_ *exec.Cmd) {}

// isVaneManagedSingBoxPath returns true when binPath points to a Vane-owned
// sing-box binary (e.g. /usr/local/libexec/vane/sing-box or inside Vane.app),
// ensuring cross-directory orphan reaping never touches user-installed binaries
// such as /opt/homebrew/bin/sing-box.
func isVaneManagedSingBoxPath(binPath string) bool {
	if binPath == "" {
		return false
	}
	low := strings.ToLower(strings.ReplaceAll(binPath, "\\", "/"))
	return strings.Contains(low, "/vane/") || strings.Contains(low, "/vane.app/")
}

// parseOrphanSingBoxPIDs extracts PIDs from `ps -axo pid=,command=` output that
// belong to lingering Vane sing-box processes (matching exact cfgPath, or any
// Vane-managed binPath running a sing-box.json from an older data-dir).
func parseOrphanSingBoxPIDs(psOutput, binPath, cfgPath string, selfPID int) []int {
	if cfgPath == "" && !isVaneManagedSingBoxPath(binPath) {
		return nil
	}
	managedBin := isVaneManagedSingBoxPath(binPath)
	seen := map[int]struct{}{}
	var pids []int
	for _, line := range strings.Split(psOutput, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		sp := strings.IndexAny(trim, " \t")
		if sp <= 0 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(trim[:sp]))
		if err != nil || pid <= 1 || pid == selfPID {
			continue
		}
		cmd := strings.TrimSpace(trim[sp+1:])
		if cmd == "" {
			continue
		}
		matched := false
		if cfgPath != "" && strings.Contains(cmd, cfgPath) && strings.Contains(cmd, "sing-box") {
			matched = true
		} else if managedBin && strings.HasPrefix(cmd, binPath+" ") && strings.Contains(cmd, " run ") && strings.Contains(cmd, "sing-box.json") {
			matched = true
		}
		if matched {
			if _, dup := seen[pid]; !dup {
				seen[pid] = struct{}{}
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

// reapOrphanSingBox terminates any lingering Vane sing-box process (matching
// the current cfgPath or a cross-directory Vane-managed binary) and waits for
// it to exit so utun1500 and ports 17890/19090 are cleanly reclaimed without
// touching unrelated third-party sing-box or Clash processes.
func reapOrphanSingBox(binPath, cfgPath string) {
	if cfgPath == "" && !isVaneManagedSingBoxPath(binPath) {
		return
	}
	out, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil || len(out) == 0 {
		return
	}
	pids := parseOrphanSingBoxPIDs(string(out), binPath, cfgPath, os.Getpid())
	if len(pids) == 0 {
		return
	}
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	waitPIDsGone := func(maxWait time.Duration) []int {
		deadline := time.Now().Add(maxWait)
		for time.Now().Before(deadline) {
			var alive []int
			for _, pid := range pids {
				if isProcessAlive(pid) {
					alive = append(alive, pid)
				}
			}
			if len(alive) == 0 {
				return nil
			}
			pids = alive
			time.Sleep(25 * time.Millisecond)
		}
		return pids
	}
	if survivors := waitPIDsGone(500 * time.Millisecond); len(survivors) > 0 {
		for _, pid := range survivors {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		_ = waitPIDsGone(250 * time.Millisecond)
	}
}
