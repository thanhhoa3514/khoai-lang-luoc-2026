package daily

import (
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func d(day int) Date { return NewDate(2026, time.November, day) } // 2026-11-23 là thứ Hai, tuần 202648

func TestCompute(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		dates     []Date
		run, max  int32
		freezeKey int32
	}{
		{"rỗng", nil, 0, 0, 0},
		{"một ngày", []Date{d(23)}, 1, 1, 0},
		{"liên tiếp", []Date{d(23), d(24), d(25)}, 3, 3, 0},
		{"đến sai thứ tự + trùng", []Date{d(25), d(23), d(24), d(24)}, 3, 3, 0},
		{"lỡ 1 ngày dùng freeze", []Date{d(23), d(25)}, 2, 2, 202648},
		{"lỡ 2 lần cùng tuần => đứt", []Date{d(23), d(25), d(27)}, 1, 2, 202648},
		{"lỡ 2 lần khác tuần (CN 29 thuộc tuần 48, T3 01/12 tuần 49)", []Date{d(28), d(30), NewDate(2026, 12, 2)}, 3, 3, 202649},
		{"lỡ T2 23 và T4 25 (cùng tuần 48) => đứt", []Date{d(22), d(24), d(26)}, 1, 2, 202648},
		{"lỡ 2 ngày liền => đứt", []Date{d(20), d(21), d(24)}, 1, 2, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Compute(tc.dates)
			if got.Run != tc.run || got.Max != tc.max || got.FreezeWeekKey != tc.freezeKey {
				t.Fatalf("Compute = run %d max %d freeze %d; muốn run %d max %d freeze %d",
					got.Run, got.Max, got.FreezeWeekKey, tc.run, tc.max, tc.freezeKey)
			}
		})
	}
}

func TestLive(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		last   Date
		freeze int32
		today  Date
		want   int32
	}{
		{"chơi hôm nay", d(25), 0, d(25), 5},
		{"chơi hôm qua", d(24), 0, d(25), 5},
		{"lỡ hôm qua, tuần còn freeze", d(23), 0, d(25), 5},
		{"lỡ hôm qua, tuần đã tiêu freeze", d(23), 202648, d(25), 0},
		{"nghỉ 3 ngày", d(21), 0, d(25), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Live(5, tc.last, tc.freeze, tc.today); got != tc.want {
				t.Fatalf("Live = %d, muốn %d", got, tc.want)
			}
		})
	}
}
