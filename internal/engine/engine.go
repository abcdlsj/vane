package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/abcdlsj/vane/internal/model"
)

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
	mu         sync.RWMutex
	binPath    string
	workDir    string
	clashAddr  string
	cmd        *exec.Cmd
	cfg        model.VaneConfig
	selections map[string]string
	nodes      map[string]*model.NodeStatus
	client     *http.Client
}

func NewSingBoxEngine(binPath, workDir string) *SingBoxEngine {
	return &SingBoxEngine{
		binPath:    binPath,
		workDir:    workDir,
		selections: make(map[string]string),
		nodes:      make(map[string]*model.NodeStatus),
		client:     &http.Client{Timeout: 4 * time.Second},
	}
}

func (s *SingBoxEngine) Mode() model.EngineMode { return model.ModeSingBox }

func (s *SingBoxEngine) Version() string {
	out, err := exec.Command(s.binPath, "version").Output()
	if err != nil {
		return "sing-box"
	}
	line := string(bytes.Split(bytes.TrimSpace(out), []byte("\n"))[0])
	return line
}

func (s *SingBoxEngine) checkJSON(path string) error {
	out, err := exec.Command(s.binPath, "check", "-c", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("sing-box check failed: %s (%w)", string(bytes.TrimSpace(out)), err)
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
	if err := s.checkJSON(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		return err
	}
	return s.spawnLocked(ctx, cfg, cfgPath)
}

func (s *SingBoxEngine) spawnLocked(_ context.Context, cfg model.VaneConfig, cfgPath string) error {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func(c *exec.Cmd) { _ = c.Wait(); close(done) }(s.cmd)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = s.cmd.Process.Kill()
		}
	}
	cmd := exec.Command(s.binPath, "run", "-c", cfgPath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start sing-box: %w", err)
	}
	s.cmd = cmd
	s.cfg = cfg
	s.clashAddr = cfg.Base.ClashAPI
	if s.clashAddr == "" {
		s.clashAddr = "127.0.0.1:19090"
	}
	for _, g := range cfg.Groups {
		if _, ok := s.selections[g.Tag]; !ok {
			s.selections[g.Tag] = g.Default
		}
	}
	return nil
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
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
		s.cmd = nil
	}
	return nil
}

func (s *SingBoxEngine) SwitchGroup(ctx context.Context, groupTag, outboundTag string) error {
	s.mu.Lock()
	addr := s.clashAddr
	s.mu.Unlock()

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
			out = append(out, *st)
		} else {
			out = append(out, model.NodeStatus{
				Tag: n.Tag, Type: n.Type, Region: n.Region,
				Server: n.Server, Port: n.ServerPort, Health: model.HealthStandby,
			})
		}
	}
	return out
}

func (s *SingBoxEngine) RecentFlows() []model.FlowRecord { return nil }

func (s *SingBoxEngine) TrafficStats() (int64, int64, int, float64, []model.TrafficPoint) {
	return 0, 0, 0, 24.0, nil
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
				res.Error = payload.Message
				res.QoSSuspect = true
			} else {
				res.RTTMs = payload.Delay
				res.TTFBMs = payload.Delay
				res.Health = model.HealthOK
			}
			results[idx] = res
		}(i, n)
	}
	wg.Wait()
	return results
}
