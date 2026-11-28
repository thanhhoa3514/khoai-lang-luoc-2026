// Package syncsvc: đồng bộ offline hợp nhất (POST /v1/sync) gồm inventory, progress và daily.
package syncsvc

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

const (
	defaultLateWindowHours = 72
	maxInventoryOps        = 200
	maxDailyResults        = 31
	idemTTL                = 24 * time.Hour
)

// Sentinel errors cho /v1/sync.
var (
	ErrSyncConflict = errors.New("sync: xung đột sync_version")
	ErrInvalidOp    = errors.New("sync: thao tác vật phẩm không hợp lệ")
)

// Request là payload của POST /v1/sync.
type Request struct {
	RequestID    string           `json:"requestId,omitempty"`
	TzOffsetMin  int16            `json:"tzOffsetMin"`
	InventoryOps []InventoryOpReq `json:"inventoryOps,omitempty"`
	Progress     *ProgressSyncReq `json:"progress,omitempty"`
	DailyResults []DailyResultReq `json:"dailyResults,omitempty"`
}

// InventoryOpReq là một op vật phẩm do client sinh offline.
type InventoryOpReq struct {
	RequestID       uuid.UUID  `json:"requestId"`
	ItemType        string     `json:"itemType"`
	Delta           int32      `json:"delta"`
	Reason          string     `json:"reason"` // chỉ cho phép "use" hoặc "reward" từ client
	LevelRef        string     `json:"levelRef,omitempty"`
	ClientCreatedAt *time.Time `json:"clientCreatedAt,omitempty"`
}

// ProgressSyncReq là cập nhật tiến độ kèm optimistic lock sync_version.
type ProgressSyncReq struct {
	ExpectedSyncVersion *int64     `json:"expectedSyncVersion,omitempty"`
	HighestLevel        int32      `json:"highestLevel"`
	LevelsCompleted     int32      `json:"levelsCompleted"`
	HintFreeDay         string     `json:"hintFreeDay,omitempty"` // YYYY-MM-DD
	HintFreeUsed        int16      `json:"hintFreeUsed,omitempty"`
	InterstitialLastAt  *time.Time `json:"interstitialLastAt,omitempty"`
}

// DailyResultReq là một kết quả giải Daily offline/online.
type DailyResultReq struct {
	PuzzleDate        string    `json:"puzzleDate"` // YYYY-MM-DD
	SolveMs           int32     `json:"solveMs"`
	HintsUsed         int16     `json:"hintsUsed"`
	Mistakes          int16     `json:"mistakes"`
	IsArchive         bool      `json:"isArchive"`
	TzOffsetMin       int16     `json:"tzOffsetMin"`
	ClientCompletedAt time.Time `json:"clientCompletedAt"`
	SolutionHash      string    `json:"solutionHash,omitempty"`
}

// ProgressView là trạng thái tiến độ chuẩn trả về client (CurrentStreak đã tính theo ngày địa phương).
type ProgressView struct {
	HighestLevel       int32      `json:"highestLevel"`
	LevelsCompleted    int32      `json:"levelsCompleted"`
	CurrentStreak      int32      `json:"currentStreak"`
	MaxStreak          int32      `json:"maxStreak"`
	LastDailyDate      string     `json:"lastDailyDate,omitempty"`
	FreezeWeekKey      int32      `json:"freezeWeekKey,omitempty"`
	HintFreeDay        string     `json:"hintFreeDay,omitempty"`
	HintFreeUsed       int16      `json:"hintFreeUsed"`
	InterstitialLastAt *time.Time `json:"interstitialLastAt,omitempty"`
	SyncVersion        int64      `json:"syncVersion"`
}

// InventoryOpResult là kết quả từng op vật phẩm.
type InventoryOpResult struct {
	RequestID    uuid.UUID `json:"requestId"`
	Replayed     bool      `json:"replayed"`
	DeltaApplied int32     `json:"deltaApplied"`
}

