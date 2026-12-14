package daemon

import (
	"os"

	"github.com/abcdlsj/vane/internal/engine"
)

// DaemonInfo exposes running daemon identity and binary digests so desktop/CLI
// clients can detect stale installed LaunchDaemons and trigger seamless upgrades.
type DaemonInfo struct {
	Version          string `json:"version"`
	PID              int    `json:"pid"`
	ExecutablePath   string `json:"executable_path"`
	BinarySHA256     string `json:"binary_sha256"`
	SingBoxPath      string `json:"sing_box_path,omitempty"`
	SingBoxSHA256    string `json:"sing_box_sha256,omitempty"`
	SelfUpgradeReady bool   `json:"self_upgrade_ready"`
	SigningAuthority string `json:"signing_authority,omitempty"`
}

// UpgradeRequest triggers a signature-verified in-place self-upgrade of vaned.
type UpgradeRequest struct {
	AppBundlePath string `json:"app_bundle_path,omitempty"`
}

// UpgradeResponse reports the result of POST /v1/daemon/upgrade.
type UpgradeResponse struct {
	Upgraded          bool   `json:"upgraded"`
	UpToDate          bool   `json:"up_to_date,omitempty"`
	Reexecing         bool   `json:"reexecing,omitempty"`
	RequiresAdminAuth bool   `json:"requires_admin_auth,omitempty"`
	Error             string `json:"error,omitempty"`
}

func (d *Daemon) initBinaryIdentity() {
	if exe, err := os.Executable(); err == nil {
		d.execPath = exe
		if sha, err := engine.FileSHA256(exe); err == nil {
			d.binarySHA256 = sha
		}
		d.signingAuthority = detectSigningAuthority(exe)
	}
	if he, ok := d.eng.(engine.HandoffEngine); ok {
		d.singBoxPath = he.BinPath()
		if d.singBoxPath != "" {
			if sha, err := engine.FileSHA256(d.singBoxPath); err == nil {
				d.singBoxSHA256 = sha
			}
		}
	}
}

// Info returns metadata about the currently running daemon binary and engine.
func (d *Daemon) Info() DaemonInfo {
	ver := d.opts.Version
	if ver == "" {
		ver = "0.1.0"
	}
	return DaemonInfo{
		Version:          ver,
		PID:              os.Getpid(),
		ExecutablePath:   d.execPath,
		BinarySHA256:     d.binarySHA256,
		SingBoxPath:      d.singBoxPath,
		SingBoxSHA256:    d.singBoxSHA256,
		SelfUpgradeReady: d.canSelfUpgrade(),
		SigningAuthority: d.signingAuthority,
	}
}
