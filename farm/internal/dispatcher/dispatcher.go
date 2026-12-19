package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
	"github.com/lDizil/promocode-checker/farm/internal/domain"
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

type candidateJob struct {
	id           uuid.UUID
	merchantSlug string
	code         string
	platform     string
	customerType string
	region       string
	basketHint   json.RawMessage
	timeoutSec   int32
}

type lockedAdapter struct {
	merchantSlug            string
	enabled                 bool
	maxRPS                  float64
	cooldownSec             int
	circuitFailureThreshold int
	circuitState            string
	circuitFailures         int
	circuitOpenUntil        *time.Time
	lastDispatchAt          *time.Time
}

type leasedSession struct {
	id                 uuid.UUID
	authStateEncrypted []byte
	proxyID            *uuid.UUID
}

// LeaseJob atomically matches a queued job, healthy session, and active device slot for an online node.
func (d *Dispatcher) LeaseJob(ctx context.Context, nodeID uuid.UUID, availableSlots []string) (lease domain.JobLease, leased bool, err error) {
	if nodeID == uuid.Nil {
		return domain.JobLease{}, false, domain.InvalidInput("node_id is required")
	}

	now := d.now()
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return domain.JobLease{}, false, fmt.Errorf("begin lease tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	platforms, eligible, err := d.loadNodeEligiblePlatforms(ctx, tx, nodeID, availableSlots)
	if err != nil {
		return domain.JobLease{}, false, err
	}
	if !eligible {
		return domain.JobLease{}, false, nil
	}

	candidates, err := selectCandidateJobs(ctx, tx, platforms, now)
	if err != nil {
		return domain.JobLease{}, false, err
	}

	mutated := false
	for i := range candidates {
		job := candidates[i]
		candidateLease, ok, markedNoSession, tryErr := d.tryLeaseCandidate(ctx, tx, nodeID, availableSlots, job, now)
		if tryErr != nil {
			return domain.JobLease{}, false, tryErr
		}
		if markedNoSession {
			mutated = true
			continue
		}
		if ok {
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return domain.JobLease{}, false, fmt.Errorf("commit lease tx: %w", commitErr)
			}
			return candidateLease, true, nil
		}
	}

	if mutated {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return domain.JobLease{}, false, fmt.Errorf("commit no-healthy-session updates: %w", commitErr)
		}
	}
	return domain.JobLease{}, false, nil
}

