//go:build !darwin

package main

func renderCompactSpeedTrayPNG(baseIconPNG []byte, _, _ string) []byte {
	return baseIconPNG
}
