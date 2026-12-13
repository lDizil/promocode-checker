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

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/buildinfo"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println(buildinfo.Summary())
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := execute(logger); err != nil {
		logger.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func execute(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, logger)
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadCoreService()
	if err != nil {
		return err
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
	offers := catalog.NewOfferService(store)
	offerEditor := catalog.NewOfferEditor(store)
	adminMerchants := catalog.NewAdminService(store)
	authenticator, err := auth.NewAuthenticator(auth.Config{
		StaticAdminToken: cfg.CatalogWriteToken,
		TokenSecret:      cfg.AuthTokenSecret,
		Users:            store,
	})
	if err != nil {
		return err
	}

	handler, err := httpapi.New(httpapi.Dependencies{
		Catalog:        service,
		Offers:         offers,
		Writer:         editor,
		OfferWriter:    offerEditor,
		AdminMerchants: adminMerchants,
		Auth:           authenticator,
		CheckReady: func(ctx context.Context) error {
			return database.Ready(ctx, pool)
		},
		Logger: logger,
	})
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
	logger.InfoContext(ctx, "starting api", "address", server.Addr, "version", buildinfo.Version, "commit", buildinfo.Commit)
	go func() { served <- server.ListenAndServe() }()

	select {
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.HTTP.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown HTTP: %w", err)
		}
	}
	return nil
}
