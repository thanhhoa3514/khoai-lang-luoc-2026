package billing_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/billing"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/testutil"
)

type testPKI struct {
	roots *x509.CertPool
	x5c   []string
	leaf  *ecdsa.PrivateKey
}

func newTestPKI(t *testing.T) testPKI {
	t.Helper()
	now := time.Now().UTC()

	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Apple Root CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}

	interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Test Apple Intermediate"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	interDER, err := x509.CreateCertificate(rand.Reader, interTmpl, rootCert, &interKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	interCert, err := x509.ParseCertificate(interDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "Test Apple Leaf"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, interCert, &leafKey.PublicKey, interKey)
	if err != nil {
		t.Fatal(err)
	}

	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	return testPKI{
		roots: roots,
		x5c: []string{
			base64.StdEncoding.EncodeToString(leafDER),
			base64.StdEncoding.EncodeToString(interDER),
		},
		leaf: leafKey,
	}
}

func (p testPKI) signJWS(t *testing.T, payload any) string {
	t.Helper()
	hdrBytes, err := json.Marshal(map[string]any{"alg": "ES256", "x5c": p.x5c})
	if err != nil {
		t.Fatal(err)
	}
	payBytes, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	input := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payBytes)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, p.leaf, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestJWSVerifierX5C(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	t.Parallel()

	pki := newTestPKI(t)
	v := billing.NewJWSVerifierWithPool("com.goodneighbors.app", pki.roots)
	nowMs := time.Now().UTC().UnixMilli()

	signed := pki.signJWS(t, billing.TransactionPayload{
		TransactionID:         "100001",
		OriginalTransactionID: "100001",
		BundleID:              "com.goodneighbors.app",
		ProductID:             "com.goodneighbors.app.hints.10",
		Type:                  "Consumable",
		Quantity:              1,
		PurchaseDate:          nowMs,
		Environment:           "Sandbox",
		SignedDate:            nowMs,
	})
	tx, err := v.VerifyTransaction(signed)
	if err != nil {
		t.Fatalf("verify hợp lệ thất bại: %v", err)
	}
	if tx.TransactionID != "100001" {
		t.Fatalf("transactionId = %s", tx.TransactionID)
	}

	// Sai bundleId => lỗi.
	badBundle := pki.signJWS(t, billing.TransactionPayload{
		TransactionID:         "100002",
		OriginalTransactionID: "100002",
		BundleID:              "com.evil.clone",
		ProductID:             "com.evil.clone.hints.10",
		Type:                  "Consumable",
		Quantity:              1,
		PurchaseDate:          nowMs,
		Environment:           "Sandbox",
		SignedDate:            nowMs,
	})
	if _, err := v.VerifyTransaction(badBundle); !errors.Is(err, billing.ErrInvalidJWS) {
		t.Fatalf("muốn ErrInvalidJWS cho sai bundleId, nhận %v", err)
	}

	// Chuỗi chứng chỉ từ Root CA khác => từ chối.
	otherPKI := newTestPKI(t)
	otherV := billing.NewJWSVerifierWithPool("com.goodneighbors.app", otherPKI.roots)
	if _, err := otherV.VerifyTransaction(signed); !errors.Is(err, billing.ErrInvalidJWS) {
		t.Fatalf("muốn ErrInvalidJWS khi Root CA không khớp, nhận %v", err)
	}
}

