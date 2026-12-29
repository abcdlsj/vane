package idclient

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/crypto-v1.json
var cryptoVectorJSON []byte

type cryptoVectorFile struct {
	Version int `json:"version"`
	Inputs  struct {
		MVK              string `json:"mvk"`
		RecoverySecret   string `json:"recoverySecret"`
		PRFOutput        string `json:"prfOutput"`
		PRFSalt          string `json:"prfSalt"`
		ECDHSharedSecret string `json:"ecdhSharedSecret"`
	} `json:"inputs"`
	AppKeys  map[string]string `json:"appKeys"`
	Recovery struct {
		AuthVerifier string `json:"authVerifier"`
		WrapKey      string `json:"wrapKey"`
		AAD          string `json:"aad"`
		IV           string `json:"iv"`
		Ciphertext   string `json:"ciphertext"`
	} `json:"recovery"`
	PasskeyPRF struct {
		CredentialID string `json:"credentialId"`
		WrapKey      string `json:"wrapKey"`
		AAD          string `json:"aad"`
		IV           string `json:"iv"`
		Ciphertext   string `json:"ciphertext"`
	} `json:"passkeyPrf"`
	ConfigEncryption struct {
		AppID         string `json:"appId"`
		Scope         string `json:"scope"`
		Revision      int    `json:"revision"`
		AAD           string `json:"aad"`
		PlaintextUTF8 string `json:"plaintextUtf8"`
		IV            string `json:"iv"`
		Ciphertext    string `json:"ciphertext"`
	} `json:"configEncryption"`
	ECDH struct {
		Context    string `json:"context"`
		WrapKey    string `json:"wrapKey"`
		AAD        string `json:"aad"`
		IV         string `json:"iv"`
		Ciphertext string `json:"ciphertext"`
	} `json:"ecdhHandoff"`
}

func loadVectors(t *testing.T) cryptoVectorFile {
	t.Helper()
	var v cryptoVectorFile
	if err := json.Unmarshal(cryptoVectorJSON, &v); err != nil {
		t.Fatalf("unmarshal crypto-v1.json: %v", err)
	}
	return v
}

func formatRecoveryKey(raw []byte) string {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	var parts []string
	for i := 0; i < len(enc); i += 4 {
		end := i + 4
		if end > len(enc) {
			end = len(enc)
		}
		parts = append(parts, enc[i:end])
	}
	return "SJ-" + strings.Join(parts, "-")
}

