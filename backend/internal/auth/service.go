package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"

	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/jobargs"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// AnonymousRequest là input của POST /v1/auth/anonymous.
type AnonymousRequest struct {
	DeviceID          string `json:"deviceId"`
	Platform          string `json:"platform"` // ios | ipados | android
	AppVersion        string `json:"appVersion"`
	AppBuild          int32  `json:"appBuild"`
	OSVersion         string `json:"osVersion,omitempty"`
	CountryCode       string `json:"countryCode,omitempty"`
	Locale            string `json:"locale,omitempty"`
	Timezone          string `json:"timezone,omitempty"`
	AttestKeyID       string `json:"attestKeyId,omitempty"`
	Challenge         string `json:"challenge,omitempty"`
	AttestationObject string `json:"attestationObject,omitempty"`
}

// TokenResponse trả bộ access/refresh token.
type TokenResponse struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	ExpiresIn    int64     `json:"expiresIn"`
	UserID       uuid.UUID `json:"userId"`
	DeviceID     uuid.UUID `json:"deviceId"`
	IsNew        bool      `json:"isNew,omitempty"`
	Merged       bool      `json:"merged,omitempty"`
}

// RefreshRequest là input của POST /v1/auth/refresh.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// AppleLinkRequest là input của POST /v1/auth/apple.
type AppleLinkRequest struct {
	IdentityToken     string `json:"identityToken"`
	AuthorizationCode string `json:"authorizationCode,omitempty"`
}

