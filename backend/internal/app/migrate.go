package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // driver "pgx" cho database/sql (goose)
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/goodneighbors/backend/migrations"
)

// Migrate chạy "migrate up|down|status". Phải chạy bằng role gn_owner.
// up: schema của app (goose) rồi tới bảng của river. down: lùi 1 migration goose (river giữ nguyên).
func Migrate(ctx context.Context, log *slog.Logger, dbURL string, args []string) error {
	if len(args) != 1 {
		return errors.New("cách dùng: migrate up|down|status")
	}
	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		return err
	}
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		return fmt.Errorf("goose: %w", err)
	}

	switch args[0] {
	case "up":
		res, err := provider.Up(ctx)
		for _, r := range res {
			log.Info("goose up", "version", r.Source.Version, "file", r.Source.Path, "dur_ms", r.Duration.Milliseconds())
		}
		if err != nil {
			return fmt.Errorf("goose up: %w", err)
		}
		return migrateRiver(ctx, log, dbURL)
	case "down":
		r, err := provider.Down(ctx)
		if err != nil {
			return fmt.Errorf("goose down: %w", err)
		}
		log.Info("goose down", "version", r.Source.Version, "file", r.Source.Path)
		return nil
	case "status":
		st, err := provider.Status(ctx)
		if err != nil {
			return err
		}
		for _, s := range st {
			log.Info("goose status", "version", s.Source.Version, "file", s.Source.Path, "state", s.State)
		}
		return nil
	default:
		return fmt.Errorf("migrate: lệnh lạ %q", args[0])
	}
}

func migrateRiver(ctx context.Context, log *slog.Logger, dbURL string) error {
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	res, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("river migrate: %w", err)
	}
	for _, v := range res.Versions {
		log.Info("river migrate up", "version", v.Version)
	}
	return nil
}
