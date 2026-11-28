// Package httpx: middleware và helper JSON cho net/http.
package httpx

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/goodneighbors/backend/internal/platform"
)

type ctxKey int

const (
	requestIDKey ctxKey = iota
	patternKey
)

// RequestID lấy request id từ context (rỗng nếu không có).
func RequestID(ctx context.Context) string {
	s, _ := ctx.Value(requestIDKey).(string)
	return s
}

// Chain bọc handler theo thứ tự: request id -> recover -> log + metrics -> timeout.
func Chain(h http.Handler, log *slog.Logger, m *platform.Metrics, timeout time.Duration) http.Handler {
	return withRequestID(withRecover(withObserve(withTimeout(capturePattern(h), timeout), log, m), log))
}

// capturePattern: ServeMux chỉ điền r.Pattern vào request nó nhận (bản sao do WithContext tạo),
// nên phải chép ngược ra ngoài cho middleware log/metrics.
func capturePattern(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if p, ok := r.Context().Value(patternKey).(*string); ok {
			*p = r.Pattern
		}
	})
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 64 {
			id = uuid.Must(uuid.NewV7()).String()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func withRecover(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { //nolint:contextcheck // closure dùng r.Context() của chính request
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // so sánh sentinel do net/http panic ra
					panic(v)
				}
				log.ErrorContext(r.Context(), "panic", "panic", v, "request_id", RequestID(r.Context()))
				WriteError(w, http.StatusInternalServerError, "internal", "lỗi máy chủ")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func withObserve(next http.Handler, log *slog.Logger, m *platform.Metrics) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		var route string
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), patternKey, &route)))
		// rỗng = không khớp route nào (404)
		if route == "" {
			route = "unmatched"
		}
		d := time.Since(start)
		m.HTTPRequests.WithLabelValues(r.Method, route, strconv.Itoa(sw.status)).Inc()
		m.HTTPDuration.WithLabelValues(r.Method, route).Observe(d.Seconds())
		if route != "GET /healthz" {
			log.InfoContext(r.Context(), "http", "method", r.Method, "route", route, "status", sw.status,
				"dur_ms", d.Milliseconds(), "request_id", RequestID(r.Context()))
		}
	})
}

func withTimeout(next http.Handler, d time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// WriteJSON ghi body JSON.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError trả lỗi dạng {"error":{"code":"...","message":"..."}}. code là chuỗi máy đọc, ổn định cho client.
func WriteError(w http.ResponseWriter, status int, code, msg string) {
	WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// DecodeJSON đọc body tối đa 1 MiB, cấm field lạ.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
