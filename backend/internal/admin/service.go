// Package admin: API quản trị (config, audit/rollback, publish/rollback pack, nạp daily, replay webhook, ban/adjust).
// Xác thực bằng ADMIN_TOKEN riêng (đặt sau Cloudflare Access), KHÔNG dùng chung auth với người chơi.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"

	"github.com/goodneighbors/backend/internal/auth"
	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/jobargs"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/puzzlepack"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// Sentinel errors cho admin.
var (
	ErrNotFound = errors.New("admin: không tìm thấy tài nguyên")
	ErrInvalid  = errors.New("admin: dữ liệu không hợp lệ")
)

// UpsertConfigRequest là payload của PUT /admin/configs/{key}.
type UpsertConfigRequest struct {
	Kind     string          `json:"kind"` // remote_config | feature_flag | experiment
	Payload  json.RawMessage `json:"payload"`
	Rules    json.RawMessage `json:"rules,omitempty"`
	Variants json.RawMessage `json:"variants,omitempty"`
	Salt     string          `json:"salt,omitempty"`
	IsActive *bool           `json:"isActive,omitempty"`
	Reason   string          `json:"reason,omitempty"`
}

// ConfigView là biểu diễn một dòng t_config_dynamic cho admin.
type ConfigView struct {
	ID        int64           `json:"id"`
	Key       string          `json:"key"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	Rules     json.RawMessage `json:"rules"`
	Variants  json.RawMessage `json:"variants,omitempty"`
	Salt      string          `json:"salt,omitempty"`
	IsActive  bool            `json:"isActive"`
	Version   int32           `json:"version"`
	UpdatedBy string          `json:"updatedBy"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// AuditEntryView là một dòng t_config_audit_log.
type AuditEntryView struct {
	ID        int64           `json:"id"`
	ConfigKey string          `json:"configKey"`
	Action    string          `json:"action"`
	ChangedBy string          `json:"changedBy"`
	OldRow    json.RawMessage `json:"oldRow,omitempty"`
	NewRow    json.RawMessage `json:"newRow,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	ChangedAt time.Time       `json:"changedAt"`
}

// CreatePackRequest là payload của POST /admin/packs.
type CreatePackRequest struct {
	PackKey          string `json:"packKey"`
	Version          int32  `json:"version"`
	LevelFrom        int32  `json:"levelFrom"`
	LevelTo          int32  `json:"levelTo"`
	R2Key            string `json:"r2Key"`
	SHA256           string `json:"sha256"`
	SizeBytes        int32  `json:"sizeBytes"`
	GeneratorVersion string `json:"generatorVersion"`
	MinAppBuild      int32  `json:"minAppBuild"`
	Notes            string `json:"notes,omitempty"`
}

// PackView là một bản ghi t_puzzle_pack_manifest.
type PackView struct {
	ID               int64      `json:"id"`
	PackKey          string     `json:"packKey"`
	Version          int32      `json:"version"`
	LevelFrom        int32      `json:"levelFrom"`
	LevelTo          int32      `json:"levelTo"`
	R2Key            string     `json:"r2Key"`
	SHA256           string     `json:"sha256"`
	SizeBytes        int32      `json:"sizeBytes"`
	GeneratorVersion string     `json:"generatorVersion"`
	MinAppBuild      int32      `json:"minAppBuild"`
	IsPublished      bool       `json:"isPublished"`
	PublishedAt      *time.Time `json:"publishedAt,omitempty"`
	CreatedBy        string     `json:"createdBy"`
	Notes            string     `json:"notes,omitempty"`
}

// UpsertDailyItem là một đề Daily nạp qua POST /admin/daily.
type UpsertDailyItem struct {
	Date             string          `json:"date"` // YYYY-MM-DD
	Seed             int64           `json:"seed"`
	GeneratorVersion string          `json:"generatorVersion"`
	Difficulty       int16           `json:"difficulty"`
	MaxTechnique     int16           `json:"maxTechnique"`
	GridRows         int16           `json:"gridRows"`
	GridCols         int16           `json:"gridCols"`
	Puzzle           json.RawMessage `json:"puzzle"`
	SolutionHash     string          `json:"solutionHash"`
}

// AdjustWalletRequest là payload của POST /admin/users/{userId}/adjust-wallet.
type AdjustWalletRequest struct {
	RequestID uuid.UUID `json:"requestId"`
	ItemType  string    `json:"itemType"`
	Delta     int32     `json:"delta"`
	Reason    string    `json:"reason,omitempty"`
}

// Service chứa nghiệp vụ quản trị.
type Service struct {
	pool    *pgxpool.Pool
	rdb     *redis.Client
	river   *river.Client[pgx.Tx]
	cfg     *remoteconfig.Store
	packs   *puzzlepack.Store
	daily   *daily.Store
	log     *slog.Logger
	metrics *platform.Metrics
}

// NewService khởi tạo admin.Service.
func NewService(
	pool *pgxpool.Pool,
	rdb *redis.Client,
	rc *river.Client[pgx.Tx],
	cfg *remoteconfig.Store,
	packs *puzzlepack.Store,
	dailyStore *daily.Store,
	log *slog.Logger,
	m *platform.Metrics,
) *Service {
	return &Service{
		pool:    pool,
		rdb:     rdb,
		river:   rc,
		cfg:     cfg,
		packs:   packs,
		daily:   dailyStore,
		log:     log,
		metrics: m,
	}
}

// ListConfigs trả toàn bộ cấu hình động.
func (s *Service) ListConfigs(ctx context.Context) ([]ConfigView, error) {
	rows, err := dbgen.New(s.pool).ListAllConfigs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ConfigView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toConfigView(r.ID, r.ConfigKey, r.Kind, r.Payload, r.Rules, r.Variants, r.Salt.String, r.IsActive, r.Version, r.UpdatedBy, r.UpdatedAt.Time))
	}
	return out, nil
}

// UpsertConfig tạo/cập nhật cấu hình, đặt app.actor/app.reason cho trigger audit, rồi phát inv:config sau commit.
func (s *Service) UpsertConfig(ctx context.Context, key, actor string, req UpsertConfigRequest) (ConfigView, error) {
	switch req.Kind {
	case "remote_config", "feature_flag", "experiment":
	default:
		return ConfigView{}, fmt.Errorf("%w: kind không hợp lệ", ErrInvalid)
	}
	if len(req.Payload) == 0 || !json.Valid(req.Payload) {
		return ConfigView{}, fmt.Errorf("%w: payload phải là JSON hợp lệ", ErrInvalid)
	}
	rules := req.Rules
	if len(rules) == 0 {
		rules = json.RawMessage("[]")
	}
	if !json.Valid(rules) {
		return ConfigView{}, fmt.Errorf("%w: rules phải là JSON hợp lệ", ErrInvalid)
	}
	if req.Kind == "experiment" && (len(req.Variants) == 0 || !json.Valid(req.Variants)) {
		return ConfigView{}, fmt.Errorf("%w: experiment bắt buộc có variants JSON", ErrInvalid)
	}
	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	var row dbgen.UpsertConfigRow
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := q.SetAuditContext(ctx, dbgen.SetAuditContextParams{Actor: actor, Reason: req.Reason}); err != nil {
			return fmt.Errorf("set audit ctx: %w", err)
		}
		var err error
		row, err = q.UpsertConfig(ctx, dbgen.UpsertConfigParams{
			ConfigKey: key,
			Kind:      req.Kind,
			Payload:   req.Payload,
			Rules:     rules,
			Variants:  req.Variants,
			Salt:      pgtype.Text{String: req.Salt, Valid: req.Salt != ""},
			IsActive:  isActive,
			UpdatedBy: actor,
		})
		return err
	})
	if err != nil {
		return ConfigView{}, err
	}

	// Sau commit: xóa cache RAM cục bộ + phát pub/sub inv:config tới các instance khác.
	if s.cfg != nil {
		s.cfg.Invalidate()
	}
	platform.PublishInvalidation(ctx, s.rdb, s.log, s.metrics, platform.ChannelInvConfig)

	return toConfigView(row.ID, row.ConfigKey, row.Kind, row.Payload, row.Rules, row.Variants, row.Salt.String, row.IsActive, row.Version, row.UpdatedBy, row.UpdatedAt.Time), nil
}

// DeleteConfig xóa cấu hình và ghi audit trigger, rồi phát inv:config.
func (s *Service) DeleteConfig(ctx context.Context, key, actor, reason string) error {
	var n int64
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := q.SetAuditContext(ctx, dbgen.SetAuditContextParams{Actor: actor, Reason: reason}); err != nil {
			return err
		}
		var err error
		n, err = q.DeleteConfigByKey(ctx, key)
		return err
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if s.cfg != nil {
		s.cfg.Invalidate()
	}
	platform.PublishInvalidation(ctx, s.rdb, s.log, s.metrics, platform.ChannelInvConfig)
	return nil
}

// ListConfigAudit trả lịch sử audit của một config_key.
func (s *Service) ListConfigAudit(ctx context.Context, key string, limit int32) ([]AuditEntryView, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := dbgen.New(s.pool).ListConfigAuditLog(ctx, dbgen.ListConfigAuditLogParams{
		ConfigKey: key,
		Limit:     limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]AuditEntryView, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditEntryView{
			ID:        r.ID,
			ConfigKey: r.ConfigKey,
			Action:    r.Action,
			ChangedBy: r.ChangedBy,
			OldRow:    json.RawMessage(r.OldRow),
			NewRow:    json.RawMessage(r.NewRow),
			Reason:    r.Reason.String,
			ChangedAt: r.ChangedAt.Time.UTC(),
		})
	}
	return out, nil
}

// RollbackConfig khôi phục cấu hình từ old_row của một bản ghi t_config_audit_log.
func (s *Service) RollbackConfig(ctx context.Context, key string, auditID int64, actor, reason string) (ConfigView, error) {
	entry, err := dbgen.New(s.pool).GetConfigAuditEntry(ctx, dbgen.GetConfigAuditEntryParams{
		ID:        auditID,
		ConfigKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) || len(entry.OldRow) == 0 {
		return ConfigView{}, ErrNotFound
	}
	if err != nil {
		return ConfigView{}, err
	}
	var prev struct {
		Kind     string          `json:"kind"`
		Payload  json.RawMessage `json:"payload"`
		Rules    json.RawMessage `json:"rules"`
		Variants json.RawMessage `json:"variants"`
		Salt     string          `json:"salt"`
		IsActive bool            `json:"is_active"`
	}
	if err := json.Unmarshal(entry.OldRow, &prev); err != nil {
		return ConfigView{}, fmt.Errorf("parse old_row: %w", err)
	}
	if reason == "" {
		reason = fmt.Sprintf("rollback to audit #%d", auditID)
	}
	return s.UpsertConfig(ctx, key, actor, UpsertConfigRequest{
		Kind:     prev.Kind,
		Payload:  prev.Payload,
		Rules:    prev.Rules,
		Variants: prev.Variants,
		Salt:     prev.Salt,
		IsActive: &prev.IsActive,
		Reason:   reason,
	})
}

// ListPacks trả tất cả phiên bản gói level.
func (s *Service) ListPacks(ctx context.Context) ([]PackView, error) {
	rows, err := dbgen.New(s.pool).ListAllPacks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PackView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPackView(r))
	}
	return out, nil
}

// CreatePack đăng ký một phiên bản gói level mới (chưa publish).
func (s *Service) CreatePack(ctx context.Context, actor string, req CreatePackRequest) (PackView, error) {
	if req.PackKey == "" || req.Version <= 0 || req.LevelTo < req.LevelFrom || req.R2Key == "" || len(req.SHA256) != 64 || req.SizeBytes <= 0 || req.GeneratorVersion == "" {
		return PackView{}, fmt.Errorf("%w: thiếu hoặc sai thông tin pack manifest", ErrInvalid)
	}
	row, err := dbgen.New(s.pool).CreatePackManifest(ctx, dbgen.CreatePackManifestParams{
		PackKey:          req.PackKey,
		Version:          req.Version,
		LevelFrom:        req.LevelFrom,
		LevelTo:          req.LevelTo,
		R2Key:            req.R2Key,
		Sha256:           req.SHA256,
		SizeBytes:        req.SizeBytes,
		GeneratorVersion: req.GeneratorVersion,
		MinAppBuild:      req.MinAppBuild,
		CreatedBy:        actor,
		Notes:            pgtype.Text{String: req.Notes, Valid: req.Notes != ""},
	})
	if err != nil {
		return PackView{}, err
	}
	return toPackView(row), nil
}

// PublishPack publish hoặc rollback một pack_key về version chỉ định trong 1 transaction 2 bước
// (db-design.md mục 5) và phát pub/sub inv:pack ngay sau commit để có hiệu lực trong ~1 giây.
func (s *Service) PublishPack(ctx context.Context, packKey string, version int32) (PackView, error) {
	if packKey == "" || version <= 0 {
		return PackView{}, ErrInvalid
	}
	var row dbgen.TPuzzlePackManifest
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		// Bước 1: hạ bản đang publish (tránh vấp partial unique uq_pack_published ở trạng thái trung gian).
		if err := q.UnpublishPackKey(ctx, packKey); err != nil {
			return fmt.Errorf("unpublish pack: %w", err)
		}
		// Bước 2: bật phiên bản đích.
		var err error
		row, err = q.PublishPackVersion(ctx, dbgen.PublishPackVersionParams{
			PackKey: packKey,
			Version: version,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return PackView{}, err
	}
	if s.packs != nil {
		s.packs.Invalidate()
	}
	platform.PublishInvalidation(ctx, s.rdb, s.log, s.metrics, platform.ChannelInvPack)
	return toPackView(row), nil
}

// UpsertDailyPuzzles nạp lô đề Daily sinh sẵn rồi phát inv:daily.
func (s *Service) UpsertDailyPuzzles(ctx context.Context, items []UpsertDailyItem) (int, error) {
	if len(items) == 0 || len(items) > 400 {
		return 0, fmt.Errorf("%w: số đề Daily phải trong 1..400", ErrInvalid)
	}
	type parsed struct {
		date daily.Date
		item UpsertDailyItem
	}
	batch := make([]parsed, 0, len(items))
	for _, it := range items {
		d, err := daily.ParseDate(it.Date)
		// Daily chặt hơn CHECK của DB (design/01-level-roadmap.md mục 6 & 9): max_technique <= 3 (không T4), lưới tối đa 4x4.
		if err != nil || len(it.SolutionHash) != 64 || len(it.Puzzle) == 0 || !json.Valid(it.Puzzle) ||
			it.Difficulty < 1 || it.Difficulty > 100 || it.MaxTechnique < 1 || it.MaxTechnique > 3 ||
			it.GridRows < 2 || it.GridRows > 4 || it.GridCols < 2 || it.GridCols > 4 || it.GeneratorVersion == "" {
			return 0, fmt.Errorf("%w: đề ngày %q không hợp lệ (Daily chỉ cho phép maxTechnique 1..3 và lưới 2x2..4x4)", ErrInvalid, it.Date)
		}
		batch = append(batch, parsed{date: d, item: it})
	}
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		for _, p := range batch {
			if err := q.UpsertDailyPuzzle(ctx, dbgen.UpsertDailyPuzzleParams{
				PuzzleDate:       pgtype.Date{Time: p.date.Time(), Valid: true},
				Seed:             p.item.Seed,
				GeneratorVersion: p.item.GeneratorVersion,
				Difficulty:       p.item.Difficulty,
				MaxTechnique:     p.item.MaxTechnique,
				GridRows:         p.item.GridRows,
				GridCols:         p.item.GridCols,
				Puzzle:           p.item.Puzzle,
				SolutionHash:     p.item.SolutionHash,
			}); err != nil {
				return fmt.Errorf("upsert daily %s: %w", p.date.String(), err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if s.daily != nil {
		s.daily.Invalidate()
	}
	platform.PublishInvalidation(ctx, s.rdb, s.log, s.metrics, platform.ChannelInvDaily)
	return len(batch), nil
}

// ReplayWebhook đặt lại trạng thái webhook về 'received' và enqueue river job trong cùng transaction.
func (s *Service) ReplayWebhook(ctx context.Context, notifUUID uuid.UUID) error {
	return platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.ResetWebhookForReplay(ctx, notifUUID); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if s.river != nil {
			if _, err := s.river.InsertTx(ctx, tx, jobargs.BillingWebhookArgs{
				NotificationUUID: notifUUID,
			}, nil); err != nil {
				return fmt.Errorf("enqueue replay webhook: %w", err)
			}
		}
		return nil
	})
}

// BanUser khóa tài khoản, thu hồi toàn bộ phiên và ghi revoked:{uid} vào Redis sau commit.
func (s *Service) BanUser(ctx context.Context, userID uuid.UUID) error {
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.GetAccountByID(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := q.SetAccountStatus(ctx, dbgen.SetAccountStatusParams{
			ID:     userID,
			Status: "banned",
		}); err != nil {
			return err
		}
		return q.RevokeUserSessions(ctx, userID)
	})
	if err != nil {
		return err
	}
	auth.MarkUserRevoked(ctx, s.rdb, s.log, s.metrics, userID)
	return nil
}

// AdjustWallet cộng/trừ ví người chơi (reason = 'admin_adjust', source = 'admin') qua inventory.ApplyOps.
func (s *Service) AdjustWallet(ctx context.Context, userID uuid.UUID, req AdjustWalletRequest) (map[string]int32, error) {
	if req.Delta == 0 || req.ItemType == "" {
		return nil, ErrInvalid
	}
	reqID := req.RequestID
	if reqID == uuid.Nil {
		var err error
		reqID, err = uuid.NewV7()
		if err != nil {
			return nil, err
		}
	}
	var wallets map[string]int32
	err := platform.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		_, wallets, err = inventory.ApplyOps(ctx, tx, userID, []inventory.Op{{
			RequestID: reqID,
			ItemType:  req.ItemType,
			Delta:     req.Delta,
			Reason:    "admin_adjust",
			Source:    "admin",
		}})
		return err
	})
	if err != nil {
		return nil, err
	}
	return wallets, nil
}

func toConfigView(id int64, key, kind string, payload, rules, variants []byte, salt string, isActive bool, version int32, updatedBy string, updatedAt time.Time) ConfigView {
	return ConfigView{
		ID:        id,
		Key:       key,
		Kind:      kind,
		Payload:   json.RawMessage(payload),
		Rules:     json.RawMessage(rules),
		Variants:  json.RawMessage(variants),
		Salt:      salt,
		IsActive:  isActive,
		Version:   version,
		UpdatedBy: updatedBy,
		UpdatedAt: updatedAt.UTC(),
	}
}

func toPackView(r dbgen.TPuzzlePackManifest) PackView {
	v := PackView{
		ID:               r.ID,
		PackKey:          r.PackKey,
		Version:          r.Version,
		LevelFrom:        r.LevelFrom,
		LevelTo:          r.LevelTo,
		R2Key:            r.R2Key,
		SHA256:           strings.TrimSpace(r.Sha256),
		SizeBytes:        r.SizeBytes,
		GeneratorVersion: r.GeneratorVersion,
		MinAppBuild:      r.MinAppBuild,
		IsPublished:      r.IsPublished,
		CreatedBy:        r.CreatedBy,
		Notes:            r.Notes.String,
	}
	if r.PublishedAt.Valid {
		t := r.PublishedAt.Time.UTC()
		v.PublishedAt = &t
	}
	return v
}
