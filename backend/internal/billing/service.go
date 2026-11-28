package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/jobargs"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// Namespace UUID tất định cho request_id của ledger phát sinh từ billing (chống cộng/trừ trùng).
var (
	nsGrant  = uuid.MustParse("6a1d5e31-42c0-4a8e-9b7a-111111111111")
	nsRevoke = uuid.MustParse("6a1d5e31-42c0-4a8e-9b7a-333333333333")
)

// MonthlySubGrantRequestID sinh request_id tất định UUIDv5(user_id, "sub_grant:YYYYMM" hoặc "sub_grant:YYYYMM:<itemType>")
// dùng chung giữa luồng purchase/renewal và river periodic job hằng ngày để gói tháng & gói năm
// chỉ nhận quà tháng đúng 1 lần mỗi tháng UTC (design/02-item-economy.md).
func MonthlySubGrantRequestID(userID uuid.UUID, yearMonth, itemType string, totalItems int) uuid.UUID {
	name := "sub_grant:" + yearMonth
	if totalItems > 1 {
		name += ":" + itemType
	}
	return uuid.NewSHA1(userID, []byte(name))
}

// VerifyRequest là input của POST /v1/billing/verify.
type VerifyRequest struct {
	RequestID         string `json:"requestId,omitempty"`
	SignedTransaction string `json:"signedTransaction"`
}