// DailyResultAck là kết quả tiếp nhận từng bản ghi Daily.
type DailyResultAck struct {
	PuzzleDate     string `json:"puzzleDate"`
	Accepted       bool   `json:"accepted"`
	Replayed       bool   `json:"replayed,omitempty"`
	StreakEligible bool   `json:"streakEligible,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// WeeklyRewardGrant báo cho client biết các phần quà tuần Daily vừa được server tự cấp trong lần sync này.
type WeeklyRewardGrant struct {
	WeekRef  string `json:"weekRef"` // "W202648"
	ItemType string `json:"itemType"`
	Qty      int32  `json:"qty"`
}

// Response là trạng thái chuẩn sau khi đồng bộ.
type Response struct {
	Wallets          map[string]int32    `json:"wallets"`
	Progress         ProgressView        `json:"progress"`
	InventoryResults []InventoryOpResult `json:"inventoryResults"`
	DailyResults     []DailyResultAck    `json:"dailyResults"`
	WeeklyRewards    []WeeklyRewardGrant `json:"weeklyRewards,omitempty"`
	ServerTime       time.Time           `json:"serverTime"`
}

// ConflictError mang theo trạng thái chuẩn hiện tại khi xảy ra xung đột sync_version.
type ConflictError struct {
	Current ProgressView
}

func (e *ConflictError) Error() string { return ErrSyncConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrSyncConflict }

// Service xử lý POST /v1/sync trong một transaction tuân thủ thứ tự khóa:
// wallet (ORDER BY item_type) -> ledger -> progress -> daily_record.
type Service struct {
	pool    *pgxpool.Pool
	rdb     *redis.Client
	cfg     *remoteconfig.Store
	log     *slog.Logger
	metrics *platform.Metrics
	now     func() time.Time
}

// NewService khởi tạo syncsvc.Service.
func NewService(pool *pgxpool.Pool, rdb *redis.Client, cfg *remoteconfig.Store, log *slog.Logger, m *platform.Metrics) *Service {
	return &Service{
		pool:    pool,
		rdb:     rdb,
		cfg:     cfg,
		log:     log,
		metrics: m,
		now:     time.Now,
	}
}

// WithClock đặt hàm lấy giờ (tiện cho test tất định).
func (s *Service) WithClock(fn func() time.Time) *Service {
	if fn != nil {
		s.now = fn
	}
	return s
}

// Sync thực hiện đồng bộ lô offline trong một transaction duy nhất.
func (s *Service) Sync(ctx context.Context, userID, deviceID uuid.UUID, req Request) (Response, error) {
	if req.RequestID != "" {
		if cached, ok := s.getIdemCache(ctx, userID, req.RequestID); ok {
			return cached, nil
		}
	}

	nowUTC := s.now().UTC()
	lateWindow := s.lateWindow(ctx)
	rewardCfg := loadLevelRewards(ctx, s.cfg)
	weeklyCfg := loadWeeklyDailyReward(ctx, s.cfg)
	streakMilestones := loadStreakMilestones(ctx, s.cfg, s.log)

	if len(req.InventoryOps) > maxInventoryOps {
		return Response{}, fmt.Errorf("%w: vượt quá %d thao tác vật phẩm", ErrInvalidOp, maxInventoryOps)
	}

	var hintFreeDate pgtype.Date
	if req.Progress != nil && req.Progress.HintFreeDay != "" {
		d, err := daily.ParseDate(req.Progress.HintFreeDay)
		if err != nil {
			return Response{}, fmt.Errorf("%w: hintFreeDay không hợp lệ", ErrInvalidOp)
		}
		hintFreeDate = pgtype.Date{Time: d.Time(), Valid: true}
	}

	type statToPush struct {
		date    string
		solveMs int32
	}

	var (
		invResults    []inventory.Result
		wallets       map[string]int32
		prog          dbgen.TUserProgress
		dailyAcks     []DailyResultAck
		weeklyGranted []WeeklyRewardGrant
		statsToPush   []statToPush
		forgivenItems []string
	)

	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		// Reset slice trong trường hợp InTx retry do deadlock/lock_timeout.
		dailyAcks = make([]DailyResultAck, 0, len(req.DailyResults))
		weeklyGranted = weeklyGranted[:0]
		statsToPush = statsToPush[:0]
		forgivenItems = forgivenItems[:0]

		// 1. Khóa wallet TRƯỚC (ORDER BY item_type) đúng thứ tự khóa toàn hệ thống.
		if _, err := q.LockWallets(ctx, userID); err != nil {
			return fmt.Errorf("lock wallets: %w", err)
		}

		// Đọc snapshot progress (SELECT thường, không FOR UPDATE) để đối chiếu tiến độ cho quà theo level.
		curProg, err := q.GetProgress(ctx, userID)
		if err != nil {
			return fmt.Errorf("get progress: %w", err)
		}
		effectiveHighest := curProg.HighestLevel
		if req.Progress != nil && req.Progress.HighestLevel > effectiveHighest {
			effectiveHighest = req.Progress.HighestLevel
		}
		ops, err := buildInventoryOps(userID, req.InventoryOps, deviceID, effectiveHighest, rewardCfg)
		if err != nil {
			return err
		}

		// 2. Ghi ledger & cập nhật wallet.
		invResults, wallets, err = inventory.ApplyOps(ctx, tx, userID, ops)
		if err != nil {
			return err
		}
		for i, r := range invResults {
			if !r.Replayed && r.DeltaApplied != ops[i].Delta {
				forgivenItems = append(forgivenItems, ops[i].ItemType)
			}
		}

		// 3. Khóa progress và cập nhật tiến độ kèm optimistic lock sync_version.
		prog, err = q.LockProgress(ctx, userID)
		if err != nil {
			return fmt.Errorf("lock progress: %w", err)
		}
		if req.Progress != nil {
			if req.Progress.ExpectedSyncVersion != nil && *req.Progress.ExpectedSyncVersion != prog.SyncVersion {
				return &ConflictError{Current: toProgressView(prog, nowUTC, req.TzOffsetMin)}
			}
			var interstitial pgtype.Timestamptz
			if req.Progress.InterstitialLastAt != nil {
				interstitial = pgtype.Timestamptz{Time: req.Progress.InterstitialLastAt.UTC(), Valid: true}
			}
			// Gợi ý bậc 1 cho Plus: bỏ qua cập nhật hint_free_used khi user đang có entitlement plus còn hiệu lực.
			syncHintDay := hintFreeDate
			syncHintUsed := max(req.Progress.HintFreeUsed, 0)
			if syncHintDay.Valid {
				hasPlus, plusErr := q.HasActiveEntitlement(ctx, dbgen.HasActiveEntitlementParams{
					UserID:         userID,
					EntitlementKey: "plus",
				})
				if plusErr != nil {
					return fmt.Errorf("check plus entitlement: %w", plusErr)
				}
				if hasPlus {
					syncHintDay = pgtype.Date{}
					syncHintUsed = 0
				}
			}
			prog, err = q.UpdateProgressSync(ctx, dbgen.UpdateProgressSyncParams{
				UserID:              userID,
				ExpectedSyncVersion: prog.SyncVersion,
				HighestLevel:        max(req.Progress.HighestLevel, 0),
				LevelsCompleted:     max(req.Progress.LevelsCompleted, 0),
				HintFreeDay:         syncHintDay,
				HintFreeUsed:        syncHintUsed,
				InterstitialLastAt:  interstitial,
			})
			if err != nil {
				return fmt.Errorf("update progress: %w", err)
			}
			// Mở cosmetic thưởng theo mốc level (ví dụ L50 => theme_neighborhood_1), idempotent.
			for _, cr := range rewardCfg.UnlockedCosmetics(prog.HighestLevel) {
				if err := q.GrantCosmetic(ctx, dbgen.GrantCosmeticParams{
					UserID:       userID,
					CosmeticType: cr.CosmeticType,
					CosmeticID:   cr.CosmeticID,
					Source:       "reward",
				}); err != nil {
					return fmt.Errorf("grant level cosmetic: %w", err)
				}
			}
		}

		// 4. Daily: chèn record ON CONFLICT DO NOTHING, tính lại streak từ lịch sử và cập nhật cache progress.
		utcMax := daily.DateOf(nowUTC).AddDays(1)
		needRecompute := false
		touchedWeeks := make(map[int32]bool)
		for _, item := range req.DailyResults {
			d, parseErr := daily.ParseDate(item.PuzzleDate)
			if parseErr != nil {
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: item.PuzzleDate, Accepted: false, Reason: "invalid_date"})
				continue
			}
			if d.Time().After(utcMax.Time()) {
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: d.String(), Accepted: false, Reason: "future_date"})
				continue
			}
			if item.SolveMs <= 0 || item.HintsUsed < 0 || item.Mistakes < 0 || item.TzOffsetMin < -720 || item.TzOffsetMin > 840 {
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: d.String(), Accepted: false, Reason: "invalid_fields"})
				continue
			}
			puz, puzErr := q.GetDailyPuzzle(ctx, pgtype.Date{Time: d.Time(), Valid: true})
			if errors.Is(puzErr, pgx.ErrNoRows) {
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: d.String(), Accepted: false, Reason: "puzzle_not_found"})
				continue
			}
			if puzErr != nil {
				return fmt.Errorf("get daily puzzle: %w", puzErr)
			}
			if item.SolutionHash != "" && !strings.EqualFold(strings.TrimSpace(item.SolutionHash), strings.TrimSpace(puz.SolutionHash)) {
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: d.String(), Accepted: false, Reason: "invalid_solution"})
				continue
			}

			eligible := daily.IsStreakEligible(d, item.IsArchive, item.TzOffsetMin, item.ClientCompletedAt, nowUTC, lateWindow)
			_, insErr := q.InsertDailyRecord(ctx, dbgen.InsertDailyRecordParams{
				UserID:            userID,
				PuzzleDate:        pgtype.Date{Time: d.Time(), Valid: true},
				SolveMs:           item.SolveMs,
				HintsUsed:         item.HintsUsed,
				Mistakes:          item.Mistakes,
				IsArchive:         item.IsArchive,
				StreakEligible:    eligible,
				TzOffsetMin:       item.TzOffsetMin,
				ClientCompletedAt: pgtype.Timestamptz{Time: item.ClientCompletedAt.UTC(), Valid: true},
				DeviceID:          uuid.NullUUID{UUID: deviceID, Valid: deviceID != uuid.Nil},
			})
			switch {
			case errors.Is(insErr, pgx.ErrNoRows):
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: d.String(), Accepted: true, Replayed: true, StreakEligible: eligible})
			case insErr != nil:
				return fmt.Errorf("insert daily record: %w", insErr)
			default:
				dailyAcks = append(dailyAcks, DailyResultAck{PuzzleDate: d.String(), Accepted: true, StreakEligible: eligible})
				if eligible {
					needRecompute = true
					touchedWeeks[d.WeekKey()] = true
				}
				if !item.IsArchive {
					statsToPush = append(statsToPush, statToPush{date: d.String(), solveMs: item.SolveMs})
				}
			}
		}

		if needRecompute {
			pgDates, err := q.ListEligibleDailyDates(ctx, userID)
			if err != nil {
				return fmt.Errorf("list eligible daily dates: %w", err)
			}
			dates := make([]daily.Date, 0, len(pgDates))
			for _, pd := range pgDates {
				if pd.Valid {
					dates = append(dates, daily.DateOf(pd.Time.UTC()))
				}
			}
			st := daily.Compute(dates)
			var lastDate pgtype.Date
			if !st.LastDate.IsZero() {
				lastDate = pgtype.Date{Time: st.LastDate.Time(), Valid: true}
			}
			var freezeKey pgtype.Int4
			if st.FreezeWeekKey != 0 {
				freezeKey = pgtype.Int4{Int32: st.FreezeWeekKey, Valid: true}
			}
			if err := q.UpdateProgressStreak(ctx, dbgen.UpdateProgressStreakParams{
				UserID:        userID,
				CurrentStreak: st.Run,
				MaxStreak:     st.Max,
				LastDailyDate: lastDate,
				FreezeWeekKey: freezeKey,
			}); err != nil {
				return fmt.Errorf("update streak: %w", err)
			}
			prog.CurrentStreak = st.Run
			if st.Max > prog.MaxStreak {
				prog.MaxStreak = st.Max
			}
			if st.Run > prog.MaxStreak {
				prog.MaxStreak = st.Run
			}
			prog.LastDailyDate = lastDate
			prog.FreezeWeekKey = freezeKey

			// Quà mốc streak (design/06-daily-share-streak.md): cấp cosmetic khi max_streak chạm mốc (idempotent nhờ PK).
			for _, sm := range UnlockedStreakCosmetics(prog.MaxStreak, streakMilestones) {
				if err := q.GrantCosmetic(ctx, dbgen.GrantCosmeticParams{
					UserID:       userID,
					CosmeticType: sm.CosmeticType,
					CosmeticID:   sm.CosmeticID,
					Source:       "reward",
				}); err != nil {
					return fmt.Errorf("grant streak milestone cosmetic: %w", err)
				}
			}

			// Quà tuần Daily (02-item-economy.md): >= 5 bản ghi streak_eligible trong một tuần ISO => tự cấp +1 hint.
			// Ví đã được khóa sẵn theo ORDER BY item_type từ bước 1 => không phá thứ tự khóa.
			if weeklyOps := BuildWeeklyRewardOps(userID, dates, touchedWeeks, weeklyCfg); len(weeklyOps) > 0 {
				wRes, nextWallets, err := inventory.ApplyOps(ctx, tx, userID, weeklyOps)
				if err != nil {
					return fmt.Errorf("apply weekly daily rewards: %w", err)
				}
				wallets = nextWallets
				for i, r := range wRes {
					if !r.Replayed && r.DeltaApplied > 0 {
						weeklyGranted = append(weeklyGranted, WeeklyRewardGrant{
							WeekRef:  weeklyOps[i].LevelRef,
							ItemType: weeklyOps[i].ItemType,
							Qty:      r.DeltaApplied,
						})
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return Response{}, err
	}

	// Sau commit: cập nhật metric, đẩy ZSET dstat:{date} và ghi cache idempotency (tất cả fail-open).
	if s.metrics != nil {
		for _, it := range forgivenItems {
			s.metrics.LedgerForgiven.WithLabelValues(it).Inc()
		}
	}
	for _, st := range statsToPush {
		daily.RecordSolveStat(ctx, s.rdb, s.log, s.metrics, st.date, userID, st.solveMs)
	}

	outInv := make([]InventoryOpResult, 0, len(invResults))
	for _, r := range invResults {
		outInv = append(outInv, InventoryOpResult{
			RequestID:    r.RequestID,
			Replayed:     r.Replayed,
			DeltaApplied: r.DeltaApplied,
		})
	}
	resp := Response{
		Wallets:          wallets,
		Progress:         toProgressView(prog, nowUTC, req.TzOffsetMin),
		InventoryResults: outInv,
		DailyResults:     dailyAcks,
		WeeklyRewards:    weeklyGranted,
		ServerTime:       nowUTC,
	}
	if req.RequestID != "" {
		s.setIdemCache(ctx, userID, req.RequestID, resp)
	}
	return resp, nil
}

func buildInventoryOps(userID uuid.UUID, reqs []InventoryOpReq, deviceID uuid.UUID, effectiveHighest int32, rewardCfg LevelRewardConfig) ([]inventory.Op, error) {
	sorted := slices.Clone(reqs)
	slices.SortStableFunc(sorted, func(a, b InventoryOpReq) int {
		var ta, tb int64
		if a.ClientCreatedAt != nil {
			ta = a.ClientCreatedAt.UnixNano()
		}
		if b.ClientCreatedAt != nil {
			tb = b.ClientCreatedAt.UnixNano()
		}
		return cmp.Compare(ta, tb)
	})
	ops := make([]inventory.Op, 0, len(sorted))
	for _, r := range sorted {
		if r.Delta == 0 {
			return nil, fmt.Errorf("%w: delta = 0", ErrInvalidOp)
		}
		reqID := r.RequestID
		// Client chỉ được gửi lý do "use" (delta < 0) hoặc "reward" (phải khớp levels.rewards và tiến độ).
		switch r.Reason {
		case "use":
			if reqID == uuid.Nil || r.Delta > 0 {
				return nil, fmt.Errorf("%w: lý do use phải có requestId và delta < 0", ErrInvalidOp)
			}
		case "reward":
			canonID, err := validateLevelRewardOp(userID, r, effectiveHighest, rewardCfg)
			if err != nil {
				return nil, err
			}
			// Dùng UUIDv5(user_id, "level_reward:L<n>") để uq_ledger_request luôn chặn cộng trùng.
			reqID = canonID
		default:
			return nil, fmt.Errorf("%w: reason %q không hợp lệ cho client sync", ErrInvalidOp, r.Reason)
		}
		ops = append(ops, inventory.Op{
			RequestID:       reqID,
			ItemType:        r.ItemType,
			Delta:           r.Delta,
			Reason:          r.Reason,
			Source:          "offline_sync",
			DeviceID:        uuid.NullUUID{UUID: deviceID, Valid: deviceID != uuid.Nil},
			LevelRef:        r.LevelRef,
			ClientCreatedAt: r.ClientCreatedAt,
		})
	}
	return ops, nil
}

func (s *Service) lateWindow(ctx context.Context) time.Duration {
	if s.cfg == nil {
		return defaultLateWindowHours * time.Hour
	}
	raw, ok, err := s.cfg.RawPayload(ctx, "daily.late_window_hours")
	if err != nil || !ok {
		return defaultLateWindowHours * time.Hour
	}
	var hours int
	if err := json.Unmarshal(raw, &hours); err == nil && hours > 0 && hours <= 168 {
		return time.Duration(hours) * time.Hour
	}
	var obj struct {
		Hours int `json:"hours"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.Hours > 0 && obj.Hours <= 168 {
		return time.Duration(obj.Hours) * time.Hour
	}
	return defaultLateWindowHours * time.Hour
}

