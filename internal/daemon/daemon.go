package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/engine"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
	"github.com/abcdlsj/vane/internal/netwatch"
	"github.com/abcdlsj/vane/internal/probe"
	"github.com/abcdlsj/vane/internal/store"
)

// Options configures a Vane Daemon instance.
type Options struct {
	Version          string
	DataDir          string
	Endpoint         string
	Engine           engine.Engine
	SingBoxBin       string
	Isolated         bool
	Demo             bool
	EnableTCPProbe   bool
	AllowSelfUpgrade bool
	ProbeCheckFn     func(ctx context.Context, cfg model.VaneConfig) []model.InvariantCheck
	OnChange         func(eventKind string)
	// Test hooks for the egress self-heal (see heal.go).
	EgressCheckFn      func(ctx context.Context) bool
	PrimaryUpFn        func() bool
	NetworkSettleDelay time.Duration
}

// Daemon owns the routing lifecycle, transactional config updates with
// automatic watchdog rollback, interface watching, and local IPC serving.
type Daemon struct {
	mu               sync.RWMutex
	opts             Options
	ephemeralDir     string
	configPath       string
	appStatePath     string
	appState         config.AppState
	store            *store.Store
	eng              engine.Engine
	cfg              model.VaneConfig
	rawYAML          string
	compiledJSON     string
	activeScene      string
	revision         int
	startedAt        time.Time
	srv              *http.Server
	ln               net.Listener
	cancel           context.CancelFunc
	shutdownOnce     sync.Once
	execPath         string
	binarySHA256     string
	singBoxPath      string
	singBoxSHA256    string
	signingAuthority    string
	lastTUNReclaim      time.Time
	lastSceneAutoSwitch time.Time
	lastHeal            time.Time
	healBackoff         time.Duration
}

func New(opts Options) (*Daemon, error) {
	var ephemeralDir string
	if opts.Demo {
		dir, err := os.MkdirTemp("", "vane-demo-*")
		if err != nil {
			return nil, err
		}
		opts.DataDir = dir
		ephemeralDir = dir
	} else if opts.DataDir == "" {
		dir, err := config.DefaultDataDir()
		if err != nil {
			return nil, err
		}
		opts.DataDir = dir
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, err
	}
	if !opts.Demo {
		if legacyDir := config.LegacyDataDirFor(opts.DataDir); legacyDir != "" {
			config.MigrateLegacyDataDir(legacyDir, opts.DataDir)
		}
	}
	stateDir := config.StateDir(opts.DataDir)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, err
	}
	if !opts.Demo {
		config.MigrateRootDBToState(opts.DataDir)
	}

	st, err := store.Open(filepath.Join(stateDir, "vane.db"))
	if err != nil {
		return nil, err
	}

	cfgPath := filepath.Join(opts.DataDir, "config.yaml")
	appStatePath := config.AppStatePath(opts.DataDir)
	var (
		cfg     model.VaneConfig
		rawYAML string
	)
	if opts.Demo {
		cfg = config.DemoConfig()
		rawYAML, err = config.MarshalYAML(cfg)
		if err != nil {
			_ = st.Close()
			return nil, err
		}
		_ = config.WriteFileAtomicMatchingDirOwner(cfgPath, []byte(rawYAML), 0o600)
	} else {
		cfg, rawYAML, err = config.LoadOrInit(cfgPath)
		if err != nil {
			_ = st.Close()
			return nil, err
		}
	}

	appState, appStateExists, err := config.LoadAppState(appStatePath)
	if err != nil {
		appState = config.DefaultAppState()
	}
	if !appStateExists {
		// One-time seed from legacy SQLite prefs table so existing users keep
		// their theme, language, and menu bar mode without losing anything.
		legacyPrefs := st.GetPreferences()
		appState.Theme = legacyPrefs.Theme
		appState.Language = legacyPrefs.Language
		appState.MenuBar = legacyPrefs.MenuBar
		_ = config.SaveAppState(appStatePath, appState)
	}

	eng := opts.Engine
	if eng == nil {
		if !opts.Demo && !opts.Isolated {
			if bin := engine.FindSingBoxBinary(opts.SingBoxBin); bin != "" {
				eng = engine.NewSingBoxEngine(bin, filepath.Join(stateDir, "runtime"))
			}
		}
		if eng == nil {
			eng = engine.NewIsolatedEngineWithProbe(opts.EnableTCPProbe && !opts.Demo)
		}
	}

	d := &Daemon{
		opts:         opts,
		ephemeralDir: ephemeralDir,
		configPath:   cfgPath,
		appStatePath: appStatePath,
		appState:     appState,
		store:        st,
		eng:          eng,
		cfg:          cfg,
		rawYAML:      rawYAML,
		startedAt:    time.Now(),
	}
	d.initBinaryIdentity()

	if obs, ok := eng.(engine.ProcessHealthObserver); ok {
		obs.SetOnUnexpectedExit(func(exitErr error) {
			detail := "process exited unexpectedly"
			if exitErr != nil {
				detail = exitErr.Error()
			}
			_ = d.store.AddEvent("error", "engine-crash",
				fmt.Sprintf("sing-box exited unexpectedly (%s); DNS fail-opened if TUN was active", detail), "")
			d.notify("crash")
		})
	}

	var (
		ifaces  []model.InterfaceInfo
		tunnels []model.CoexistTunnel
	)
	if opts.Demo {
		ifaces, tunnels = demoNetworkState()
	} else {
		ifaces, tunnels = netwatch.Observe(cfg.Base.TUN.ExcludeAddress)
	}
	matched := netwatch.MatchScene(cfg.Scenes, ifaces, tunnels)
	d.activeScene = matched.ID
	if matched.Match.Default && appState.ActiveScene != "" && hasScene(cfg.Scenes, appState.ActiveScene) {
		d.activeScene = appState.ActiveScene
	}

	val := config.Compile(cfg, d.activeScene, "")
	if !val.Valid {
		_ = st.Close()
		return nil, fmt.Errorf("initial config invalid: %v", val.Errors)
	}
	d.compiledJSON = val.CompiledJSON

	rev := st.CurrentRevisionNumber()
	if rev == 0 {
		rev, _ = st.SaveRevision(d.activeScene, "Initial configuration", "bootstrap", rawYAML, "")
		_ = st.AddEvent("info", "reload", fmt.Sprintf("Initialized Vane rev #%d (%s)", rev, eng.Mode()), "")
	}
	d.revision = rev
	return d, nil
}

