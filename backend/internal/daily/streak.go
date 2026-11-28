// Package daily: Daily kiểu Wordle. File này chỉ chứa hàm thuần tính streak (db-design.md mục 5).
package daily

import (
	"slices"
	"time"
)

// Date là ngày lịch (giờ 00:00 UTC). Dùng NewDate để tạo.
type Date struct{ t time.Time }

// NewDate tạo Date từ năm/tháng/ngày.
func NewDate(y int, m time.Month, d int) Date { return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)} }

// DateOf lấy ngày lịch của t theo múi giờ của chính t (dùng sau t.In(loc)).
func DateOf(t time.Time) Date { return NewDate(t.Date()) }

// Time trả time.Time 00:00 UTC (để ghi cột date).
func (d Date) Time() time.Time { return d.t }

// AddDays cộng n ngày.
func (d Date) AddDays(n int) Date { return Date{d.t.AddDate(0, 0, n)} }

func (d Date) days() int64 { return d.t.Unix() / 86400 }

// WeekKey là tuần ISO dạng YYYYWW (202648), khớp cột t_user_progress.freeze_week_key.
func (d Date) WeekKey() int32 {
	y, w := d.t.ISOWeek()
	return int32(y*100 + w) //nolint:gosec // năm*100+tuần luôn nằm trong int32
}

// Streak là kết quả tính lại từ lịch sử.
type Streak struct {
	Run           int32 // độ dài chuỗi kết thúc ở ngày cuối cùng có kết quả
	Max           int32
	LastDate      Date
	FreezeWeekKey int32 // tuần gần nhất đã tiêu freeze (0 = chưa bao giờ)
}

// Compute tính streak từ các ngày streak_eligible (thứ tự bất kỳ, có thể trùng).
// Mỗi tuần ISO được bỏ lỡ tối đa 1 ngày (freeze); freeze tính theo tuần của NGÀY BỊ LỠ.
func Compute(dates []Date) Streak {
	if len(dates) == 0 {
		return Streak{}
	}
	ds := slices.Clone(dates)
	slices.SortFunc(ds, func(a, b Date) int { return int(a.days() - b.days()) })
	ds = slices.CompactFunc(ds, func(a, b Date) bool { return a.days() == b.days() })

	used := map[int32]bool{}
	var lastFreeze int32
	run, maxRun := int32(1), int32(1)
	for i := 1; i < len(ds); i++ {
		gap := ds[i].days() - ds[i-1].days() - 1
		missed := ds[i-1].AddDays(1).WeekKey()
		switch {
		case gap == 0:
			run++
		case gap == 1 && !used[missed]:
			used[missed] = true
			lastFreeze = missed
			run++
		default:
			run = 1
		}
		maxRun = max(maxRun, run)
	}
	return Streak{Run: run, Max: maxRun, LastDate: ds[len(ds)-1], FreezeWeekKey: lastFreeze}
}

// Live trả streak đang hiển thị tại ngày địa phương today, từ giá trị cache trong t_user_progress.
// Cache chỉ cập nhật khi nộp Daily nên có thể cũ: đứt chuỗi thì trả 0 (không ghi lại DB lúc đọc).
func Live(run int32, last Date, freezeWeekKey int32, today Date) int32 {
	if run == 0 {
		return 0
	}
	switch gap := today.days() - last.days(); {
	case gap <= 1:
		return run
	case gap == 2 && freezeWeekKey != today.AddDays(-1).WeekKey():
		// hôm qua bị lỡ nhưng tuần đó còn freeze: hôm nay chơi thì chuỗi vẫn sống
		return run
	default:
		return 0
	}
}
