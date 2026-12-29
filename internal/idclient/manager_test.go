package idclient

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

type failingSecretStore struct{}

func (failingSecretStore) Get(string) (string, error) { return "", errors.New("should not touch secrets") }
func (failingSecretStore) Set(string, string) error   { return errors.New("should not touch secrets") }
func (failingSecretStore) Delete(string) error        { return errors.New("should not touch secrets") }

type mapSyncAdapter struct {
	mu          sync.Mutex
	data        map[string]any
	appliedHist []map[string]any
}

func newMapSyncAdapter(initial map[string]any) *mapSyncAdapter {
	cp := make(map[string]any, len(initial))
	for k, v := range initial {
		cp[k] = v
	}
	return &mapSyncAdapter{data: cp}
}

func (a *mapSyncAdapter) BuildPayload(_ context.Context, _ bool) (map[string]any, map[string]any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make(map[string]any, len(a.data))
	for k, v := range a.data {
		cp[k] = v
	}
	return cp, map[string]any{"keys": len(cp)}, nil
}

func (a *mapSyncAdapter) ApplyPayload(_ context.Context, remote map[string]any, _ bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make(map[string]any, len(remote))
	for k, v := range remote {
		cp[k] = v
	}
	a.data = cp
	a.appliedHist = append(a.appliedHist, cp)
	return nil
}

func (a *mapSyncAdapter) MergePayload(_ context.Context, local, remote map[string]any, _ bool) (map[string]any, map[string]any, error) {
	merged := make(map[string]any, len(remote)+len(local))
	for k, v := range remote {
		merged[k] = v
	}
	for k, v := range local {
		merged[k] = v
	}
	return merged, map[string]any{"keys": len(merged), "merged": true}, nil
}

func (a *mapSyncAdapter) snapshot() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make(map[string]any, len(a.data))
	for k, v := range a.data {
		cp[k] = v
	}
	return cp
}

type mockIDServer struct {
	t           *testing.T
	srv         *httptest.Server
	mvk         []byte
	accessTok   string
	refreshTok  string
	tokenCount  int
	devicePolls int
	rev         int
	snapshot    *Snapshot
	recWrap     string
	authVerify  string
	requests    int
}

