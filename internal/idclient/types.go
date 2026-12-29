package idclient

import "context"

// DefaultNamespace is the primary E2EE config KV namespace used across apps.
const DefaultNamespace = "default"

// UserInfo represents the authenticated user profile returned by the ID server.
type UserInfo struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Plan        string `json:"plan,omitempty"`
	IsOwner     bool   `json:"isOwner,omitempty"`
}

// SessionInfo describes one app session returned by auth or /v1/auth/me.
type SessionInfo struct {
	ID         string `json:"id"`
	AppID      string `json:"appId"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	Platform   string `json:"platform"`
	AppVersion string `json:"appVersion,omitempty"`
	CreatedAt  int64  `json:"createdAt,omitempty"`
	LastSeenAt int64  `json:"lastSeenAt"`
	IsCurrent  bool   `json:"isCurrent,omitempty"`
}

// PendingDeviceFlow is exposed to UI when a device-code flow is waiting for approval.
type PendingDeviceFlow struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	QRSvg           string `json:"qrSvg,omitempty"`
	ExpiresAt       int64  `json:"expiresAt"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

// SealedVaultKey is an ephemeral P-256 ECDH + AES-256-GCM envelope carrying the MVK.
type SealedVaultKey struct {
	V   int    `json:"v"`
	Epk string `json:"epk"`
	IV  string `json:"iv"`
	Ct  string `json:"ct"`
}

// VaultKeyWrap is one stored MVK wrap entry returned by /v1/vault/wraps or recovery login.
type VaultKeyWrap struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	RefID      string         `json:"refId"`
	WrappedMVK string         `json:"wrappedMvk"`
	KDFParams  map[string]any `json:"kdfParams,omitempty"`
	UpdatedAt  int64          `json:"updatedAt,omitempty"`
}

// Snapshot is an encrypted L1 app config blob returned by GET /v1/apps/:app/config/:ns.
type Snapshot struct {
	AppID           string         `json:"appId"`
	Namespace       string         `json:"namespace"`
	Revision        int            `json:"revision"`
	Ciphertext      string         `json:"ciphertext"`
	IV              string         `json:"iv"`
	ContentHash     string         `json:"contentHash"`
	Summary         map[string]any `json:"summary,omitempty"`
	SizeBytes       int            `json:"sizeBytes,omitempty"`
	UpdatedAt       int64          `json:"updatedAt"`
	UpdatedByDevice string         `json:"updatedByDevice,omitempty"`
}

// RemoteConfigResponse is the response of GET /v1/apps/:app/config/:ns.
type RemoteConfigResponse struct {
	Revision  int       `json:"revision"`
	Unchanged bool      `json:"unchanged"`
	UpdatedAt int64     `json:"updatedAt,omitempty"`
	Snapshot  *Snapshot `json:"snapshot,omitempty"`
}

// PutConfigResponse is the response of PUT /v1/apps/:app/config/:ns.
type PutConfigResponse struct {
	OK        bool  `json:"ok"`
	Revision  int   `json:"revision"`
	Unchanged bool  `json:"unchanged"`
	UpdatedAt int64 `json:"updatedAt"`
}

// ConfigHistoryEntry is one historical revision from /v1/apps/:app/config/:ns/history.
type ConfigHistoryEntry struct {
	Revision        int            `json:"revision"`
	SizeBytes       int            `json:"sizeBytes"`
	Summary         map[string]any `json:"summary,omitempty"`
	UpdatedAt       int64          `json:"updatedAt"`
	UpdatedByDevice string         `json:"updatedByDevice,omitempty"`
}

// AccountMeta is persisted as non-secret JSON in DataDir/account.json.
type AccountMeta struct {
	Configured      bool         `json:"configured"`
	ServerURL       string       `json:"serverUrl,omitempty"`
	DeviceID        string       `json:"deviceId,omitempty"`
	User            *UserInfo    `json:"user,omitempty"`
	Session         *SessionInfo `json:"session,omitempty"`
	LastSyncedAt    int64        `json:"lastSyncedAt,omitempty"`
	LastRevision    int          `json:"lastRevision,omitempty"`
	LastContentHash string       `json:"lastContentHash,omitempty"`
	SyncPaused      bool         `json:"syncPaused,omitempty"`
	IncludeSecrets  bool         `json:"includeSecrets,omitempty"`
	LastError       string       `json:"lastError,omitempty"`
}

// Status is the complete snapshot rendered by app Account settings panels.
type Status struct {
	Configured     bool               `json:"configured"`
	ServerURL      string             `json:"serverUrl"`
	SignedIn       bool               `json:"signedIn"`
	VaultUnlocked  bool               `json:"vaultUnlocked"`
	Syncing        bool               `json:"syncing"`
	SyncPaused     bool               `json:"syncPaused"`
	IncludeSecrets bool               `json:"includeSecrets"`
	DeviceID       string             `json:"deviceId"`
	DeviceName     string             `json:"deviceName"`
	User           *UserInfo          `json:"user,omitempty"`
	Session        *SessionInfo       `json:"session,omitempty"`
	Sessions       []SessionInfo      `json:"sessions,omitempty"`
	LastSyncedAt   int64              `json:"lastSyncedAt,omitempty"`
	LastRevision   int                `json:"lastRevision,omitempty"`
	LastError      string             `json:"lastError,omitempty"`
	AuthError      string             `json:"authError,omitempty"`
	PendingDevice  *PendingDeviceFlow `json:"pendingDevice,omitempty"`
}

// Config configures a Manager instance for a specific app.
type Config struct {
	AppID           string
	AppName         string
	AppVersion      string
	Namespace       string
	Platform        string
	DeviceName      string
	DataDir         string
	KeychainService string
	NoKeychainEnv   string
	BuildServerURL  string
	UserAgent       string
	OnStatus        func(Status)
}

// SyncAdapter bridges app-specific config & preferences into the encrypted KV envelope.
type SyncAdapter interface {
	BuildPayload(ctx context.Context, includeSecrets bool) (payload map[string]any, summary map[string]any, err error)
	ApplyPayload(ctx context.Context, remote map[string]any, includeSecrets bool) error
	MergePayload(ctx context.Context, local, remote map[string]any, includeSecrets bool) (merged map[string]any, summary map[string]any, err error)
}
