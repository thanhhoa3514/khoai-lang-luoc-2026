package platform

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

// Kênh Redis pub/sub xóa cache RAM giữa các instance (backend-architecture.md mục 2).
const (
	ChannelInvConfig = "inv:config"
	ChannelInvPack   = "inv:pack"
	ChannelInvDaily  = "inv:daily"
)

// SnapshotCache giữ bản chụp dữ liệu nhỏ (config, manifest, daily) trong RAM kèm TTL (mặc định 60s).
// Dùng singleflight tránh thundering herd khi cache hết hạn hoặc bị Invalidate.
type SnapshotCache[T any] struct {
	ttl    time.Duration
	loader func(context.Context) (T, error)

	mu        sync.RWMutex
	val       T
	expiresAt time.Time
	loaded    bool
	sf        singleflight.Group
}

// NewSnapshotCache tạo cache RAM với ttl và hàm nạp từ DB.
func NewSnapshotCache[T any](ttl time.Duration, loader func(context.Context) (T, error)) *SnapshotCache[T] {
	return &SnapshotCache[T]{ttl: ttl, loader: loader}
}

// Get trả giá trị trong RAM nếu còn hạn; hết hạn thì nạp lại qua singleflight.
// Nếu nạp lỗi nhưng đã có bản cũ, trả bản cũ (graceful degradation).
func (c *SnapshotCache[T]) Get(ctx context.Context) (T, error) {
	c.mu.RLock()
	if c.loaded && time.Now().Before(c.expiresAt) {
		v := c.val
		c.mu.RUnlock()
		return v, nil
	}
	hasStale := c.loaded
	stale := c.val
	c.mu.RUnlock()

	res, err, _ := c.sf.Do("load", func() (any, error) {
		v, err := c.loader(ctx)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.val = v
		c.expiresAt = time.Now().Add(c.ttl)
		c.loaded = true
		c.mu.Unlock()
		return v, nil
	})
	if err != nil {
		if hasStale {
			return stale, nil
		}
		var zero T
		return zero, err
	}
	return res.(T), nil
}

// Invalidate đánh dấu hết hạn để lần Get tiếp theo nạp lại từ Postgres.
func (c *SnapshotCache[T]) Invalidate() {
	c.mu.Lock()
	c.expiresAt = time.Time{}
	c.mu.Unlock()
}

// PublishInvalidation phát tín hiệu xóa cache RAM sang các instance khác. Fail-open khi Redis lỗi.
func PublishInvalidation(ctx context.Context, rdb *redis.Client, log *slog.Logger, m *Metrics, channel string) {
	if rdb == nil {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := rdb.Publish(pctx, channel, "1").Err(); err != nil {
		if m != nil {
			m.RedisErrors.WithLabelValues("publish").Inc()
		}
		if log != nil {
			log.WarnContext(ctx, "publish invalidation lỗi (fail-open)", "channel", channel, "err", err)
		}
	}
}

// SubscribeInvalidations lắng nghe các kênh inv:* từ Redis và gọi callback tương ứng.
// Tự reconnect khi mất kết nối; dừng sạch khi ctx bị hủy (không rò goroutine).
func SubscribeInvalidations(ctx context.Context, rdb *redis.Client, log *slog.Logger, handlers map[string]func()) {
	if rdb == nil || len(handlers) == 0 {
		return
	}
	channels := make([]string, 0, len(handlers))
	for ch := range handlers {
		channels = append(channels, ch)
	}

	backoff := 200 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		ps := rdb.Subscribe(ctx, channels...)
		ch := ps.Channel()
		// Đọc tới khi kênh đóng hoặc ctx hủy
	readLoop:
		for {
			select {
			case <-ctx.Done():
				_ = ps.Close()
				return
			case msg, ok := <-ch:
				if !ok {
					break readLoop
				}
				backoff = 200 * time.Millisecond
				if fn, exists := handlers[msg.Channel]; exists {
					fn()
				}
			}
		}
		_ = ps.Close()
		if ctx.Err() != nil {
			return
		}
		if log != nil {
			log.WarnContext(ctx, "redis pubsub ngắt kết nối, thử lại", "backoff_ms", backoff.Milliseconds())
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}