func newMockIDServer(t *testing.T, initialMVK []byte) *mockIDServer {
	t.Helper()
	m := &mockIDServer{
		t:          t,
		mvk:        initialMVK,
		accessTok:  "access-1",
		refreshTok: "refresh-1",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/v1/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		code := body["code"]
		// code encodes "pub=...&challenge=..." in our mock test
		var peerPub, challenge string
		if u, err := url.ParseQuery(code); err == nil {
			peerPub = u.Get("pub")
			challenge = u.Get("challenge")
		}
		sealed, err := SealMVKForPeer(m.mvk, peerPub, "oauth:"+challenge)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.tokenCount++
		writeJSON(w, http.StatusOK, OAuthTokenResponse{
			AccessToken:          m.accessTok,
			AccessTokenExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
			RefreshToken:         m.refreshTok,
			User:                 UserInfo{ID: "usr_1", Email: "tester@example.com", DisplayName: "Tester"},
			Session:              SessionInfo{ID: "ses_1", AppID: "vane", DeviceID: "dev_1", DeviceName: "Mac", Platform: "darwin", IsCurrent: true},
			SealedVaultKey:       sealed,
		})
	})
	mux.HandleFunc("/v1/device/start", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		var req DeviceStartRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		writeJSON(w, http.StatusOK, DeviceStartResponse{
			DeviceCode:      "devcode:" + req.ECDHPub,
			UserCode:        "ABCD-1234",
			VerificationURI: m.srv.URL + "/device?code=ABCD-1234",
			ExpiresAt:       time.Now().Add(5 * time.Minute).UnixMilli(),
			ExpiresIn:       300,
			Interval:        1,
		})
	})
	mux.HandleFunc("/v1/device/poll", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.devicePolls++
		if m.devicePolls == 1 {
			writeJSON(w, http.StatusAccepted, map[string]any{"status": "pending"})
			return
		}
		dc := body["deviceCode"]
		peerPub := dc[len("devcode:"):]
		sealed, err := SealMVKForPeer(m.mvk, peerPub, "device:ABCD1234")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, DevicePollResult{
			Status:               "approved",
			AccessToken:          m.accessTok,
			AccessTokenExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
			RefreshToken:         m.refreshTok,
			User:                 &UserInfo{ID: "usr_1", Email: "tester@example.com", DisplayName: "Tester"},
			Session:              &SessionInfo{ID: "ses_2", AppID: "vane", DeviceID: "dev_2", DeviceName: "Mac", Platform: "darwin", IsCurrent: true},
			SealedVaultKey:       sealed,
		})
	})
	mux.HandleFunc("/v1/auth/recovery/login", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		var req RecoveryLoginRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.AuthVerifier != m.authVerify {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_recovery_key"})
			return
		}
		writeJSON(w, http.StatusOK, RecoveryLoginResponse{
			OK:                   true,
			AccessToken:          m.accessTok,
			AccessTokenExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
			RefreshToken:         m.refreshTok,
			User:                 UserInfo{ID: "usr_1", Email: req.Email, DisplayName: "Tester"},
			Session:              SessionInfo{ID: "ses_3", AppID: req.AppID, DeviceID: req.DeviceID, DeviceName: req.DeviceName, Platform: req.Platform, IsCurrent: true},
			VaultWraps:           []VaultKeyWrap{{ID: "wrap_1", Kind: "recovery_key", WrappedMVK: m.recWrap}},
		})
	})
	mux.HandleFunc("/v1/vault/wraps", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		if !m.checkAuth(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, VaultWrapsResponse{
			Wraps: []VaultKeyWrap{{ID: "wrap_1", Kind: "recovery_key", WrappedMVK: m.recWrap}},
		})
	})
	mux.HandleFunc("/v1/auth/token/refresh", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["refreshToken"] != m.refreshTok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_refresh"})
			return
		}
		m.accessTok = fmt.Sprintf("access-%d", m.tokenCount+2)
		m.refreshTok = fmt.Sprintf("refresh-%d", m.tokenCount+2)
		m.tokenCount++
		writeJSON(w, http.StatusOK, RefreshResponse{
			AccessToken:          m.accessTok,
			AccessTokenExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
			RefreshToken:         m.refreshTok,
			User:                 UserInfo{ID: "usr_1", Email: "tester@example.com", DisplayName: "Tester"},
			Session:              SessionInfo{ID: "ses_1", AppID: "vane", DeviceID: "dev_1", DeviceName: "Mac", Platform: "darwin", IsCurrent: true},
		})
	})
	mux.HandleFunc("/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		if !m.checkAuth(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, MeResponse{
			User:             UserInfo{ID: "usr_1", Email: "tester@example.com", DisplayName: "Tester"},
			CurrentSessionID: "ses_1",
			CurrentAppID:     "vane",
			Sessions:         []SessionInfo{{ID: "ses_1", AppID: "vane", DeviceID: "dev_1", DeviceName: "Mac", Platform: "darwin", IsCurrent: true}},
		})
	})
	mux.HandleFunc("/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/v1/apps/vane/config/default", func(w http.ResponseWriter, r *http.Request) {
		m.requests++
		if !m.checkAuth(w, r) {
			return
		}
		switch r.Method {
		case http.MethodGet:
			if m.snapshot == nil {
				writeJSON(w, http.StatusOK, RemoteConfigResponse{Revision: 0})
				return
			}
			writeJSON(w, http.StatusOK, RemoteConfigResponse{
				Revision:  m.rev,
				UpdatedAt: m.snapshot.UpdatedAt,
				Snapshot:  m.snapshot,
			})
		case http.MethodPut:
			var req PutConfigRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.BaseRevision != m.rev && m.snapshot != nil {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":    "revision_conflict",
					"revision": m.rev,
					"latest":   m.snapshot,
				})
				return
			}
			m.rev++
			m.snapshot = &Snapshot{
				AppID:           "vane",
				Namespace:       "default",
				Revision:        m.rev,
				Ciphertext:      req.Ciphertext,
				IV:              req.IV,
				ContentHash:     req.ContentHash,
				Summary:         req.Summary,
				UpdatedAt:       time.Now().UnixMilli(),
				UpdatedByDevice: "dev_1",
			}
			writeJSON(w, http.StatusOK, PutConfigResponse{
				OK:        true,
				Revision:  m.rev,
				UpdatedAt: m.snapshot.UpdatedAt,
			})
		}
	})

	m.srv = httptest.NewServer(mux)
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockIDServer) checkAuth(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer "+m.accessTok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func TestPureLocalDefaultMakesZeroNetworkOrKeychainCalls(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CI", "true")
	dataDir := t.TempDir()

	mgr, err := NewManager(Config{
		AppID:   "vane",
		AppName: "Vane",
		DataDir: dataDir,
	}, newMapSyncAdapter(nil), WithSecretBackend(failingSecretStore{}))
	if err != nil {
		t.Fatalf("NewManager pure-local failed: %v", err)
	}
	defer mgr.Close()

	st := mgr.GetStatus()
	if st.Configured || st.SignedIn || st.VaultUnlocked {
		t.Fatalf("expected pure-local unconfigured status, got %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "account.json")); !os.IsNotExist(err) {
		t.Fatalf("pure-local boot should not even write account.json prematurely")
	}
}

