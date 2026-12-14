//go:build !windows

package engine

import (
	"errors"
	"syscall"
	"time"
)

func isProcessAlive(pid int) bool {
	if pid <= 1 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func waitAdoptedPID(pid int) error {
	if pid <= 1 {
		return nil
	}
	var ws syscall.WaitStatus
	for {
		_, err := syscall.Wait4(pid, &ws, 0, nil)
		if err == nil {
			return nil
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if errors.Is(err, syscall.ECHILD) {
			// Not our direct child; fall back to lightweight liveness polling.
			for isProcessAlive(pid) {
				time.Sleep(250 * time.Millisecond)
			}
			return nil
		}
		return err
	}
}

func signalProcessInterrupt(pid int) error {
	if pid <= 1 {
		return nil
	}
	return syscall.Kill(pid, syscall.SIGINT)
}

func signalProcessKill(pid int) error {
	if pid <= 1 {
		return nil
	}
	return syscall.Kill(pid, syscall.SIGKILL)
}
