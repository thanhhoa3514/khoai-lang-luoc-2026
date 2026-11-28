package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AccessTokenTTL là tuổi của access token JWT (15 phút, khớp TTL của revoked:{uid}).
const AccessTokenTTL = 15 * time.Minute

// RefreshTokenTTL là tuổi của refresh token trong t_user_session.
const RefreshTokenTTL = 30 * 24 * time.Hour

// Sentinel errors cho xác thực JWT và session.
var (
	ErrInvalidToken    = errors.New("auth: token không hợp lệ")
	ErrTokenExpired    = errors.New("auth: token đã hết hạn")
	ErrTokenRevoked    = errors.New("auth: token đã bị thu hồi")
	ErrTokenReuse      = errors.New("auth: phát hiện dùng lại refresh token")
	ErrAccountInactive = errors.New("auth: tài khoản không hoạt động")
	ErrInvalidAttest   = errors.New("auth: app attest không hợp lệ")
	ErrInvalidApple    = errors.New("auth: sign in with apple không hợp lệ")
)

// Claims là payload của access token JWT.
type Claims struct {
	Subject   uuid.UUID `json:"sub"`
	DeviceID  uuid.UUID `json:"did"`
	SessionID uuid.UUID `json:"sid"`
	Issuer    string    `json:"iss"`
	IssuedAt  int64     `json:"iat"`
	ExpiresAt int64     `json:"exp"`
}

// JWTManager ký và kiểm tra access token HS256 (không lưu DB).
type JWTManager struct {
	secret []byte
	issuer string
	ttl    time.Duration
	now    func() time.Time
}

// NewJWTManager tạo JWTManager với khóa bí mật HS256.
func NewJWTManager(secret []byte, issuer string) *JWTManager {
	cp := make([]byte, len(secret))
	copy(cp, secret)
	return &JWTManager{
		secret: cp,
		issuer: issuer,
		ttl:    AccessTokenTTL,
		now:    time.Now,
	}
}

var jwtHeaderB64 = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// Issue ký một access token mới sống 15 phút.
func (m *JWTManager) Issue(userID, deviceID, sessionID uuid.UUID) (string, time.Time, error) {
	now := m.now().UTC()
	exp := now.Add(m.ttl)
	claims := Claims{
		Subject:   userID,
		DeviceID:  deviceID,
		SessionID: sessionID,
		Issuer:    m.issuer,
		IssuedAt:  now.Unix(),
		ExpiresAt: exp.Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("marshal claims: %w", err)
	}
	signingInput := jwtHeaderB64 + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := m.sign(signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), exp, nil
}

// Verify kiểm tra chữ ký HS256, issuer và hạn dùng.
func (m *JWTManager) Verify(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return Claims{}, ErrInvalidToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	expected := m.sign(parts[0] + "." + parts[1])
	if !hmac.Equal(sig, expected) {
		return Claims{}, ErrInvalidToken
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if claims.Issuer != m.issuer || claims.Subject == uuid.Nil {
		return Claims{}, ErrInvalidToken
	}
	if m.now().UTC().Unix() >= claims.ExpiresAt {
		return Claims{}, ErrTokenExpired
	}
	return claims, nil
}

func (m *JWTManager) sign(input string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	_, _ = mac.Write([]byte(input))
	return mac.Sum(nil)
}
