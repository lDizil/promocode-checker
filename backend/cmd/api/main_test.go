package main

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/config"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

type pollRepoStub struct {
	verification.Repository
	listCalls atomic.Int32
}

func (s *pollRepoStub) ListActiveFarmChecks(context.Context, int) ([]verification.CheckRecord, error) {
	s.listCalls.Add(1)
	return nil, nil
}

func (s *pollRepoStub) DrainAbandonedUnattachedChecks(context.Context, time.Time, time.Time) (int64, error) {
	return 0, nil
}

func (s *pollRepoStub) GetCheck(context.Context, uuid.UUID) (verification.CheckRecord, error) {
	return verification.CheckRecord{}, verification.ErrNotFound
}

func TestBuildVerificationOrchestratorModes(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)

	disabledClient, disabledOrch, err := buildVerificationOrchestrator(&pollRepoStub{}, config.FarmConfig{}, logger)
	require.NoError(t, err)
	assert.False(t, disabledClient.Enabled())
	assert.False(t, disabledOrch.Enabled())

	enabledClient, enabledOrch, err := buildVerificationOrchestrator(&pollRepoStub{}, config.FarmConfig{
		BaseURL:        "https://farm.internal",
		ServiceToken:   "synthetic-farm-service-token-0123456789abcdef",
		RequestTimeout: 5 * time.Second,
		CheckTimeout:   60 * time.Second,
		CacheTTL:       3 * time.Hour,
		PollInterval:   time.Second,
	}, logger)
	require.NoError(t, err)
	assert.True(t, enabledClient.Enabled())
	assert.True(t, enabledOrch.Enabled())
}

func TestRunVerificationPollerStopsCleanly(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	repo := &pollRepoStub{}
	_, orch, err := buildVerificationOrchestrator(repo, config.FarmConfig{
		BaseURL:        "https://farm.internal",
		ServiceToken:   "synthetic-farm-service-token-0123456789abcdef",
		RequestTimeout: time.Second,
		CheckTimeout:   10 * time.Second,
		CacheTTL:       time.Hour,
		PollInterval:   10 * time.Millisecond,
	}, logger)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runVerificationPoller(ctx, orch, 10*time.Millisecond, logger)
	}()

	require.Eventually(t, func() bool {
		return repo.listCalls.Load() >= 1
	}, time.Second, 5*time.Millisecond)

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("verification poller did not stop after context cancellation")
	}
}

func TestRunCatalogRecheckSchedulerStopsCleanly(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	repo := &pollRepoStub{}
	_, orch, err := buildVerificationOrchestrator(repo, config.FarmConfig{}, logger)
	require.NoError(t, err)

	scheduler := verification.NewRecheckScheduler(orch, verification.RecheckConfig{
		FreshnessTTL:    24 * time.Hour,
		BatchSize:       5,
		MaxActiveGlobal: 20,
		Logger:          logger,
	})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runCatalogRecheckScheduler(ctx, scheduler, 10*time.Millisecond, logger)
	}()

	time.Sleep(35 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("catalog recheck scheduler did not stop after context cancellation")
	}
}