func (d *Dispatcher) loadNodeEligiblePlatforms(
	ctx context.Context,
	tx pgx.Tx,
	nodeID uuid.UUID,
	availableSlots []string,
) (platforms []string, eligible bool, err error) {
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM nodes WHERE id = $1`, nodeID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, domain.ErrNotFound
	}
	if err != nil {
		return nil, false, fmt.Errorf("read node status: %w", err)
	}
	if status != domain.NodeStatusOnline {
		return nil, false, nil
	}

	rows, err := tx.Query(ctx, `
		SELECT DISTINCT platform
		FROM devices
		WHERE node_id = $1
		  AND rotation_status = 'active'
		  AND slot_status = 'idle'
		  AND (cardinality($2::text[]) = 0 OR external_id = ANY($2))
	`, nodeID, nonNilSlice(availableSlots))
	if err != nil {
		return nil, false, fmt.Errorf("list eligible device platforms: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var p string
		if scanErr := rows.Scan(&p); scanErr != nil {
			return nil, false, fmt.Errorf("scan eligible platform: %w", scanErr)
		}
		platforms = append(platforms, p)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, false, fmt.Errorf("iterate eligible platforms: %w", rowsErr)
	}
	return platforms, len(platforms) > 0, nil
}

func selectCandidateJobs(ctx context.Context, tx pgx.Tx, platforms []string, now time.Time) ([]candidateJob, error) {
	rows, err := tx.Query(ctx, `
		SELECT j.id, j.merchant_slug, j.code, j.platform, j.customer_type, j.region, j.basket_hint, j.timeout_sec
		FROM farm_jobs j
		JOIN adapters a ON a.merchant_slug = j.merchant_slug
		WHERE j.status = 'queued'
		  AND j.platform = ANY($1)
		  AND a.enabled = true
		  AND (
			a.circuit_state = 'closed'
			OR a.circuit_state = 'half_open'
			OR (a.circuit_state = 'open' AND a.circuit_open_until IS NOT NULL AND a.circuit_open_until <= $2)
		  )
		  AND (
			a.last_dispatch_at IS NULL
			OR EXTRACT(EPOCH FROM ($2 - a.last_dispatch_at)) >= (1.0 / a.max_rps)
		  )
		ORDER BY
		  CASE j.priority WHEN 'admin' THEN 1 WHEN 'user_request' THEN 2 ELSE 3 END,
		  j.created_at ASC
		FOR UPDATE OF j SKIP LOCKED
		LIMIT $3
	`, platforms, now, maxCandidateJobs)
	if err != nil {
		return nil, fmt.Errorf("select candidate jobs: %w", err)
	}
	defer rows.Close()

	var jobs []candidateJob
	for rows.Next() {
		var job candidateJob
		if err := rows.Scan(
			&job.id, &job.merchantSlug, &job.code, &job.platform,
			&job.customerType, &job.region, &job.basketHint, &job.timeoutSec,
		); err != nil {
			return nil, fmt.Errorf("scan candidate job: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate candidate jobs: %w", err)
	}
	return jobs, nil
}

func (d *Dispatcher) tryLeaseCandidate(
	ctx context.Context,
	tx pgx.Tx,
	nodeID uuid.UUID,
	availableSlots []string,
	job candidateJob,
	now time.Time,
) (lease domain.JobLease, leased, markedNoSession bool, err error) {
	adapter, ok, err := lockAdapterForDispatch(ctx, tx, job.merchantSlug, now)
	if err != nil || !ok {
		return domain.JobLease{}, false, false, err
	}

	sess, found, err := lockReadySession(ctx, tx, job)
	if err != nil {
		return domain.JobLease{}, false, false, err
	}
	if !found {
		marked, markErr := maybeMarkNoHealthySession(ctx, tx, job, now)
		return domain.JobLease{}, false, marked, markErr
	}

	deviceID, deviceExternalID, ok, err := lockIdleDevice(ctx, tx, nodeID, job.platform, availableSlots)
	if err != nil || !ok {
		return domain.JobLease{}, false, false, err
	}

	authStatePlain, err := d.cipher.Decrypt(sess.authStateEncrypted)
	if err != nil {
		return domain.JobLease{}, false, false, fmt.Errorf("decrypt session auth state: %w", err)
	}
	proxyURL, err := d.resolveProxyURL(ctx, tx, sess.proxyID)
	if err != nil {
		return domain.JobLease{}, false, false, err
	}

	leaseExpiresAt := now.Add(time.Duration(job.timeoutSec)*time.Second + d.cfg.LeaseGracePeriod)
	if err := commitLeaseState(ctx, tx, leaseUpdate{
		adapter:        adapter,
		jobID:          job.id,
		nodeID:         nodeID,
		deviceID:       deviceID,
		sessionID:      sess.id,
		now:            now,
		leaseExpiresAt: leaseExpiresAt,
	}); err != nil {
		return domain.JobLease{}, false, false, err
	}

	return domain.JobLease{
		JobID:            job.id,
		MerchantSlug:     job.merchantSlug,
		Code:             job.code,
		Platform:         job.platform,
		CustomerType:     job.customerType,
		Region:           job.region,
		BasketHintJSON:   string(job.basketHint),
		TimeoutSec:       job.timeoutSec,
		SessionID:        sess.id,
		AuthStateJSON:    string(authStatePlain),
		ProxyURL:         proxyURL,
		DeviceExternalID: deviceExternalID,
		LeaseExpiresAt:   leaseExpiresAt,
	}, true, false, nil
}

func lockAdapterForDispatch(ctx context.Context, tx pgx.Tx, merchantSlug string, now time.Time) (lockedAdapter, bool, error) {
	var a lockedAdapter
	err := tx.QueryRow(ctx, `
		SELECT merchant_slug, enabled, max_rps, cooldown_sec, circuit_failure_threshold,
		       circuit_state, circuit_failures, circuit_open_until, last_dispatch_at
		FROM adapters
		WHERE merchant_slug = $1
		FOR UPDATE SKIP LOCKED
	`, merchantSlug).Scan(
		&a.merchantSlug, &a.enabled, &a.maxRPS, &a.cooldownSec, &a.circuitFailureThreshold,
		&a.circuitState, &a.circuitFailures, &a.circuitOpenUntil, &a.lastDispatchAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedAdapter{}, false, nil
	}
	if err != nil {
		return lockedAdapter{}, false, fmt.Errorf("lock adapter: %w", err)
	}
	if !a.enabled {
		return lockedAdapter{}, false, nil
	}
	if a.circuitState == domain.CircuitOpen {
		if a.circuitOpenUntil == nil || a.circuitOpenUntil.After(now) {
			return lockedAdapter{}, false, nil
		}
	}
	if a.circuitState == domain.CircuitHalfOpen {
		var probeRunning bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM farm_jobs WHERE merchant_slug = $1 AND status = 'running')
		`, merchantSlug).Scan(&probeRunning); err != nil {
			return lockedAdapter{}, false, fmt.Errorf("check half-open probe: %w", err)
		}
		if probeRunning {
			return lockedAdapter{}, false, nil
		}
	}
	if a.lastDispatchAt != nil {
		minGap := time.Duration(float64(time.Second) / a.maxRPS)
		if now.Sub(*a.lastDispatchAt) < minGap {
			return lockedAdapter{}, false, nil
		}
	}
	return a, true, nil
}

