package idclient

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

const (
	hkdfAppSalt      = "songjian.id.v1"
	hkdfRecoverySalt = "songjian.id.recovery.v1"
	hkdfECDHSalt     = "songjian.id.ecdh.v1"
	hkdfPRFInfo      = "songjian.id.mvk-wrap.v1"
)

var recoveryPrefixRe = regexp.MustCompile(`^(?:SJ|RK|ID)-?`)

// B64uEncode encodes bytes as unpadded base64url (RFC 4648 §5).
func B64uEncode(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// B64uDecode decodes unpadded (or padded) base64url strings.
func B64uDecode(s string) ([]byte, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(s), "=")
	out, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid base64url: %w", err)
	}
	return out, nil
}

// SHA256Hex computes lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// CanonicalJSON marshals Go values deterministically (encoding/json sorts map keys).
func CanonicalJSON(v any) ([]byte, error) {
	return json.Marshal(v)
}

// DeriveAppKey derives the 32-byte per-app symmetric encryption key from the 32-byte MVK.
func DeriveAppKey(mvk []byte, appID string) ([]byte, error) {
	if len(mvk) != 32 {
		return nil, fmt.Errorf("invalid MVK length %d (expected 32)", len(mvk))
	}
	norm := strings.ToLower(strings.TrimSpace(appID))
	if norm == "" {
		return nil, fmt.Errorf("empty appID")
	}
	return hkdf.Key(sha256.New, mvk, []byte(hkdfAppSalt), "songjian.app:"+norm, 32)
}

// ConfigAAD returns the authenticated associated data string for L1 encrypted config blobs.
func ConfigAAD(appID, namespace string, revision int) []byte {
	return []byte("config:v1:" + strings.ToLower(strings.TrimSpace(appID)) + ":" + strings.ToLower(strings.TrimSpace(namespace)) + ":" + strconv.Itoa(revision))
}

func aesGCMEncryptWithIV(key, iv, plaintext, aad []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("invalid AES-256 key length %d", len(key))
	}
	if len(iv) != 12 {
		return nil, fmt.Errorf("invalid GCM IV length %d", len(iv))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, iv, plaintext, aad), nil
}

func aesGCMDecrypt(key, iv, ciphertext, aad []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("invalid AES-256 key length %d", len(key))
	}
	if len(iv) != 12 {
		return nil, fmt.Errorf("invalid GCM IV length %d", len(iv))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, iv, ciphertext, aad)
}

// EncryptConfig encrypts plaintext for (appID, namespace, nextRevision) using AES-256-GCM.
func EncryptConfig(appKey []byte, appID, namespace string, nextRevision int, plaintext []byte) (ivB64u, ctB64u, contentHash string, err error) {
	iv := make([]byte, 12)
	if _, err = io.ReadFull(rand.Reader, iv); err != nil {
		return "", "", "", err
	}
	aad := ConfigAAD(appID, namespace, nextRevision)
	ct, err := aesGCMEncryptWithIV(appKey, iv, plaintext, aad)
	if err != nil {
		return "", "", "", err
	}
	return B64uEncode(iv), B64uEncode(ct), SHA256Hex(plaintext), nil
}

// DecryptConfig decrypts and authenticates an encrypted config snapshot for (appID, namespace, revision).
func DecryptConfig(appKey []byte, appID, namespace string, revision int, ivB64u, ctB64u string) ([]byte, error) {
	iv, err := B64uDecode(ivB64u)
	if err != nil {
		return nil, err
	}
	ct, err := B64uDecode(ctB64u)
	if err != nil {
		return nil, err
	}
	return aesGCMDecrypt(appKey, iv, ct, ConfigAAD(appID, namespace, revision))
}

// ParseRecoveryKey parses a Base32-encoded recovery key (e.g. "SJ-XXXX-...") into 20 raw bytes.
func ParseRecoveryKey(input string) ([]byte, error) {
	upper := strings.ToUpper(strings.TrimSpace(input))
	upper = recoveryPrefixRe.ReplaceAllString(upper, "")
	var cleaned strings.Builder
	for _, r := range upper {
		if (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7') {
			cleaned.WriteRune(r)
		} else if r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			continue
		} else {
			return nil, fmt.Errorf("invalid character %q in recovery key", r)
		}
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(cleaned.String())
	if err != nil {
		return nil, fmt.Errorf("invalid recovery key encoding: %w", err)
	}
	if len(raw) != 20 {
		return nil, fmt.Errorf("invalid recovery key byte length %d (expected 20)", len(raw))
	}
	return raw, nil
}

// DeriveRecoveryKeys derives authVerifier (b64u) and 32-byte wrapKey from 20 raw recovery bytes.
func DeriveRecoveryKeys(secret []byte) (authVerifier string, wrapKey []byte, err error) {
	if len(secret) != 20 {
		return "", nil, fmt.Errorf("invalid recovery secret length %d", len(secret))
	}
	authBytes, err := hkdf.Key(sha256.New, secret, []byte(hkdfRecoverySalt), "songjian.id.recovery.auth.v1", 32)
	if err != nil {
		return "", nil, err
	}
	wrapKey, err = hkdf.Key(sha256.New, secret, []byte(hkdfRecoverySalt), "songjian.id.recovery.wrap.v1", 32)
	if err != nil {
		return "", nil, err
	}
	return B64uEncode(authBytes), wrapKey, nil
}

// DerivePRFWrapKey derives a 32-byte MVK wrap key from WebAuthn PRF output and user prfSalt.
func DerivePRFWrapKey(prfOutput, prfSalt []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, prfOutput, prfSalt, hkdfPRFInfo, 32)
}

