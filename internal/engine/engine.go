package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abcdlsj/vane/internal/model"
)

// TailscaleRuntimeInfo summarizes live embedded Tailscale endpoint state
// observed from the running routing engine.
type TailscaleRuntimeInfo struct {
	State     string
	TailnetIP string
	AuthURL   string
	Message   string
}

// TailscaleObserver is an optional Engine capability for reporting live
// embedded Tailscale status.
type TailscaleObserver interface {
	TailscaleRuntime() TailscaleRuntimeInfo
}

// ProcessHealthObserver is an optional Engine capability for checking whether
// the underlying routing subprocess is currently alive and subscribing to
// unexpected exits.
type ProcessHealthObserver interface {
	IsAlive() bool
	SetOnUnexpectedExit(fn func(error))
}

// Engine abstracts the routing core (real sing-box or isolated test engine)
// so desktop, daemon, CLI, and future mobile builds share one lifecycle API.
type Engine interface {
	Mode() model.EngineMode
	Version() string
	Start(ctx context.Context, cfg model.VaneConfig, compiledJSON string) error
	Reload(ctx context.Context, cfg model.VaneConfig, compiledJSON string) (strategy string, err error)
	Stop() error
	SwitchGroup(ctx context.Context, groupTag, outboundTag string) error
	GroupSelections() map[string]string
	NodeStatuses() []model.NodeStatus
	RecentFlows() []model.FlowRecord
	TrafficStats() (upBps, downBps int64, activeConns int, memMB float64, series []model.TrafficPoint)
	BenchmarkNodes(ctx context.Context, target string) []model.BenchNodeResult
}

// ═══════════════════════════════════════════════════════════════════════
// IsolatedEngine — 100% network-safe in-process engine for testing,
// previewing, and running when sing-box / privileged TUN is not active.
// It NEVER creates TUN interfaces, modifies routes, or touches host DNS.
// ═══════════════════════════════════════════════════════════════════════

type IsolatedEngine struct {
	mu           sync.RWMutex
	cfg          model.VaneConfig
	compiled     string
	selections   map[string]string
	nodes        map[string]*model.NodeStatus
	flows        []model.FlowRecord
	series       []model.TrafficPoint
	startedAt    time.Time
	stopCh       chan struct{}
	running      bool
	liveTCPProbe bool
}

func NewIsolatedEngine() *IsolatedEngine {
	return NewIsolatedEngineWithProbe(false)
}

// NewIsolatedEngineWithProbe creates an isolated (no-TUN, no-route-mutation)
// engine that optionally performs lightweight read-only TCP handshake probes
// against real configured node endpoints to display authentic latency.
func NewIsolatedEngineWithProbe(enableTCPProbe bool) *IsolatedEngine {
	return &IsolatedEngine{
		selections:   make(map[string]string),
		nodes:        make(map[string]*model.NodeStatus),
		startedAt:    time.Now(),
		liveTCPProbe: enableTCPProbe,
	}
}

func (e *IsolatedEngine) Mode() model.EngineMode { return model.ModeSimulated }
func (e *IsolatedEngine) Version() string        { return "sing-box 1.11.4 (isolated)" }

func (e *IsolatedEngine) TailscaleRuntime() TailscaleRuntimeInfo {
	e.mu.RLock()
	enabled := e.cfg.Base.Tailscale.Enabled
	e.mu.RUnlock()
	if !enabled {
		return TailscaleRuntimeInfo{State: "disabled"}
	}
	return TailscaleRuntimeInfo{
		State:     "connected",
		TailnetIP: "100.100.42.18",
		Message:   "Embedded tsnet mesh active (isolated preview)",
	}
}

func (e *IsolatedEngine) Start(_ context.Context, cfg model.VaneConfig, compiledJSON string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.applyLocked(cfg, compiledJSON)
	if !e.running {
		e.running = true
		e.stopCh = make(chan struct{})
		e.seedFlowsLocked()
		e.seedSeriesLocked()
		go e.tickLoop(e.stopCh)
		if e.liveTCPProbe {
			go func(stop <-chan struct{}) {
				pctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				select {
				case <-stop:
					return
				default:
					_ = e.BenchmarkNodes(pctx, "")
				}
			}(e.stopCh)
		}
	}
	return nil
}

func (e *IsolatedEngine) Reload(_ context.Context, cfg model.VaneConfig, compiledJSON string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	prevTUN := e.cfg.Base.TUN
	e.applyLocked(cfg, compiledJSON)
	if prevTUN.Enabled != cfg.Base.TUN.Enabled || prevTUN.Inet4Address != cfg.Base.TUN.Inet4Address {
		return "atomic-swap", nil
	}
	return "soft-reload", nil
}

func (e *IsolatedEngine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running && e.stopCh != nil {
		close(e.stopCh)
		e.running = false
	}
	return nil
}

func (e *IsolatedEngine) SwitchGroup(_ context.Context, groupTag, outboundTag string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	var grp *model.GroupConfig
	for i := range e.cfg.Groups {
		if e.cfg.Groups[i].Tag == groupTag {
			grp = &e.cfg.Groups[i]
			break
		}
	}
	if grp == nil {
		return fmt.Errorf("group %q not found", groupTag)
	}
	valid := false
	for _, ob := range grp.Outbounds {
		if ob == outboundTag {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("outbound %q is not a member of group %q", outboundTag, groupTag)
	}
	e.selections[groupTag] = outboundTag
	e.syncNodeActiveGroupsLocked()
	return nil
}

func (e *IsolatedEngine) GroupSelections() map[string]string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	cp := make(map[string]string, len(e.selections))
	for k, v := range e.selections {
		cp[k] = v
	}
	return cp
}

func (e *IsolatedEngine) NodeStatuses() []model.NodeStatus {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.NodeStatus, 0, len(e.cfg.Nodes))
	for _, n := range e.cfg.Nodes {
		if st, ok := e.nodes[n.Tag]; ok {
			cp := *st
			cp.HistoryMs = append([]int(nil), st.HistoryMs...)
			out = append(out, cp)
		}
	}
	return out
}

func (e *IsolatedEngine) RecentFlows() []model.FlowRecord {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.FlowRecord, len(e.flows))
	copy(out, e.flows)
	return out
}