func toProgressView(p dbgen.TUserProgress, nowUTC time.Time, tzOffsetMin int16) ProgressView {
	var lastDate daily.Date
	lastDateStr := ""
	if p.LastDailyDate.Valid {
		lastDate = daily.DateOf(p.LastDailyDate.Time.UTC())
		lastDateStr = lastDate.String()
	}
	localToday := daily.LocalDate(nowUTC, tzOffsetMin)
	liveStreak := daily.Live(p.CurrentStreak, lastDate, p.FreezeWeekKey.Int32, localToday)

	v := ProgressView{
		HighestLevel:    p.HighestLevel,
		LevelsCompleted: p.LevelsCompleted,
		CurrentStreak:   liveStreak,
		MaxStreak:       p.MaxStreak,
		LastDailyDate:   lastDateStr,
		FreezeWeekKey:   p.FreezeWeekKey.Int32,
		HintFreeUsed:    p.HintFreeUsed,
		SyncVersion:     p.SyncVersion,
	}
	if p.HintFreeDay.Valid {
		v.HintFreeDay = daily.DateOf(p.HintFreeDay.Time.UTC()).String()
	}
	if p.InterstitialLastAt.Valid {
		t := p.InterstitialLastAt.Time.UTC()
		v.InterstitialLastAt = &t
	}
	return v
}

func (s *Service) getIdemCache(ctx context.Context, uid uuid.UUID, reqID string) (Response, bool) {
	if s.rdb == nil {
		return Response{}, false
	}
	rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	data, err := s.rdb.Get(rctx, idemKey(uid, reqID)).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) && s.metrics != nil {
			s.metrics.RedisErrors.WithLabelValues("idem_get").Inc()
		}
		return Response{}, false
	}
	var res Response
	if err := json.Unmarshal(data, &res); err != nil {
		return Response{}, false
	}
	return res, true
}

func (s *Service) setIdemCache(ctx context.Context, uid uuid.UUID, reqID string, res Response) {
	if s.rdb == nil {
		return
	}
	data, err := json.Marshal(res)
	if err != nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err := s.rdb.Set(rctx, idemKey(uid, reqID), data, idemTTL).Err(); err != nil && s.metrics != nil {
		s.metrics.RedisErrors.WithLabelValues("idem_set").Inc()
	}
}

func idemKey(uid uuid.UUID, reqID string) string {
	return "idem:" + uid.String() + ":" + reqID
}