// UnwrapMVKWithKey unwraps a "v1:<iv_b64u>:<ct_b64u>" vault key wrap using AES-256-GCM.
func UnwrapMVKWithKey(wrapKey []byte, wrappedMVK, aad string) ([]byte, error) {
	parts := strings.Split(strings.TrimSpace(wrappedMVK), ":")
	if len(parts) != 3 || parts[0] != "v1" {
		return nil, fmt.Errorf("unsupported wrapped MVK format")
	}
	iv, err := B64uDecode(parts[1])
	if err != nil {
		return nil, fmt.Errorf("invalid wrap IV: %w", err)
	}
	ct, err := B64uDecode(parts[2])
	if err != nil {
		return nil, fmt.Errorf("invalid wrap ciphertext: %w", err)
	}
	mvk, err := aesGCMDecrypt(wrapKey, iv, ct, []byte(aad))
	if err != nil {
		return nil, err
	}
	if len(mvk) != 32 {
		return nil, fmt.Errorf("unwrapped MVK has unexpected length %d", len(mvk))
	}
	return mvk, nil
}

// WrapMVKWithKey wraps a 32-byte MVK as "v1:<iv_b64u>:<ct_b64u>" using AES-256-GCM.
func WrapMVKWithKey(wrapKey, mvk []byte, aad string) (string, error) {
	if len(mvk) != 32 {
		return "", fmt.Errorf("invalid MVK length %d", len(mvk))
	}
	iv := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	ct, err := aesGCMEncryptWithIV(wrapKey, iv, mvk, []byte(aad))
	if err != nil {
		return "", err
	}
	return "v1:" + B64uEncode(iv) + ":" + B64uEncode(ct), nil
}

// GenerateECDHKeyPair generates an ephemeral P-256 keypair and its uncompressed 65-byte raw b64u pubkey.
func GenerateECDHKeyPair() (*ecdh.PrivateKey, string, error) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	return priv, B64uEncode(priv.PublicKey().Bytes()), nil
}

// DeriveECDHWrapKey derives the 32-byte AES-GCM key from an ECDH shared secret and handoff context.
func DeriveECDHWrapKey(sharedSecret []byte, context string) ([]byte, error) {
	return hkdf.Key(sha256.New, sharedSecret, []byte(hkdfECDHSalt), "songjian.id.handoff.v1:"+context, 32)
}

// UnsealMVK unseals an ECDH P-256 handoff envelope back into the 32-byte MVK.
func UnsealMVK(priv *ecdh.PrivateKey, sealed *SealedVaultKey, context string) ([]byte, error) {
	if sealed == nil || sealed.V != 1 {
		return nil, fmt.Errorf("missing or unsupported sealed vault key")
	}
	peerBytes, err := B64uDecode(sealed.Epk)
	if err != nil {
		return nil, fmt.Errorf("invalid peer epk: %w", err)
	}
	peerPub, err := ecdh.P256().NewPublicKey(peerBytes)
	if err != nil {
		return nil, fmt.Errorf("invalid P-256 public key: %w", err)
	}
	shared, err := priv.ECDH(peerPub)
	if err != nil {
		return nil, fmt.Errorf("ecdh failed: %w", err)
	}
	wrapKey, err := DeriveECDHWrapKey(shared, context)
	if err != nil {
		return nil, err
	}
	iv, err := B64uDecode(sealed.IV)
	if err != nil {
		return nil, fmt.Errorf("invalid sealed IV: %w", err)
	}
	ct, err := B64uDecode(sealed.Ct)
	if err != nil {
		return nil, fmt.Errorf("invalid sealed ct: %w", err)
	}
	mvk, err := aesGCMDecrypt(wrapKey, iv, ct, []byte("handoff:v1:"+context))
	if err != nil {
		return nil, err
	}
	if len(mvk) != 32 {
		return nil, fmt.Errorf("unsealed MVK has unexpected length %d", len(mvk))
	}
	return mvk, nil
}

// SealMVKForPeer encrypts the 32-byte MVK to a peer's raw P-256 public key for tests/handoffs.
func SealMVKForPeer(mvk []byte, peerPubB64u, context string) (*SealedVaultKey, error) {
	if len(mvk) != 32 {
		return nil, fmt.Errorf("invalid MVK length %d", len(mvk))
	}
	peerBytes, err := B64uDecode(peerPubB64u)
	if err != nil {
		return nil, err
	}
	peerPub, err := ecdh.P256().NewPublicKey(peerBytes)
	if err != nil {
		return nil, err
	}
	ephemPriv, ephemPubB64u, err := GenerateECDHKeyPair()
	if err != nil {
		return nil, err
	}
	shared, err := ephemPriv.ECDH(peerPub)
	if err != nil {
		return nil, err
	}
	wrapKey, err := DeriveECDHWrapKey(shared, context)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return nil, err
	}
	ct, err := aesGCMEncryptWithIV(wrapKey, iv, mvk, []byte("handoff:v1:"+context))
	if err != nil {
		return nil, err
	}
	return &SealedVaultKey{
		V:   1,
		Epk: ephemPubB64u,
		IV:  B64uEncode(iv),
		Ct:  B64uEncode(ct),
	}, nil
}

// GeneratePKCE generates an S256 PKCE code_verifier and code_challenge pair.
func GeneratePKCE() (verifier, challenge string, err error) {
	raw := make([]byte, 32)
	if _, err = io.ReadFull(rand.Reader, raw); err != nil {
		return "", "", err
	}
	verifier = B64uEncode(raw)
	return verifier, PKCEChallenge(verifier), nil
}

// PKCEChallenge returns the RFC 7636 S256 challenge for a verifier.
func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return B64uEncode(sum[:])
}

// NormalizeUserCode uppercases and strips non-alphanumeric characters from a device user code.
func NormalizeUserCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
