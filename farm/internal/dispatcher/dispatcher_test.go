package dispatcher_test

import (
	"bytes"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
	"github.com/lDizil/promocode-checker/farm/internal/dispatcher"
	"github.com/lDizil/promocode-checker/farm/internal/domain"
	"github.com/lDizil/promocode-checker/farm/internal/storage/postgres"
	"github.com/lDizil/promocode-checker/farm/internal/testutil"
)

type fakeClock struct {
	mu  sync.Mutex
	cur time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{cur: start.UTC()}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cur = c.cur.Add(d)
}

func newTestCipher(t *testing.T) *farmcrypto.Cipher {
	t.Helper()
	c, err := farmcrypto.NewCipher(bytes.Repeat([]byte{0x5A}, farmcrypto.KeySize))
	require.NoError(t, err)
	return c
}

func setupEnv(t *testing.T) (*postgres.Store, *dispatcher.Dispatcher, *farmcrypto.Cipher, *fakeClock) {
	t.Helper()
	pool := testutil.OpenMigratedPool(t)
	clk := newFakeClock(time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	cipher := newTestCipher(t)
	store := postgres.NewStore(pool).WithClock(clk.Now)
	disp, err := dispatcher.New(pool, cipher, dispatcher.Config{
		LeaseGracePeriod:       15 * time.Second,
		ExpiredSessionCooldown: 60 * time.Second,
		NodeHeartbeatTTL:       45 * time.Second,
	}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	disp.WithClock(clk.Now)
	return store, disp, cipher, clk
}

func TestDispatcherPriorityRateLimitAndSessionSelection(t *testing.T) {
	store, disp, cipher, clk := setupEnv(t)
	ctx := t.Context()

	// Raise max_rps slightly or test exact 0.2 RPS (5s gap).
	nodeRes, err := store.RegisterNode(ctx, domain.RegisterNodeInput{
		Name:     "web-node-1",
		NodeType: domain.NodeTypeWeb,
		Version:  "1.0.0",
		Devices: []domain.RegisterDeviceInput{
			{ExternalID: "slot-1", Platform: domain.PlatformWeb},
			{ExternalID: "slot-2", Platform: domain.PlatformWeb},
		},
	})
	require.NoError(t, err)

	encProxyAuth, err := domain.EncodeProxyAuth("proxyuser", "p@ss:word")
	require.NoError(t, err)
	encProxyBytes, err := cipher.Encrypt(encProxyAuth)
	require.NoError(t, err)
	proxy, err := store.CreateProxy(ctx, domain.CreateProxyInput{
		Label:         "ru-mow-1",
		Scheme:        domain.ProxySchemeHTTP,
		Endpoint:      "10.0.0.10:8080",
		AuthEncrypted: encProxyBytes,
		Region:        "RU-MOW",
		HealthStatus:  domain.ProxyHealthHealthy,
	})
	require.NoError(t, err)

	authA, err := cipher.Encrypt([]byte(`{"cookies":[{"name":"sid","value":"mow-new"}]}`))
	require.NoError(t, err)
	authB, err := cipher.Encrypt([]byte(`{"cookies":[{"name":"sid","value":"spb-all"}]}`))
	require.NoError(t, err)

	sessMOW, err := store.CreateSession(ctx, domain.CreateSessionInput{
		MerchantSlug:       "yandex-lavka",
		Platform:           domain.PlatformWeb,
		CustomerType:       domain.CustomerTypeNew,
		Region:             "RU-MOW",
		AccountLabel:       "lavka-mow",
		AuthStateEncrypted: authA,
		ProxyID:            &proxy.ID,
		Status:             domain.SessionStatusReady,
	})
	require.NoError(t, err)
	_, err = store.CreateSession(ctx, domain.CreateSessionInput{
		MerchantSlug:       "yandex-lavka",
		Platform:           domain.PlatformWeb,
		CustomerType:       domain.CustomerTypeAll,
		Region:             "RU-SPE",
		AccountLabel:       "lavka-spb",
		AuthStateEncrypted: authB,
		Status:             domain.SessionStatusReady,
	})
	require.NoError(t, err)

	// Queue scheduled first, then admin; admin must be leased first.
	schedJob, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "k-sched",
		MerchantSlug:   "yandex-lavka",
		Code:           "SCHED10",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeNew,
		Region:         "RU-MOW",
		Priority:       domain.PriorityScheduled,
		TimeoutSec:     60,
	})
	require.NoError(t, err)

	clk.Advance(time.Second)
	adminJob, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "k-admin",
		MerchantSlug:   "yandex-lavka",
		Code:           "ADMIN20",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeNew,
		Region:         "RU-MOW",
		Priority:       domain.PriorityAdmin,
		TimeoutSec:     60,
	})
	require.NoError(t, err)

	lease1, ok, err := disp.LeaseJob(ctx, nodeRes.Node.ID, []string{"slot-1", "slot-2"})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, adminJob.ID, lease1.JobID)
	assert.Equal(t, sessMOW.ID, lease1.SessionID, "must prefer exact RU-MOW region match")
	assert.JSONEq(t, `{"cookies":[{"name":"sid","value":"mow-new"}]}`, lease1.AuthStateJSON)
	assert.Equal(t, "http://proxyuser:p%40ss%3Aword@10.0.0.10:8080", lease1.ProxyURL)

	// Immediate second lease is rate-limited by max_rps = 0.2 (5s min gap).
	_, ok, err = disp.LeaseJob(ctx, nodeRes.Node.ID, []string{"slot-2"})
	require.NoError(t, err)
	assert.False(t, ok, "must enforce 1/max_rps rate limit")

	// Advance 5s -> second job now leases on fallback region session.
	clk.Advance(5 * time.Second)
	lease2, ok, err := disp.LeaseJob(ctx, nodeRes.Node.ID, []string{"slot-2"})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, schedJob.ID, lease2.JobID)
	assert.JSONEq(t, `{"cookies":[{"name":"sid","value":"spb-all"}]}`, lease2.AuthStateJSON)
	assert.Empty(t, lease2.ProxyURL)

	// Stale/wrong node report must be rejected with ErrLeaseMismatch.
	_, err = disp.ReportResult(ctx, domain.ReportResultInput{
		NodeID:        uuid.New(),
		JobID:         lease1.JobID,
		Outcome:       domain.OutcomeApplied,
		SessionHealth: domain.SessionHealthOK,
	})
	require.ErrorIs(t, err, domain.ErrLeaseMismatch)
}