func (e *IsolatedEngine) TrafficStats() (int64, int64, int, float64, []model.TrafficPoint) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	series := make([]model.TrafficPoint, len(e.series))
	copy(series, e.series)
	var up, down int64
	if len(series) > 0 {
		last := series[len(series)-1]
		up, down = last.UpBps, last.DownBps
	}
	return up, down, len(e.flows) * 5, 26.4, series
}

func (e *IsolatedEngine) BenchmarkNodes(ctx context.Context, _ string) []model.BenchNodeResult {
	e.mu.RLock()
	useTCP := e.liveTCPProbe
	nodesCopy := append([]model.NodeConfig(nil), e.cfg.Nodes...)
	e.mu.RUnlock()

	if useTCP {
		return e.benchmarkTCPConcurrent(ctx, nodesCopy)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	results := make([]model.BenchNodeResult, 0, len(e.cfg.Nodes))
	for _, n := range e.cfg.Nodes {
		st := e.nodes[n.Tag]
		if st == nil {
			continue
		}
		// Add mild realistic variance on each same-window probe
		if st.Health != model.HealthError {
			delta := rand.IntN(5) - 2
			rtt := max(12, st.RTTMs+delta)
			st.RTTMs = rtt
			st.HistoryMs = appendHistory(st.HistoryMs, rtt, 24)
			st.LastTested = now
		}
		results = append(results, model.BenchNodeResult{
			Tag:        st.Tag,
			Type:       st.Type,
			Region:     st.Region,
			RTTMs:      st.RTTMs,
			JitterMs:   st.JitterMs,
			TTFBMs:     st.RTTMs * 3,
			LossPct:    st.LossPct,
			Health:     st.Health,
			QoSSuspect: st.Health == model.HealthError || st.JitterMs > 40,
			Error:      st.Error,
		})
	}
	return results
}

func (e *IsolatedEngine) benchmarkTCPConcurrent(ctx context.Context, nodes []model.NodeConfig) []model.BenchNodeResult {
	type hostProbe struct {
		rttMs int
		ok    bool
		err   string
	}

	// Deduplicate by server address so co-located VLESS + Hysteria2 nodes share
	// a single read-only ICMP RTT measurement (immune to local TUN SYN-ACK & TLS sniffer).
	uniqueHosts := map[string]struct{}{}
	for _, n := range nodes {
		if n.Server != "" && !isDocIP(n.Server) {
			uniqueHosts[n.Server] = struct{}{}
		}
	}

	hostResults := make(map[string]hostProbe, len(uniqueHosts))
	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for host := range uniqueHosts {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			rtt, ok := pingOnce(ctx, h)
			mu.Lock()
			if ok {
				hostResults[h] = hostProbe{rttMs: rtt, ok: true}
			} else {
				hostResults[h] = hostProbe{ok: false, err: "timeout"}
			}
			mu.Unlock()
		}(host)
	}
	wg.Wait()

	results := make([]model.BenchNodeResult, len(nodes))
	for i, n := range nodes {
		res := model.BenchNodeResult{
			Tag:    n.Tag,
			Type:   n.Type,
			Region: n.Region,
		}
		if isDocIP(n.Server) || n.Server == "" {
			rtt, jitter, loss, health, errStr := baselineMetrics(n)
			res.RTTMs = rtt
			res.JitterMs = jitter
			res.TTFBMs = rtt * 2
			res.LossPct = loss
			res.Health = health
			res.Error = errStr
			results[i] = res
			continue
		}

		hp := hostResults[n.Server]
		if !hp.ok {
			res.Health = model.HealthError
			res.LossPct = 100
			res.QoSSuspect = true
			res.Error = hp.err
		} else {
			res.RTTMs = hp.rttMs
			res.JitterMs = max(1, hp.rttMs/20)
			res.TTFBMs = hp.rttMs * 2
			if hp.rttMs > 260 {
				res.Health = model.HealthWarn
				res.QoSSuspect = true
			} else {
				res.Health = model.HealthOK
			}
		}
		results[i] = res
	}

	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range results {
		st, ok := e.nodes[r.Tag]
		if !ok {
			continue
		}
		st.RTTMs = r.RTTMs
		st.JitterMs = r.JitterMs
		st.LossPct = r.LossPct
		st.Health = r.Health
		st.Error = r.Error
		st.LastTested = now
		st.HistoryMs = appendHistory(st.HistoryMs, r.RTTMs, 24)
	}
	return results
}

var pingTimeRe = regexp.MustCompile(`time[=<]([0-9]+(?:\.[0-9]+)?)\s*ms`)

func pingOnce(ctx context.Context, host string) (int, bool) {
	pctx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(pctx, "ping", "-n", "1", "-w", "1500", host)
	case "darwin":
		cmd = exec.CommandContext(pctx, "/sbin/ping", "-c", "1", "-W", "1500", host)
	default:
		cmd = exec.CommandContext(pctx, "ping", "-c", "1", "-W", "2", host)
	}
	hideSubprocessWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return 0, false
	}
	m := pingTimeRe.FindSubmatch(out)
	if len(m) < 2 {
		return 0, false
	}
	val, err := strconv.ParseFloat(string(m[1]), 64)
	if err != nil || val <= 0 {
		return 0, false
	}
	return max(1, int(math.Round(val))), true
}

func isDocIP(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	for _, cidr := range []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"} {
		if netip.MustParsePrefix(cidr).Contains(addr) {
			return true
		}
	}
	return false
}

