// Package user: quản lý thiết bị (PUT /v1/device), xóa tài khoản (DELETE /v1/account), gộp tài khoản và xuất GDPR.
package user

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/jobargs"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

var nsMergeWallet = uuid.MustParse("9f3c7e12-8b4d-4d61-a5c2-444444444444")

// ErrDeviceNotFound khi thiết bị không thuộc user gọi API.
var ErrDeviceNotFound = errors.New("user: không tìm thấy thiết bị")

// UpdateDeviceRequest là input của PUT /v1/device.
type UpdateDeviceRequest struct {
	PushToken   *string `json:"pushToken,omitempty"`
	PushEnabled *bool   `json:"pushEnabled,omitempty"`
	Timezone    *string `json:"timezone,omitempty"`
	AppVersion  *string `json:"appVersion,omitempty"`
	AppBuild    *int32  `json:"appBuild,omitempty"`
	OSVersion   *string `json:"osVersion,omitempty"`
	CountryCode *string `json:"countryCode,omitempty"`
	Locale      *string `json:"locale,omitempty"`
}

// DeviceView là thông tin thiết bị trả về (không lộ push_token hay device_hash).
type DeviceView struct {
	ID          uuid.UUID `json:"id"`
	Platform    string    `json:"platform"`
	AppVersion  string    `json:"appVersion"`
	AppBuild    int32     `json:"appBuild"`
	OSVersion   string    `json:"osVersion,omitempty"`
	CountryCode string    `json:"countryCode,omitempty"`
	Locale      string    `json:"locale,omitempty"`
	Timezone    string    `json:"timezone,omitempty"`
	PushEnabled bool      `json:"pushEnabled"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
}

// ExportData là gói dữ liệu cá nhân GDPR (GET /v1/account/export).
type ExportData struct {
	Account      map[string]any   `json:"account"`
	Devices      []DeviceView     `json:"devices"`
	Progress     map[string]any   `json:"progress"`
	Wallets      map[string]int32 `json:"wallets"`
	Cosmetics    []map[string]any `json:"cosmetics"`
	DailyRecords []map[string]any `json:"dailyRecords"`
	Transactions []map[string]any `json:"transactions"`
	ExportedAt   time.Time        `json:"exportedAt"`
}

// Service chứa nghiệp vụ thiết bị, xóa tài khoản, gộp tài khoản và xuất GDPR.
type Service struct {
	pool        *pgxpool.Pool
	rdb         *redis.Client
	river       *river.Client[pgx.Tx]
	apple       auth.AppleClient
	tokenEncKey []byte
	log         *slog.Logger
	metrics     *platform.Metrics
}

// NewService tạo user.Service.
func NewService(
	pool *pgxpool.Pool,
	rdb *redis.Client,
	rc *river.Client[pgx.Tx],
	apple auth.AppleClient,
	tokenEncKey []byte,
	log *slog.Logger,
	m *platform.Metrics,
) *Service {
	cp := make([]byte, len(tokenEncKey))
	copy(cp, tokenEncKey)
	return &Service{
		pool:        pool,
		rdb:         rdb,
		river:       rc,
		apple:       apple,
		tokenEncKey: cp,
		log:         log,
		metrics:     m,
	}
}

// UpdateDevice cập nhật push_token, timezone, app_build cho thiết bị hiện tại.
func (s *Service) UpdateDevice(ctx context.Context, userID, deviceID uuid.UUID, req UpdateDeviceRequest) (DeviceView, error) {
	var row dbgen.UpdateDeviceSettingsRow
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if req.PushToken != nil && *req.PushToken != "" {
			if err := q.ClearPushTokenFromOtherDevices(ctx, dbgen.ClearPushTokenFromOtherDevicesParams{
				PushToken: pgtype.Text{String: *req.PushToken, Valid: true},
				ID:        deviceID,
			}); err != nil {
				return fmt.Errorf("clear stale push token: %w", err)
			}
		}
		var err error
		row, err = q.UpdateDeviceSettings(ctx, dbgen.UpdateDeviceSettingsParams{
			DeviceID:    deviceID,
			UserID:      userID,
			PushToken:   ptrText(req.PushToken),
			PushEnabled: ptrBool(req.PushEnabled),
			Timezone:    ptrText(req.Timezone),
			AppVersion:  ptrText(req.AppVersion),
			AppBuild:    ptrInt4(req.AppBuild),
			OsVersion:   ptrText(req.OSVersion),
			CountryCode: ptrText(req.CountryCode),
			Locale:      ptrText(req.Locale),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDeviceNotFound
		}
		return err
	})
	if err != nil {
		return DeviceView{}, err
	}
	return DeviceView{
		ID:          row.ID,
		Platform:    row.Platform,
		AppVersion:  row.AppVersion,
		AppBuild:    row.AppBuild,
		OSVersion:   row.OsVersion.String,
		CountryCode: row.CountryCode.String,
		Locale:      row.Locale.String,
		Timezone:    row.Timezone.String,
		PushEnabled: row.PushEnabled,
		LastSeenAt:  row.LastSeenAt.Time.UTC(),
	}, nil
}

// RequestDeletion đánh dấu tài khoản pending_deletion, thu hồi phiên và enqueue job xóa (DELETE /v1/account).
func (s *Service) RequestDeletion(ctx context.Context, userID uuid.UUID) error {
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := q.SetAccountStatus(ctx, dbgen.SetAccountStatusParams{
			ID:     userID,
			Status: "pending_deletion",
		}); err != nil {
			return fmt.Errorf("set pending_deletion: %w", err)
		}
		if err := q.RevokeUserSessions(ctx, userID); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		if s.river != nil {
			if _, err := s.river.InsertTx(ctx, tx, jobargs.AccountDeleteArgs{UserID: userID}, nil); err != nil {
				return fmt.Errorf("enqueue delete account: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Sau commit: thu hồi access token ngay và xóa cache entitlement.
	auth.MarkUserRevoked(ctx, s.rdb, s.log, s.metrics, userID)
	auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, userID)
	return nil
}

// ExecuteDelete được river worker gọi: revoke token Sign in with Apple rồi xóa tài khoản
// (dữ liệu chơi CASCADE; t_billing_transaction tự động SET NULL qua FK để ẩn danh sổ cái tài chính).
func (s *Service) ExecuteDelete(ctx context.Context, userID uuid.UUID) error {
	acc, err := dbgen.New(s.pool).GetAccountByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get account: %w", err)
	}

	// Gọi Apple /auth/revoke NGOÀI transaction.
	if len(acc.AppleRefreshTokenEnc) > 0 && s.apple != nil && len(s.tokenEncKey) == 32 {
		rawToken, decErr := auth.DecryptAESGCM(s.tokenEncKey, acc.AppleRefreshTokenEnc)
		if decErr != nil {
			s.log.WarnContext(ctx, "giải mã apple refresh token lỗi khi xóa tài khoản", "user_id", userID, "err", decErr)
		} else if len(rawToken) > 0 {
			if err := s.apple.RevokeRefreshToken(ctx, string(rawToken)); err != nil {
				return fmt.Errorf("revoke apple token: %w", err)
			}
		}
	}

	if err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return dbgen.New(tx).DeleteAccount(ctx, userID)
	}); err != nil {
		return fmt.Errorf("delete account: %w", err)
	}

	auth.MarkUserRevoked(ctx, s.rdb, s.log, s.metrics, userID)
	auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, userID)
	return nil
}

// ExecuteMerge gộp toàn bộ dữ liệu từ tài khoản ẩn danh sourceID vào targetID theo quy tắc backend-architecture mục 8.2.
// Hàm idempotent (chạy lại an toàn khi worker retry) và khóa user theo thứ tự tất định để không deadlock.
func (s *Service) ExecuteMerge(ctx context.Context, sourceID, targetID uuid.UUID) error {
	if sourceID == uuid.Nil || targetID == uuid.Nil || sourceID == targetID {
		return nil
	}
	first, second := sourceID, targetID
	if first.String() > second.String() {
		first, second = second, first
	}

	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)

		// 1. Khóa ví cả hai tài khoản theo thứ tự user_id tăng dần (và bên trong mỗi user theo item_type).
		wFirst, err := q.LockWallets(ctx, first)
		if err != nil {
			return fmt.Errorf("lock wallets first: %w", err)
		}
		wSecond, err := q.LockWallets(ctx, second)
		if err != nil {
			return fmt.Errorf("lock wallets second: %w", err)
		}
		srcWallets := wFirst
		if sourceID == second {
			srcWallets = wSecond
		}

		// Cộng dồn ví nguồn vào ví đích bằng ledger admin_adjust (request_id tất định => idempotent).
		ops := make([]inventory.Op, 0, len(srcWallets))
		for _, w := range srcWallets {
			if w.Balance > 0 {
				ops = append(ops, inventory.Op{
					RequestID: uuid.NewSHA1(nsMergeWallet, []byte(sourceID.String()+":"+w.ItemType)),
					ItemType:  w.ItemType,
					Delta:     w.Balance,
					Reason:    "admin_adjust",
					Source:    "system",
				})
			}
		}
		if len(ops) > 0 {
			if _, _, err := inventory.ApplyOps(ctx, tx, targetID, ops); err != nil {
				return fmt.Errorf("merge wallets: %w", err)
			}
			for _, w := range srcWallets {
				if w.Balance > 0 {
					if err := q.SetWalletBalance(ctx, dbgen.SetWalletBalanceParams{
						UserID:   sourceID,
						ItemType: w.ItemType,
						Balance:  0,
					}); err != nil {
						return fmt.Errorf("zero source wallet: %w", err)
					}
				}
			}
		}

		// 2. Khóa progress theo cùng thứ tự user_id, lấy max.
		pFirst, err := q.LockProgress(ctx, first)
		if err != nil {
			return fmt.Errorf("lock progress first: %w", err)
		}
		pSecond, err := q.LockProgress(ctx, second)
		if err != nil {
			return fmt.Errorf("lock progress second: %w", err)
		}
		srcProg := pFirst
		if sourceID == second {
			srcProg = pSecond
		}
		if err := q.MergeProgress(ctx, dbgen.MergeProgressParams{
			UserID:          targetID,
			HighestLevel:    srcProg.HighestLevel,
			LevelsCompleted: srcProg.LevelsCompleted,
			MaxStreak:       srcProg.MaxStreak,
		}); err != nil {
			return fmt.Errorf("merge progress: %w", err)
		}

		// 3. Cosmetic lấy hợp (không phá theme đang trang bị của target).
		if err := q.MergeCosmetics(ctx, dbgen.MergeCosmeticsParams{
			TargetUserID: targetID,
			SourceUserID: sourceID,
		}); err != nil {
			return fmt.Errorf("merge cosmetics: %w", err)
		}

		// 4. Daily record lấy hợp (trùng ngày giữ bản nhanh hơn), rồi tính lại streak của target.
		if err := q.MergeDailyRecords(ctx, dbgen.MergeDailyRecordsParams{
			TargetUserID: targetID,
			SourceUserID: sourceID,
		}); err != nil {
			return fmt.Errorf("merge daily records: %w", err)
		}
		pgDates, err := q.ListEligibleDailyDates(ctx, targetID)
		if err != nil {
			return fmt.Errorf("list target daily dates: %w", err)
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
			UserID:        targetID,
			CurrentStreak: st.Run,
			MaxStreak:     st.Max,
			LastDailyDate: lastDate,
			FreezeWeekKey: freezeKey,
		}); err != nil {
			return fmt.Errorf("update target streak: %w", err)
		}

		// 5. Gắn lại entitlement từ source sang target (giữ bản mới hơn theo last_signed_date).
		srcEnts, err := q.ListUserEntitlements(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("list source entitlements: %w", err)
		}
		for _, e := range srcEnts {
			_, upErr := q.UpsertEntitlement(ctx, dbgen.UpsertEntitlementParams{
				UserID:                targetID,
				EntitlementKey:        e.EntitlementKey,
				Environment:           e.Environment,
				ProductID:             e.ProductID,
				OriginalTransactionID: e.OriginalTransactionID,
				Status:                e.Status,
				AutoRenew:             e.AutoRenew,
				StartsAt:              e.StartsAt,
				ExpiresAt:             e.ExpiresAt,
				LastSignedDate:        e.LastSignedDate,
			})
			if upErr != nil && !errors.Is(upErr, pgx.ErrNoRows) {
				return fmt.Errorf("reassign entitlement: %w", upErr)
			}
			if err := q.DeleteEntitlementByID(ctx, e.ID); err != nil {
				return fmt.Errorf("delete source entitlement: %w", err)
			}
		}

		// 6. Chuyển toàn bộ thiết bị còn lại sang target, đánh dấu source = merged và thu hồi session.
		if err := q.ReassignAllUserDevices(ctx, dbgen.ReassignAllUserDevicesParams{
			UserID:   sourceID,
			UserID_2: targetID,
		}); err != nil {
			return fmt.Errorf("reassign devices: %w", err)
		}
		if err := q.RevokeUserSessions(ctx, sourceID); err != nil {
			return fmt.Errorf("revoke source sessions: %w", err)
		}
		if err := q.MarkAccountMerged(ctx, dbgen.MarkAccountMergedParams{
			ID:               sourceID,
			MergedIntoUserID: uuid.NullUUID{UUID: targetID, Valid: true},
		}); err != nil {
			return fmt.Errorf("mark merged: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Sau commit: xóa cache Redis.
	auth.MarkUserRevoked(ctx, s.rdb, s.log, s.metrics, sourceID)
	auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, sourceID)
	auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, targetID)
	return nil
}

// ExportData xuất toàn bộ dữ liệu cá nhân của user theo yêu cầu GDPR (không xuất token/secret).
func (s *Service) ExportData(ctx context.Context, userID uuid.UUID) (ExportData, error) {
	q := dbgen.New(s.pool)
	acc, err := q.GetAccountByID(ctx, userID)
	if err != nil {
		return ExportData{}, fmt.Errorf("get account: %w", err)
	}
	prog, err := q.GetProgress(ctx, userID)
	if err != nil {
		return ExportData{}, fmt.Errorf("get progress: %w", err)
	}
	devs, err := q.ListUserDevices(ctx, userID)
	if err != nil {
		return ExportData{}, fmt.Errorf("list devices: %w", err)
	}
	wallets, err := q.ListWallets(ctx, userID)
	if err != nil {
		return ExportData{}, fmt.Errorf("list wallets: %w", err)
	}
	cosmetics, err := q.ListActiveCosmetics(ctx, userID)
	if err != nil {
		return ExportData{}, fmt.Errorf("list cosmetics: %w", err)
	}
	dailies, err := q.ListUserDailyRecords(ctx, userID)
	if err != nil {
		return ExportData{}, fmt.Errorf("list daily records: %w", err)
	}
	txns, err := q.ListUserTransactionsSummary(ctx, uuid.NullUUID{UUID: userID, Valid: true})
	if err != nil {
		return ExportData{}, fmt.Errorf("list transactions: %w", err)
	}

	devViews := make([]DeviceView, 0, len(devs))
	for _, d := range devs {
		devViews = append(devViews, DeviceView{
			ID:          d.ID,
			Platform:    d.Platform,
			AppVersion:  d.AppVersion,
			AppBuild:    d.AppBuild,
			OSVersion:   d.OsVersion.String,
			CountryCode: d.CountryCode.String,
			Locale:      d.Locale.String,
			Timezone:    d.Timezone.String,
			PushEnabled: d.PushEnabled,
			LastSeenAt:  d.LastSeenAt.Time.UTC(),
		})
	}
	wMap := make(map[string]int32, len(wallets))
	for _, w := range wallets {
		wMap[w.ItemType] = w.Balance
	}
	cList := make([]map[string]any, 0, len(cosmetics))
	for _, c := range cosmetics {
		cList = append(cList, map[string]any{
			"type":       c.CosmeticType,
			"id":         c.CosmeticID,
			"isEquipped": c.IsEquipped,
			"source":     c.Source,
			"unlockedAt": c.UnlockedAt.Time.UTC(),
		})
	}
	dList := make([]map[string]any, 0, len(dailies))
	for _, dr := range dailies {
		dList = append(dList, map[string]any{
			"date":              daily.DateOf(dr.PuzzleDate.Time.UTC()).String(),
			"solveMs":           dr.SolveMs,
			"hintsUsed":         dr.HintsUsed,
			"mistakes":          dr.Mistakes,
			"isArchive":         dr.IsArchive,
			"streakEligible":    dr.StreakEligible,
			"clientCompletedAt": dr.ClientCompletedAt.Time.UTC(),
		})
	}
	tList := make([]map[string]any, 0, len(txns))
	for _, tx := range txns {
		tList = append(tList, map[string]any{
			"id":          tx.ID,
			"environment": tx.Environment,
			"kind":        tx.Kind,
			"productId":   tx.ProductID,
			"quantity":    tx.Quantity,
			"priceMilli":  tx.PriceMilli.Int64,
			"currency":    tx.Currency.String,
			"purchasedAt": tx.PurchasedAt.Time.UTC(),
		})
	}

	return ExportData{
		Account: map[string]any{
			"id":          acc.ID,
			"status":      acc.Status,
			"appleLinked": acc.AppleSubID.Valid,
			"createdAt":   acc.CreatedAt.Time.UTC(),
		},
		Devices: devViews,
		Progress: map[string]any{
			"highestLevel":    prog.HighestLevel,
			"levelsCompleted": prog.LevelsCompleted,
			"currentStreak":   prog.CurrentStreak,
			"maxStreak":       prog.MaxStreak,
			"syncVersion":     prog.SyncVersion,
		},
		Wallets:      wMap,
		Cosmetics:    cList,
		DailyRecords: dList,
		Transactions: tList,
		ExportedAt:   time.Now().UTC(),
	}, nil
}

func ptrText(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func ptrBool(p *bool) pgtype.Bool {
	if p == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *p, Valid: true}
}

func ptrInt4(p *int32) pgtype.Int4 {
	if p == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *p, Valid: true}
}
