package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/lDizil/promocode-checker/backend/internal/buildinfo"
	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println(buildinfo.Summary())
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := execute(os.Args[1:], logger); err != nil {
		logger.Error("seed failed", "error", err)
		os.Exit(1)
	}
}

func execute(args []string, logger *slog.Logger) error {
	if err := parseFlags(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, logger)
}

func parseFlags(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("usage: seed")
	}
	return nil
}

func run(ctx context.Context, logger *slog.Logger) error {
	dbCfg, err := config.LoadSeeder()
	if err != nil {
		return err
	}

	startup, cancel := context.WithTimeout(ctx, dbCfg.StartupTimeout)
	pool, err := database.OpenPool(startup, dbCfg.URL, dbCfg.MaxConns)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()

	if readyErr := database.Ready(ctx, pool); readyErr != nil {
		return readyErr
	}

	res, err := postgres.NewCatalog(pool).SeedBaseMerchants(ctx)
	if err != nil {
		return err
	}

	logger.InfoContext(ctx, "base merchants seeded",
		"total", res.Total,
		"inserted", res.Inserted,
		"existing", res.Existing,
		"version", buildinfo.Version,
		"commit", buildinfo.Commit,
	)
	return nil
}
