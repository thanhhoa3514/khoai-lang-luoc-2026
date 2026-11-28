package app

import (
	"context"
	"net/http"
	"time"

	"github.com/goodneighbors/backend/internal/admin"
	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/billing"
	"github.com/goodneighbors/backend/internal/bootstrap"
	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/legal"
	"github.com/goodneighbors/backend/internal/platform/httpx"
	"github.com/goodneighbors/backend/internal/platform/ratelimit"
	"github.com/goodneighbors/backend/internal/syncsvc"
	"github.com/goodneighbors/backend/internal/user"
)

// Routes khai báo toàn bộ API (backend-architecture.md mục 4) kèm auth và rate limit GCRA.
func Routes(d *Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /readyz", readyz(d))

	rl := d.Limiter
	if rl == nil {
		rl = ratelimit.New(d.Redis, d.Log, d.Metrics)
	}
	authMW := auth.Middleware(d.JWT, d.Redis, d.Log, d.Metrics)
	adminMW := admin.AuthMiddleware(d.Config.AdminToken)

	// Helper bọc route public với IP rate limit.
	pub := func(tag string, lim ratelimit.Limit, h http.HandlerFunc) http.Handler {
		return rl.ByIP(tag, lim)(h)
	}
	// Helper bọc route người chơi: IP rate limit -> JWT + revoked:{uid} -> User+Route rate limit.
	authed := func(tag string, userLim ratelimit.Limit, h http.HandlerFunc) http.Handler {
		return rl.ByIP("api", ratelimit.Limit{Rate: 240, Burst: 60, Period: time.Minute})(
			authMW(
				rl.ByUser(tag, userLim, auth.UserIDString)(h),
			),
		)
	}
	// Helper bọc route admin: ADMIN_TOKEN riêng (đặt sau Cloudflare Access).
	adm := func(h http.HandlerFunc) http.Handler {
		return adminMW(h)
	}

	// Auth (public + apple link authed)
	authH := auth.NewHandler(d.Auth, d.Log)
	mux.Handle("GET /v1/auth/challenge", pub("auth_challenge", ratelimit.Limit{Rate: 30, Burst: 10, Period: time.Minute}, authH.Challenge))
	mux.Handle("POST /v1/auth/anonymous", pub("auth_anon", ratelimit.Limit{Rate: 20, Burst: 10, Period: time.Minute}, authH.Anonymous))
	mux.Handle("POST /v1/auth/refresh", pub("auth_refresh", ratelimit.Limit{Rate: 30, Burst: 10, Period: time.Minute}, authH.Refresh))
	mux.Handle("POST /v1/auth/apple", authed("auth_apple", ratelimit.Limit{Rate: 10, Burst: 5, Period: time.Minute}, authH.LinkApple))

	// Trang pháp lý tĩnh (embed HTML, công khai, rate limit nhẹ)
	legalLim := ratelimit.Limit{Rate: 60, Burst: 20, Period: time.Minute}
	mux.Handle("GET /privacy", pub("legal_privacy", legalLim, legal.Privacy))
	mux.Handle("GET /terms", pub("legal_terms", legalLim, legal.Terms))
	mux.Handle("GET /support", pub("legal_support", legalLim, legal.Support))

	// Bootstrap, Sync & Daily
	bootH := bootstrap.NewHandler(d.Bootstrap, d.Log)
	syncH := syncsvc.NewHandler(d.Sync, d.Log)
	dailyH := daily.NewPuzzleHandler(d.Pool, d.DailyRAM, d.ConfigRAM, d.Log)
	statsH := daily.NewStatsHandler(d.Redis, d.Log, d.Metrics)
	mux.Handle("GET /v1/bootstrap", authed("bootstrap", ratelimit.Limit{Rate: 30, Burst: 10, Period: time.Minute}, bootH.Bootstrap))
	mux.Handle("POST /v1/sync", authed("sync", ratelimit.Limit{Rate: 60, Burst: 15, Period: time.Minute}, syncH.Sync))
	mux.Handle("GET /v1/daily/{date}", authed("daily_get", ratelimit.Limit{Rate: 60, Burst: 15, Period: time.Minute}, dailyH.Get))
	mux.Handle("GET /v1/daily/{date}/stats", authed("daily_stats", ratelimit.Limit{Rate: 60, Burst: 15, Period: time.Minute}, statsH.Stats))

	// Billing (client verify + Apple V2 webhook)
	billH := billing.NewHandler(d.Billing, d.Log)
	mux.Handle("POST /v1/billing/verify", authed("billing_verify", ratelimit.Limit{Rate: 20, Burst: 5, Period: time.Minute}, billH.Verify))
	mux.Handle("POST /webhooks/appstore", pub("webhook_appstore", ratelimit.Limit{Rate: 600, Burst: 100, Period: time.Minute}, billH.AppStoreWebhook))

	// Device & Account (GDPR export, Apple account deletion)
	userH := user.NewHandler(d.User, d.Log)
	mux.Handle("PUT /v1/device", authed("device_put", ratelimit.Limit{Rate: 30, Burst: 10, Period: time.Minute}, userH.UpdateDevice))
	mux.Handle("DELETE /v1/account", authed("account_delete", ratelimit.Limit{Rate: 5, Burst: 2, Period: time.Minute}, userH.DeleteAccount))
	mux.Handle("GET /v1/account/export", authed("account_export", ratelimit.Limit{Rate: 5, Burst: 2, Period: time.Minute}, userH.ExportAccount))

	// Admin (token riêng)
	adminH := admin.NewHandler(d.Admin, d.Log)
	mux.Handle("GET /admin/configs", adm(adminH.ListConfigs))
	mux.Handle("PUT /admin/configs/{key}", adm(adminH.UpsertConfig))
	mux.Handle("DELETE /admin/configs/{key}", adm(adminH.DeleteConfig))
	mux.Handle("GET /admin/configs/{key}/audit", adm(adminH.ListConfigAudit))
	mux.Handle("POST /admin/configs/{key}/rollback", adm(adminH.RollbackConfig))
	mux.Handle("GET /admin/packs", adm(adminH.ListPacks))
	mux.Handle("POST /admin/packs", adm(adminH.CreatePack))
	mux.Handle("POST /admin/packs/{packKey}/publish", adm(adminH.PublishPack))
	mux.Handle("POST /admin/daily", adm(adminH.UpsertDaily))
	mux.Handle("POST /admin/webhooks/{notificationUUID}/replay", adm(adminH.ReplayWebhook))
	mux.Handle("POST /admin/users/{userId}/ban", adm(adminH.BanUser))
	mux.Handle("POST /admin/users/{userId}/adjust-wallet", adm(adminH.AdjustWallet))

	return mux
}

// healthz: liveness, không chạm dependency (DB chết không được làm restart hàng loạt container).
func healthz(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz: chỉ kiểm Postgres. Redis fail-open nên Redis chết KHÔNG làm API "not ready".
func readyz(d *Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := d.Pool.Ping(ctx); err != nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, "db_unavailable", "postgres không phản hồi")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}
