package accounts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/abcdlsj/vane/internal/model"
)

// Backend captures the subset of Vane daemon operations needed to snapshot,
// apply, and merge configuration, exit selections, and UI preferences.
type Backend interface {
	GetConfigBundle() map[string]any
	ApplyConfig(ctx context.Context, req model.ApplyRequest) model.ApplyResult
	GetPreferences() model.UIPreferences
	SavePreferences(p model.UIPreferences) error
	Snapshot() model.TopologySnapshot
	SwitchGroup(ctx context.Context, groupTag, outboundTag string) error
}

// Provider supplies the currently active Backend and receives post-sync notices.
type Provider interface {
	CurrentBackend() Backend
	NotifySynced(prefsChanged bool, configChanged bool)
}

// DesktopPayload holds the synchronized Vane desktop configuration and UI state.
type DesktopPayload struct {
	YAML            string              `json:"yaml,omitempty"`
	YAMLUpdatedAt   int64               `json:"yamlUpdatedAt,omitempty"`
	ActiveScene     string              `json:"activeScene,omitempty"`
	SelectedExits   map[string]string   `json:"selectedExits,omitempty"`
	Prefs           model.UIPreferences `json:"prefs,omitempty"`
	PrefsUpdatedAt  int64               `json:"prefsUpdatedAt,omitempty"`
	SecretsRedacted bool                `json:"secretsRedacted,omitempty"`
}

// SharedPayload stores cross-platform preferences shared between Vane Desktop and Vane iOS.
type SharedPayload struct {
	Theme          string `json:"theme,omitempty"`
	ThemeUpdatedAt int64  `json:"themeUpdatedAt,omitempty"`
}

// Envelope is the plaintext JSON structure encrypted into E2EE KV `vane/default`.
type Envelope struct {
	Version   int             `json:"version"`
	UpdatedAt int64           `json:"updatedAt,omitempty"`
	Desktop   *DesktopPayload `json:"desktop,omitempty"`
	IOS       map[string]any  `json:"ios,omitempty"`
	Shared    *SharedPayload  `json:"shared,omitempty"`
}

type syncMeta struct {
	ConfigSHA       string         `json:"configSha,omitempty"`
	YAMLUpdatedAt   int64          `json:"yamlUpdatedAt,omitempty"`
	PrefsSHA        string         `json:"prefsSha,omitempty"`
	PrefsUpdatedAt  int64          `json:"prefsUpdatedAt,omitempty"`
	LastTheme       string         `json:"lastTheme,omitempty"`
	ThemeUpdatedAt  int64          `json:"themeUpdatedAt,omitempty"`
	LastRemoteIOS   map[string]any `json:"lastRemoteIos,omitempty"`
}

// Adapter implements idclient.SyncAdapter for Vane Desktop while preserving
// iOS state in `ios` and syncing `shared.theme` cleanly across platforms.
type Adapter struct {
	configDir string
	provider  Provider
	nowFn     func() time.Time

	mu   sync.Mutex
	meta syncMeta
}

// NewAdapter creates a Vane SyncAdapter storing lightweight sync timestamps in configDir.
// Sync metadata is persisted only when sync operations execute, keeping pure-local mode silent.
func NewAdapter(configDir string, provider Provider) *Adapter {
	a := &Adapter{
		configDir: configDir,
		provider:  provider,
		nowFn:     time.Now,
	}
	a.loadMetaLocked()
	return a
}

func (a *Adapter) metaPath() string {
	if a.configDir == "" {
		return ""
	}
	return filepath.Join(a.configDir, "account-sync-meta.json")
}

func (a *Adapter) loadMetaLocked() {
	path := a.metaPath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &a.meta)
}