func TestHybridSecretStoreIsolatedHOMEAndPermissions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VANE_NO_KEYCHAIN", "1")
	dataDir := t.TempDir()

	store := NewHybridSecretStore("com.abcdlsj.vane.account", dataDir, "VANE_NO_KEYCHAIN")
	if store.useKeychain() {
		t.Fatalf("expected useKeychain()=false when VANE_NO_KEYCHAIN=1")
	}
	if err := store.Set("refresh_token", "tok-abc"); err != nil {
		t.Fatalf("store.Set: %v", err)
	}
	got, err := store.Get("refresh_token")
	if err != nil || got != "tok-abc" {
		t.Fatalf("store.Get = (%q, %v)", got, err)
	}
	info, err := os.Stat(filepath.Join(dataDir, ".id-secrets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("fallback secrets perm = %v, want 0600", info.Mode().Perm())
	}
}

func TestBrowserOAuthECDHAndConflictMergeSync(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CI", "true")
	t.Setenv("VANE_NO_KEYCHAIN", "1")

	mvk := make([]byte, 32)
	_, _ = rand.Read(mvk)
	srv := newMockIDServer(t, mvk)

	adapter := newMapSyncAdapter(map[string]any{"theme": "dark", "timeout": float64(15)})
	dataDir := t.TempDir()

	callbackDone := make(chan error, 1)
	mgr, err := NewManager(Config{
		AppID:         "vane",
		AppName:       "Vane",
		DataDir:       dataDir,
		NoKeychainEnv: "VANE_NO_KEYCHAIN",
	}, adapter, WithOpenURL(func(authURL string) error {
		go func() {
			u, err := url.Parse(authURL)
			if err != nil {
				callbackDone <- err
				return
			}
			q := u.Query()
			redir := q.Get("redirect_uri")
			state := q.Get("state")
			challenge := q.Get("code_challenge")
			pub := q.Get("ecdh_pub")
			code := url.Values{"pub": {pub}, "challenge": {challenge}}.Encode()
			resp, err := http.Get(redir + "?code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(state))
			if err != nil {
				callbackDone <- err
				return
			}
			_ = resp.Body.Close()
			callbackDone <- nil
		}()
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// Connect via deep link
	handled, st, err := mgr.HandleDeepLink(context.Background(), "vane://account/connect?server="+url.QueryEscape(srv.srv.URL))
	if err != nil || !handled || !st.Configured || st.ServerURL != srv.srv.URL {
		t.Fatalf("HandleDeepLink failed: handled=%v st=%+v err=%v", handled, st, err)
	}

	if _, err := mgr.StartBrowserSignIn(context.Background()); err != nil {
		t.Fatalf("StartBrowserSignIn: %v", err)
	}
	if err := <-callbackDone; err != nil {
		t.Fatalf("browser loopback callback: %v", err)
	}

	// Wait briefly for loopback goroutine to finish exchange + initial sync
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st = mgr.GetStatus()
		if st.SignedIn && st.VaultUnlocked && st.LastRevision == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !st.SignedIn || !st.VaultUnlocked || st.LastRevision != 1 {
		t.Fatalf("expected signed in + vault unlocked + rev 1, got %+v", st)
	}

	// Seed a remote rev=2 ahead of client's LastRevision=1 to trigger 409 conflict + merge
	appKey, err := DeriveAppKey(mvk, "vane")
	if err != nil {
		t.Fatal(err)
	}
	remotePT, _ := CanonicalJSON(map[string]any{"theme": "dark", "remoteOnly": true})
	iv, ct, hash, err := EncryptConfig(appKey, "vane", "default", 2, remotePT)
	if err != nil {
		t.Fatal(err)
	}
	srv.rev = 2
	srv.snapshot = &Snapshot{
		AppID:       "vane",
		Namespace:   "default",
		Revision:    2,
		IV:          iv,
		Ciphertext:  ct,
		ContentHash: hash,
		UpdatedAt:   time.Now().UnixMilli(),
	}

	// Local edit triggers local dirty + conflict on PutConfig(baseRevision=1) -> merge -> rev 3
	adapter.mu.Lock()
	adapter.data["theme"] = "light"
	adapter.mu.Unlock()

	st, err = mgr.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("SyncNow after conflict: %v", err)
	}
	if st.LastRevision != 3 {
		t.Fatalf("expected LastRevision=3 after merge, got %d", st.LastRevision)
	}
	merged := adapter.snapshot()
	want := map[string]any{"theme": "light", "timeout": float64(15), "remoteOnly": true}
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("merged local state = %#v, want %#v", merged, want)
	}

	// Token refresh on 401 rotation check
	srv.accessTok = "access-rotated-on-server"
	st, err = mgr.RefreshStatus(context.Background())
	if err != nil {
		t.Fatalf("RefreshStatus with 401 refresh rotation: %v", err)
	}
	if len(st.Sessions) != 1 {
		t.Fatalf("expected 1 active session after refresh, got %d", len(st.Sessions))
	}

	// Disconnect clears config even if BuildServerURL were configured
	st, err = mgr.DisconnectServer(context.Background())
	if err != nil {
		t.Fatalf("DisconnectServer: %v", err)
	}
	if st.Configured || st.SignedIn || st.VaultUnlocked {
		t.Fatalf("expected disconnected clean state, got %+v", st)
	}

	reloaded, err := NewManager(Config{
		AppID:          "vane",
		DataDir:        dataDir,
		BuildServerURL: srv.srv.URL,
		NoKeychainEnv:  "VANE_NO_KEYCHAIN",
	}, adapter)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	if reloaded.GetStatus().Configured {
		t.Fatalf("explicit DisconnectServer must override BuildServerURL across restarts")
	}
}

func TestDeviceFlowAndRecoveryLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CI", "true")
	t.Setenv("VANE_NO_KEYCHAIN", "1")

	mvk := make([]byte, 32)
	_, _ = rand.Read(mvk)
	srv := newMockIDServer(t, mvk)

	v := loadVectors(t)
	rawRec, err := B64uDecode(v.Inputs.RecoverySecret)
	if err != nil {
		t.Fatal(err)
	}
	recoveryKeyText := formatRecoveryKey(rawRec)
	authVerify, wrapKey, _ := DeriveRecoveryKeys(rawRec)
	wrapped, err := WrapMVKWithKey(wrapKey, mvk, "mvk-wrap:v1:recovery")
	if err != nil {
		t.Fatal(err)
	}
	srv.authVerify = authVerify
	srv.recWrap = wrapped

	adapter := newMapSyncAdapter(map[string]any{"k": "v"})
	mgr, err := NewManager(Config{
		AppID:         "vane",
		DataDir:       t.TempDir(),
		NoKeychainEnv: "VANE_NO_KEYCHAIN",
	}, adapter)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if _, err := mgr.ConnectServer(context.Background(), srv.srv.URL); err != nil {
		t.Fatal(err)
	}

	// Device flow: poll 1 pending -> poll 2 approved + unsealed MVK
	pending, err := mgr.StartDeviceSignIn(context.Background())
	if err != nil || pending.UserCode != "ABCD-1234" {
		t.Fatalf("StartDeviceSignIn got (%+v, %v)", pending, err)
	}
	deadline := time.Now().Add(4 * time.Second)
	var st Status
	for time.Now().Before(deadline) {
		st = mgr.GetStatus()
		if st.SignedIn && st.VaultUnlocked {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !st.SignedIn || !st.VaultUnlocked {
		t.Fatalf("device flow did not sign in + unlock in time: %+v", st)
	}

	if _, err := mgr.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Recovery key login
	st, err = mgr.LoginWithRecoveryKey(context.Background(), "tester@example.com", recoveryKeyText)
	if err != nil {
		t.Fatalf("LoginWithRecoveryKey: %v", err)
	}
	if !st.SignedIn || !st.VaultUnlocked {
		t.Fatalf("expected signed in & unlocked after recovery login, got %+v", st)
	}
}
