//go:build !darwin

package main

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func attachNativeWebViewConfig(_ *application.App, _ *application.WebviewWindow) func() {
	return func() {}
}

func showAndActivateWindow(window *application.WebviewWindow, _ func(), _ time.Duration) {
	if window == nil {
		return
	}
	window.UnMinimise()
	window.Show()
	window.Focus()
}
