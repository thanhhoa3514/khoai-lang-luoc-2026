package ratelimit

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/platform"
)

func TestClientIP(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		cf     string
		xff    string
		remote string
		want   string
	}{
		{"cloudflare ưu tiên cao nhất", "203.0.113.9", "10.0.0.1, 10.0.0.2", "127.0.0.1:4321", "203.0.113.9"},
		{"xff khi không có CF", "", "198.51.100.4, 10.0.0.2", "127.0.0.1:4321", "198.51.100.4"},
		{"fallback remoteAddr bỏ port", "", "", "192.0.2.7:55555", "192.0.2.7"},
		{"ipv6", "2001:db8::1", "", "[::1]:8080", "2001:db8::1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			req.RemoteAddr = tc.remote
			if tc.cf != "" {
				req.Header.Set("CF-Connecting-IP", tc.cf)
			}
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if got := ClientIP(req); got != tc.want {
				t.Fatalf("ClientIP = %q, muốn %q", got, tc.want)
			}
		})
	}
}

func TestLimiterFailOpenWhenRedisDown(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())

	// Trỏ Redis vào cổng không mở để ép lỗi kết nối.
	rdb := redis.NewClient(&redis.Options{
		Addr:         "127.0.0.1:1",
		DialTimeout:  50 * time.Millisecond,
		ReadTimeout:  50 * time.Millisecond,
		WriteTimeout: 50 * time.Millisecond,
		MaxRetries:   0,
	})
	defer func() { _ = rdb.Close() }()

	m := platform.NewMetrics("test")
	lim := New(rdb, slog.New(slog.NewTextHandler(io.Discard, nil)), m)

	res := lim.Allow(context.Background(), "ip", "rl:ip:1.2.3.4", Limit{Rate: 1, Burst: 1, Period: time.Minute})
	if !res.Allowed {
		t.Fatal("rate limit phải fail-open khi Redis chết")
	}

	called := false
	h := lim.ByIP("test", Limit{Rate: 1, Burst: 1, Period: time.Minute})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("middleware phải cho qua khi Redis chết: called=%v status=%d", called, rec.Code)
	}
}
