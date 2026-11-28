package remoteconfig

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// Store giữ snapshot t_config_dynamic trong RAM (TTL 60s), tự xóa khi nhận inv:config.
type Store struct {
	cache *platform.SnapshotCache[[]Entry]
}

// NewStore tạo Store đọc từ Postgres và cache 60 giây trong RAM.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		cache: platform.NewSnapshotCache(60*time.Second, func(ctx context.Context) ([]Entry, error) {
			rows, err := dbgen.New(pool).ListActiveConfigs(ctx)
			if err != nil {
				return nil, fmt.Errorf("list active configs: %w", err)
			}
			out := make([]Entry, 0, len(rows))
			for _, r := range rows {
				e := Entry{
					Key:     r.ConfigKey,
					Kind:    r.Kind,
					Payload: json.RawMessage(r.Payload),
					Salt:    r.Salt.String,
					Version: r.Version,
				}
				if len(r.Rules) > 0 {
					_ = json.Unmarshal(r.Rules, &e.Rules)
				}
				if len(r.Variants) > 0 {
					_ = json.Unmarshal(r.Variants, &e.Variants)
				}
				out = append(out, e)
			}
			return out, nil
		}),
	}
}

// Invalidate buộc nạp lại ở lần gọi kế tiếp (gọi từ Redis pub/sub inv:config).
func (s *Store) Invalidate() { s.cache.Invalidate() }

// EvaluateFor đánh giá toàn bộ config đang bật cho người chơi.
func (s *Store) EvaluateFor(ctx context.Context, uc UserContext) (EvalResult, error) {
	entries, err := s.cache.Get(ctx)
	if err != nil {
		return EvalResult{}, err
	}
	return Evaluate(entries, uc), nil
}

// RawPayload lấy giá trị payload mặc định của một config_key từ RAM (dùng cho billing.catalog, daily.late_window_hours...).
func (s *Store) RawPayload(ctx context.Context, key string) (json.RawMessage, bool, error) {
	entries, err := s.cache.Get(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, e := range entries {
		if e.Key == key {
			return e.Payload, true, nil
		}
	}
	return nil, false, nil
}