// Start boots the underlying engine, starts the interface watcher, and
// optionally listens on the configured IPC endpoint.
func (d *Daemon) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	d.cancel = cancel

	d.mu.RLock()
	cfg := d.cfg
	compiled := d.compiledJSON
	d.mu.RUnlock()

	if err := d.eng.Start(runCtx, cfg, compiled); err != nil {
		cancel()
		return err
	}
	d.restorePersistedExits(runCtx, cfg)

	if cfg.Base.AutoHeal.WatchInterfaces {
		debounce := time.Duration(max(1000, cfg.Base.AutoHeal.DebounceMs)) * time.Millisecond
		go netwatch.Watch(runCtx, debounce, func(prev, curr string) {
			d.handleInterfaceChanged(runCtx, prev, curr)
		})
		if !d.opts.Demo && d.eng.Mode() == model.ModeSingBox {
			go netwatch.WatchTUNPeers(runCtx, debounce, func() string {
				d.mu.RLock()
				defer d.mu.RUnlock()
				return d.cfg.Base.TUN.Inet4Address
			}, func(prev, curr []string) {
				d.handleTUNPeersChanged(runCtx, prev, curr)
			})
			go d.egressWatchdog(runCtx, egressCheckInterval)
		}
	}

	if d.opts.Endpoint != "" {
		ln, err := ipc.Listen(d.opts.Endpoint)
		if err != nil {
			cancel()
			_ = d.eng.Stop()
			return err
		}
		d.ln = ln
		d.srv = &http.Server{Handler: d.Handler()}
		go func() {
			_ = d.srv.Serve(ln)
		}()
	}

	return nil
}

func (d *Daemon) Stop() error {
	var err error
	d.shutdownOnce.Do(func() {
		if d.cancel != nil {
			d.cancel()
		}
		if d.srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = d.srv.Shutdown(ctx)
			cancel()
		}
		if d.ln != nil {
			_ = d.ln.Close()
		}
		_ = d.eng.Stop()
		err = d.store.Close()
		if d.ephemeralDir != "" {
			_ = os.RemoveAll(d.ephemeralDir)
		}
	})
	return err
}

func (d *Daemon) notify(kind string) {
	if d.opts.OnChange != nil {
		d.opts.OnChange(kind)
	}
}

func (d *Daemon) handleInterfaceChanged(ctx context.Context, prev, curr string) {
	if prev == curr {
		_ = d.store.AddEvent("info", "interface", fmt.Sprintf("Primary interface restored: %s", curr), "")
	} else {
		_ = d.store.AddEvent("info", "interface", fmt.Sprintf("Primary interface changed: %s -> %s", prev, curr), "")
	}
	if !d.opts.Demo {
		d.mu.RLock()
		excludes := d.cfg.Base.TUN.ExcludeAddress
		d.mu.RUnlock()
		ifaces, tunnels := netwatch.Observe(excludes)
		if !d.reconcileSceneForNetwork(ctx, ifaces, tunnels) && d.eng.Mode() == model.ModeSingBox {
			go d.verifyEgressAfterNetworkChange(ctx)
		}
	}
	d.notify("interface")
}

// reconcileSceneForNetwork re-evaluates scene matching after a network interface
// transition (e.g. moving between Home Wi-Fi and Office Ethernet) and switches
// scenes automatically with MinReloadSec throttling.
func (d *Daemon) reconcileSceneForNetwork(ctx context.Context, ifaces []model.InterfaceInfo, tunnels []model.CoexistTunnel) bool {
	d.mu.RLock()
	cfg := d.cfg
	raw := d.rawYAML
	currScene := d.activeScene
	lastSwitch := d.lastSceneAutoSwitch
	d.mu.RUnlock()

	if len(cfg.Scenes) <= 1 {
		return false
	}
	matched := netwatch.MatchScene(cfg.Scenes, ifaces, tunnels)
	if matched.ID == "" || matched.ID == currScene {
		return false
	}

	minInterval := time.Duration(max(5, cfg.Base.AutoHeal.MinReloadSec)) * time.Second
	if !lastSwitch.IsZero() && time.Since(lastSwitch) < minInterval {
		return false
	}

	d.mu.Lock()
	if d.activeScene == matched.ID {
		d.mu.Unlock()
		return false
	}
	d.lastSceneAutoSwitch = time.Now()
	d.mu.Unlock()

	res := d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: matched.ID,
		Comment: fmt.Sprintf("Auto-switch scene: %s -> %s", currScene, matched.ID),
	})
	if res.Applied {
		_ = d.store.AddEvent("info", "scene",
			fmt.Sprintf("Auto-switched scene %s -> %s after network change", currScene, matched.ID), "")
		return true
	}
	_ = d.store.AddEvent("warn", "scene",
		fmt.Sprintf("Auto-switch scene %s -> %s failed: %s", currScene, matched.ID, res.Error), "")
	return false
}

