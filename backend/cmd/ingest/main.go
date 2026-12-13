package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/lDizil/promocode-checker/backend/internal/buildinfo"
	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/ingest"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

type cliOptions struct {
	once      bool
	interval  time.Duration
	sourceKey string
}

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println(buildinfo.Summary())
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := execute(os.Args[1:], logger); err != nil {
		logger.Error("ingest stopped", "error", err)
		os.Exit(1)
	}
}

func execute(args []string, logger *slog.Logger) error {
	opts, err := parseFlags(args)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, opts, logger)
}

func parseFlags(args []string) (cliOptions, error) {
	var opts cliOptions
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	fs.BoolVar(&opts.once, "once", false, "run a single ingest cycle and exit")
	fs.DurationVar(&opts.interval, "interval", 0, "override polling interval (e.g. 30m)")
	fs.StringVar(&opts.sourceKey, "source", "", "run only a single configured source key")
	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}
	if fs.NArg() > 0 {
		return cliOptions{}, errors.New("usage: ingest [-once] [-interval 30m] [-source key]")
	}
	if opts.interval < 0 {
		return cliOptions{}, errors.New("interval must not be negative")
	}
	return opts, nil
}

func run(ctx context.Context, opts cliOptions, logger *slog.Logger) error {
	cfg, err := config.LoadIngestor()
	if err != nil {
		return err
	}

	sources, err := selectSources(cfg.Sources, opts.sourceKey)
	if err != nil {
		return err
	}

	interval := cfg.Interval
	if opts.interval > 0 {
		interval = opts.interval
	}
	if opts.once {
		interval = 0
	}

	startup, cancel := context.WithTimeout(ctx, cfg.Database.StartupTimeout)
	pool, err := database.OpenPool(startup, cfg.Database.URL, cfg.Database.MaxConns)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()

	if readyErr := database.Ready(ctx, pool); readyErr != nil {
		return readyErr
	}

	store := postgres.NewCatalog(pool)
	fetcher := ingest.NewHTTPFetcher(ingest.FetchOptions{
		RequestTimeout: cfg.RequestTimeout,
		RequestDelay:   cfg.RequestDelay,
		UserAgent:      cfg.UserAgent,
	})
	pipeline := ingest.NewPipeline(
		store,
		logger,
		ingest.NewTelegramWebAdapter(fetcher, ""),
		ingest.NewOfficialPageAdapter(fetcher),
	)

	logger.InfoContext(ctx, "starting ingest",
		"sources_configured", len(sources),
		"interval", interval.String(),
		"version", buildinfo.Version,
		"commit", buildinfo.Commit,
	)

	if err := runCycle(ctx, pipeline, sources, cfg.RunTimeout, logger); err != nil {
		if ctx.Err() != nil {
			logger.InfoContext(context.WithoutCancel(ctx), "ingest shutting down")
			return nil
		}
		return err
	}
	if interval <= 0 {
		return nil
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.InfoContext(context.WithoutCancel(ctx), "ingest shutting down")
			return nil
		case <-ticker.C:
			if err := runCycle(ctx, pipeline, sources, cfg.RunTimeout, logger); err != nil {
				if ctx.Err() != nil {
					logger.InfoContext(context.WithoutCancel(ctx), "ingest shutting down")
					return nil
				}
				logger.ErrorContext(ctx, "ingest cycle failed", "error", err)
			}
		}
	}
}

func runCycle(
	ctx context.Context,
	pipeline *ingest.Pipeline,
	sources []ingest.SourceConfig,
	timeout time.Duration,
	logger *slog.Logger,
) error {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	summary, err := pipeline.RunOnce(runCtx, sources)
	if err != nil {
		return err
	}
	if summary.SourcesFailed > 0 && summary.SourcesFailed == summary.SourcesTotal {
		logger.WarnContext(ctx, "all ingest sources failed in cycle", "sources_failed", summary.SourcesFailed)
	}
	return nil
}

func selectSources(sources []ingest.SourceConfig, key string) ([]ingest.SourceConfig, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return sources, nil
	}
	var filtered []ingest.SourceConfig
	for i := range sources {
		if sources[i].Key == trimmed {
			s := sources[i]
			s.Enabled = true
			filtered = append(filtered, s)
		}
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("ingest source %q not found in config", trimmed)
	}
	return filtered, nil
}