// AppleLinkResponse là kết quả của POST /v1/auth/apple.
type AppleLinkResponse struct {
	UserID       uuid.UUID `json:"userId"`
	Merged       bool      `json:"merged"`
	AccessToken  string    `json:"accessToken,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	ExpiresIn    int64     `json:"expiresIn,omitempty"`
}

// Service chứa nghiệp vụ xác thực, xoay vòng session, liên kết Sign in with Apple.
type Service struct {
	pool           *pgxpool.Pool
	rdb            *redis.Client
	river          *river.Client[pgx.Tx]
	jwt            *JWTManager
	attest         AttestVerifier
	apple          AppleClient
	deviceHashSalt string
	tokenEncKey    []byte
	log            *slog.Logger
	metrics        *platform.Metrics
}

// NewService khởi tạo auth.Service.
func NewService(
	pool *pgxpool.Pool,
	rdb *redis.Client,
	rc *river.Client[pgx.Tx],
	jwtMgr *JWTManager,
	attest AttestVerifier,
	apple AppleClient,
	deviceHashSalt string,
	tokenEncKey []byte,
	log *slog.Logger,
	metrics *platform.Metrics,
) *Service {
	keyCopy := make([]byte, len(tokenEncKey))
	copy(keyCopy, tokenEncKey)
	return &Service{
		pool:           pool,
		rdb:            rdb,
		river:          rc,
		jwt:            jwtMgr,
		attest:         attest,
		apple:          apple,
		deviceHashSalt: deviceHashSalt,
		tokenEncKey:    keyCopy,
		log:            log,
		metrics:        metrics,
	}
}

// IssueChallenge tạo challenge App Attest.
func (s *Service) IssueChallenge() (string, error) {
	return s.attest.IssueChallenge()
}

// Anonymous xác thực thiết bị lần đầu (hoặc mở lại trên thiết bị cũ): tạo account + progress + wallets + device + session.
func (s *Service) Anonymous(ctx context.Context, req AnonymousRequest) (TokenResponse, error) {
	attRes, err := s.attest.VerifyAttestation(ctx, req.AttestKeyID, req.Challenge, req.AttestationObject)
	if err != nil {
		return TokenResponse{}, err
	}
	devHash := HashDevice(req.DeviceID, s.deviceHashSalt)
	rawRefresh, hashRefresh, err := GenerateRefreshToken()
	if err != nil {
		return TokenResponse{}, err
	}

	var (
		userID    uuid.UUID
		deviceID  uuid.UUID
		sessionID uuid.UUID
		isNew     bool
	)
	err = platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		dev, err := q.GetDeviceByHash(ctx, devHash)
		switch {
		case err == nil:
			acc, err := q.GetAccountByID(ctx, dev.UserID)
			if err != nil {
				return fmt.Errorf("get account: %w", err)
			}
			if acc.Status != "active" {
				return ErrAccountInactive
			}
			if err := q.TouchDeviceAuth(ctx, dbgen.TouchDeviceAuthParams{
				ID:              dev.ID,
				AppVersion:      req.AppVersion,
				AppBuild:        req.AppBuild,
				OsVersion:       textOrNull(req.OSVersion),
				CountryCode:     textOrNull(req.CountryCode),
				Locale:          textOrNull(req.Locale),
				Timezone:        textOrNull(req.Timezone),
				AttestKeyID:     textOrNull(attRes.KeyID),
				AttestPublicKey: attRes.PublicKey,
			}); err != nil {
				return fmt.Errorf("touch device: %w", err)
			}
			userID = dev.UserID
			deviceID = dev.ID
		case errors.Is(err, pgx.ErrNoRows):
			acc, err := q.CreateAccount(ctx)
			if err != nil {
				return fmt.Errorf("create account: %w", err)
			}
			if err := q.CreateProgress(ctx, acc.ID); err != nil {
				return fmt.Errorf("create progress: %w", err)
			}
			if err := q.EnsureWallets(ctx, dbgen.EnsureWalletsParams{
				UserID:    acc.ID,
				ItemTypes: inventory.ItemTypes,
			}); err != nil {
				return fmt.Errorf("ensure wallets: %w", err)
			}
			if err := q.EnsureDefaultCosmetic(ctx, acc.ID); err != nil {
				return fmt.Errorf("ensure default cosmetic: %w", err)
			}
			createdDev, err := q.CreateDevice(ctx, dbgen.CreateDeviceParams{
				UserID:          acc.ID,
				DeviceHash:      devHash,
				Platform:        req.Platform,
				AppVersion:      req.AppVersion,
				AppBuild:        req.AppBuild,
				OsVersion:       textOrNull(req.OSVersion),
				CountryCode:     textOrNull(req.CountryCode),
				Locale:          textOrNull(req.Locale),
				Timezone:        textOrNull(req.Timezone),
				AttestKeyID:     textOrNull(attRes.KeyID),
				AttestPublicKey: attRes.PublicKey,
			})
			if err != nil {
				return fmt.Errorf("create device: %w", err)
			}
			userID = acc.ID
			deviceID = createdDev.ID
			isNew = true
		default:
			return fmt.Errorf("get device: %w", err)
		}

		famID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		sess, err := q.CreateSession(ctx, dbgen.CreateSessionParams{
			UserID:           userID,
			DeviceID:         deviceID,
			FamilyID:         famID,
			RefreshTokenHash: hashRefresh,
			ExpiresAt:        pgtype.Timestamptz{Time: time.Now().UTC().Add(RefreshTokenTTL), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("create session: %w", err)
		}
		sessionID = sess.ID
		return nil
	})
	if err != nil {
		return TokenResponse{}, err
	}

	access, exp, err := s.jwt.Issue(userID, deviceID, sessionID)
	if err != nil {
		return TokenResponse{}, err
	}
	return TokenResponse{
		AccessToken:  access,
		RefreshToken: rawRefresh,
		ExpiresIn:    int64(time.Until(exp).Seconds()),
		UserID:       userID,
		DeviceID:     deviceID,
		IsNew:        isNew,
	}, nil
}

// Refresh xoay vòng refresh token. Dùng lại token đã xoay hoặc đã thu hồi => thu hồi cả family + ghi revoked:{uid}.
func (s *Service) Refresh(ctx context.Context, rawToken string) (TokenResponse, error) {
	if rawToken == "" {
		return TokenResponse{}, ErrInvalidToken
	}
	tokenHash := HashToken(rawToken)
	newRaw, newHash, err := GenerateRefreshToken()
	if err != nil {
		return TokenResponse{}, err
	}

	var (
		userID     uuid.UUID
		deviceID   uuid.UUID
		sessionID  uuid.UUID
		reused     bool
		revokedUID uuid.UUID
	)
	err = platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		sess, err := q.LockSessionByTokenHash(ctx, tokenHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidToken
		}
		if err != nil {
			return fmt.Errorf("lock session: %w", err)
		}
		// Dùng lại token đã xoay hoặc đã bị thu hồi: thu hồi cả family và COMMIT (không trả lỗi làm rollback).
		if sess.RotatedAt.Valid || sess.RevokedAt.Valid {
			if err := q.RevokeSessionFamily(ctx, sess.FamilyID); err != nil {
				return fmt.Errorf("revoke family: %w", err)
			}
			reused = true
			revokedUID = sess.UserID
			return nil
		}
		if time.Now().UTC().After(sess.ExpiresAt.Time) {
			return ErrTokenExpired
		}
		acc, err := q.GetAccountByID(ctx, sess.UserID)
		if err != nil {
			return fmt.Errorf("get account: %w", err)
		}
		if acc.Status != "active" {
			return ErrAccountInactive
		}
		if err := q.MarkSessionRotated(ctx, sess.ID); err != nil {
			return fmt.Errorf("mark rotated: %w", err)
		}
		next, err := q.CreateSession(ctx, dbgen.CreateSessionParams{
			UserID:           sess.UserID,
			DeviceID:         sess.DeviceID,
			FamilyID:         sess.FamilyID,
			RefreshTokenHash: newHash,
			ExpiresAt:        pgtype.Timestamptz{Time: time.Now().UTC().Add(RefreshTokenTTL), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("create rotated session: %w", err)
		}
		userID = sess.UserID
		deviceID = sess.DeviceID
		sessionID = next.ID
		return nil
	})
	if err != nil {
		return TokenResponse{}, err
	}
	if reused {
		// Sau commit: thu hồi ngay mọi access token còn sống của user trong Redis (fail-open).
		MarkUserRevoked(ctx, s.rdb, s.log, s.metrics, revokedUID)
		return TokenResponse{}, ErrTokenReuse
	}

	access, exp, err := s.jwt.Issue(userID, deviceID, sessionID)
	if err != nil {
		return TokenResponse{}, err
	}
	return TokenResponse{
		AccessToken:  access,
		RefreshToken: newRaw,
		ExpiresIn:    int64(time.Until(exp).Seconds()),
		UserID:       userID,
		DeviceID:     deviceID,
	}, nil
}

// LinkApple liên kết Sign in with Apple vào tài khoản hiện tại.
// Nếu apple_sub đã thuộc tài khoản khác => đánh dấu merged, chuyển thiết bị, cấp token mới và enqueue job gộp dữ liệu.
func (s *Service) LinkApple(ctx context.Context, userID, deviceID uuid.UUID, req AppleLinkRequest) (AppleLinkResponse, error) {
	if s.apple == nil {
		return AppleLinkResponse{}, ErrInvalidApple
	}
	ident, err := s.apple.VerifyIdentityToken(ctx, req.IdentityToken)
	if err != nil {
		return AppleLinkResponse{}, err
	}
	var encRefresh []byte
	if req.AuthorizationCode != "" {
		rt, err := s.apple.ExchangeAuthCode(ctx, req.AuthorizationCode)
		if err != nil {
			return AppleLinkResponse{}, fmt.Errorf("%w: %w", ErrInvalidApple, err)
		}
		if rt != "" {
			encRefresh, err = EncryptAESGCM(s.tokenEncKey, []byte(rt))
			if err != nil {
				return AppleLinkResponse{}, fmt.Errorf("encrypt apple refresh token: %w", err)
			}
		}
	}

	newRawRefresh, newHashRefresh, err := GenerateRefreshToken()
	if err != nil {
		return AppleLinkResponse{}, err
	}

	var (
		targetID  = userID
		merged    bool
		sessionID uuid.UUID
	)
	err = platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		existing, err := q.GetAccountByAppleSub(ctx, pgtype.Text{String: ident.Sub, Valid: true})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if err := q.LinkAppleAccount(ctx, dbgen.LinkAppleAccountParams{
				ID:                   userID,
				AppleSubID:           pgtype.Text{String: ident.Sub, Valid: true},
				AppleRefreshTokenEnc: encRefresh,
			}); err != nil {
				return fmt.Errorf("link apple: %w", err)
			}
			return nil
		case err != nil:
			return fmt.Errorf("lookup apple sub: %w", err)
		}

		if existing.ID == userID {
			if len(encRefresh) > 0 {
				if err := q.UpdateAppleRefreshToken(ctx, dbgen.UpdateAppleRefreshTokenParams{
					ID:                   userID,
					AppleRefreshTokenEnc: encRefresh,
				}); err != nil {
					return fmt.Errorf("update apple token: %w", err)
				}
			}
			return nil
		}
		if existing.Status != "active" {
			return ErrAccountInactive
		}

		// apple_sub đã thuộc tài khoản target khác => chuyển sang target và enqueue job gộp.
		targetID = existing.ID
		merged = true
		if len(encRefresh) > 0 {
			if err := q.UpdateAppleRefreshToken(ctx, dbgen.UpdateAppleRefreshTokenParams{
				ID:                   targetID,
				AppleRefreshTokenEnc: encRefresh,
			}); err != nil {
				return fmt.Errorf("update target apple token: %w", err)
			}
		}
		if err := q.MarkAccountMerged(ctx, dbgen.MarkAccountMergedParams{
			ID:               userID,
			MergedIntoUserID: uuid.NullUUID{UUID: targetID, Valid: true},
		}); err != nil {
			return fmt.Errorf("mark merged: %w", err)
		}
		if err := q.RevokeUserSessions(ctx, userID); err != nil {
			return fmt.Errorf("revoke source sessions: %w", err)
		}
		if err := q.ReassignDeviceUser(ctx, dbgen.ReassignDeviceUserParams{
			ID:     deviceID,
			UserID: targetID,
		}); err != nil {
			return fmt.Errorf("reassign device: %w", err)
		}
		famID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		sess, err := q.CreateSession(ctx, dbgen.CreateSessionParams{
			UserID:           targetID,
			DeviceID:         deviceID,
			FamilyID:         famID,
			RefreshTokenHash: newHashRefresh,
			ExpiresAt:        pgtype.Timestamptz{Time: time.Now().UTC().Add(RefreshTokenTTL), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("create merged session: %w", err)
		}
		sessionID = sess.ID

		if s.river != nil {
			if _, err := s.river.InsertTx(ctx, tx, jobargs.AccountMergeArgs{
				SourceUserID: userID,
				TargetUserID: targetID,
			}, nil); err != nil {
				return fmt.Errorf("enqueue account merge: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return AppleLinkResponse{}, err
	}

	if !merged {
		return AppleLinkResponse{UserID: userID, Merged: false}, nil
	}
	// Sau commit: thu hồi token của tài khoản nguồn và xóa cache entitlement của tài khoản đích.
	MarkUserRevoked(ctx, s.rdb, s.log, s.metrics, userID)
	DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, targetID)

	access, exp, err := s.jwt.Issue(targetID, deviceID, sessionID)
	if err != nil {
		return AppleLinkResponse{}, err
	}
	return AppleLinkResponse{
		UserID:       targetID,
		Merged:       true,
		AccessToken:  access,
		RefreshToken: newRawRefresh,
		ExpiresIn:    int64(time.Until(exp).Seconds()),
	}, nil
}

// MarkUserRevoked ghi revoked:{uid} vào Redis (TTL 15 phút = tuổi JWT). Fail-open nếu Redis chết.
func MarkUserRevoked(ctx context.Context, rdb *redis.Client, log *slog.Logger, m *platform.Metrics, uid uuid.UUID) {
	if rdb == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := rdb.Set(rctx, revokedKey(uid), "1", AccessTokenTTL).Err(); err != nil {
		if m != nil {
			m.RedisErrors.WithLabelValues("revoked_set").Inc()
		}
		if log != nil {
			log.WarnContext(ctx, "ghi revoked:{uid} lỗi (fail-open)", "user_id", uid, "err", err)
		}
	}
}

// DeleteEntitlementCache xóa ent:{uid} khỏi Redis sau khi transaction commit. Fail-open nếu Redis chết.
func DeleteEntitlementCache(ctx context.Context, rdb *redis.Client, log *slog.Logger, m *platform.Metrics, uid uuid.UUID) {
	if rdb == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := rdb.Del(rctx, "ent:"+uid.String()).Err(); err != nil {
		if m != nil {
			m.RedisErrors.WithLabelValues("ent_del").Inc()
		}
		if log != nil {
			log.WarnContext(ctx, "xóa ent:{uid} lỗi (fail-open)", "user_id", uid, "err", err)
		}
	}
}

func revokedKey(uid uuid.UUID) string { return "revoked:" + uid.String() }

func textOrNull(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
