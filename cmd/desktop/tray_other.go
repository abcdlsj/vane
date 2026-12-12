//go:build !darwin

package main

func renderMenuBarIconPNG(baseIconPNG []byte, _, _, _ bool, _, _ string) ([]byte, bool) {
	return baseIconPNG, true
}
