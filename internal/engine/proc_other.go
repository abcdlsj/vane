//go:build !windows

package engine

import "os/exec"

func hideSubprocessWindow(_ *exec.Cmd) {}
