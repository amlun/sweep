package rules

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	MaxUpdateBytes  = 512 << 10
	BuiltinSequence = 2026120501
	updateDomain    = "Sweep rules v1\n"
)

type envelope struct {
	KeyID     string `json:"keyID"`
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

type payload struct {
	FormatVersion int    `json:"formatVersion"`
	Sequence      uint64 `json:"sequence"`
	Summary       string `json:"summary"`
	SHA256        string `json:"sha256"`
	Pack          []byte `json:"pack"`
}

// Update is a verified immutable candidate. Raw bytes remain private so callers
// cannot replace the signed content between review and installation.
type Update struct {
	set      *Set
	sequence uint64
	summary  string
	raw      []byte
}

func (u *Update) Version() string  { return u.set.Version() }
func (u *Update) Summary() string  { return u.summary }
func (u *Update) Sequence() uint64 { return u.sequence }

func strictJSON(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("JSON contains trailing data")
	}
	return nil
}

func signedMessage(keyID string, data []byte) []byte {
	return append([]byte(updateDomain+keyID+"\n"), data...)
}

// Sign creates a release artifact from an existing private key; it never writes
// a key or changes the machine's trust configuration.
func Sign(packData []byte, sequence uint64, summary, keyID string, key ed25519.PrivateKey) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize || !identifier(keyID) || sequence <= BuiltinSequence || !label(summary, 1000) {
		return nil, errors.New("invalid signing parameters")
	}
	if _, err := validateUpdatePack(packData); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(packData)
	data, err := json.Marshal(payload{1, sequence, summary, hex.EncodeToString(digest[:]), packData})
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{keyID, data, ed25519.Sign(key, signedMessage(keyID, data))})
}

func validateUpdatePack(data []byte) (*Set, error) {
	set, err := Load(data)
	if err != nil {
		return nil, err
	}
	// Compile every supported mode before installation, including scope conflicts.
	for _, mode := range []string{"smart", "deep"} {
		if _, err := set.Cleanup("/Users/sweep-rule-validation", mode, 7); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// Verify accepts only keys explicitly supplied by the application build.
func Verify(data []byte, trusted map[string]ed25519.PublicKey) (*Update, error) {
	if len(data) == 0 || len(data) > MaxUpdateBytes {
		return nil, errors.New("规则更新包大小无效")
	}
	var e envelope
	if err := strictJSON(data, &e); err != nil {
		return nil, fmt.Errorf("规则更新包格式无效：%w", err)
	}
	key := trusted[e.KeyID]
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, signedMessage(e.KeyID, e.Payload), e.Signature) {
		return nil, errors.New("规则更新包签名无效或签名者不受信任")
	}
	var p payload
	if err := strictJSON(e.Payload, &p); err != nil {
		return nil, fmt.Errorf("规则更新载荷无效：%w", err)
	}
	if p.FormatVersion != 1 || p.Sequence == 0 || !label(p.Summary, 1000) {
		return nil, errors.New("规则更新协议、序号或变更说明无效")
	}
	digest := sha256.Sum256(p.Pack)
	if p.SHA256 != hex.EncodeToString(digest[:]) {
		return nil, errors.New("规则内容摘要不匹配")
	}
	set, err := validateUpdatePack(p.Pack)
	if err != nil {
		return nil, fmt.Errorf("规则引擎不支持该更新：%w", err)
	}
	return &Update{set: set, sequence: p.Sequence, summary: p.Summary, raw: bytes.Clone(data)}, nil
}

func updateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("规则更新地址必须是有效的 HTTPS URL")
	}
	return u, nil
}

// Download fetches one bounded artifact. Redirects cannot downgrade to HTTP.
func Download(ctx context.Context, rawURL string, trusted map[string]ed25519.PublicKey) (*Update, error) {
	return download(ctx, rawURL, trusted, nil)
}

func download(ctx context.Context, rawURL string, trusted map[string]ed25519.PublicKey, transport http.RoundTripper) (*Update, error) {
	u, err := updateURL(rawURL)
	if err != nil {
		return nil, err
	}
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 {
			return errors.New("规则更新重定向过多")
		}
		_, err := updateURL(req.URL.String())
		return err
	}}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(bounded, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("规则更新请求失败：HTTP %d", response.StatusCode)
	}
	if response.ContentLength > MaxUpdateBytes {
		return nil, errors.New("规则更新包超过大小上限")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxUpdateBytes+1))
	if err != nil {
		return nil, err
	}
	return Verify(data, trusted)
}

// Channel configuration is set with -ldflags -X at release build time.
// Empty values leave online updates disabled; there is no placeholder service.
var UpdateURL, UpdateKeyID, UpdatePublicKey string

func Channel() (string, map[string]ed25519.PublicKey, error) {
	return ParseChannel(UpdateURL, UpdateKeyID, UpdatePublicKey)
}

// ParseChannel validates release configuration before it is linked into an app.
func ParseChannel(rawURL, keyID, publicKey string) (string, map[string]ed25519.PublicKey, error) {
	keys := make(map[string]ed25519.PublicKey)
	if keyID == "" && publicKey == "" && rawURL == "" {
		return "", keys, nil
	}
	decoded, err := hex.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(decoded) != ed25519.PublicKeySize || !identifier(keyID) {
		return "", nil, errors.New("规则更新信任公钥配置无效")
	}
	keys[keyID] = ed25519.PublicKey(decoded)
	if rawURL != "" {
		if _, err := updateURL(rawURL); err != nil {
			return "", nil, err
		}
	}
	return rawURL, keys, nil
}