func TestDispatcherNoHealthySessionVsBusySession(t *testing.T) {
	store, disp, cipher, clk := setupEnv(t)
	ctx := t.Context()

	nodeRes, err := store.RegisterNode(ctx, domain.RegisterNodeInput{
		Name:     "web-node-nhs",
		NodeType: domain.NodeTypeWeb,
		Devices: []domain.RegisterDeviceInput{
			{ExternalID: "slot-1", Platform: domain.PlatformWeb},
			{ExternalID: "slot-2", Platform: domain.PlatformWeb},
		},
	})
	require.NoError(t, err)

	// Zero sessions for kuper -> leasing marks job inconclusive/no_healthy_session.
	kuperJob, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "k-kuper-no-sess",
		MerchantSlug:   "kuper",
		Code:           "KUPER100",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeAll,
		Region:         "RU-MOW",
		Priority:       domain.PriorityUserRequest,
		TimeoutSec:     60,
	})
	require.NoError(t, err)

	_, leased, err := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	assert.False(t, leased)

	gotKuper, err := store.GetCheck(ctx, kuperJob.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobStatusCompleted, gotKuper.Status)
	require.NotNil(t, gotKuper.Outcome)
	assert.Equal(t, domain.OutcomeInconclusive, *gotKuper.Outcome)
	require.NotNil(t, gotKuper.InconclusiveReason)
	assert.Equal(t, domain.InconclusiveNoHealthySession, *gotKuper.InconclusiveReason)

	// Now create 1 ready session for yandex-lavka and 2 jobs: job1 leases it (busy), job2 must stay queued!
	enc, err := cipher.Encrypt([]byte(`{"cookies":[]}`))
	require.NoError(t, err)
	_, err = store.CreateSession(ctx, domain.CreateSessionInput{
		MerchantSlug:       "yandex-lavka",
		Platform:           domain.PlatformWeb,
		CustomerType:       domain.CustomerTypeAll,
		Region:             "RU-MOW",
		AccountLabel:       "lavka-only",
		AuthStateEncrypted: enc,
		Status:             domain.SessionStatusReady,
	})
	require.NoError(t, err)

	j1, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "k-lavka-1",
		MerchantSlug:   "yandex-lavka",
		Code:           "CODE1",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeAll,
		Region:         "RU-MOW",
		Priority:       domain.PriorityUserRequest,
		TimeoutSec:     60,
	})
	require.NoError(t, err)
	j2, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "k-lavka-2",
		MerchantSlug:   "yandex-lavka",
		Code:           "CODE2",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeAll,
		Region:         "RU-MOW",
		Priority:       domain.PriorityUserRequest,
		TimeoutSec:     60,
	})
	require.NoError(t, err)

	lease, leased, err := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	require.True(t, leased)
	assert.Equal(t, j1.ID, lease.JobID)

	clk.Advance(10 * time.Second)
	_, leased, err = disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	assert.False(t, leased)

	gotJ2, err := store.GetCheck(ctx, j2.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobStatusQueued, gotJ2.Status, "job must stay queued while session is busy")
}

