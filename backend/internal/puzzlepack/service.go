// Package puzzlepack: cache manifest gói level trong RAM (TTL 60s), xóa tức thì qua inv:pack.
package puzzlepack

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// ManifestItem là thông tin gói level trả về trong /v1/bootstrap.
type ManifestItem struct {
	PackKey          string `json:"packKey"`
	Version          int32  `json:"version"`
	LevelFrom        int32  `json:"levelFrom"`
	LevelTo          int32  `json:"levelTo"`
	URL              string `json:"url"`
	SHA256           string `json:"sha256"`
	SizeBytes        int32  `json:"sizeBytes"`
	GeneratorVersion string `json:"generatorVersion"`
	MinAppBuild      int32  `json:"minAppBuild"`
}

// Store cache danh sách bản manifest đang publish trong RAM (60s).
type Store struct {
	cdnBase string
	cache   *platform.SnapshotCache[[]ManifestItem]
}

// NewStore tạo Store cho manifest gói level.
func NewStore(pool *pgxpool.Pool, cdnBase string) *Store {
	base := strings.TrimRight(cdnBase, "/")
	return &Store{
		cdnBase: base,
		cache: platform.NewSnapshotCache(60*time.Second, func(ctx context.Context) ([]ManifestItem, error) {
			rows, err := dbgen.New(pool).ListPublishedPacks(ctx)
			if err != nil {
				return nil, fmt.Errorf("list published packs: %w", err)
			}
			out := make([]ManifestItem, 0, len(rows))
			for _, r := range rows {
				out = append(out, ManifestItem{
					PackKey:          r.PackKey,
					Version:          r.Version,
					LevelFrom:        r.LevelFrom,
					LevelTo:          r.LevelTo,
					URL:              base + "/" + strings.TrimLeft(r.R2Key, "/"),
					SHA256:           strings.TrimSpace(r.Sha256),
					SizeBytes:        r.SizeBytes,
					GeneratorVersion: r.GeneratorVersion,
					MinAppBuild:      r.MinAppBuild,
				})
			}
			return out, nil
		}),
	}
}

// Invalidate xóa cache RAM ngay (gọi khi nhận inv:pack để rollback trong ~1 giây).
func (s *Store) Invalidate() { s.cache.Invalidate() }

// ForBuild trả các gói level tương thích với appBuild (min_app_build <= appBuild).
func (s *Store) ForBuild(ctx context.Context, appBuild int32) ([]ManifestItem, error) {
	all, err := s.cache.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ManifestItem, 0, len(all))
	for _, it := range all {
		if appBuild <= 0 || it.MinAppBuild <= appBuild {
			out = append(out, it)
		}
	}
	return out, nil
}
