// Command server: binary duy nhất của backend Good Neighbors.
//
//	server serve --role=api|worker|all
//	server migrate up|down|status
//	server healthcheck
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/goodneighbors/backend/internal/app"
	"github.com/goodneighbors/backend/internal/platform"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "cách dùng: server serve|migrate|healthcheck ...")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if args[0] == "healthcheck" {
		if err := app.Healthcheck(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}

	cfg, err := platform.LoadConfig(args[0] == "serve")
	log := platform.NewLogger(cfg.LogLevel)
	if err != nil {
		log.Error("config", "err", err)
		return 2
	}
	switch args[0] {
	case "serve":
		err = app.Serve(ctx, log, cfg, args[1:])
	case "migrate":
		err = app.Migrate(ctx, log, cfg.DatabaseURL, args[1:])
	default:
		err = fmt.Errorf("lệnh lạ %q", args[0])
	}
	if err != nil {
		log.Error("thoát do lỗi", "cmd", args[0], "err", err)
		return 1
	}
	return 0
}