func TestDispatcherCircuitBreakerLifecycle(t *testing.T) {
	store, disp, cipher, clk := setupEnv(t)
	ctx := t.Context()

	// Configure threshold=2, cooldown=120s, high max_rps=10 for quick stepping.
	threshold := 2
	cooldown := 120
	maxRPS := 10.0
	_, err := store.UpsertAdapter(ctx, domain.UpsertAdapterInput{
		MerchantSlug:            "yandex-lavka",
		MaxRPS:                  &maxRPS,
		CooldownSec:             &cooldown,
		CircuitFailureThreshold: &threshold,
	})
	require.NoError(t, err)

	nodeRes, err := store.RegisterNode(ctx, domain.RegisterNodeInput{
		Name:     "web-cb",
		NodeType: domain.NodeTypeWeb,
		Devices:  []domain.RegisterDeviceInput{{ExternalID: "slot-1", Platform: domain.PlatformWeb}},
	})
	require.NoError(t, err)

	enc, err := cipher.Encrypt([]byte(`{"cookies":[]}`))
	require.NoError(t, err)
	for _, label := range []string{"s1", "s2", "s3"} {
		_, err = store.CreateSession(ctx, domain.CreateSessionInput{
			MerchantSlug:       "yandex-lavka",
			Platform:           domain.PlatformWeb,
			CustomerType:       domain.CustomerTypeAll,
			Region:             "RU-MOW",
			AccountLabel:       label,
			AuthStateEncrypted: enc,
			Status:             domain.SessionStatusReady,
		})
		require.NoError(t, err)
	}

	submitAndFail := func(key string) {
		clk.Advance(time.Second)
		_, cErr := store.CreateCheck(ctx, domain.CreateCheckInput{
			IdempotencyKey: key,
			MerchantSlug:   "yandex-lavka",
			Code:           "CBTEST",
			Platform:       domain.PlatformWeb,
			CustomerType:   domain.CustomerTypeAll,
			Region:         "RU-MOW",
			Priority:       domain.PriorityAdmin,
			TimeoutSec:     60,
		})
		require.NoError(t, cErr)
		lease, leased, lErr := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
		require.NoError(t, lErr)
		require.True(t, leased)

		reason := domain.InconclusiveCaptcha
		_, rErr := disp.ReportResult(ctx, domain.ReportResultInput{
			NodeID:             nodeRes.Node.ID,
			JobID:              lease.JobID,
			Outcome:            domain.OutcomeInconclusive,
			InconclusiveReason: &reason,
			SessionHealth:      domain.SessionHealthCaptcha,
		})
		require.NoError(t, rErr)
	}

	// Failure 1 -> still closed.
	submitAndFail("cb-1")
	// Failure 2 -> opens circuit breaker!
	submitAndFail("cb-2")

	caps, err := store.GetCapabilities(ctx)
	require.NoError(t, err)
	var lavka domain.MerchantCapability
	for _, m := range caps.Merchants {
		if m.MerchantSlug == "yandex-lavka" {
			lavka = m
		}
	}
	assert.Equal(t, domain.CircuitOpen, lavka.CircuitState)
	assert.False(t, lavka.Available)

	// Queue job while open -> must NOT lease!
	clk.Advance(10 * time.Second)
	probeJob, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "cb-probe",
		MerchantSlug:   "yandex-lavka",
		Code:           "PROBE",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeAll,
		Region:         "RU-MOW",
		Priority:       domain.PriorityAdmin,
		TimeoutSec:     60,
	})
	require.NoError(t, err)

	_, leased, err := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	assert.False(t, leased, "open circuit must block dispatch")

	// Advance past cooldown (120s) -> transitions to half_open and leases probe job.
	clk.Advance(125 * time.Second)
	lease, leased, err := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	require.True(t, leased)
	assert.Equal(t, probeJob.ID, lease.JobID)

	// Business outcome (rejected) resets circuit back to closed!
	reject := "expired"
	_, err = disp.ReportResult(ctx, domain.ReportResultInput{
		NodeID:        nodeRes.Node.ID,
		JobID:         lease.JobID,
		Outcome:       domain.OutcomeRejected,
		RejectReason:  &reject,
		SessionHealth: domain.SessionHealthOK,
	})
	require.NoError(t, err)

	adapters, err := store.ListAdapters(ctx)
	require.NoError(t, err)
	for i := range adapters {
		if adapters[i].MerchantSlug == "yandex-lavka" {
			assert.Equal(t, domain.CircuitClosed, adapters[i].CircuitState)
			assert.Equal(t, 0, adapters[i].CircuitFailures)
		}
	}
}

