//go:build !darwin

package main

type trayDisplayMode int

const (
	trayModeIcon trayDisplayMode = iota
	trayModeSpeed
	trayModeLatency
)

func renderMenuBarIconPNG(baseIconPNG []byte, _, _ bool, _ trayDisplayMode, _, _ string) ([]byte, bool) {
	return baseIconPNG, true
}

func fixMenuBarIconAspect(_ bool) {}
