package admin

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// AuthMiddleware xác thực token quản trị riêng (ADMIN_TOKEN), tách biệt hoàn toàn với JWT người chơi.
func AuthMiddleware(adminToken string) func(http.Handler) http.Handler {
	expected := []byte(adminToken)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(expected) == 0 {
				httpx.WriteError(w, http.StatusServiceUnavailable, "admin_disabled", "admin token chưa được cấu hình")
				return
			}
			tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || subtle.ConstantTimeCompare([]byte(tok), expected) != 1 {
				httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "admin token không hợp lệ")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Handler phục vụ các route /admin/*.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler tạo admin.Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

func actorFromRequest(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("Cf-Access-Authenticated-User-Email")); v != "" {
		return v
	}
	if v := strings.TrimSpace(r.Header.Get("X-Admin-Actor")); v != "" {
		return v
	}
	return "admin"
}

// ListConfigs xử lý GET /admin/configs.
func (h *Handler) ListConfigs(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListConfigs(r.Context())
	if err != nil {
		h.internalErr(w, r, "list configs", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"configs": items})
}

// UpsertConfig xử lý PUT /admin/configs/{key}.
func (h *Handler) UpsertConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if key == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu key")
		return
	}
	var req UpsertConfigRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "JSON không hợp lệ")
		return
	}
	res, err := h.svc.UpsertConfig(r.Context(), key, actorFromRequest(r), req)
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		h.internalErr(w, r, "upsert config", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// DeleteConfig xử lý DELETE /admin/configs/{key}.
func (h *Handler) DeleteConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	reason := r.URL.Query().Get("reason")
	err := h.svc.DeleteConfig(r.Context(), key, actorFromRequest(r), reason)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "không tìm thấy cấu hình")
			return
		}
		h.internalErr(w, r, "delete config", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ListConfigAudit xử lý GET /admin/configs/{key}/audit.
func (h *Handler) ListConfigAudit(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	limit := int32(50)
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 32); err == nil && n > 0 && n <= 100 {
			limit = int32(n)
		}
	}
	entries, err := h.svc.ListConfigAudit(r.Context(), key, limit)
	if err != nil {
		h.internalErr(w, r, "list config audit", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// RollbackConfig xử lý POST /admin/configs/{key}/rollback.
func (h *Handler) RollbackConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var req struct {
		AuditID int64  `json:"auditId"`
		Reason  string `json:"reason,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.AuditID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu auditId")
		return
	}
	res, err := h.svc.RollbackConfig(r.Context(), key, req.AuditID, actorFromRequest(r), req.Reason)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "không tìm thấy bản audit để khôi phục")
			return
		}
		h.internalErr(w, r, "rollback config", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// ListPacks xử lý GET /admin/packs.
func (h *Handler) ListPacks(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListPacks(r.Context())
	if err != nil {
		h.internalErr(w, r, "list packs", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"packs": items})
}

// CreatePack xử lý POST /admin/packs.
func (h *Handler) CreatePack(w http.ResponseWriter, r *http.Request) {
	var req CreatePackRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "JSON không hợp lệ")
		return
	}
	res, err := h.svc.CreatePack(r.Context(), actorFromRequest(r), req)
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		h.internalErr(w, r, "create pack", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

// PublishPack xử lý POST /admin/packs/{packKey}/publish (dùng chung cho cả publish mới và rollback về bản cũ).
func (h *Handler) PublishPack(w http.ResponseWriter, r *http.Request) {
	packKey := r.PathValue("packKey")
	var req struct {
		Version int32 `json:"version"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.Version <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "thiếu version > 0")
		return
	}
	res, err := h.svc.PublishPack(r.Context(), packKey, req.Version)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "not_found", "không tìm thấy phiên bản gói level")
		case errors.Is(err, ErrInvalid):
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		default:
			h.internalErr(w, r, "publish pack", err)
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// UpsertDaily xử lý POST /admin/daily.
func (h *Handler) UpsertDaily(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Puzzles []UpsertDailyItem `json:"puzzles"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "JSON không hợp lệ")
		return
	}
	count, err := h.svc.UpsertDailyPuzzles(r.Context(), req.Puzzles)
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		h.internalErr(w, r, "upsert daily", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"upserted": count})
}

// ReplayWebhook xử lý POST /admin/webhooks/{notificationUUID}/replay.
func (h *Handler) ReplayWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("notificationUUID"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "notificationUUID không hợp lệ")
		return
	}
	if err := h.svc.ReplayWebhook(r.Context(), id); err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "không tìm thấy webhook event")
			return
		}
		h.internalErr(w, r, "replay webhook", err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

// BanUser xử lý POST /admin/users/{userId}/ban.
func (h *Handler) BanUser(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(r.PathValue("userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "userId không hợp lệ")
		return
	}
	if err := h.svc.BanUser(r.Context(), uid); err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "không tìm thấy tài khoản")
			return
		}
		h.internalErr(w, r, "ban user", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "banned"})
}

// AdjustWallet xử lý POST /admin/users/{userId}/adjust-wallet.
func (h *Handler) AdjustWallet(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(r.PathValue("userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "userId không hợp lệ")
		return
	}
	var req AdjustWalletRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "JSON không hợp lệ")
		return
	}
	wallets, err := h.svc.AdjustWallet(r.Context(), uid, req)
	if err != nil {
		if errors.Is(err, ErrInvalid) || errors.Is(err, inventory.ErrUnknownItem) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		h.internalErr(w, r, "adjust wallet", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"wallets": wallets})
}

func (h *Handler) internalErr(w http.ResponseWriter, r *http.Request, op string, err error) {
	h.log.ErrorContext(r.Context(), op, "err", err, "request_id", httpx.RequestID(r.Context()))
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi máy chủ")
}