func TestCryptoVectors(t *testing.T) {
	v := loadVectors(t)
	mvk, err := B64uDecode(v.Inputs.MVK)
	if err != nil {
		t.Fatalf("decode MVK: %v", err)
	}

	// 1. App keys via HKDF-SHA256
	for appID, expectedB64u := range v.AppKeys {
		derived, err := DeriveAppKey(mvk, appID)
		if err != nil {
			t.Fatalf("DeriveAppKey(%s): %v", appID, err)
		}
		if got := B64uEncode(derived); got != expectedB64u {
			t.Fatalf("appKey(%s) = %s, want %s", appID, got, expectedB64u)
		}
	}

	// 2. Recovery key derivation & MVK unwrap
	recSecret, err := B64uDecode(v.Inputs.RecoverySecret)
	if err != nil {
		t.Fatalf("decode recoverySecret: %v", err)
	}
	authVerifier, recWrapKey, err := DeriveRecoveryKeys(recSecret)
	if err != nil {
		t.Fatalf("DeriveRecoveryKeys: %v", err)
	}
	if authVerifier != v.Recovery.AuthVerifier {
		t.Fatalf("authVerifier = %s, want %s", authVerifier, v.Recovery.AuthVerifier)
	}
	if got := B64uEncode(recWrapKey); got != v.Recovery.WrapKey {
		t.Fatalf("recovery wrapKey = %s, want %s", got, v.Recovery.WrapKey)
	}
	wrappedRec := "v1:" + v.Recovery.IV + ":" + v.Recovery.Ciphertext
	unwrappedRec, err := UnwrapMVKWithKey(recWrapKey, wrappedRec, v.Recovery.AAD)
	if err != nil {
		t.Fatalf("UnwrapMVKWithKey(recovery): %v", err)
	}
	if B64uEncode(unwrappedRec) != v.Inputs.MVK {
		t.Fatalf("unwrapped recovery MVK mismatch")
	}

	// 3. Passkey PRF wrap key & MVK unwrap
	prfOutput, err := B64uDecode(v.Inputs.PRFOutput)
	if err != nil {
		t.Fatalf("decode prfOutput: %v", err)
	}
	prfSalt, err := B64uDecode(v.Inputs.PRFSalt)
	if err != nil {
		t.Fatalf("decode prfSalt: %v", err)
	}
	prfWrap, err := DerivePRFWrapKey(prfOutput, prfSalt)
	if err != nil {
		t.Fatalf("DerivePRFWrapKey: %v", err)
	}
	if got := B64uEncode(prfWrap); got != v.PasskeyPRF.WrapKey {
		t.Fatalf("prfWrapKey = %s, want %s", got, v.PasskeyPRF.WrapKey)
	}
	wrappedPRF := "v1:" + v.PasskeyPRF.IV + ":" + v.PasskeyPRF.Ciphertext
	unwrappedPRF, err := UnwrapMVKWithKey(prfWrap, wrappedPRF, v.PasskeyPRF.AAD)
	if err != nil {
		t.Fatalf("UnwrapMVKWithKey(prf): %v", err)
	}
	if B64uEncode(unwrappedPRF) != v.Inputs.MVK {
		t.Fatalf("unwrapped PRF MVK mismatch")
	}

	// 4. L1 Config AES-256-GCM decrypt + AAD binding + roundtrip
	ce := v.ConfigEncryption
	if gotAAD := string(ConfigAAD(ce.AppID, ce.Scope, ce.Revision)); gotAAD != ce.AAD {
		t.Fatalf("ConfigAAD = %q, want %q", gotAAD, ce.AAD)
	}
	appKey, err := DeriveAppKey(mvk, ce.AppID)
	if err != nil {
		t.Fatalf("DeriveAppKey(%s): %v", ce.AppID, err)
	}
	pt, err := DecryptConfig(appKey, ce.AppID, ce.Scope, ce.Revision, ce.IV, ce.Ciphertext)
	if err != nil {
		t.Fatalf("DecryptConfig vector: %v", err)
	}
	if string(pt) != ce.PlaintextUTF8 {
		t.Fatalf("plaintext = %q, want %q", string(pt), ce.PlaintextUTF8)
	}
	// Wrong revision (AAD mismatch) must fail authentication.
	if _, err := DecryptConfig(appKey, ce.AppID, ce.Scope, ce.Revision+1, ce.IV, ce.Ciphertext); err == nil {
		t.Fatalf("expected DecryptConfig with wrong revision AAD to fail")
	}
	// Encrypt -> Decrypt + SHA256Hex check
	encIV, encCT, encHash, err := EncryptConfig(appKey, ce.AppID, ce.Scope, 2, pt)
	if err != nil {
		t.Fatalf("EncryptConfig: %v", err)
	}
	if encHash != SHA256Hex(pt) {
		t.Fatalf("contentHash mismatch")
	}
	rt, err := DecryptConfig(appKey, ce.AppID, ce.Scope, 2, encIV, encCT)
	if err != nil || string(rt) != ce.PlaintextUTF8 {
		t.Fatalf("Encrypt/Decrypt roundtrip failed: (%q, %v)", string(rt), err)
	}

	// 5. ECDH handoff vector + live P-256 Seal/Unseal
	sharedSecret, err := B64uDecode(v.Inputs.ECDHSharedSecret)
	if err != nil {
		t.Fatalf("decode ecdhSharedSecret: %v", err)
	}
	ecdhWrapKey, err := DeriveECDHWrapKey(sharedSecret, v.ECDH.Context)
	if err != nil {
		t.Fatalf("DeriveECDHWrapKey: %v", err)
	}
	if got := B64uEncode(ecdhWrapKey); got != v.ECDH.WrapKey {
		t.Fatalf("ecdhWrapKey = %s, want %s", got, v.ECDH.WrapKey)
	}
	iv, _ := B64uDecode(v.ECDH.IV)
	ct, _ := B64uDecode(v.ECDH.Ciphertext)
	unsealed, err := aesGCMDecrypt(ecdhWrapKey, iv, ct, []byte(v.ECDH.AAD))
	if err != nil {
		t.Fatalf("aesGCMDecrypt handoff vector: %v", err)
	}
	if B64uEncode(unsealed) != v.Inputs.MVK {
		t.Fatalf("unsealed vector MVK mismatch")
	}

	priv, pubB64u, err := GenerateECDHKeyPair()
	if err != nil {
		t.Fatalf("GenerateECDHKeyPair: %v", err)
	}
	sealed, err := SealMVKForPeer(mvk, pubB64u, "oauth:challenge123")
	if err != nil {
		t.Fatalf("SealMVKForPeer: %v", err)
	}
	opened, err := UnsealMVK(priv, sealed, "oauth:challenge123")
	if err != nil {
		t.Fatalf("UnsealMVK: %v", err)
	}
	if B64uEncode(opened) != v.Inputs.MVK {
		t.Fatalf("roundtrip MVK mismatch")
	}
	if _, err := UnsealMVK(priv, sealed, "oauth:wrongchallenge"); err == nil {
		t.Fatalf("expected wrong handoff context AAD to fail")
	}
}

