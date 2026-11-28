// Package auth: xác thực ẩn danh (App Attest), JWT 15 phút, refresh rotation, Sign in with Apple.
package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// HashToken băm refresh token bằng SHA-256 trước khi lưu/tra cứu DB.
func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// HashDevice băm định danh thiết bị (IDFV) kèm salt bằng HMAC-SHA256.
func HashDevice(deviceID, salt string) string {
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte(deviceID))
	return hex.EncodeToString(mac.Sum(nil))
}

// GenerateRefreshToken sinh chuỗi ngẫu nhiên 256-bit (base64url) và bản băm SHA-256.
func GenerateRefreshToken() (raw string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err = io.ReadFull(rand.Reader, buf); err != nil {
		return "", nil, fmt.Errorf("rand refresh token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashToken(raw), nil
}

// EncryptAESGCM mã hóa dữ liệu nhạy cảm (apple_refresh_token) bằng AES-256-GCM.
func EncryptAESGCM(key, plaintext []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("auth: khóa AES phải đúng 32 byte")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// DecryptAESGCM giải mã dữ liệu AES-256-GCM.
func DecryptAESGCM(key, ciphertext []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("auth: khóa AES phải đúng 32 byte")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(ciphertext) < ns {
		return nil, errors.New("auth: ciphertext quá ngắn")
	}
	return gcm.Open(nil, ciphertext[:ns], ciphertext[ns:], nil)
}
