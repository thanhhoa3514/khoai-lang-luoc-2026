package daily

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/platform/httpx"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

const statsTTL = 72 * time.Hour

// StatsKey trả tên key ZSET Redis cho thống kê Daily của một ngày.
func StatsKey(date string) string { return "dstat:" + date }

// RecordSolveStat ghi điểm solve_ms vào ZSET dstat:{date} sau khi commit. Fail-open khi Redis chết.
func RecordSolveStat(ctx context.Context, rdb *redis.Client, log *slog.Logger, m *platform.Metrics, date string, userID uuid.UUID, solveMs int32) {
	if rdb == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	key := StatsKey(date)
	pipe := rdb.Pipeline()
	pipe.ZAddNX(rctx, key, redis.Z{Score: float64(solveMs), Member: userID.String()})
	pipe.Expire(rctx, key, statsTTL)
	if _, err := pipe.Exec(rctx); err != nil {
		if m != nil {
			m.RedisErrors.WithLabelValues("dstat_zadd").Inc()
		}
		if log != nil {
			log.WarnContext(ctx, "ghi dstat lỗi (fail-open)", "date", date, "err", err)
		}
	}
}

// RebuildStatsIfMissing dựng lại ZSET dstat:{date} từ t_puzzle_daily_record nếu key đang trống.
func RebuildStatsIfMissing(ctx context.Context, pool *pgxpool.Pool, rdb *redis.Client, date Date) (int, error) {
	if rdb == nil {
		return 0, nil
	}
	key := StatsKey(date.String())
	exists, err := rdb.Exists(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if exists > 0 {
		return 0, nil
	}
	rows, err := dbgen.New(pool).ListDailySolveStatsForDate(ctx, pgtype.Date{Time: date.Time(), Valid: true})
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	members := make([]redis.Z, 0, len(rows))
	for _, r := range rows {
		members = append(members, redis.Z{Score: float64(r.SolveMs), Member: r.UserID.String()})
	}
	pipe := rdb.Pipeline()
	pipe.ZAdd(ctx, key, members...)
	pipe.Expire(ctx, key, statsTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return len(members), nil
}

// StatsResponse là output của GET /v1/daily/{date}/stats.
type StatsResponse struct {
	Date          string  `json:"date"`
	Available     bool    `json:"available"`
	TotalPlayers  int64   `json:"totalPlayers,omitempty"`
	SolveMs       int64   `json:"solveMs,omitempty"`
	FasterThanPct float64 `json:"fasterThanPct,omitempty"`
}

// StatsHandler phục vụ GET /v1/daily/{date}/stats. Fail-open: Redis chết trả available=false.
type StatsHandler struct {
	rdb     *redis.Client
	log     *slog.Logger
	metrics *platform.Metrics
}

// NewStatsHandler tạo StatsHandler.
func NewStatsHandler(rdb *redis.Client, log *slog.Logger, m *platform.Metrics) *StatsHandler {
	return &StatsHandler{rdb: rdb, log: log, metrics: m}
}

// Stats xử lý GET /v1/daily/{date}/stats.
func (h *StatsHandler) Stats(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "chưa xác thực")
		return
	}
	rawDate := r.PathValue("date")
	d, err := ParseDate(rawDate)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "ngày phải có định dạng YYYY-MM-DD")
		return
	}
	resp := StatsResponse{Date: d.String()}
	if h.rdb == nil {
		httpx.WriteJSON(w, http.StatusOK, resp)
		return
	}
	rctx, cancel := context.WithTimeout(r.Context(), 300*time.Millisecond)
	defer cancel()
	key := StatsKey(d.String())

	total, err := h.rdb.ZCard(rctx, key).Result()
	if err != nil || total == 0 {
		if err != nil && h.metrics != nil {
			h.metrics.RedisErrors.WithLabelValues("dstat_zcard").Inc()
		}
		httpx.WriteJSON(w, http.StatusOK, resp)
		return
	}
	score, err := h.rdb.ZScore(rctx, key, p.UserID.String()).Result()
	if errors.Is(err, redis.Nil) {
		resp.Available = true
		resp.TotalPlayers = total
		httpx.WriteJSON(w, http.StatusOK, resp)
		return
	}
	if err != nil {
		if h.metrics != nil {
			h.metrics.RedisErrors.WithLabelValues("dstat_zscore").Inc()
		}
		httpx.WriteJSON(w, http.StatusOK, resp)
		return
	}
	// Số người giải chậm hơn mình (score lớn hơn chặt).
	slower, err := h.rdb.ZCount(rctx, key, "("+strconv.FormatInt(int64(math.Round(score)), 10), "+inf").Result()
	if err != nil {
		if h.metrics != nil {
			h.metrics.RedisErrors.WithLabelValues("dstat_zcount").Inc()
		}
		httpx.WriteJSON(w, http.StatusOK, resp)
		return
	}
	pct := 0.0
	if total > 1 {
		pct = math.Round((float64(slower)/float64(total-1))*1000) / 10
	} else {
		pct = 100
	}
	resp.Available = true
	resp.TotalPlayers = total
	resp.SolveMs = int64(score)
	resp.FasterThanPct = pct
	httpx.WriteJSON(w, http.StatusOK, resp)
}