func TestDefaultCatalogSpecs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tk, ok := billing.ResolveProduct(ctx, nil, "com.goodneighbors.app.toolkit", nil)
	if !ok || len(tk.Items) != 4 || tk.Items[0].Qty != 25 || tk.Items[1].Qty != 10 || tk.Items[2].Qty != 10 || tk.Items[3].Qty != 5 {
		t.Fatalf("toolkit spec sai: %+v", tk)
	}
	st, ok := billing.ResolveProduct(ctx, nil, "com.goodneighbors.app.starter", nil)
	if !ok || !st.OncePerAccount || len(st.Items) != 4 || st.Items[0].Qty != 15 || st.Items[1].Qty != 3 || st.Items[2].Qty != 3 || st.Items[3].Qty != 1 {
		t.Fatalf("starter spec sai: %+v", st)
	}
	pl, ok := billing.ResolveProduct(ctx, nil, "com.goodneighbors.app.plus.yearly", nil)
	if !ok || pl.EntitlementKey != "plus" || len(pl.MonthlyItems) != 2 || pl.MonthlyItems[0].Qty != 5 || pl.MonthlyItems[1].Qty != 5 {
		t.Fatalf("plus spec sai: %+v", pl)
	}
}

func seedBillingUser(ctx context.Context, t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	q := dbgen.New(pool)
	acc, err := q.CreateAccount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateProgress(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if err := q.EnsureWallets(ctx, dbgen.EnsureWalletsParams{UserID: acc.ID, ItemTypes: inventory.ItemTypes}); err != nil {
		t.Fatal(err)
	}
	if err := q.EnsureDefaultCosmetic(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	return acc.ID
}

func TestBillingIntegration(t *testing.T) {
	pool := testutil.StartPostgres(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pki := newTestPKI(t)
	verifier := billing.NewJWSVerifierWithPool("com.goodneighbors.app", pki.roots)
	svc := billing.NewService(pool, nil, nil, verifier, nil, log, nil)

	t.Run("verify và webhook đến đồng thời chỉ cộng đúng 1 lần", func(t *testing.T) {
		defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
		uid := seedBillingUser(ctx, t, pool)
		nowMs := time.Now().UTC().UnixMilli()
		signedTx := pki.signJWS(t, billing.TransactionPayload{
			TransactionID:         "txn-race-001",
			OriginalTransactionID: "txn-race-001",
			BundleID:              "com.goodneighbors.app",
			ProductID:             "com.goodneighbors.app.hints.10",
			Type:                  "Consumable",
			Quantity:              1,
			PurchaseDate:          nowMs,
			AppAccountToken:       uid.String(),
			Environment:           "Sandbox",
			SignedDate:            nowMs,
		})
		notifID := uuid.Must(uuid.NewV7())
		signedNotif := pki.signJWS(t, billing.NotificationPayload{
			NotificationUUID: notifID.String(),
			NotificationType: "ONE_TIME_CHARGE",
			SignedDate:       nowMs,
			Data: billing.NotificationData{
				BundleID:              "com.goodneighbors.app",
				Environment:           "Sandbox",
				SignedTransactionInfo: signedTx,
			},
		})
		if _, _, err := svc.ReceiveWebhook(ctx, signedNotif); err != nil {
			t.Fatalf("receive webhook: %v", err)
		}

		// Chạy song song 10 goroutine verify + webhook worker.
		var wg sync.WaitGroup
		errs := make(chan error, 12)
		for range 10 {
			wg.Go(func() {
				if _, err := svc.Verify(ctx, uid, signedTx); err != nil {
					errs <- err
				}
			})
		}
		wg.Go(func() {
			if err := svc.ProcessWebhook(ctx, notifID); err != nil {
				errs <- err
			}
		})
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("concurrent billing err: %v", err)
		}

		wallets, err := dbgen.New(pool).ListWallets(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wallets {
			if w.ItemType == "hint" && w.Balance != 10 {
				t.Fatalf("hint balance = %d, muốn đúng 10 (không được cộng đúp)", w.Balance)
			}
		}
	})

	t.Run("webhook cũ đến muộn bị skipped và refund thu hồi đúng snapshot", func(t *testing.T) {
		uid := seedBillingUser(ctx, t, pool)
		t1 := time.Now().UTC().Add(-2 * time.Minute)
		t2 := t1.Add(time.Minute)
		tOld := t1.Add(-30 * time.Second)
		exp := time.Now().UTC().Add(30 * 24 * time.Hour).UnixMilli()

		// 1. Mua gói plus (cấp entitlement plus + 5 smart_pencil + 5 check_mistakes).
		subTx := pki.signJWS(t, billing.TransactionPayload{
			TransactionID:         "txn-sub-1",
			OriginalTransactionID: "otid-sub-1",
			BundleID:              "com.goodneighbors.app",
			ProductID:             "com.goodneighbors.app.plus.monthly",
			Type:                  "Auto-Renewable Subscription",
			Quantity:              1,
			PurchaseDate:          t1.UnixMilli(),
			ExpiresDate:           &exp,
			AppAccountToken:       uid.String(),
			Environment:           "Sandbox",
			SignedDate:            t2.UnixMilli(),
		})
		res, err := svc.Verify(ctx, uid, subTx)
		if err != nil || !res.Applied || res.Wallets["smart_pencil"] != 5 || res.Wallets["check_mistakes"] != 5 || len(res.Entitlements) != 1 {
			t.Fatalf("verify plus: res=%+v err=%v", res, err)
		}

		// 2. Webhook EXPIRED cũ hơn last_signed_date => phải bị skipped, entitlement vẫn active.
		oldNotifID := uuid.Must(uuid.NewV7())
		oldNotif := pki.signJWS(t, billing.NotificationPayload{
			NotificationUUID: oldNotifID.String(),
			NotificationType: "EXPIRED",
			SignedDate:       tOld.UnixMilli(),
			Data: billing.NotificationData{
				BundleID:              "com.goodneighbors.app",
				Environment:           "Sandbox",
				SignedTransactionInfo: subTx,
			},
		})
		if _, _, err := svc.ReceiveWebhook(ctx, oldNotif); err != nil {
			t.Fatal(err)
		}
		if err := svc.ProcessWebhook(ctx, oldNotifID); err != nil {
			t.Fatal(err)
		}
		ev, err := dbgen.New(pool).GetWebhookEvent(ctx, oldNotifID)
		if err != nil || ev.Status != "skipped" {
			t.Fatalf("webhook cũ phải có status=skipped, nhận %s (err=%v)", ev.Status, err)
		}

		// 3. Webhook REFUND mới hơn => thu hồi 5 smart_pencil + 5 check_mistakes về 0 và đổi entitlement = revoked.
		refNotifID := uuid.Must(uuid.NewV7())
		t3 := t2.Add(time.Minute)
		refNotif := pki.signJWS(t, billing.NotificationPayload{
			NotificationUUID: refNotifID.String(),
			NotificationType: "REFUND",
			SignedDate:       t3.UnixMilli(),
			Data: billing.NotificationData{
				BundleID:              "com.goodneighbors.app",
				Environment:           "Sandbox",
				SignedTransactionInfo: subTx,
			},
		})
		if _, _, err := svc.ReceiveWebhook(ctx, refNotif); err != nil {
			t.Fatal(err)
		}
		if err := svc.ProcessWebhook(ctx, refNotifID); err != nil {
			t.Fatal(err)
		}
		activeEnts, err := dbgen.New(pool).ListActiveEntitlements(ctx, uid)
		if err != nil || len(activeEnts) != 0 {
			t.Fatalf("sau refund không còn active entitlement, nhận %d (err=%v)", len(activeEnts), err)
		}
		wallets, err := dbgen.New(pool).ListWallets(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wallets {
			if (w.ItemType == "smart_pencil" || w.ItemType == "check_mistakes") && w.Balance != 0 {
				t.Fatalf("sau refund %s = %d, muốn 0", w.ItemType, w.Balance)
			}
		}
	})

	t.Run("starter chỉ cấp 1 lần/tài khoản, lần 2 cấp thay bằng hints.10", func(t *testing.T) {
		uid := seedBillingUser(ctx, t, pool)
		nowMs := time.Now().UTC().UnixMilli()

		// Lần mua 1: cấp đủ starter (15 hint + 3 smart_pencil + 3 check_mistakes + 1 skip_level).
		tx1 := pki.signJWS(t, billing.TransactionPayload{
			TransactionID:         "txn-starter-1",
			OriginalTransactionID: "txn-starter-1",
			BundleID:              "com.goodneighbors.app",
			ProductID:             "com.goodneighbors.app.starter",
			Type:                  "Consumable",
			Quantity:              1,
			PurchaseDate:          nowMs,
			AppAccountToken:       uid.String(),
			Environment:           "Sandbox",
			SignedDate:            nowMs,
		})
		r1, err := svc.Verify(ctx, uid, tx1)
		if err != nil || !r1.Applied {
			t.Fatalf("starter lần 1 lỗi: res=%+v err=%v", r1, err)
		}
		if r1.Wallets["hint"] != 15 || r1.Wallets["smart_pencil"] != 3 || r1.Wallets["check_mistakes"] != 3 || r1.Wallets["skip_level"] != 1 {
			t.Fatalf("ví sau starter lần 1 sai: %+v", r1.Wallets)
		}

		// Replay đúng giao dịch lần 1 => applied=false, không cộng thêm gì.
		r1Dup, err := svc.Verify(ctx, uid, tx1)
		if err != nil || r1Dup.Applied || r1Dup.Wallets["hint"] != 15 {
			t.Fatalf("replay starter lần 1 sai: res=%+v err=%v", r1Dup, err)
		}

		// Lần mua 2 (transaction_id mới): không từ chối giao dịch đã trả tiền, cấp như hints.10 (+10 hint).
		tx2 := pki.signJWS(t, billing.TransactionPayload{
			TransactionID:         "txn-starter-2",
			OriginalTransactionID: "txn-starter-2",
			BundleID:              "com.goodneighbors.app",
			ProductID:             "com.goodneighbors.app.starter",
			Type:                  "Consumable",
			Quantity:              1,
			PurchaseDate:          nowMs + 1000,
			AppAccountToken:       uid.String(),
			Environment:           "Sandbox",
			SignedDate:            nowMs + 1000,
		})
		r2, err := svc.Verify(ctx, uid, tx2)
		if err != nil || !r2.Applied {
			t.Fatalf("starter lần 2 lỗi: res=%+v err=%v", r2, err)
		}
		if r2.Wallets["hint"] != 25 || r2.Wallets["smart_pencil"] != 3 || r2.Wallets["check_mistakes"] != 3 || r2.Wallets["skip_level"] != 1 {
			t.Fatalf("ví sau starter lần 2 phải chỉ +10 hint (25/3/3/1), nhận %+v", r2.Wallets)
		}

		// Hoàn tiền giao dịch lần 2 => trừ đúng 10 hint theo snapshot grants đã lưu!
		refID := uuid.Must(uuid.NewV7())
		refNotif := pki.signJWS(t, billing.NotificationPayload{
			NotificationUUID: refID.String(),
			NotificationType: "REFUND",
			SignedDate:       nowMs + 2000,
			Data: billing.NotificationData{
				BundleID:              "com.goodneighbors.app",
				Environment:           "Sandbox",
				SignedTransactionInfo: tx2,
			},
		})
		if _, _, err := svc.ReceiveWebhook(ctx, refNotif); err != nil {
			t.Fatal(err)
		}
		if err := svc.ProcessWebhook(ctx, refID); err != nil {
			t.Fatal(err)
		}
		wallets, err := dbgen.New(pool).ListWallets(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wallets {
			if w.ItemType == "hint" && w.Balance != 15 {
				t.Fatalf("sau refund starter lần 2, hint phải về 15 (chỉ trừ 10), nhận %d", w.Balance)
			}
		}
	})

	t.Run("quà tháng plus.yearly dùng chung khóa sub_grant:YYYYMM với purchase/renewal", func(t *testing.T) {
		uid := seedBillingUser(ctx, t, pool)
		nov := time.Date(2026, time.November, 28, 12, 0, 0, 0, time.UTC)
		dec := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
		exp := time.Now().UTC().Add(365 * 24 * time.Hour).UnixMilli()

		yearlySvc := billing.NewService(pool, nil, nil, verifier, nil, log, nil).WithClock(func() time.Time { return nov })

		// 1. Mua plus.yearly (gồm dùng thử 7 ngày) trong tháng 202611 => nhận ngay 5+5.
		txYear := pki.signJWS(t, billing.TransactionPayload{
			TransactionID:         "txn-plus-yearly-1",
			OriginalTransactionID: "otid-plus-yearly-1",
			BundleID:              "com.goodneighbors.app",
			ProductID:             "com.goodneighbors.app.plus.yearly",
			Type:                  "Auto-Renewable Subscription",
			Quantity:              1,
			PurchaseDate:          nov.UnixMilli(),
			ExpiresDate:           &exp,
			AppAccountToken:       uid.String(),
			Environment:           "Sandbox",
			SignedDate:            nov.UnixMilli(),
		})
		res, err := yearlySvc.Verify(ctx, uid, txYear)
		if err != nil || !res.Applied || res.Wallets["smart_pencil"] != 5 || res.Wallets["check_mistakes"] != 5 {
			t.Fatalf("verify plus.yearly: res=%+v err=%v", res, err)
		}

		// 2. Job định kỳ chạy trong cùng tháng 202611 => KHÔNG cộng đúp (dùng chung UUIDv5 sub_grant:202611).
		grantedNov, err := yearlySvc.GrantMonthlyPlusItems(ctx)
		if err != nil {
			t.Fatalf("grant nov: %v", err)
		}
		if grantedNov != 0 {
			t.Fatalf("cùng tháng 202611 không được cấp lại, granted=%d", grantedNov)
		}

		// 3. Sang tháng 202612 => job định kỳ cấp +5 smart_pencil + 5 check_mistakes (tổng 10/10).
		yearlySvc.WithClock(func() time.Time { return dec })
		grantedDec1, err := yearlySvc.GrantMonthlyPlusItems(ctx)
		if err != nil || grantedDec1 != 1 {
			t.Fatalf("grant dec lần 1: granted=%d err=%v", grantedDec1, err)
		}
		// Chạy lại trong cùng tháng 202612 => idempotent, granted=0.
		grantedDec2, err := yearlySvc.GrantMonthlyPlusItems(ctx)
		if err != nil || grantedDec2 != 0 {
			t.Fatalf("grant dec lần 2 phải = 0, nhận %d (err=%v)", grantedDec2, err)
		}

		wallets, err := dbgen.New(pool).ListWallets(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wallets {
			if (w.ItemType == "smart_pencil" || w.ItemType == "check_mistakes") && w.Balance != 10 {
				t.Fatalf("sau 2 tháng %s = %d, muốn 10", w.ItemType, w.Balance)
			}
		}
	})

	t.Run("billing.catalog sai JSON ghi slog.Warn và rơi về danh mục mặc định", func(t *testing.T) {
		if _, err := dbgen.New(pool).UpsertConfig(ctx, dbgen.UpsertConfigParams{
			ConfigKey: "billing.catalog",
			Kind:      "remote_config",
			Payload:   []byte(`"wrong-shape-string"`),
			Rules:     []byte(`[]`),
			IsActive:  true,
			UpdatedBy: "test",
		}); err != nil {
			t.Fatal(err)
		}
		cfgStore := remoteconfig.NewStore(pool)
		var buf bytes.Buffer
		warnLog := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

		spec, ok := billing.ResolveProduct(ctx, cfgStore, "com.goodneighbors.app.toolkit", warnLog)
		if !ok || len(spec.Items) != 4 || spec.Items[0].Qty != 25 {
			t.Fatalf("phải rơi về danh mục mặc định toolkit=25, nhận %+v", spec)
		}
		if !strings.Contains(buf.String(), "billing.catalog JSON không hợp lệ") {
			t.Fatalf("thiếu log cảnh báo khi billing.catalog sai JSON, got: %s", buf.String())
		}
	})
}