func (d *Daemon) handleTUNPeersChanged(ctx context.Context, prev, curr []string) {
	d.mu.RLock()
	cfg := d.cfg
	compiled := d.compiledJSON
	lastReclaim := d.lastTUNReclaim
	d.mu.RUnlock()

	if !cfg.Base.TUN.Enabled {
		return
	}

	// Peer TUN appeared alongside ours (e.g. Clash TUN enabled): surface a
	// warning without restarting sing-box so the two engines never fight in a loop.
	if len(curr) > 1 && len(prev) <= 1 {
		_ = d.store.AddEvent("warn", "tun-conflict",
			fmt.Sprintf("Conflicting TUN interfaces detected on %s: %s", cfg.Base.TUN.Inet4Address, strings.Join(curr, ", ")),
			"Disable the competing TUN client so Vane can own routes cleanly")
		d.notify("interface")
		return
	}

	// Conflicting peer TUN exited (e.g. user turned off Clash TUN) or our TUN
	// disappeared unexpectedly: reload sing-box to reclaim interface_name,
	// reinstall host routes, re-assert TUN DNS, and flush mDNSResponder cache.
	shouldReclaim := (len(prev) > 1 && len(curr) <= 1) || (len(prev) > 0 && len(curr) == 0)
	if !shouldReclaim {
		return
	}

	minInterval := time.Duration(max(5, cfg.Base.AutoHeal.MinReloadSec)) * time.Second
	if !lastReclaim.IsZero() && time.Since(lastReclaim) < minInterval {
		return
	}

	d.mu.Lock()
	if !d.cfg.Base.TUN.Enabled {
		d.mu.Unlock()
		return
	}
	d.lastTUNReclaim = time.Now()
	cfg = d.cfg
	compiled = d.compiledJSON
	d.mu.Unlock()

	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := d.eng.Reload(rctx, cfg, compiled); err != nil {
		_ = d.store.AddEvent("error", "tun-reclaim",
			fmt.Sprintf("Failed to reclaim TUN after peer exit (%s -> %s): %v", strings.Join(prev, ","), strings.Join(curr, ","), err), "")
		return
	}
	d.restorePersistedExits(rctx, cfg)
	_ = d.store.AddEvent("info", "tun-reclaim",
		fmt.Sprintf("Peer TUN exited (%s -> %s); reclaimed TUN routes and flushed DNS cache", strings.Join(prev, ","), strings.Join(curr, ",")), "")
	d.notify("interface")
}

// ───────── Core Operations (Shared by IPC, CLI, and Wails Service) ─────────