func TestReaperReclaimsLeasesCooldownsAndStaleNodes(t *testing.T) {
	store, disp, cipher, clk := setupEnv(t)
	ctx := t.Context()

	nodeRes, err := store.RegisterNode(ctx, domain.RegisterNodeInput{
		Name:     "web-reaper",
		NodeType: domain.NodeTypeWeb,
		Devices:  []domain.RegisterDeviceInput{{ExternalID: "slot-1", Platform: domain.PlatformWeb}},
	})
	require.NoError(t, err)

	enc, err := cipher.Encrypt([]byte(`{"cookies":[]}`))
	require.NoError(t, err)
	_, err = store.CreateSession(ctx, domain.CreateSessionInput{
		MerchantSlug:       "yandex-lavka",
		Platform:           domain.PlatformWeb,
		CustomerType:       domain.CustomerTypeAll,
		Region:             "RU-MOW",
		AccountLabel:       "reaper-sess",
		AuthStateEncrypted: enc,
		Status:             domain.SessionStatusReady,
	})
	require.NoError(t, err)

	job, err := store.CreateCheck(ctx, domain.CreateCheckInput{
		IdempotencyKey: "k-reap",
		MerchantSlug:   "yandex-lavka",
		Code:           "REAP",
		Platform:       domain.PlatformWeb,
		CustomerType:   domain.CustomerTypeAll,
		Region:         "RU-MOW",
		Priority:       domain.PriorityUserRequest,
		TimeoutSec:     30,
	})
	require.NoError(t, err)

	// Attempt 1 leased (lease expires at +45s).
	lease1, leased, err := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	require.True(t, leased)
	assert.Equal(t, job.ID, lease1.JobID)

	// Keep node alive while advancing past lease expiry (30s timeout + 15s grace = 45s).
	clk.Advance(30 * time.Second)
	_, err = store.RecordHeartbeat(ctx, nodeRes.Node.ID, []domain.HeartbeatDeviceInput{
		{ExternalID: "slot-1", SlotStatus: domain.SlotStatusBusy},
	})
	require.NoError(t, err)
	clk.Advance(20 * time.Second)

	// First reaper tick: attempt 1 < max_attempts(2) -> requeue job, session to cooldown (60s), device to idle.
	sum1, err := disp.RunMaintenanceTick(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, sum1.RequeuedJobs)
	assert.Equal(t, 0, sum1.TimedOutJobs)
	assert.Equal(t, 0, sum1.OfflinedNodes)

	gotJob, err := store.GetCheck(ctx, job.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobStatusQueued, gotJob.Status)
	assert.Equal(t, 1, gotJob.Attempts)

	// Keep node alive, advance 65s -> reaper releases session cooldown back to ready!
	clk.Advance(35 * time.Second)
	_, err = store.RecordHeartbeat(ctx, nodeRes.Node.ID, []domain.HeartbeatDeviceInput{
		{ExternalID: "slot-1", SlotStatus: domain.SlotStatusIdle},
	})
	require.NoError(t, err)
	clk.Advance(30 * time.Second)

	sum2, err := disp.RunMaintenanceTick(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, sum2.ReleasedSessions)

	// Attempt 2 leased, then expires -> max_attempts(2) reached -> finalized inconclusive/timeout AND stale node goes offline!
	_, leased, err = disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
	require.NoError(t, err)
	require.True(t, leased)

	clk.Advance(60 * time.Second) // exceeds both lease (45s) and nodeHeartbeatTTL (45s)
	sum3, err := disp.RunMaintenanceTick(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, sum3.RequeuedJobs)
	assert.Equal(t, 1, sum3.TimedOutJobs)
	assert.Equal(t, 1, sum3.OfflinedNodes)

	finalJob, err := store.GetCheck(ctx, job.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobStatusCompleted, finalJob.Status)
	require.NotNil(t, finalJob.Outcome)
	assert.Equal(t, domain.OutcomeInconclusive, *finalJob.Outcome)
	require.NotNil(t, finalJob.InconclusiveReason)
	assert.Equal(t, domain.InconclusiveTimeout, *finalJob.InconclusiveReason)

	nodes, err := store.ListNodes(ctx)
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	assert.Equal(t, domain.NodeStatusOffline, nodes[0].Status)
	require.Len(t, nodes[0].Devices, 1)
	assert.Equal(t, domain.SlotStatusOffline, nodes[0].Devices[0].SlotStatus)
}

