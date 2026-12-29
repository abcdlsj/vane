package idclient

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	secretAccessToken  = "access_token"
	secretAccessExpiry = "access_expires_at"
	secretRefreshToken = "refresh_token"
	secretMVK          = "mvk"
)

// Option customizes Manager construction (mainly for tests).
type Option func(*Manager)

func WithSecretBackend(backend SecretBackend) Option {
	return func(m *Manager) {
		if backend != nil {
			m.secrets = backend
		}
	}
}

func WithHTTPClient(hc *http.Client) Option {
	return func(m *Manager) {
		if hc != nil {
			m.client.httpClient = hc
		}
	}
}

func WithOpenURL(fn func(string) error) Option {
	return func(m *Manager) {
		m.openURL = fn
	}
}

// Manager orchestrates auth flows, token rotation, vault unlock, and encrypted KV sync.
type Manager struct {
	cfg     Config
	client  *Client
	secrets SecretBackend
	adapter SyncAdapter
	openURL func(string) error

	mu            sync.Mutex
	refreshMu     sync.Mutex
	syncMu        sync.Mutex
	meta          AccountMeta
	mvk           []byte
	syncing       bool
	authError     string
	pendingDevice *PendingDeviceFlow
	authCancel    context.CancelFunc
	debounceTimer *time.Timer
	closed        bool
}

// NewManager creates an account Manager. When no account.json exists and no
// default server URL is resolved (Scheme 2 pure-local), it performs zero
// keychain or network operations.
func NewManager(cfg Config, adapter SyncAdapter, opts ...Option) (*Manager, error) {
	if cfg.AppID == "" {
		return nil, fmt.Errorf("idclient: AppID is required")
	}
	if cfg.Namespace == "" {
		cfg.Namespace = DefaultNamespace
	}
	if cfg.Platform == "" {
		cfg.Platform = defaultPlatform()
	}
	if cfg.DeviceName == "" {
		if host, err := os.Hostname(); err == nil && host != "" {
			cfg.DeviceName = host
		} else {
			cfg.DeviceName = "Desktop"
		}
	}
	if cfg.KeychainService == "" {
		cfg.KeychainService = "com.abcdlsj." + cfg.AppID + ".account"
	}

	m := &Manager{
		cfg:     cfg,
		client:  NewClient(cfg.UserAgent),
		adapter: adapter,
	}
	for _, opt := range opts {
		opt(m)
	}
	if m.secrets == nil {
		m.secrets = NewHybridSecretStore(cfg.KeychainService, cfg.DataDir, cfg.NoKeychainEnv)
	}

	if err := m.loadMeta(); err != nil {
		return nil, err
	}
	return m, nil
}

func defaultPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	case "linux":
		return "linux"
	default:
		return runtime.GOOS
	}
}

func (m *Manager) metaPath() string {
	if m.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, "account.json")
}

func (m *Manager) loadMeta() error {
	p := m.metaPath()
	if p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			var loaded AccountMeta
			if err := json.Unmarshal(raw, &loaded); err == nil {
				m.meta = loaded
				if m.meta.DeviceID == "" {
					m.meta.DeviceID = randomDeviceID()
				}
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	home, _ := os.UserHomeDir()
	defaultURL := ResolveDefaultServerURL(m.cfg.BuildServerURL, home, os.Getenv)
	if defaultURL == "" {
		m.meta = AccountMeta{Configured: false}
		return nil
	}
	m.meta = AccountMeta{
		Configured: true,
		ServerURL:  defaultURL,
		DeviceID:   randomDeviceID(),
	}
	return nil
}

func (m *Manager) saveMetaLocked() error {
	p := m.metaPath()
	if p == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m.meta, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (m *Manager) secretKey(name string) string {
	return m.cfg.AppID + ":" + name
}

func (m *Manager) hasMVK() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.mvk) == 32 {
		return true
	}
	if !m.meta.Configured || m.meta.User == nil {
		return false
	}
	val, err := m.secrets.Get(m.secretKey(secretMVK))
	if err != nil {
		return false
	}
	mvk, err := B64uDecode(val)
	if err != nil || len(mvk) != 32 {
		return false
	}
	m.mvk = mvk
	return true
}

func (m *Manager) getMVK() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.mvk) == 32 {
		cp := make([]byte, 32)
		copy(cp, m.mvk)
		return cp, nil
	}
	if !m.meta.Configured || m.meta.User == nil {
		return nil, fmt.Errorf("account not signed in")
	}
	val, err := m.secrets.Get(m.secretKey(secretMVK))
	if err != nil {
		return nil, fmt.Errorf("vault is locked")
	}
	mvk, err := B64uDecode(val)
	if err != nil || len(mvk) != 32 {
		return nil, fmt.Errorf("corrupted vault key")
	}
	m.mvk = mvk
	cp := make([]byte, 32)
	copy(cp, mvk)
	return cp, nil
}