func lockReadySession(ctx context.Context, tx pgx.Tx, job candidateJob) (leasedSession, bool, error) {
	var sess leasedSession
	err := tx.QueryRow(ctx, `
		SELECT id, auth_state_encrypted, proxy_id
		FROM sessions
		WHERE merchant_slug = $1
		  AND platform = $2
		  AND status = 'ready'
		  AND ($3 = 'all' OR customer_type IN ($3, 'all'))
		ORDER BY
		  CASE WHEN region = $4 THEN 0 ELSE 1 END,
		  CASE WHEN customer_type = $3 THEN 0 WHEN customer_type = 'all' THEN 1 ELSE 2 END,
		  last_used_at ASC NULLS FIRST,
		  created_at ASC
		FOR UPDATE SKIP LOCKED
		LIMIT 1
	`, job.merchantSlug, job.platform, job.customerType, job.region).Scan(
		&sess.id, &sess.authStateEncrypted, &sess.proxyID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return leasedSession{}, false, nil
	}
	if err != nil {
		return leasedSession{}, false, fmt.Errorf("lock ready session: %w", err)
	}
	return sess, true, nil
}

func maybeMarkNoHealthySession(ctx context.Context, tx pgx.Tx, job candidateJob, now time.Time) (bool, error) {
	var hasRecoverable bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM sessions
			WHERE merchant_slug = $1
			  AND platform = $2
			  AND ($3 = 'all' OR customer_type IN ($3, 'all'))
			  AND status IN ('ready', 'busy', 'cooldown')
		)
	`, job.merchantSlug, job.platform, job.customerType).Scan(&hasRecoverable)
	if err != nil {
		return false, fmt.Errorf("check recoverable sessions: %w", err)
	}
	if hasRecoverable {
		return false, nil
	}

	if _, err := tx.Exec(ctx, `
		UPDATE farm_jobs
		SET status = 'completed',
		    outcome = 'inconclusive',
		    inconclusive_reason = 'no_healthy_session',
		    finished_at = $2,
		    updated_at = $2
		WHERE id = $1
	`, job.id, now); err != nil {
		return false, fmt.Errorf("mark job no_healthy_session: %w", err)
	}
	return true, nil
}

func lockIdleDevice(
	ctx context.Context,
	tx pgx.Tx,
	nodeID uuid.UUID,
	platform string,
	availableSlots []string,
) (deviceID uuid.UUID, externalID string, found bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT id, external_id
		FROM devices
		WHERE node_id = $1
		  AND platform = $2
		  AND rotation_status = 'active'
		  AND slot_status = 'idle'
		  AND (cardinality($3::text[]) = 0 OR external_id = ANY($3))
		ORDER BY external_id ASC
		FOR UPDATE SKIP LOCKED
		LIMIT 1
	`, nodeID, platform, nonNilSlice(availableSlots)).Scan(&deviceID, &externalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", false, nil
	}
	if err != nil {
		return uuid.Nil, "", false, fmt.Errorf("lock idle device: %w", err)
	}
	return deviceID, externalID, true, nil
}

