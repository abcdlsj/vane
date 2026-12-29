package idclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIError represents a structured error response from the ID server.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("http %d", e.Status)
}

// ConflictError is returned on HTTP 409 revision_conflict during PUT /config.
type ConflictError struct {
	Revision int
	Latest   *Snapshot
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("revision conflict (remote revision %d)", e.Revision)
}

// Client is a stateless HTTP client for the Songjian ID v1 protocol.
type Client struct {
	httpClient *http.Client
	userAgent  string
}

func NewClient(userAgent string) *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 20 * time.Second},
		userAgent:  userAgent,
	}
}

type OAuthTokenResponse struct {
	AccessToken          string          `json:"accessToken"`
	AccessTokenExpiresAt int64           `json:"accessTokenExpiresAt"`
	RefreshToken         string          `json:"refreshToken"`
	User                 UserInfo        `json:"user"`
	Session              SessionInfo     `json:"session"`
	SealedVaultKey       *SealedVaultKey `json:"sealedVaultKey"`
}

type DeviceStartRequest struct {
	AppID      string `json:"appId"`
	DeviceID   string `json:"deviceId,omitempty"`
	DeviceName string `json:"deviceName"`
	Platform   string `json:"platform,omitempty"`
	AppVersion string `json:"appVersion,omitempty"`
	ECDHPub    string `json:"ecdhPub"`
}

