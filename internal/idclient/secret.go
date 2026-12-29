package idclient

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
)

// ErrSecretNotFound indicates the requested credential is not present.
var ErrSecretNotFound = errors.New("secret not found")

// SecretBackend abstracts OS keyring / isolated test storage for account tokens & MVK.
type SecretBackend interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// MemorySecretStore provides an in-memory SecretBackend for deterministic tests.
type MemorySecretStore struct {
	mu   sync.RWMutex
	data map[string]string
}

func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{data: make(map[string]string)}
}

func (m *MemorySecretStore) Get(key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.data[key]
	if !ok {
		return "", ErrSecretNotFound
	}
	return v, nil
}

func (m *MemorySecretStore) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

func (m *MemorySecretStore) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

// HybridSecretStore uses go-keyring when allowed and available, and falls back
// to a 0600 file inside dataDir when NO_KEYCHAIN=1 or no OS keychain exists.
type HybridSecretStore struct {
	service       string
	fallbackPath  string
	noKeychainEnv string
	mu            sync.Mutex
	keychainProbe func() bool
}

func NewHybridSecretStore(service, dataDir, noKeychainEnv string) *HybridSecretStore {
	return &HybridSecretStore{
		service:       service,
		fallbackPath:  filepath.Join(dataDir, ".id-secrets.json"),
		noKeychainEnv: noKeychainEnv,
		keychainProbe: OSKeychainAvailable,
	}
}

func (s *HybridSecretStore) useKeychain() bool {
	if s.service == "" {
		return false
	}
	if s.noKeychainEnv != "" && isTruthyEnv(os.Getenv(s.noKeychainEnv)) {
		return false
	}
	if isTruthyEnv(os.Getenv("ACCOUNT_NO_KEYCHAIN")) {
		return false
	}
	if s.keychainProbe != nil && !s.keychainProbe() {
		return false
	}
	return true
}

func (s *HybridSecretStore) Get(key string) (string, error) {
	if s.useKeychain() {
		val, err := keyring.Get(s.service, key)
		if err == nil {
			return val, nil
		}
		if !errors.Is(err, keyring.ErrNotFound) {
			// Fall back cleanly if keyring daemon/session is unavailable.
			if fb, fbErr := s.getFallback(key); fbErr == nil {
				return fb, nil
			}
			return "", err
		}
		// Check fallback too in case the secret was stored before keychain availability changed.
		if fb, fbErr := s.getFallback(key); fbErr == nil {
			return fb, nil
		}
		return "", ErrSecretNotFound
	}
	return s.getFallback(key)
}

func (s *HybridSecretStore) Set(key, value string) error {
	if s.useKeychain() {
		if err := keyring.Set(s.service, key, value); err == nil {
			return nil
		}
	}
	return s.setFallback(key, value)
}

func (s *HybridSecretStore) Delete(key string) error {
	if s.useKeychain() {
		err := keyring.Delete(s.service, key)
		if err != nil && !errors.Is(err, keyring.ErrNotFound) && !strings.Contains(strings.ToLower(err.Error()), "not found") {
			_ = s.deleteFallback(key)
			return err
		}
	}
	return s.deleteFallback(key)
}

func (s *HybridSecretStore) readFallbackLocked() (map[string]string, error) {
	data, err := os.ReadFile(s.fallbackPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	var out map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, nil
}

func (s *HybridSecretStore) writeFallbackLocked(m map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(s.fallbackPath), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := s.fallbackPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.fallbackPath)
}

func (s *HybridSecretStore) getFallback(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readFallbackLocked()
	if err != nil {
		return "", err
	}
	v, ok := m[key]
	if !ok {
		return "", ErrSecretNotFound
	}
	return v, nil
}

func (s *HybridSecretStore) setFallback(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readFallbackLocked()
	if err != nil {
		m = map[string]string{}
	}
	m[key] = value
	return s.writeFallbackLocked(m)
}

func (s *HybridSecretStore) deleteFallback(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readFallbackLocked()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if _, ok := m[key]; !ok {
		return nil
	}
	delete(m, key)
	if len(m) == 0 {
		if err := os.Remove(s.fallbackPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return s.writeFallbackLocked(m)
}
