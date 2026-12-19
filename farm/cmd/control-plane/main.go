package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/lDizil/promocode-checker/farm/internal/buildinfo"
	"github.com/lDizil/promocode-checker/farm/internal/config"
	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
	"github.com/lDizil/promocode-checker/farm/internal/database"
	"github.com/lDizil/promocode-checker/farm/internal/dispatcher"
	"github.com/lDizil/promocode-checker/farm/internal/grpcserver"
	"github.com/lDizil/promocode-checker/farm/internal/httpapi"
	"github.com/lDizil/promocode-checker/farm/internal/storage/postgres"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println(buildinfo.Summary())
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := execute(logger); err != nil {
		logger.Error("control-plane stopped", "error", err)
		os.Exit(1)
	}
}

func execute(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, logger)
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadControlPlane()
	if err != nil {
		return err
	}

	cipher, err := farmcrypto.NewCipher(cfg.SessionEncryptionKey)
	if err != nil {
		return fmt.Errorf("init session cipher: %w", err)
	}

	startupCtx, cancel := context.WithTimeout(ctx, cfg.Database.StartupTimeout)
	pool, err := database.OpenPool(startupCtx, cfg.Database.URL, cfg.Database.MaxConns)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()

	store := postgres.NewStore(pool)
	disp, err := dispatcher.New(pool, cipher, dispatcher.Config{
		LeaseGracePeriod:       cfg.Reaper.LeaseGracePeriod,
		ExpiredSessionCooldown: cfg.Reaper.ExpiredSessionCooldown,
		NodeHeartbeatTTL:       cfg.Reaper.NodeHeartbeatTTL,
	}, logger)
	if err != nil {
		return err
	}

	httpHandler, err := httpapi.New(httpapi.Dependencies{
		Store:         store,
		Cipher:        cipher,
		ConsumerToken: cfg.ConsumerToken,
		AdminToken:    cfg.AdminToken,
		CheckReady: func(ctx context.Context) error {
			return database.Ready(ctx, pool)
		},
		Logger: logger,
	})
	if err != nil {
		return err
	}

	//nolint:contextcheck // NewGRPCServer registers per-RPC stream auth interceptor using each stream's own context
	grpcSrv, err := grpcserver.NewGRPCServer(grpcserver.Dependencies{
		Store:      store,
		Dispatcher: disp,
		NodeToken:  cfg.NodeToken,
		TLS: grpcserver.TLSConfig{
			CertFile:     cfg.GRPC.TLSCertFile,
			KeyFile:      cfg.GRPC.TLSKeyFile,
			ClientCAFile: cfg.GRPC.ClientCAFile,
		},
		HeartbeatIntervalSec: cfg.HeartbeatIntervalSec,
		Logger:               logger,
	})
	if err != nil {
		return err
	}

	return serveAll(ctx, cfg, httpHandler, grpcSrv, disp, logger)
}

func serveAll(
	ctx context.Context,
	cfg config.ControlPlane,
	httpHandler http.Handler,
	grpcSrv *grpc.Server,
	disp *dispatcher.Dispatcher,
	logger *slog.Logger,
) error {
	var lc net.ListenConfig
	httpListener, err := lc.Listen(ctx, "tcp", cfg.HTTP.Addr)
	if err != nil {
		return fmt.Errorf("listen HTTP %s: %w", cfg.HTTP.Addr, err)
	}
	grpcListener, err := lc.Listen(ctx, "tcp", cfg.GRPC.Addr)
	if err != nil {
		_ = httpListener.Close()
		return fmt.Errorf("listen gRPC %s: %w", cfg.GRPC.Addr, err)
	}

	httpServer := &http.Server{
		Handler:           httpHandler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	reaperCtx, reaperCancel := context.WithCancel(ctx)
	var reaperWG sync.WaitGroup
	reaperWG.Go(func() {
		disp.RunReaperLoop(reaperCtx, cfg.Reaper.Interval)
	})

	errCh := make(chan error, 2)
	logger.InfoContext(ctx, "starting farm control-plane",
		"http_addr", httpListener.Addr().String(),
		"grpc_addr", grpcListener.Addr().String(),
		"version", buildinfo.Version,
		"commit", buildinfo.Commit,
	)

	go func() {
		if serveErr := httpServer.Serve(httpListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- fmt.Errorf("serve HTTP: %w", serveErr)
		}
	}()
	go func() {
		if serveErr := grpcSrv.Serve(grpcListener); serveErr != nil {
			errCh <- fmt.Errorf("serve gRPC: %w", serveErr)
		}
	}()

	var runErr error
	select {
	case runErr = <-errCh:
	case <-ctx.Done():
	}

	reaperCancel()
	shutdownServers(ctx, cfg.HTTP.ShutdownTimeout, httpServer, grpcSrv)
	reaperWG.Wait()
	return runErr
}

func shutdownServers(ctx context.Context, timeout time.Duration, httpServer *http.Server, grpcSrv *grpc.Server) {
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	var wg sync.WaitGroup
	wg.Go(func() {
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			_ = httpServer.Close()
		}
	})
	wg.Go(func() {
		done := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-shutdownCtx.Done():
			grpcSrv.Stop()
		}
	})
	wg.Wait()
}
