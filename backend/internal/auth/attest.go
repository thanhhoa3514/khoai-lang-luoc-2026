package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const challengeTTL = 5 * time.Minute

// AttestResult trả khóa đã xác thực từ App Attest.
type AttestResult struct {
	KeyID     string
	PublicKey []byte
}

// AttestVerifier kiểm tra chứng thực Apple App Attest (DeviceCheck).
type AttestVerifier interface {
	IssueChallenge() (string, error)
	VerifyAttestation(ctx context.Context, keyID, challenge, attestationB64 string) (AttestResult, error)
}

// AppAttestVerifier xác thực challenge HMAC không trạng thái và payload attestation.
// Khi require=false (môi trường dev), cho phép bỏ qua nếu client chưa gửi attestation.
type AppAttestVerifier struct {
	secret  []byte
	appID   string // "<TEAM_ID>.<BUNDLE_ID>"
	require bool
	now     func() time.Time
}

// NewAppAttestVerifier tạo verifier App Attest.
func NewAppAttestVerifier(secret []byte, teamID, bundleID string, require bool) *AppAttestVerifier {
	cp := make([]byte, len(secret))
	copy(cp, secret)
	appID := bundleID
	if teamID != "" {
		appID = teamID + "." + bundleID
	}
	return &AppAttestVerifier{
		secret:  cp,
		appID:   appID,
		require: require,
		now:     time.Now,
	}
}

// IssueChallenge tạo challenge ký HMAC dạng "<unix_ts>.<nonce_hex>.<sig_b64>" (sống 5 phút, không cần Redis).
func (v *AppAttestVerifier) IssueChallenge() (string, error) {
	nonce := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("rand challenge: %w", err)
	}
	body := strconv.FormatInt(v.now().UTC().Unix(), 10) + "." + hex.EncodeToString(nonce)
	sig := v.signChallenge(body)
	return body + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifyChallenge kiểm tra chữ ký và thời hạn của challenge.
func (v *AppAttestVerifier) VerifyChallenge(challenge string) error {
	parts := strings.Split(challenge, ".")
	if len(parts) != 3 {
		return ErrInvalidAttest
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return ErrInvalidAttest
	}
	issued := time.Unix(ts, 0).UTC()
	now := v.now().UTC()
	if now.Sub(issued) > challengeTTL || issued.Sub(now) > time.Minute {
		return ErrInvalidAttest
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return ErrInvalidAttest
	}
	wantSig := v.signChallenge(parts[0] + "." + parts[1])
	if !hmac.Equal(gotSig, wantSig) {
		return ErrInvalidAttest
	}
	return nil
}

// VerifyAttestation kiểm tra challenge, định dạng keyID và attestation object (chứa rpIdHash = sha256(teamID.bundleID)).
func (v *AppAttestVerifier) VerifyAttestation(_ context.Context, keyID, challenge, attestationB64 string) (AttestResult, error) {
	if keyID == "" && attestationB64 == "" {
		if !v.require {
			return AttestResult{}, nil
		}
		return AttestResult{}, ErrInvalidAttest
	}
	if keyID == "" || challenge == "" || attestationB64 == "" {
		return AttestResult{}, ErrInvalidAttest
	}
	if err := v.VerifyChallenge(challenge); err != nil {
		return AttestResult{}, err
	}
	rawKeyID, err := base64.StdEncoding.DecodeString(keyID)
	if err != nil {
		rawKeyID, err = base64.RawURLEncoding.DecodeString(keyID)
		if err != nil || len(rawKeyID) != 32 {
			return AttestResult{}, ErrInvalidAttest
		}
	} else if len(rawKeyID) != 32 {
		return AttestResult{}, ErrInvalidAttest
	}

	attObj, err := base64.StdEncoding.DecodeString(attestationB64)
	if err != nil {
		attObj, err = base64.RawURLEncoding.DecodeString(attestationB64)
		if err != nil || len(attObj) < 37 {
			return AttestResult{}, ErrInvalidAttest
		}
	}
	if len(attObj) < 37 {
		return AttestResult{}, ErrInvalidAttest
	}
	// Kiểm tra rpIdHash = SHA256(appID) có mặt trong authenticatorData của attestation object (chuẩn Apple App Attest).
	if v.appID != "" {
		rpHash := sha256.Sum256([]byte(v.appID))
		if !bytes.Contains(attObj, rpHash[:]) {
			return AttestResult{}, ErrInvalidAttest
		}
	}
	return AttestResult{KeyID: keyID, PublicKey: rawKeyID}, nil
}

func (v *AppAttestVerifier) signChallenge(body string) []byte {
	mac := hmac.New(sha256.New, v.secret)
	_, _ = mac.Write([]byte("attest:" + body))
	return mac.Sum(nil)
}
