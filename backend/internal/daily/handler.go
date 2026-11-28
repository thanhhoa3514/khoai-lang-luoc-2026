package daily

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/platform/httpx"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

const defaultArchiveFreeDays = 2

// PuzzleResponse là output của GET /v1/daily/{date} (không bao giờ trả solution_hash).
type PuzzleResponse struct {
	Puzzle
	IsArchive bool `json:"isArchive"`
}

// PuzzleHandler phục vụ GET /v1/daily/{date}: ai cũng lấy được 2 ngày gần nhất (daily.archive_free_days),
// cũ hơn thì yêu cầu entitlement plus còn hiệu lực.
type PuzzleHandler struct {
	pool  *pgxpool.Pool
	store *Store
	cfg   *remoteconfig.Store
	log   *slog.Logger
	now   func() time.Time
}

// NewPuzzleHandler tạo PuzzleHandler.
func NewPuzzleHandler(pool *pgxpool.Pool, store *Store, cfg *remoteconfig.Store, log *slog.Logger) *PuzzleHandler {
	return &PuzzleHandler{
		pool:  pool,
		store: store,
		cfg:   cfg,
		log:   log,
		now:   time.Now,
	}
}

// Get xử lý GET /v1/daily/{date}.
func (h *PuzzleHandler) Get(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	d, err := ParseDate(r.PathValue("date"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "ngày phải có định dạng YYYY-MM-DD")
		return
	}
	var tzOffset int16
	if s := r.URL.Query().Get("tz_offset_min"); s != "" {
		v, err := strconv.ParseInt(s, 10, 16)
		if err != nil || v < -720 || v > 840 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "tz_offset_min phải trong [-720, 840]")
			return
		}
		tzOffset = int16(v)
	}

	nowUTC := h.now().UTC()
	puz, found, err := h.store.Get(r.Context(), d, nowUTC)
	if err != nil {
		h.log.ErrorContext(r.Context(), "get daily puzzle", "err", err, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi tải đề Daily")
		return
	}
	if !found {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "không tìm thấy đề Daily cho ngày này")
		return
	}

	localToday := LocalDate(nowUTC, tzOffset)
	ageDays := localToday.Days() - d.Days()
	freeDays := h.archiveFreeDays(r.Context())
	if ageDays > int64(freeDays) {
		hasPlus, err := dbgen.New(h.pool).HasActiveEntitlement(r.Context(), dbgen.HasActiveEntitlementParams{
			UserID:         p.UserID,
			EntitlementKey: "plus",
		})
		if err != nil {
			h.log.ErrorContext(r.Context(), "check plus for daily archive", "err", err, "user_id", p.UserID, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "lỗi kiểm tra quyền lợi")
			return
		}
		if !hasPlus {
			httpx.WriteError(w, http.StatusForbidden, "plus_required", "cần gói Plus để mở kho đề Daily cũ hơn 2 ngày")
			return
		}
	}

	httpx.WriteJSON(w, http.StatusOK, PuzzleResponse{
		Puzzle:    puz,
		IsArchive: ageDays > 0,
	})
}

func (h *PuzzleHandler) archiveFreeDays(ctx context.Context) int {
	if h.cfg == nil {
		return defaultArchiveFreeDays
	}
	raw, ok, err := h.cfg.RawPayload(ctx, "daily.archive_free_days")
	if err != nil || !ok {
		return defaultArchiveFreeDays
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil && n >= 0 && n <= 30 {
		return n
	}
	var obj struct {
		Days int `json:"days"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.Days >= 0 && obj.Days <= 30 {
		return obj.Days
	}
	return defaultArchiveFreeDays
}
