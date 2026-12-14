package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	handoffFileName = "handoff.json"
	handoffMaxAge   = 60 * time.Second
)

// HandoffEngine is implemented by engines that can detach a running data-plane
// process across a daemon in-place exec so active network connections
// experience zero interruption.
type HandoffEngine interface {
	DetachForHandoff() error
	BinPath() string
}

type handoffState struct {
	PID          int    `json:"pid"`
	BinPath      string `json:"bin_path"`
	BinSHA256    string `json:"bin_sha256"`
	ConfigSHA256 string `json:"config_sha256"`
	ClashAddr    string `json:"clash_addr"`
	TUNEnabled   bool   `json:"tun_enabled"`
	CreatedAt    int64  `json:"created_at"`
}

// FileSHA256 returns the lowercase hex SHA-256 digest of the file at path.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func bytesSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func writeHandoffState(workDir string, st handoffState) error {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(workDir, handoffFileName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func consumeHandoffState(workDir string) *handoffState {
	p := filepath.Join(workDir, handoffFileName)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	_ = os.Remove(p)
	var st handoffState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil
	}
	if st.PID <= 1 {
		return nil
	}
	if st.CreatedAt > 0 && time.Since(time.Unix(st.CreatedAt, 0)) > handoffMaxAge {
		return nil
	}
	return &st
}
