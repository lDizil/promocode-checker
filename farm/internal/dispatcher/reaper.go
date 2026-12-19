package dispatcher

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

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
	jobID        uuid.UUID
	merchantSlug string
	sessionID    *uuid.UUID
	deviceID     *uuid.UUID
	attempts     int
	maxAtt       int
}

func (d *Dispatcher) reclaimExpiredLeases(ctx context.Context, now time.Time) (requeued, timedOut int, err error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("begin lease reclaim tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, merchant_slug, assigned_session_id, assigned_device_id, attempts, max_attempts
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
		if scanErr := rows.Scan(&r.jobID, &r.merchantSlug, &r.sessionID, &r.deviceID, &r.attempts, &r.maxAtt); scanErr != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("scan expired lease: %w", scanErr)
		}
		expired = append(expired, r)
	}
	rows.Close()
	if rowsErr := rows.Err(); rowsErr != nil {
		return 0, 0, fmt.Errorf("iterate expired leases: %w", rowsErr)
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
	// Maintain consistent lock order across transactions: farm_jobs -> adapters -> sessions -> devices.
	if r.attempts >= r.maxAtt {
		if err := recordTimeoutCircuitFailure(ctx, tx, r.merchantSlug, now); err != nil {
			return false, err
		}
	}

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

func recordTimeoutCircuitFailure(ctx context.Context, tx pgx.Tx, merchantSlug string, now time.Time) error {
	var cooldownSec, failureThreshold, circuitFailures int
	var circuitState string
	err := tx.QueryRow(ctx, `
		SELECT cooldown_sec, circuit_failure_threshold, circuit_state, circuit_failures
		FROM adapters
		WHERE merchant_slug = $1
		FOR UPDATE
	`, merchantSlug).Scan(&cooldownSec, &failureThreshold, &circuitState, &circuitFailures)
	if err != nil {
		return fmt.Errorf("lock adapter for lease timeout: %w", err)
	}
	reason := domain.InconclusiveTimeout
	return updateCircuitBreaker(ctx, tx, circuitUpdate{
		merchantSlug:     merchantSlug,
		outcome:          domain.OutcomeInconclusive,
		inconclusiveWhy:  &reason,
		circuitState:     circuitState,
		circuitFailures:  circuitFailures,
		failureThreshold: failureThreshold,
		cooldownSec:      cooldownSec,
		now:              now,
	})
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
