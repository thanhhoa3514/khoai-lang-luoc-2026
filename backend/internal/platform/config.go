// Package platform chứa hạ tầng dùng chung: config, Postgres, Redis, log, HTTP, metrics.
package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config đọc từ biến môi trường (xem deploy/compose.yaml và backend-architecture.md mục 7-8).
type Config struct {
	AppEnv          string // dev | staging | production
	DatabaseURL     string
	RedisURL        string
	HTTPAddr        string
	OpsAddr         string
	ShutdownTimeout time.Duration
	LogLevel        string

	// Auth & crypto
	JWTSecret      []byte
	JWTIssuer      string
	DeviceHashSalt string
	TokenEncKey    []byte // 32 bytes AES-256-GCM cho apple_refresh_token_enc
	AdminToken     string

	// Apple (App Attest, Sign in with Apple, StoreKit 2, APNs)
	AppleTeamID          string
	AppleBundleID        string
	AppleKeyID           string
	ApplePrivateKeyPEM   string
	AppleRootCAPEM       string
	AppleAttestRequire   bool
	AppleAllowUnverified bool // chỉ cho phép ở dev/test khi không có chuỗi chứng chỉ Apple thật
	AppleJWKSURL         string
	AppleTokenURL        string
	AppleRevokeURL       string
	APNsHost             string
	APNsKeyID            string
	APNsTeamID           string
	APNsPrivateKeyPEM    string
	CDNBaseURL           string
}

func devKeyBytes(purpose string) []byte {
	sum := sha256.Sum256([]byte("goodneighbors-local-dev:" + purpose))
	return sum[:]
}

// LoadConfig đọc env. needRuntime=false cho lệnh migrate.
func LoadConfig(needRuntime bool) (Config, error) {
	appEnv := envOr("APP_ENV", "dev")
	isProd := appEnv == "production"

	apnsDefault := "https://api.sandbox.push.apple.com"
	if isProd {
		apnsDefault = "https://api.push.apple.com"
	}

	c := Config{
		AppEnv:               appEnv,
		DatabaseURL:          os.Getenv("DATABASE_URL"),
		RedisURL:             os.Getenv("REDIS_URL"),
		HTTPAddr:             envOr("HTTP_ADDR", ":8080"),
		OpsAddr:              envOr("OPS_ADDR", ":9090"),
		ShutdownTimeout:      20 * time.Second,
		LogLevel:             envOr("LOG_LEVEL", "info"),
		JWTIssuer:            envOr("JWT_ISSUER", "goodneighbors"),
		DeviceHashSalt:       os.Getenv("DEVICE_HASH_SALT"),
		AdminToken:           os.Getenv("ADMIN_TOKEN"),
		AppleTeamID:          os.Getenv("APPLE_TEAM_ID"),
		AppleBundleID:        envOr("APPLE_BUNDLE_ID", "com.goodneighbors.app"),
		AppleKeyID:           os.Getenv("APPLE_KEY_ID"),
		ApplePrivateKeyPEM:   os.Getenv("APPLE_PRIVATE_KEY_PEM"),
		AppleRootCAPEM:       os.Getenv("APPLE_ROOT_CA_PEM"),
		AppleAttestRequire:   envBool("APPLE_ATTEST_REQUIRE", isProd),
		AppleAllowUnverified: envBool("APPLE_ALLOW_UNVERIFIED_DEV", !isProd),
		AppleJWKSURL:         envOr("APPLE_JWKS_URL", "https://appleid.apple.com/auth/keys"),
		AppleTokenURL:        envOr("APPLE_TOKEN_URL", "https://appleid.apple.com/auth/token"),
		AppleRevokeURL:       envOr("APPLE_REVOKE_URL", "https://appleid.apple.com/auth/revoke"),
		APNsHost:             envOr("APNS_HOST", apnsDefault),
		APNsKeyID:            envOr("APNS_KEY_ID", os.Getenv("APPLE_KEY_ID")),
		APNsTeamID:           envOr("APNS_TEAM_ID", os.Getenv("APPLE_TEAM_ID")),
		APNsPrivateKeyPEM:    envOr("APNS_PRIVATE_KEY_PEM", os.Getenv("APPLE_PRIVATE_KEY_PEM")),
		CDNBaseURL:           envOr("CDN_BASE_URL", "https://cdn.goodneighbors.game"),
	}

	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("thiếu DATABASE_URL"))
	}
	if needRuntime {
		if c.RedisURL == "" {
			errs = append(errs, errors.New("thiếu REDIS_URL"))
		}
		if jwtSecret := os.Getenv("JWT_SECRET"); jwtSecret != "" {
			c.JWTSecret = []byte(jwtSecret)
		} else if isProd {
			errs = append(errs, errors.New("thiếu JWT_SECRET trong production"))
		} else {
			c.JWTSecret = devKeyBytes("jwt")
		}

		if c.DeviceHashSalt == "" {
			if isProd {
				errs = append(errs, errors.New("thiếu DEVICE_HASH_SALT trong production"))
			} else {
				c.DeviceHashSalt = hex.EncodeToString(devKeyBytes("device-salt"))
			}
		}

		encHex := os.Getenv("TOKEN_ENC_KEY")
		if encHex == "" {
			if isProd {
				errs = append(errs, errors.New("thiếu TOKEN_ENC_KEY trong production"))
			} else {
				c.TokenEncKey = devKeyBytes("token-enc")
			}
		} else {
			key, err := hex.DecodeString(encHex)
			if err != nil || len(key) != 32 {
				errs = append(errs, fmt.Errorf("TOKEN_ENC_KEY phải là 64 ký tự hex (32 byte)"))
			} else {
				c.TokenEncKey = key
			}
		}

		if c.AdminToken == "" {
			if isProd {
				errs = append(errs, errors.New("thiếu ADMIN_TOKEN trong production"))
			} else {
				c.AdminToken = hex.EncodeToString(devKeyBytes("admin"))
			}
		}
		if isProd && c.AppleAllowUnverified {
			errs = append(errs, errors.New("không được bật APPLE_ALLOW_UNVERIFIED_DEV trong production"))
		}
	}
	return c, errors.Join(errs...)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
