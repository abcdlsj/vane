package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/idclient"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
)

type mockDesktopIDServer struct {
	srv         *httptest.Server
	mu          sync.Mutex
	mvk         []byte
	authVerify  string
	recWrap     string
	accessToken string
	refreshTok  string
	rev         int
	kv          *idclient.PutConfigRequest
}

func newMockDesktopIDServer(t *testing.T, recoveryKey string) *mockDesktopIDServer {
	t.Helper()
	rawRec, err := idclient.ParseRecoveryKey(recoveryKey)
	if err != nil {
		t.Fatalf("ParseRecoveryKey: %v", err)
	}
	authVerify, wrapKey, err := idclient.DeriveRecoveryKeys(rawRec)
	if err != nil {
		t.Fatalf("DeriveRecoveryKeys: %v", err)
	}
	mvk := make([]byte, 32)
	if _, err := rand.Read(mvk); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	recWrap, err := idclient.WrapMVKWithKey(wrapKey, mvk, "mvk-wrap:v1:recovery")
	if err != nil {
		t.Fatalf("WrapMVKWithKey: %v", err)
	}

	m := &mockDesktopIDServer{
		mvk:         mvk,
		authVerify:  authVerify,
		recWrap:     recWrap,
		accessToken: "vane-access-tok",
		refreshTok:  "vane-refresh-tok",
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		writeAccountJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/v1/auth/recovery/login", func(w http.ResponseWriter, r *http.Request) {
		var req idclient.RecoveryLoginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AuthVerifier != m.authVerify {
			writeAccountErr(w, http.StatusUnauthorized, "invalid recovery credentials")
			return
		}
		writeAccountJSON(w, http.StatusOK, idclient.RecoveryLoginResponse{
			AccessToken:          m.accessToken,
			AccessTokenExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
			RefreshToken:         m.refreshTok,
			User:                 idclient.UserInfo{ID: "usr_1", Email: req.Email, DisplayName: "Scout"},
			Session:              idclient.SessionInfo{ID: "ses_1", AppID: "vane", DeviceID: req.DeviceID, Platform: "darwin", IsCurrent: true},
			VaultWraps:           []idclient.VaultKeyWrap{{ID: "wrap_1", Kind: "recovery_key", WrappedMVK: m.recWrap}},
		})
	})
	mux.HandleFunc("/v1/auth/logout", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/v1/apps/vane/config/default", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+m.accessToken {
			writeAccountErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		switch r.Method {
		case http.MethodGet:
			if m.kv == nil {
				writeAccountJSON(w, http.StatusOK, idclient.RemoteConfigResponse{Revision: 0})
				return
			}
			writeAccountJSON(w, http.StatusOK, idclient.RemoteConfigResponse{
				Revision:  m.rev,
				UpdatedAt: time.Now().UnixMilli(),
				Snapshot: &idclient.Snapshot{
					AppID:       "vane",
					Namespace:   "default",
					Revision:    m.rev,
					IV:          m.kv.IV,
					Ciphertext:  m.kv.Ciphertext,
					ContentHash: m.kv.ContentHash,
					UpdatedAt:   time.Now().UnixMilli(),
				},
			})
		case http.MethodPut:
			var req idclient.PutConfigRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeAccountErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if req.BaseRevision != m.rev {
				writeAccountJSON(w, http.StatusConflict, map[string]any{
					"error":    "conflict",
					"revision": m.rev,
				})
				return
			}
			m.rev++
			m.kv = &req
			writeAccountJSON(w, http.StatusOK, idclient.PutConfigResponse{
				OK:        true,
				Revision:  m.rev,
				UpdatedAt: time.Now().UnixMilli(),
			})
		}
	})

	m.srv = httptest.NewServer(mux)
	t.Cleanup(m.srv.Close)
	return m
}

func doAccountJSONReq(t *testing.T, h http.HandlerFunc, method, path string, body any, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode %s body: %v", path, err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if out != nil && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("decode %s response (%d %s): %v", path, rec.Code, rec.Body.String(), err)
		}
	}
	return rec.Code
}