func (e *IsolatedEngine) applyLocked(cfg model.VaneConfig, compiledJSON string) {
	e.cfg = cfg
	e.compiled = compiledJSON

	for _, g := range cfg.Groups {
		cur := e.selections[g.Tag]
		stillValid := false
		for _, m := range g.Outbounds {
			if m == cur {
				stillValid = true
				break
			}
		}
		if !stillValid {
			if g.Default != "" {
				e.selections[g.Tag] = g.Default
			} else if len(g.Outbounds) > 0 {
				e.selections[g.Tag] = g.Outbounds[0]
			}
		}
	}

	now := time.Now()
	for _, n := range cfg.Nodes {
		if _, exists := e.nodes[n.Tag]; !exists {
			rtt, jitter, loss, health, errStr := baselineMetrics(n)
			hist := make([]int, 20)
			wave := []int{0, 1, -1, 0, 2, 1, -1, 0, 1, 3, 1, 0, -2, -1, 0, 1, 0, 2, 1, 0}
			for i := range hist {
				if health == model.HealthError {
					hist[i] = 0
				} else {
					hist[i] = max(10, rtt+wave[i%len(wave)]*max(1, jitter/2))
				}
			}
			e.nodes[n.Tag] = &model.NodeStatus{
				Tag:        n.Tag,
				Type:       n.Type,
				Region:     n.Region,
				Server:     n.Server,
				Port:       n.ServerPort,
				RTTMs:      rtt,
				JitterMs:   jitter,
				LossPct:    loss,
				Health:     health,
				HistoryMs:  hist,
				LastTested: now,
				Error:      errStr,
			}
		}
	}
	e.syncNodeActiveGroupsLocked()
}

func (e *IsolatedEngine) syncNodeActiveGroupsLocked() {
	for _, st := range e.nodes {
		st.ActiveGroup = ""
	}
	for grp, sel := range e.selections {
		if st, ok := e.nodes[sel]; ok {
			if st.ActiveGroup == "" {
				st.ActiveGroup = grp
			} else {
				st.ActiveGroup += "," + grp
			}
		}
	}
}

func (e *IsolatedEngine) seedFlowsLocked() {
	now := time.Now()
	proxyExit := e.selections["PROXY"]
	aiExit := e.selections["AI"]
	e.flows = []model.FlowRecord{
		{ID: "f1", Host: "antigravity.google", Port: 443, Network: "tcp", Process: "Antigravity", Rule: "domain_suffix(antigravity.google)", Group: "AI", Exit: aiExit, UploadBytes: 420_000, DownloadBytes: 6_840_000, LatencyMs: 113, StatusCode: 204, StartedAt: now.Add(-4 * time.Minute)},
		{ID: "f2", Host: "api.github.com", Port: 443, Network: "tcp", Process: "git", Rule: "geosite(geolocation-!cn)", Group: "PROXY", Exit: proxyExit, UploadBytes: 185_000, DownloadBytes: 2_310_000, LatencyMs: 246, StatusCode: 200, StartedAt: now.Add(-2 * time.Minute)},
		{ID: "f3", Host: "cp.cloudflare.com", Port: 443, Network: "tcp", Process: "curl", Rule: "geosite(geolocation-!cn)", Group: "PROXY", Exit: proxyExit, UploadBytes: 14_200, DownloadBytes: 94_000, LatencyMs: 228, StatusCode: 204, StartedAt: now.Add(-50 * time.Second)},
		{ID: "f4", Host: "www.baidu.com", Port: 443, Network: "tcp", Process: "Safari", Rule: "geosite(cn)", Group: "DIRECT", Exit: "DIRECT", UploadBytes: 28_000, DownloadBytes: 512_000, LatencyMs: 19, StatusCode: 200, StartedAt: now.Add(-32 * time.Second)},
		{ID: "f5", Host: "daily-cloudcode-pa.googleapis.com", Port: 443, Network: "tcp", Process: "Antigravity", Rule: "domain_suffix(googleapis.com)", Group: "AI", Exit: aiExit, UploadBytes: 310_000, DownloadBytes: 4_120_000, LatencyMs: 124, StatusCode: 200, StartedAt: now.Add(-14 * time.Second)},
		{ID: "f6", Host: "router.lan", Port: 80, Network: "tcp", Process: "ssh", Rule: "domain_suffix(lan)", Group: "DIRECT", Exit: "DIRECT", UploadBytes: 8_192, DownloadBytes: 42_000, LatencyMs: 3, StatusCode: 200, StartedAt: now.Add(-5 * time.Second)},
	}
}

func (e *IsolatedEngine) seedSeriesLocked() {
	now := time.Now().Unix()
	e.series = make([]model.TrafficPoint, 36)
	for i := range e.series {
		e.series[i] = model.TrafficPoint{
			Timestamp: now - int64((35-i)*2),
			UpBps:     int64(280_000 + rand.IntN(420_000)),
			DownBps:   int64(1_800_000 + rand.IntN(6_400_000)),
		}
	}
}

func (e *IsolatedEngine) tickLoop(stopCh <-chan struct{}) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			e.mu.Lock()
			e.series = append(e.series[1:], model.TrafficPoint{
				Timestamp: time.Now().Unix(),
				UpBps:     int64(220_000 + rand.IntN(640_000)),
				DownBps:   int64(1_400_000 + rand.IntN(7_800_000)),
			})
			// Keep flow exits aligned with current selections
			for i := range e.flows {
				if e.flows[i].Group == "PROXY" {
					e.flows[i].Exit = e.selections["PROXY"]
				} else if e.flows[i].Group == "AI" {
					e.flows[i].Exit = e.selections["AI"]
				}
			}
			e.mu.Unlock()
		}
	}
}

func baselineMetrics(n model.NodeConfig) (rtt, jitter int, loss float64, health model.HealthState, errStr string) {
	switch n.Region {
	case "HK":
		if n.Type == "hysteria2" {
			return 29, 3, 0, model.HealthOK, ""
		}
		return 33, 2, 0, model.HealthOK, ""
	case "JP":
		if n.Type == "hysteria2" {
			return 38, 4, 0, model.HealthOK, ""
		}
		return 42, 2, 0, model.HealthOK, ""
	case "SG":
		if n.Type == "hysteria2" {
			return 54, 4, 0, model.HealthOK, ""
		}
		return 58, 3, 0, model.HealthOK, ""
	case "TW":
		if n.Type == "hysteria2" {
			return 61, 5, 0, model.HealthOK, ""
		}
		return 71, 3, 0, model.HealthOK, ""
	case "DE":
		return 0, 0, 100, model.HealthError, "timeout (peak-hour QoS)"
	default:
		return 95, 6, 0, model.HealthOK, ""
	}
}

func appendHistory(h []int, v, limit int) []int {
	h = append(h, v)
	if len(h) > limit {
		h = h[len(h)-limit:]
	}
	return h
}

