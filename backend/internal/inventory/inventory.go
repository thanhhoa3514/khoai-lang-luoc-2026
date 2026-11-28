// Package inventory: ví vật phẩm + ledger, áp dụng thao tác offline (backend-architecture.md mục 5.1).
package inventory

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// ItemTypes khớp CHECK của t_inventory_wallet.item_type.
var ItemTypes = []string{"check_mistakes", "hint", "skip_level", "smart_pencil"}

// Op là một thao tác vật phẩm do client (hoặc server) sinh.
type Op struct {
	RequestID       uuid.UUID // UUIDv7 client sinh; gửi lại nhiều lần chỉ áp dụng 1 lần
	ItemType        string
	Delta           int32  // -1 dùng, +10 mua
	Reason          string // use, reward, iap_grant, ...
	Source          string // online, offline_sync, iap, ...
	DeviceID        uuid.NullUUID
	LevelRef        string
	RefTxnID        uuid.NullUUID
	ClientCreatedAt *time.Time
}

// Result là kết quả từng op.
type Result struct {
	RequestID    uuid.UUID
	Replayed     bool  // đã áp dụng từ lần gửi trước
	DeltaApplied int32 // có thể khác Delta khi thiếu số dư (tha thứ)
}

// ErrUnknownItem: item_type không có wallet (chưa EnsureWallets hoặc item lạ).
var ErrUnknownItem = errors.New("inventory: item_type không hợp lệ")

// ApplyOps áp dụng lô op trong transaction tx do caller mở.
// Khóa wallet trước (ORDER BY item_type) rồi mới ghi ledger, đúng thứ tự khóa toàn hệ thống.
// Số dư không bao giờ âm: thiếu thì delta_applied bị cắt (clamp-and-forgive), không trả lỗi.
func ApplyOps(ctx context.Context, tx pgx.Tx, userID uuid.UUID, ops []Op) ([]Result, map[string]int32, error) {
	q := dbgen.New(tx)
	rows, err := q.LockWallets(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("lock wallets: %w", err)
	}
	bal := make(map[string]int32, len(rows))
	for _, r := range rows {
		bal[r.ItemType] = r.Balance
	}
	orig := maps.Clone(bal)

	results := make([]Result, 0, len(ops))
	for _, op := range ops {
		cur, ok := bal[op.ItemType]
		if !ok {
			return nil, nil, fmt.Errorf("%w: %q", ErrUnknownItem, op.ItemType)
		}
		next := max(cur+op.Delta, 0)
		applied := next - cur

		_, err := q.InsertLedger(ctx, dbgen.InsertLedgerParams{
			UserID:          userID,
			RequestID:       op.RequestID,
			ItemType:        op.ItemType,
			Delta:           op.Delta,
			DeltaApplied:    applied,
			BalanceAfter:    next,
			Reason:          op.Reason,
			Source:          op.Source,
			DeviceID:        op.DeviceID,
			LevelRef:        pgtype.Text{String: op.LevelRef, Valid: op.LevelRef != ""},
			RefTxnID:        op.RefTxnID,
			ClientCreatedAt: tsOrNull(op.ClientCreatedAt),
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			results = append(results, Result{RequestID: op.RequestID, Replayed: true})
			continue
		case err != nil:
			return nil, nil, fmt.Errorf("insert ledger: %w", err)
		}
		bal[op.ItemType] = next
		results = append(results, Result{RequestID: op.RequestID, DeltaApplied: applied})
	}

	for _, it := range ItemTypes {
		if v, ok := bal[it]; ok && v != orig[it] {
			if err := q.SetWalletBalance(ctx, dbgen.SetWalletBalanceParams{UserID: userID, ItemType: it, Balance: v}); err != nil {
				return nil, nil, fmt.Errorf("update wallet: %w", err)
			}
		}
	}
	return results, bal, nil
}

func tsOrNull(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}