func (a *Adapter) saveMetaLocked() {
	path := a.metaPath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	raw, err := json.MarshalIndent(a.meta, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (a *Adapter) currentBackend() Backend {
	if a.provider == nil {
		return nil
	}
	return a.provider.CurrentBackend()
}

// BuildPayload snapshots Vane desktop config, exits, UI preferences, shared theme,
// and any cached iOS section into the `vane/default` envelope.
func (a *Adapter) BuildPayload(_ context.Context, includeSecrets bool) (map[string]any, map[string]any, error) {
	b := a.currentBackend()
	if b == nil {
		return nil, nil, errors.New("vane backend unavailable")
	}

	rawYAML, activeScene := extractBundleYAMLScene(b.GetConfigBundle())
	exits := collectSelectedExits(b.Snapshot())
	prefs := normalizePrefs(b.GetPreferences())

	yamlOut := rawYAML
	secretsRedacted := false
	if !includeSecrets && rawYAML != "" {
		var hadSecret bool
		yamlOut, hadSecret = redactTailscaleAuthKey(rawYAML)
		secretsRedacted = hadSecret
	}

	nowMs := a.nowFn().UnixMilli()
	cfgSHA := hashConfigState(yamlOut, activeScene, exits)
	prefsSHA := hashPrefsState(prefs)

	a.mu.Lock()
	if a.meta.YAMLUpdatedAt == 0 || a.meta.ConfigSHA != cfgSHA {
		if nowMs <= a.meta.YAMLUpdatedAt {
			nowMs = a.meta.YAMLUpdatedAt + 1
		}
		a.meta.YAMLUpdatedAt = nowMs
		a.meta.ConfigSHA = cfgSHA
	}
	if a.meta.PrefsUpdatedAt == 0 || a.meta.PrefsSHA != prefsSHA {
		if nowMs <= a.meta.PrefsUpdatedAt {
			nowMs = a.meta.PrefsUpdatedAt + 1
		}
		a.meta.PrefsUpdatedAt = nowMs
		a.meta.PrefsSHA = prefsSHA
	}
	if a.meta.ThemeUpdatedAt == 0 || a.meta.LastTheme != prefs.Theme {
		if nowMs <= a.meta.ThemeUpdatedAt {
			nowMs = a.meta.ThemeUpdatedAt + 1
		}
		a.meta.ThemeUpdatedAt = nowMs
		a.meta.LastTheme = prefs.Theme
	}

	env := Envelope{
		Version:   1,
		UpdatedAt: maxInt64(a.meta.YAMLUpdatedAt, maxInt64(a.meta.PrefsUpdatedAt, a.meta.ThemeUpdatedAt)),
		Desktop: &DesktopPayload{
			YAML:            yamlOut,
			YAMLUpdatedAt:   a.meta.YAMLUpdatedAt,
			ActiveScene:     activeScene,
			SelectedExits:   exits,
			Prefs:           prefs,
			PrefsUpdatedAt:  a.meta.PrefsUpdatedAt,
			SecretsRedacted: secretsRedacted,
		},
		IOS: cloneMap(a.meta.LastRemoteIOS),
		Shared: &SharedPayload{
			Theme:          normalizeTheme(prefs.Theme),
			ThemeUpdatedAt: a.meta.ThemeUpdatedAt,
		},
	}
	a.saveMetaLocked()
	a.mu.Unlock()

	normalized, err := toGenericMap(env)
	if err != nil {
		return nil, nil, err
	}
	summary := map[string]any{
		"scene":          activeScene,
		"selectedExits":  len(exits),
		"hasIos":         len(env.IOS) > 0,
		"includeSecrets": includeSecrets,
	}
	return normalized, summary, nil
}

// ApplyPayload applies synchronized desktop config/prefs and shared theme updates
// while retaining remote iOS data untouched for future pushes.
func (a *Adapter) ApplyPayload(ctx context.Context, remote map[string]any, includeSecrets bool) error {
	if len(remote) == 0 {
		return nil
	}
	env, err := decodeEnvelope(remote)
	if err != nil {
		return err
	}

	b := a.currentBackend()
	if b == nil {
		return errors.New("vane backend unavailable")
	}

	var configChanged, prefsChanged bool

	curYAML, curScene := extractBundleYAMLScene(b.GetConfigBundle())
	curExits := collectSelectedExits(b.Snapshot())
	curPrefs := normalizePrefs(b.GetPreferences())

	a.mu.Lock()
	if env.IOS != nil {
		a.meta.LastRemoteIOS = cloneMap(env.IOS)
	}
	localThemeUpdatedAt := a.meta.ThemeUpdatedAt
	a.mu.Unlock()

	// Apply desktop YAML & scene if provided and different.
	if d := env.Desktop; d != nil && strings.TrimSpace(d.YAML) != "" {
		nextYAML := d.YAML
		if !includeSecrets || d.SecretsRedacted {
			if extractTailscaleAuthKey(nextYAML) == "" {
				if localKey := extractTailscaleAuthKey(curYAML); localKey != "" {
					nextYAML = injectTailscaleAuthKey(nextYAML, localKey)
				}
			}
		}
		targetScene := strings.TrimSpace(d.ActiveScene)
		if targetScene == "" {
			targetScene = curScene
		}
		if nextYAML != curYAML || (targetScene != "" && targetScene != curScene) {
			res := b.ApplyConfig(ctx, model.ApplyRequest{
				YAML:    nextYAML,
				SceneID: targetScene,
				Comment: "Account sync",
			})
			if !res.Applied {
				msg := strings.TrimSpace(res.Error)
				if msg == "" {
					msg = "unknown apply error"
				}
				return fmt.Errorf("apply synced config: %s", msg)
			}
			configChanged = true
			curYAML = nextYAML
			curScene = targetScene
		}

		if len(d.SelectedExits) > 0 {
			snap := b.Snapshot()
			groupSet := make(map[string]model.GroupStatus, len(snap.Groups))
			for _, g := range snap.Groups {
				groupSet[g.Tag] = g
			}
			for groupTag, outboundTag := range d.SelectedExits {
				if outboundTag == "" {
					continue
				}
				grp, ok := groupSet[groupTag]
				if !ok || grp.Selected == outboundTag {
					continue
				}
				if len(grp.Outbounds) > 0 && !slices.Contains(grp.Outbounds, outboundTag) {
					continue
				}
				if err := b.SwitchGroup(ctx, groupTag, outboundTag); err == nil {
					configChanged = true
					curExits[groupTag] = outboundTag
				}
			}
		}
	}

	// Merge UI preferences and shared cross-platform theme.
	nextPrefs := curPrefs
	if env.Desktop != nil {
		dp := env.Desktop.Prefs
		if dp.Theme != "" {
			nextPrefs.Theme = normalizeTheme(dp.Theme)
		}
		if dp.Language != "" {
			nextPrefs.Language = dp.Language
		}
		if dp.MenuBar != "" {
			nextPrefs.MenuBar = dp.MenuBar
		}
	}
	if env.Shared != nil && env.Shared.Theme != "" {
		desktopPrefsUpdated := int64(0)
		if env.Desktop != nil {
			desktopPrefsUpdated = env.Desktop.PrefsUpdatedAt
		}
		if env.Shared.ThemeUpdatedAt >= desktopPrefsUpdated || env.Shared.ThemeUpdatedAt > localThemeUpdatedAt {
			nextPrefs.Theme = normalizeTheme(env.Shared.Theme)
		}
	}
	nextPrefs = normalizePrefs(nextPrefs)
	if nextPrefs != curPrefs {
		if err := b.SavePreferences(nextPrefs); err != nil {
			return fmt.Errorf("save synced preferences: %w", err)
		}
		prefsChanged = true
	}

	// Record post-apply fingerprints so the next BuildPayload does not treat the
	// applied remote state as a fresh local modification.
	yamlForHash := curYAML
	if !includeSecrets && curYAML != "" {
		yamlForHash, _ = redactTailscaleAuthKey(curYAML)
	}
	exitsAfter := collectSelectedExits(b.Snapshot())
	if len(exitsAfter) == 0 && len(curExits) > 0 {
		exitsAfter = curExits
	}

	a.mu.Lock()
	a.meta.ConfigSHA = hashConfigState(yamlForHash, curScene, exitsAfter)
	if env.Desktop != nil && env.Desktop.YAMLUpdatedAt > a.meta.YAMLUpdatedAt {
		a.meta.YAMLUpdatedAt = env.Desktop.YAMLUpdatedAt
	}
	a.meta.PrefsSHA = hashPrefsState(nextPrefs)
	if env.Desktop != nil && env.Desktop.PrefsUpdatedAt > a.meta.PrefsUpdatedAt {
		a.meta.PrefsUpdatedAt = env.Desktop.PrefsUpdatedAt
	}
	a.meta.LastTheme = nextPrefs.Theme
	if env.Shared != nil && env.Shared.ThemeUpdatedAt > a.meta.ThemeUpdatedAt {
		a.meta.ThemeUpdatedAt = env.Shared.ThemeUpdatedAt
	}
	a.saveMetaLocked()
	a.mu.Unlock()

	if a.provider != nil && (prefsChanged || configChanged) {
		a.provider.NotifySynced(prefsChanged, configChanged)
	}
	return nil
}

// MergePayload deterministically resolves 409 conflicts between local and remote
// `vane/default` envelopes: Desktop fields merge by updatedAt, IOS state is
// preserved from whichever side holds newer/present iOS data, and shared.theme
// follows newest ThemeUpdatedAt.
func (a *Adapter) MergePayload(_ context.Context, local, remote map[string]any, includeSecrets bool) (map[string]any, map[string]any, error) {
	localEnv, err := decodeEnvelope(local)
	if err != nil {
		return nil, nil, fmt.Errorf("decode local payload: %w", err)
	}
	remoteEnv, err := decodeEnvelope(remote)
	if err != nil {
		return nil, nil, fmt.Errorf("decode remote payload: %w", err)
	}

	merged := Envelope{
		Version: 1,
		Desktop: mergeDesktopPayload(localEnv.Desktop, remoteEnv.Desktop, includeSecrets),
		IOS:     mergeIOSPayload(localEnv.IOS, remoteEnv.IOS),
		Shared:  mergeSharedPayload(localEnv.Shared, remoteEnv.Shared),
	}

	if merged.Shared != nil && merged.Shared.Theme != "" && merged.Desktop != nil {
		if merged.Shared.ThemeUpdatedAt >= merged.Desktop.PrefsUpdatedAt {
			merged.Desktop.Prefs.Theme = normalizeTheme(merged.Shared.Theme)
		} else if merged.Desktop.Prefs.Theme != "" {
			merged.Shared.Theme = normalizeTheme(merged.Desktop.Prefs.Theme)
			merged.Shared.ThemeUpdatedAt = merged.Desktop.PrefsUpdatedAt
		}
	}

	var updatedAt int64
	if merged.Desktop != nil {
		updatedAt = maxInt64(merged.Desktop.YAMLUpdatedAt, merged.Desktop.PrefsUpdatedAt)
	}
	if merged.Shared != nil {
		updatedAt = maxInt64(updatedAt, merged.Shared.ThemeUpdatedAt)
	}
	updatedAt = maxInt64(updatedAt, maxInt64(localEnv.UpdatedAt, remoteEnv.UpdatedAt))
	merged.UpdatedAt = updatedAt

	normalized, err := toGenericMap(merged)
	if err != nil {
		return nil, nil, err
	}
	summary := map[string]any{
		"merged":         true,
		"hasIos":         len(merged.IOS) > 0,
		"includeSecrets": includeSecrets,
	}
	return normalized, summary, nil
}

func mergeDesktopPayload(local, remote *DesktopPayload, includeSecrets bool) *DesktopPayload {
	if local == nil && remote == nil {
		return nil
	}
	if local == nil {
		cp := *remote
		cp.SelectedExits = maps.Clone(remote.SelectedExits)
		if !includeSecrets && cp.YAML != "" {
			var had bool
			cp.YAML, had = redactTailscaleAuthKey(cp.YAML)
			cp.SecretsRedacted = cp.SecretsRedacted || had
		}
		return &cp
	}
	if remote == nil {
		cp := *local
		cp.SelectedExits = maps.Clone(local.SelectedExits)
		if !includeSecrets && cp.YAML != "" {
			var had bool
			cp.YAML, had = redactTailscaleAuthKey(cp.YAML)
			cp.SecretsRedacted = cp.SecretsRedacted || had
		}
		return &cp
	}

	out := &DesktopPayload{}
	if local.YAMLUpdatedAt >= remote.YAMLUpdatedAt {
		out.YAML = local.YAML
		out.YAMLUpdatedAt = local.YAMLUpdatedAt
		out.ActiveScene = local.ActiveScene
		out.SecretsRedacted = local.SecretsRedacted
		out.SelectedExits = mergeStringMaps(remote.SelectedExits, local.SelectedExits)
	} else {
		out.YAML = remote.YAML
		out.YAMLUpdatedAt = remote.YAMLUpdatedAt
		out.ActiveScene = remote.ActiveScene
		out.SecretsRedacted = remote.SecretsRedacted
		out.SelectedExits = mergeStringMaps(local.SelectedExits, remote.SelectedExits)
	}
	if local.PrefsUpdatedAt >= remote.PrefsUpdatedAt {
		out.Prefs = normalizePrefs(local.Prefs)
		out.PrefsUpdatedAt = local.PrefsUpdatedAt
	} else {
		out.Prefs = normalizePrefs(remote.Prefs)
		out.PrefsUpdatedAt = remote.PrefsUpdatedAt
	}
	if !includeSecrets && out.YAML != "" {
		var had bool
		out.YAML, had = redactTailscaleAuthKey(out.YAML)
		out.SecretsRedacted = out.SecretsRedacted || had
	}
	return out
}

func mergeIOSPayload(localIOS, remoteIOS map[string]any) map[string]any {
	if len(remoteIOS) == 0 && len(localIOS) == 0 {
		return nil
	}
	if len(localIOS) == 0 {
		return cloneMap(remoteIOS)
	}
	if len(remoteIOS) == 0 {
		return cloneMap(localIOS)
	}
	// Desktop never edits `ios`; pick the newer iOS timestamp if present, else remote.
	if extractTimestamp(localIOS) > extractTimestamp(remoteIOS) {
		return cloneMap(localIOS)
	}
	return cloneMap(remoteIOS)
}

func mergeSharedPayload(local, remote *SharedPayload) *SharedPayload {
	if local == nil && remote == nil {
		return nil
	}
	if local == nil {
		cp := *remote
		cp.Theme = normalizeTheme(cp.Theme)
		return &cp
	}
	if remote == nil {
		cp := *local
		cp.Theme = normalizeTheme(cp.Theme)
		return &cp
	}
	if local.ThemeUpdatedAt >= remote.ThemeUpdatedAt {
		cp := *local
		cp.Theme = normalizeTheme(cp.Theme)
		return &cp
	}
	cp := *remote
	cp.Theme = normalizeTheme(cp.Theme)
	return &cp
}

func extractTimestamp(m map[string]any) int64 {
	for _, key := range []string{"configUpdatedAt", "prefsUpdatedAt", "updatedAt"} {
		switch v := m[key].(type) {
		case float64:
			if int64(v) > 0 {
				return int64(v)
			}
		case int64:
			if v > 0 {
				return v
			}
		case json.Number:
			if n, err := v.Int64(); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func mergeStringMaps(base, overlay map[string]string) map[string]string {
	if len(base) == 0 && len(overlay) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(overlay))
	for k, v := range base {
		if v != "" {
			out[k] = v
		}
	}
	for k, v := range overlay {
		if v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractBundleYAMLScene(bundle map[string]any) (string, string) {
	if bundle == nil {
		return "", ""
	}
	yamlStr, _ := bundle["yaml"].(string)
	sceneStr, _ := bundle["scene_id"].(string)
	return yamlStr, sceneStr
}

func collectSelectedExits(snap model.TopologySnapshot) map[string]string {
	exits := make(map[string]string)
	for _, g := range snap.Groups {
		if g.Tag == "" || g.Selected == "" {
			continue
		}
		if g.Type == "" || strings.Contains(strings.ToLower(g.Type), "selector") {
			exits[g.Tag] = g.Selected
		}
	}
	if len(exits) == 0 {
		return nil
	}
	return exits
}

func normalizePrefs(p model.UIPreferences) model.UIPreferences {
	p.Theme = normalizeTheme(p.Theme)
	switch strings.ToLower(strings.TrimSpace(p.Language)) {
	case "zh", "en":
		p.Language = strings.ToLower(strings.TrimSpace(p.Language))
	case "":
		p.Language = "en"
	}
	return p
}

func normalizeTheme(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "light", "dark", "system":
		return strings.ToLower(strings.TrimSpace(t))
	default:
		return "system"
	}
}

func hashConfigState(yamlStr, scene string, exits map[string]string) string {
	h := sha256.New()
	h.Write([]byte(yamlStr))
	h.Write([]byte{0})
	h.Write([]byte(scene))
	h.Write([]byte{0})
	if len(exits) > 0 {
		keys := slices.Sorted(maps.Keys(exits))
		for _, k := range keys {
			h.Write([]byte(k))
			h.Write([]byte{'='})
			h.Write([]byte(exits[k]))
			h.Write([]byte{0})
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashPrefsState(p model.UIPreferences) string {
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func redactTailscaleAuthKey(rawYAML string) (string, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
		return rawYAML, false
	}
	root := documentMapping(&doc)
	if root == nil {
		return rawYAML, false
	}
	tsNode := findMappingValue(root, "tailscale")
	if tsNode == nil || tsNode.Kind != yaml.MappingNode {
		return rawYAML, false
	}
	removed := deleteMappingKey(tsNode, "auth_key")
	if !removed {
		return rawYAML, false
	}
	out, err := encodeYAMLNode(&doc)
	if err != nil {
		return rawYAML, false
	}
	return out, true
}

func extractTailscaleAuthKey(rawYAML string) string {
	if strings.TrimSpace(rawYAML) == "" {
		return ""
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
		return ""
	}
	root := documentMapping(&doc)
	if root == nil {
		return ""
	}
	tsNode := findMappingValue(root, "tailscale")
	if tsNode == nil || tsNode.Kind != yaml.MappingNode {
		return ""
	}
	val := findMappingValue(tsNode, "auth_key")
	if val == nil || val.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(val.Value)
}

func injectTailscaleAuthKey(rawYAML, authKey string) string {
	if strings.TrimSpace(rawYAML) == "" || strings.TrimSpace(authKey) == "" {
		return rawYAML
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
		return rawYAML
	}
	root := documentMapping(&doc)
	if root == nil {
		return rawYAML
	}
	tsNode := findMappingValue(root, "tailscale")
	if tsNode == nil || tsNode.Kind != yaml.MappingNode {
		return rawYAML
	}
	if existing := findMappingValue(tsNode, "auth_key"); existing != nil {
		existing.Kind = yaml.ScalarNode
		existing.Tag = "!!str"
		existing.Value = authKey
	} else {
		tsNode.Content = append(tsNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "auth_key"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: authKey},
		)
	}
	out, err := encodeYAMLNode(&doc)
	if err != nil {
		return rawYAML
	}
	return out
}

func documentMapping(doc *yaml.Node) *yaml.Node {
	if doc == nil {
		return nil
	}
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		if doc.Content[0].Kind == yaml.MappingNode {
			return doc.Content[0]
		}
	}
	if doc.Kind == yaml.MappingNode {
		return doc
	}
	return nil
}

func findMappingValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func deleteMappingKey(mapping *yaml.Node, key string) bool {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return true
		}
	}
	return false
}

func encodeYAMLNode(doc *yaml.Node) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func decodeEnvelope(m map[string]any) (Envelope, error) {
	if len(m) == 0 {
		return Envelope{Version: 1}, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return Envelope{}, err
	}
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return Envelope{}, err
	}
	if env.Version == 0 {
		env.Version = 1
	}
	return env, nil
}

func toGenericMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return nil
	}
	var cp map[string]any
	if err := json.Unmarshal(raw, &cp); err != nil {
		return nil
	}
	return cp
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
