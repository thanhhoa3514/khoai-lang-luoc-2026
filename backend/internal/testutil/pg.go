// Package testutil: Postgres thật cho integration test (testcontainers-go).
package testutil

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpg "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/goodneighbors/backend/internal/app"
)

// PGImage mặc định postgres:19-alpine; đổi bằng TEST_PG_IMAGE.
func PGImage() string {
	if v := os.Getenv("TEST_PG_IMAGE"); v != "" {
		return v
	}
	return "postgres:19-alpine"
}

// StartPostgres chạy container PG 19, migrate up, trả pool. Bị bỏ qua khi chạy go test -short.
func StartPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: bỏ qua khi -short")
	}
	ctx := context.Background()
	c, err := tcpg.Run(ctx, PGImage(),
		tcpg.WithDatabase("gn"), tcpg.WithUsername("postgres"), tcpg.WithPassword("test"),
		tcpg.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	url, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	mctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := app.Migrate(mctx, slog.New(slog.NewTextHandler(io.Discard, nil)), url, []string{"up"}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