func TestDesktopAccountServiceRoundtripAndScheme2(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("VANE_NO_KEYCHAIN", "1")

	daemonDir := filepath.Join(t.TempDir(), "daemon")
	accountDir := filepath.Join(t.TempDir(), "account")

	d, err := daemon.New(daemon.Options{
		Version:  "0.1.4-test",
		DataDir:  daemonDir,
		Isolated: true,
		Demo:     true,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	if err := d.Start(context.Background()); err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer func() { _ = d.Stop() }()

	svc, err := newAccountService(accountServiceConfig{
		DataDir:    accountDir,
		AppVersion: "0.1.4-test",
		GetBackend: func() (*daemon.Daemon, *ipc.Client, http.Handler, bool) {
			return d, nil, nil, false
		},
	})
	if err != nil {
		t.Fatalf("newAccountService: %v", err)
	}
	defer svc.Close()

	// Scheme 2: pure-local unconfigured state creates no account metadata on disk.
	var st accountStatusResponse
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodGet, "/api/account/status", nil, &st); code != http.StatusOK {
		t.Fatalf("GET /api/account/status = %d", code)
	}
	if st.Configured || st.SignedIn {
		t.Fatalf("expected unconfigured Scheme 2 default, got %+v", st)
	}
	if _, err := os.Stat(filepath.Join(accountDir, "account.json")); !os.IsNotExist(err) {
		t.Fatalf("expected zero disk files before connect, err=%v", err)
	}

	rawRec := make([]byte, 20)
	if _, err := rand.Read(rawRec); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	recoveryKey := "SJ-" + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(rawRec)
	mock := newMockDesktopIDServer(t, recoveryKey)

	// Connect via deep link & recovery sign-in.
	if handled := svc.HandleDeepLink(context.Background(), "vane://account/connect?server="+mock.srv.URL); !handled {
		t.Fatalf("expected HandleDeepLink to handle connect URL")
	}
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/signin/recovery", map[string]string{
		"email":       "scout@example.com",
		"recoveryKey": recoveryKey,
	}, &st); code != http.StatusOK {
		t.Fatalf("POST /api/account/signin/recovery = %d (%+v)", code, st)
	}
	if !st.SignedIn || !st.VaultUnlocked || st.LastRevision != 1 {
		t.Fatalf("expected signedIn & initial sync rev=1, got %+v", st)
	}

	// Verify pause, secrets toggle, manual sync, signout, disconnect.
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/pause", map[string]bool{"paused": true}, &st); code != http.StatusOK || !st.SyncPaused {
		t.Fatalf("pause failed: code=%d st=%+v", code, st)
	}
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/pause", map[string]bool{"paused": false}, &st); code != http.StatusOK || st.SyncPaused {
		t.Fatalf("unpause failed: code=%d st=%+v", code, st)
	}
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/secrets", map[string]bool{"include": true}, &st); code != http.StatusOK || !st.IncludeSecrets {
		t.Fatalf("secrets failed: code=%d st=%+v", code, st)
	}
	_ = d.SavePreferences(model.UIPreferences{Theme: "dark", Language: "zh", MenuBar: "speed"})
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/sync", nil, &st); code != http.StatusOK || st.LastRevision != 2 {
		t.Fatalf("manual sync failed: code=%d st=%+v", code, st)
	}
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/signout", nil, &st); code != http.StatusOK || st.SignedIn {
		t.Fatalf("signout failed: code=%d st=%+v", code, st)
	}
	if code := doAccountJSONReq(t, svc.handleHTTP, http.MethodPost, "/api/account/disconnect", nil, &st); code != http.StatusOK || st.Configured {
		t.Fatalf("disconnect failed: code=%d st=%+v", code, st)
	}

	if !isAccountSyncTriggerPath("/api/v1/config/apply", http.MethodPost) || isAccountSyncTriggerPath("/api/v1/status", http.MethodGet) {
		t.Fatalf("unexpected isAccountSyncTriggerPath result")
	}
}
