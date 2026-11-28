// Package app: wiring dependency, vòng đời process, graceful shutdown.
package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"golang.org/x/sync/errgroup"

	"github.com/goodneighbors/backend/internal/admin"
	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/billing"
	"github.com/goodneighbors/backend/internal/bootstrap"
	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/jobs"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/platform/httpx"
	"github.com/goodneighbors/backend/internal/platform/ratelimit"
	"github.com/goodneighbors/backend/internal/push"
	"github.com/goodneighbors/backend/internal/puzzlepack"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/syncsvc"
	"github.com/goodneighbors/backend/internal/user"
)

// Deps là mọi dependency các module cần.
type Deps struct {
	Config    platform.Config
	Log       *slog.Logger
	Pool      *pgxpool.Pool
	Redis     *redis.Client
	River     *river.Client[pgx.Tx] // api: chỉ InsertTx; worker: chạy job
	Metrics   *platform.Metrics
	Limiter   *ratelimit.Limiter
	JWT       *auth.JWTManager
	ConfigRAM *remoteconfig.Store
	PackRAM   *puzzlepack.Store
	DailyRAM  *daily.Store
	Auth      *auth.Service
	Sync      *syncsvc.Service
	Bootstrap *bootstrap.Service
	Billing   *billing.Service
	User      *user.Service
	Admin     *admin.Service
	Push      *push.StreakReminderService
}

// Serve chạy "serve --role=api|worker|all" tới khi ctx bị hủy (SIGTERM).
func Serve(ctx context.Context, log *slog.Logger, cfg platform.Config, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	role := fs.String("role", "api", "api | worker | all")
	if err := fs.Parse(args); err != nil {
		return err
	}
	runAPI := *role == "api" || *role == "all"
	runWorker := *role == "worker" || *role == "all"
	if !runAPI && !runWorker {
		return fmt.Errorf("--role không hợp lệ: %q", *role)
	}
	log = log.With("role", *role)

	pool, err := platform.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	rdb, err := platform.NewRedis(ctx, cfg.RedisURL, log)
	if err != nil {
		return err
	}
	defer func() { _ = rdb.Close() }()

	metrics := platform.NewMetrics(*role)
	metrics.RegisterPool(pool)

	deps, err := BuildDeps(cfg, log, pool, rdb, metrics, runWorker)
	if err != nil {
		return err
	}

	g, gctx := errgroup.WithContext(ctx)
	servers := []*http.Server{newServer(cfg.OpsAddr, opsMux(deps))}
	if runAPI {
		servers = append(servers, newServer(cfg.HTTPAddr, httpx.Chain(Routes(deps), log, metrics, 5*time.Second)))
		// Lắng nghe Redis pub/sub inv:* để xóa cache RAM tức thì (fail-open: cache tự hết hạn sau 60s).
		g.Go(func() error {
			platform.SubscribeInvalidations(gctx, rdb, log, map[string]func(){
				platform.ChannelInvConfig: deps.ConfigRAM.Invalidate,
				platform.ChannelInvPack:   deps.PackRAM.Invalidate,
				platform.ChannelInvDaily:  deps.DailyRAM.Invalidate,
			})
			return nil
		})
	}
	for _, s := range servers {
		g.Go(func() error {
			log.Info("http listen", "addr", s.Addr)
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("http %s: %w", s.Addr, err)
			}
			return nil
		})
	}
	if runWorker {
		if err := deps.River.Start(gctx); err != nil {
			return fmt.Errorf("river start: %w", err)
		}
	}

	// Chờ SIGTERM hoặc một server chết, rồi tắt theo thứ tự: ngừng nhận request -> dừng job -> đóng pool (defer).
	g.Go(func() error {
		<-gctx.Done()
		log.Info("đang tắt")
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		var errs []error
		for _, s := range servers {
			errs = append(errs, s.Shutdown(sctx))
		}
		if runWorker {
			errs = append(errs, deps.River.Stop(sctx))
		}
		return errors.Join(errs...)
	})
	return g.Wait()
}

