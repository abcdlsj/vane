package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/abcdlsj/vane/internal/accounts"
	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/idclient"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
)

type backendGetter func() (*daemon.Daemon, *ipc.Client, http.Handler, bool)

type accountServiceConfig struct {
	DataDir        string
	AppVersion     string
	BuildServerURL string
	GetBackend     backendGetter
	OpenBrowser    func(url string) error
	OnSynced       func(prefsChanged, configChanged bool)
}

type accountService struct {
	mgr        *idclient.Manager
	adapter    *accounts.Adapter
	getBackend backendGetter
	onSynced   func(prefsChanged, configChanged bool)

	syncSeq atomic.Int64
}

func newAccountService(cfg accountServiceConfig) (*accountService, error) {
	svc := &accountService{
		getBackend: cfg.GetBackend,
		onSynced:   cfg.OnSynced,
	}
	svc.adapter = accounts.NewAdapter(cfg.DataDir, svc)
	var opts []idclient.Option
	if cfg.OpenBrowser != nil {
		opts = append(opts, idclient.WithOpenURL(cfg.OpenBrowser))
	}
	mgr, err := idclient.NewManager(idclient.Config{
		AppID:           "vane",
		AppName:         "Vane",
		AppVersion:      cfg.AppVersion,
		Namespace:       "default",
		DataDir:         cfg.DataDir,
		KeychainService: "com.abcdlsj.vane.account",
		NoKeychainEnv:   "VANE_NO_KEYCHAIN",
		BuildServerURL:  cfg.BuildServerURL,
	}, svc.adapter, opts...)
	if err != nil {
		return nil, err
	}
	svc.mgr = mgr
	return svc, nil
}

func (s *accountService) Close() {
	if s != nil && s.mgr != nil {
		s.mgr.Close()
	}
}

func (s *accountService) CurrentBackend() accounts.Backend {
	if s.getBackend == nil {
		return nil
	}
	emb, cli, _, _ := s.getBackend()
	if emb != nil {
		return emb
	}
	if cli != nil {
		return &ipcBackend{cli: cli}
	}
	return nil
}

func (s *accountService) NotifySynced(prefsChanged, configChanged bool) {
	s.syncSeq.Add(1)
	if s.onSynced != nil {
		s.onSynced(prefsChanged, configChanged)
	}
}

func (s *accountService) NotifyLocalChange() {
	if s != nil && s.mgr != nil {
		s.mgr.NotifyLocalChange()
	}
}

func (s *accountService) HandleDeepLink(ctx context.Context, rawURL string) bool {
	if s == nil || s.mgr == nil {
		return false
	}
	handled, _, _ := s.mgr.HandleDeepLink(ctx, rawURL)
	return handled
}

type accountStatusResponse struct {
	idclient.Status
	SyncSeq int64 `json:"syncSeq"`
}

func (s *accountService) statusPayload() accountStatusResponse {
	return accountStatusResponse{
		Status:  s.mgr.GetStatus(),
		SyncSeq: s.syncSeq.Load(),
	}
}

func (s *accountService) handleHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s == nil || s.mgr == nil {
		writeAccountErr(w, http.StatusServiceUnavailable, "account service unavailable")
		return
	}

	switch r.URL.Path {
	case "/api/account/status":
		if r.Method != http.MethodGet {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeAccountJSON(w, http.StatusOK, s.statusPayload())

	case "/api/account/connect":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			ServerURL string `json:"serverUrl"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAccountErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		st, err := s.mgr.ConnectServer(r.Context(), req.ServerURL)
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/disconnect":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		st, err := s.mgr.DisconnectServer(r.Context())
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/signin/browser":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		authURL, err := s.mgr.StartBrowserSignIn(r.Context())
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, map[string]any{
			"authorizeUrl": authURL,
			"status":       s.statusPayload(),
		})

	case "/api/account/signin/device":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		flow, err := s.mgr.StartDeviceSignIn(r.Context())
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, flow)

	case "/api/account/auth/cancel":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.mgr.CancelAuth()
		writeAccountJSON(w, http.StatusOK, s.statusPayload())

	case "/api/account/signin/recovery":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Email       string `json:"email"`
			RecoveryKey string `json:"recoveryKey"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAccountErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		st, err := s.mgr.LoginWithRecoveryKey(r.Context(), req.Email, req.RecoveryKey)
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/vault/unlock":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			RecoveryKey string `json:"recoveryKey"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAccountErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		st, err := s.mgr.UnlockVault(r.Context(), req.RecoveryKey)
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/signout":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		st, err := s.mgr.SignOut(r.Context())
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/refresh":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		st, err := s.mgr.RefreshStatus(r.Context())
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/sync":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		st, err := s.mgr.SyncNow(r.Context())
		if err != nil {
			writeAccountJSON(w, http.StatusBadGateway, map[string]any{
				"error":  err.Error(),
				"status": accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()},
			})
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/pause":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Paused bool `json:"paused"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAccountErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		st, err := s.mgr.SetSyncPaused(req.Paused)
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	case "/api/account/secrets":
		if r.Method != http.MethodPost {
			writeAccountErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Include bool `json:"include"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAccountErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		st, err := s.mgr.SetIncludeSecrets(req.Include)
		if err != nil {
			writeAccountErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAccountJSON(w, http.StatusOK, accountStatusResponse{Status: st, SyncSeq: s.syncSeq.Load()})

	default:
		writeAccountErr(w, http.StatusNotFound, "unknown account endpoint")
	}
}

func isAccountSyncTriggerPath(path, method string) bool {
	if method != http.MethodPost && method != http.MethodPut && method != http.MethodDelete {
		return false
	}
	switch {
	case path == "/api/v1/config/apply",
		path == "/api/v1/scene",
		path == "/api/v1/switch",
		path == "/api/v1/prefs":
		return true
	}
	return false
}

func extractDeepLinkArgs(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "vane://") {
			return arg
		}
	}
	return ""
}

func writeAccountJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAccountErr(w http.ResponseWriter, code int, msg string) {
	writeAccountJSON(w, code, map[string]string{"error": msg})
}

type ipcBackend struct {
	cli *ipc.Client
}

func (b *ipcBackend) GetConfigBundle() map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var out map[string]any
	if err := b.cli.Get(ctx, "/v1/config", &out); err != nil {
		return nil
	}
	return out
}

func (b *ipcBackend) ApplyConfig(ctx context.Context, req model.ApplyRequest) model.ApplyResult {
	var res model.ApplyResult
	if err := b.cli.Post(ctx, "/v1/config/apply", req, &res); err != nil {
		return model.ApplyResult{Applied: false, Error: err.Error()}
	}
	return res
}

func (b *ipcBackend) GetPreferences() model.UIPreferences {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var prefs model.UIPreferences
	_ = b.cli.Get(ctx, "/v1/prefs", &prefs)
	return prefs
}

func (b *ipcBackend) SavePreferences(p model.UIPreferences) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return b.cli.Put(ctx, "/v1/prefs", p, nil)
}

func (b *ipcBackend) Snapshot() model.TopologySnapshot {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var snap model.TopologySnapshot
	_ = b.cli.Get(ctx, "/v1/status", &snap)
	return snap
}

func (b *ipcBackend) SwitchGroup(ctx context.Context, groupTag, outboundTag string) error {
	return b.cli.Post(ctx, "/v1/switch", map[string]string{
		"group":    groupTag,
		"outbound": outboundTag,
	}, nil)
}