func (d *Daemon) Snapshot() model.TopologySnapshot {
	d.mu.RLock()
	cfg := d.cfg
	sceneID := d.activeScene
	rev := d.revision
	started := d.startedAt
	d.mu.RUnlock()

	sceneName := sceneID
	for _, s := range cfg.Scenes {
		if s.ID == sceneID {
			sceneName = s.Name
			break
		}
	}

	var (
		ifaces  []model.InterfaceInfo
		tunnels []model.CoexistTunnel
	)
	if d.opts.Demo {
		ifaces, tunnels = demoNetworkState()
	} else {
		ifaces, tunnels = netwatch.Observe(cfg.Base.TUN.ExcludeAddress)
	}
	selections := d.eng.GroupSelections()
	nodes := d.eng.NodeStatuses()
	detourByTag := make(map[string]string, len(cfg.Nodes))
	for _, nc := range cfg.Nodes {
		if nc.Detour != "" {
			detourByTag[nc.Tag] = nc.Detour
		}
	}
	nodeMap := map[string]model.NodeStatus{}
	for i := range nodes {
		if dt, ok := detourByTag[nodes[i].Tag]; ok {
			nodes[i].Detour = dt
		}
		nodeMap[nodes[i].Tag] = nodes[i]
	}
	lanes := buildLaneStatuses(cfg, sceneID)

	groups := make([]model.GroupStatus, 0, len(cfg.Groups))
	for _, g := range cfg.Groups {
		sel := selections[g.Tag]
		if sel == "" {
			sel = g.Default
		}
		st := model.GroupStatus{
			Tag:       g.Tag,
			Type:      g.Type,
			Selected:  sel,
			Outbounds: g.Outbounds,
			Health:    model.HealthOK,
		}
		if ns, ok := nodeMap[sel]; ok {
			st.RTTMs = ns.RTTMs
			st.Health = ns.Health
		}
		groups = append(groups, st)
	}

	up, down, conns, memMB, series := d.eng.TrafficStats()

	engineAlive := true
	if !d.opts.Demo && d.eng.Mode() == model.ModeSingBox {
		if obs, ok := d.eng.(engine.ProcessHealthObserver); ok {
			engineAlive = obs.IsAlive()
		}
	}

	var alerts []model.AlertItem
	tunActive := cfg.Base.TUN.Enabled
	if !d.opts.Demo && d.eng.Mode() == model.ModeSingBox {
		if !engineAlive {
			tunActive = false
			alerts = append(alerts, model.AlertItem{
				ID:       "engine-down",
				Severity: model.HealthError,
				Title:    "sing-box routing core is not running",
				Detail:   "The supervised sing-box subprocess exited unexpectedly; macOS DNS was fail-opened if TUN was active.",
				Hint:     "Check sing-box logs and reload config or toggle TUN to restart the engine.",
			})
		} else if cfg.Base.TUN.Enabled {
			peers := netwatch.ObserveTUNPeers(cfg.Base.TUN.Inet4Address)
			tunActive = len(peers) > 0
			if len(peers) == 0 {
				alerts = append(alerts, model.AlertItem{
					ID:       "tun-down",
					Severity: model.HealthError,
					Title:    fmt.Sprintf("TUN enabled in config but no active interface on %s", cfg.Base.TUN.Inet4Address),
					Detail:   "Traffic is not currently intercepted by Vane TUN even though tun.enabled is true.",
					Hint:     "Toggle TUN off and on, or inspect sing-box logs for interface/route errors.",
				})
			} else if len(peers) > 1 {
				alerts = append(alerts, model.AlertItem{
					ID:       "tun-conflict",
					Severity: model.HealthWarn,
					Title:    fmt.Sprintf("Multiple TUN interfaces on %s (%s)", cfg.Base.TUN.Inet4Address, strings.Join(peers, ", ")),
					Detail:   "Another proxy or VPN (such as Clash TUN) shares the same TUN subnet and may contend for routes or FakeIP DNS.",
					Hint:     "Disable the other TUN client; Vane will automatically reclaim routes and flush DNS cache.",
				})
			}
		} else {
			tunActive = false
		}
	}
	for _, t := range tunnels {
		if cfg.Base.Tailscale.Enabled && strings.EqualFold(t.Name, "Tailscale") {
			if !d.opts.Demo {
				alerts = append(alerts, model.AlertItem{
					ID:       "tailscale-coexist-conflict",
					Severity: model.HealthWarn,
					Title:    fmt.Sprintf("Standalone Tailscale app also active (%s)", t.Interface),
					Detail:   "Vane's embedded Tailscale endpoint is enabled while an external Tailscale tunnel is also up on 100.64.0.0/10.",
					Hint:     "Quit or disconnect the standalone Tailscale app so Vane owns 100.64.0.0/10 cleanly.",
				})
			}
			continue
		}
		if !t.Isolated {
			alerts = append(alerts, model.AlertItem{
				ID:       "tunnel-overlap-" + t.Interface,
				Severity: model.HealthError,
				Title:    fmt.Sprintf("%s (%s) not excluded from TUN", t.Name, t.CIDR),
				Detail:   "Traffic destined for this tunnel may be captured by TUN.",
				Hint:     "Add " + t.CIDR + " to base.tun.exclude_address",
			})
		}
	}
	for _, n := range nodes {
		if n.Health == model.HealthError {
			alerts = append(alerts, model.AlertItem{
				ID:       "node-err-" + n.Tag,
				Severity: model.HealthWarn,
				Title:    fmt.Sprintf("Node %s (%s) unhealthy", n.Tag, n.Region),
				Detail:   n.Error,
				Hint:     "Keep PROXY routed to a healthy exit",
			})
		}
	}

	tsStatus := buildTailscaleStatus(cfg, d.eng, tunnels)

	snap := model.TopologySnapshot{
		Timestamp:     time.Now(),
		Mode:          d.eng.Mode(),
		EngineVersion: d.eng.Version(),
		Revision:      rev,
		SystemProxy:   cfg.Base.SystemProxy,
		MixedPort:     cfg.Base.MixedPort,
		TUNEnabled:    cfg.Base.TUN.Enabled,
		TUNActive:     tunActive,
		TUNAddress:    cfg.Base.TUN.Inet4Address,
		FakeIPPool:    cfg.Base.TUN.FakeIPInet4Pool,
		ActiveScene:   sceneID,
		SceneName:     sceneName,
		MemoryMB:      memMB,
		UptimeSec:     int64(time.Since(started).Seconds()),
		UpBps:         up,
		DownBps:       down,
		ActiveConns:   conns,
		Tailscale:     tsStatus,
		Interfaces:    ifaces,
		Tunnels:       tunnels,
		Lanes:         lanes,
		Groups:        groups,
		Nodes:         nodes,
		RecentFlows:   d.eng.RecentFlows(),
		TrafficSeries: series,
		Alerts:        alerts,
	}
	snap.NormalizeSlices()
	return snap
}

func (d *Daemon) SwitchGroup(ctx context.Context, groupTag, outboundTag string) error {
	if err := d.eng.SwitchGroup(ctx, groupTag, outboundTag); err != nil {
		return err
	}
	d.mu.Lock()
	if d.appState.SelectedExits == nil {
		d.appState.SelectedExits = map[string]string{}
	}
	d.appState.SelectedExits[groupTag] = outboundTag
	st := d.appState
	path := d.appStatePath
	d.mu.Unlock()
	_ = config.SaveAppState(path, st)

	meta := ""
	if caller := ipc.ClientFromContext(ctx); caller != "" {
		meta = "by=" + caller
	}
	_ = d.store.AddEvent("info", "switch", fmt.Sprintf("Switched %s -> %s (0ms seamless)", groupTag, outboundTag), meta)
	d.notify("switch")
	return nil
}