// GetStatus returns a UI-safe snapshot of the current account state.
func (m *Manager) GetStatus() Status {
	unlocked := m.hasMVK()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buildStatusLocked(unlocked)
}

func (m *Manager) buildStatusLocked(vaultUnlocked bool) Status {
	var pendingCopy *PendingDeviceFlow
	if m.pendingDevice != nil {
		cp := *m.pendingDevice
		pendingCopy = &cp
	}
	var userCopy *UserInfo
	if m.meta.User != nil {
		cp := *m.meta.User
		userCopy = &cp
	}
	var sessCopy *SessionInfo
	if m.meta.Session != nil {
		cp := *m.meta.Session
		sessCopy = &cp
	}
	return Status{
		Configured:     m.meta.Configured && m.meta.ServerURL != "",
		ServerURL:      m.meta.ServerURL,
		SignedIn:       m.meta.Configured && m.meta.User != nil,
		VaultUnlocked:  m.meta.Configured && m.meta.User != nil && vaultUnlocked,
		Syncing:        m.syncing,
		SyncPaused:     m.meta.SyncPaused,
		IncludeSecrets: m.meta.IncludeSecrets,
		DeviceID:       m.meta.DeviceID,
		DeviceName:     m.cfg.DeviceName,
		User:           userCopy,
		Session:        sessCopy,
		LastSyncedAt:   m.meta.LastSyncedAt,
		LastRevision:   m.meta.LastRevision,
		LastError:      m.meta.LastError,
		AuthError:      m.authError,
		PendingDevice:  pendingCopy,
	}
}

func (m *Manager) emitStatus() {
	if m.cfg.OnStatus != nil {
		m.cfg.OnStatus(m.GetStatus())
	}
}

// ConnectServer validates and persists the ID server URL without requiring sign-in yet.
func (m *Manager) ConnectServer(ctx context.Context, rawURL string) (Status, error) {
	norm, err := NormalizeServerURL(rawURL)
	if err != nil {
		return m.GetStatus(), err
	}
	if err := m.client.Health(ctx, norm); err != nil {
		return m.GetStatus(), fmt.Errorf("connect server %s: %w", norm, err)
	}

	m.mu.Lock()
	if m.meta.DeviceID == "" {
		m.meta.DeviceID = randomDeviceID()
	}
	if m.meta.ServerURL != norm && m.meta.User != nil {
		// Switching servers clears previous server's session metadata & secrets.
		m.clearLocalSessionLocked()
	}
	m.meta.Configured = true
	m.meta.ServerURL = norm
	m.authError = ""
	m.meta.LastError = ""
	err = m.saveMetaLocked()
	m.mu.Unlock()
	if err != nil {
		return m.GetStatus(), err
	}
	m.emitStatus()
	return m.GetStatus(), nil
}

// HandleDeepLink processes <app>://account/connect?server=... if matched.
func (m *Manager) HandleDeepLink(ctx context.Context, rawURL string) (handled bool, status Status, err error) {
	serverURL, isConnect, parseErr := ParseConnectDeepLink(rawURL, m.cfg.AppID)
	if !isConnect {
		return false, m.GetStatus(), nil
	}
	if parseErr != nil {
		return true, m.GetStatus(), parseErr
	}
	st, err := m.ConnectServer(ctx, serverURL)
	return true, st, err
}

// DisconnectServer clears server configuration and returns the app to pure-local mode.
func (m *Manager) DisconnectServer(ctx context.Context) (Status, error) {
	m.CancelAuth()
	_, _ = m.SignOut(ctx)

	m.mu.Lock()
	m.clearLocalSessionLocked()
	m.meta = AccountMeta{Configured: false}
	err := m.saveMetaLocked()
	m.mu.Unlock()

	m.emitStatus()
	return m.GetStatus(), err
}

func (m *Manager) clearLocalSessionLocked() {
	if m.debounceTimer != nil {
		m.debounceTimer.Stop()
		m.debounceTimer = nil
	}
	m.mvk = nil
	m.pendingDevice = nil
	m.meta.User = nil
	m.meta.Session = nil
	m.meta.LastSyncedAt = 0
	m.meta.LastRevision = 0
	m.meta.LastContentHash = ""
	m.meta.LastError = ""
	_ = m.secrets.Delete(m.secretKey(secretAccessToken))
	_ = m.secrets.Delete(m.secretKey(secretAccessExpiry))
	_ = m.secrets.Delete(m.secretKey(secretRefreshToken))
	_ = m.secrets.Delete(m.secretKey(secretMVK))
}

