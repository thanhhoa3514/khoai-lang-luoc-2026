// Package ratelimit: rate limit bằng Redis GCRA (Generic Cell Rate Algorithm), fail-open khi Redis chết.
package ratelimit

import (
	"context"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/platform/httpx"
)

// Limit định nghĩa hạn mức GCRA: Rate request mỗi Period, cho phép Burst tức thời.
type Limit struct {
	Rate   int
	Burst  int
	Period time.Duration
}

// Result là kết quả kiểm tra hạn mức.
type Result struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
	ResetAfter time.Duration
}

// gcraScript triển khai thuật toán GCRA nguyên tử trên Redis (cùng toán học với go-redis/redis_rate).
// Mọi key đều được đặt PEXPIRE nên tuân thủ quy tắc TTL của hệ thống.
// KEYS[1] = key, ARGV[1] = burst, ARGV[2] = rate, ARGV[3] = period_ms, ARGV[4] = cost
var gcraScript = redis.NewScript(`
local key = KEYS[1]
local burst = tonumber(ARGV[1])
local rate = tonumber(ARGV[2])
local period = tonumber(ARGV[3])
local cost = tonumber(ARGV[4])

local emission_interval = period / rate
local increment = emission_interval * cost
local burst_offset = emission_interval * burst

local now_arr = redis.call("TIME")
local now = tonumber(now_arr[1]) * 1000 + math.floor(tonumber(now_arr[2]) / 1000)

local tat = tonumber(redis.call("GET", key))
if not tat then
  tat = now
end
tat = math.max(tat, now)

local new_tat = tat + increment
local allow_at = new_tat - burst_offset
local diff = now - allow_at

local limited = 0
local retry_after = 0
local reset_after = 0
local remaining = 0

if diff < 0 then
  limited = 1
  retry_after = math.ceil(-diff)
  reset_after = math.ceil(tat - now)
  remaining = 0
else
  limited = 0
  reset_after = math.ceil(new_tat - now)
  local ttl = math.max(reset_after, 1000)
  redis.call("SET", key, tostring(new_tat), "PX", ttl)
  local next_diff = now - (new_tat - burst_offset)
  remaining = math.floor(next_diff / emission_interval)
  if remaining < 0 then remaining = 0 end
end

return {limited, remaining, retry_after, reset_after}
`)

// Limiter thực hiện kiểm tra GCRA trên Redis, tự động fail-open khi Redis lỗi.
type Limiter struct {
	rdb     *redis.Client
	log     *slog.Logger
	metrics *platform.Metrics
}

// New tạo Limiter. rdb có thể nil (luôn fail-open, tiện cho unit test không có Redis).
func New(rdb *redis.Client, log *slog.Logger, m *platform.Metrics) *Limiter {
	return &Limiter{rdb: rdb, log: log, metrics: m}
}

// Allow kiểm tra key có được phép đi qua không. Trả (Result, true) khi kiểm tra thành công;
// khi Redis chết trả Allowed=true (fail-open) và ghi metric.
func (l *Limiter) Allow(ctx context.Context, scope, key string, lim Limit) Result {
	if lim.Rate <= 0 || lim.Period <= 0 {
		return Result{Allowed: true}
	}
	burst := max(lim.Burst, 1)
	if l == nil || l.rdb == nil {
		return Result{Allowed: true, Limit: burst, Remaining: burst}
	}
	rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()

	raw, err := gcraScript.Run(rctx, l.rdb, []string{key},
		burst, lim.Rate, lim.Period.Milliseconds(), 1,
	).Int64Slice()
	if err != nil || len(raw) != 4 {
		if l.metrics != nil {
			l.metrics.RateLimitFailOpen.WithLabelValues(scope).Inc()
		}
		if l.log != nil && err != nil {
			l.log.WarnContext(ctx, "ratelimit fail-open", "scope", scope, "err", err, "request_id", httpx.RequestID(ctx))
		}
		return Result{Allowed: true, Limit: burst, Remaining: burst}
	}
	return Result{
		Allowed:    raw[0] == 0,
		Limit:      burst,
		Remaining:  int(raw[1]),
		RetryAfter: time.Duration(raw[2]) * time.Millisecond,
		ResetAfter: time.Duration(raw[3]) * time.Millisecond,
	}
}

// ByIP tạo middleware giới hạn theo IP (key rl:ip:{ip}:{routeTag}).
func (l *Limiter) ByIP(routeTag string, lim Limit) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := ClientIP(r)
			key := "rl:ip:" + ip
			if routeTag != "" {
				key += ":" + routeTag
			}
			res := l.Allow(r.Context(), "ip", key, lim)
			writeHeaders(w, res)
			if !res.Allowed {
				l.recordBlocked("ip", routeTag)
				writeTooMany(w, res)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ByUser tạo middleware giới hạn theo user + route (key rl:u:{uid}:{routeTag}).
// userIDFn lấy user id từ context (đặt sau auth middleware).
func (l *Limiter) ByUser(routeTag string, lim Limit, userIDFn func(context.Context) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uid := userIDFn(r.Context())
			if uid == "" {
				next.ServeHTTP(w, r)
				return
			}
			key := "rl:u:" + uid + ":" + routeTag
			res := l.Allow(r.Context(), "user", key, lim)
			writeHeaders(w, res)
			if !res.Allowed {
				l.recordBlocked("user", routeTag)
				writeTooMany(w, res)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (l *Limiter) recordBlocked(scope, route string) {
	if l != nil && l.metrics != nil {
		l.metrics.RateLimitBlocked.WithLabelValues(scope, route).Inc()
	}
}

func writeHeaders(w http.ResponseWriter, res Result) {
	if res.Limit <= 0 {
		return
	}
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(res.Remaining, 0)))
	if res.ResetAfter > 0 {
		w.Header().Set("X-RateLimit-Reset", strconv.Itoa(int(math.Ceil(res.ResetAfter.Seconds()))))
	}
}

func writeTooMany(w http.ResponseWriter, res Result) {
	retrySec := max(int(math.Ceil(res.RetryAfter.Seconds())), 1)
	w.Header().Set("Retry-After", strconv.Itoa(retrySec))
	httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "quá nhiều yêu cầu, vui lòng thử lại sau")
}

// ClientIP lấy IP thật sau Cloudflare Tunnel (CF-Connecting-IP -> X-Forwarded-For -> RemoteAddr).
func ClientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		if parsed := net.ParseIP(ip); parsed != nil {
			return parsed.String()
		}
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if parsed := net.ParseIP(strings.TrimSpace(first)); parsed != nil {
			return parsed.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}
