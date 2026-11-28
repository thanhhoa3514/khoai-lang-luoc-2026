// Package jobs: đăng ký toàn bộ river worker và lịch periodic job (backend-architecture.md mục 5.5).
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"

	"github.com/goodneighbors/backend/internal/billing"
	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/jobargs"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/push"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/user"
)

// WorkerDeps gom các service mà river worker cần.
type WorkerDeps struct {
	Pool    *pgxpool.Pool
	Redis   *redis.Client
	Log     *slog.Logger
	Metrics *platform.Metrics
	Billing *billing.Service
	User    *user.Service
	Push    *push.StreakReminderService
}

// CleanupWorker dọn session hết hạn và webhook > 90 ngày.
type CleanupWorker struct {
	river.WorkerDefaults[jobargs.CleanupArgs]
	Pool *pgxpool.Pool
	Log  *slog.Logger
}

// Work chạy cleanup hằng ngày.
func (w *CleanupWorker) Work(ctx context.Context, _ *river.Job[jobargs.CleanupArgs]) error {
	q := dbgen.New(w.Pool)
	sessions, err := q.DeleteExpiredSessions(ctx)
	if err != nil {
		return fmt.Errorf("delete sessions: %w", err)
	}
	webhooks, err := q.DeleteOldWebhookEvents(ctx)
	if err != nil {
		return fmt.Errorf("delete webhooks: %w", err)
	}
	w.Log.InfoContext(ctx, "cleanup xong", "sessions", sessions, "webhooks", webhooks)
	return nil
}

// BillingWebhookWorker xử lý sự kiện App Store Server Notifications V2.
type BillingWebhookWorker struct {
	river.WorkerDefaults[jobargs.BillingWebhookArgs]
	Billing *billing.Service
	Log     *slog.Logger
}

// Work xử lý một notification_uuid.
func (w *BillingWebhookWorker) Work(ctx context.Context, job *river.Job[jobargs.BillingWebhookArgs]) error {
	if w.Billing == nil {
		return nil
	}
	if err := w.Billing.ProcessWebhook(ctx, job.Args.NotificationUUID); err != nil {
		w.Log.ErrorContext(ctx, "webhook worker lỗi", "notification_uuid", job.Args.NotificationUUID, "err", err)
		return err
	}
	return nil
}

// AccountDeleteWorker thu hồi token Apple và xóa tài khoản (billing tự động ẩn danh).
type AccountDeleteWorker struct {
	river.WorkerDefaults[jobargs.AccountDeleteArgs]
	User *user.Service
	Log  *slog.Logger
}

// Work thực thi xóa tài khoản.
func (w *AccountDeleteWorker) Work(ctx context.Context, job *river.Job[jobargs.AccountDeleteArgs]) error {
	if w.User == nil {
		return nil
	}
	if err := w.User.ExecuteDelete(ctx, job.Args.UserID); err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "xóa tài khoản xong", "user_id", job.Args.UserID)
	return nil
}

// AccountMergeWorker gộp tài khoản ẩn danh vào tài khoản Apple đích.
type AccountMergeWorker struct {
	river.WorkerDefaults[jobargs.AccountMergeArgs]
	User *user.Service
	Log  *slog.Logger
}

// Work thực thi gộp tài khoản.
func (w *AccountMergeWorker) Work(ctx context.Context, job *river.Job[jobargs.AccountMergeArgs]) error {
	if w.User == nil {
		return nil
	}
	if err := w.User.ExecuteMerge(ctx, job.Args.SourceUserID, job.Args.TargetUserID); err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "gộp tài khoản xong", "source_user_id", job.Args.SourceUserID, "target_user_id", job.Args.TargetUserID)
	return nil
}

// StreakReminderWorker bắn push nhắc giữ streak mỗi 15 phút theo timezone 19h địa phương.
type StreakReminderWorker struct {
	river.WorkerDefaults[jobargs.StreakReminderArgs]
	Push *push.StreakReminderService
	Log  *slog.Logger
}

// Work chạy đợt nhắc streak.
func (w *StreakReminderWorker) Work(ctx context.Context, _ *river.Job[jobargs.StreakReminderArgs]) error {
	if w.Push == nil {
		return nil
	}
	sent, disabled, err := w.Push.Run(ctx)
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "streak reminder xong", "sent", sent, "disabled", disabled)
	return nil
}

// DailySupplyCheckWorker kiểm tra còn đủ đề Daily cho >= 30 ngày tới, thiếu thì ghi cảnh báo + metric.
type DailySupplyCheckWorker struct {
	river.WorkerDefaults[jobargs.DailySupplyCheckArgs]
	Pool    *pgxpool.Pool
	Log     *slog.Logger
	Metrics *platform.Metrics
}

// Work kiểm tra nguồn cung đề Daily.
func (w *DailySupplyCheckWorker) Work(ctx context.Context, _ *river.Job[jobargs.DailySupplyCheckArgs]) error {
	today := daily.DateOf(time.Now().UTC())
	count, err := dbgen.New(w.Pool).CountUpcomingDailyPuzzles(ctx, pgtype.Date{Time: today.Time(), Valid: true})
	if err != nil {
		return fmt.Errorf("count upcoming daily: %w", err)
	}
	if w.Metrics != nil {
		w.Metrics.DailyRemainingDays.Set(float64(count))
	}
	if count < 30 {
		w.Log.ErrorContext(ctx, "cảnh báo: kho đề Daily còn dưới 30 ngày", "remaining_days", count)
	} else {
		w.Log.InfoContext(ctx, "kiểm tra kho đề Daily đạt", "remaining_days", count)
	}
	return nil
}