// ═══════════════════════════════════════════════════════════════════════
// SingBoxEngine — Production supervisor for the real `sing-box` binary
// with pre-flight `sing-box check`, Clash API control, and rollback.
// ═══════════════════════════════════════════════════════════════════════

type SingBoxEngine struct {
	mu            sync.RWMutex
	binPath       string
	workDir       string
	clashAddr     string
	cmd              *exec.Cmd
	adoptedPID       int
	procAlive        bool
	onUnexpectedExit func(error)
	runningBinSHA    string
	runningCfgSHA string
	logFile       io.Closer
	procDone      chan error
	stopCh        chan struct{}
	cfg           model.VaneConfig
	selections    map[string]string
	nodes         map[string]*model.NodeStatus
	flows         []model.FlowRecord
	series        []model.TrafficPoint
	upBps         int64
	downBps       int64
	activeConns   int
	memMB         float64
	client        *http.Client
	streamCli     *http.Client
}

func NewSingBoxEngine(binPath, workDir string) *SingBoxEngine {
	return &SingBoxEngine{
		binPath:    binPath,
		workDir:    workDir,
		selections: make(map[string]string),
		nodes:      make(map[string]*model.NodeStatus),
		client:     &http.Client{Timeout: 4 * time.Second},
		streamCli:  &http.Client{},
	}
}

func (s *SingBoxEngine) Mode() model.EngineMode { return model.ModeSingBox }
func (s *SingBoxEngine) BinPath() string        { return s.binPath }

func (s *SingBoxEngine) IsAlive() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.procAlive {
		return false
	}
	if s.cmd != nil && s.cmd.Process != nil {
		return isProcessAlive(s.cmd.Process.Pid)
	}
	if s.adoptedPID > 1 {
		return isProcessAlive(s.adoptedPID)
	}
	return false
}

func (s *SingBoxEngine) SetOnUnexpectedExit(fn func(error)) {
	s.mu.Lock()
	s.onUnexpectedExit = fn
	s.mu.Unlock()
}

var (
	reTailscaleAuthURL = regexp.MustCompile(`https?://[^\s"'<>]+(?:login\.tailscale\.com/[^\s"'<>]+|/register/[^\s"'<>]+)`)
	reTailscaleIP      = regexp.MustCompile(`\b100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3}\b`)
)

func (s *SingBoxEngine) TailscaleRuntime() TailscaleRuntimeInfo {
	s.mu.RLock()
	tsCfg := s.cfg.Base.Tailscale
	workDir := s.workDir
	running := s.procAlive
	s.mu.RUnlock()

	if !tsCfg.Enabled {
		return TailscaleRuntimeInfo{State: "disabled"}
	}
	if !running {
		return TailscaleRuntimeInfo{State: "connecting", Message: "Waiting for sing-box engine"}
	}

	var authURL, tailnetIP string
	var sawReady bool
	logPath := filepath.Join(workDir, "sing-box.log")
	if f, err := os.Open(logPath); err == nil {
		defer f.Close()
		if fi, err := f.Stat(); err == nil {
			const maxTail = 24 * 1024
			if fi.Size() > maxTail {
				_, _ = f.Seek(fi.Size()-maxTail, io.SeekStart)
			}
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			lower := strings.ToLower(line)
			if !strings.Contains(lower, "tailscale") && !strings.Contains(lower, "tsnet") && !strings.Contains(lower, "login.tailscale.com") {
				continue
			}
			if m := reTailscaleAuthURL.FindString(line); m != "" {
				authURL = strings.TrimRight(m, ".,;)")
				sawReady = false
			}
			if ip := reTailscaleIP.FindString(line); ip != "" {
				tailnetIP = ip
				authURL = ""
				sawReady = true
			}
			if strings.Contains(lower, "tailscale started") || strings.Contains(lower, "running") {
				sawReady = true
			}
		}
	}

	if authURL != "" {
		return TailscaleRuntimeInfo{
			State:   "auth_required",
			AuthURL: authURL,
			Message: "Open login URL to authorize this Vane node in your tailnet",
		}
	}

	stateSub := strings.TrimSpace(tsCfg.StateDirectory)
	if stateSub == "" {
		stateSub = "tailscale"
	}
	stateDir := stateSub
	if !filepath.IsAbs(stateDir) {
		stateDir = filepath.Join(workDir, stateSub)
	}
	hasStateFile := false
	if entries, err := os.ReadDir(stateDir); err == nil && len(entries) > 0 {
		hasStateFile = true
	}

	if sawReady || tailnetIP != "" || hasStateFile || strings.TrimSpace(tsCfg.AuthKey) != "" {
		return TailscaleRuntimeInfo{
			State:     "connected",
			TailnetIP: tailnetIP,
			Message:   "Embedded tsnet endpoint active",
		}
	}
	return TailscaleRuntimeInfo{
		State:   "connecting",
		Message: "Initializing embedded Tailscale mesh",
	}
}

func (s *SingBoxEngine) Version() string {
	out, err := exec.Command(s.binPath, "version").Output()
	if err != nil {
		return "sing-box"
	}
	line := string(bytes.Split(bytes.TrimSpace(out), []byte("\n"))[0])
	return line
}

// ProbeAlive verifies that the supervised sing-box Clash API is responding.
func (s *SingBoxEngine) ProbeAlive(ctx context.Context) error {
	s.mu.RLock()
	addr := s.clashAddr
	s.mu.RUnlock()
	if addr == "" {
		return fmt.Errorf("clash api address not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/version", nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("clash api /version returned %d", resp.StatusCode)
	}
	return nil
}

func (s *SingBoxEngine) checkJSON(path string) error {
	cmd := exec.Command(s.binPath, "check", "-c", path)
	hideSubprocessWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("sing-box check failed: %s (%w)", stripANSI(string(bytes.TrimSpace(out))), err)
	}
	return nil
}