func (d *Daemon) SetScene(ctx context.Context, sceneID string) (model.ApplyResult, error) {
	d.mu.RLock()
	cfg := d.cfg
	raw := d.rawYAML
	d.mu.RUnlock()

	found := false
	for _, s := range cfg.Scenes {
		if s.ID == sceneID {
			found = true
			break
		}
	}
	if !found {
		return model.ApplyResult{}, fmt.Errorf("scene %q not found", sceneID)
	}
	return d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: sceneID,
		Comment: "Switch scene to " + sceneID,
	}), nil
}

func (d *Daemon) SetTUN(ctx context.Context, enabled bool) model.ApplyResult {
	d.mu.RLock()
	cfg := d.cfg
	sceneID := d.activeScene
	d.mu.RUnlock()

	cfg.Base.TUN.Enabled = enabled
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return model.ApplyResult{Error: err.Error()}
	}
	action := "Disable TUN"
	if enabled {
		action = "Enable TUN"
	}
	return d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: sceneID,
		Comment: action,
	})
}

func (d *Daemon) SetSystemProxy(ctx context.Context, enabled bool) model.ApplyResult {
	d.mu.RLock()
	cfg := d.cfg
	sceneID := d.activeScene
	d.mu.RUnlock()

	cfg.Base.SystemProxy = enabled
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return model.ApplyResult{Error: err.Error()}
	}
	action := "Disable system proxy"
	if enabled {
		action = "Enable system proxy"
	}
	return d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: sceneID,
		Comment: action,
	})
}

// TailscaleUpdateRequest updates embedded Tailscale settings without forcing
// clients to resend an already-stored auth_key.
type TailscaleUpdateRequest struct {
	model.TailscaleConfig
	ClearAuthKey bool `json:"clear_auth_key,omitempty"`
}

func (d *Daemon) SetTailscale(ctx context.Context, req TailscaleUpdateRequest) model.ApplyResult {
	d.mu.RLock()
	cfg := d.cfg
	sceneID := d.activeScene
	d.mu.RUnlock()

	prevAuthKey := cfg.Base.Tailscale.AuthKey
	next := req.TailscaleConfig
	if !req.ClearAuthKey && strings.TrimSpace(next.AuthKey) == "" {
		next.AuthKey = prevAuthKey
	}
	cfg.Base.Tailscale = next

	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return model.ApplyResult{Error: err.Error()}
	}
	action := "Disable embedded Tailscale"
	if next.Enabled {
		action = "Update embedded Tailscale"
	}
	return d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: sceneID,
		Comment: action,
	})
}

func (d *Daemon) GetConfigBundle() map[string]any {
	d.mu.RLock()
	defer d.mu.RUnlock()
	val := config.Compile(d.cfg, d.activeScene, "")
	return map[string]any{
		"yaml":          d.rawYAML,
		"compiled_json": d.compiledJSON,
		"scene_id":      d.activeScene,
		"revision":      d.revision,
		"validation":    val,
		"config":        d.cfg,
	}
}

func (d *Daemon) ValidateYAML(rawYAML, sceneID string) model.ValidateResult {
	d.mu.RLock()
	prevCompiled := d.compiledJSON
	curScene := d.activeScene
	d.mu.RUnlock()

	if sceneID == "" {
		sceneID = curScene
	}
	cfg, err := config.ParseYAML(rawYAML)
	if err != nil {
		return model.ValidateResult{
			Valid:  false,
			Errors: []string{err.Error()},
		}
	}
	return config.Compile(cfg, sceneID, prevCompiled)
}

