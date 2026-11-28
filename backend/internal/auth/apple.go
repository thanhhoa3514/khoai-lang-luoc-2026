package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// AppleIdentity chứa thông tin đã xác thực từ Sign in with Apple identity_token.
type AppleIdentity struct {
	Sub   string
	Email string
}

// AppleClient xác thực Sign in with Apple và thu hồi refresh token khi xóa tài khoản.
type AppleClient interface {
	VerifyIdentityToken(ctx context.Context, idToken string) (AppleIdentity, error)
	ExchangeAuthCode(ctx context.Context, code string) (refreshToken string, err error)
	RevokeRefreshToken(ctx context.Context, refreshToken string) error
}

// AppleAuthClient triển khai AppleClient gọi JWKS/token/revoke của Apple với timeout rõ ràng.
type AppleAuthClient struct {
	httpClient *http.Client
	jwksURL    string
	tokenURL   string
	revokeURL  string
	teamID     string
	bundleID   string
	keyID      string
	privKey    *ecdsa.PrivateKey
	now        func() time.Time

	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	keysUntil time.Time
}

// NewAppleAuthClient khởi tạo client Sign in with Apple.
func NewAppleAuthClient(jwksURL, tokenURL, revokeURL, teamID, bundleID, keyID, privKeyPEM string) (*AppleAuthClient, error) {
	c := &AppleAuthClient{
		httpClient: &http.Client{Timeout: 5 * time.Second},
		jwksURL:    jwksURL,
		tokenURL:   tokenURL,
		revokeURL:  revokeURL,
		teamID:     teamID,
		bundleID:   bundleID,
		keyID:      keyID,
		now:        time.Now,
		keys:       make(map[string]*rsa.PublicKey),
	}
	if privKeyPEM != "" {
		k, err := parseECPrivateKey(privKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse apple private key: %w", err)
		}
		c.privKey = k
	}
	return c, nil
}

// VerifyIdentityToken kiểm tra RS256 JWT của Apple bằng JWKS, kiểm iss/aud/exp.
func (c *AppleAuthClient) VerifyIdentityToken(ctx context.Context, idToken string) (AppleIdentity, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return AppleIdentity{}, ErrInvalidApple
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return AppleIdentity{}, ErrInvalidApple
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "RS256" || hdr.Kid == "" {
		return AppleIdentity{}, ErrInvalidApple
	}
	pub, err := c.getKey(ctx, hdr.Kid)
	if err != nil {
		return AppleIdentity{}, fmt.Errorf("%w: %w", ErrInvalidApple, err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return AppleIdentity{}, ErrInvalidApple
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		return AppleIdentity{}, ErrInvalidApple
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return AppleIdentity{}, ErrInvalidApple
	}
	var payload struct {
		Iss   string `json:"iss"`
		Aud   string `json:"aud"`
		Sub   string `json:"sub"`
		Email string `json:"email"`
		Exp   int64  `json:"exp"`
	}
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return AppleIdentity{}, ErrInvalidApple
	}
	if payload.Iss != "https://appleid.apple.com" || payload.Sub == "" {
		return AppleIdentity{}, ErrInvalidApple
	}
	if c.bundleID != "" && payload.Aud != c.bundleID {
		return AppleIdentity{}, ErrInvalidApple
	}
	if c.now().UTC().Unix() >= payload.Exp {
		return AppleIdentity{}, ErrInvalidApple
	}
	return AppleIdentity{Sub: payload.Sub, Email: payload.Email}, nil
}

// ExchangeAuthCode đổi authorization_code lấy refresh_token để sau này gọi /auth/revoke khi xóa tài khoản.
func (c *AppleAuthClient) ExchangeAuthCode(ctx context.Context, code string) (string, error) {
	if code == "" || c.privKey == nil || c.teamID == "" || c.keyID == "" {
		return "", nil
	}
	secret, err := c.clientSecret()
	if err != nil {
		return "", err
	}
	form := url.Values{
		"client_id":     {c.bundleID},
		"client_secret": {secret},
		"code":          {code},
		"grant_type":    {"authorization_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("apple token exchange: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("apple token exchange status %d", resp.StatusCode)
	}
	var res struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", err
	}
	return res.RefreshToken, nil
}

// RevokeRefreshToken gọi Apple /auth/revoke theo yêu cầu xóa tài khoản App Store.
func (c *AppleAuthClient) RevokeRefreshToken(ctx context.Context, refreshToken string) error {
	if refreshToken == "" || c.privKey == nil || c.teamID == "" || c.keyID == "" {
		return nil
	}
	secret, err := c.clientSecret()
	if err != nil {
		return err
	}
	form := url.Values{
		"client_id":       {c.bundleID},
		"client_secret":   {secret},
		"token":           {refreshToken},
		"token_type_hint": {"refresh_token"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.revokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("apple revoke: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("apple revoke status %d", resp.StatusCode)
	}
	return nil
}

func (c *AppleAuthClient) clientSecret() (string, error) {
	now := c.now().UTC()
	hdr, err := json.Marshal(map[string]string{"alg": "ES256", "kid": c.keyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss": c.teamID,
		"iat": now.Unix(),
		"exp": now.Add(5 * time.Minute).Unix(),
		"aud": "https://appleid.apple.com",
		"sub": c.bundleID,
	})
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sig, err := signES256(c.privKey, []byte(input))
	if err != nil {
		return "", err
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (c *AppleAuthClient) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	c.mu.RLock()
	if k, ok := c.keys[kid]; ok && c.now().Before(c.keysUntil) {
		c.mu.RUnlock()
		return k, nil
	}
	c.mu.RUnlock()

	if err := c.refreshJWKS(ctx); err != nil {
		return nil, err
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	k, ok := c.keys[kid]
	if !ok {
		return nil, errors.New("không tìm thấy kid trong JWKS")
	}
	return k, nil
}

func (c *AppleAuthClient) refreshJWKS(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.jwksURL, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jwks status %d", resp.StatusCode)
	}
	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&jwks); err != nil {
		return err
	}
	next := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.Kid == "" {
			continue
		}
		nb, err1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(nb) == 0 || len(eb) == 0 {
			continue
		}
		eVal := int(new(big.Int).SetBytes(eb).Int64())
		if eVal <= 0 {
			continue
		}
		next[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: eVal}
	}
	c.mu.Lock()
	c.keys = next
	c.keysUntil = c.now().Add(1 * time.Hour)
	c.mu.Unlock()
	return nil
}

func parseECPrivateKey(pemStr string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, errors.New("PEM không hợp lệ")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		ec, ok := k.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("khóa PKCS8 không phải ECDSA")
		}
		return ec, nil
	}
	return x509.ParseECPrivateKey(block.Bytes)
}

func signES256(key *ecdsa.PrivateKey, msg []byte) ([]byte, error) {
	digest := sha256.Sum256(msg)
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return nil, err
	}
	out := make([]byte, 64)
	r.FillBytes(out[:32])
	s.FillBytes(out[32:])
	return out, nil
}
