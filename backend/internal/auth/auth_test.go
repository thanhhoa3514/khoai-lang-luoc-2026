package auth_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/testutil"
)

func TestJWTAndCrypto(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	t.Parallel()

	mgr := auth.NewJWTManager([]byte("test-secret-key-32-bytes-minimum"), "goodneighbors")
	uid, did, sid := uuid.New(), uuid.New(), uuid.New()

	tok, exp, err := mgr.Issue(uid, did, sid)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if time.Until(exp) < 14*time.Minute {
		t.Fatalf("exp quá ngắn: %v", exp)
	}
	claims, err := mgr.Verify(tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Subject != uid || claims.DeviceID != did || claims.SessionID != sid {
		t.Fatalf("claims mismatch: %+v", claims)
	}

	// Token bị sửa chữ ký => ErrInvalidToken.
	if _, err := mgr.Verify(tok + "x"); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("muốn ErrInvalidToken, nhận %v", err)
	}

	// Mã hóa AES-256-GCM cho apple_refresh_token.
	key := bytes.Repeat([]byte{0x42}, 32)
	ct, err := auth.EncryptAESGCM(key, []byte("apple-refresh-secret"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	pt, err := auth.DecryptAESGCM(key, ct)
	if err != nil || string(pt) != "apple-refresh-secret" {
		t.Fatalf("decrypt = %q, err = %v", string(pt), err)
	}
}

func TestAppAttestVerifier(t *testing.T) {
	t.Parallel()
	v := auth.NewAppAttestVerifier([]byte("secret"), "TEAM123", "com.goodneighbors.app", true)
	ch, err := v.IssueChallenge()
	if err != nil {
		t.Fatalf("issue challenge: %v", err)
	}
	if err := v.VerifyChallenge(ch); err != nil {
		t.Fatalf("verify challenge: %v", err)
	}
	if err := v.VerifyChallenge(ch + "bad"); !errors.Is(err, auth.ErrInvalidAttest) {
		t.Fatalf("muốn ErrInvalidAttest khi sửa challenge, nhận %v", err)
	}

	// Attestation hợp lệ chứa rpIdHash = sha256(TEAM123.com.goodneighbors.app) và keyID 32 byte.
	rpHash := sha256.Sum256([]byte("TEAM123.com.goodneighbors.app"))
	attBytes := append(append([]byte{0xa3, 0x01, 0x02}, rpHash[:]...), make([]byte, 16)...)
	keyID := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32))
	attB64 := base64.StdEncoding.EncodeToString(attBytes)

	res, err := v.VerifyAttestation(context.Background(), keyID, ch, attB64)
	if err != nil || res.KeyID != keyID {
		t.Fatalf("verify attestation thất bại: res=%+v err=%v", res, err)
	}

	// Thiếu attestation trong chế độ require=true => từ chối.
	if _, err := v.VerifyAttestation(context.Background(), "", "", ""); !errors.Is(err, auth.ErrInvalidAttest) {
		t.Fatalf("muốn ErrInvalidAttest khi thiếu attestation, nhận %v", err)
	}
}

func TestAuthMiddlewareFailOpen(t *testing.T) {
	t.Parallel()
	mgr := auth.NewJWTManager([]byte("secret-32-bytes-long-for-testing"), "goodneighbors")
	uid, did, sid := uuid.New(), uuid.New(), uuid.New()
	tok, _, err := mgr.Issue(uid, did, sid)
	if err != nil {
		t.Fatal(err)
	}

	var gotUID uuid.UUID
	h := auth.Middleware(mgr, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), platform.NewMetrics("test"))(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				t.Error("thiếu principal")
			}
			gotUID = p.UserID
			w.WriteHeader(http.StatusOK)
		}),
	)

	// Không có header => 401.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/bootstrap", http.NoBody))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, muốn 401", rec.Code)
	}

	// Có Bearer token hợp lệ => 200.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/bootstrap", http.NoBody)
	req.Header.Set("Authorization", "Bearer "+tok)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotUID != uid {
		t.Fatalf("status=%d uid=%v, muốn 200/%v", rec.Code, gotUID, uid)
	}
}

type fakeApple struct {
	sub string
}

func (f fakeApple) VerifyIdentityToken(_ context.Context, _ string) (auth.AppleIdentity, error) {
	return auth.AppleIdentity{Sub: f.sub}, nil
}