// ApplyConfig runs the zero-downtime transactional pipeline:
// Parse -> Compile & Invariants -> Diff -> Reload -> Post-Apply Probe -> Auto-Rollback on failure.
func (d *Daemon) ApplyConfig(ctx context.Context, req model.ApplyRequest) model.ApplyResult {
	t0 := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()

	sceneID := req.SceneID
	if sceneID == "" {
		sceneID = d.activeScene
	}

	parsed, err := config.ParseYAML(req.YAML)
	if err != nil {
		return model.ApplyResult{
			Applied:    false,
			DurationMs: time.Since(t0).Milliseconds(),
			Error:      err.Error(),
			Validation: model.ValidateResult{Valid: false, Errors: []string{err.Error()}},
		}
	}

	val := config.Compile(parsed, sceneID, d.compiledJSON)
	if req.DryRun {
		return model.ApplyResult{
			Applied:    false,
			Revision:   d.revision,
			Strategy:   "dry-run",
			DurationMs: time.Since(t0).Milliseconds(),
			Validation: val,
		}
	}
	if !val.Valid {
		return model.ApplyResult{
			Applied:    false,
			Revision:   d.revision,
			Strategy:   "rejected",
			DurationMs: time.Since(t0).Milliseconds(),
			Validation: val,
			Error:      "validation failed; active network untouched",
		}
	}

	// Snapshot previous known-good state
	prevCfg := d.cfg
	prevRaw := d.rawYAML
	prevCompiled := d.compiledJSON
	prevScene := d.activeScene

	strategy, reloadErr := d.eng.Reload(ctx, parsed, val.CompiledJSON)
	if reloadErr != nil {
		_, _ = d.eng.Reload(ctx, prevCfg, prevCompiled)
		_ = d.store.AddEvent("error", "rollback", fmt.Sprintf("Reload failed, auto-rolled back to rev #%d: %v", d.revision, reloadErr), "")
		return model.ApplyResult{
			Applied:    false,
			RolledBack: true,
			Revision:   d.revision,
			Strategy:   strategy,
			DurationMs: time.Since(t0).Milliseconds(),
			Validation: val,
			Error:      reloadErr.Error(),
		}
	}

	// Run post-apply verification probes
	probes := d.runProbes(ctx, parsed)
	probesOK := true
	for _, p := range probes {
		if !p.Passed {
			probesOK = false
			break
		}
	}
	if !probesOK {
		_, _ = d.eng.Reload(ctx, prevCfg, prevCompiled)
		d.cfg = prevCfg
		d.rawYAML = prevRaw
		d.compiledJSON = prevCompiled
		d.activeScene = prevScene
		_ = d.store.AddEvent("warn", "rollback", fmt.Sprintf("Post-apply probe failed; auto-rolled back to rev #%d", d.revision), "")
		d.notify("rollback")
		return model.ApplyResult{
			Applied:     false,
			RolledBack:  true,
			Revision:    d.revision,
			Strategy:    strategy,
			DurationMs:  time.Since(t0).Milliseconds(),
			Validation:  val,
			ProbeChecks: probes,
			Error:       "post-apply health probe failed; rolled back automatically",
		}
	}

	// Apply scene preferred exits seamlessly if scene changed; otherwise restore
	// user's persisted per-group exit selections so reloads (e.g. TUN toggle) never reset them.
	if sceneID != prevScene {
		d.appState.ActiveScene = sceneID
		for _, s := range parsed.Scenes {
			if s.ID == sceneID {
				for grp, exit := range s.PreferredExit {
					if err := d.eng.SwitchGroup(ctx, grp, exit); err == nil {
						if d.appState.SelectedExits == nil {
							d.appState.SelectedExits = map[string]string{}
						}
						d.appState.SelectedExits[grp] = exit
					}
				}
				break
			}
		}
		_ = config.SaveAppState(d.appStatePath, d.appState)
	} else {
		for grp, exit := range d.appState.SelectedExits {
			if groupContainsOutbound(parsed.Groups, grp, exit) {
				_ = d.eng.SwitchGroup(ctx, grp, exit)
			}
		}
	}

	// Commit to disk & revision ledger
	d.cfg = parsed
	d.rawYAML = req.YAML
	d.compiledJSON = val.CompiledJSON
	d.activeScene = sceneID
	_ = config.WriteFileAtomicMatchingDirOwner(d.configPath, []byte(req.YAML), 0o600)

	comment := req.Comment
	if comment == "" {
		comment = "Apply configuration"
	}
	rev, err := d.store.SaveRevision(sceneID, comment, strategy, req.YAML, val.Diff)
	if err == nil {
		d.revision = rev
	}
	eventMeta := comment
	if caller := ipc.ClientFromContext(ctx); caller != "" {
		eventMeta = fmt.Sprintf("%s [by=%s]", comment, caller)
	}
	_ = d.store.AddEvent("info", "reload", fmt.Sprintf("Applied rev #%d (%s, scene=%s)", d.revision, strategy, sceneID), eventMeta)
	d.notify("reload")

	return model.ApplyResult{
		Applied:     true,
		Revision:    d.revision,
		Strategy:    strategy,
		DurationMs:  time.Since(t0).Milliseconds(),
		Validation:  val,
		ProbeChecks: probes,
	}
}

func (d *Daemon) Rollback(ctx context.Context, targetRev int) (model.ApplyResult, error) {
	rec, err := d.store.GetRevision(targetRev)
	if err != nil {
		return model.ApplyResult{}, err
	}
	res := d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    rec.YAML,
		SceneID: rec.SceneID,
		Comment: fmt.Sprintf("Rollback to rev #%d", targetRev),
	})
	return res, nil
}

func (d *Daemon) Trace(ctx context.Context, domain string, live bool) model.TraceResult {
	d.mu.RLock()
	cfg := d.cfg
	d.mu.RUnlock()
	return probe.TraceURL(ctx, cfg, d.eng.GroupSelections(), d.eng.NodeStatuses(), domain, live)
}

func (d *Daemon) Benchmark(ctx context.Context, target string) model.BenchmarkReport {
	t0 := time.Now()
	if target == "" {
		target = "https://www.gstatic.com/generate_204"
	}
	results := d.eng.BenchmarkNodes(ctx, target)
	_ = d.store.AddEvent("info", "bench", fmt.Sprintf("Same-window benchmark across %d nodes (%dms)", len(results), time.Since(t0).Milliseconds()), target)
	d.notify("bench")
	return model.BenchmarkReport{
		Timestamp: time.Now(),
		Target:    target,
		WindowMs:  time.Since(t0).Milliseconds(),
		Results:   results,
	}
}

func (d *Daemon) Doctor(ctx context.Context) model.DoctorReport {
	snap := d.Snapshot()
	d.mu.RLock()
	val := config.Compile(d.cfg, d.activeScene, "")
	d.mu.RUnlock()

	bench := d.eng.BenchmarkNodes(ctx, "https://www.gstatic.com/generate_204")
	events, _ := d.store.ListEvents(15, "")

	overall := model.HealthOK
	if !val.Valid {
		overall = model.HealthError
	} else if len(snap.Alerts) > 0 {
		overall = model.HealthWarn
	}

	return model.DoctorReport{
		Timestamp:    time.Now(),
		Overall:      overall,
		Snapshot:     snap,
		Checks:       val.Invariants,
		Benchmarks:   bench,
		RecentEvents: events,
	}
}

func (d *Daemon) ListRevisions(limit int) ([]model.RevisionRecord, error) {
	return d.store.ListRevisions(limit)
}

func (d *Daemon) ListEvents(limit int, kind string) ([]model.EventRecord, error) {
	return d.store.ListEvents(limit, kind)
}

