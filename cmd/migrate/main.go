// Command migrate applies pending schema migrations to the configured
// database. It is what `make migrate` and Brexit's deploy scripts shell out
// to. The same migration runner is also invoked by `cmd/api` at boot, so
// running this separately is purely operational.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/syntaqx/brexit/internal/migrations"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/db"
	"github.com/syntaqx/brexit/internal/platform/logging"
	"github.com/syntaqx/brexit/internal/platform/migrate"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migrate failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logging.New(cfg.LogLevel, cfg.Env)
	slog.SetDefault(log)
	if cfg.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	applied, err := migrate.Apply(ctx, pool, migrations.FS)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		log.Info("schema up to date")
	}
	for _, m := range applied {
		log.Info("applied migration", "version", m.Version, "name", m.Name)
	}

	riverApplied, err := migrate.ApplyRiver(ctx, pool)
	if err != nil {
		return err
	}
	for _, m := range riverApplied {
		log.Info("applied river migration", "version", m.Version, "name", m.Name)
	}
	return nil
}
