package accounts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/model"
)

type fakeBackend struct {
	mu          sync.Mutex
	yaml        string
	scene       string
	prefs       model.UIPreferences
	groups      []model.GroupStatus
	applyCalls  int
	switchCalls map[string]string
	applyErr    string
}

func (f *fakeBackend) GetConfigBundle() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return map[string]any{
		"yaml":     f.yaml,
		"scene_id": f.scene,
	}
}

func (f *fakeBackend) ApplyConfig(_ context.Context, req model.ApplyRequest) model.ApplyResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applyCalls++
	if f.applyErr != "" {
		return model.ApplyResult{Applied: false, Error: f.applyErr}
	}
	f.yaml = req.YAML
	if req.SceneID != "" {
		f.scene = req.SceneID
	}
	return model.ApplyResult{Applied: true, Revision: f.applyCalls}
}

func (f *fakeBackend) GetPreferences() model.UIPreferences {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prefs
}

func (f *fakeBackend) SavePreferences(p model.UIPreferences) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prefs = p
	return nil
}

func (f *fakeBackend) Snapshot() model.TopologySnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]model.GroupStatus, len(f.groups))
	copy(cp, f.groups)
	return model.TopologySnapshot{
		ActiveScene: f.scene,
		Groups:      cp,
	}
}

func (f *fakeBackend) SwitchGroup(_ context.Context, groupTag, outboundTag string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.switchCalls == nil {
		f.switchCalls = map[string]string{}
	}
	f.switchCalls[groupTag] = outboundTag
	for i := range f.groups {
		if f.groups[i].Tag == groupTag {
			f.groups[i].Selected = outboundTag
		}
	}
	return nil
}

type fakeProvider struct {
	backend       Backend
	prefsNotices  int
	configNotices int
}

func (p *fakeProvider) CurrentBackend() Backend {
	return p.backend
}

func (p *fakeProvider) NotifySynced(prefsChanged, configChanged bool) {
	if prefsChanged {
		p.prefsNotices++
	}
	if configChanged {
		p.configNotices++
	}
}

const sampleYAMLWithKey = `base:
  mixed_port: 7890
tailscale:
  enabled: true
  auth_key: tskey-auth-super-secret
  hostname: macbook
`

func TestNewAdapterCreatesNoFilesBeforeSync(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vane")
	_ = NewAdapter(dir, &fakeProvider{backend: &fakeBackend{}})
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist prior to sync, err=%v", dir, err)
	}
}

func TestBuildPayloadRedactsTailscaleAuthKeyWhenSecretsDisabled(t *testing.T) {
	dir := t.TempDir()
	b := &fakeBackend{
		yaml:  sampleYAMLWithKey,
		scene: "home",
		prefs: model.UIPreferences{Theme: "dark", Language: "zh", MenuBar: "speed"},
		groups: []model.GroupStatus{
			{Tag: "PROXY", Type: "selector", Selected: "jp-01", Outbounds: []string{"jp-01", "us-01"}},
			{Tag: "AUTO", Type: "urltest", Selected: "jp-01"},
		},
	}
	a := NewAdapter(dir, &fakeProvider{backend: b})

	payloadNoSec, _, err := a.BuildPayload(context.Background(), false)
	if err != nil {
		t.Fatalf("BuildPayload(false): %v", err)
	}
	envNoSec, err := decodeEnvelope(payloadNoSec)
	if err != nil {
		t.Fatalf("decodeEnvelope: %v", err)
	}
	if envNoSec.Desktop == nil || !envNoSec.Desktop.SecretsRedacted {
		t.Fatalf("expected SecretsRedacted=true, got %+v", envNoSec.Desktop)
	}
	if strings.Contains(envNoSec.Desktop.YAML, "tskey-auth-super-secret") {
		t.Fatalf("expected auth_key redacted, got YAML:\n%s", envNoSec.Desktop.YAML)
	}
	if envNoSec.Desktop.SelectedExits["PROXY"] != "jp-01" {
		t.Fatalf("expected selector exit jp-01, got %+v", envNoSec.Desktop.SelectedExits)
	}
	if _, exists := envNoSec.Desktop.SelectedExits["AUTO"]; exists {
		t.Fatalf("expected non-selector urltest group excluded")
	}
	if envNoSec.Shared == nil || envNoSec.Shared.Theme != "dark" {
		t.Fatalf("expected shared.theme=dark, got %+v", envNoSec.Shared)
	}

	payloadWithSec, _, err := a.BuildPayload(context.Background(), true)
	if err != nil {
		t.Fatalf("BuildPayload(true): %v", err)
	}
	envWithSec, _ := decodeEnvelope(payloadWithSec)
	if envWithSec.Desktop.SecretsRedacted {
		t.Fatalf("expected SecretsRedacted=false when includeSecrets=true")
	}
	if !strings.Contains(envWithSec.Desktop.YAML, "tskey-auth-super-secret") {
		t.Fatalf("expected auth_key preserved when includeSecrets=true")
	}
}