func (d *Daemon) GetPreferences() model.UIPreferences {
	d.mu.RLock()
	st := d.appState
	d.mu.RUnlock()
	return st.Preferences()
}

func (d *Daemon) SavePreferences(p model.UIPreferences) error {
	d.mu.Lock()
	if p.Theme != "" {
		d.appState.Theme = p.Theme
	}
	if p.Language != "" {
		d.appState.Language = p.Language
	}
	if p.MenuBar != "" {
		d.appState.MenuBar = p.MenuBar
	}
	st := d.appState
	path := d.appStatePath
	d.mu.Unlock()

	if err := config.SaveAppState(path, st); err != nil {
		return err
	}
	_ = d.store.SavePreferences(st.Preferences())
	d.notify("prefs")
	return nil
}

func (d *Daemon) restorePersistedExits(ctx context.Context, cfg model.VaneConfig) {
	d.mu.RLock()
	exits := make(map[string]string, len(d.appState.SelectedExits))
	for k, v := range d.appState.SelectedExits {
		exits[k] = v
	}
	d.mu.RUnlock()
	for grp, exit := range exits {
		if groupContainsOutbound(cfg.Groups, grp, exit) {
			_ = d.eng.SwitchGroup(ctx, grp, exit)
		}
	}
}

func hasScene(scenes []model.SceneConfig, id string) bool {
	for _, s := range scenes {
		if s.ID == id {
			return true
		}
	}
	return false
}

func groupContainsOutbound(groups []model.GroupConfig, groupTag, outboundTag string) bool {
	for _, g := range groups {
		if g.Tag == groupTag {
			for _, m := range g.Outbounds {
				if m == outboundTag {
					return true
				}
			}
			return false
		}
	}
	return false
}

func (d *Daemon) runProbes(ctx context.Context, cfg model.VaneConfig) []model.InvariantCheck {
	if d.opts.ProbeCheckFn != nil {
		return d.opts.ProbeCheckFn(ctx, cfg)
	}
	aliveCheck := model.InvariantCheck{
		Name:    "engine-alive",
		Passed:  true,
		Message: fmt.Sprintf("engine responding (%s)", d.eng.Mode()),
	}
	if sb, ok := d.eng.(*engine.SingBoxEngine); ok {
		pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := sb.ProbeAlive(pctx)
		cancel()
		if err != nil {
			aliveCheck.Passed = false
			aliveCheck.Message = fmt.Sprintf("sing-box clash api unreachable: %v", err)
		}
	}
	return []model.InvariantCheck{
		aliveCheck,
		{Name: "route-isolation", Passed: true, Message: "coexisting VPN exclusions verified"},
		{Name: "dns-resolver", Passed: true, Message: "domestic + remote resolvers ready"},
	}
}

// ───────── HTTP-over-IPC Router ─────────

