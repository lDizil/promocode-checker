package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
)

const (
	defaultLeaseGracePeriod       = 15 * time.Second
	defaultExpiredSessionCooldown = 60 * time.Second
	defaultNodeHeartbeatTTL       = 45 * time.Second
	maxCandidateJobs              = 20
	reaperBatchLimit              = 100
)

type Config struct {
	LeaseGracePeriod       time.Duration
	ExpiredSessionCooldown time.Duration
	NodeHeartbeatTTL       time.Duration
}

type Dispatcher struct {
	pool   *pgxpool.Pool
	cipher *farmcrypto.Cipher
	cfg    Config
	now    func() time.Time
	logger *slog.Logger
}

func New(pool *pgxpool.Pool, cipher *farmcrypto.Cipher, cfg Config, logger *slog.Logger) (*Dispatcher, error) {
	if pool == nil {
		return nil, errors.New("dispatcher requires a database pool")
	}
	if cipher == nil {
		return nil, errors.New("dispatcher requires a session cipher")
	}
	if cfg.LeaseGracePeriod <= 0 {
		cfg.LeaseGracePeriod = defaultLeaseGracePeriod
	}
	if cfg.ExpiredSessionCooldown <= 0 {
		cfg.ExpiredSessionCooldown = defaultExpiredSessionCooldown
	}
	if cfg.NodeHeartbeatTTL <= 0 {
		cfg.NodeHeartbeatTTL = defaultNodeHeartbeatTTL
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		pool:   pool,
		cipher: cipher,
		cfg:    cfg,
		now:    func() time.Time { return time.Now().UTC() },
		logger: logger,
	}, nil
}

func (d *Dispatcher) WithClock(now func() time.Time) *Dispatcher {
	if now != nil {
		d.now = now
	}
	return d
}

// RunReaperLoop executes maintenance ticks until ctx is cancelled.
func (d *Dispatcher) RunReaperLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tickCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			summary, err := d.RunMaintenanceTick(tickCtx)
			cancel()
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					d.logger.ErrorContext(ctx, "farm reaper tick failed", "error", err)
				}
				continue
			}
			if summary.RequeuedJobs > 0 || summary.TimedOutJobs > 0 || summary.ReleasedSessions > 0 || summary.OfflinedNodes > 0 {
				d.logger.InfoContext(ctx, "farm reaper tick applied maintenance",
					"requeued_jobs", summary.RequeuedJobs,
					"timed_out_jobs", summary.TimedOutJobs,
					"released_sessions", summary.ReleasedSessions,
					"offlined_nodes", summary.OfflinedNodes,
				)
			}
		}
	}
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
