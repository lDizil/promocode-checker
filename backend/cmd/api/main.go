package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, logger); err != nil {
		logger.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadCoreService()
	if err != nil {
		return err
	}

	writeToken := os.Getenv("PROMOCODE_CATALOG_WRITE_TOKEN")
	if writeToken != "" && len(writeToken) < 32 {
		return errors.New("PROMOCODE_CATALOG_WRITE_TOKEN must be at least 32 bytes")
	}

	startup, cancel := context.WithTimeout(ctx, cfg.Database.StartupTimeout)
	pool, err := database.OpenPool(startup, cfg.Database.URL, cfg.Database.MaxConns)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()

	store := postgres.NewCatalog(pool)
	service := catalog.New(store)
	editor := catalog.NewEditor(store)
	handler, err := httpapi.New(service, editor, writeToken, func(ctx context.Context) error {
		return database.Ready(ctx, pool)
	}, logger)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	served := make(chan error, 1)
	logger.Info("starting api", "address", server.Addr)
	go func() { served <- server.ListenAndServe() }()

	select {
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown HTTP: %w", err)
		}
	}
	return nil
}