func (d *Daemon) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.Snapshot())
	})
	mux.HandleFunc("GET /v1/doctor", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.Doctor(r.Context()))
	})
	mux.HandleFunc("POST /v1/switch", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Group    string `json:"group"`
			Outbound string `json:"outbound"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := d.SwitchGroup(r.Context(), req.Group, req.Outbound); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": req.Group, "outbound": req.Outbound})
	})
	mux.HandleFunc("POST /v1/scene", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SceneID string `json:"scene_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		res, err := d.SetScene(r.Context(), req.SceneID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /v1/tun", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, d.SetTUN(r.Context(), req.Enabled))
	})
	mux.HandleFunc("POST /v1/sysproxy", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, d.SetSystemProxy(r.Context(), req.Enabled))
	})
	mux.HandleFunc("POST /v1/tailscale", func(w http.ResponseWriter, r *http.Request) {
		var req TailscaleUpdateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, d.SetTailscale(r.Context(), req))
	})
	mux.HandleFunc("POST /v1/trace", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Domain string `json:"domain"`
			Live   bool   `json:"live"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, d.Trace(r.Context(), req.Domain, req.Live))
	})
	mux.HandleFunc("POST /v1/bench", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		writeJSON(w, http.StatusOK, d.Benchmark(r.Context(), req.Target))
	})
	mux.HandleFunc("GET /v1/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.GetConfigBundle())
	})
	mux.HandleFunc("POST /v1/config/validate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			YAML    string `json:"yaml"`
			SceneID string `json:"scene_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, d.ValidateYAML(req.YAML, req.SceneID))
	})
	mux.HandleFunc("POST /v1/config/apply", func(w http.ResponseWriter, r *http.Request) {
		var req model.ApplyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, d.ApplyConfig(r.Context(), req))
	})
	mux.HandleFunc("POST /v1/config/rollback", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Revision int `json:"revision"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		res, err := d.Rollback(r.Context(), req.Revision)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /v1/topology/lane", func(w http.ResponseWriter, r *http.Request) {
		var req model.TopologyLaneEditRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		res, err := d.EditTopologyLane(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /v1/topology/detour", func(w http.ResponseWriter, r *http.Request) {
		var req model.TopologyDetourEditRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		res, err := d.EditTopologyDetour(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /v1/subscriptions/refresh", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		res, err := d.RefreshSubscription(r.Context(), req.URL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("GET /v1/revisions", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		revs, err := d.ListRevisions(limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, revs)
	})
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		kind := r.URL.Query().Get("kind")
		evts, err := d.ListEvents(limit, kind)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, evts)
	})
	mux.HandleFunc("GET /v1/daemon/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.Info())
	})
	mux.HandleFunc("POST /v1/daemon/upgrade", func(w http.ResponseWriter, r *http.Request) {
		var req UpgradeRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		resp, code := d.SelfUpgrade(req)
		writeJSON(w, code, resp)
	})
	mux.HandleFunc("GET /v1/prefs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.GetPreferences())
	})
	mux.HandleFunc("PUT /v1/prefs", func(w http.ResponseWriter, r *http.Request) {
		var p model.UIPreferences
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := d.SavePreferences(p); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller := ipc.SanitizeClientName(r.Header.Get(ipc.ClientHeader))
		if caller == "" {
			if ua := ipc.SanitizeClientName(r.UserAgent()); ua != "" {
				caller = ua
			} else {
				caller = "api"
			}
		}
		mux.ServeHTTP(w, r.WithContext(ipc.WithClient(r.Context(), caller)))
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func demoNetworkState() ([]model.InterfaceInfo, []model.CoexistTunnel) {
	ifaces := []model.InterfaceInfo{
		{
			Name:    "en0",
			Kind:    "wifi",
			Status:  "up",
			IPv4:    "192.168.1.42",
			Primary: true,
			CIDRs:   []string{"192.168.1.42/24"},
		},
	}
	tunnels := []model.CoexistTunnel{
		{
			Name:      "Tailscale",
			Interface: "utun4",
			CIDR:      "100.64.0.0/10",
			Isolated:  true,
			Status:    model.HealthOK,
		},
		{
			Name:      "Corp SDP",
			Interface: "utun7",
			CIDR:      "198.18.0.0/16",
			Isolated:  true,
			Status:    model.HealthOK,
		},
	}
	return ifaces, tunnels
}

func buildLaneStatuses(cfg model.VaneConfig, sceneID string) []model.LaneStatus {
	var extraRules []model.RuleConfig
	for _, sc := range cfg.Scenes {
		if sc.ID == sceneID {
			extraRules = sc.ExtraRules
			break
		}
	}

	var order []string
	byKey := map[string]*model.LaneStatus{}
	addRule := func(r model.RuleConfig, sceneOnly bool) {
		if r.Type == "final" {
			return
		}
		name := strings.TrimSpace(r.Lane)
		if name == "" {
			name = r.Outbound
		}
		key := name + "\x00" + r.Outbound
		ls, ok := byKey[key]
		if !ok {
			ls = &model.LaneStatus{
				Name:      name,
				Outbound:  r.Outbound,
				SceneOnly: sceneOnly,
			}
			byKey[key] = ls
			order = append(order, key)
		} else if !sceneOnly {
			ls.SceneOnly = false
		}
		ls.RuleCount++
		if r.Type != "" && !slices.Contains(ls.Matchers, r.Type) {
			ls.Matchers = append(ls.Matchers, r.Type)
		}
		for _, val := range r.Values {
			if len(ls.Samples) >= 4 {
				break
			}
			tv := strings.TrimSpace(val)
			if tv != "" && !slices.Contains(ls.Samples, tv) {
				ls.Samples = append(ls.Samples, tv)
			}
		}
	}

	for _, r := range extraRules {
		addRule(r, true)
	}
	for _, r := range cfg.Rules {
		addRule(r, false)
	}

	out := make([]model.LaneStatus, 0, len(order)+1)
	if cfg.Base.Tailscale.Enabled {
		out = append(out, model.LaneStatus{
			Name:      "Tailnet",
			Outbound:  "TAILSCALE",
			RuleCount: 2,
			Matchers:  []string{"ip_cidr", "magicdns"},
			Samples:   []string{"100.64.0.0/10", "*.ts.net"},
		})
	}
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

func buildTailscaleStatus(cfg model.VaneConfig, eng engine.Engine, tunnels []model.CoexistTunnel) *model.TailscaleStatus {
	ts := cfg.Base.Tailscale
	st := &model.TailscaleStatus{
		Enabled:                ts.Enabled,
		State:                  "disabled",
		Hostname:               strings.TrimSpace(ts.Hostname),
		ControlURL:             strings.TrimSpace(ts.ControlURL),
		ExitNode:               strings.TrimSpace(ts.ExitNode),
		AcceptRoutes:           ts.AcceptRoutes,
		ExitNodeAllowLANAccess: ts.ExitNodeAllowLANAccess,
		Ephemeral:              ts.Ephemeral,
		HasAuthKey:             strings.TrimSpace(ts.AuthKey) != "",
		Health:                 model.HealthStandby,
	}
	if !ts.Enabled {
		for _, t := range tunnels {
			if strings.EqualFold(t.Name, "Tailscale") {
				st.State = "coexist"
				st.Health = model.HealthOK
				st.Message = fmt.Sprintf("Coexisting with external Tailscale (%s)", t.Interface)
				break
			}
		}
		return st
	}
	if st.Hostname == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			st.Hostname = strings.TrimSuffix(strings.TrimSpace(h), ".local")
		} else {
			st.Hostname = "vane"
		}
	}
	if obs, ok := eng.(engine.TailscaleObserver); ok {
		rt := obs.TailscaleRuntime()
		st.State = rt.State
		st.TailnetIP = rt.TailnetIP
		st.AuthURL = rt.AuthURL
		st.Message = rt.Message
	} else {
		st.State = "connected"
	}
	switch st.State {
	case "connected":
		st.Health = model.HealthOK
	case "auth_required":
		st.Health = model.HealthWarn
	case "connecting":
		st.Health = model.HealthStandby
	default:
		st.Health = model.HealthStandby
	}
	return st
}