func (f fakeApple) ExchangeAuthCode(_ context.Context, _ string) (string, error) {
	return "apple-rt-123", nil
}

func (f fakeApple) RevokeRefreshToken(_ context.Context, _ string) error { return nil }

func TestAuthIntegration(t *testing.T) {
	pool := testutil.StartPostgres(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	jwtMgr := auth.NewJWTManager([]byte("integration-jwt-secret-32-bytes!"), "goodneighbors")
	attest := auth.NewAppAttestVerifier([]byte("integration-jwt-secret-32-bytes!"), "", "com.gn.app", false)
	encKey := bytes.Repeat([]byte{0x7f}, 32)
	svc := auth.NewService(pool, nil, nil, jwtMgr, attest, fakeApple{sub: "apple-sub-001"}, "salt-1", encKey, log, nil)

	t.Run("anonymous + refresh rotation + reuse thu hồi cả family", func(t *testing.T) {
		res1, err := svc.Anonymous(ctx, auth.AnonymousRequest{
			DeviceID:   "idfv-device-1",
			Platform:   "ios",
			AppVersion: "1.0.0",
			AppBuild:   100,
			Timezone:   "America/New_York",
		})
		if err != nil {
			t.Fatalf("anonymous: %v", err)
		}
		if !res1.IsNew || res1.AccessToken == "" || res1.RefreshToken == "" {
			t.Fatalf("kết quả anonymous không hợp lệ: %+v", res1)
		}

		// Xoay vòng lần 1 thành công.
		res2, err := svc.Refresh(ctx, res1.RefreshToken)
		if err != nil {
			t.Fatalf("refresh 1: %v", err)
		}
		if res2.RefreshToken == res1.RefreshToken || res2.UserID != res1.UserID {
			t.Fatalf("refresh phải sinh token mới cùng user")
		}

		// Dùng lại token cũ (res1) => phát hiện reuse, thu hồi CẢ family (kể cả res2)!
		if _, err := svc.Refresh(ctx, res1.RefreshToken); !errors.Is(err, auth.ErrTokenReuse) {
			t.Fatalf("muốn ErrTokenReuse, nhận %v", err)
		}
		// Token mới res2 cùng family giờ cũng bị thu hồi!
		if _, err := svc.Refresh(ctx, res2.RefreshToken); !errors.Is(err, auth.ErrTokenReuse) {
			t.Fatalf("token cùng family phải bị thu hồi sau reuse, nhận %v", err)
		}
	})

	t.Run("link apple và phát hiện gộp khi apple_sub đã thuộc tài khoản khác", func(t *testing.T) {
		uA, err := svc.Anonymous(ctx, auth.AnonymousRequest{
			DeviceID: "idfv-merge-A", Platform: "ios", AppVersion: "1.0", AppBuild: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		linkA, err := svc.LinkApple(ctx, uA.UserID, uA.DeviceID, auth.AppleLinkRequest{
			IdentityToken:     "tok-a",
			AuthorizationCode: "code-a",
		})
		if err != nil || linkA.Merged || linkA.UserID != uA.UserID {
			t.Fatalf("link A thất bại: %+v err=%v", linkA, err)
		}

		// Thiết bị B chơi ẩn danh rồi Sign in with Apple cùng apple_sub => chuyển sang A và đánh dấu B = merged.
		uB, err := svc.Anonymous(ctx, auth.AnonymousRequest{
			DeviceID: "idfv-merge-B", Platform: "ipados", AppVersion: "1.0", AppBuild: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		linkB, err := svc.LinkApple(ctx, uB.UserID, uB.DeviceID, auth.AppleLinkRequest{IdentityToken: "tok-b"})
		if err != nil {
			t.Fatalf("link B: %v", err)
		}
		if !linkB.Merged || linkB.UserID != uA.UserID || linkB.AccessToken == "" {
			t.Fatalf("muốn merged vào A kèm token mới, nhận %+v", linkB)
		}
		accB, err := dbgen.New(pool).GetAccountByID(ctx, uB.UserID)
		if err != nil {
			t.Fatal(err)
		}
		if accB.Status != "merged" || accB.MergedIntoUserID.UUID != uA.UserID {
			t.Fatalf("trạng thái B = %s/%v, muốn merged/%v", accB.Status, accB.MergedIntoUserID, uA.UserID)
		}
	})
}
