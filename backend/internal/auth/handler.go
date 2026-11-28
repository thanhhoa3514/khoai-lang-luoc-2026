package auth

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// Handler phục vụ các route /v1/auth/*.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler tạo auth.Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Challenge xử lý GET /v1/auth/challenge.
func (h *Handler) Challenge(w http.ResponseWriter, r *http.Request) {
	ch, err := h.svc.IssueChallenge()
	if err != nil {
		h.log.ErrorContext(r.Context(), "issue challenge", "err", err, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi tạo challenge")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"challenge": ch})
}

// Anonymous xử lý POST /v1/auth/anonymous.
func (h *Handler) Anonymous(w http.ResponseWriter, r *http.Request) {
	var req AnonymousRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "dữ liệu không hợp lệ")
		return
	}
	if req.DeviceID == "" || req.AppVersion == "" || req.AppBuild <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu deviceId, appVersion hoặc appBuild")
		return
	}
	switch req.Platform {
	case "ios", "ipados", "android":
	default:
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "platform phải là ios, ipados hoặc android")
		return
	}
	if req.CountryCode != "" && len(req.CountryCode) != 2 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "countryCode phải gồm 2 ký tự ISO")
		return
	}

	res, err := h.svc.Anonymous(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidAttest):
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_attestation", "chứng thực App Attest không hợp lệ")
		case errors.Is(err, ErrAccountInactive):
			httpx.WriteError(w, http.StatusForbidden, "account_inactive", "tài khoản không hoạt động")
		default:
			h.log.ErrorContext(r.Context(), "anonymous auth", "err", err, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi máy chủ")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// Refresh xử lý POST /v1/auth/refresh.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req RefreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.RefreshToken == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu refreshToken")
		return
	}
	res, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		switch {
		case errors.Is(err, ErrTokenReuse):
			httpx.WriteError(w, http.StatusUnauthorized, "token_reused", "phát hiện dùng lại refresh token, phiên đã bị thu hồi")
		case errors.Is(err, ErrTokenExpired):
			httpx.WriteError(w, http.StatusUnauthorized, "token_expired", "refresh token đã hết hạn")
		case errors.Is(err, ErrInvalidToken):
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "refresh token không hợp lệ")
		case errors.Is(err, ErrAccountInactive):
			httpx.WriteError(w, http.StatusForbidden, "account_inactive", "tài khoản không hoạt động")
		default:
			h.log.ErrorContext(r.Context(), "refresh auth", "err", err, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi máy chủ")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// LinkApple xử lý POST /v1/auth/apple (yêu cầu đã xác thực).
func (h *Handler) LinkApple(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	var req AppleLinkRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.IdentityToken == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu identityToken")
		return
	}
	res, err := h.svc.LinkApple(r.Context(), p.UserID, p.DeviceID, req)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidApple):
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_apple_token", "Sign in with Apple không hợp lệ")
		case errors.Is(err, ErrAccountInactive):
			httpx.WriteError(w, http.StatusForbidden, "account_inactive", "tài khoản không hoạt động")
		default:
			h.log.ErrorContext(r.Context(), "link apple", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi máy chủ")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
