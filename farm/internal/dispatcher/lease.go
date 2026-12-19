package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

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
	effCircuit, circuitBlocked := domain.EffectiveCircuitState(a.circuitState, a.circuitOpenUntil, now)
	if circuitBlocked {
		return lockedAdapter{}, false, nil
	}
	if effCircuit == domain.CircuitHalfOpen {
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
	nextCircuit, _ := domain.EffectiveCircuitState(u.adapter.circuitState, u.adapter.circuitOpenUntil, u.now)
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