// DailyStatsRebuildWorker dựng lại ZSET dstat:{date} trong Redis nếu bị thiếu (sau khi Redis restart).
type DailyStatsRebuildWorker struct {
	river.WorkerDefaults[jobargs.DailyStatsRebuildArgs]
	Pool  *pgxpool.Pool
	Redis *redis.Client
	Log   *slog.Logger
}

// Work kiểm tra hôm nay và hôm qua; fail-open nếu Redis đang chết.
func (w *DailyStatsRebuildWorker) Work(ctx context.Context, _ *river.Job[jobargs.DailyStatsRebuildArgs]) error {
	if w.Redis == nil {
		return nil
	}
	today := daily.DateOf(time.Now().UTC())
	for _, d := range []daily.Date{today.AddDays(-1), today} {
		rebuilt, err := daily.RebuildStatsIfMissing(ctx, w.Pool, w.Redis, d)
		if err != nil {
			w.Log.WarnContext(ctx, "dựng lại dstat lỗi (fail-open)", "date", d.String(), "err", err)
			continue
		}
		if rebuilt > 0 {
			w.Log.InfoContext(ctx, "đã dựng lại dstat", "date", d.String(), "players", rebuilt)
		}
	}
	return nil
}

// EntitlementReconcileWorker quét entitlement quá hạn chưa nhận webhook EXPIRED.
type EntitlementReconcileWorker struct {
	river.WorkerDefaults[jobargs.EntitlementReconcileArgs]
	Billing *billing.Service
	Log     *slog.Logger
}

// Work đánh dấu hết hạn các entitlement quá hạn lâu.
func (w *EntitlementReconcileWorker) Work(ctx context.Context, _ *river.Job[jobargs.EntitlementReconcileArgs]) error {
	if w.Billing == nil {
		return nil
	}
	n, err := w.Billing.ReconcileExpiredEntitlements(ctx)
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "reconcile entitlement xong", "expired", n)
	return nil
}

// PlusMonthlyGrantWorker cấp quà tháng (subscription_grant) cho mọi user có entitlement plus còn hiệu lực.
type PlusMonthlyGrantWorker struct {
	river.WorkerDefaults[jobargs.PlusMonthlyGrantArgs]
	Billing *billing.Service
	Log     *slog.Logger
}

// Work chạy đợt cấp quà tháng hằng ngày (idempotent theo UUIDv5(user_id, "sub_grant:YYYYMM[:item]")).
func (w *PlusMonthlyGrantWorker) Work(ctx context.Context, _ *river.Job[jobargs.PlusMonthlyGrantArgs]) error {
	if w.Billing == nil {
		return nil
	}
	n, err := w.Billing.GrantMonthlyPlusItems(ctx)
	if err != nil {
		return err
	}
	w.Log.InfoContext(ctx, "plus monthly grant xong", "granted_users", n)
	return nil
}

// Register đăng ký mọi worker. Cả api (chỉ insert job) và worker (chạy job) đều gọi.
func Register(d WorkerDeps) *river.Workers {
	w := river.NewWorkers()
	river.AddWorker(w, &CleanupWorker{Pool: d.Pool, Log: d.Log})
	river.AddWorker(w, &BillingWebhookWorker{Billing: d.Billing, Log: d.Log})
	river.AddWorker(w, &AccountDeleteWorker{User: d.User, Log: d.Log})
	river.AddWorker(w, &AccountMergeWorker{User: d.User, Log: d.Log})
	river.AddWorker(w, &StreakReminderWorker{Push: d.Push, Log: d.Log})
	river.AddWorker(w, &DailySupplyCheckWorker{Pool: d.Pool, Log: d.Log, Metrics: d.Metrics})
	river.AddWorker(w, &DailyStatsRebuildWorker{Pool: d.Pool, Redis: d.Redis, Log: d.Log})
	river.AddWorker(w, &EntitlementReconcileWorker{Billing: d.Billing, Log: d.Log})
	river.AddWorker(w, &PlusMonthlyGrantWorker{Billing: d.Billing, Log: d.Log})
	return w
}

// Periodic trả toàn bộ job định kỳ (river chỉ chạy trên instance leader, không trùng).
func Periodic() []*river.PeriodicJob {
	return []*river.PeriodicJob{
		river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobargs.CleanupArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true}),
		river.NewPeriodicJob(river.PeriodicInterval(15*time.Minute),
			func() (river.JobArgs, *river.InsertOpts) { return jobargs.StreakReminderArgs{}, nil },
			nil),
		river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobargs.DailySupplyCheckArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true}),
		river.NewPeriodicJob(river.PeriodicInterval(1*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobargs.DailyStatsRebuildArgs{}, nil },
			nil),
		river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobargs.EntitlementReconcileArgs{}, nil },
			nil),
		river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobargs.PlusMonthlyGrantArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true}),
	}
}