func TestReaperTimeoutsTripAndReopenCircuitBreaker(t *testing.T) {
	store, disp, cipher, clk := setupEnv(t)
	ctx := t.Context()

	threshold := 1
	cooldown := 120
	maxRPS := 10.0
	_, err := store.UpsertAdapter(ctx, domain.UpsertAdapterInput{
		MerchantSlug:            "yandex-lavka",
		MaxRPS:                  &maxRPS,
		CooldownSec:             &cooldown,
		CircuitFailureThreshold: &threshold,
	})
	require.NoError(t, err)

	nodeRes, err := store.RegisterNode(ctx, domain.RegisterNodeInput{
		Name:     "web-reaper-cb",
		NodeType: domain.NodeTypeWeb,
		Devices:  []domain.RegisterDeviceInput{{ExternalID: "slot-1", Platform: domain.PlatformWeb}},
	})
	require.NoError(t, err)

	enc, err := cipher.Encrypt([]byte(`{"cookies":[]}`))
	require.NoError(t, err)
	_, err = store.CreateSession(ctx, domain.CreateSessionInput{
		MerchantSlug:       "yandex-lavka",
		Platform:           domain.PlatformWeb,
		CustomerType:       domain.CustomerTypeAll,
		Region:             "RU-MOW",
		AccountLabel:       "cb-reap-sess",
		AuthStateEncrypted: enc,
		Status:             domain.SessionStatusReady,
	})
	require.NoError(t, err)

	exhaustJobViaTimeout := func(key string) {
		j, cErr := store.CreateCheck(ctx, domain.CreateCheckInput{
			IdempotencyKey: key,
			MerchantSlug:   "yandex-lavka",
			Code:           "TIMEOUT",
			Platform:       domain.PlatformWeb,
			CustomerType:   domain.CustomerTypeAll,
			Region:         "RU-MOW",
			Priority:       domain.PriorityAdmin,
			TimeoutSec:     20,
		})
		require.NoError(t, cErr)

		// Attempt 1 expires -> requeued (still closed or half_open until final timeout).
		lease, leased, lErr := disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
		require.NoError(t, lErr)
		require.True(t, leased)
		assert.Equal(t, j.ID, lease.JobID)

		clk.Advance(25 * time.Second)
		_, hbErr := store.RecordHeartbeat(ctx, nodeRes.Node.ID, []domain.HeartbeatDeviceInput{
			{ExternalID: "slot-1", SlotStatus: domain.SlotStatusBusy},
		})
		require.NoError(t, hbErr)
		clk.Advance(15 * time.Second) // total +40s > 20s+15s lease

		sum, mErr := disp.RunMaintenanceTick(ctx)
		require.NoError(t, mErr)
		assert.Equal(t, 1, sum.RequeuedJobs)

		// Release session cooldown (60s) while keeping node alive.
		clk.Advance(35 * time.Second)
		_, hbErr = store.RecordHeartbeat(ctx, nodeRes.Node.ID, []domain.HeartbeatDeviceInput{
			{ExternalID: "slot-1", SlotStatus: domain.SlotStatusIdle},
		})
		require.NoError(t, hbErr)
		clk.Advance(30 * time.Second)
		sum, mErr = disp.RunMaintenanceTick(ctx)
		require.NoError(t, mErr)
		assert.Equal(t, 1, sum.ReleasedSessions)

		// Attempt 2 expires -> finalized as timeout -> trips circuit breaker!
		lease, leased, lErr = disp.LeaseJob(ctx, nodeRes.Node.ID, nil)
		require.NoError(t, lErr)
		require.True(t, leased)
		assert.Equal(t, j.ID, lease.JobID)

		clk.Advance(25 * time.Second)
		_, hbErr = store.RecordHeartbeat(ctx, nodeRes.Node.ID, []domain.HeartbeatDeviceInput{
			{ExternalID: "slot-1", SlotStatus: domain.SlotStatusBusy},
		})
		require.NoError(t, hbErr)
		clk.Advance(15 * time.Second)

		sum, mErr = disp.RunMaintenanceTick(ctx)
		require.NoError(t, mErr)
		assert.Equal(t, 1, sum.TimedOutJobs)
	}

	getLavkaAdapter := func() domain.Adapter {
		adapters, aErr := store.ListAdapters(ctx)
		require.NoError(t, aErr)
		for i := range adapters {
			if adapters[i].MerchantSlug == "yandex-lavka" {
				return adapters[i]
			}
		}
		t.Fatalf("yandex-lavka adapter not found")
		return domain.Adapter{}
	}

	// Phase 1: closed -> open via reaper timeout (threshold=1).
	exhaustJobViaTimeout("reaper-cb-1")
	a := getLavkaAdapter()
	assert.Equal(t, domain.CircuitOpen, a.CircuitState)
	assert.Equal(t, 1, a.CircuitFailures)
	require.NotNil(t, a.CircuitOpenUntil)

	// Phase 2: advance past cooldown (120s) + keep node alive -> session ready, adapter enters half_open on probe lease.
	for range 4 {
		clk.Advance(32 * time.Second)
		_, err = store.RecordHeartbeat(ctx, nodeRes.Node.ID, []domain.HeartbeatDeviceInput{
			{ExternalID: "slot-1", SlotStatus: domain.SlotStatusIdle},
		})
		require.NoError(t, err)
	}
	_, err = disp.RunMaintenanceTick(ctx)
	require.NoError(t, err)

	// Raise threshold so reopening proves half_open single-failure rule specifically.
	highThreshold := 10
	_, err = store.UpsertAdapter(ctx, domain.UpsertAdapterInput{
		MerchantSlug:            "yandex-lavka",
		CircuitFailureThreshold: &highThreshold,
	})
	require.NoError(t, err)

	// Probe job leased in half_open -> expires on max_attempts -> immediately reopens circuit!
	exhaustJobViaTimeout("reaper-cb-half-open")
	a = getLavkaAdapter()
	assert.Equal(t, domain.CircuitOpen, a.CircuitState)
	assert.Equal(t, 2, a.CircuitFailures)
	require.NotNil(t, a.CircuitOpenUntil)
}