func (m *Manager) storeSessionLocked(accessToken string, expiresAt int64, refreshToken string, user UserInfo, session SessionInfo, mvk []byte) error {
	if err := m.secrets.Set(m.secretKey(secretAccessToken), accessToken); err != nil {
		return err
	}
	if err := m.secrets.Set(m.secretKey(secretAccessExpiry), strconv.FormatInt(expiresAt, 10)); err != nil {
		return err
	}
	if refreshToken != "" {
		if err := m.secrets.Set(m.secretKey(secretRefreshToken), refreshToken); err != nil {
			return err
		}
	}
	if len(mvk) == 32 {
		if err := m.secrets.Set(m.secretKey(secretMVK), B64uEncode(mvk)); err != nil {
			return err
		}
		cp := make([]byte, 32)
		copy(cp, mvk)
		m.mvk = cp
	}
	m.meta.User = &user
	m.meta.Session = &session
	m.authError = ""
	m.meta.LastError = ""
	return m.saveMetaLocked()
}

// CancelAuth cancels any in-flight browser OAuth listener or device-code poller.
func (m *Manager) CancelAuth() {
	m.mu.Lock()
	cancel := m.authCancel
	m.authCancel = nil
	m.pendingDevice = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.emitStatus()
}

// StartBrowserSignIn starts a localhost loopback callback server, opens the
// ID authorize URL in the system browser (if configured), and completes PKCE + ECDH MVK exchange.
// Returns the authorize URL so callers can also display or copy it if needed.
func (m *Manager) StartBrowserSignIn(ctx context.Context) (string, error) {
	m.CancelAuth()

	m.mu.Lock()
	if !m.meta.Configured || m.meta.ServerURL == "" {
		m.mu.Unlock()
		return "", fmt.Errorf("connect an account server first")
	}
	serverURL := m.meta.ServerURL
	deviceID := m.meta.DeviceID
	if deviceID == "" {
		deviceID = randomDeviceID()
		m.meta.DeviceID = deviceID
	}
	m.mu.Unlock()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("start loopback listener: %w", err)
	}

	verifier, challenge, err := GeneratePKCE()
	if err != nil {
		_ = ln.Close()
		return "", err
	}
	state, _, err := GeneratePKCE()
	if err != nil {
		_ = ln.Close()
		return "", err
	}
	ecdhPriv, ecdhPub, err := GenerateECDHKeyPair()
	if err != nil {
		_ = ln.Close()
		return "", err
	}

	addr := ln.Addr().(*net.TCPAddr)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", addr.Port)
	authURL := m.client.AuthorizeURL(
		serverURL,
		m.cfg.AppID,
		deviceID,
		m.cfg.DeviceName,
		m.cfg.Platform,
		m.cfg.AppVersion,
		redirectURI,
		challenge,
		state,
		ecdhPub,
	)

	flowCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	m.mu.Lock()
	m.authCancel = cancel
	m.authError = ""
	m.mu.Unlock()

	doneOnce := sync.Once{}
	var srv *http.Server
	shutdown := func() {
		doneOnce.Do(func() {
			cancel()
			_ = srv.Close()
			_ = ln.Close()
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errParam := q.Get("error"); errParam != "" {
			desc := q.Get("error_description")
			if desc == "" {
				desc = errParam
			}
			m.mu.Lock()
			m.authError = desc
			m.mu.Unlock()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, desc)))
			m.emitStatus()
			go shutdown()
			return
		}
		gotState := q.Get("state")
		if len(gotState) != len(state) || subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
			msg := "OAuth state mismatch."
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, msg)))
			return
		}
		code := q.Get("code")
		if code == "" {
			msg := "Missing authorization code."
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, msg)))
			return
		}

		tok, exErr := m.client.ExchangeOAuthCode(flowCtx, serverURL, code, verifier, redirectURI)
		if exErr != nil {
			m.mu.Lock()
			m.authError = exErr.Error()
			m.mu.Unlock()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, exErr.Error())))
			m.emitStatus()
			go shutdown()
			return
		}

		var mvk []byte
		if tok.SealedVaultKey != nil {
			mvk, err = UnsealMVK(ecdhPriv, tok.SealedVaultKey, "oauth:"+challenge)
			if err != nil {
				m.mu.Lock()
				m.authError = "Failed to unseal vault key: " + err.Error()
				m.mu.Unlock()
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, "Failed to unseal vault key.")))
				m.emitStatus()
				go shutdown()
				return
			}
		}

		m.mu.Lock()
		saveErr := m.storeSessionLocked(tok.AccessToken, tok.AccessTokenExpiresAt, tok.RefreshToken, tok.User, tok.Session, mvk)
		m.authCancel = nil
		m.mu.Unlock()
		if saveErr != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, saveErr.Error())))
			go shutdown()
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(RenderLoopbackHTML(m.cfg.AppName, "")))
		m.emitStatus()
		go func() {
			shutdown()
			if len(mvk) == 32 && m.adapter != nil {
				_, _ = m.SyncNow(context.Background())
			}
		}()
	})

	srv = &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(ln)
	}()
	go func() {
		<-flowCtx.Done()
		shutdown()
	}()

	if m.openURL != nil {
		if err := m.openURL(authURL); err != nil {
			shutdown()
			return authURL, fmt.Errorf("open browser: %w", err)
		}
	}
	return authURL, nil
}

