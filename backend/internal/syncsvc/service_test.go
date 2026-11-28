package syncsvc_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/syncsvc"
	"github.com/goodneighbors/backend/internal/testutil"
)

func TestSyncWeeklyRewardAndPlusTier1Bypass(t *testing.T) {
	pool := testutil.StartPostgres(t)
	ctx := context.Background()
	q := dbgen.New(pool)

	acc, err := q.CreateAccount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateProgress(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if err := q.EnsureWallets(ctx, dbgen.EnsureWalletsParams{UserID: acc.ID, ItemTypes: inventory.ItemTypes}); err != nil {
		t.Fatal(err)
	}

	// Nạp 7 đề Daily liên tiếp (22/11 -> 28/11/2026) để kiểm tra cả quà tuần (tuần 202648: 23..28/11) và mốc streak 7 ngày.
	sha := strings.Repeat("b", 64)
	for day := 22; day <= 28; day++ {
		d := daily.NewDate(2026, time.November, day)
		if err := q.UpsertDailyPuzzle(ctx, dbgen.UpsertDailyPuzzleParams{
			PuzzleDate:       pgtype.Date{Time: d.Time(), Valid: true},
			Seed:             int64(day),
			GeneratorVersion: "1.0.0",
			Difficulty:       30,
			MaxTechnique:     2,
			GridRows:         3,
			GridCols:         3,
			Puzzle:           json.RawMessage(`{}`),
			SolutionHash:     sha,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Chèn sẵn 5 bản ghi streak_eligible cho CN 22/11 (tuần 202647) + T2..T5 23..26/11 (4 ngày trong tuần 202648).
	for day := 22; day <= 26; day++ {
		d := daily.NewDate(2026, time.November, day)
		if _, err := q.InsertDailyRecord(ctx, dbgen.InsertDailyRecordParams{
			UserID:            acc.ID,
			PuzzleDate:        pgtype.Date{Time: d.Time(), Valid: true},
			SolveMs:           30000,
			StreakEligible:    true,
			TzOffsetMin:       0,
			ClientCompletedAt: pgtype.Timestamptz{Time: d.Time().Add(10 * time.Hour), Valid: true},
		}); err != nil {
			t.Fatal(err)
		}
	}

	fri := time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)
	svc := syncsvc.NewService(pool, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil).WithClock(func() time.Time { return fri })

	// Nộp ngày thứ 5 (27/11) => chạm mốc 5/tuần ISO 202648 => tự cấp +1 hint (level_ref='W202648').
	res1, err := svc.Sync(ctx, acc.ID, uuid.Nil, syncsvc.Request{
		TzOffsetMin: 0,
		DailyResults: []syncsvc.DailyResultReq{{
			PuzzleDate:        "2026-11-27",
			SolveMs:           28000,
			TzOffsetMin:       0,
			ClientCompletedAt: fri.Add(-5 * time.Minute),
			SolutionHash:      sha,
		}},
	})
	if err != nil {
		t.Fatalf("sync ngày thứ 5: %v", err)
	}
	if res1.Wallets["hint"] != 1 || len(res1.WeeklyRewards) != 1 || res1.WeeklyRewards[0].WeekRef != "W202648" || res1.WeeklyRewards[0].Qty != 1 {
		t.Fatalf("quà tuần ngày thứ 5 không khớp: wallets=%+v weekly=%+v", res1.Wallets, res1.WeeklyRewards)
	}

	// Nộp ngày thứ 6 cùng tuần (28/11) => KHÔNG cấp lại quà tuần, hint vẫn là 1.
	sat := time.Date(2026, time.November, 28, 12, 0, 0, 0, time.UTC)
	svc.WithClock(func() time.Time { return sat })
	res2, err := svc.Sync(ctx, acc.ID, uuid.Nil, syncsvc.Request{
		TzOffsetMin: 0,
		DailyResults: []syncsvc.DailyResultReq{{
			PuzzleDate:        "2026-11-28",
			SolveMs:           27000,
			TzOffsetMin:       0,
			ClientCompletedAt: sat.Add(-5 * time.Minute),
			SolutionHash:      sha,
		}},
	})
	if err != nil {
		t.Fatalf("sync ngày thứ 6: %v", err)
	}
	if res2.Wallets["hint"] != 1 || len(res2.WeeklyRewards) != 0 {
		t.Fatalf("ngày thứ 6 không được cấp lại quà tuần: wallets=%+v weekly=%+v", res2.Wallets, res2.WeeklyRewards)
	}
	// 22..28/11 là chuỗi 7 ngày liên tiếp => max_streak=7 phải tự cấp cosmetic mốc 7 ngày (frame_good_neighbor, source='reward').
	if res2.Progress.MaxStreak != 7 {
		t.Fatalf("max_streak = %d, muốn 7", res2.Progress.MaxStreak)
	}
	cosms, err := q.ListActiveCosmetics(ctx, acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundFrame := false
	for _, c := range cosms {
		if c.CosmeticType == "avatar_frame" && c.CosmeticID == "frame_good_neighbor" && c.Source == "reward" {
			foundFrame = true
		}
	}
	if !foundFrame {
		t.Fatalf("max_streak=7 phải mở khóa frame_good_neighbor (source=reward), nhận: %+v", cosms)
	}

	// Kiểm tra Plus bỏ qua hint_free_used.
	exp := time.Now().UTC().Add(24 * time.Hour)
	if _, err := q.UpsertEntitlement(ctx, dbgen.UpsertEntitlementParams{
		UserID:         acc.ID,
		EntitlementKey: "plus",
		Environment:    "Sandbox",
		ProductID:      "com.goodneighbors.app.plus.monthly",
		Status:         "active",
		StartsAt:       pgtype.Timestamptz{Time: time.Now().UTC().Add(-time.Hour), Valid: true},
		ExpiresAt:      pgtype.Timestamptz{Time: exp, Valid: true},
		LastSignedDate: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	res3, err := svc.Sync(ctx, acc.ID, uuid.Nil, syncsvc.Request{
		TzOffsetMin: 0,
		Progress: &syncsvc.ProgressSyncReq{
			HighestLevel:    5,
			LevelsCompleted: 5,
			HintFreeDay:     "2026-11-28",
			HintFreeUsed:    3,
		},
	})
	if err != nil {
		t.Fatalf("sync plus hint_free_used: %v", err)
	}
	if res3.Progress.HintFreeUsed != 0 {
		t.Fatalf("user Plus phải bỏ qua hint_free_used, nhận %d", res3.Progress.HintFreeUsed)
	}
}
