package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

type ctxKey int

const principalKey ctxKey = iota

// Principal là danh tính người chơi đã xác thực gắn vào request context.
type Principal struct {
	UserID    uuid.UUID
	DeviceID  uuid.UUID
	SessionID uuid.UUID
}

// PrincipalFromContext lấy Principal từ context.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}

// WithPrincipal gắn Principal vào context (tiện cho unit test handler).
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// UserIDString trả user_id dạng string cho middleware rate limit theo user.
func UserIDString(ctx context.Context) string {
	p, ok := PrincipalFromContext(ctx)
	if !ok {
		return ""
	}
	return p.UserID.String()
}

// Middleware xác thực JWT Bearer và kiểm tra revoked:{uid} trong Redis (fail-open khi Redis chết).
func Middleware(jwtMgr *JWTManager, rdb *redis.Client, log *slog.Logger, m *platform.Metrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hdr := r.Header.Get("Authorization")
			token, ok := strings.CutPrefix(hdr, "Bearer ")
			if !ok || token == "" {
				httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "thiếu access token")
				return
			}
			claims, err := jwtMgr.Verify(token)
			if err != nil {
				if errors.Is(err, ErrTokenExpired) {
					httpx.WriteError(w, http.StatusUnauthorized, "token_expired", "access token đã hết hạn")
					return
				}
				httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "access token không hợp lệ")
				return
			}
			if isRevoked(r.Context(), rdb, log, m, claims.Subject) {
				httpx.WriteError(w, http.StatusUnauthorized, "token_revoked", "phiên đăng nhập đã bị thu hồi")
				return
			}
			p := Principal{
				UserID:    claims.Subject,
				DeviceID:  claims.DeviceID,
				SessionID: claims.SessionID,
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

func isRevoked(ctx context.Context, rdb *redis.Client, log *slog.Logger, m *platform.Metrics, uid uuid.UUID) bool {
	if rdb == nil {
		return false
	}
	rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	n, err := rdb.Exists(rctx, revokedKey(uid)).Result()
	if err != nil {
		if m != nil {
			m.RedisErrors.WithLabelValues("revoked_check").Inc()
		}
		if log != nil {
			log.WarnContext(ctx, "kiểm tra revoked:{uid} lỗi (fail-open)", "err", err, "request_id", httpx.RequestID(ctx))
		}
		return false
	}
	return n > 0
}