// StartDeviceSignIn begins RFC-style Device Code Flow with ephemeral P-256 ECDH handoff.
func (m *Manager) StartDeviceSignIn(ctx context.Context) (*PendingDeviceFlow, error) {
	m.CancelAuth()

	m.mu.Lock()
	if !m.meta.Configured || m.meta.ServerURL == "" {
		m.mu.Unlock()
		return nil, fmt.Errorf("connect an account server first")
	}
	serverURL := m.meta.ServerURL
	deviceID := m.meta.DeviceID
	if deviceID == "" {
		deviceID = randomDeviceID()
		m.meta.DeviceID = deviceID
	}
	m.mu.Unlock()

	ecdhPriv, ecdhPub, err := GenerateECDHKeyPair()
	if err != nil {
		return nil, err
	}
	started, err := m.client.StartDeviceFlow(ctx, serverURL, DeviceStartRequest{
		AppID:      m.cfg.AppID,
		DeviceID:   deviceID,
		DeviceName: m.cfg.DeviceName,
		Platform:   m.cfg.Platform,
		AppVersion: m.cfg.AppVersion,
		ECDHPub:    ecdhPub,
	})
	if err != nil {
		return nil, err
	}

	pending := &PendingDeviceFlow{
		UserCode:        started.UserCode,
		VerificationURI: started.VerificationURI,
		QRSvg:           started.QRSvg,
		ExpiresAt:       started.ExpiresAt,
		ExpiresIn:       started.ExpiresIn,
		Interval:        started.Interval,
	}
	pollCtx, cancel := context.WithCancel(context.Background())

	m.mu.Lock()
	m.pendingDevice = pending
	m.authCancel = cancel
	m.authError = ""
	m.mu.Unlock()
	m.emitStatus()

	go m.pollDeviceLoop(pollCtx, serverURL, started.DeviceCode, started.UserCode, started.Interval, ecdhPriv)
	cp := *pending
	return &cp, nil
}

func (m *Manager) pollDeviceLoop(ctx context.Context, serverURL, deviceCode, userCode string, intervalSec int, ecdhPriv *ecdh.PrivateKey) {
	if intervalSec <= 0 {
		intervalSec = 2
	}
	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()

	normCode := NormalizeUserCode(userCode)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			res, err := m.client.PollDeviceFlow(ctx, serverURL, deviceCode)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				continue
			}
			switch res.Status {
			case "pending":
				continue
			case "denied":
				m.mu.Lock()
				m.pendingDevice = nil
				m.authCancel = nil
				m.authError = "Device approval denied."
				m.mu.Unlock()
				m.emitStatus()
				return
			case "expired":
				m.mu.Lock()
				m.pendingDevice = nil
				m.authCancel = nil
				m.authError = "Approval code expired."
				m.mu.Unlock()
				m.emitStatus()
				return
			case "approved":
				var mvk []byte
				if res.SealedVaultKey != nil {
					mvk, err = UnsealMVK(ecdhPriv, res.SealedVaultKey, "device:"+normCode)
					if err != nil {
						m.mu.Lock()
						m.pendingDevice = nil
						m.authCancel = nil
						m.authError = "Failed to unseal vault key: " + err.Error()
						m.mu.Unlock()
						m.emitStatus()
						return
					}
				}
				if res.User == nil || res.Session == nil {
					m.mu.Lock()
					m.pendingDevice = nil
					m.authCancel = nil
					m.authError = "Malformed approval payload."
					m.mu.Unlock()
					m.emitStatus()
					return
				}
				m.mu.Lock()
				m.pendingDevice = nil
				m.authCancel = nil
				_ = m.storeSessionLocked(res.AccessToken, res.AccessTokenExpiresAt, res.RefreshToken, *res.User, *res.Session, mvk)
				m.mu.Unlock()
				m.emitStatus()
				if len(mvk) == 32 && m.adapter != nil {
					_, _ = m.SyncNow(context.Background())
				}
				return
			}
		}
	}
}

