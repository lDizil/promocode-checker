package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/pressly/goose/v3"

	"github.com/lDizil/promocode-checker/farm/internal/buildinfo"
	"github.com/lDizil/promocode-checker/farm/internal/config"
	"github.com/lDizil/promocode-checker/farm/internal/database"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println(buildinfo.Summary())
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := execute(os.Args[1:], logger); err != nil {
		logger.Error("migrate failed", "error", err)
		os.Exit(1)
	}
}

func execute(args []string, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, args, logger)
}

func run(ctx context.Context, args []string, logger *slog.Logger) error {
	command, err := parseCommand(args)
	if err != nil {
		return err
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
	defer func() { _ = db.Close() }()

	provider, err := database.NewMigrator(db, cfg.MigrationsDir, logger)
	if err != nil {
		return err
	}
	err = runCommand(ctx, provider, command, logger)
	if err != nil {
		return err
	}

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	logger.InfoContext(ctx, "schema version", "operation", command, "version", version)
	return nil
}

func parseCommand(args []string) (string, error) {
	command := "up"
	if len(args) == 1 {
		command = args[0]
	}
	if len(args) > 1 || (command != "up" && command != "down" && command != "status") {
		return "", errors.New("usage: migrate [up|down|status]")
	}
	return command, nil
}

func runCommand(ctx context.Context, provider *goose.Provider, command string, logger *slog.Logger) error {
	var err error
	switch command {
	case "up":
		_, err = provider.Up(ctx)
	case "down":
		_, err = provider.Down(ctx)
	case "status":
		var statuses []*goose.MigrationStatus
		statuses, err = provider.Status(ctx)
		if err == nil {
			for _, status := range statuses {
				logger.InfoContext(ctx, "migration status",
					"operation", command,
					"version", status.Source.Version,
					"file", status.Source.Path,
					"state", status.State,
				)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("goose %s: %w", command, err)
	}
	return nil
}