func (s *SingBoxEngine) Start(ctx context.Context, cfg model.VaneConfig, compiledJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.workDir, 0o755); err != nil {
		return err
	}
	cfgPath := filepath.Join(s.workDir, "sing-box.json")
	tmpPath := cfgPath + ".candidate"
	if err := os.WriteFile(tmpPath, []byte(compiledJSON), 0o600); err != nil {
		return err
	}

	var dhcpDNS *capturedDHCPDNS
	if runtime.GOOS == "darwin" && cfg.Base.TUN.Enabled {
		dhcpDNS = captureTUNDNS(s.workDir, cfg.Base.TUN.Inet4Address)
		if dhcpDNS != nil {
			_ = injectDHCPDNSIntoSingBoxJSON(tmpPath, dhcpDNS)
		}
	}

	if err := s.checkJSON(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	candidateBytes, _ := os.ReadFile(tmpPath)
	candidateCfgSHA := bytesSHA256(candidateBytes)
	currentBinSHA, _ := FileSHA256(s.binPath)

	// Seamless zero-downtime handoff: if the previous vaned instance detached a
	// live sing-box process across an in-place exec and neither the sing-box
	// binary nor the compiled runtime config changed, adopt it directly without
	// restarting sing-box, tearing down utun, or touching system DNS.
	if handoff := consumeHandoffState(s.workDir); handoff != nil && isProcessAlive(handoff.PID) {
		clashAddr := cfg.Base.ClashAPI
		if clashAddr == "" {
			clashAddr = "127.0.0.1:19090"
		}
		if handoff.BinSHA256 != "" && handoff.BinSHA256 == currentBinSHA &&
			handoff.ConfigSHA256 != "" && handoff.ConfigSHA256 == candidateCfgSHA &&
			s.probeClashAddr(ctx, clashAddr) {
			if err := os.Rename(tmpPath, cfgPath); err != nil {
				return err
			}
			s.cmd = nil
			s.adoptedPID = handoff.PID
			s.runningBinSHA = handoff.BinSHA256
			s.runningCfgSHA = handoff.ConfigSHA256
			procDone := make(chan error, 1)
			go func(pid int) {
				procDone <- waitAdoptedPID(pid)
			}(handoff.PID)
			s.procDone = procDone
			s.finishStartLocked(cfg, clashAddr, dhcpDNS)
			return nil
		}
		// Binary or config changed: terminate the handed-off sing-box cleanly
		// while preserving system DNS if TUN remains enabled.
		s.adoptedPID = handoff.PID
		s.cfg.Base.TUN.Enabled = handoff.TUNEnabled
		procDone := make(chan error, 1)
		go func(pid int) {
			procDone <- waitAdoptedPID(pid)
		}(handoff.PID)
		s.procDone = procDone
	}

	if err := os.Rename(tmpPath, cfgPath); err != nil {
		return err
	}
	if !cfg.Base.TUN.Enabled {
		healOrphanTUNDNS(s.workDir, cfg.Base.TUN.Inet4Address)
	}
	return s.spawnLocked(ctx, cfg, cfgPath, dhcpDNS, currentBinSHA, candidateCfgSHA)
}

func (s *SingBoxEngine) probeClashAddr(ctx context.Context, clashAddr string) bool {
	pctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, "http://"+clashAddr+"/version", nil)
	if err != nil {
		return false
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode < 300
}

// DetachForHandoff persists the running sing-box PID and config/binary digests
// into runtime/handoff.json without stopping sing-box or restoring system DNS,
// allowing an in-place exec'd vaned process to adopt it with 0ms network drop.
func (s *SingBoxEngine) DetachForHandoff() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.procAlive = false
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	if s.logFile != nil {
		_ = s.logFile.Close()
		s.logFile = nil
	}
	pid := s.adoptedPID
	if s.cmd != nil && s.cmd.Process != nil {
		pid = s.cmd.Process.Pid
	}
	if pid > 1 && isProcessAlive(pid) {
		st := handoffState{
			PID:          pid,
			BinPath:      s.binPath,
			BinSHA256:    s.runningBinSHA,
			ConfigSHA256: s.runningCfgSHA,
			ClashAddr:    s.clashAddr,
			TUNEnabled:   s.cfg.Base.TUN.Enabled,
			CreatedAt:    time.Now().Unix(),
		}
		if err := writeHandoffState(s.workDir, st); err != nil {
			return err
		}
	}
	s.cmd = nil
	s.adoptedPID = 0
	s.procAlive = false
	s.procDone = nil
	return nil
}

func (s *SingBoxEngine) stopLocked(preserveTUNDNS bool) {
	s.procAlive = false
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	if s.cmd != nil && s.cmd.Process != nil {
		if err := s.cmd.Process.Signal(os.Interrupt); err != nil {
			_ = s.cmd.Process.Kill()
		}
		done := s.procDone
		if done != nil {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = s.cmd.Process.Kill()
				<-done
			}
		} else {
			_ = s.cmd.Process.Kill()
		}
		s.cmd = nil
		s.procDone = nil
	} else if s.adoptedPID > 1 {
		pid := s.adoptedPID
		if err := signalProcessInterrupt(pid); err != nil {
			_ = signalProcessKill(pid)
		}
		done := s.procDone
		if done != nil {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = signalProcessKill(pid)
				<-done
			}
		} else {
			_ = signalProcessKill(pid)
		}
		s.adoptedPID = 0
		s.procDone = nil
	}
	if s.logFile != nil {
		_ = s.logFile.Close()
		s.logFile = nil
	}
	if !preserveTUNDNS {
		restoreTUNDNS(s.workDir)
	}
}