// EntitlementSummary là tóm tắt quyền lợi sau verify.
type EntitlementSummary struct {
	Key       string     `json:"key"`
	ProductID string     `json:"productId"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// VerifyResponse là output của POST /v1/billing/verify.
type VerifyResponse struct {
	Applied       bool                 `json:"applied"`
	TransactionID string               `json:"transactionId"`
	ProductID     string               `json:"productId"`
	Wallets       map[string]int32     `json:"wallets"`
	Entitlements  []EntitlementSummary `json:"entitlements"`
}

// WebhookRequest là payload của App Store Server Notifications V2 (POST /webhooks/appstore).
type WebhookRequest struct {
	SignedPayload string `json:"signedPayload"`
}

// Service xử lý verify giao dịch StoreKit 2, tiếp nhận và chạy worker webhook App Store V2.
type Service struct {
	pool     *pgxpool.Pool
	rdb      *redis.Client
	river    *river.Client[pgx.Tx]
	verifier Verifier
	cfg      *remoteconfig.Store
	log      *slog.Logger
	metrics  *platform.Metrics
	now      func() time.Time
}

// NewService khởi tạo billing.Service.
func NewService(
	pool *pgxpool.Pool,
	rdb *redis.Client,
	rc *river.Client[pgx.Tx],
	verifier Verifier,
	cfg *remoteconfig.Store,
	log *slog.Logger,
	m *platform.Metrics,
) *Service {
	return &Service{
		pool:     pool,
		rdb:      rdb,
		river:    rc,
		verifier: verifier,
		cfg:      cfg,
		log:      log,
		metrics:  m,
		now:      time.Now,
	}
}

// WithClock đặt hàm lấy giờ (tiện cho test tất định).
func (s *Service) WithClock(fn func() time.Time) *Service {
	if fn != nil {
		s.now = fn
	}
	return s
}

// Verify xác thực JWS giao dịch StoreKit 2 từ client và cấp vật phẩm/entitlement idempotent.
func (s *Service) Verify(ctx context.Context, userID uuid.UUID, signedTransaction string) (VerifyResponse, error) {
	txInfo, err := s.verifier.VerifyTransaction(signedTransaction)
	if err != nil {
		return VerifyResponse{}, err
	}
	if txInfo.AppAccountToken != "" {
		tokUID, err := uuid.Parse(txInfo.AppAccountToken)
		if err != nil || tokUID != userID {
			return VerifyResponse{}, ErrAccountMismatch
		}
	}
	spec, ok := ResolveProduct(ctx, s.cfg, txInfo.ProductID, s.log)
	if !ok {
		return VerifyResponse{}, fmt.Errorf("%w: %s", ErrUnknownProduct, txInfo.ProductID)
	}

	var (
		applied bool
		wallets map[string]int32
		ents    []EntitlementSummary
	)
	err = platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var txErr error
		applied, wallets, txErr = s.applyPurchaseTx(ctx, tx, userID, txInfo, spec, "purchase", "client_verify")
		if txErr != nil {
			return txErr
		}
		ents, txErr = loadEntitlementSummaries(ctx, dbgen.New(tx), userID)
		return txErr
	})
	if err != nil {
		return VerifyResponse{}, err
	}

	// Quy tắc 6: Xóa cache Redis ent:{uid} SAU KHI transaction commit.
	auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, userID)

	return VerifyResponse{
		Applied:       applied,
		TransactionID: txInfo.TransactionID,
		ProductID:     txInfo.ProductID,
		Wallets:       wallets,
		Entitlements:  ents,
	}, nil
}

// ReceiveWebhook kiểm tra chữ ký Apple V2, lưu t_billing_webhook_event ON CONFLICT DO NOTHING
// và enqueue river job trong CÙNG transaction, trả nhanh để đáp ứng SLA < 200ms.
func (s *Service) ReceiveWebhook(ctx context.Context, signedPayload string) (uuid.UUID, bool, error) {
	notif, err := s.verifier.VerifyNotification(signedPayload)
	if err != nil {
		return uuid.Nil, false, err
	}
	notifUUID, err := uuid.Parse(notif.NotificationUUID)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("%w: notificationUUID không phải UUID", ErrInvalidJWS)
	}

	// Giải mã nhẹ phần signedTransactionInfo (nếu có) để trích original_transaction_id/transaction_id lưu cột tra cứu.
	var otid, txnID string
	if notif.Data.SignedTransactionInfo != "" {
		if txInfo, err := s.verifier.VerifyTransaction(notif.Data.SignedTransactionInfo); err == nil {
			otid = txInfo.OriginalTransactionID
			txnID = txInfo.TransactionID
		}
	}

	var inserted bool
	err = platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		_, insErr := q.InsertWebhookEvent(ctx, dbgen.InsertWebhookEventParams{
			NotificationUuid:      notifUUID,
			Environment:           notif.Data.Environment,
			NotificationType:      notif.NotificationType,
			Subtype:               textOrNull(notif.Subtype),
			OriginalTransactionID: textOrNull(otid),
			TransactionID:         textOrNull(txnID),
			SignedDate:            pgtype.Timestamptz{Time: msToTime(notif.SignedDate), Valid: true},
			Payload:               notif.RawJSON,
		})
		if errors.Is(insErr, pgx.ErrNoRows) {
			inserted = false
			return nil
		}
		if insErr != nil {
			return fmt.Errorf("insert webhook event: %w", insErr)
		}
		inserted = true
		if s.river != nil {
			if _, err := s.river.InsertTx(ctx, tx, jobargs.BillingWebhookArgs{
				NotificationUUID: notifUUID,
			}, nil); err != nil {
				return fmt.Errorf("enqueue webhook job: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, false, err
	}
	return notifUUID, inserted, nil
}

// ProcessWebhook được river worker gọi để xử lý một bản ghi t_billing_webhook_event.
func (s *Service) ProcessWebhook(ctx context.Context, notificationUUID uuid.UUID) error {
	var (
		notif      NotificationPayload
		txInfo     *TransactionPayload
		renewInfo  *RenewalInfoPayload
		spec       ProductSpec
		hasSpec    bool
		affectedID uuid.UUID
		finalState string
	)

	// Bước 1: Đọc payload để verify JWS bên ngoài transaction (không giữ lock DB khi verify crypto).
	evHead, err := dbgen.New(s.pool).GetWebhookEvent(ctx, notificationUUID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load webhook payload: %w", err)
	}
	notifType := evHead.NotificationType
	if err := json.Unmarshal(evHead.Payload, &notif); err != nil {
		return s.failWebhook(ctx, notificationUUID, notifType, fmt.Errorf("unmarshal webhook payload: %w", err))
	}
	if notif.Data.SignedTransactionInfo != "" {
		t, err := s.verifier.VerifyTransaction(notif.Data.SignedTransactionInfo)
		if err != nil {
			return s.failWebhook(ctx, notificationUUID, notifType, fmt.Errorf("verify inner transaction: %w", err))
		}
		txInfo = &t
		spec, hasSpec = ResolveProduct(ctx, s.cfg, t.ProductID, s.log)
	}
	if notif.Data.SignedRenewalInfo != "" {
		r, err := s.verifier.VerifyRenewalInfo(notif.Data.SignedRenewalInfo)
		if err != nil {
			return s.failWebhook(ctx, notificationUUID, notifType, fmt.Errorf("verify inner renewal: %w", err))
		}
		renewInfo = &r
	}

	// Bước 2: Xử lý trong một transaction tuân thủ thứ tự khóa (wallet -> billing_txn -> ledger -> entitlement).
	err = platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		ev, err := q.LockWebhookEvent(ctx, notificationUUID)
		if err != nil {
			return err
		}
		if ev.Status == "processed" || ev.Status == "skipped" {
			finalState = ev.Status
			return nil
		}

		userID, foundUser, err := resolveWebhookUser(ctx, q, txInfo, ev.OriginalTransactionID.String)
		if err != nil {
			return err
		}
		if !foundUser {
			finalState = "skipped"
			return q.MarkWebhookProcessed(ctx, dbgen.MarkWebhookProcessedParams{
				NotificationUuid: notificationUUID,
				Status:           "skipped",
			})
		}
		affectedID = userID
		signedAt := msToTime(notif.SignedDate)

		switch notif.NotificationType {
		case "SUBSCRIBED", "DID_RENEW", "OFFER_REDEEMED", "ONE_TIME_CHARGE":
			if txInfo == nil || !hasSpec {
				finalState = "skipped"
			} else {
				kind := "purchase"
				if notif.NotificationType == "DID_RENEW" {
					kind = "renewal"
				}
				if _, _, err := s.applyPurchaseTx(ctx, tx, userID, *txInfo, spec, kind, "webhook"); err != nil {
					return err
				}
				finalState = "processed"
			}

		case "DID_FAIL_TO_RENEW", "EXPIRED", "DID_CHANGE_RENEWAL_STATUS", "DID_CHANGE_RENEWAL_PREF", "GRACE_PERIOD_EXPIRED":
			otid := ev.OriginalTransactionID.String
			if otid == "" && txInfo != nil {
				otid = txInfo.OriginalTransactionID
			}
			if otid == "" && renewInfo != nil {
				otid = renewInfo.OriginalTransactionID
			}
			if otid == "" {
				finalState = "skipped"
				break
			}
			status, exp, autoRenew := deriveEntitlementUpdate(notif.NotificationType, notif.Subtype, txInfo, renewInfo)
			if status == "" {
				// DID_CHANGE_RENEWAL_STATUS không đổi status, chỉ đổi auto_renew.
				cur, getErr := q.GetEntitlementByOTID(ctx, textOrNull(otid))
				if errors.Is(getErr, pgx.ErrNoRows) {
					finalState = "skipped"
					break
				}
				if getErr != nil {
					return getErr
				}
				status = cur.Status
			}
			_, updErr := q.UpdateEntitlementByOTID(ctx, dbgen.UpdateEntitlementByOTIDParams{
				OriginalTransactionID: textOrNull(otid),
				Status:                status,
				ExpiresAt:             exp,
				AutoRenew:             autoRenew,
				LastSignedDate:        pgtype.Timestamptz{Time: signedAt, Valid: true},
			})
			switch {
			case errors.Is(updErr, pgx.ErrNoRows):
				// Bản tin cũ đến muộn (signed_date <= last_signed_date) => skipped.
				finalState = "skipped"
			case updErr != nil:
				return fmt.Errorf("update entitlement: %w", updErr)
			default:
				finalState = "processed"
			}

		case "REFUND", "REVOKE":
			if txInfo == nil {
				finalState = "skipped"
				break
			}
			kind := "refund"
			if notif.NotificationType == "REVOKE" {
				kind = "revoke"
			}
			if err := s.applyRefundTx(ctx, tx, userID, *txInfo, kind, signedAt); err != nil {
				return err
			}
			finalState = "processed"

		case "REFUND_REVERSED":
			if txInfo == nil || !hasSpec {
				finalState = "skipped"
				break
			}
			if _, _, err := s.applyPurchaseTx(ctx, tx, userID, *txInfo, spec, "refund_reversed", "webhook"); err != nil {
				return err
			}
			finalState = "processed"

		default:
			finalState = "skipped"
		}

		return q.MarkWebhookProcessed(ctx, dbgen.MarkWebhookProcessedParams{
			NotificationUuid: notificationUUID,
			Status:           finalState,
		})
	})
	if err != nil {
		return s.failWebhook(ctx, notificationUUID, notifType, err)
	}

	if s.metrics != nil {
		s.metrics.WebhookEvents.WithLabelValues(notifType, finalState).Inc()
	}
	// Quy tắc 6: Xóa cache ent:{uid} SAU commit.
	if affectedID != uuid.Nil {
		auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, affectedID)
	}
	return nil
}

// ReconcileExpiredEntitlements đánh dấu expired cho các entitlement quá hạn > 24h mà chưa nhận webhook EXPIRED.
func (s *Service) ReconcileExpiredEntitlements(ctx context.Context) (int, error) {
	cutoff := s.now().UTC().Add(-24 * time.Hour)
	q := dbgen.New(s.pool)
	rows, err := q.ListExpiredActiveEntitlements(ctx, dbgen.ListExpiredActiveEntitlementsParams{
		ExpiresAt: pgtype.Timestamptz{Time: cutoff, Valid: true},
		Limit:     500,
	})
	if err != nil {
		return 0, fmt.Errorf("list expired entitlements: %w", err)
	}
	updatedUsers := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		if err := q.MarkEntitlementExpired(ctx, r.ID); err != nil {
			return len(updatedUsers), err
		}
		updatedUsers = append(updatedUsers, r.UserID)
	}
	for _, uid := range updatedUsers {
		auth.DeleteEntitlementCache(ctx, s.rdb, s.log, s.metrics, uid)
	}
	return len(updatedUsers), nil
}

// GrantMonthlyPlusItems được river periodic job gọi hằng ngày: cấp subscription_grant = monthlyItems
// cho mọi user có entitlement "plus" còn hiệu lực (bao gồm gói năm và giai đoạn dùng thử 7 ngày).
// Dùng chung request_id UUIDv5(user_id, "sub_grant:YYYYMM[:<item>]") với luồng purchase/renewal nên chỉ cộng 1 lần/tháng UTC.
func (s *Service) GrantMonthlyPlusItems(ctx context.Context) (grantedUsers int, err error) {
	ym := s.now().UTC().Format("200601")
	rows, err := dbgen.New(s.pool).ListActivePlusUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("list active plus users: %w", err)
	}
	for _, r := range rows {
		items := DefaultPlusMonthlyItems()
		if spec, ok := ResolveProduct(ctx, s.cfg, r.ProductID, s.log); ok && len(spec.MonthlyItems) > 0 {
			items = spec.MonthlyItems
		}
		ops := make([]inventory.Op, 0, len(items))
		for _, g := range items {
			if g.Qty <= 0 {
				continue
			}
			ops = append(ops, inventory.Op{
				RequestID: MonthlySubGrantRequestID(r.UserID, ym, g.Item, len(items)),
				ItemType:  g.Item,
				Delta:     g.Qty,
				Reason:    "subscription_grant",
				Source:    "system",
				LevelRef:  "M" + ym,
			})
		}
		if len(ops) == 0 {
			continue
		}
		var newlyGranted bool
		txErr := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			res, _, err := inventory.ApplyOps(ctx, tx, r.UserID, ops)
			if err != nil {
				return err
			}
			for _, itemRes := range res {
				if !itemRes.Replayed && itemRes.DeltaApplied > 0 {
					newlyGranted = true
				}
			}
			return nil
		})
		if txErr != nil {
			return grantedUsers, fmt.Errorf("grant monthly plus %s: %w", r.UserID, txErr)
		}
		if newlyGranted {
			grantedUsers++
		}
	}
	return grantedUsers, nil
}

func (s *Service) applyPurchaseTx(
	ctx context.Context,
	tx pgx.Tx,
	userID uuid.UUID,
	info TransactionPayload,
	spec ProductSpec,
	kind, source string,
) (bool, map[string]int32, error) {
	q := dbgen.New(tx)

	// 1. Khóa ví TRƯỚC theo thứ tự item_type (db-design.md mục 3).
	walletRows, err := q.LockWallets(ctx, userID)
	if err != nil {
		return false, nil, fmt.Errorf("lock wallets: %w", err)
	}
	wallets := make(map[string]int32, len(walletRows))
	for _, w := range walletRows {
		wallets[w.ItemType] = w.Balance
	}

	// Starter chỉ mua 1 lần/tài khoản (02-item-economy.md): lần mua thứ 2 (transaction_id khác)
	// không từ chối giao dịch đã trả tiền mà cấp thay bằng hints.10 và ghi log cảnh báo.
	effectiveSpec := spec
	if spec.OncePerAccount && kind == "purchase" {
		alreadyBought, checkErr := q.HasOtherPurchaseOfProduct(ctx, dbgen.HasOtherPurchaseOfProductParams{
			UserID:        uuid.NullUUID{UUID: userID, Valid: true},
			ProductID:     info.ProductID,
			Environment:   info.Environment,
			TransactionID: info.TransactionID,
		})
		if checkErr != nil {
			return false, nil, fmt.Errorf("check prior starter purchase: %w", checkErr)
		}
		if alreadyBought {
			effectiveSpec = FallbackHints10Spec()
			if s.log != nil {
				s.log.WarnContext(ctx, "starter mua lần hai, cấp thay bằng hints.10",
					"user_id", userID,
					"product_id", info.ProductID,
					"transaction_id", info.TransactionID,
					"environment", info.Environment,
				)
			}
		}
	}

	// Tính snapshot grants để lưu vào t_billing_transaction (dùng cho refund sau này).
	qty := max(info.Quantity, 1)
	grants := make([]ItemGrant, 0, len(effectiveSpec.Items)+len(effectiveSpec.MonthlyItems))
	if kind != "renewal" {
		for _, g := range effectiveSpec.Items {
			grants = append(grants, ItemGrant{Item: g.Item, Qty: g.Qty * qty})
		}
	}
	for _, g := range effectiveSpec.MonthlyItems {
		grants = append(grants, ItemGrant{Item: g.Item, Qty: g.Qty})
	}
	grantsJSON, err := json.Marshal(grants)
	if err != nil {
		return false, nil, err
	}

	// 2. Ghi sổ cái billing: ON CONFLICT (environment, transaction_id, kind) DO NOTHING.
	txnID, err := q.InsertBillingTransaction(ctx, dbgen.InsertBillingTransactionParams{
		UserID:                uuid.NullUUID{UUID: userID, Valid: true},
		Environment:           info.Environment,
		Store:                 "app_store",
		Kind:                  kind,
		TransactionID:         info.TransactionID,
		OriginalTransactionID: info.OriginalTransactionID,
		ProductID:             info.ProductID,
		ProductType:           mapAppleProductType(info.Type, effectiveSpec),
		Quantity:              qty,
		PriceMilli:            int8OrNull(info.Price),
		Currency:              textOrNull(info.Currency),
		Storefront:            textOrNull(info.Storefront),
		Grants:                grantsJSON,
		PurchasedAt:           pgtype.Timestamptz{Time: msToTime(info.PurchaseDate), Valid: true},
		RevocationReason:      int2OrNull(info.RevocationReason),
		Source:                source,
		SignedPayload:         info.RawJSON,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Giao dịch đã được xử lý trước đó (verify/webhook đến đồng thời) => dừng, không cộng lần hai.
		return false, wallets, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("insert billing txn: %w", err)
	}

	// 3. Cấp vật phẩm vào ledger + wallet.
	ops := make([]inventory.Op, 0, len(grants))
	if kind != "renewal" {
		for _, g := range effectiveSpec.Items {
			ops = append(ops, inventory.Op{
				RequestID: uuid.NewSHA1(nsGrant, []byte(txnID.String()+":"+g.Item)),
				ItemType:  g.Item,
				Delta:     g.Qty * qty,
				Reason:    "iap_grant",
				Source:    ledgerSource(source),
				RefTxnID:  uuid.NullUUID{UUID: txnID, Valid: true},
			})
		}
	}
	ym := msToTime(info.PurchaseDate).UTC().Format("200601")
	for _, g := range effectiveSpec.MonthlyItems {
		ops = append(ops, inventory.Op{
			RequestID: MonthlySubGrantRequestID(userID, ym, g.Item, len(effectiveSpec.MonthlyItems)),
			ItemType:  g.Item,
			Delta:     g.Qty,
			Reason:    "subscription_grant",
			Source:    ledgerSource(source),
			LevelRef:  "M" + ym,
			RefTxnID:  uuid.NullUUID{UUID: txnID, Valid: true},
		})
	}
	if len(ops) > 0 {
		_, wallets, err = inventory.ApplyOps(ctx, tx, userID, ops)
		if err != nil {
			return false, nil, err
		}
	}

	// 4. Cấp cosmetic nếu sản phẩm là theme.
	if effectiveSpec.CosmeticType != "" && effectiveSpec.CosmeticID != "" {
		if err := q.GrantCosmetic(ctx, dbgen.GrantCosmeticParams{
			UserID:       userID,
			CosmeticType: effectiveSpec.CosmeticType,
			CosmeticID:   effectiveSpec.CosmeticID,
			Source:       "iap",
			SourceTxnID:  uuid.NullUUID{UUID: txnID, Valid: true},
		}); err != nil {
			return false, nil, fmt.Errorf("grant cosmetic: %w", err)
		}
	}

	// 5. Upsert entitlement nếu là remove_ads hoặc plus (chỉ ghi đè khi last_signed_date mới hơn).
	if effectiveSpec.EntitlementKey != "" {
		var expiresAt pgtype.Timestamptz
		if info.ExpiresDate != nil && *info.ExpiresDate > 0 {
			expiresAt = pgtype.Timestamptz{Time: msToTime(*info.ExpiresDate), Valid: true}
		}
		signedAt := msToTime(info.SignedDate)
		if info.SignedDate == 0 {
			signedAt = msToTime(info.PurchaseDate)
		}
		_, upErr := q.UpsertEntitlement(ctx, dbgen.UpsertEntitlementParams{
			UserID:                userID,
			EntitlementKey:        effectiveSpec.EntitlementKey,
			Environment:           info.Environment,
			ProductID:             info.ProductID,
			OriginalTransactionID: textOrNull(info.OriginalTransactionID),
			Status:                "active",
			AutoRenew:             pgtype.Bool{Bool: effectiveSpec.ProductType == "auto_renewable", Valid: effectiveSpec.ProductType == "auto_renewable"},
			StartsAt:              pgtype.Timestamptz{Time: msToTime(info.PurchaseDate), Valid: true},
			ExpiresAt:             expiresAt,
			LastSignedDate:        pgtype.Timestamptz{Time: signedAt, Valid: true},
		})
		if upErr != nil && !errors.Is(upErr, pgx.ErrNoRows) {
			return false, nil, fmt.Errorf("upsert entitlement: %w", upErr)
		}
	}
	return true, wallets, nil
}

func (s *Service) applyRefundTx(
	ctx context.Context,
	tx pgx.Tx,
	userID uuid.UUID,
	info TransactionPayload,
	kind string,
	signedAt time.Time,
) error {
	q := dbgen.New(tx)
	// 1. Khóa ví trước theo thứ tự item_type.
	if _, err := q.LockWallets(ctx, userID); err != nil {
		return fmt.Errorf("lock wallets: %w", err)
	}

	origTxn, origErr := q.GetPurchaseTransaction(ctx, dbgen.GetPurchaseTransactionParams{
		Environment:   info.Environment,
		TransactionID: info.TransactionID,
	})
	grantsBytes := []byte("[]")
	if origErr == nil && len(origTxn.Grants) > 0 {
		grantsBytes = origTxn.Grants
	} else if origErr != nil && !errors.Is(origErr, pgx.ErrNoRows) {
		return fmt.Errorf("get original txn: %w", origErr)
	}

	// 2. Chèn dòng refund/revoke append-only.
	refundID, err := q.InsertBillingTransaction(ctx, dbgen.InsertBillingTransactionParams{
		UserID:                uuid.NullUUID{UUID: userID, Valid: true},
		Environment:           info.Environment,
		Store:                 "app_store",
		Kind:                  kind,
		TransactionID:         info.TransactionID,
		OriginalTransactionID: info.OriginalTransactionID,
		ProductID:             info.ProductID,
		ProductType:           mapAppleProductType(info.Type, ProductSpec{}),
		Quantity:              max(info.Quantity, 1),
		PriceMilli:            int8OrNull(info.Price),
		Currency:              textOrNull(info.Currency),
		Storefront:            textOrNull(info.Storefront),
		Grants:                grantsBytes,
		PurchasedAt:           pgtype.Timestamptz{Time: msToTime(info.PurchaseDate), Valid: true},
		RevocationReason:      int2OrNull(info.RevocationReason),
		Source:                "webhook",
		SignedPayload:         info.RawJSON,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("insert refund txn: %w", err)
	}

	// 3. Thu hồi đúng số lượng vật phẩm đã cấp trong snapshot (kẹp >= 0, không phạt thêm).
	var grants []ItemGrant
	if err := json.Unmarshal(grantsBytes, &grants); err == nil && len(grants) > 0 {
		ops := make([]inventory.Op, 0, len(grants))
		for _, g := range grants {
			if g.Qty <= 0 {
				continue
			}
			ops = append(ops, inventory.Op{
				RequestID: uuid.NewSHA1(nsRevoke, []byte(refundID.String()+":"+g.Item)),
				ItemType:  g.Item,
				Delta:     -g.Qty,
				Reason:    "refund_revoke",
				Source:    "webhook",
				RefTxnID:  uuid.NullUUID{UUID: refundID, Valid: true},
			})
		}
		if len(ops) > 0 {
			if _, _, err := inventory.ApplyOps(ctx, tx, userID, ops); err != nil {
				return err
			}
		}
	}

	// 4. Thu hồi cosmetic nếu giao dịch gốc cấp theme; nếu đang trang bị thì chuyển về theme_default.
	if origErr == nil {
		revoked, err := q.RevokeCosmeticsByTxn(ctx, dbgen.RevokeCosmeticsByTxnParams{
			UserID:      userID,
			SourceTxnID: uuid.NullUUID{UUID: origTxn.ID, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("revoke cosmetics: %w", err)
		}
		if len(revoked) > 0 {
			if err := q.EquipDefaultThemeIfNone(ctx, userID); err != nil {
				return fmt.Errorf("equip default theme: %w", err)
			}
		}
	}

	// 5. Thu hồi entitlement theo original_transaction_id.
	_, updErr := q.UpdateEntitlementByOTID(ctx, dbgen.UpdateEntitlementByOTIDParams{
		OriginalTransactionID: textOrNull(info.OriginalTransactionID),
		Status:                "revoked",
		AutoRenew:             pgtype.Bool{Bool: false, Valid: true},
		LastSignedDate:        pgtype.Timestamptz{Time: signedAt, Valid: true},
	})
	if updErr != nil && !errors.Is(updErr, pgx.ErrNoRows) {
		return fmt.Errorf("revoke entitlement: %w", updErr)
	}
	return nil
}

func resolveWebhookUser(ctx context.Context, q *dbgen.Queries, txInfo *TransactionPayload, otid string) (uuid.UUID, bool, error) {
	var uid uuid.UUID
	if txInfo != nil && txInfo.AppAccountToken != "" {
		if parsed, err := uuid.Parse(txInfo.AppAccountToken); err == nil {
			uid = parsed
		}
	}
	if uid == uuid.Nil && otid != "" {
		if ent, err := q.GetEntitlementByOTID(ctx, textOrNull(otid)); err == nil {
			uid = ent.UserID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, err
		}
	}
	if uid == uuid.Nil && otid != "" {
		if found, err := q.FindUserByOTID(ctx, otid); err == nil && found.Valid {
			uid = found.UUID
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, err
		}
	}
	if uid == uuid.Nil {
		return uuid.Nil, false, nil
	}
	// Nếu tài khoản đã gộp sang tài khoản khác => đi theo merged_into_user_id.
	acc, err := q.GetAccountByID(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	if acc.Status == "merged" && acc.MergedIntoUserID.Valid {
		return acc.MergedIntoUserID.UUID, true, nil
	}
	return acc.ID, true, nil
}

func deriveEntitlementUpdate(notifType, subtype string, txInfo *TransactionPayload, renewInfo *RenewalInfoPayload) (status string, exp pgtype.Timestamptz, autoRenew pgtype.Bool) {
	if txInfo != nil && txInfo.ExpiresDate != nil && *txInfo.ExpiresDate > 0 {
		exp = pgtype.Timestamptz{Time: msToTime(*txInfo.ExpiresDate), Valid: true}
	}
	if renewInfo != nil {
		autoRenew = pgtype.Bool{Bool: renewInfo.AutoRenewStatus == 1, Valid: true}
		if renewInfo.GracePeriodExpiresDate != nil && *renewInfo.GracePeriodExpiresDate > 0 && !exp.Valid {
			exp = pgtype.Timestamptz{Time: msToTime(*renewInfo.GracePeriodExpiresDate), Valid: true}
		}
	}
	switch notifType {
	case "DID_FAIL_TO_RENEW":
		if subtype == "GRACE_PERIOD" {
			status = "grace_period"
		} else {
			status = "billing_retry"
		}
	case "EXPIRED", "GRACE_PERIOD_EXPIRED":
		status = "expired"
		autoRenew = pgtype.Bool{Bool: false, Valid: true}
	case "DID_CHANGE_RENEWAL_STATUS":
		switch subtype {
		case "AUTO_RENEW_DISABLED":
			autoRenew = pgtype.Bool{Bool: false, Valid: true}
		case "AUTO_RENEW_ENABLED":
			autoRenew = pgtype.Bool{Bool: true, Valid: true}
		}
	}
	return status, exp, autoRenew
}

func (s *Service) failWebhook(ctx context.Context, id uuid.UUID, notifType string, cause error) error {
	if s.metrics != nil {
		s.metrics.WebhookEvents.WithLabelValues(notifType, "failed").Inc()
	}
	_ = dbgen.New(s.pool).MarkWebhookFailed(ctx, dbgen.MarkWebhookFailedParams{
		NotificationUuid: id,
		LastError:        textOrNull(cause.Error()),
	})
	return cause
}

func loadEntitlementSummaries(ctx context.Context, q *dbgen.Queries, uid uuid.UUID) ([]EntitlementSummary, error) {
	rows, err := q.ListActiveEntitlements(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]EntitlementSummary, 0, len(rows))
	for _, r := range rows {
		s := EntitlementSummary{
			Key:       r.EntitlementKey,
			ProductID: r.ProductID,
			Status:    r.Status,
		}
		if r.ExpiresAt.Valid {
			t := r.ExpiresAt.Time.UTC()
			s.ExpiresAt = &t
		}
		out = append(out, s)
	}
	return out, nil
}

func ledgerSource(billingSource string) string {
	if billingSource == "webhook" {
		return "webhook"
	}
	return "iap"
}

func textOrNull(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func int8OrNull(p *int64) pgtype.Int8 {
	if p == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *p, Valid: true}
}

func int2OrNull(p *int16) pgtype.Int2 {
	if p == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: *p, Valid: true}
}