// LoginWithRecoveryKey authenticates with email + Recovery Key and unlocks the MVK.
func (m *Manager) LoginWithRecoveryKey(ctx context.Context, email, recoveryKey string) (Status, error) {
	m.CancelAuth()

	m.mu.Lock()
	if !m.meta.Configured || m.meta.ServerURL == "" {
		m.mu.Unlock()
		return m.GetStatus(), fmt.Errorf("connect an account server first")
	}
	serverURL := m.meta.ServerURL
	deviceID := m.meta.DeviceID
	if deviceID == "" {
		deviceID = randomDeviceID()
		m.meta.DeviceID = deviceID
	}
	m.mu.Unlock()

	rawSecret, err := ParseRecoveryKey(recoveryKey)
	if err != nil {
		return m.GetStatus(), err
	}
	authVerifier, wrapKey, err := DeriveRecoveryKeys(rawSecret)
	if err != nil {
		return m.GetStatus(), err
	}

	resp, err := m.client.RecoveryLogin(ctx, serverURL, RecoveryLoginRequest{
		Email:        strings.TrimSpace(email),
		AuthVerifier: authVerifier,
		AppID:        m.cfg.AppID,
		DeviceID:     deviceID,
		DeviceName:   m.cfg.DeviceName,
		Platform:     m.cfg.Platform,
		AppVersion:   m.cfg.AppVersion,
	})
	if err != nil {
		return m.GetStatus(), err
	}

	mvk, err := unwrapFromWraps(wrapKey, resp.VaultWraps)
	if err != nil {
		return m.GetStatus(), err
	}

	m.mu.Lock()
	saveErr := m.storeSessionLocked(resp.AccessToken, resp.AccessTokenExpiresAt, resp.RefreshToken, resp.User, resp.Session, mvk)
	m.mu.Unlock()
	if saveErr != nil {
		return m.GetStatus(), saveErr
	}
	m.emitStatus()
	if m.adapter != nil {
		_, _ = m.SyncNow(ctx)
	}
	return m.GetStatus(), nil
}

// UnlockVault unlocks an already signed-in session using the Recovery Key.
func (m *Manager) UnlockVault(ctx context.Context, recoveryKey string) (Status, error) {
	rawSecret, err := ParseRecoveryKey(recoveryKey)
	if err != nil {
		return m.GetStatus(), err
	}
	_, wrapKey, err := DeriveRecoveryKeys(rawSecret)
	if err != nil {
		return m.GetStatus(), err
	}

	var wrapsResp *VaultWrapsResponse
	err = m.withAuth(ctx, func(serverURL, token string) error {
		var rErr error
		wrapsResp, rErr = m.client.GetVaultWraps(ctx, serverURL, token)
		return rErr
	})
	if err != nil {
		return m.GetStatus(), err
	}
	mvk, err := unwrapFromWraps(wrapKey, wrapsResp.Wraps)
	if err != nil {
		return m.GetStatus(), err
	}

	if err := m.secrets.Set(m.secretKey(secretMVK), B64uEncode(mvk)); err != nil {
		return m.GetStatus(), err
	}
	m.mu.Lock()
	m.mvk = mvk
	m.authError = ""
	m.mu.Unlock()
	m.emitStatus()
	if m.adapter != nil {
		_, _ = m.SyncNow(ctx)
	}
	return m.GetStatus(), nil
}

func unwrapFromWraps(wrapKey []byte, wraps []VaultKeyWrap) ([]byte, error) {
	for _, w := range wraps {
		if w.Kind == "recovery_key" {
			mvk, err := UnwrapMVKWithKey(wrapKey, w.WrappedMVK, "mvk-wrap:v1:recovery")
			if err != nil {
				return nil, fmt.Errorf("unwrap recovery vault key: %w", err)
			}
			return mvk, nil
		}
	}
	return nil, fmt.Errorf("no recovery key wrap found on account")
}

// SignOut revokes the current app session and clears tokens + cached MVK while preserving ServerURL.
func (m *Manager) SignOut(ctx context.Context) (Status, error) {
	m.CancelAuth()

	m.mu.Lock()
	serverURL := m.meta.ServerURL
	signedIn := m.meta.Configured && m.meta.User != nil
	m.mu.Unlock()

	if signedIn && serverURL != "" {
		if tok, err := m.secrets.Get(m.secretKey(secretAccessToken)); err == nil && tok != "" {
			_ = m.client.Logout(ctx, serverURL, tok)
		}
	}

	m.mu.Lock()
	m.clearLocalSessionLocked()
	m.authError = ""
	err := m.saveMetaLocked()
	m.mu.Unlock()

	m.emitStatus()
	return m.GetStatus(), err
}

// RefreshStatus queries /v1/auth/me and returns updated status including active sessions.
func (m *Manager) RefreshStatus(ctx context.Context) (Status, error) {
	var me *MeResponse
	err := m.withAuth(ctx, func(serverURL, token string) error {
		var rErr error
		me, rErr = m.client.GetMe(ctx, serverURL, token)
		return rErr
	})
	if err != nil {
		return m.GetStatus(), err
	}
	m.mu.Lock()
	m.meta.User = &me.User
	for _, s := range me.Sessions {
		if s.IsCurrent {
			cp := s
			m.meta.Session = &cp
			break
		}
	}
	_ = m.saveMetaLocked()
	m.mu.Unlock()

	st := m.GetStatus()
	st.Sessions = me.Sessions
	return st, nil
}