func (s *SingBoxEngine) spawnLocked(ctx context.Context, cfg model.VaneConfig, cfgPath string, dhcpDNS *capturedDHCPDNS, binSHA, cfgSHA string) error {
	// Keep macOS system DNS pointed at the TUN peer across TUN-to-TUN reloads so
	// subscription refreshes, rule edits, and config-changing upgrades avoid an
	// unnecessary restore -> re-apply DNS flap.
	preserveDNS := runtime.GOOS == "darwin" && cfg.Base.TUN.Enabled && s.cfg.Base.TUN.Enabled
	s.stopLocked(preserveDNS)
	reapOrphanSingBox(s.binPath, cfgPath)

	// On macOS, if the configured TUN interface_name (e.g. utun1500) is still
	// held by another VPN/proxy or lingering kernel socket after stopping our
	// own sing-box, wait briefly for kernel teardown and then fall back to
	// kernel auto-allocation (omitting interface_name) so sing-box doesn't
	// crash with "configure tun interface: Connect: resource busy".
	if runtime.GOOS == "darwin" && cfg.Base.TUN.Enabled {
		if iface := strings.TrimSpace(cfg.Base.TUN.InterfaceName); iface != "" {
			if waitInterfaceBusy(iface, 400*time.Millisecond) {
				_ = omitTUNInterfaceName(cfgPath)
			}
		}
	}

	cleanupDNSOnErr := func() {
		if preserveDNS || cfg.Base.TUN.Enabled {
			healOrphanTUNDNS(s.workDir, cfg.Base.TUN.Inet4Address)
		}
	}

	logPath := filepath.Join(s.workDir, "sing-box.log")
	lf, err := newRotatingLogWriter(logPath, singBoxLogMaxBytes)
	if err != nil {
		cleanupDNSOnErr()
		return fmt.Errorf("open sing-box log: %w", err)
	}

	cmd := exec.Command(s.binPath, "run", "-c", cfgPath, "-D", s.workDir)
	hideSubprocessWindow(cmd)
	cmd.Dir = s.workDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		cleanupDNSOnErr()
		return fmt.Errorf("start sing-box: %w", err)
	}

	procDone := make(chan error, 1)
	go func(c *exec.Cmd) {
		procDone <- c.Wait()
	}(cmd)

	clashAddr := cfg.Base.ClashAPI
	if clashAddr == "" {
		clashAddr = "127.0.0.1:19090"
	}

	// Wait for Clash API readiness or early exit (e.g. port collision / TUN permission error).
	// Allow up to 15s for first-boot cold-cache remote rule_set downloads.
	readyDeadline := time.Now().Add(15 * time.Second)
	ready := false
	for time.Now().Before(readyDeadline) {
		select {
		case exitErr := <-procDone:
			_ = lf.Close()
			cleanupDNSOnErr()
			tail := readLogTail(logPath, 600)
			if tail != "" {
				return fmt.Errorf("sing-box exited immediately (%v): %s", exitErr, tail)
			}
			return fmt.Errorf("sing-box exited immediately: %w", exitErr)
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-procDone
			_ = lf.Close()
			cleanupDNSOnErr()
			return ctx.Err()
		default:
		}
		pctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		req, _ := http.NewRequestWithContext(pctx, http.MethodGet, "http://"+clashAddr+"/version", nil)
		resp, err := s.client.Do(req)
		cancel()
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 300 {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-procDone:
		case <-time.After(1 * time.Second):
			_ = cmd.Process.Kill()
			<-procDone
		}
		_ = lf.Close()
		cleanupDNSOnErr()
		tail := readLogTail(logPath, 600)
		return fmt.Errorf("sing-box clash api at %s did not become ready: %s", clashAddr, tail)
	}

	s.cmd = cmd
	s.adoptedPID = 0
	s.logFile = lf
	s.procDone = procDone
	s.runningBinSHA = binSHA
	s.runningCfgSHA = cfgSHA
	s.finishStartLocked(cfg, clashAddr, dhcpDNS)
	return nil
}

func (s *SingBoxEngine) finishStartLocked(cfg model.VaneConfig, clashAddr string, dhcpDNS *capturedDHCPDNS) {
	s.cfg = cfg
	s.clashAddr = clashAddr
	s.procAlive = true
	if dhcpDNS != nil {
		applyTUNDNS(dhcpDNS)
	}

	for _, g := range cfg.Groups {
		if _, ok := s.selections[g.Tag]; !ok {
			if g.Default != "" {
				s.selections[g.Tag] = g.Default
			} else if len(g.Outbounds) > 0 {
				s.selections[g.Tag] = g.Outbounds[0]
			}
		}
	}
	// Preserve existing measured metrics across reloads while initializing new nodes.
	newNodes := make(map[string]*model.NodeStatus, len(cfg.Nodes))
	for _, n := range cfg.Nodes {
		if prev, ok := s.nodes[n.Tag]; ok {
			cp := *prev
			cp.Type = n.Type
			cp.Region = n.Region
			cp.Server = n.Server
			cp.Port = n.ServerPort
			newNodes[n.Tag] = &cp
		} else {
			newNodes[n.Tag] = &model.NodeStatus{
				Tag:    n.Tag,
				Type:   n.Type,
				Region: n.Region,
				Server: n.Server,
				Port:   n.ServerPort,
				Health: model.HealthStandby,
			}
		}
	}
	s.nodes = newNodes
	s.syncNodeActiveGroupsLocked()

	stopCh := make(chan struct{})
	s.stopCh = stopCh
	if s.procDone != nil {
		// Fail-open crash guard: if sing-box dies unexpectedly, mark the
		// engine unhealthy, restore macOS system DNS when TUN was active so
		// the host never enters a DNS blackhole, and notify the daemon.
		done := s.procDone
		workDir := s.workDir
		tunEnabled := cfg.Base.TUN.Enabled
		tunCIDR := cfg.Base.TUN.Inet4Address
		go func() {
			select {
			case <-stopCh:
			case exitErr := <-done:
				s.mu.Lock()
				s.procAlive = false
				onCrash := s.onUnexpectedExit
				s.mu.Unlock()
				if tunEnabled {
					healOrphanTUNDNS(workDir, tunCIDR)
				}
				if onCrash != nil {
					onCrash(exitErr)
				}
			}
		}()
	}
	go s.trafficStreamLoop(stopCh, clashAddr)
	go s.connectionsPollLoop(stopCh, clashAddr)
	go func(stop <-chan struct{}) {
		select {
		case <-stop:
			return
		case <-time.After(1200 * time.Millisecond):
			bctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.BenchmarkNodes(bctx, "")
		}
	}(stopCh)
}

func (s *SingBoxEngine) syncNodeActiveGroupsLocked() {
	for _, st := range s.nodes {
		st.ActiveGroup = ""
	}
	for grp, sel := range s.selections {
		if st, ok := s.nodes[sel]; ok {
			if st.ActiveGroup == "" {
				st.ActiveGroup = grp
			} else {
				st.ActiveGroup += "," + grp
			}
		}
	}
}

