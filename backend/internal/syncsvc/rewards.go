package syncsvc

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/remoteconfig"
)

// StreakMilestoneCosmetic là phần quà làm đẹp mở khóa khi max_streak chạm mốc
// trong remote config key "daily.streak_milestones" (design/06-daily-share-streak.md mục 2 & 7).
type StreakMilestoneCosmetic struct {
	CosmeticType string `json:"cosmeticType"` // building_theme | avatar_frame | complete_fx
	CosmeticID   string `json:"cosmeticId"`
}

// DefaultStreakMilestones khớp design/06-daily-share-streak.md mục 2 và mục 7.
func DefaultStreakMilestones() map[int32]StreakMilestoneCosmetic {
	return map[int32]StreakMilestoneCosmetic{
		7:   {CosmeticType: "avatar_frame", CosmeticID: "frame_good_neighbor"},
		30:  {CosmeticType: "complete_fx", CosmeticID: "fx_lanterns"},
		100: {CosmeticType: "building_theme", CosmeticID: "theme_starlight"},
		365: {CosmeticType: "avatar_frame", CosmeticID: "frame_gold"},
	}
}

// UnlockedStreakCosmetics trả danh sách cosmetic mở khóa khi maxStreak >= mốc (sắp tăng dần theo mốc).
func UnlockedStreakCosmetics(maxStreak int32, milestones map[int32]StreakMilestoneCosmetic) []StreakMilestoneCosmetic {
	if maxStreak <= 0 || len(milestones) == 0 {
		return nil
	}
	days := make([]int32, 0, len(milestones))
	for d := range milestones {
		if d > 0 && maxStreak >= d {
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return nil
	}
	slices.Sort(days)
	out := make([]StreakMilestoneCosmetic, 0, len(days))
	for _, d := range days {
		m := milestones[d]
		if m.CosmeticType != "" && m.CosmeticID != "" {
			out = append(out, m)
		}
	}
	return out
}

func loadStreakMilestones(ctx context.Context, cfg *remoteconfig.Store, log *slog.Logger) map[int32]StreakMilestoneCosmetic {
	def := DefaultStreakMilestones()
	if cfg == nil {
		return def
	}
	raw, ok, err := cfg.RawPayload(ctx, "daily.streak_milestones")
	if err != nil || !ok {
		return def
	}
	var byStr map[string]StreakMilestoneCosmetic
	if err := json.Unmarshal(raw, &byStr); err != nil {
		if log != nil {
			log.WarnContext(ctx, "daily.streak_milestones JSON không hợp lệ, dùng mặc định", "err", err)
		}
		return def
	}
	parsed := make(map[int32]StreakMilestoneCosmetic, len(byStr))
	for k, v := range byStr {
		n, err := strconv.ParseInt(strings.TrimSpace(k), 10, 32)
		if err != nil || n <= 0 || v.CosmeticType == "" || v.CosmeticID == "" {
			continue
		}
		parsed[int32(n)] = v
	}
	if len(parsed) == 0 {
		return def
	}
	return parsed
}

// LevelReward định nghĩa phần thưởng của một level trong remote config key "levels.rewards"
// (xem design/01-level-roadmap.md mục 9).
type LevelReward struct {
	Item         string `json:"item,omitempty"`         // hint | smart_pencil | check_mistakes | skip_level
	Qty          int32  `json:"qty,omitempty"`          // số lượng vật phẩm
	CosmeticType string `json:"cosmeticType,omitempty"` // building_theme | avatar_frame | complete_fx
	CosmeticID   string `json:"cosmeticId,omitempty"`
}

// LevelRewardConfig là cấu trúc payload của config_key "levels.rewards".
type LevelRewardConfig struct {
	ByLevel              map[string]LevelReward `json:"byLevel"`
	StreetSpecialHintQty int32                  `json:"streetSpecialHintQty"` // level 9 của mỗi phố (L9, L19, L29, L39...)
}

// WeeklyDailyRewardConfig định nghĩa quà tuần khi hoàn thành đủ số Daily streak_eligible trong một tuần ISO
// (xem design/02-item-economy.md mục 8 & "Backend cần làm").
type WeeklyDailyRewardConfig struct {
	MinDailies int              `json:"min_dailies"`
	Grant      map[string]int32 `json:"grant"`
}

// DefaultLevelRewardConfig khớp design/01-level-roadmap.md mục 3.2 và mục 4.
func DefaultLevelRewardConfig() LevelRewardConfig {
	return LevelRewardConfig{
		ByLevel: map[string]LevelReward{
			"L15": {Item: "hint", Qty: 3},
			"L30": {Item: "check_mistakes", Qty: 2},
			"L40": {Item: "smart_pencil", Qty: 2},
			"L50": {CosmeticType: "building_theme", CosmeticID: "theme_neighborhood_1"},
		},
		StreetSpecialHintQty: 1,
	}
}

// DefaultWeeklyDailyRewardConfig khớp design/02-item-economy.md: >= 5 Daily/tuần ISO => +1 hint.
func DefaultWeeklyDailyRewardConfig() WeeklyDailyRewardConfig {
	return WeeklyDailyRewardConfig{
		MinDailies: 5,
		Grant:      map[string]int32{"hint": 1},
	}
}

// LevelRewardRequestID sinh request_id tất định UUIDv5(user_id, "level_reward:<levelRef>")
// giống hệt phía client để uq_ledger_request chống cộng đúp khi đồng bộ offline.
func LevelRewardRequestID(userID uuid.UUID, levelRef string) uuid.UUID {
	return uuid.NewSHA1(userID, []byte("level_reward:"+levelRef))
}

// WeeklyDailyRequestID sinh request_id tất định UUIDv5(user_id, "daily_week:YYYYWW") cho quà tuần Daily.
// Nếu tuần cấp nhiều hơn 1 loại vật phẩm, loại phụ thêm hậu tố ":<itemType>" để không đụng UNIQUE.
func WeeklyDailyRequestID(userID uuid.UUID, weekKey int32, itemType string, totalItems int) uuid.UUID {
	name := fmt.Sprintf("daily_week:%d", weekKey)
	if totalItems > 1 {
		name += ":" + itemType
	}
	return uuid.NewSHA1(userID, []byte(name))
}

// WeeklyLevelRef trả level_ref dạng "W202648" theo đặc tả 02-item-economy.md.
func WeeklyLevelRef(weekKey int32) string {
	return fmt.Sprintf("W%d", weekKey)
}

// ParseLevelRef phân tích "L39" -> 39.
func ParseLevelRef(ref string) (int32, bool) {
	numStr, ok := strings.CutPrefix(ref, "L")
	if !ok || numStr == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(numStr, 10, 32)
	if err != nil || n <= 0 {
		return 0, false
	}
	return int32(n), true
}

// LookupItemReward tra bảng quà vật phẩm cho levelRef (ưu tiên ByLevel, sau đó tòa đặc biệt L9/L19/L29...).
func (c LevelRewardConfig) LookupItemReward(levelRef string) (int32, LevelReward, bool) {
	lvl, ok := ParseLevelRef(levelRef)
	if !ok {
		return 0, LevelReward{}, false
	}
	if r, exists := c.ByLevel[levelRef]; exists && r.Item != "" && r.Qty > 0 {
		return lvl, r, true
	}
	if c.StreetSpecialHintQty > 0 && lvl%10 == 9 {
		return lvl, LevelReward{Item: "hint", Qty: c.StreetSpecialHintQty}, true
	}
	return lvl, LevelReward{}, false
}

// UnlockedCosmetics trả danh sách cosmetic được mở khóa tại các mốc <= highestLevel.
func (c LevelRewardConfig) UnlockedCosmetics(highestLevel int32) []LevelReward {
	var out []LevelReward
	for ref, r := range c.ByLevel {
		if r.CosmeticType == "" || r.CosmeticID == "" {
			continue
		}
		if lvl, ok := ParseLevelRef(ref); ok && highestLevel >= lvl {
			out = append(out, r)
		}
	}
	return out
}

// BuildWeeklyRewardOps đếm số ngày streak_eligible theo tuần ISO từ danh sách dates (không trùng ngày).
// Chỉ xét các tuần nằm trong touchedWeeks (nếu touchedWeeks != nil) và đạt >= cfg.MinDailies.
func BuildWeeklyRewardOps(userID uuid.UUID, dates []daily.Date, touchedWeeks map[int32]bool, cfg WeeklyDailyRewardConfig) []inventory.Op {
	if cfg.MinDailies <= 0 || len(cfg.Grant) == 0 || len(dates) == 0 {
		return nil
	}
	// Khử trùng ngày lịch trước khi đếm theo tuần ISO.
	seen := make(map[string]struct{}, len(dates))
	counts := make(map[int32]int)
	for _, d := range dates {
		k := d.String()
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		counts[d.WeekKey()]++
	}

	qualifying := make([]int32, 0)
	for wk, cnt := range counts {
		if cnt < cfg.MinDailies {
			continue
		}
		if touchedWeeks != nil && !touchedWeeks[wk] {
			continue
		}
		qualifying = append(qualifying, wk)
	}
	if len(qualifying) == 0 {
		return nil
	}
	slices.Sort(qualifying)

	items := make([]string, 0, len(cfg.Grant))
	for it, qty := range cfg.Grant {
		if qty > 0 {
			items = append(items, it)
		}
	}
	slices.Sort(items)

	ops := make([]inventory.Op, 0, len(qualifying)*len(items))
	for _, wk := range qualifying {
		ref := WeeklyLevelRef(wk)
		for _, it := range items {
			ops = append(ops, inventory.Op{
				RequestID: WeeklyDailyRequestID(userID, wk, it, len(items)),
				ItemType:  it,
				Delta:     cfg.Grant[it],
				Reason:    "reward",
				Source:    "system",
				LevelRef:  ref,
			})
		}
	}
	return ops
}

func loadLevelRewards(ctx context.Context, cfg *remoteconfig.Store) LevelRewardConfig {
	def := DefaultLevelRewardConfig()
	if cfg == nil {
		return def
	}
	raw, ok, err := cfg.RawPayload(ctx, "levels.rewards")
	if err != nil || !ok {
		return def
	}
	var parsed LevelRewardConfig
	if err := json.Unmarshal(raw, &parsed); err == nil && (len(parsed.ByLevel) > 0 || parsed.StreetSpecialHintQty > 0) {
		return parsed
	}
	// Hỗ trợ dạng map phẳng {"L15":{"item":"hint","qty":3}}.
	var flat map[string]LevelReward
	if err := json.Unmarshal(raw, &flat); err == nil && len(flat) > 0 {
		return LevelRewardConfig{ByLevel: flat, StreetSpecialHintQty: def.StreetSpecialHintQty}
	}
	return def
}

func loadWeeklyDailyReward(ctx context.Context, cfg *remoteconfig.Store) WeeklyDailyRewardConfig {
	def := DefaultWeeklyDailyRewardConfig()
	if cfg == nil {
		return def
	}
	raw, ok, err := cfg.RawPayload(ctx, "economy.free")
	if err != nil || !ok {
		return def
	}
	var eco struct {
		WeeklyDailyReward *WeeklyDailyRewardConfig `json:"weekly_daily_reward"`
	}
	if err := json.Unmarshal(raw, &eco); err == nil && eco.WeeklyDailyReward != nil &&
		eco.WeeklyDailyReward.MinDailies > 0 && len(eco.WeeklyDailyReward.Grant) > 0 {
		return *eco.WeeklyDailyReward
	}
	return def
}

func validateLevelRewardOp(userID uuid.UUID, r InventoryOpReq, highestLevel int32, cfg LevelRewardConfig) (uuid.UUID, error) {
	lvl, spec, ok := cfg.LookupItemReward(r.LevelRef)
	if !ok {
		return uuid.Nil, fmt.Errorf("%w: levelRef %q không có trong levels.rewards", ErrInvalidOp, r.LevelRef)
	}
	if highestLevel < lvl {
		return uuid.Nil, fmt.Errorf("%w: tiến độ (%d) chưa đạt mốc %s", ErrInvalidOp, highestLevel, r.LevelRef)
	}
	if r.ItemType != spec.Item || r.Delta != spec.Qty {
		return uuid.Nil, fmt.Errorf("%w: quà %s phải là %d %s", ErrInvalidOp, r.LevelRef, spec.Qty, spec.Item)
	}
	return LevelRewardRequestID(userID, r.LevelRef), nil
}