func (d *Dispatcher) resolveProxyURL(ctx context.Context, tx pgx.Tx, proxyID *uuid.UUID) (string, error) {
	if proxyID == nil {
		return "", nil
	}
	var scheme, endpoint, health string
	var authEncrypted []byte
	err := tx.QueryRow(ctx, `
		SELECT scheme, endpoint, auth_encrypted, health_status
		FROM proxies
		WHERE id = $1
	`, *proxyID).Scan(&scheme, &endpoint, &authEncrypted, &health)
	if errors.Is(err, pgx.ErrNoRows) || health == domain.ProxyHealthDisabled {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load proxy for lease: %w", err)
	}

	proxyURL := &url.URL{Scheme: scheme, Host: endpoint}
	if len(authEncrypted) > 0 {
		plain, decErr := d.cipher.Decrypt(authEncrypted)
		if decErr != nil {
			return "", fmt.Errorf("decrypt proxy credentials: %w", decErr)
		}
		username, secret, parseErr := domain.DecodeProxyAuth(plain)
		if parseErr != nil {
			return "", fmt.Errorf("decode proxy credentials: %w", parseErr)
		}
		if username != "" || secret != "" {
			proxyURL.User = url.UserPassword(username, secret)
		}
	}
	return proxyURL.String(), nil
}

type leaseUpdate struct {
	adapter        lockedAdapter
	jobID          uuid.UUID
	nodeID         uuid.UUID
	deviceID       uuid.UUID
	sessionID      uuid.UUID
	now            time.Time
	leaseExpiresAt time.Time
}