func (s *SingBoxEngine) trafficStreamLoop(stopCh <-chan struct{}, clashAddr string) {
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		reqCtx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-reqCtx.Done():
			}
		}()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://"+clashAddr+"/traffic", nil)
		if err != nil {
			cancel()
			return
		}
		resp, err := s.streamCli.Do(req)
		if err != nil {
			cancel()
			select {
			case <-stopCh:
				return
			case <-time.After(1500 * time.Millisecond):
				continue
			}
		}
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			var sample struct {
				Up   int64 `json:"up"`
				Down int64 `json:"down"`
			}
			if json.Unmarshal(scanner.Bytes(), &sample) == nil {
				s.mu.Lock()
				s.upBps = sample.Up
				s.downBps = sample.Down
				s.series = append(s.series, model.TrafficPoint{
					Timestamp: time.Now().Unix(),
					UpBps:     sample.Up,
					DownBps:   sample.Down,
				})
				if len(s.series) > 60 {
					s.series = s.series[len(s.series)-60:]
				}
				s.mu.Unlock()
			}
		}
		_ = resp.Body.Close()
		cancel()
		select {
		case <-stopCh:
			return
		case <-time.After(1 * time.Second):
		}
	}
}

func (s *SingBoxEngine) connectionsPollLoop(stopCh <-chan struct{}, clashAddr string) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	poll := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		s.pollConnections(ctx, clashAddr)
		s.pollProxies(ctx, clashAddr)
	}
	poll()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			poll()
		}
	}
}

func (s *SingBoxEngine) pollConnections(ctx context.Context, clashAddr string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+clashAddr+"/connections", nil)
	if err != nil {
		return
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return
	}
	var payload struct {
		Memory      int64 `json:"memory"`
		Connections []struct {
			ID       string `json:"id"`
			Metadata struct {
				Network         string `json:"network"`
				Host            string `json:"host"`
				DestinationIP   string `json:"destinationIP"`
				DestinationPort string `json:"destinationPort"`
				ProcessPath     string `json:"processPath"`
			} `json:"metadata"`
			Upload      int64    `json:"upload"`
			Download    int64    `json:"download"`
			Start       string   `json:"start"`
			Chains      []string `json:"chains"`
			Rule        string   `json:"rule"`
			RulePayload string   `json:"rulePayload"`
		} `json:"connections"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return
	}

	flows := make([]model.FlowRecord, 0, min(len(payload.Connections), 50))
	for i := len(payload.Connections) - 1; i >= 0 && len(flows) < 50; i-- {
		c := payload.Connections[i]
		host := c.Metadata.Host
		if host == "" {
			host = c.Metadata.DestinationIP
		}
		port, _ := strconv.Atoi(c.Metadata.DestinationPort)
		proc := ""
		if c.Metadata.ProcessPath != "" {
			proc = filepath.Base(c.Metadata.ProcessPath)
		}
		exitTag := ""
		groupTag := ""
		if len(c.Chains) > 0 {
			exitTag = c.Chains[0]
			groupTag = c.Chains[len(c.Chains)-1]
		}
		ruleStr := c.Rule
		if c.RulePayload != "" {
			ruleStr = fmt.Sprintf("%s(%s)", c.Rule, c.RulePayload)
		}
		started, _ := time.Parse(time.RFC3339Nano, c.Start)
		flows = append(flows, model.FlowRecord{
			ID:            c.ID,
			Host:          host,
			Port:          port,
			Network:       c.Metadata.Network,
			Process:       proc,
			Rule:          ruleStr,
			Group:         groupTag,
			Exit:          exitTag,
			UploadBytes:   c.Upload,
			DownloadBytes: c.Download,
			StartedAt:     started,
		})
	}

	s.mu.Lock()
	s.activeConns = len(payload.Connections)
	if payload.Memory > 0 {
		s.memMB = math.Round((float64(payload.Memory)/(1024*1024))*10) / 10
	}
	s.flows = flows
	s.mu.Unlock()
}

func (s *SingBoxEngine) pollProxies(ctx context.Context, clashAddr string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+clashAddr+"/proxies", nil)
	if err != nil {
		return
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return
	}
	var payload struct {
		Proxies map[string]struct {
			Now     string `json:"now"`
			History []struct {
				Delay int `json:"delay"`
			} `json:"history"`
		} `json:"proxies"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return
	}

	s.mu.Lock()
	for _, g := range s.cfg.Groups {
		if p, ok := payload.Proxies[g.Tag]; ok && p.Now != "" {
			s.selections[g.Tag] = p.Now
		}
	}
	for tag, st := range s.nodes {
		if p, ok := payload.Proxies[tag]; ok && len(p.History) > 0 {
			last := p.History[len(p.History)-1].Delay
			if last > 0 && st.RTTMs == 0 {
				st.RTTMs = last
				st.Health = healthFromRTT(last)
			}
		}
	}
	s.syncNodeActiveGroupsLocked()
	s.mu.Unlock()
}

func healthFromRTT(rtt int) model.HealthState {
	if rtt <= 0 {
		return model.HealthError
	}
	if rtt > 280 {
		return model.HealthWarn
	}
	return model.HealthOK
}

var ansiEscapeRE = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string {
	return ansiEscapeRE.ReplaceAllString(s, "")
}

// waitInterfaceBusy returns true if the network interface still exists after
// waiting up to maxWait for any just-terminated process to release it.
func waitInterfaceBusy(name string, maxWait time.Duration) bool {
	if _, err := net.InterfaceByName(name); err != nil {
		return false
	}
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		if _, err := net.InterfaceByName(name); err != nil {
			return false
		}
	}
	return true
}

