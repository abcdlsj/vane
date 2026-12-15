package config

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/abcdlsj/vane/internal/model"
)

// DefaultDataDir returns Vane's clean user configuration root:
//   - macOS / Linux: ~/.config/vane (honoring $XDG_CONFIG_HOME when set)
//   - Windows:       %AppData%\Vane (via os.UserConfigDir)
func DefaultDataDir() (string, error) {
	if runtime.GOOS != "windows" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
			return filepath.Join(xdg, "vane"), nil
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".config", "vane"), nil
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Vane"), nil
}

// LegacyDataDir returns the pre-v0.1.1 macOS/Linux config directory
// (~/Library/Application Support/Vane on macOS) used for seamless one-time
// migration into ~/.config/vane.
func LegacyDataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Vane"), nil
}

// LegacyDataDirFor derives the matching legacy config directory for a given
// dataDir. When dataDir is "<home>/.config/vane" (including when passed
// explicitly via `--data-dir` to a root LaunchDaemon whose own HOME is
// /var/root), it resolves "<home>/Library/Application Support/Vane" on macOS
// directly from dataDir so root daemons still migrate the real user's config.
func LegacyDataDirFor(dataDir string) string {
	clean := filepath.Clean(dataDir)
	parent := filepath.Dir(clean)
	if filepath.Base(clean) == "vane" && filepath.Base(parent) == ".config" {
		home := filepath.Dir(parent)
		if runtime.GOOS == "darwin" {
			return filepath.Join(home, "Library", "Application Support", "Vane")
		}
		return filepath.Join(home, ".config", "Vane")
	}
	if def, err := DefaultDataDir(); err == nil && filepath.Clean(def) == clean {
		if leg, err := LegacyDataDir(); err == nil {
			return leg
		}
	}
	return ""
}

// StateDir returns the disposable runtime/history directory under dataDir
// so user-editable config files (config.yaml, app.json) stay clean at root.
func StateDir(dataDir string) string {
	return filepath.Join(dataDir, "state")
}

// AppStatePath returns the path to Vane's persisted app preferences and
// runtime selections (theme, language, menu bar mode, selected exits, scene).
func AppStatePath(dataDir string) string {
	return filepath.Join(dataDir, "app.json")
}

// AppState holds user-facing application preferences and interactive selections
// stored cleanly in app.json, independent of disposable SQLite/runtime state.
type AppState struct {
	Theme         string            `json:"theme"`
	Language      string            `json:"language"`
	MenuBar       string            `json:"menu_bar"`
	ActiveScene   string            `json:"active_scene,omitempty"`
	SelectedExits map[string]string `json:"selected_exits,omitempty"`
}

// DefaultAppState returns sane defaults for a fresh installation.
func DefaultAppState() AppState {
	return AppState{
		Theme:    "system",
		Language: "en",
		MenuBar:  "icon",
	}
}

// Preferences extracts the UIPreferences subset for API responses.
func (a AppState) Preferences() model.UIPreferences {
	p := DefaultAppState()
	if a.Theme != "" {
		p.Theme = a.Theme
	}
	if a.Language != "" {
		p.Language = a.Language
	}
	if a.MenuBar != "" {
		p.MenuBar = a.MenuBar
	}
	return model.UIPreferences{
		Theme:    p.Theme,
		Language: p.Language,
		MenuBar:  p.MenuBar,
	}
}

// LoadAppState reads app.json if present. The boolean reports whether the file
// already existed on disk (false allows one-time seeding from legacy SQLite).
func LoadAppState(path string) (AppState, bool, error) {
	st := DefaultAppState()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return st, false, nil
		}
		return st, false, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return DefaultAppState(), true, err
	}
	if st.Theme == "" {
		st.Theme = "system"
	}
	if st.Language == "" {
		st.Language = "en"
	}
	if st.MenuBar == "" {
		st.MenuBar = "icon"
	}
	return st, true, nil
}

// SaveAppState writes app.json atomically and preserves the parent directory's
// owner when running under a privileged root daemon.
func SaveAppState(path string, st AppState) error {
	if st.Theme == "" {
		st.Theme = "system"
	}
	if st.Language == "" {
		st.Language = "en"
	}
	if st.MenuBar == "" {
		st.MenuBar = "icon"
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return WriteFileAtomicMatchingDirOwner(path, b, 0o644)
}

// WriteFileAtomicMatchingDirOwner writes data atomically to path and, when
// running as root on Unix, chowns the file to match its parent directory's
// uid/gid so the normal desktop user and CLI retain clean access.
func WriteFileAtomicMatchingDirOwner(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vane-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	matchDirOwner(tmpPath, dir)
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// MigrateLegacyDataDir performs a safe, non-destructive one-time copy from
// legacyDir (e.g. ~/Library/Application Support/Vane) into dataDir
// (e.g. ~/.config/vane) when dataDir does not yet contain config.yaml.
func MigrateLegacyDataDir(legacyDir, dataDir string) {
	if legacyDir == "" || dataDir == "" || filepath.Clean(legacyDir) == filepath.Clean(dataDir) {
		return
	}
	dstCfg := filepath.Join(dataDir, "config.yaml")
	if _, err := os.Stat(dstCfg); err == nil {
		return // already initialized
	}
	srcCfg := filepath.Join(legacyDir, "config.yaml")
	if _, err := os.Stat(srcCfg); err != nil {
		return // nothing to migrate
	}
	if err := os.MkdirAll(StateDir(dataDir), 0o755); err != nil {
		return
	}
	if raw, err := os.ReadFile(srcCfg); err == nil {
		_ = WriteFileAtomicMatchingDirOwner(dstCfg, raw, 0o600)
	}
	// Carry over app.json if already created in legacyDir.
	srcApp := AppStatePath(legacyDir)
	dstApp := AppStatePath(dataDir)
	if _, err := os.Stat(dstApp); os.IsNotExist(err) {
		if raw, err := os.ReadFile(srcApp); err == nil {
			_ = WriteFileAtomicMatchingDirOwner(dstApp, raw, 0o644)
		}
	}
	// Carry over SQLite history/events/prefs if present.
	dstDB := filepath.Join(StateDir(dataDir), "vane.db")
	if _, err := os.Stat(dstDB); os.IsNotExist(err) {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			src := filepath.Join(legacyDir, "vane.db"+suffix)
			if _, err := os.Stat(src); err == nil {
				_ = copyFileMatchingOwner(src, dstDB+suffix, StateDir(dataDir), 0o644)
			}
		}
	}
}

// MigrateRootDBToState moves/copies an older <dataDir>/vane.db into
// <dataDir>/state/vane.db when upgrading in place within the same dataDir.
func MigrateRootDBToState(dataDir string) {
	stateDir := StateDir(dataDir)
	dstDB := filepath.Join(stateDir, "vane.db")
	if _, err := os.Stat(dstDB); err == nil {
		return
	}
	srcDB := filepath.Join(dataDir, "vane.db")
	if _, err := os.Stat(srcDB); err != nil {
		return
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := filepath.Join(dataDir, "vane.db"+suffix)
		if _, err := os.Stat(src); err == nil {
			_ = copyFileMatchingOwner(src, dstDB+suffix, stateDir, 0o644)
		}
	}
}

func copyFileMatchingOwner(src, dst, ownerDir string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	return WriteFileAtomicMatchingDirOwner(dst, data, perm)
}
