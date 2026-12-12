//go:build !darwin

package main

func renderMenuBarTemplatePNG(baseIconPNG []byte, _, _, _ bool, _, _ string) []byte {
	return baseIconPNG
}
