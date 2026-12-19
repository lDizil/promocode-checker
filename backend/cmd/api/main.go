package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/buildinfo"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

const (
	guestGCInterval        = time.Hour
	guestGCRetention       = 30 * 24 * time.Hour
	guestGCBatchSize       = int32(1000)
	rateLimitCleanInterval = 2 * time.Minute
	verificationPollLimit  = 25
	verificationPollBudget = 20 * time.Second
	recheckCycleBudget     = 2 * time.Minute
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

	handler, cleanup, err := buildAPIHandler(ctx, pool, cfg, logger)
	if err != nil {
		return err
	}
	defer cleanup()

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

func buildAPIHandler(ctx context.Context, pool *pgxpool.Pool, cfg config.CoreService, logger *slog.Logger) (http.Handler, func(), error) {
	store := postgres.NewCatalog(pool)
	authenticator, err := auth.NewAuthenticator(auth.Config{
		StaticAdminToken: cfg.CatalogWriteToken,
		TokenSecret:      cfg.AuthTokenSecret,
		Users:            store,
	})
	if err != nil {
		return nil, nil, err
	}

	guestService, err := guest.NewService(store, guest.Config{
		SessionTTL:    cfg.Guest.SessionTTL,
		TouchInterval: cfg.Guest.TouchInterval,
		RenewAfter:    cfg.Guest.RenewAfter,
		RotateAfter:   cfg.Guest.RotateAfter,
		RotateGrace:   cfg.Guest.RotateGrace,
	})
	if err != nil {
		return nil, nil, err
	}

	var limiter ratelimit.Limiter = ratelimit.NoopLimiter{}
	if cfg.RateLimit.Enabled {
		limiter, err = ratelimit.NewMemoryLimiter(cfg.RateLimit.MaxKeys, rateLimitCleanInterval, time.Now)
		if err != nil {
			return nil, nil, err
		}
	}

	farmClient, orchestrator, err := buildVerificationOrchestrator(store, cfg.Farm, logger)
	if err != nil {
		limiter.Close()
		return nil, nil, err
	}

	maxAge := min(int64(cfg.Guest.SessionTTL/time.Second), int64(math.MaxInt32))
	handler, err := httpapi.New(httpapi.Dependencies{
		Catalog:        catalog.New(store),
		Offers:         catalog.NewOfferService(store),
		Submissions:    catalog.NewSubmissionService(store),
		AdminCatalog:   catalog.NewAdminCatalogService(store),
		Writer:         catalog.NewEditor(store),
		AdminMerchants: catalog.NewAdminService(store),
		Verification:   orchestrator,
		Feedback:       catalog.NewFeedbackService(store),
		Auth:           authenticator,
		Guest:          guestService,
		RateLimiter:    limiter,
		TrustedProxies: cfg.TrustedProxies,
		GuestCookie: httpapi.GuestCookieConfig{
			Secure: cfg.Guest.CookieSecure,
			MaxAge: int(maxAge),
		},
		CheckReady: func(ctx context.Context) error {
			return database.Ready(ctx, pool)
		},
		Logger: logger,
	})
	if err != nil {
		limiter.Close()
		return nil, nil, err
	}

	gcCtx, gcCancel := context.WithCancel(ctx)
	var gcWG sync.WaitGroup
	gcWG.Go(func() {
		runGuestSessionGC(gcCtx, guestService, logger)
	})
	if farmClient.Enabled() {
		gcWG.Go(func() {
			runVerificationPoller(gcCtx, orchestrator, cfg.Farm.PollInterval, logger)
		})
		if cfg.Farm.RecheckEnabled {
			scheduler := verification.NewRecheckScheduler(orchestrator, verification.RecheckConfig{
				FreshnessTTL:    cfg.Farm.RecheckFreshnessTTL,
				BatchSize:       cfg.Farm.RecheckBatchSize,
				MaxActiveGlobal: cfg.Farm.RecheckMaxActiveGlobal,
				Logger:          logger,
			})
			gcWG.Go(func() {
				runCatalogRecheckScheduler(gcCtx, scheduler, cfg.Farm.RecheckInterval, logger)
			})
		}
	}

	cleanup := func() {
		gcCancel()
		gcWG.Wait()
		limiter.Close()
	}
	return handler, cleanup, nil
}

func buildVerificationOrchestrator(
	store verification.Repository,
	cfg config.FarmConfig,
	logger *slog.Logger,
) (farmclient.Client, *verification.Orchestrator, error) {
	var farmClient farmclient.Client = farmclient.NewDisabledClient()
	if cfg.BaseURL != "" {
		httpClient, err := farmclient.NewHTTPClient(farmclient.Config{
			BaseURL:      cfg.BaseURL,
			ServiceToken: cfg.ServiceToken,
			Timeout:      cfg.RequestTimeout,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("create farm client: %w", err)
		}
		farmClient = httpClient
	}
	orchestrator := verification.NewOrchestrator(store, farmClient, verification.Config{
		CheckTimeout: cfg.CheckTimeout,
		CacheTTL:     cfg.CacheTTL,
		Logger:       logger,
	})
	return farmClient, orchestrator, nil
}

func runVerificationPoller(ctx context.Context, orchestrator *verification.Orchestrator, interval time.Duration, logger *slog.Logger) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runVerificationPollTick(ctx, orchestrator, logger)
		}
	}
}

