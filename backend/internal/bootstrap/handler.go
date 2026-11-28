package bootstrap

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// Handler phục vụ GET /v1/bootstrap.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler tạo bootstrap.Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Bootstrap xử lý GET /v1/bootstrap.
func (h *Handler) Bootstrap(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	q := r.URL.Query()
	var tzOffset int16
	if s := q.Get("tz_offset_min"); s != "" {
		v, err := strconv.ParseInt(s, 10, 16)
		if err != nil || v < -720 || v > 840 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "tz_offset_min phải trong [-720, 840]")
			return
		}
		tzOffset = int16(v)
	}
	var appBuild int32
	if s := q.Get("app_build"); s != "" {
		v, err := strconv.ParseInt(s, 10, 32)
		if err != nil || v < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "app_build không hợp lệ")
			return
		}
		appBuild = int32(v)
	}

	etag := q.Get("config_etag")
	if etag == "" {
		etag = r.Header.Get("If-None-Match")
	}

	res, err := h.svc.Build(r.Context(), Params{
		UserID:           p.UserID,
		CountryCode:      q.Get("country"),
		AppBuild:         appBuild,
		Platform:         q.Get("platform"),
		TzOffsetMin:      tzOffset,
		ClientConfigETag: etag,
	})
	if err != nil {
		h.log.ErrorContext(r.Context(), "bootstrap failed", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi tải bootstrap")
		return
	}
	if res.Config.ETag != "" {
		w.Header().Set("ETag", res.Config.ETag)
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
