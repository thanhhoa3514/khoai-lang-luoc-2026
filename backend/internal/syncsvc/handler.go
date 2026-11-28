package syncsvc

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// Handler phục vụ POST /v1/sync.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler tạo syncsvc.Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Sync xử lý POST /v1/sync.
func (h *Handler) Sync(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	var req Request
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "dữ liệu sync không hợp lệ")
		return
	}
	if req.TzOffsetMin < -720 || req.TzOffsetMin > 840 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "tzOffsetMin phải trong [-720, 840]")
		return
	}
	if len(req.DailyResults) > maxDailyResults {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "quá nhiều kết quả daily trong một lô")
		return
	}
	if req.RequestID == "" {
		req.RequestID = r.Header.Get("Idempotency-Key")
	}

	res, err := h.svc.Sync(r.Context(), p.UserID, p.DeviceID, req)
	if err != nil {
		var conflict *ConflictError
		switch {
		case errors.As(err, &conflict):
			httpx.WriteJSON(w, http.StatusConflict, map[string]any{
				"error": map[string]string{
					"code":    "sync_conflict",
					"message": "tiến độ đã thay đổi ở thiết bị khác, vui lòng tải lại và gộp",
				},
				"progress": conflict.Current,
			})
		case errors.Is(err, ErrInvalidOp), errors.Is(err, inventory.ErrUnknownItem):
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		default:
			h.log.ErrorContext(r.Context(), "sync failed", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi đồng bộ")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