// BuildDeps khởi tạo toàn bộ service và river client (dùng chung cho Serve và integration test end-to-end).
func BuildDeps(
	cfg platform.Config,
	log *slog.Logger,
	pool *pgxpool.Pool,
	rdb *redis.Client,
	metrics *platform.Metrics,
	runWorker bool,
) (*Deps, error) {
	appleClient, err := auth.NewAppleAuthClient(
		cfg.AppleJWKSURL, cfg.AppleTokenURL, cfg.AppleRevokeURL,
		cfg.AppleTeamID, cfg.AppleBundleID, cfg.AppleKeyID, cfg.ApplePrivateKeyPEM,
	)
	if err != nil {
		return nil, err
	}
	jwsVerifier, err := billing.NewJWSVerifier(cfg.AppleBundleID, cfg.AppleRootCAPEM, cfg.AppleAllowUnverified)
	if err != nil {
		return nil, err
	}
	apnsClient, err := push.NewAPNsClient(
		cfg.APNsHost, cfg.AppleBundleID, cfg.APNsKeyID, cfg.APNsTeamID, cfg.APNsPrivateKeyPEM, log,
	)
	if err != nil {
		return nil, err
	}

	cfgStore := remoteconfig.NewStore(pool)
	packStore := puzzlepack.NewStore(pool, cfg.CDNBaseURL)
	dailyStore := daily.NewStore(pool)
	jwtMgr := auth.NewJWTManager(cfg.JWTSecret, cfg.JWTIssuer)
	attestVerifier := auth.NewAppAttestVerifier(cfg.JWTSecret, cfg.AppleTeamID, cfg.AppleBundleID, cfg.AppleAttestRequire)
	pushSvc := push.NewStreakReminderService(pool, apnsClient, cfgStore, log)

	// Tạo river client trước để truyền vào các service cần InsertTx, rồi đăng ký worker.
	// Lưu ý: WorkerDeps dùng con trỏ billing/user đã khởi tạo với river client.
	// Tạo river client 2 bước bằng các service có thể nhận river=nil trước rồi tạo client? Không cần:
	// Billing/User worker chỉ đọc DB/Redis/Apple (không cần tự enqueue), còn API enqueue dùng deps.River.
	workerBilling := billing.NewService(pool, rdb, nil, jwsVerifier, cfgStore, log, metrics)
	workerUser := user.NewService(pool, rdb, nil, appleClient, cfg.TokenEncKey, log, metrics)

	riverCfg := &river.Config{
		Logger: log,
		Workers: jobs.Register(jobs.WorkerDeps{
			Pool:    pool,
			Redis:   rdb,
			Log:     log,
			Metrics: metrics,
			Billing: workerBilling,
			User:    workerUser,
			Push:    pushSvc,
		}),
	}
	if runWorker {
		riverCfg.Queues = map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}}
		riverCfg.PeriodicJobs = jobs.Periodic()
	}
	rc, err := river.NewClient(riverpgxv5.New(pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("river: %w", err)
	}

	return &Deps{
		Config:    cfg,
		Log:       log,
		Pool:      pool,
		Redis:     rdb,
		River:     rc,
		Metrics:   metrics,
		Limiter:   ratelimit.New(rdb, log, metrics),
		JWT:       jwtMgr,
		ConfigRAM: cfgStore,
		PackRAM:   packStore,
		DailyRAM:  dailyStore,
		Auth:      auth.NewService(pool, rdb, rc, jwtMgr, attestVerifier, appleClient, cfg.DeviceHashSalt, cfg.TokenEncKey, log, metrics),
		Sync:      syncsvc.NewService(pool, rdb, cfgStore, log, metrics),
		Bootstrap: bootstrap.NewService(pool, rdb, cfgStore, packStore, dailyStore, log, metrics),
		Billing:   billing.NewService(pool, rdb, rc, jwsVerifier, cfgStore, log, metrics),
		User:      user.NewService(pool, rdb, rc, appleClient, cfg.TokenEncKey, log, metrics),
		Admin:     admin.NewService(pool, rdb, rc, cfgStore, packStore, dailyStore, log, metrics),
		Push:      pushSvc,
	}, nil
}

func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// opsMux: cổng 9090 chỉ nằm trong network monitor (không qua Cloudflare).
func opsMux(d *Deps) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(d.Metrics.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}
