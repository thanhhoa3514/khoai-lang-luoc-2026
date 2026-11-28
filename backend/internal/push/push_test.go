package push

import (
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/daily"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func TestShouldRemindStreak(t *testing.T) {
	t.Parallel()
	// 2026-11-26 00:15 UTC = 2026-11-25 19:15 America/New_York (EST = UTC-5)
	nowUTC := time.Date(2026, time.November, 26, 0, 15, 0, 0, time.UTC)
	d25 := daily.NewDate(2026, time.November, 25)
	d24 := daily.NewDate(2026, time.November, 24)
	d23 := daily.NewDate(2026, time.November, 23)
	d22 := daily.NewDate(2026, time.November, 22)
	d20 := daily.NewDate(2026, time.November, 20)
	d18 := daily.NewDate(2026, time.November, 18)

	nyLoc, _ := time.LoadLocation("America/New_York")
	activeAt := func(day int) time.Time {
		return time.Date(2026, time.November, day, 12, 0, 0, 0, nyLoc)
	}
	backoff := DefaultIgnoreBackoff() // ignored_days=3, fallback_interval_days=7

	tests := []struct {
		name       string
		tz         string
		lastPushed *daily.Date
		lastActive time.Time
		lastDaily  daily.Date
		streak     int32
		freezeKey  int32
		wantSend   bool
		wantLive   int32
	}{
		{"19h NY, chơi hôm qua => bắn với streak sống", "America/New_York", nil, activeAt(24), d24, 5, 0, true, 5},
		{"19h NY, đã chơi hôm nay => không bắn", "America/New_York", nil, activeAt(25), d25, 5, 0, false, 0},
		{"19h NY, đã bắn hôm nay => không bắn lặp", "America/New_York", &d25, activeAt(24), d24, 5, 0, false, 0},
		{"19h NY, lỡ hôm qua tuần còn freeze => bắn với streak sống", "America/New_York", nil, activeAt(23), d23, 5, 0, true, 5},
		{"19h NY, lỡ hôm qua đã tiêu freeze => streak=0 nhưng chưa bị lờ 3 ngày, vẫn nhắc nhẹ", "America/New_York", &d24, activeAt(23), d23, 5, d24.WeekKey(), true, 0},
		{"bị lờ >= 3 ngày và chưa đủ 7 ngày từ lần push cuối => tắt (backoff)", "America/New_York", &d24, activeAt(20), d20, 5, 0, false, 0},
		{"bị lờ >= 3 ngày và đã đủ 7 ngày từ lần push cuối (18 -> 25) => bắn nhắc tuần", "America/New_York", &d18, activeAt(17), d17(), 5, 0, true, 0},
		{"từng nghỉ lâu nhưng vừa mở lại app sau lần push cuối => reset backoff về hằng ngày", "America/New_York", &d22, activeAt(24), d20, 5, 0, true, 0},
		{"UTC đang 00h không phải 19h => không bắn", "UTC", nil, activeAt(24), d24, 5, 0, false, 0},
		{"timezone lạ => không bắn", "Mars/Phobos", nil, activeAt(24), d24, 5, 0, false, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, live, got := ShouldRemindStreak(nowUTC, tc.tz, tc.lastPushed, tc.lastActive, tc.lastDaily, tc.streak, tc.freezeKey, backoff)
			if got != tc.wantSend {
				t.Fatalf("ShouldRemindStreak send = %v, muốn %v", got, tc.wantSend)
			}
			if tc.wantSend && live != tc.wantLive {
				t.Fatalf("liveStreak = %d, muốn %d", live, tc.wantLive)
			}
		})
	}
}

func d17() daily.Date { return daily.NewDate(2026, time.November, 17) }

func TestSelectStreakCopy(t *testing.T) {
	t.Parallel()
	cfg := CopyConfig{
		StreakReminder: map[string][]string{
			"en": {
				"Mabel's cats miss you. Today's building is ready.",
				"Nora found a quiet unit. Come see!",
				"Dex promises to drum softly today.",
				"Rosa baked bread. Today's puzzle is warm.",
			},
			"fr": {
				"Les chats de Mabel vous attendent.",
			},
		},
		StreakAtRisk: map[string][]string{
			"en": {
				"Your {streak}-day streak is waiting. Mabel saved you a seat.",
			},
		},
	}

	// streak < 3: dùng streak_reminder, xoay vòng qua cả 4 câu theo ngày với locale "en-US".
	seen := map[string]bool{}
	for day := 20; day < 24; day++ {
		msg := SelectStreakCopy(cfg, "en-US", daily.NewDate(2026, time.November, day), 2)
		seen[msg] = true
	}
	if len(seen) != 4 {
		t.Fatalf("4 ngày liên tiếp phải xoay vòng đủ 4 câu nhân vật, nhận %d: %+v", len(seen), seen)
	}

	// streak >= 3: ưu tiên streak_at_risk và thay thế {streak}.
	gotRisk := SelectStreakCopy(cfg, "en-US", daily.NewDate(2026, time.November, 25), 12)
	if gotRisk != "Your 12-day streak is waiting. Mabel saved you a seat." {
		t.Fatalf("streak_at_risk = %q", gotRisk)
	}

	// Khớp ngôn ngữ "fr-FR" -> "fr" khi streak < 3.
	if got := SelectStreakCopy(cfg, "fr-FR", daily.NewDate(2026, time.November, 25), 2); got != "Les chats de Mabel vous attendent." {
		t.Fatalf("fr-FR copy = %q", got)
	}

	// Ngôn ngữ chưa có bản dịch ("de-DE") => fallback về "en".
	gotDE := SelectStreakCopy(cfg, "de-DE", daily.NewDate(2026, time.November, 25), 1)
	if gotDE == "Your 1-day Daily Puzzle streak is waiting for you tonight." {
		t.Fatalf("de-DE phải fallback sang mảng en của push.copy, nhận mặc định: %q", gotDE)
	}

	// Thiếu config => dùng câu mặc định hiện tại.
	if got := SelectStreakCopy(CopyConfig{}, "en-US", daily.NewDate(2026, time.November, 25), 7); got != "Your 7-day Daily Puzzle streak is waiting for you tonight." {
		t.Fatalf("thiếu config phải dùng câu mặc định, nhận %q", got)
	}
}
