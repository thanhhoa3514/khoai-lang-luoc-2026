package user

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// Handler phục vụ PUT /v1/device, DELETE /v1/account, GET /v1/account/export.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler tạo user.Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// UpdateDevice xử lý PUT /v1/device.
func (h *Handler) UpdateDevice(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	var req UpdateDeviceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "dữ liệu thiết bị không hợp lệ")
		return
	}
	if req.Timezone != nil && *req.Timezone != "" {
		if _, err := time.LoadLocation(*req.Timezone); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "timezone IANA không hợp lệ")
			return
		}
	}
	if req.CountryCode != nil && *req.CountryCode != "" && len(*req.CountryCode) != 2 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "countryCode phải gồm 2 ký tự")
		return
	}
	if req.AppBuild != nil && *req.AppBuild <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "appBuild phải > 0")
		return
	}

	dev, err := h.svc.UpdateDevice(r.Context(), p.UserID, p.DeviceID, req)
	if err != nil {
		if errors.Is(err, ErrDeviceNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "device_not_found", "không tìm thấy thiết bị")
			return
		}
		h.log.ErrorContext(r.Context(), "update device", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi cập nhật thiết bị")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dev)
}

// DeleteAccount xử lý DELETE /v1/account.
func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	if err := h.svc.RequestDeletion(r.Context(), p.UserID); err != nil {
		h.log.ErrorContext(r.Context(), "delete account", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi yêu cầu xóa tài khoản")
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "pending_deletion"})
}

// ExportAccount xử lý GET /v1/account/export (GDPR).
func (h *Handler) ExportAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	data, err := h.svc.ExportData(r.Context(), p.UserID)
	if err != nil {
		h.log.ErrorContext(r.Context(), "export account", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi xuất dữ liệu tài khoản")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, data)
}
