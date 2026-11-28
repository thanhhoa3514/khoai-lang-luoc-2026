// Package jobargs chứa các struct Args của river job (không import domain để tránh vòng lặp import).
package jobargs

import (
	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// CleanupArgs dọn session hết hạn và webhook cũ (> 90 ngày).
type CleanupArgs struct{}

// Kind trả tên job.
func (CleanupArgs) Kind() string { return "cleanup" }

// BillingWebhookArgs xử lý một webhook App Store Server Notifications V2 đã lưu vào t_billing_webhook_event.
type BillingWebhookArgs struct {
	NotificationUUID uuid.UUID `json:"notification_uuid"`
}

// Kind trả tên job.
func (BillingWebhookArgs) Kind() string { return "billing_webhook" }

// InsertOpts đặt unique để tránh xử lý trùng cùng notification_uuid khi replay.
func (BillingWebhookArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 10}
}

// AccountDeleteArgs thu hồi token Sign in with Apple và xóa tài khoản (billing ẩn danh qua FK SET NULL).
type AccountDeleteArgs struct {
	UserID uuid.UUID `json:"user_id"`
}

// Kind trả tên job.
func (AccountDeleteArgs) Kind() string { return "account_delete" }

// AccountMergeArgs gộp dữ liệu từ tài khoản ẩn danh SourceUserID vào TargetUserID.
type AccountMergeArgs struct {
	SourceUserID uuid.UUID `json:"source_user_id"`
	TargetUserID uuid.UUID `json:"target_user_id"`
}

// Kind trả tên job.
func (AccountMergeArgs) Kind() string { return "account_merge" }

// StreakReminderArgs bắn push nhắc giữ streak cho các thiết bị đang là 19h giờ địa phương.
type StreakReminderArgs struct{}

// Kind trả tên job.
func (StreakReminderArgs) Kind() string { return "streak_reminder" }

// DailySupplyCheckArgs kiểm tra còn đủ đề Daily cho >= 30 ngày tới.
type DailySupplyCheckArgs struct{}

// Kind trả tên job.
func (DailySupplyCheckArgs) Kind() string { return "daily_supply_check" }

// DailyStatsRebuildArgs dựng lại ZSET dstat:{date} trong Redis nếu thiếu.
type DailyStatsRebuildArgs struct{}

// Kind trả tên job.
func (DailyStatsRebuildArgs) Kind() string { return "daily_stats_rebuild" }

// EntitlementReconcileArgs quét entitlement quá hạn chưa nhận webhook EXPIRED.
type EntitlementReconcileArgs struct{}

// Kind trả tên job.
func (EntitlementReconcileArgs) Kind() string { return "entitlement_reconcile" }

// PlusMonthlyGrantArgs cấp quà hàng tháng (subscription_grant) cho mọi user có entitlement plus còn hiệu lực.
type PlusMonthlyGrantArgs struct{}

// Kind trả tên job.
func (PlusMonthlyGrantArgs) Kind() string { return "plus_monthly_grant" }