func commitLeaseState(ctx context.Context, tx pgx.Tx, u leaseUpdate) error {
	nextCircuit := u.adapter.circuitState
	if nextCircuit == domain.CircuitOpen {
		nextCircuit = domain.CircuitHalfOpen
	}
	if _, err := tx.Exec(ctx, `
		UPDATE adapters
		SET circuit_state = $2,
		    last_dispatch_at = $3,
		    updated_at = $3
		WHERE merchant_slug = $1
	`, u.adapter.merchantSlug, nextCircuit, u.now); err != nil {
		return fmt.Errorf("update adapter dispatch state: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sessions
		SET status = 'busy',
		    updated_at = $2
		WHERE id = $1
	`, u.sessionID, u.now); err != nil {
		return fmt.Errorf("mark session busy: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE devices
		SET slot_status = 'busy',
		    updated_at = $2
		WHERE id = $1
	`, u.deviceID, u.now); err != nil {
		return fmt.Errorf("mark device busy: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE farm_jobs
		SET status = 'running',
		    started_at = COALESCE(started_at, $2),
		    lease_expires_at = $3,
		    attempts = attempts + 1,
		    assigned_node_id = $4,
		    assigned_device_id = $5,
		    assigned_session_id = $6,
		    updated_at = $2
		WHERE id = $1
	`, u.jobID, u.now, u.leaseExpiresAt, u.nodeID, u.deviceID, u.sessionID); err != nil {
		return fmt.Errorf("mark job running: %w", err)
	}
	return nil
}

// ReportResult atomically records a job outcome, artifacts, session health, device slot, and circuit breaker state.
func (d *Dispatcher) ReportResult(ctx context.Context, input domain.ReportResultInput) (string, error) {
	normalized, err := validateReportResult(input)
	if err != nil {
		return "", err
	}

	now := d.now()
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin report result tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	jobLeaseState, err := lockRunningJobForReport(ctx, tx, normalized.JobID, normalized.NodeID)
	if err != nil {
		return "", err
	}
	if err := applyReportEffects(ctx, tx, jobLeaseState, normalized, now); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit report result tx: %w", err)
	}
	return domain.JobStatusCompleted, nil
}

type runningJobState struct {
	merchantSlug    string
	assignedDevice  *uuid.UUID
	assignedSession *uuid.UUID
}

func lockRunningJobForReport(ctx context.Context, tx pgx.Tx, jobID, nodeID uuid.UUID) (runningJobState, error) {
	var status string
	var assignedNode *uuid.UUID
	var st runningJobState
	err := tx.QueryRow(ctx, `
		SELECT status, merchant_slug, assigned_node_id, assigned_device_id, assigned_session_id
		FROM farm_jobs
		WHERE id = $1
		FOR UPDATE
	`, jobID).Scan(&status, &st.merchantSlug, &assignedNode, &st.assignedDevice, &st.assignedSession)
	if errors.Is(err, pgx.ErrNoRows) {
		return runningJobState{}, domain.ErrNotFound
	}
	if err != nil {
		return runningJobState{}, fmt.Errorf("lock job for report: %w", err)
	}
	if status != domain.JobStatusRunning || assignedNode == nil || *assignedNode != nodeID {
		return runningJobState{}, domain.ErrLeaseMismatch
	}
	return st, nil
}

func applyReportEffects(
	ctx context.Context,
	tx pgx.Tx,
	jobState runningJobState,
	normalized domain.ReportResultInput,
	now time.Time,
) error {
	var cooldownSec, failureThreshold, circuitFailures int
	var circuitState string
	err := tx.QueryRow(ctx, `
		SELECT cooldown_sec, circuit_failure_threshold, circuit_state, circuit_failures
		FROM adapters
		WHERE merchant_slug = $1
		FOR UPDATE
	`, jobState.merchantSlug).Scan(&cooldownSec, &failureThreshold, &circuitState, &circuitFailures)
	if err != nil {
		return fmt.Errorf("lock adapter for report: %w", err)
	}
	if err := insertArtifacts(ctx, tx, normalized.JobID, normalized.Artifacts, now); err != nil {
		return err
	}
	if err := updateSessionAfterReport(ctx, tx, jobState.assignedSession, normalized.SessionHealth, cooldownSec, now); err != nil {
		return err
	}
	if jobState.assignedDevice != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE devices
			SET slot_status = CASE WHEN slot_status = 'busy' THEN 'idle' ELSE slot_status END,
			    updated_at = $2
			WHERE id = $1
		`, *jobState.assignedDevice, now); err != nil {
			return fmt.Errorf("release device slot: %w", err)
		}
	}
	if err := updateCircuitBreaker(ctx, tx, circuitUpdate{
		merchantSlug:     jobState.merchantSlug,
		outcome:          normalized.Outcome,
		inconclusiveWhy:  normalized.InconclusiveReason,
		circuitState:     circuitState,
		circuitFailures:  circuitFailures,
		failureThreshold: failureThreshold,
		cooldownSec:      cooldownSec,
		now:              now,
	}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE farm_jobs
		SET status = 'completed',
		    outcome = $2,
		    discount_minor = $3,
		    currency = $4,
		    discount_percent = $5,
		    applied_conditions_note = $6,
		    reject_reason = $7,
		    raw_reason = $8,
		    inconclusive_reason = $9,
		    lease_expires_at = NULL,
		    finished_at = $10,
		    updated_at = $10
		WHERE id = $1
	`, normalized.JobID, normalized.Outcome, normalized.DiscountMinor, normalized.Currency,
		normalized.DiscountPercent, normalized.AppliedConditionsNote, normalized.RejectReason,
		normalized.RawReason, normalized.InconclusiveReason, now); err != nil {
		return fmt.Errorf("finalize farm job: %w", err)
	}
	return nil
}

func validateReportResult(input domain.ReportResultInput) (domain.ReportResultInput, error) {
	if input.NodeID == uuid.Nil {
		return domain.ReportResultInput{}, domain.InvalidInput("node_id is required")
	}
	if input.JobID == uuid.Nil {
		return domain.ReportResultInput{}, domain.InvalidInput("job_id is required")
	}
	if !domain.IsValidOutcome(input.Outcome) {
		return domain.ReportResultInput{}, domain.InvalidInput("invalid outcome %q", input.Outcome)
	}
	if input.SessionHealth == "" {
		input.SessionHealth = domain.SessionHealthOK
	}
	if !domain.IsValidSessionHealth(input.SessionHealth) {
		return domain.ReportResultInput{}, domain.InvalidInput("invalid session_health %q", input.SessionHealth)
	}

	if err := normalizeOutcomeReasons(&input); err != nil {
		return domain.ReportResultInput{}, err
	}
	if err := validateArtifactUploads(input.Artifacts); err != nil {
		return domain.ReportResultInput{}, err
	}
	return input, nil
}

func normalizeOutcomeReasons(input *domain.ReportResultInput) error {
	switch input.Outcome {
	case domain.OutcomeApplied:
		input.RejectReason = nil
		input.InconclusiveReason = nil
	case domain.OutcomeRejected:
		input.InconclusiveReason = nil
		if input.RejectReason == nil || strings.TrimSpace(*input.RejectReason) == "" {
			other := "other"
			input.RejectReason = &other
			return nil
		}
		if !domain.IsValidRejectReason(*input.RejectReason) {
			return domain.InvalidInput("invalid reject_reason %q", *input.RejectReason)
		}
	case domain.OutcomeInconclusive:
		input.RejectReason = nil
		if input.InconclusiveReason == nil || strings.TrimSpace(*input.InconclusiveReason) == "" {
			inferred := inferInconclusiveReason(input.SessionHealth)
			input.InconclusiveReason = &inferred
			return nil
		}
		if !domain.IsValidInconclusiveReason(*input.InconclusiveReason) {
			return domain.InvalidInput("invalid inconclusive_reason %q", *input.InconclusiveReason)
		}
	}
	return nil
}

func validateArtifactUploads(artifacts []domain.ArtifactUpload) error {
	if len(artifacts) > domain.MaxArtifactsPerJob {
		return domain.InvalidInput("too many artifacts (max %d)", domain.MaxArtifactsPerJob)
	}
	for i, art := range artifacts {
		if !domain.IsValidArtifactKind(art.Kind) {
			return domain.InvalidInput("artifact[%d] has invalid kind %q", i, art.Kind)
		}
		if strings.TrimSpace(art.ContentType) == "" {
			return domain.InvalidInput("artifact[%d] content_type is required", i)
		}
		if len(art.Data) > domain.MaxArtifactBytes {
			return domain.InvalidInput("artifact[%d] exceeds max size of %d bytes", i, domain.MaxArtifactBytes)
		}
		if len(art.MetaJSON) > 0 && !json.Valid(art.MetaJSON) {
			return domain.InvalidInput("artifact[%d] meta_json must be valid JSON", i)
		}
	}
	return nil
}

func inferInconclusiveReason(sessionHealth string) string {
	switch sessionHealth {
	case domain.SessionHealthCaptcha:
		return domain.InconclusiveCaptcha
	case domain.SessionHealthNeedsReauth:
		return domain.InconclusiveNeedsReauth
	case domain.SessionHealthBanned:
		return domain.InconclusiveSessionBanned
	default:
		return domain.InconclusiveInternalError
	}
}

func insertArtifacts(ctx context.Context, tx pgx.Tx, jobID uuid.UUID, artifacts []domain.ArtifactUpload, now time.Time) error {
	for _, art := range artifacts {
		meta := art.MetaJSON
		if len(meta) == 0 {
			meta = json.RawMessage(`{}`)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO farm_job_artifacts (job_id, kind, content_type, data, meta_json, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, jobID, art.Kind, strings.TrimSpace(art.ContentType), art.Data, meta, now); err != nil {
			return fmt.Errorf("insert job artifact: %w", err)
		}
	}
	return nil
}

func updateSessionAfterReport(
	ctx context.Context,
	tx pgx.Tx,
	sessionID *uuid.UUID,
	sessionHealth string,
	cooldownSec int,
	now time.Time,
) error {
	if sessionID == nil {
		return nil
	}
	switch sessionHealth {
	case domain.SessionHealthOK:
		_, err := tx.Exec(ctx, `
			UPDATE sessions
			SET status = 'ready',
			    fail_streak = 0,
			    cooldown_until = NULL,
			    last_used_at = $2,
			    updated_at = $2
			WHERE id = $1
		`, *sessionID, now)
		if err != nil {
			return fmt.Errorf("release healthy session: %w", err)
		}
	case domain.SessionHealthCaptcha:
		cooldownUntil := now.Add(time.Duration(cooldownSec) * time.Second)
		_, err := tx.Exec(ctx, `
			UPDATE sessions
			SET status = 'cooldown',
			    cooldown_until = $2,
			    fail_streak = fail_streak + 1,
			    last_used_at = $3,
			    updated_at = $3
			WHERE id = $1
		`, *sessionID, cooldownUntil, now)
		if err != nil {
			return fmt.Errorf("cooldown captcha session: %w", err)
		}
	case domain.SessionHealthNeedsReauth:
		_, err := tx.Exec(ctx, `
			UPDATE sessions
			SET status = 'needs_reauth',
			    cooldown_until = NULL,
			    fail_streak = fail_streak + 1,
			    last_used_at = $2,
			    updated_at = $2
			WHERE id = $1
		`, *sessionID, now)
		if err != nil {
			return fmt.Errorf("flag session needs_reauth: %w", err)
		}
	case domain.SessionHealthBanned:
		_, err := tx.Exec(ctx, `
			UPDATE sessions
			SET status = 'banned',
			    cooldown_until = NULL,
			    fail_streak = fail_streak + 1,
			    last_used_at = $2,
			    updated_at = $2
			WHERE id = $1
		`, *sessionID, now)
		if err != nil {
			return fmt.Errorf("flag session banned: %w", err)
		}
	}
	return nil
}

type circuitUpdate struct {
	merchantSlug     string
	outcome          string
	inconclusiveWhy  *string
	circuitState     string
	circuitFailures  int
	failureThreshold int
	cooldownSec      int
	now              time.Time
}

func updateCircuitBreaker(ctx context.Context, tx pgx.Tx, u circuitUpdate) error {
	if u.outcome == domain.OutcomeApplied || u.outcome == domain.OutcomeRejected {
		_, err := tx.Exec(ctx, `
			UPDATE adapters
			SET circuit_state = 'closed',
			    circuit_failures = 0,
			    circuit_open_until = NULL,
			    updated_at = $2
			WHERE merchant_slug = $1
		`, u.merchantSlug, u.now)
		if err != nil {
			return fmt.Errorf("reset circuit breaker on business outcome: %w", err)
		}
		return nil
	}

	if u.inconclusiveWhy == nil || !domain.IsCircuitTrippingReason(*u.inconclusiveWhy) {
		return nil
	}

	nextFailures := u.circuitFailures + 1
	nextState := u.circuitState
	var openUntil *time.Time
	if u.circuitState == domain.CircuitHalfOpen || nextFailures >= u.failureThreshold {
		nextState = domain.CircuitOpen
		until := u.now.Add(time.Duration(u.cooldownSec) * time.Second)
		openUntil = &until
	}
	_, err := tx.Exec(ctx, `
		UPDATE adapters
		SET circuit_state = $2,
		    circuit_failures = $3,
		    circuit_open_until = $4,
		    updated_at = $5
		WHERE merchant_slug = $1
	`, u.merchantSlug, nextState, nextFailures, openUntil, u.now)
	if err != nil {
		return fmt.Errorf("increment circuit breaker failures: %w", err)
	}
	return nil
}

// RunMaintenanceTick reclaims expired job leases, releases expired session cooldowns, and marks stale nodes offline.
func (d *Dispatcher) RunMaintenanceTick(ctx context.Context) (domain.MaintenanceSummary, error) {
	now := d.now()
	var summary domain.MaintenanceSummary

	requeued, timedOut, err := d.reclaimExpiredLeases(ctx, now)
	if err != nil {
		return summary, err
	}
	summary.RequeuedJobs = requeued
	summary.TimedOutJobs = timedOut

	released, err := d.releaseExpiredCooldowns(ctx, now)
	if err != nil {
		return summary, err
	}
	summary.ReleasedSessions = released

	offlined, err := d.offlineStaleNodes(ctx, now)
	if err != nil {
		return summary, err
	}
	summary.OfflinedNodes = offlined

	return summary, nil
}

type expiredLeaseRow struct {
	jobID     uuid.UUID
	sessionID *uuid.UUID
	deviceID  *uuid.UUID
	attempts  int
	maxAtt    int
}

func (d *Dispatcher) reclaimExpiredLeases(ctx context.Context, now time.Time) (requeued, timedOut int, err error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("begin lease reclaim tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, assigned_session_id, assigned_device_id, attempts, max_attempts
		FROM farm_jobs
		WHERE status = 'running'
		  AND lease_expires_at IS NOT NULL
		  AND lease_expires_at <= $1
		ORDER BY lease_expires_at ASC
		FOR UPDATE SKIP LOCKED
		LIMIT $2
	`, now, reaperBatchLimit)
	if err != nil {
		return 0, 0, fmt.Errorf("select expired leases: %w", err)
	}
	var expired []expiredLeaseRow
	for rows.Next() {
		var r expiredLeaseRow
		if err := rows.Scan(&r.jobID, &r.sessionID, &r.deviceID, &r.attempts, &r.maxAtt); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("scan expired lease: %w", err)
		}
		expired = append(expired, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, fmt.Errorf("iterate expired leases: %w", err)
	}

	cooldownUntil := now.Add(d.cfg.ExpiredSessionCooldown)
	for _, r := range expired {
		wasRequeued, reclaimErr := reclaimSingleLease(ctx, tx, r, cooldownUntil, now)
		if reclaimErr != nil {
			return 0, 0, reclaimErr
		}
		if wasRequeued {
			requeued++
		} else {
			timedOut++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("commit lease reclaim tx: %w", err)
	}
	return requeued, timedOut, nil
}

func reclaimSingleLease(
	ctx context.Context,
	tx pgx.Tx,
	r expiredLeaseRow,
	cooldownUntil time.Time,
	now time.Time,
) (bool, error) {
	if r.sessionID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE sessions
			SET status = 'cooldown',
			    cooldown_until = $2,
			    fail_streak = fail_streak + 1,
			    updated_at = $3
			WHERE id = $1 AND status = 'busy'
		`, *r.sessionID, cooldownUntil, now); err != nil {
			return false, fmt.Errorf("cooldown expired lease session: %w", err)
		}
	}
	if r.deviceID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE devices
			SET slot_status = 'idle',
			    updated_at = $2
			WHERE id = $1 AND slot_status = 'busy'
		`, *r.deviceID, now); err != nil {
			return false, fmt.Errorf("release expired lease device: %w", err)
		}
	}
	if r.attempts < r.maxAtt {
		if _, err := tx.Exec(ctx, `
			UPDATE farm_jobs
			SET status = 'queued',
			    assigned_node_id = NULL,
			    assigned_device_id = NULL,
			    assigned_session_id = NULL,
			    lease_expires_at = NULL,
			    updated_at = $2
			WHERE id = $1
		`, r.jobID, now); err != nil {
			return false, fmt.Errorf("requeue expired job: %w", err)
		}
		return true, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE farm_jobs
		SET status = 'completed',
		    outcome = 'inconclusive',
		    inconclusive_reason = 'timeout',
		    lease_expires_at = NULL,
		    finished_at = $2,
		    updated_at = $2
		WHERE id = $1
	`, r.jobID, now); err != nil {
		return false, fmt.Errorf("timeout expired job: %w", err)
	}
	return false, nil
}

func (d *Dispatcher) releaseExpiredCooldowns(ctx context.Context, now time.Time) (int, error) {
	tag, err := d.pool.Exec(ctx, `
		UPDATE sessions
		SET status = 'ready',
		    cooldown_until = NULL,
		    updated_at = $1
		WHERE status = 'cooldown'
		  AND cooldown_until IS NOT NULL
		  AND cooldown_until <= $1
	`, now)
	if err != nil {
		return 0, fmt.Errorf("release expired session cooldowns: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func (d *Dispatcher) offlineStaleNodes(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.Add(-d.cfg.NodeHeartbeatTTL)
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin stale nodes tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE nodes
		SET status = 'offline',
		    updated_at = $2
		WHERE status <> 'offline'
		  AND last_heartbeat_at < $1
	`, cutoff, now)
	if err != nil {
		return 0, fmt.Errorf("mark stale nodes offline: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE devices
		SET slot_status = 'offline',
		    updated_at = $1
		WHERE node_id IN (SELECT id FROM nodes WHERE status = 'offline')
		  AND slot_status <> 'offline'
	`, now); err != nil {
		return 0, fmt.Errorf("mark offline node devices offline: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit stale nodes tx: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
