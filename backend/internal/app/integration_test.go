package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/goodneighbors/backend/internal/admin"
	"github.com/goodneighbors/backend/internal/app"
	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/bootstrap"
	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/platform/httpx"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/syncsvc"
	"github.com/goodneighbors/backend/internal/testutil"
	"github.com/goodneighbors/backend/internal/user"
)

func doJSON(t *testing.T, client *http.Client, method, url, bearer string, body any) (int, []byte, http.Header) {
	t.Helper()
	var rdr io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw, resp.Header
}

func TestEndToEndBackendFlows(t *testing.T) {
	pool := testutil.StartPostgres(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics := platform.NewMetrics("test")
	cfg := platform.Config{
		AppEnv:               "dev",
		JWTSecret:            []byte("e2e-test-jwt-secret-32-bytes-ok!"),
		JWTIssuer:            "goodneighbors",
		DeviceHashSalt:       "e2e-salt",
		TokenEncKey:          bytes.Repeat([]byte{0x5a}, 32),
		AdminToken:           "super-secret-admin-token",
		AppleBundleID:        "com.goodneighbors.app",
		AppleAttestRequire:   false,
		AppleAllowUnverified: true,
		CDNBaseURL:           "https://cdn.example.test",
	}

	deps, err := app.BuildDeps(cfg, log, pool, nil, metrics, false)
	if err != nil {
		t.Fatalf("build deps: %v", err)
	}
	srv := httptest.NewServer(httpx.Chain(app.Routes(deps), log, metrics, 5*time.Second))
	defer srv.Close()
	client := srv.Client()

	// 0. Kiểm tra 3 trang pháp lý công khai (/privacy, /terms, /support) không cần auth, Cache-Control public max-age=3600.
	for _, path := range []string{"/privacy", "/terms", "/support"} {
		lCode, lRaw, lHdr := doJSON(t, client, http.MethodGet, srv.URL+path, "", nil)
		if lCode != http.StatusOK || lHdr.Get("Content-Type") != "text/html; charset=utf-8" || lHdr.Get("Cache-Control") != "public, max-age=3600" || len(lRaw) == 0 {
			t.Fatalf("legal %s lỗi: code=%d ct=%q cc=%q", path, lCode, lHdr.Get("Content-Type"), lHdr.Get("Cache-Control"))
		}
	}

	// 1. Admin nạp config, pack manifest (2 version + publish + rollback), và đề Daily hôm nay + hôm qua + tương lai.
	adminTok := cfg.AdminToken
	code, _, _ := doJSON(t, client, http.MethodGet, srv.URL+"/admin/configs", "wrong-token", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("admin token sai phải trả 401, nhận %d", code)
	}

	code, raw, _ := doJSON(t, client, http.MethodPut, srv.URL+"/admin/configs/ads.interstitial", adminTok, admin.UpsertConfigRequest{
		Kind:    "remote_config",
		Payload: json.RawMessage(`{"minIntervalSec":90}`),
		Reason:  "initial config",
	})
	if code != http.StatusOK {
		t.Fatalf("upsert config 1: %d %s", code, raw)
	}
	code, raw, _ = doJSON(t, client, http.MethodPut, srv.URL+"/admin/configs/ads.interstitial", adminTok, admin.UpsertConfigRequest{
		Kind:    "remote_config",
		Payload: json.RawMessage(`{"minIntervalSec":120}`),
		Reason:  "increase interval",
	})
	if code != http.StatusOK {
		t.Fatalf("upsert config 2: %d %s", code, raw)
	}
	// Kiểm tra audit log có 2 bản ghi (insert + update) và rollback về bản đầu.
	code, raw, _ = doJSON(t, client, http.MethodGet, srv.URL+"/admin/configs/ads.interstitial/audit", adminTok, nil)
	if code != http.StatusOK {
		t.Fatalf("audit log: %d %s", code, raw)
	}
	var auditResp struct {
		Entries []admin.AuditEntryView `json:"entries"`
	}
	if err := json.Unmarshal(raw, &auditResp); err != nil || len(auditResp.Entries) < 2 {
		t.Fatalf("audit entries không đủ: %s", raw)
	}
	// Rollback dùng bản update mới nhất (chứa old_row = 90).
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/admin/configs/ads.interstitial/rollback", adminTok, map[string]any{
		"auditId": auditResp.Entries[0].ID,
		"reason":  "revert test",
	})
	if code != http.StatusOK || !strings.Contains(string(raw), "90") {
		t.Fatalf("rollback config: %d %s", code, raw)
	}

	// Tạo pack v1 & v2, publish v2 rồi rollback về v1.
	sha := strings.Repeat("a", 64)
	for _, ver := range []int32{1, 2} {
		code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/admin/packs", adminTok, admin.CreatePackRequest{
			PackKey: "curated-001", Version: ver, LevelFrom: 1, LevelTo: 60,
			R2Key: "packs/curated-001/v.json.gz", SHA256: sha, SizeBytes: 1024,
			GeneratorVersion: "1.0.0", MinAppBuild: 10,
		})
		if code != http.StatusCreated {
			t.Fatalf("create pack v%d: %d %s", ver, code, raw)
		}
	}
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/admin/packs/curated-001/publish", adminTok, map[string]any{"version": 2})
	if code != http.StatusOK {
		t.Fatalf("publish v2: %d %s", code, raw)
	}
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/admin/packs/curated-001/publish", adminTok, map[string]any{"version": 1})
	if code != http.StatusOK {
		t.Fatalf("rollback v1: %d %s", code, raw)
	}

	// Nạp đề Daily cho cả tuần ISO chứa hôm nay (để kiểm tra quà tuần >= 5 Daily) + ngày mai + 5 ngày sau (không được lộ ở bootstrap).
	today := daily.DateOf(time.Now().UTC())
	dailyItems := []admin.UpsertDailyItem{}
	for _, off := range []int{-6, -5, -4, -3, -2, -1, 0, 1, 5} {
		d := today.AddDays(off)
		dailyItems = append(dailyItems, admin.UpsertDailyItem{
			Date: d.String(), Seed: int64(100 + off), GeneratorVersion: "1.0.0",
			Difficulty: 40, MaxTechnique: 2, GridRows: 3, GridCols: 3,
			Puzzle: json.RawMessage(`{"clues":[]}`), SolutionHash: sha,
		})
	}
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/admin/daily", adminTok, map[string]any{"puzzles": dailyItems})
	if code != http.StatusOK {
		t.Fatalf("upsert daily: %d %s", code, raw)
	}
	// Daily không cho phép maxTechnique > 3 (T4) hoặc lưới > 4x4 (design/01-level-roadmap.md mục 9).
	for _, bad := range []admin.UpsertDailyItem{
		{Date: today.AddDays(10).String(), Seed: 1, GeneratorVersion: "1.0.0", Difficulty: 60, MaxTechnique: 4, GridRows: 4, GridCols: 4, Puzzle: json.RawMessage(`{}`), SolutionHash: sha},
		{Date: today.AddDays(11).String(), Seed: 2, GeneratorVersion: "1.0.0", Difficulty: 50, MaxTechnique: 3, GridRows: 4, GridCols: 5, Puzzle: json.RawMessage(`{}`), SolutionHash: sha},
	} {
		bCode, bRaw, _ := doJSON(t, client, http.MethodPost, srv.URL+"/admin/daily", adminTok, map[string]any{"puzzles": []admin.UpsertDailyItem{bad}})
		if bCode != http.StatusBadRequest {
			t.Fatalf("daily T4 hoặc >4x4 phải bị từ chối 400, nhận %d %s", bCode, bRaw)
		}
	}

	// 2. Auth anonymous cho user A.
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/auth/anonymous", "", auth.AnonymousRequest{
		DeviceID: "device-e2e-1", Platform: "ios", AppVersion: "1.0.0", AppBuild: 100, CountryCode: "US", Timezone: "UTC",
	})
	if code != http.StatusOK {
		t.Fatalf("anonymous: %d %s", code, raw)
	}
	var tokA auth.TokenResponse
	if err := json.Unmarshal(raw, &tokA); err != nil {
		t.Fatal(err)
	}

	// 3. Bootstrap lần 1 => nhận config, pack v1, daily hôm nay+ngày mai (không lộ +5 ngày).
	code, raw, hdr := doJSON(t, client, http.MethodGet, srv.URL+"/v1/bootstrap?app_build=100&country=US&tz_offset_min=0", tokA.AccessToken, nil)
	if code != http.StatusOK {
		t.Fatalf("bootstrap 1: %d %s", code, raw)
	}
	var boot1 bootstrap.Response
	if err := json.Unmarshal(raw, &boot1); err != nil {
		t.Fatal(err)
	}
	if len(boot1.Packs) != 1 || boot1.Packs[0].Version != 1 {
		t.Fatalf("packs phải là v1 sau rollback, nhận %+v", boot1.Packs)
	}
	if len(boot1.Daily) != 2 {
		t.Fatalf("daily bootstrap phải gồm hôm nay + ngày mai (2 đề), nhận %d", len(boot1.Daily))
	}
	etag := hdr.Get("ETag")
	if etag == "" {
		t.Fatal("thiếu ETag header")
	}

	// Bootstrap lần 2 kèm config_etag => config.unchanged = true.
	code, raw, _ = doJSON(t, client, http.MethodGet, srv.URL+"/v1/bootstrap?app_build=100&country=US&tz_offset_min=0&config_etag="+etag, tokA.AccessToken, nil)
	if code != http.StatusOK {
		t.Fatalf("bootstrap 2: %d %s", code, raw)
	}
	var boot2 bootstrap.Response
	if err := json.Unmarshal(raw, &boot2); err != nil || !boot2.Config.Unchanged {
		t.Fatalf("muốn config unchanged=true, nhận %s", raw)
	}

	// 3b. GET /v1/daily/{date}: 2 ngày gần nhất miễn phí, cũ hơn yêu cầu entitlement plus, tương lai trả 404.
	dFree := today.AddDays(-2).String()
	code, raw, _ = doJSON(t, client, http.MethodGet, srv.URL+"/v1/daily/"+dFree+"?tz_offset_min=0", tokA.AccessToken, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"isArchive":true`) || strings.Contains(string(raw), "solutionHash") {
		t.Fatalf("daily -2 ngày phải miễn phí và không lộ solutionHash: %d %s", code, raw)
	}
	dOld := today.AddDays(-4).String()
	code, raw, _ = doJSON(t, client, http.MethodGet, srv.URL+"/v1/daily/"+dOld+"?tz_offset_min=0", tokA.AccessToken, nil)
	if code != http.StatusForbidden || !strings.Contains(string(raw), "plus_required") {
		t.Fatalf("daily -4 ngày khi chưa có Plus phải trả 403 plus_required, nhận %d %s", code, raw)
	}
	// Cấp entitlement plus => mở được ngày -4, nhưng ngày tương lai (+5) vẫn trả 404.
	if _, err := dbgen.New(pool).UpsertEntitlement(context.Background(), dbgen.UpsertEntitlementParams{
		UserID:         tokA.UserID,
		EntitlementKey: "plus",
		Environment:    "Sandbox",
		ProductID:      "com.goodneighbors.app.plus.monthly",
		Status:         "active",
		StartsAt:       pgtype.Timestamptz{Time: time.Now().UTC().Add(-time.Hour), Valid: true},
		ExpiresAt:      pgtype.Timestamptz{Time: time.Now().UTC().Add(24 * time.Hour), Valid: true},
		LastSignedDate: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	code, raw, _ = doJSON(t, client, http.MethodGet, srv.URL+"/v1/daily/"+dOld+"?tz_offset_min=0", tokA.AccessToken, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"isArchive":true`) {
		t.Fatalf("daily -4 ngày với Plus phải trả 200, nhận %d %s", code, raw)
	}
	code, _, _ = doJSON(t, client, http.MethodGet, srv.URL+"/v1/daily/"+today.AddDays(5).String(), tokA.AccessToken, nil)
	if code != http.StatusNotFound {
		t.Fatalf("daily tương lai +5 ngày phải trả 404, nhận %d", code)
	}

	// 4. POST /v1/sync: thưởng L15 (3 hint) + dùng 1 hint, lên level 15, giải Daily hôm nay rồi hôm qua (sai thứ tự => streak = 2).
	nowUTC := time.Now().UTC()
	yest := today.AddDays(-1)
	v0 := int64(0)
	syncReq := syncsvc.Request{
		RequestID:   "sync-req-1",
		TzOffsetMin: 0,
		InventoryOps: []syncsvc.InventoryOpReq{
			{RequestID: syncsvc.LevelRewardRequestID(tokA.UserID, "L15"), ItemType: "hint", Delta: 3, Reason: "reward", LevelRef: "L15"},
			{RequestID: uuid.Must(uuid.NewV7()), ItemType: "hint", Delta: -1, Reason: "use", LevelRef: "L15"},
		},
		Progress: &syncsvc.ProgressSyncReq{
			ExpectedSyncVersion: &v0,
			HighestLevel:        15,
			LevelsCompleted:     15,
		},
		DailyResults: []syncsvc.DailyResultReq{
			{PuzzleDate: today.String(), SolveMs: 42000, HintsUsed: 0, Mistakes: 1, TzOffsetMin: 0, ClientCompletedAt: nowUTC, SolutionHash: sha},
			{PuzzleDate: yest.String(), SolveMs: 38000, HintsUsed: 0, Mistakes: 0, TzOffsetMin: 0, ClientCompletedAt: nowUTC.Add(-24 * time.Hour), SolutionHash: sha},
		},
	}
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/sync", tokA.AccessToken, syncReq)
	if code != http.StatusOK {
		t.Fatalf("sync 1: %d %s", code, raw)
	}
	var syncResp syncsvc.Response
	if err := json.Unmarshal(raw, &syncResp); err != nil {
		t.Fatal(err)
	}
	if syncResp.Wallets["hint"] != 2 || syncResp.Progress.HighestLevel != 15 || syncResp.Progress.CurrentStreak != 2 || syncResp.Progress.SyncVersion != 1 {
		t.Fatalf("kết quả sync không khớp: %+v", syncResp)
	}

	// Gửi lại đòi quà L15 với requestId khác => UUIDv5 chặn cộng trùng, hint vẫn là 2!
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/sync", tokA.AccessToken, syncsvc.Request{
		TzOffsetMin: 0,
		InventoryOps: []syncsvc.InventoryOpReq{
			{RequestID: uuid.Must(uuid.NewV7()), ItemType: "hint", Delta: 3, Reason: "reward", LevelRef: "L15"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("sync replay L15: %d %s", code, raw)
	}
	var replayResp syncsvc.Response
	_ = json.Unmarshal(raw, &replayResp)
	if replayResp.Wallets["hint"] != 2 || !replayResp.InventoryResults[0].Replayed {
		t.Fatalf("L15 không được cộng lần 2: %+v", replayResp)
	}

	// Gửi lại với expectedSyncVersion cũ (0) => 409 sync_conflict!
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/sync", tokA.AccessToken, syncsvc.Request{
		TzOffsetMin: 0,
		Progress:    &syncsvc.ProgressSyncReq{ExpectedSyncVersion: &v0, HighestLevel: 16, LevelsCompleted: 16},
	})
	if code != http.StatusConflict || !strings.Contains(string(raw), "sync_conflict") {
		t.Fatalf("muốn 409 sync_conflict, nhận %d %s", code, raw)
	}

	// 4b. Quà tuần Daily (>= 5 bản ghi streak_eligible trong cùng tuần ISO => server tự cấp +1 hint đúng 1 lần).
	// Nạp sẵn 3 ngày cùng tuần ISO với today (khác today và yest) rồi nộp ngày thứ 5 để chạm ngưỡng 5.
	{
		weekKey := today.WeekKey()
		q := dbgen.New(pool)
		var weekDays []daily.Date
		for off := -6; off <= 1; off++ {
			cand := today.AddDays(off)
			if cand.WeekKey() == weekKey && cand.String() != today.String() && cand.String() != yest.String() {
				weekDays = append(weekDays, cand)
			}
		}
		// Chèn trực tiếp 2 ngày trước đó + nộp ngày thứ 5 qua /v1/sync (nếu today & yest cùng tuần thì đã có 2; nếu không thì cần 4).
		haveInWeek := 1
		if yest.WeekKey() == weekKey {
			haveInWeek = 2
		}
		needSeed := 5 - haveInWeek - 1 // chừa đúng 1 ngày cuối để nộp qua /v1/sync
		if len(weekDays) > needSeed {
			for i := range needSeed {
				d := weekDays[i]
				_, err := q.InsertDailyRecord(context.Background(), dbgen.InsertDailyRecordParams{
					UserID:            tokA.UserID,
					PuzzleDate:        pgtype.Date{Time: d.Time(), Valid: true},
					SolveMs:           30000,
					StreakEligible:    true,
					TzOffsetMin:       0,
					ClientCompletedAt: pgtype.Timestamptz{Time: d.Time().Add(12 * time.Hour), Valid: true},
				})
				if err != nil {
					t.Fatalf("seed daily week record: %v", err)
				}
			}
			// Chèn thêm ngày thứ 5 (nếu nằm ngoài cửa sổ 72h, đẩy qua sync với ngày gần nhất trong tuần, hoặc kiểm tra trực tiếp).
			// Dùng ngày cuối trong weekDays (gần today nhất) nộp qua /v1/sync với clientCompletedAt trong hạn 72h.
			triggerDay := weekDays[needSeed]
			// Đặt clientCompletedAt đúng ngày triggerDay (chỉ trong hạn 72h nếu cách today <= 2 ngày; luôn đúng với cuối tuần).
			if nowUTC.Sub(triggerDay.Time().Add(12*time.Hour)) <= 70*time.Hour {
				code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/sync", tokA.AccessToken, syncsvc.Request{
					TzOffsetMin: 0,
					DailyResults: []syncsvc.DailyResultReq{
						{
							PuzzleDate:        triggerDay.String(),
							SolveMs:           31000,
							TzOffsetMin:       0,
							ClientCompletedAt: triggerDay.Time().Add(12 * time.Hour),
							SolutionHash:      sha,
						},
					},
				})
				if code != http.StatusOK {
					t.Fatalf("sync weekly trigger: %d %s", code, raw)
				}
				var wResp syncsvc.Response
				if err := json.Unmarshal(raw, &wResp); err != nil {
					t.Fatal(err)
				}
				if wResp.Wallets["hint"] != 3 || len(wResp.WeeklyRewards) != 1 || wResp.WeeklyRewards[0].WeekRef != syncsvc.WeeklyLevelRef(weekKey) {
					t.Fatalf("quà tuần >=5 Daily phải tự cộng +1 hint (tổng 3): %+v", wResp)
				}
			}
		}
	}

	// 5. PUT /v1/device + GET /v1/account/export (GDPR).
	tz := "America/New_York"
	ptok := "apns-token-device-1"
	pe := true
	code, raw, _ = doJSON(t, client, http.MethodPut, srv.URL+"/v1/device", tokA.AccessToken, user.UpdateDeviceRequest{
		PushToken: &ptok, PushEnabled: &pe, Timezone: &tz,
	})
	if code != http.StatusOK {
		t.Fatalf("put device: %d %s", code, raw)
	}
	code, raw, _ = doJSON(t, client, http.MethodGet, srv.URL+"/v1/account/export", tokA.AccessToken, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"highestLevel":15`) {
		t.Fatalf("gdpr export: %d %s", code, raw)
	}

	// 6. Gộp tài khoản: tạo user B có level 40 + quà L40 (2 smart_pencil) + daily hôm qua nhanh hơn (25000ms), gộp vào A.
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/auth/anonymous", "", auth.AnonymousRequest{
		DeviceID: "device-e2e-2", Platform: "ipados", AppVersion: "1.0.0", AppBuild: 100,
	})
	if code != http.StatusOK {
		t.Fatalf("anonymous B: %d %s", code, raw)
	}
	var tokB auth.TokenResponse
	_ = json.Unmarshal(raw, &tokB)
	code, raw, _ = doJSON(t, client, http.MethodPost, srv.URL+"/v1/sync", tokB.AccessToken, syncsvc.Request{
		TzOffsetMin: 0,
		InventoryOps: []syncsvc.InventoryOpReq{
			{RequestID: syncsvc.LevelRewardRequestID(tokB.UserID, "L40"), ItemType: "smart_pencil", Delta: 2, Reason: "reward", LevelRef: "L40"},
		},
		Progress: &syncsvc.ProgressSyncReq{HighestLevel: 40, LevelsCompleted: 40},
		DailyResults: []syncsvc.DailyResultReq{
			{PuzzleDate: yest.String(), SolveMs: 25000, TzOffsetMin: 0, ClientCompletedAt: nowUTC.Add(-24 * time.Hour), SolutionHash: sha},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("sync B: %d %s", code, raw)
	}
	// Chạy merge 2 lần để kiểm tra idempotency!
	for range 2 {
		if err := deps.User.ExecuteMerge(context.Background(), tokB.UserID, tokA.UserID); err != nil {
			t.Fatalf("execute merge: %v", err)
		}
	}
	progA, err := dbgen.New(pool).GetProgress(context.Background(), tokA.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if progA.HighestLevel != 40 {
		t.Fatalf("sau merge highest_level của A = %d, muốn 40", progA.HighestLevel)
	}
	walletsA, _ := dbgen.New(pool).ListWallets(context.Background(), tokA.UserID)
	for _, w := range walletsA {
		if w.ItemType == "smart_pencil" && w.Balance != 2 {
			t.Fatalf("sau merge (chạy 2 lần) smart_pencil = %d, muốn đúng 2", w.Balance)
		}
	}

	// 7. DELETE /v1/account + ExecuteDelete => ẩn danh billing (user_id = NULL) và xóa account.
	code, raw, _ = doJSON(t, client, http.MethodDelete, srv.URL+"/v1/account", tokA.AccessToken, nil)
	if code != http.StatusAccepted {
		t.Fatalf("delete account: %d %s", code, raw)
	}
	if err := deps.User.ExecuteDelete(context.Background(), tokA.UserID); err != nil {
		t.Fatalf("execute delete: %v", err)
	}
	if _, err := dbgen.New(pool).GetAccountByID(context.Background(), tokA.UserID); err == nil {
		t.Fatal("tài khoản A phải đã bị xóa")
	}
}
