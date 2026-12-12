package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// FindSingBoxBinary locates an executable sing-box binary using a deterministic
// search order: explicit flag -> VANE_SING_BOX env -> bundled inside app/bin ->
// PATH -> standard Homebrew/system install paths.
func FindSingBoxBinary(explicit string) string {
	candidates := []string{}
	if p := strings.TrimSpace(explicit); p != "" {
		candidates = append(candidates, p)
	}
	if env := strings.TrimSpace(os.Getenv("VANE_SING_BOX")); env != "" {
		candidates = append(candidates, env)
	}

	binName := "sing-box"
	if runtime.GOOS == "windows" {
		binName = "sing-box.exe"
	}

	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, binName),
			filepath.Join(exeDir, "..", "Resources", binName),
		)
	}

	if lp, err := exec.LookPath(binName); err == nil {
		candidates = append(candidates, lp)
	}

	if runtime.GOOS == "darwin" {
		candidates = append(candidates,
			"/opt/homebrew/bin/sing-box",
			"/usr/local/bin/sing-box",
		)
	} else if runtime.GOOS == "linux" {
		candidates = append(candidates,
			"/usr/local/bin/sing-box",
			"/usr/bin/sing-box",
		)
	} else if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			candidates = append(candidates, filepath.Join(localAppData, "Vane", "bin", binName))
		}
		if progFiles := strings.TrimSpace(os.Getenv("ProgramFiles")); progFiles != "" {
			candidates = append(candidates, filepath.Join(progFiles, "sing-box", binName))
		}
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, "scoop", "shims", binName))
		}
	}

	for _, c := range candidates {
		if isExecutableFile(c) {
			return c
		}
	}
	return ""
}

func isExecutableFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}