type DeviceStartResponse struct {
	DeviceCode      string `json:"deviceCode"`
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	QRSvg           string `json:"qrSvg"`
	ExpiresAt       int64  `json:"expiresAt"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

type DevicePollResult struct {
	Status               string          `json:"status"` // pending | approved | denied | expired
	ExpiresAt            int64           `json:"expiresAt,omitempty"`
	AccessToken          string          `json:"accessToken,omitempty"`
	AccessTokenExpiresAt int64           `json:"accessTokenExpiresAt,omitempty"`
	RefreshToken         string          `json:"refreshToken,omitempty"`
	User                 *UserInfo       `json:"user,omitempty"`
	Session              *SessionInfo    `json:"session,omitempty"`
	SealedVaultKey       *SealedVaultKey `json:"sealedVaultKey,omitempty"`
}

type RecoveryLoginRequest struct {
	Email        string `json:"email"`
	AuthVerifier string `json:"authVerifier"`
	AppID        string `json:"appId"`
	DeviceID     string `json:"deviceId,omitempty"`
	DeviceName   string `json:"deviceName,omitempty"`
	Platform     string `json:"platform,omitempty"`
	AppVersion   string `json:"appVersion,omitempty"`
}

type RecoveryLoginResponse struct {
	OK                   bool           `json:"ok"`
	AccessToken          string         `json:"accessToken"`
	AccessTokenExpiresAt int64          `json:"accessTokenExpiresAt"`
	RefreshToken         string         `json:"refreshToken"`
	User                 UserInfo       `json:"user"`
	Session              SessionInfo    `json:"session"`
	VaultWraps           []VaultKeyWrap `json:"vaultWraps"`
}

type RefreshResponse struct {
	AccessToken          string      `json:"accessToken"`
	AccessTokenExpiresAt int64       `json:"accessTokenExpiresAt"`
	RefreshToken         string      `json:"refreshToken"`
	User                 UserInfo    `json:"user"`
	Session              SessionInfo `json:"session"`
}

type MeResponse struct {
	User             UserInfo       `json:"user"`
	CurrentSessionID string         `json:"currentSessionId"`
	CurrentAppID     string         `json:"currentAppId"`
	Sessions         []SessionInfo  `json:"sessions"`
	VaultWraps       []VaultKeyWrap `json:"vaultWraps"`
}

type VaultWrapsResponse struct {
	PRFSalt string         `json:"prfSalt"`
	Wraps   []VaultKeyWrap `json:"wraps"`
}

type PutConfigRequest struct {
	BaseRevision int            `json:"baseRevision"`
	Ciphertext   string         `json:"ciphertext"`
	IV           string         `json:"iv"`
	ContentHash  string         `json:"contentHash"`
	Summary      map[string]any `json:"summary,omitempty"`
	DeviceName   string         `json:"deviceName,omitempty"`
}

// AuthorizeURL builds the interactive Passkey/ID authorization URL for browser sign-in.
func (c *Client) AuthorizeURL(serverURL, appID, deviceID, deviceName, platform, appVersion, redirectURI, codeChallenge, state, ecdhPub string) string {
	q := url.Values{}
	q.Set("app_id", appID)
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	if deviceName != "" {
		q.Set("device_name", deviceName)
	}
	if platform != "" {
		q.Set("platform", platform)
	}
	if appVersion != "" {
		q.Set("app_version", appVersion)
	}
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", codeChallenge)
	q.Set("state", state)
	if ecdhPub != "" {
		q.Set("ecdh_pub", ecdhPub)
	}
	return strings.TrimRight(serverURL, "/") + "/authorize?" + q.Encode()
}

func (c *Client) Health(ctx context.Context, serverURL string) error {
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.doJSON(ctx, http.MethodGet, serverURL+"/health", "", nil, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("unexpected health response from server")
	}
	return nil
}

func (c *Client) ExchangeOAuthCode(ctx context.Context, serverURL, code, codeVerifier, redirectURI string) (*OAuthTokenResponse, error) {
	req := map[string]string{
		"code":         code,
		"codeVerifier": codeVerifier,
		"redirectUri":  redirectURI,
	}
	var out OAuthTokenResponse
	if err := c.doJSON(ctx, http.MethodPost, serverURL+"/v1/oauth/token", "", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) StartDeviceFlow(ctx context.Context, serverURL string, req DeviceStartRequest) (*DeviceStartResponse, error) {
	var out DeviceStartResponse
	if err := c.doJSON(ctx, http.MethodPost, serverURL+"/v1/device/start", "", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PollDeviceFlow(ctx context.Context, serverURL, deviceCode string) (*DevicePollResult, error) {
	bodyBytes, err := json.Marshal(map[string]string{"deviceCode": deviceCode})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/v1/device/poll", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusGone {
		var out DevicePollResult
		if err := json.Unmarshal(raw, &out); err == nil && out.Status != "" {
			return &out, nil
		}
	}
	return nil, parseAPIError(resp.StatusCode, raw)
}

func (c *Client) RecoveryLogin(ctx context.Context, serverURL string, req RecoveryLoginRequest) (*RecoveryLoginResponse, error) {
	var out RecoveryLoginResponse
	if err := c.doJSON(ctx, http.MethodPost, serverURL+"/v1/auth/recovery/login", "", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RefreshToken(ctx context.Context, serverURL, refreshToken string) (*RefreshResponse, error) {
	var out RefreshResponse
	if err := c.doJSON(ctx, http.MethodPost, serverURL+"/v1/auth/token/refresh", "", map[string]string{
		"refreshToken": refreshToken,
	}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Logout(ctx context.Context, serverURL, accessToken string) error {
	return c.doJSON(ctx, http.MethodPost, serverURL+"/v1/auth/logout", accessToken, nil, nil)
}

func (c *Client) GetMe(ctx context.Context, serverURL, accessToken string) (*MeResponse, error) {
	var out MeResponse
	if err := c.doJSON(ctx, http.MethodGet, serverURL+"/v1/auth/me", accessToken, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RevokeSession(ctx context.Context, serverURL, accessToken, sessionID string) error {
	return c.doJSON(ctx, http.MethodDelete, serverURL+"/v1/sessions/"+url.PathEscape(sessionID), accessToken, nil, nil)
}

func (c *Client) GetVaultWraps(ctx context.Context, serverURL, accessToken string) (*VaultWrapsResponse, error) {
	var out VaultWrapsResponse
	if err := c.doJSON(ctx, http.MethodGet, serverURL+"/v1/vault/wraps", accessToken, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetConfig(ctx context.Context, serverURL, accessToken, appID, namespace string, sinceRevision int) (*RemoteConfigResponse, error) {
	endpoint := serverURL + "/v1/apps/" + url.PathEscape(appID) + "/config/" + url.PathEscape(namespace)
	if sinceRevision > 0 {
		endpoint += "?sinceRevision=" + strconv.Itoa(sinceRevision)
	}
	var out RemoteConfigResponse
	if err := c.doJSON(ctx, http.MethodGet, endpoint, accessToken, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PutConfig(ctx context.Context, serverURL, accessToken, appID, namespace string, body PutConfigRequest) (*PutConfigResponse, error) {
	endpoint := serverURL + "/v1/apps/" + url.PathEscape(appID) + "/config/" + url.PathEscape(namespace)
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusConflict {
		var conflict struct {
			Error    string    `json:"error"`
			Revision int       `json:"revision"`
			Latest   *Snapshot `json:"latest"`
		}
		if err := json.Unmarshal(rawResp, &conflict); err == nil {
			return nil, &ConflictError{Revision: conflict.Revision, Latest: conflict.Latest}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, rawResp)
	}
	var out PutConfigResponse
	if err := json.Unmarshal(rawResp, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) doJSON(ctx context.Context, method, endpoint, accessToken string, payload, dst any) error {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, rawResp)
	}
	if dst != nil && len(bytes.TrimSpace(rawResp)) > 0 {
		if err := json.Unmarshal(rawResp, dst); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func parseAPIError(status int, raw []byte) error {
	var parsed struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil && (parsed.Error != "" || parsed.Message != "") {
		return &APIError{Status: status, Code: parsed.Error, Message: parsed.Message}
	}
	return &APIError{Status: status, Message: strings.TrimSpace(string(raw))}
}

// IsUnauthorized reports whether err is a 401 API error.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}