// SetSyncPaused toggles background/manual auto-sync without signing out.
func (m *Manager) SetSyncPaused(paused bool) (Status, error) {
	m.mu.Lock()
	m.meta.SyncPaused = paused
	if paused && m.debounceTimer != nil {
		m.debounceTimer.Stop()
		m.debounceTimer = nil
	}
	err := m.saveMetaLocked()
	m.mu.Unlock()
	m.emitStatus()
	return m.GetStatus(), err
}

// SetIncludeSecrets toggles syncing sensitive credentials/secrets where supported by the app adapter.
func (m *Manager) SetIncludeSecrets(include bool) (Status, error) {
	m.mu.Lock()
	m.meta.IncludeSecrets = include
	err := m.saveMetaLocked()
	m.mu.Unlock()
	m.emitStatus()
	return m.GetStatus(), err
}

// NotifyLocalChange schedules a debounced SyncNow after local app config/prefs edits.
func (m *Manager) NotifyLocalChange() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.meta.Configured || m.meta.User == nil || m.meta.SyncPaused || m.adapter == nil {
		return
	}
	if m.debounceTimer != nil {
		m.debounceTimer.Stop()
	}
	m.debounceTimer = time.AfterFunc(2*time.Second, func() {
		_, _ = m.SyncNow(context.Background())
	})
}

