// Package bootstrap: endpoint GET /v1/bootstrap chạy song song 3 truy vấn nóng + đọc RAM cache.
package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"

	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/puzzlepack"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/syncsvc"
)

const entCacheTTL = 10 * time.Minute

// Params là các tham số bối cảnh từ request /v1/bootstrap.
type Params struct {
	UserID           uuid.UUID
	CountryCode      string
	AppBuild         int32
	Platform         string
	TzOffsetMin      int16
	ClientConfigETag string
}

// EntitlementView là quyền lợi còn hiệu lực trả về cho client.
type EntitlementView struct {
	Key       string     `json:"key"`
	ProductID string     `json:"productId"`
	Status    string     `json:"status"`
	AutoRenew *bool      `json:"autoRenew,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// CosmeticView là vật phẩm làm đẹp đã mở khóa.
type CosmeticView struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	IsEquipped bool   `json:"isEquipped"`
	Source     string `json:"source"`
}

// ConfigBlock mang giá trị remote config + ETag (Values/Experiments bị lược nếu ETag không đổi).
type ConfigBlock struct {
	ETag        string                     `json:"etag"`
	Unchanged   bool                       `json:"unchanged,omitempty"`
	Values      map[string]json.RawMessage `json:"values,omitempty"`
	Experiments map[string]string          `json:"experiments,omitempty"`
}

// Response là payload của GET /v1/bootstrap.
type Response struct {
	Progress     syncsvc.ProgressView      `json:"progress"`
	Wallets      map[string]int32          `json:"wallets"`
	Entitlements []EntitlementView         `json:"entitlements"`
	Cosmetics    []CosmeticView            `json:"cosmetics"`
	Config       ConfigBlock               `json:"config"`
	Packs        []puzzlepack.ManifestItem `json:"packs"`
	Daily        []daily.Puzzle            `json:"daily"`
	ServerTime   time.Time                 `json:"serverTime"`
}

// Service tổng hợp trạng thái người chơi + cấu hình/manifest/daily từ RAM cache.
type Service struct {
	pool    *pgxpool.Pool
	rdb     *redis.Client
	cfg     *remoteconfig.Store
	packs   *puzzlepack.Store
	daily   *daily.Store
	log     *slog.Logger
	metrics *platform.Metrics
	now     func() time.Time
}

// NewService tạo bootstrap.Service.
func NewService(
	pool *pgxpool.Pool,
	rdb *redis.Client,
	cfg *remoteconfig.Store,
	packs *puzzlepack.Store,
	dailyStore *daily.Store,
	log *slog.Logger,
	m *platform.Metrics,
) *Service {
	return &Service{
		pool:    pool,
		rdb:     rdb,
		cfg:     cfg,
		packs:   packs,
		daily:   dailyStore,
		log:     log,
		metrics: m,
		now:     time.Now,
	}
}

// Build chạy song song các truy vấn nóng theo db-design.md mục 7 và ghép dữ liệu RAM cache.
func (s *Service) Build(ctx context.Context, p Params) (Response, error) {
	nowUTC := s.now().UTC()
	q := dbgen.New(s.pool)

	var (
		progRow      dbgen.TUserProgress
		walletRows   []dbgen.ListWalletsRow
		entitlements []EntitlementView
		cosmeticRows []dbgen.ListActiveCosmeticsRow
	)

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		progRow, err = q.GetProgress(gctx, p.UserID)
		if err != nil {
			return fmt.Errorf("get progress: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		var err error
		walletRows, err = q.ListWallets(gctx, p.UserID)
		if err != nil {
			return fmt.Errorf("list wallets: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		var err error
		entitlements, err = s.loadEntitlements(gctx, q, p.UserID)
		if err != nil {
			return fmt.Errorf("load entitlements: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		var err error
		cosmeticRows, err = q.ListActiveCosmetics(gctx, p.UserID)
		if err != nil {
			return fmt.Errorf("list cosmetics: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return Response{}, err
	}

	// Config, pack manifest và daily đọc từ RAM cache (không chạm DB khi ấm).
	evalCfg, err := s.cfg.EvaluateFor(ctx, remoteconfig.UserContext{
		UserID:      p.UserID,
		CountryCode: p.CountryCode,
		AppBuild:    p.AppBuild,
		Platform:    p.Platform,
	})
	if err != nil {
		return Response{}, fmt.Errorf("eval config: %w", err)
	}
	packs, err := s.packs.ForBuild(ctx, p.AppBuild)
	if err != nil {
		return Response{}, fmt.Errorf("list packs: %w", err)
	}
	dailyPuzzles, err := s.daily.UpcomingForBootstrap(ctx, nowUTC, p.TzOffsetMin)
	if err != nil {
		return Response{}, fmt.Errorf("upcoming daily: %w", err)
	}

	wallets := make(map[string]int32, len(walletRows))
	for _, w := range walletRows {
		wallets[w.ItemType] = w.Balance
	}
	cosmetics := make([]CosmeticView, 0, len(cosmeticRows))
	for _, c := range cosmeticRows {
		cosmetics = append(cosmetics, CosmeticView{
			Type:       c.CosmeticType,
			ID:         c.CosmeticID,
			IsEquipped: c.IsEquipped,
			Source:     c.Source,
		})
	}

	cfgBlock := ConfigBlock{
		ETag:        evalCfg.ETag,
		Values:      evalCfg.Values,
		Experiments: evalCfg.Experiments,
	}
	if p.ClientConfigETag != "" && p.ClientConfigETag == evalCfg.ETag {
		cfgBlock.Unchanged = true
		cfgBlock.Values = nil
		cfgBlock.Experiments = nil
	}

	var lastDate daily.Date
	lastDateStr := ""
	if progRow.LastDailyDate.Valid {
		lastDate = daily.DateOf(progRow.LastDailyDate.Time.UTC())
		lastDateStr = lastDate.String()
	}
	liveStreak := daily.Live(progRow.CurrentStreak, lastDate, progRow.FreezeWeekKey.Int32, daily.LocalDate(nowUTC, p.TzOffsetMin))

	progView := syncsvc.ProgressView{
		HighestLevel:    progRow.HighestLevel,
		LevelsCompleted: progRow.LevelsCompleted,
		CurrentStreak:   liveStreak,
		MaxStreak:       progRow.MaxStreak,
		LastDailyDate:   lastDateStr,
		FreezeWeekKey:   progRow.FreezeWeekKey.Int32,
		HintFreeUsed:    progRow.HintFreeUsed,
		SyncVersion:     progRow.SyncVersion,
	}
	if progRow.HintFreeDay.Valid {
		progView.HintFreeDay = daily.DateOf(progRow.HintFreeDay.Time.UTC()).String()
	}
	if progRow.InterstitialLastAt.Valid {
		t := progRow.InterstitialLastAt.Time.UTC()
		progView.InterstitialLastAt = &t
	}

	return Response{
		Progress:     progView,
		Wallets:      wallets,
		Entitlements: entitlements,
		Cosmetics:    cosmetics,
		Config:       cfgBlock,
		Packs:        packs,
		Daily:        dailyPuzzles,
		ServerTime:   nowUTC,
	}, nil
}

// loadEntitlements đọc ent:{uid} từ Redis (TTL 10 phút, fail-open), miss thì đọc partial index Postgres.
func (s *Service) loadEntitlements(ctx context.Context, q *dbgen.Queries, uid uuid.UUID) ([]EntitlementView, error) {
	key := "ent:" + uid.String()
	if s.rdb != nil {
		rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		raw, err := s.rdb.Get(rctx, key).Bytes()
		cancel()
		if err == nil {
			var cached []EntitlementView
			if unmErr := json.Unmarshal(raw, &cached); unmErr == nil {
				// Lọc lại expires_at đề phòng bản cache đã quá hạn giữa TTL 10 phút.
				now := s.now().UTC()
				active := make([]EntitlementView, 0, len(cached))
				for _, e := range cached {
					if e.ExpiresAt == nil || e.ExpiresAt.After(now) {
						active = append(active, e)
					}
				}
				return active, nil
			}
		} else if !errors.Is(err, redis.Nil) && s.metrics != nil {
			s.metrics.RedisErrors.WithLabelValues("ent_get").Inc()
		}
	}

	rows, err := q.ListActiveEntitlements(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]EntitlementView, 0, len(rows))
	for _, r := range rows {
		ev := EntitlementView{
			Key:       r.EntitlementKey,
			ProductID: r.ProductID,
			Status:    r.Status,
		}
		if r.AutoRenew.Valid {
			v := r.AutoRenew.Bool
			ev.AutoRenew = &v
		}
		if r.ExpiresAt.Valid {
			t := r.ExpiresAt.Time.UTC()
			ev.ExpiresAt = &t
		}
		out = append(out, ev)
	}

	if s.rdb != nil {
		if raw, err := json.Marshal(out); err == nil {
			rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
			if err := s.rdb.Set(rctx, key, raw, entCacheTTL).Err(); err != nil && s.metrics != nil {
				s.metrics.RedisErrors.WithLabelValues("ent_set").Inc()
			}
			cancel()
		}
	}
	return out, nil
}