func TestParseRecoveryKeyVariantsAndWrapRoundtrip(t *testing.T) {
	v := loadVectors(t)
	recSecret, err := B64uDecode(v.Inputs.RecoverySecret)
	if err != nil {
		t.Fatal(err)
	}
	canonical := formatRecoveryKey(recSecret)
	spaced := "  " + strings.ToLower(strings.ReplaceAll(canonical, "-", " ")) + "\n"
	raw, err := ParseRecoveryKey(spaced)
	if err != nil {
		t.Fatalf("ParseRecoveryKey spaced lowercase: %v", err)
	}
	if hex.EncodeToString(raw) != hex.EncodeToString(recSecret) {
		t.Fatalf("mismatch after normalizing recovery key")
	}
	if _, err := ParseRecoveryKey("SJ-INVALID-!"); err == nil {
		t.Fatalf("expected invalid recovery key to error")
	}

	mvk, _ := B64uDecode(v.Inputs.MVK)
	_, wrapKey, _ := DeriveRecoveryKeys(raw)
	wrapped, err := WrapMVKWithKey(wrapKey, mvk, "mvk-wrap:v1")
	if err != nil {
		t.Fatalf("WrapMVKWithKey: %v", err)
	}
	unwrapped, err := UnwrapMVKWithKey(wrapKey, wrapped, "mvk-wrap:v1")
	if err != nil {
		t.Fatalf("UnwrapMVKWithKey: %v", err)
	}
	if B64uEncode(unwrapped) != v.Inputs.MVK {
		t.Fatalf("wrap/unwrap MVK mismatch")
	}
}

func TestNormalizeServerURLAndDeepLinks(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"https://id.example.com/", "https://id.example.com", false},
		{"https://id.example.com/sub/", "https://id.example.com/sub", false},
		{"http://127.0.0.1:8787/", "http://127.0.0.1:8787", false},
		{"http://localhost:3000", "http://localhost:3000", false},
		{"http://[::1]:8080", "http://[::1]:8080", false},
		{"http://id.example.com", "", true},
		{"https://user:pass@id.example.com", "", true},
		{"https://id.example.com?foo=bar", "", true},
		{"https://id.example.com#frag", "", true},
		{"ftp://id.example.com", "", true},
		{"   ", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeServerURL(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("NormalizeServerURL(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
		}
		if got != tc.want {
			t.Errorf("NormalizeServerURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	server, isConnect, err := ParseConnectDeepLink("vane://account/connect?server=https%3A%2F%2Fid.example.com%2F", "vane")
	if err != nil || !isConnect || server != "https://id.example.com" {
		t.Fatalf("ParseConnectDeepLink valid got (%q, %v, %v)", server, isConnect, err)
	}
	if _, isConnect, err := ParseConnectDeepLink("vane://account/connect?server=http%3A%2F%2Fevil.com", "vane"); !isConnect || err == nil {
		t.Fatalf("expected invalid scheme deep link to return isConnect=true and error")
	}
	if _, isConnect, err := ParseConnectDeepLink("other://account/connect?server=https://id.example.com", "vane"); isConnect || err != nil {
		t.Fatalf("expected foreign scheme to be ignored")
	}
}

func TestResolveDefaultServerURLScheme2(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".config", "account")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "url"), []byte("https://id.example.com/\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := ResolveDefaultServerURL("https://build.example.com/", home, func(k string) string { return "true" }); got != "https://build.example.com" {
		t.Fatalf("buildURL = %q", got)
	}
	if got := ResolveDefaultServerURL("", home, func(k string) string {
		if k == "CI" {
			return "1"
		}
		return ""
	}); got != "" {
		t.Fatalf("CI=1 should ignore local ~/.config/account/url, got %q", got)
	}
	if got := ResolveDefaultServerURL("", home, func(string) string { return "" }); got != "https://id.example.com" {
		t.Fatalf("non-CI local url = %q", got)
	}
}

func TestPKCEAndLoopbackHTML(t *testing.T) {
	verifier, challenge, err := GeneratePKCE()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(verifier))
	if B64uEncode(sum[:]) != challenge {
		t.Fatalf("PKCE S256 mismatch")
	}

	okHTML := RenderLoopbackHTML("Vane", "")
	if !strings.Contains(okHTML, "Signed in to Vane") {
		t.Fatalf("unexpected HTML title/body: %s", okHTML)
	}
	if strings.Contains(okHTML, "#22c55e") || strings.Contains(okHTML, "<svg") || strings.Contains(okHTML, `class="dot"`) {
		t.Fatalf("loopback HTML must remain minimalist monochrome text-only without dots/icons")
	}
	errHTML := RenderLoopbackHTML("Vane", "<script>alert(1)</script>")
	if strings.Contains(errHTML, "<script>") {
		t.Fatalf("loopback HTML failed to escape error message")
	}
}
