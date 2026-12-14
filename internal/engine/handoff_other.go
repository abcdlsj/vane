//go:build windows

package engine

import "os"

func isProcessAlive(pid int) bool {
	if pid <= 1 {
		return false
	}
	_, err := os.FindProcess(pid)
	return err == nil
}

func waitAdoptedPID(pid int) error {
	if pid <= 1 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	_, err = p.Wait()
	return err
}

func signalProcessInterrupt(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(os.Interrupt)
}

func signalProcessKill(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
