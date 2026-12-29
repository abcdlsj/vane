package idclient

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// NormalizeServerURL validates and normalizes an ID server base URL.
// Credentials, query strings, fragments, and non-loopback plain HTTP are rejected.
func NormalizeServerURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("server URL must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid server URL: %w", err)
	}
	if u.User != nil {
		return "", fmt.Errorf("server URL must not contain credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("server URL must not contain query or fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("server URL is missing host")
	}
	switch scheme {
	case "https":
	case "http":
		if !isLoopbackHost(host) {
			return "", fmt.Errorf("insecure http:// is only allowed for loopback hosts")
		}
	default:
		return "", fmt.Errorf("unsupported URL scheme %q (expected https)", u.Scheme)
	}
	path := strings.TrimRight(u.Path, "/")
	out := scheme + "://" + u.Host + path
	return out, nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ResolveDefaultServerURL resolves an optional server URL using Scheme 2 rules:
// explicit buildURL first, then (only when CI is unset/falsy) ~/.config/account/url.
// Returns "" when nothing is configured or valid, keeping apps pure-local by default.
func ResolveDefaultServerURL(buildURL, homeDir string, getenv func(string) string) string {
	if norm, err := NormalizeServerURL(buildURL); err == nil {
		return norm
	}
	if getenv != nil && isTruthyEnv(getenv("CI")) {
		return ""
	}
	if homeDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(homeDir, ".config", "account", "url"))
	if err != nil {
		return ""
	}
	norm, err := NormalizeServerURL(string(raw))
	if err != nil {
		return ""
	}
	return norm
}

func isTruthyEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// ParseConnectDeepLink inspects <scheme>://account/connect?server=... or
// <scheme>://connect?server=... deep-links.
func ParseConnectDeepLink(rawURL, expectedScheme string) (serverURL string, isConnect bool, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", false, nil
	}
	if !strings.EqualFold(u.Scheme, expectedScheme) {
		return "", false, nil
	}
	host := strings.ToLower(u.Host)
	path := strings.Trim(strings.ToLower(u.Path), "/")
	isConnectTarget := (host == "account" && path == "connect") || (host == "connect" && path == "")
	if !isConnectTarget {
		return "", false, nil
	}
	rawServer := u.Query().Get("server")
	norm, err := NormalizeServerURL(rawServer)
	if err != nil {
		return "", true, err
	}
	return norm, true, nil
}