func TestApplyPayloadPreservesIOSAndLocalAuthKey(t *testing.T) {
	dir := t.TempDir()
	b := &fakeBackend{
		yaml:  sampleYAMLWithKey,
		scene: "home",
		prefs: model.UIPreferences{Theme: "system", Language: "en"},
		groups: []model.GroupStatus{
			{Tag: "PROXY", Type: "selector", Selected: "jp-01", Outbounds: []string{"jp-01", "sg-01"}},
		},
	}
	p := &fakeProvider{backend: b}
	a := NewAdapter(dir, p)

	remote := map[string]any{
		"version":   1,
		"updatedAt": int64(2000),
		"desktop": map[string]any{
			"yaml": `base:
  mixed_port: 8890
tailscale:
  enabled: true
  hostname: studio
`,
			"yamlUpdatedAt":   int64(2000),
			"activeScene":     "work",
			"secretsRedacted": true,
			"selectedExits":   map[string]any{"PROXY": "sg-01"},
			"prefs": map[string]any{
				"theme":    "light",
				"language": "zh",
				"menu_bar": "speed",
			},
			"prefsUpdatedAt": int64(2000),
		},
		"ios": map[string]any{
			"configUpdatedAt": int64(2500),
			"activeSceneId":   "mobile",
			"themePreference": "dark",
		},
		"shared": map[string]any{
			"theme":          "dark",
			"themeUpdatedAt": int64(2500),
		},
	}

	if err := a.ApplyPayload(context.Background(), remote, false); err != nil {
		t.Fatalf("ApplyPayload: %v", err)
	}
	if !strings.Contains(b.yaml, "tskey-auth-super-secret") {
		t.Fatalf("expected local tailscale auth_key preserved when remote redacted:\n%s", b.yaml)
	}
	if !strings.Contains(b.yaml, "mixed_port: 8890") || b.scene != "work" {
		t.Fatalf("expected synced yaml and scene=work, got scene=%s yaml=\n%s", b.scene, b.yaml)
	}
	if b.switchCalls["PROXY"] != "sg-01" {
		t.Fatalf("expected PROXY switched to sg-01, got %+v", b.switchCalls)
	}
	if b.prefs.Theme != "dark" || b.prefs.Language != "zh" || b.prefs.MenuBar != "speed" {
		t.Fatalf("expected shared.theme=dark + desktop prefs applied, got %+v", b.prefs)
	}
	if p.configNotices != 1 || p.prefsNotices != 1 {
		t.Fatalf("expected change notices, got config=%d prefs=%d", p.configNotices, p.prefsNotices)
	}

	// Next BuildPayload must retain the remote ios section untouched.
	rebuilt, _, err := a.BuildPayload(context.Background(), false)
	if err != nil {
		t.Fatalf("BuildPayload after Apply: %v", err)
	}
	env, _ := decodeEnvelope(rebuilt)
	if env.IOS == nil || env.IOS["activeSceneId"] != "mobile" {
		t.Fatalf("expected ios blob preserved verbatim, got %+v", env.IOS)
	}
}

func TestMergePayloadResolvesConflictPreservingIOSAndNewestTheme(t *testing.T) {
	a := NewAdapter(t.TempDir(), nil)
	now := time.Now().UnixMilli()

	local := map[string]any{
		"version": 1,
		"desktop": map[string]any{
			"yaml":            "base:\n  mixed_port: 7890\n",
			"yamlUpdatedAt":   now - 5000,
			"activeScene":     "home",
			"selectedExits":   map[string]any{"PROXY": "jp-01"},
			"prefs":           map[string]any{"theme": "light", "language": "en"},
			"prefsUpdatedAt":  now + 2000,
		},
		"shared": map[string]any{
			"theme":          "light",
			"themeUpdatedAt": now + 2000,
		},
	}
	remote := map[string]any{
		"version": 1,
		"desktop": map[string]any{
			"yaml":            "base:\n  mixed_port: 9999\ntailscale:\n  auth_key: k1\n",
			"yamlUpdatedAt":   now + 1000,
			"activeScene":     "travel",
			"selectedExits":   map[string]any{"PROXY": "sg-01", "STREAM": "us-02"},
			"prefs":           map[string]any{"theme": "dark", "language": "zh"},
			"prefsUpdatedAt":  now - 1000,
		},
		"ios": map[string]any{
			"activeSceneId":   "cellular",
			"configUpdatedAt": now + 3000,
		},
		"shared": map[string]any{
			"theme":          "dark",
			"themeUpdatedAt": now - 1000,
		},
	}

	mergedRaw, _, err := a.MergePayload(context.Background(), local, remote, false)
	if err != nil {
		t.Fatalf("MergePayload: %v", err)
	}
	merged, _ := decodeEnvelope(mergedRaw)
	if merged.Desktop == nil || !strings.Contains(merged.Desktop.YAML, "9999") || merged.Desktop.ActiveScene != "travel" {
		t.Fatalf("expected newer remote yaml/scene to win, got %+v", merged.Desktop)
	}
	if strings.Contains(merged.Desktop.YAML, "k1") || !merged.Desktop.SecretsRedacted {
		t.Fatalf("expected secrets redacted when includeSecrets=false")
	}
	if merged.Desktop.SelectedExits["PROXY"] != "sg-01" || merged.Desktop.SelectedExits["STREAM"] != "us-02" {
		t.Fatalf("expected merged selectedExits, got %+v", merged.Desktop.SelectedExits)
	}
	if merged.Shared == nil || merged.Shared.Theme != "light" || merged.Desktop.Prefs.Theme != "light" {
		t.Fatalf("expected newer shared/local theme=light to win, got shared=%+v prefs=%+v", merged.Shared, merged.Desktop.Prefs)
	}
	if merged.IOS == nil || merged.IOS["activeSceneId"] != "cellular" {
		t.Fatalf("expected ios blob preserved in merge, got %+v", merged.IOS)
	}
}
