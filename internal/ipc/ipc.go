package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultEndpoint returns the default local IPC address for the current OS.
// Unix domain sockets are used on macOS/Linux; loopback TCP on Windows.
func DefaultEndpoint() string {
	if env := strings.TrimSpace(os.Getenv("VANE_SOCKET")); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		return "tcp://127.0.0.1:19190"
	}
	// If a privileged system LaunchDaemon is running, attach to it automatically.
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		const systemSock = "/var/run/vane/vaned.sock"
		if _, err := os.Stat(systemSock); err == nil {
			return "unix://" + systemSock
		}
	}
	if dir, err := os.UserCacheDir(); err == nil {
		return "unix://" + filepath.Join(dir, "vane", "vaned.sock")
	}
	return "unix:///tmp/vaned.sock"
}

// Listen creates a net.Listener for either unix://<path> or tcp://<addr>.
func Listen(endpoint string) (net.Listener, error) {
	if strings.HasPrefix(endpoint, "tcp://") {
		addr := strings.TrimPrefix(endpoint, "tcp://")
		return net.Listen("tcp", addr)
	}
	sockPath := strings.TrimPrefix(endpoint, "unix://")
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o755); err != nil {
		return nil, err
	}
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}
	mode := os.FileMode(0o600)
	if os.Geteuid() == 0 {
		mode = 0o666
	}
	_ = os.Chmod(sockPath, mode)
	return ln, nil
}

// ClientHeader carries the caller identity (e.g. desktop-main, desktop-popover, cli)
// across HTTP-over-IPC requests so vaned can record mutation provenance in events.
const ClientHeader = "X-Vane-Client"

type clientCtxKey struct{}

// WithClient attaches a caller identity tag to ctx for outgoing IPC requests
// or incoming daemon handlers.
func WithClient(ctx context.Context, name string) context.Context {
	name = SanitizeClientName(name)
	if name == "" {
		return ctx
	}
	return context.WithValue(ctx, clientCtxKey{}, name)
}

// ClientFromContext returns the caller identity attached to ctx, if any.
func ClientFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(clientCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// SanitizeClientName normalizes a client header into a compact, single-line tag.
func SanitizeClientName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// Client speaks HTTP/JSON over Unix domain socket or loopback TCP to vaned.
type Client struct {
	endpoint   string
	baseURL    string
	clientName string
	http       *http.Client
}

func NewClient(endpoint string) *Client {
	if endpoint == "" {
		endpoint = DefaultEndpoint()
	}
	if strings.HasPrefix(endpoint, "tcp://") {
		addr := strings.TrimPrefix(endpoint, "tcp://")
		return &Client{
			endpoint: endpoint,
			baseURL:  "http://" + addr,
			http:     &http.Client{Timeout: 15 * time.Second},
		}
	}
	sockPath := strings.TrimPrefix(endpoint, "unix://")
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		},
	}
	return &Client{
		endpoint: endpoint,
		baseURL:  "http://vane.local",
		http:     &http.Client{Transport: tr, Timeout: 15 * time.Second},
	}
}

func (c *Client) Endpoint() string { return c.endpoint }

// SetClientName configures the default X-Vane-Client header sent by this client.
func (c *Client) SetClientName(name string) *Client {
	c.clientName = SanitizeClientName(name)
	return c
}

func (c *Client) Get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *Client) Post(ctx context.Context, path string, body any, out any) error {
	return c.send(ctx, http.MethodPost, path, body, out)
}

func (c *Client) Put(ctx context.Context, path string, body any, out any) error {
	return c.send(ctx, http.MethodPut, path, body, out)
}

func (c *Client) send(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	if req.Header.Get(ClientHeader) == "" {
		caller := ClientFromContext(req.Context())
		if caller == "" {
			caller = c.clientName
		}
		if caller != "" {
			req.Header.Set(ClientHeader, caller)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("connect to vaned (%s): %w", c.endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var errObj struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errObj) == nil && errObj.Error != "" {
			return fmt.Errorf("%s", errObj.Error)
		}
		return fmt.Errorf("daemon returned %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