// SyncNow performs a full pull/merge/push E2EE sync cycle with optimistic locking (409 retry).
func (m *Manager) SyncNow(ctx context.Context) (Status, error) {
	if m.adapter == nil {
		return m.GetStatus(), fmt.Errorf("sync adapter not configured")
	}

	m.syncMu.Lock()
	defer m.syncMu.Unlock()

	m.mu.Lock()
	if !m.meta.Configured || m.meta.User == nil {
		m.mu.Unlock()
		return m.GetStatus(), fmt.Errorf("account not signed in")
	}
	if m.meta.SyncPaused {
		m.mu.Unlock()
		return m.GetStatus(), fmt.Errorf("sync is paused")
	}
	includeSecrets := m.meta.IncludeSecrets
	lastRev := m.meta.LastRevision
	lastHash := m.meta.LastContentHash
	deviceName := m.cfg.DeviceName
	m.syncing = true
	m.meta.LastError = ""
	m.mu.Unlock()
	m.emitStatus()

	defer func() {
		m.mu.Lock()
		m.syncing = false
		m.mu.Unlock()
		m.emitStatus()
	}()

	mvk, err := m.getMVK()
	if err != nil {
		m.recordSyncErr(err)
		return m.GetStatus(), err
	}
	appKey, err := DeriveAppKey(mvk, m.cfg.AppID)
	if err != nil {
		m.recordSyncErr(err)
		return m.GetStatus(), err
	}

	localPayload, localSummary, err := m.adapter.BuildPayload(ctx, includeSecrets)
	if err != nil {
		m.recordSyncErr(err)
		return m.GetStatus(), err
	}
	localRaw, err := CanonicalJSON(localPayload)
	if err != nil {
		m.recordSyncErr(err)
		return m.GetStatus(), err
	}
	localHash := SHA256Hex(localRaw)

	sinceRev := 0
	if lastRev > 0 && lastHash == localHash {
		sinceRev = lastRev
	}

	var remote *RemoteConfigResponse
	err = m.withAuth(ctx, func(serverURL, token string) error {
		var rErr error
		remote, rErr = m.client.GetConfig(ctx, serverURL, token, m.cfg.AppID, m.cfg.Namespace, sinceRev)
		return rErr
	})
	if err != nil {
		m.recordSyncErr(err)
		return m.GetStatus(), err
	}

	if remote.Unchanged && lastHash == localHash {
		m.recordSyncOK(remote.Revision, localHash)
		return m.GetStatus(), nil
	}

	var remoteSnapshot *Snapshot
	if remote.Snapshot != nil {
		remoteSnapshot = remote.Snapshot
	} else if remote.Revision > 0 && remote.Unchanged {
		// Edge case: if server returned unchanged, ensure we have snapshot before merging.
		err = m.withAuth(ctx, func(serverURL, token string) error {
			full, rErr := m.client.GetConfig(ctx, serverURL, token, m.cfg.AppID, m.cfg.Namespace, 0)
			if rErr == nil && full != nil {
				remoteSnapshot = full.Snapshot
			}
			return rErr
		})
		if err != nil {
			m.recordSyncErr(err)
			return m.GetStatus(), err
		}
	}

	for attempt := 0; attempt < 3; attempt++ {
		if remoteSnapshot == nil {
			// Empty remote slot -> initial PUT at baseRevision 0.
			iv, ct, cHash, encErr := EncryptConfig(appKey, m.cfg.AppID, m.cfg.Namespace, 1, localRaw)
			if encErr != nil {
				m.recordSyncErr(encErr)
				return m.GetStatus(), encErr
			}
			putRes, conflict, putErr := m.putConfig(ctx, PutConfigRequest{
				BaseRevision: 0,
				Ciphertext:   ct,
				IV:           iv,
				ContentHash:  cHash,
				Summary:      localSummary,
				DeviceName:   deviceName,
			})
			if conflict != nil {
				remoteSnapshot = conflict.Latest
				continue
			}
			if putErr != nil {
				m.recordSyncErr(putErr)
				return m.GetStatus(), putErr
			}
			m.recordSyncOK(putRes.Revision, cHash)
			return m.GetStatus(), nil
		}

		// Decrypt remote snapshot
		remoteRaw, decErr := DecryptConfig(appKey, m.cfg.AppID, m.cfg.Namespace, remoteSnapshot.Revision, remoteSnapshot.IV, remoteSnapshot.Ciphertext)
		if decErr != nil {
			m.recordSyncErr(fmt.Errorf("decrypt remote config rev %d: %w", remoteSnapshot.Revision, decErr))
			return m.GetStatus(), decErr
		}
		var remoteMap map[string]any
		if uErr := json.Unmarshal(remoteRaw, &remoteMap); uErr != nil {
			m.recordSyncErr(uErr)
			return m.GetStatus(), uErr
		}
		remoteCanonical, _ := CanonicalJSON(remoteMap)
		remoteHash := SHA256Hex(remoteCanonical)

		if remoteHash == localHash {
			m.recordSyncOK(remoteSnapshot.Revision, localHash)
			return m.GetStatus(), nil
		}

		// If local is untouched since last sync (and we previously synced a revision), fast-forward pull.
		if lastRev > 0 && localHash == lastHash {
			if applyErr := m.adapter.ApplyPayload(ctx, remoteMap, includeSecrets); applyErr != nil {
				m.recordSyncErr(applyErr)
				return m.GetStatus(), applyErr
			}
			rebuilt, _, buildErr := m.adapter.BuildPayload(ctx, includeSecrets)
			if buildErr == nil {
				if rbRaw, rbErr := CanonicalJSON(rebuilt); rbErr == nil {
					localHash = SHA256Hex(rbRaw)
				}
			} else {
				localHash = remoteHash
			}
			m.recordSyncOK(remoteSnapshot.Revision, localHash)
			return m.GetStatus(), nil
		}

		// Only local changed since remoteSnapshot.Revision -> direct push
		if lastRev == remoteSnapshot.Revision && localHash != lastHash {
			nextRev := remoteSnapshot.Revision + 1
			iv, ct, cHash, encErr := EncryptConfig(appKey, m.cfg.AppID, m.cfg.Namespace, nextRev, localRaw)
			if encErr != nil {
				m.recordSyncErr(encErr)
				return m.GetStatus(), encErr
			}
			putRes, conflict, putErr := m.putConfig(ctx, PutConfigRequest{
				BaseRevision: remoteSnapshot.Revision,
				Ciphertext:   ct,
				IV:           iv,
				ContentHash:  cHash,
				Summary:      localSummary,
				DeviceName:   deviceName,
			})
			if conflict != nil {
				remoteSnapshot = conflict.Latest
				continue
			}
			if putErr != nil {
				m.recordSyncErr(putErr)
				return m.GetStatus(), putErr
			}
			m.recordSyncOK(putRes.Revision, cHash)
			return m.GetStatus(), nil
		}

		// Both sides diverged or first sync against existing remote -> deterministic merge
		merged, mergedSummary, mergeErr := m.adapter.MergePayload(ctx, localPayload, remoteMap, includeSecrets)
		if mergeErr != nil {
			m.recordSyncErr(mergeErr)
			return m.GetStatus(), mergeErr
		}
		mergedRaw, err := CanonicalJSON(merged)
		if err != nil {
			m.recordSyncErr(err)
			return m.GetStatus(), err
		}
		mergedHash := SHA256Hex(mergedRaw)

		if mergedHash != localHash {
			if applyErr := m.adapter.ApplyPayload(ctx, merged, includeSecrets); applyErr != nil {
				m.recordSyncErr(applyErr)
				return m.GetStatus(), applyErr
			}
			localPayload = merged
			localRaw = mergedRaw
			localHash = mergedHash
			localSummary = mergedSummary
		}

		if mergedHash == remoteHash {
			m.recordSyncOK(remoteSnapshot.Revision, mergedHash)
			return m.GetStatus(), nil
		}

		nextRev := remoteSnapshot.Revision + 1
		iv, ct, cHash, encErr := EncryptConfig(appKey, m.cfg.AppID, m.cfg.Namespace, nextRev, mergedRaw)
		if encErr != nil {
			m.recordSyncErr(encErr)
			return m.GetStatus(), encErr
		}
		putRes, conflict, putErr := m.putConfig(ctx, PutConfigRequest{
			BaseRevision: remoteSnapshot.Revision,
			Ciphertext:   ct,
			IV:           iv,
			ContentHash:  cHash,
			Summary:      mergedSummary,
			DeviceName:   deviceName,
		})
		if conflict != nil {
			remoteSnapshot = conflict.Latest
			continue
		}
		if putErr != nil {
			m.recordSyncErr(putErr)
			return m.GetStatus(), putErr
		}
		m.recordSyncOK(putRes.Revision, mergedHash)
		return m.GetStatus(), nil
	}

	err = fmt.Errorf("sync aborted after repeated revision conflicts")
	m.recordSyncErr(err)
	return m.GetStatus(), err
}

