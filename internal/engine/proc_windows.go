//go:build windows

package engine

import (
	"os/exec"
	"syscall"
)

func hideSubprocessWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func reapOrphanSingBox(_, _ string) {}
