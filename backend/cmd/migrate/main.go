package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/database"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], logger); err != nil {
		logger.Error("migrate", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, logger *slog.Logger) error {
	command := "up"
	if len(args) == 1 {
		command = args[0]
	}
	if len(args) > 1 || (command != "up" && command != "down" && command != "status") {
		return errors.New("usage: migrate [up|down|status]")
	}

	cfg, err := config.LoadMigrator()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	db, err := database.OpenMigrationDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	provider, err := database.NewMigrator(ctx, db, cfg.MigrationsDir, logger)
	if err != nil {
		return err
	}
	switch command {
	case "up":
		_, err = provider.Up(ctx)
	case "down":
		_, err = provider.Down(ctx)
	case "status":
		statuses, err := provider.Status(ctx)
		if err != nil {
			return fmt.Errorf("goose status: %w", err)
		}
		for _, status := range statuses {
			logger.Info("migration status", "operation", command, "version", status.Source.Version,
				"file", status.Source.Path, "state", status.State)
		}
	}
	if err != nil {
		return fmt.Errorf("goose %s: %w", command, err)
	}

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	logger.Info("schema version", "operation", command, "version", version)
	return nil
}
