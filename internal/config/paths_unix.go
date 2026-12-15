//go:build !windows

package config

import (
	"os"
	"syscall"
)

func matchDirOwner(filePath, dirPath string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Stat(dirPath)
	if err != nil {
		return
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		_ = os.Chown(filePath, int(st.Uid), int(st.Gid))
	}
}