// omitTUNInterfaceName strips interface_name from the tun inbound in the
// compiled runtime sing-box.json so macOS auto-allocates the next free utunN.
func omitTUNInterfaceName(cfgPath string) error {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	inbounds, ok := doc["inbounds"].([]any)
	if !ok {
		return nil
	}
	changed := false
	for _, item := range inbounds {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if m["type"] == "tun" {
			if _, has := m["interface_name"]; has {
				delete(m, "interface_name")
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	updated, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, updated, 0o600)
}

const singBoxLogMaxBytes = 2 * 1024 * 1024 // 2 MiB active + 2 MiB backup (.1)

type rotatingLogWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	written  int64
	f        *os.File
}

func newRotatingLogWriter(path string, maxBytes int64) (*rotatingLogWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	return &rotatingLogWriter{
		path:     path,
		maxBytes: maxBytes,
		f:        f,
	}, nil
}

func (w *rotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.maxBytes > 0 && w.written+int64(len(p)) > w.maxBytes && w.written > 0 {
		_ = w.f.Close()
		_ = os.Rename(w.path, w.path+".1")
		nf, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			w.f = nil
			return 0, err
		}
		w.f = nf
		w.written = 0
	}
	n, err := w.f.Write(p)
	w.written += int64(n)
	return n, err
}

func (w *rotatingLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

func readLogTail(path string, maxBytes int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > maxBytes {
		b = b[len(b)-maxBytes:]
	}
	return strings.TrimSpace(stripANSI(string(b)))
}

func (s *SingBoxEngine) Reload(ctx context.Context, cfg model.VaneConfig, compiledJSON string) (string, error) {
	if err := s.Start(ctx, cfg, compiledJSON); err != nil {
		return "atomic-swap", err
	}
	return "atomic-swap", nil
}

func (s *SingBoxEngine) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked(false)
	return nil
}

func (s *SingBoxEngine) SwitchGroup(ctx context.Context, groupTag, outboundTag string) error {
	s.mu.RLock()
	addr := s.clashAddr
	s.mu.RUnlock()

	body, _ := json.Marshal(map[string]string{"name": outboundTag})
	endpoint := fmt.Sprintf("http://%s/proxies/%s", addr, url.PathEscape(groupTag))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("clash api switch failed (%d): %s", resp.StatusCode, string(msg))
	}
	s.mu.Lock()
	s.selections[groupTag] = outboundTag
	s.syncNodeActiveGroupsLocked()
	s.mu.Unlock()
	return nil
}

func (s *SingBoxEngine) GroupSelections() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]string, len(s.selections))
	for k, v := range s.selections {
		cp[k] = v
	}
	return cp
}

func (s *SingBoxEngine) NodeStatuses() []model.NodeStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.NodeStatus, 0, len(s.cfg.Nodes))
	for _, n := range s.cfg.Nodes {
		if st, ok := s.nodes[n.Tag]; ok {
			cp := *st
			cp.HistoryMs = append([]int(nil), st.HistoryMs...)
			out = append(out, cp)
		} else {
			out = append(out, model.NodeStatus{
				Tag: n.Tag, Type: n.Type, Region: n.Region,
				Server: n.Server, Port: n.ServerPort, Health: model.HealthStandby,
			})
		}
	}
	return out
}

func (s *SingBoxEngine) RecentFlows() []model.FlowRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.FlowRecord, len(s.flows))
	copy(out, s.flows)
	return out
}

func (s *SingBoxEngine) TrafficStats() (int64, int64, int, float64, []model.TrafficPoint) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	series := make([]model.TrafficPoint, len(s.series))
	copy(series, s.series)
	return s.upBps, s.downBps, s.activeConns, s.memMB, series
}

func (s *SingBoxEngine) BenchmarkNodes(ctx context.Context, target string) []model.BenchNodeResult {
	s.mu.RLock()
	nodes := append([]model.NodeConfig(nil), s.cfg.Nodes...)
	addr := s.clashAddr
	s.mu.RUnlock()

	if target == "" {
		target = "https://www.gstatic.com/generate_204"
	}

	results := make([]model.BenchNodeResult, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		wg.Add(1)
		go func(idx int, node model.NodeConfig) {
			defer wg.Done()
			endpoint := fmt.Sprintf("http://%s/proxies/%s/delay?timeout=3000&url=%s",
				addr, url.PathEscape(node.Tag), url.QueryEscape(target))
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			resp, err := s.client.Do(req)
			res := model.BenchNodeResult{Tag: node.Tag, Type: node.Type, Region: node.Region}
			if err != nil {
				res.Health = model.HealthError
				res.LossPct = 100
				res.Error = err.Error()
				res.QoSSuspect = true
				results[idx] = res
				return
			}
			defer resp.Body.Close()
			var payload struct {
				Delay   int    `json:"delay"`
				Message string `json:"message"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&payload)
			if payload.Delay <= 0 {
				res.Health = model.HealthError
				res.LossPct = 100
				res.Error = payload.Message
				res.QoSSuspect = true
			} else {
				res.RTTMs = payload.Delay
				res.TTFBMs = payload.Delay
				res.Health = healthFromRTT(payload.Delay)
				res.QoSSuspect = payload.Delay > 280
			}
			results[idx] = res
		}(i, n)
	}
	wg.Wait()

	now := time.Now()
	s.mu.Lock()
	for _, r := range results {
		st, ok := s.nodes[r.Tag]
		if !ok {
			continue
		}
		st.RTTMs = r.RTTMs
		st.JitterMs = r.JitterMs
		st.LossPct = r.LossPct
		st.Health = r.Health
		st.Error = r.Error
		st.LastTested = now
		st.HistoryMs = appendHistory(st.HistoryMs, r.RTTMs, 24)
	}
	s.mu.Unlock()
	return results
}

// ProbeOutbound runs one clash-API delay test through outbound tag without
// touching node history. It returns the delay in ms, or an error when sing-box
// could not reach target through that outbound.
func (s *SingBoxEngine) ProbeOutbound(ctx context.Context, tag, target string) (int, error) {
	s.mu.RLock()
	addr := s.clashAddr
	s.mu.RUnlock()
	if addr == "" {
		return 0, errors.New("sing-box clash api not ready")
	}
	if target == "" {
		target = "https://www.gstatic.com/generate_204"
	}
	endpoint := fmt.Sprintf("http://%s/proxies/%s/delay?timeout=3000&url=%s",
		addr, url.PathEscape(tag), url.QueryEscape(target))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var payload struct {
		Delay   int    `json:"delay"`
		Message string `json:"message"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	if payload.Delay <= 0 {
		if payload.Message == "" {
			payload.Message = fmt.Sprintf("delay test failed (%d)", resp.StatusCode)
		}
		return 0, errors.New(payload.Message)
	}
	return payload.Delay, nil
}
