package daily

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// ParseDate chuyển "YYYY-MM-DD" sang Date.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return Date{}, err
	}
	return DateOf(t.UTC()), nil
}

// String trả chuỗi "YYYY-MM-DD".
func (d Date) String() string { return d.t.Format("2006-01-02") }

// IsZero cho biết Date chưa được gán.
func (d Date) IsZero() bool { return d.t.IsZero() }

// Days trả số ngày từ epoch UTC (tiện tính khoảng cách giữa hai ngày lịch).
func (d Date) Days() int64 { return d.days() }

// LocalDate tính ngày lịch địa phương từ thời điểm UTC và offset (phút, -720..840).
func LocalDate(utc time.Time, tzOffsetMin int16) Date {
	shifted := utc.UTC().Add(time.Duration(tzOffsetMin) * time.Minute)
	return DateOf(shifted)
}

// IsStreakEligible kiểm tra điều kiện tính streak theo db-design.md mục 5:
// (a) không phải chơi từ kho cũ (!isArchive),
// (b) puzzleDate khớp ngày địa phương của clientCompletedAt + tzOffsetMin,
// (c) receivedAt - clientCompletedAt <= lateWindow và không nằm quá xa ở tương lai (+5 phút lệch đồng hồ).
func IsStreakEligible(puzzleDate Date, isArchive bool, tzOffsetMin int16, clientCompletedAt, receivedAt time.Time, lateWindow time.Duration) bool {
	if isArchive {
		return false
	}
	if tzOffsetMin < -720 || tzOffsetMin > 840 {
		return false
	}
	if LocalDate(clientCompletedAt, tzOffsetMin).String() != puzzleDate.String() {
		return false
	}
	if receivedAt.Sub(clientCompletedAt) > lateWindow {
		return false
	}
	if clientCompletedAt.Sub(receivedAt) > 5*time.Minute {
		return false
	}
	return true
}

// Puzzle là đề Daily lưu trong RAM (SolutionHash giữ nội bộ, KHÔNG trả ra client).
type Puzzle struct {
	Date             string          `json:"date"`
	Seed             int64           `json:"seed"`
	GeneratorVersion string          `json:"generatorVersion"`
	Difficulty       int16           `json:"difficulty"`
	MaxTechnique     int16           `json:"maxTechnique"`
	GridRows         int16           `json:"gridRows"`
	GridCols         int16           `json:"gridCols"`
	Puzzle           json.RawMessage `json:"puzzle"`
	SolutionHash     string          `json:"-"`
}

// Store giữ toàn bộ bảng t_puzzle_daily trong RAM (khoảng 365 dòng, TTL 60s, xóa qua inv:daily).
type Store struct {
	cache *platform.SnapshotCache[map[string]Puzzle]
}

// NewStore tạo Store cho đề Daily.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		cache: platform.NewSnapshotCache(60*time.Second, func(ctx context.Context) (map[string]Puzzle, error) {
			rows, err := dbgen.New(pool).ListAllDailyPuzzles(ctx)
			if err != nil {
				return nil, fmt.Errorf("list daily puzzles: %w", err)
			}
			m := make(map[string]Puzzle, len(rows))
			for _, r := range rows {
				ds := DateOf(r.PuzzleDate.Time.UTC()).String()
				m[ds] = Puzzle{
					Date:             ds,
					Seed:             r.Seed,
					GeneratorVersion: r.GeneratorVersion,
					Difficulty:       r.Difficulty,
					MaxTechnique:     r.MaxTechnique,
					GridRows:         r.GridRows,
					GridCols:         r.GridCols,
					Puzzle:           json.RawMessage(r.Puzzle),
					SolutionHash:     strings.TrimSpace(r.SolutionHash),
				}
			}
			return m, nil
		}),
	}
}

// Invalidate xóa cache RAM (gọi từ pub/sub inv:daily).
func (s *Store) Invalidate() { s.cache.Invalidate() }

// Get trả đề theo ngày nếu tồn tại và <= utcDate + 1.
func (s *Store) Get(ctx context.Context, d Date, nowUTC time.Time) (Puzzle, bool, error) {
	maxAllowed := DateOf(nowUTC.UTC()).AddDays(1)
	if d.days() > maxAllowed.days() {
		return Puzzle{}, false, nil
	}
	all, err := s.cache.Get(ctx)
	if err != nil {
		return Puzzle{}, false, err
	}
	p, ok := all[d.String()]
	return p, ok, nil
}

// UpcomingForBootstrap trả đề hôm nay và ngày mai theo giờ địa phương,
// luôn bị chặn trên bởi utc_date + 1 (không bao giờ lộ đề tương lai xa hơn UTC+14).
func (s *Store) UpcomingForBootstrap(ctx context.Context, nowUTC time.Time, tzOffsetMin int16) ([]Puzzle, error) {
	all, err := s.cache.Get(ctx)
	if err != nil {
		return nil, err
	}
	utcMax := DateOf(nowUTC.UTC()).AddDays(1)
	localToday := LocalDate(nowUTC, tzOffsetMin)
	want := []Date{localToday, localToday.AddDays(1)}
	out := make([]Puzzle, 0, 2)
	for _, d := range want {
		if d.days() > utcMax.days() {
			continue
		}
		if p, ok := all[d.String()]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}
