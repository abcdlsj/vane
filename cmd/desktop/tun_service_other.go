//go:build !darwin

package main

import (
	"context"
	"errors"
	"time"
)

const tunServiceEndpoint = ""

var errTUNServiceCancelled = errors.New("administrator authorization cancelled")

type TUNServiceStatus struct {
	Supported        bool   `json:"supported"`
	Installed        bool   `json:"installed"`
	Running          bool   `json:"running"`
	Attached         bool   `json:"attached"`
	UpdateAvailable  bool   `json:"update_available"`
	SelfUpgradeReady bool   `json:"self_upgrade_ready"`
	RunningVersion   string `json:"running_version,omitempty"`
	BundledVersion   string `json:"bundled_version,omitempty"`
	PlistPath        string `json:"plist_path,omitempty"`
	SocketPath       string `json:"socket_path,omitempty"`
}

func probeTUNServiceStatus(_ context.Context, attached bool) TUNServiceStatus {
	return TUNServiceStatus{Supported: false, Attached: attached}
}

func trySilentTUNServiceUpgrade(_ context.Context) (bool, error) {
	return false, errors.New("unsupported platform")
}

func installTUNService(_ context.Context, _, _ string) error {
	return errors.New("TUN background service installer is only supported on macOS")
}

func uninstallTUNService(_ context.Context) error {
	return errors.New("TUN background service uninstaller is only supported on macOS")
}

func waitForTUNServiceReady(_ context.Context, _ time.Duration) error {
	return errors.New("unsupported platform")
}
