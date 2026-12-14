//go:build !darwin

package main

import "errors"

func isAutoStartEnabled() bool {
	return false
}

func setAutoStartEnabled(_ bool) error {
	return errors.New("launch at login is currently only supported on macOS")
}
