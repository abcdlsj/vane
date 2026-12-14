//go:build !darwin

package daemon

import "net/http"

func (d *Daemon) canSelfUpgrade() bool {
	return false
}

func detectSigningAuthority(_ string) string {
	return ""
}

func (d *Daemon) SelfUpgrade(_ UpgradeRequest) (UpgradeResponse, int) {
	return UpgradeResponse{
		RequiresAdminAuth: true,
		Error:             "daemon self-upgrade is only supported on macOS",
	}, http.StatusNotImplemented
}