func (m *Manager) putConfig(ctx context.Context, req PutConfigRequest) (*PutConfigResponse, *ConflictError, error) {
	var res *PutConfigResponse
	err := m.withAuth(ctx, func(serverURL, token string) error {
		var pErr error
		res, pErr = m.client.PutConfig(ctx, serverURL, token, m.cfg.AppID, m.cfg.Namespace, req)
		return pErr
	})
	var conflict *ConflictError
	if errors.As(err, &conflict) {
		return nil, conflict, nil
	}
	return res, nil, err
}

func (m *Manager) recordSyncOK(rev int, hash string) {
	m.mu.Lock()
	m.meta.LastSyncedAt = time.Now().UnixMilli()
	m.meta.LastRevision = rev
	m.meta.LastContentHash = hash
	m.meta.LastError = ""
	_ = m.saveMetaLocked()
	m.mu.Unlock()
}

func (m *Manager) recordSyncErr(err error) {
	if err == nil {
		return
	}
	m.mu.Lock()
	m.meta.LastError = err.Error()
	_ = m.saveMetaLocked()
	m.mu.Unlock()
}

func (m *Manager) withAuth(ctx context.Context, fn func(serverURL, accessToken string) error) error {
	m.mu.Lock()
	if !m.meta.Configured || m.meta.ServerURL == "" || m.meta.User == nil {
		m.mu.Unlock()
		return fmt.Errorf("account not signed in")
	}
	serverURL := m.meta.ServerURL
	m.mu.Unlock()

	token, err := m.ensureAccessToken(ctx, serverURL, false)
	if err != nil {
		return err
	}
	err = fn(serverURL, token)
	if !IsUnauthorized(err) {
		return err
	}
	// Retry once after forcing refresh token rotation.
	token, refErr := m.ensureAccessToken(ctx, serverURL, true)
	if refErr != nil {
		return refErr
	}
	return fn(serverURL, token)
}

func (m *Manager) ensureAccessToken(ctx context.Context, serverURL string, forceRefresh bool) (string, error) {
	if !forceRefresh {
		tok, err := m.secrets.Get(m.secretKey(secretAccessToken))
		expStr, _ := m.secrets.Get(m.secretKey(secretAccessExpiry))
		expMs, _ := strconv.ParseInt(expStr, 10, 64)
		nowMs := time.Now().UnixMilli()
		if err == nil && tok != "" && (expMs == 0 || expMs > nowMs+60_000) {
			return tok, nil
		}
	}

	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()

	// Double-check after acquiring refresh lock in case another goroutine rotated tokens.
	if !forceRefresh {
		tok, err := m.secrets.Get(m.secretKey(secretAccessToken))
		expStr, _ := m.secrets.Get(m.secretKey(secretAccessExpiry))
		expMs, _ := strconv.ParseInt(expStr, 10, 64)
		if err == nil && tok != "" && (expMs == 0 || expMs > time.Now().UnixMilli()+60_000) {
			return tok, nil
		}
	}

	rt, err := m.secrets.Get(m.secretKey(secretRefreshToken))
	if err != nil || rt == "" {
		return "", fmt.Errorf("session expired; sign in again")
	}
	ref, err := m.client.RefreshToken(ctx, serverURL, rt)
	if err != nil {
		if IsUnauthorized(err) {
			m.mu.Lock()
			m.clearLocalSessionLocked()
			m.authError = "Session revoked or expired. Please sign in again."
			_ = m.saveMetaLocked()
			m.mu.Unlock()
			m.emitStatus()
		}
		return "", err
	}

	m.mu.Lock()
	_ = m.storeSessionLocked(ref.AccessToken, ref.AccessTokenExpiresAt, ref.RefreshToken, ref.User, ref.Session, nil)
	m.mu.Unlock()
	m.emitStatus()
	return ref.AccessToken, nil
}

// Close cancels background listeners/timers cleanly during app shutdown.
func (m *Manager) Close() {
	m.CancelAuth()
	m.mu.Lock()
	m.closed = true
	if m.debounceTimer != nil {
		m.debounceTimer.Stop()
		m.debounceTimer = nil
	}
	m.mu.Unlock()
}

func randomDeviceID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "dev_" + B64uEncode(b)
}
