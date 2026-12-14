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

// reapOrphanSingBox terminates any lingering sing-box process running Vane's
// exact runtime sing-box.json path (e.g. after a force-quit or crash) so ports
// 17890/19090 are cleanly reclaimed without touching unrelated sing-box/Clash
// processes on the host.
func reapOrphanSingBox(cfgPath string) {
	if cfgPath == "" {
		return
	}
	out, err := exec.Command("pgrep", "-f", cfgPath).Output()
	if err != nil || len(out) == 0 {
		return
	}
	myPID := os.Getpid()
	var pids []int
	for _, field := range strings.Fields(string(out)) {
		pid, err := strconv.Atoi(field)
		if err != nil || pid <= 1 || pid == myPID {
			continue
		}
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Signal(syscall.SIGTERM)
			pids = append(pids, pid)
		}
	}
	if len(pids) == 0 {
		return
	}
	time.Sleep(250 * time.Millisecond)
	for _, pid := range pids {
		if proc, err := os.FindProcess(pid); err == nil {
			if proc.Signal(syscall.Signal(0)) == nil {
				_ = proc.Kill()
			}
		}
	}
}
