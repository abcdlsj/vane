package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/model"
	"github.com/abcdlsj/vane/internal/store"
)

func TestPersistenceAcrossRestartAndReload(t *testing.T) {
	dataDir := t.TempDir()
	ctx := context.Background()

	// 1. Boot first daemon instance and mutate prefs, exit selection, and scene.
	d1, err := New(Options{DataDir: dataDir, Isolated: true})
	if err != nil {
		t.Fatalf("new d1: %v", err)
	}
	if err := d1.Start(ctx); err != nil {
		t.Fatalf("start d1: %v", err)
	}

	wantPrefs := model.UIPreferences{Theme: "dark", Language: "zh", MenuBar: "speed"}
	if err := d1.SavePreferences(wantPrefs); err != nil {
		t.Fatalf("save prefs: %v", err)
	}
	if err := d1.SwitchGroup(ctx, "PROXY", "hk-vless"); err != nil {
		t.Fatalf("switch group: %v", err)
	}

	// Verify clean directory layout: config.yaml + app.json at root, vane.db inside state/
	for _, mustExist := range []string{
		filepath.Join(dataDir, "config.yaml"),
		filepath.Join(dataDir, "app.json"),
		filepath.Join(dataDir, "state", "vane.db"),
	} {
		if _, err := os.Stat(mustExist); err != nil {
			t.Fatalf("expected %s to exist: %v", mustExist, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dataDir, "vane.db")); !os.IsNotExist(err) {
		t.Fatalf("expected root vane.db not to exist when using clean state/ layout")
	}

	// Reload via SetSystemProxy must preserve user's selected PROXY exit.
	res := d1.SetSystemProxy(ctx, true)
	if !res.Applied {
		t.Fatalf("set system proxy failed: %s", res.Error)
	}
	snap := d1.Snapshot()
	if got := selectedForGroup(snap, "PROXY"); got != "hk-vless" {
		t.Fatalf("after SetSystemProxy reload, PROXY selected=%q, want hk-vless", got)
	}
	_ = d1.Stop()

	// 2. Wipe disposable state/ directory and restart: config.yaml + app.json must survive!
	if err := os.RemoveAll(config.StateDir(dataDir)); err != nil {
		t.Fatalf("remove state dir: %v", err)
	}

	d2, err := New(Options{DataDir: dataDir, Isolated: true})
	if err != nil {
		t.Fatalf("new d2: %v", err)
	}
	if err := d2.Start(ctx); err != nil {
		t.Fatalf("start d2: %v", err)
	}
	defer d2.Stop()

	if got := d2.GetPreferences(); got != wantPrefs {
		t.Fatalf("after restart prefs=%+v, want %+v", got, wantPrefs)
	}
	snap2 := d2.Snapshot()
	if !snap2.SystemProxy {
		t.Fatalf("expected SystemProxy=true to persist across restart")
	}
	if got := selectedForGroup(snap2, "PROXY"); got != "hk-vless" {
		t.Fatalf("after restart PROXY selected=%q, want hk-vless", got)
	}
}

func TestLegacyMigrationSeedsAppJSON(t *testing.T) {
	legacyDir := t.TempDir()
	newDir := filepath.Join(t.TempDir(), "vane")

	// Seed legacy config.yaml + vane.db with saved UI prefs.
	cfg := config.DefaultConfig()
	cfg.Base.MixedPort = 18888
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		t.Fatalf("marshal yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "config.yaml"), []byte(raw), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	st, err := store.Open(filepath.Join(legacyDir, "vane.db"))
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if err := st.SavePreferences(model.UIPreferences{Theme: "light", Language: "zh", MenuBar: "latency"}); err != nil {
		t.Fatalf("save legacy prefs: %v", err)
	}
	_ = st.Close()

	// Run migration into newDir and boot Daemon.
	config.MigrateLegacyDataDir(legacyDir, newDir)

	d, err := New(Options{DataDir: newDir, Isolated: true})
	if err != nil {
		t.Fatalf("new daemon after migration: %v", err)
	}
	defer d.Stop()

	gotPrefs := d.GetPreferences()
	if gotPrefs.Theme != "light" || gotPrefs.Language != "zh" || gotPrefs.MenuBar != "latency" {
		t.Fatalf("migrated prefs=%+v, want light/zh/latency", gotPrefs)
	}
	if d.cfg.Base.MixedPort != 18888 {
		t.Fatalf("migrated mixed_port=%d, want 18888", d.cfg.Base.MixedPort)
	}
	if _, err := os.Stat(config.AppStatePath(newDir)); err != nil {
		t.Fatalf("expected app.json to be materialized: %v", err)
	}
}

func TestExplicitDataDirMigratesLegacyConfig(t *testing.T) {
	fakeHome := t.TempDir()
	newDir := filepath.Join(fakeHome, ".config", "vane")
	legacyDir := config.LegacyDataDirFor(newDir)
	if legacyDir == "" {
		t.Fatalf("expected non-empty LegacyDataDirFor(%q)", newDir)
	}
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("mkdir legacyDir: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Base.MixedPort = 19999
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		t.Fatalf("marshal yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "config.yaml"), []byte(raw), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	if err := config.SaveAppState(config.AppStatePath(legacyDir), config.AppState{
		Theme:    "dark",
		Language: "zh",
		MenuBar:  "speed",
	}); err != nil {
		t.Fatalf("write legacy app.json: %v", err)
	}

	// Simulate LaunchDaemon passing --data-dir <home>/.config/vane explicitly.
	d, err := New(Options{DataDir: newDir, Isolated: true})
	if err != nil {
		t.Fatalf("new daemon with explicit --data-dir: %v", err)
	}
	defer d.Stop()

	if d.cfg.Base.MixedPort != 19999 {
		t.Fatalf("expected migrated mixed_port=19999, got %d", d.cfg.Base.MixedPort)
	}
	gotPrefs := d.GetPreferences()
	if gotPrefs.Theme != "dark" || gotPrefs.Language != "zh" || gotPrefs.MenuBar != "speed" {
		t.Fatalf("expected migrated app.json prefs dark/zh/speed, got %+v", gotPrefs)
	}
}

func selectedForGroup(snap model.TopologySnapshot, tag string) string {
	for _, g := range snap.Groups {
		if g.Tag == tag {
			return g.Selected
		}
	}
	return ""
}
