package syncsvc

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/daily"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func TestLevelRewardValidation(t *testing.T) {
	t.Parallel()
	cfg := DefaultLevelRewardConfig()
	uid := uuid.MustParse("01937000-0000-7000-8000-000000000099")

	// L15: thưởng 3 hint khi highestLevel >= 15.
	id1, err := validateLevelRewardOp(uid, InventoryOpReq{
		ItemType: "hint", Delta: 3, Reason: "reward", LevelRef: "L15",
	}, 15, cfg)
	if err != nil {
		t.Fatalf("L15 hợp lệ nhưng bị từ chối: %v", err)
	}
	if id1 != LevelRewardRequestID(uid, "L15") {
		t.Fatalf("request_id không khớp UUIDv5 chuẩn")
	}

	// L39 (tòa đặc biệt): thưởng 1 hint.
	id39, err := validateLevelRewardOp(uid, InventoryOpReq{
		ItemType: "hint", Delta: 1, Reason: "reward", LevelRef: "L39",
	}, 39, cfg)
	if err != nil || id39 != LevelRewardRequestID(uid, "L39") {
		t.Fatalf("L39 hợp lệ nhưng lỗi: %v", err)
	}

	// Chưa đạt tiến độ L39 => từ chối.
	if _, err := validateLevelRewardOp(uid, InventoryOpReq{
		ItemType: "hint", Delta: 1, Reason: "reward", LevelRef: "L39",
	}, 38, cfg); err == nil {
		t.Fatal("phải từ chối khi tiến độ chưa đạt L39")
	}

	// Level không có thưởng (L14) => từ chối.
	if _, err := validateLevelRewardOp(uid, InventoryOpReq{
		ItemType: "hint", Delta: 1, Reason: "reward", LevelRef: "L14",
	}, 50, cfg); err == nil {
		t.Fatal("phải từ chối level không có trong levels.rewards")
	}

	// Sai số lượng (đòi 10 hint ở L15) => từ chối.
	if _, err := validateLevelRewardOp(uid, InventoryOpReq{
		ItemType: "hint", Delta: 10, Reason: "reward", LevelRef: "L15",
	}, 20, cfg); err == nil {
		t.Fatal("phải từ chối khi sai số lượng thưởng")
	}

	// L50 mở cosmetic theme_neighborhood_1.
	cosms := cfg.UnlockedCosmetics(50)
	if len(cosms) != 1 || cosms[0].CosmeticID != "theme_neighborhood_1" {
		t.Fatalf("L50 cosmetic = %+v", cosms)
	}
}

func TestWeeklyDailyRewardOps(t *testing.T) {
	t.Parallel()
	uid := uuid.MustParse("01937000-0000-7000-8000-000000000077")
	cfg := DefaultWeeklyDailyRewardConfig()
	d := func(day int) daily.Date { return daily.NewDate(2026, time.November, day) } // 23..29 thuộc tuần 202648

	// 4 ngày + 1 ngày trùng => chỉ 4 ngày duy nhất, chưa đủ 5.
	if ops := BuildWeeklyRewardOps(uid, []daily.Date{d(23), d(24), d(25), d(26), d(26)}, nil, cfg); len(ops) != 0 {
		t.Fatalf("4 ngày chưa đủ 5 nhưng lại cấp: %+v", ops)
	}

	// Đủ 5 ngày trong tuần 202648 => cấp 1 hint với UUIDv5(uid, "daily_week:202648") và level_ref="W202648".
	fiveDays := []daily.Date{d(23), d(24), d(25), d(26), d(27)}
	ops := BuildWeeklyRewardOps(uid, fiveDays, map[int32]bool{202648: true}, cfg)
	if len(ops) != 1 {
		t.Fatalf("muốn 1 op quà tuần, nhận %d", len(ops))
	}
	wantID := uuid.NewSHA1(uid, []byte("daily_week:202648"))
	if ops[0].RequestID != wantID || ops[0].ItemType != "hint" || ops[0].Delta != 1 || ops[0].LevelRef != "W202648" || ops[0].Reason != "reward" {
		t.Fatalf("op quà tuần sai: %+v (wantID=%v)", ops[0], wantID)
	}

	// Tuần không nằm trong touchedWeeks thì không sinh op thừa.
	if skipped := BuildWeeklyRewardOps(uid, fiveDays, map[int32]bool{202649: true}, cfg); len(skipped) != 0 {
		t.Fatalf("tuần không thuộc touchedWeeks phải bỏ qua, nhận %+v", skipped)
	}
}

func TestStreakMilestoneCosmetics(t *testing.T) {
	t.Parallel()
	ms := DefaultStreakMilestones()

	if got := UnlockedStreakCosmetics(6, ms); len(got) != 0 {
		t.Fatalf("max_streak=6 chưa chạm mốc 7: %+v", got)
	}
	got7 := UnlockedStreakCosmetics(7, ms)
	if len(got7) != 1 || got7[0].CosmeticType != "avatar_frame" || got7[0].CosmeticID != "frame_good_neighbor" {
		t.Fatalf("max_streak=7 sai: %+v", got7)
	}
	got100 := UnlockedStreakCosmetics(100, ms)
	if len(got100) != 3 || got100[1].CosmeticID != "fx_lanterns" || got100[2].CosmeticID != "theme_starlight" {
		t.Fatalf("max_streak=100 sai: %+v", got100)
	}
	got365 := UnlockedStreakCosmetics(365, ms)
	if len(got365) != 4 || got365[3].CosmeticID != "frame_gold" {
		t.Fatalf("max_streak=365 sai: %+v", got365)
	}
}