func runVerificationPollTick(ctx context.Context, orchestrator *verification.Orchestrator, logger *slog.Logger) {
	pollCtx, cancel := context.WithTimeout(ctx, verificationPollBudget)
	defer cancel()

	if _, err := orchestrator.SyncActiveChecks(pollCtx, verificationPollLimit); err != nil && !errors.Is(err, context.Canceled) {
		cause := err
		for wrapped := errors.Unwrap(cause); wrapped != nil; wrapped = errors.Unwrap(cause) {
			cause = wrapped
		}
		logger.ErrorContext(pollCtx, "verification poll cycle failed", "error_type", fmt.Sprintf("%T", cause))
	}
}

func runCatalogRecheckScheduler(
	ctx context.Context,
	scheduler *verification.RecheckScheduler,
	interval time.Duration,
	logger *slog.Logger,
) {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCatalogRecheckTick(ctx, scheduler, logger)
		}
	}
}

func runCatalogRecheckTick(ctx context.Context, scheduler *verification.RecheckScheduler, logger *slog.Logger) {
	cycleCtx, cancel := context.WithTimeout(ctx, recheckCycleBudget)
	defer cancel()

	if _, err := scheduler.RunRecheckCycle(cycleCtx); err != nil && !errors.Is(err, context.Canceled) {
		cause := err
		for wrapped := errors.Unwrap(cause); wrapped != nil; wrapped = errors.Unwrap(cause) {
			cause = wrapped
		}
		logger.ErrorContext(cycleCtx, "catalog recheck cycle failed", "error_type", fmt.Sprintf("%T", cause))
	}
}

func runGuestSessionGC(ctx context.Context, svc *guest.Service, logger *slog.Logger) {
	ticker := time.NewTicker(guestGCInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runGuestCleanupBatch(ctx, svc, logger)
		}
	}
}

func runGuestCleanupBatch(ctx context.Context, svc *guest.Service, logger *slog.Logger) {
	cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	for {
		deleted, err := svc.CleanupExpired(cleanupCtx, guestGCRetention, guestGCBatchSize)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				cause := err
				for wrapped := errors.Unwrap(cause); wrapped != nil; wrapped = errors.Unwrap(cause) {
					cause = wrapped
				}
				logger.ErrorContext(cleanupCtx, "guest session cleanup failed", "error_type", fmt.Sprintf("%T", cause))
			}
			return
		}
		if deleted < int64(guestGCBatchSize) {
			return
		}
	}
}
