package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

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
			WHERE id = $1 AND status = 'busy'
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
			WHERE id = $1 AND status = 'busy'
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
			WHERE id = $1 AND status = 'busy'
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
			WHERE id = $1 AND status = 'busy'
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
