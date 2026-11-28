package platform

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// Metrics gom các metric dùng chung. Registry riêng để test không đụng global.
type Metrics struct {
	Registry           *prometheus.Registry
	HTTPRequests       *prometheus.CounterVec
	HTTPDuration       *prometheus.HistogramVec
	RateLimitBlocked   *prometheus.CounterVec
	RateLimitFailOpen  *prometheus.CounterVec
	RedisErrors        *prometheus.CounterVec
	WebhookEvents      *prometheus.CounterVec
	LedgerForgiven     *prometheus.CounterVec
	DailyRemainingDays prometheus.Gauge
}

// NewMetrics tạo registry kèm metric Go runtime + process.
func NewMetrics(role string) *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	constLabels := prometheus.Labels{"role": role}
	m := &Metrics{
		Registry: reg,
		HTTPRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gn_http_requests_total", Help: "Số request HTTP.",
			ConstLabels: constLabels,
		}, []string{"method", "route", "code"}),
		HTTPDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "gn_http_request_duration_seconds", Help: "Thời gian xử lý request.",
			ConstLabels: constLabels,
			Buckets:     []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		}, []string{"method", "route"}),
		RateLimitBlocked: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gn_ratelimit_blocked_total", Help: "Số request bị chặn bởi rate limit.",
			ConstLabels: constLabels,
		}, []string{"scope", "route"}),
		RateLimitFailOpen: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gn_ratelimit_failopen_total", Help: "Số lần rate limit fail-open vì Redis lỗi.",
			ConstLabels: constLabels,
		}, []string{"scope"}),
		RedisErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gn_redis_errors_total", Help: "Số lỗi Redis (fail-open).",
			ConstLabels: constLabels,
		}, []string{"op"}),
		WebhookEvents: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gn_billing_webhook_events_total", Help: "Số webhook billing theo loại và kết quả.",
			ConstLabels: constLabels,
		}, []string{"type", "status"}),
		LedgerForgiven: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gn_inventory_ledger_forgiven_total", Help: "Số thao tác vật phẩm offline bị kẹp về 0 (tha thứ).",
			ConstLabels: constLabels,
		}, []string{"item_type"}),
		DailyRemainingDays: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gn_daily_remaining_days", Help: "Số ngày đề Daily còn sẵn từ hôm nay.",
			ConstLabels: constLabels,
		}),
	}
	reg.MustRegister(
		m.HTTPRequests,
		m.HTTPDuration,
		m.RateLimitBlocked,
		m.RateLimitFailOpen,
		m.RedisErrors,
		m.WebhookEvents,
		m.LedgerForgiven,
		m.DailyRemainingDays,
	)
	return m
}

// RegisterPool xuất trạng thái pgxpool (pool cạn = dấu hiệu transaction dài hoặc thiếu kết nối).
func (m *Metrics) RegisterPool(pool *pgxpool.Pool) {
	gauge := func(name, help string, f func(*pgxpool.Stat) float64) prometheus.GaugeFunc {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 { return f(pool.Stat()) })
	}
	m.Registry.MustRegister(
		gauge("gn_pgxpool_acquired_conns", "Kết nối đang dùng.", func(s *pgxpool.Stat) float64 { return float64(s.AcquiredConns()) }),
		gauge("gn_pgxpool_idle_conns", "Kết nối rảnh.", func(s *pgxpool.Stat) float64 { return float64(s.IdleConns()) }),
		gauge("gn_pgxpool_max_conns", "Giới hạn kết nối.", func(s *pgxpool.Stat) float64 { return float64(s.MaxConns()) }),
		gauge("gn_pgxpool_empty_acquire_total", "Số lần phải chờ vì pool hết kết nối.", func(s *pgxpool.Stat) float64 { return float64(s.EmptyAcquireCount()) }),
	)
}
