package billing

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// Handler phục vụ POST /v1/billing/verify và POST /webhooks/appstore.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler tạo billing.Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Verify xử lý POST /v1/billing/verify (yêu cầu đã xác thực).
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	var req VerifyRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.SignedTransaction == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu signedTransaction")
		return
	}
	res, err := h.svc.Verify(r.Context(), p.UserID, req.SignedTransaction)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidJWS):
			httpx.WriteError(w, http.StatusBadRequest, "invalid_receipt", "giao dịch StoreKit không hợp lệ")
		case errors.Is(err, ErrAccountMismatch):
			httpx.WriteError(w, http.StatusForbidden, "account_mismatch", "giao dịch không thuộc tài khoản này")
		case errors.Is(err, ErrUnknownProduct):
			httpx.WriteError(w, http.StatusBadRequest, "unknown_product", "sản phẩm không tồn tại trong danh mục")
		default:
			h.log.ErrorContext(r.Context(), "billing verify", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi xác thực giao dịch")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// AppStoreWebhook xử lý POST /webhooks/appstore (xác thực bằng chữ ký JWS Apple, trả 200 ngay).
func (h *Handler) AppStoreWebhook(w http.ResponseWriter, r *http.Request) {
	var req WebhookRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.SignedPayload == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu signedPayload")
		return
	}
	id, inserted, err := h.svc.ReceiveWebhook(r.Context(), req.SignedPayload)
	if err != nil {
		if errors.Is(err, ErrInvalidJWS) {
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_signature", "chữ ký webhook Apple không hợp lệ")
			return
		}
		h.log.ErrorContext(r.Context(), "receive appstore webhook", "err", err, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi lưu webhook")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"notificationUuid": id,
		"queued":           inserted,
	})
}
