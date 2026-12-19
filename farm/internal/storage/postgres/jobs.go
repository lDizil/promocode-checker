package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

const selectJobCols = `
	id, idempotency_key, merchant_slug, code, platform, customer_type, region,
	basket_hint, priority, timeout_sec, status, outcome, discount_minor, currency,
	discount_percent, applied_conditions_note, reject_reason, raw_reason,
	inconclusive_reason, assigned_node_id, assigned_device_id, assigned_session_id,
	lease_expires_at, attempts, max_attempts, created_at, started_at, finished_at, updated_at
`

func (s *Store) CreateCheck(ctx context.Context, input domain.CreateCheckInput) (domain.FarmJob, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.FarmJob{}, wrapQueryErr("begin create check tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	existing, ok, findErr := findJobByIdempotencyKey(ctx, tx, input.IdempotencyKey)
	if findErr != nil {
		return domain.FarmJob{}, findErr
	}
	if ok {
		if matchErr := verifyIdempotencyMatch(existing, input); matchErr != nil {
			return domain.FarmJob{}, matchErr
		}
		return existing, nil
	}

	if adapterErr := ensureAdapterSupports(ctx, tx, input.MerchantSlug, input.Platform); adapterErr != nil {
		return domain.FarmJob{}, adapterErr
	}

	now := s.now()
	var basketArg any
	if len(input.BasketHint) > 0 {
		basketArg = input.BasketHint
	}

	var job domain.FarmJob
	err = scanJob(tx.QueryRow(ctx, `
		INSERT INTO farm_jobs (
			idempotency_key, merchant_slug, code, platform, customer_type,
			region, basket_hint, priority, timeout_sec, status, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'queued', $10, $10)
		ON CONFLICT (idempotency_key) DO NOTHING
		RETURNING `+selectJobCols,
		input.IdempotencyKey, input.MerchantSlug, input.Code, input.Platform, input.CustomerType,
		input.Region, basketArg, input.Priority, input.TimeoutSec, now,
	), &job)
	if errors.Is(err, pgx.ErrNoRows) {
		existing, ok, findErr := findJobByIdempotencyKey(ctx, tx, input.IdempotencyKey)
		if findErr != nil {
			return domain.FarmJob{}, findErr
		}
		if !ok {
			return domain.FarmJob{}, domain.ErrConflict
		}
		if matchErr := verifyIdempotencyMatch(existing, input); matchErr != nil {
			return domain.FarmJob{}, matchErr
		}
		return existing, nil
	}
	if err != nil {
		return domain.FarmJob{}, wrapQueryErr("insert farm job", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.FarmJob{}, wrapQueryErr("commit create check tx", err)
	}
	return job, nil
}

func (s *Store) GetCheck(ctx context.Context, id uuid.UUID) (domain.FarmJob, error) {
	var job domain.FarmJob
	err := scanJob(s.pool.QueryRow(ctx, `SELECT `+selectJobCols+` FROM farm_jobs WHERE id = $1`, id), &job)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FarmJob{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.FarmJob{}, wrapQueryErr("get farm job", err)
	}
	return job, nil
}

func (s *Store) CancelCheck(ctx context.Context, id uuid.UUID) (domain.FarmJob, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.FarmJob{}, wrapQueryErr("begin cancel check tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	var job domain.FarmJob
	err = scanJob(tx.QueryRow(ctx, `SELECT `+selectJobCols+` FROM farm_jobs WHERE id = $1 FOR UPDATE`, id), &job)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FarmJob{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.FarmJob{}, wrapQueryErr("lock farm job for cancel", err)
	}

	if job.Status == domain.JobStatusCancelled {
		return job, nil
	}
	if job.Status != domain.JobStatusQueued {
		return domain.FarmJob{}, domain.ErrInvalidState
	}

	err = scanJob(tx.QueryRow(ctx, `
		UPDATE farm_jobs
		SET status = 'cancelled',
		    outcome = 'inconclusive',
		    inconclusive_reason = 'cancelled',
		    finished_at = $2,
		    updated_at = $2
		WHERE id = $1
		RETURNING `+selectJobCols, id, now), &job)
	if err != nil {
		return domain.FarmJob{}, wrapQueryErr("cancel farm job", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.FarmJob{}, wrapQueryErr("commit cancel check tx", err)
	}
	return job, nil
}

func (s *Store) ListJobs(ctx context.Context, filter domain.JobFilter) (domain.JobPage, error) {
	var where []string
	var args []any

	if filter.MerchantSlug != "" {
		args = append(args, filter.MerchantSlug)
		where = append(where, fmt.Sprintf("merchant_slug = $%d", len(args)))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if filter.Outcome != "" {
		args = append(args, filter.Outcome)
		where = append(where, fmt.Sprintf("outcome = $%d", len(args)))
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM farm_jobs`+whereClause, args...).Scan(&total); err != nil {
		return domain.JobPage{}, wrapQueryErr("count farm jobs", err)
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	listArgs := append(slices.Clone(args), filter.Limit, filter.Offset)

	rows, err := s.pool.Query(ctx,
		`SELECT `+selectJobCols+` FROM farm_jobs`+whereClause+
			fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, limitArg, offsetArg),
		listArgs...,
	)
	if err != nil {
		return domain.JobPage{}, wrapQueryErr("list farm jobs", err)
	}
	defer rows.Close()

	items := make([]domain.FarmJob, 0)
	for rows.Next() {
		var job domain.FarmJob
		if err := scanJob(rows, &job); err != nil {
			return domain.JobPage{}, wrapQueryErr("scan farm job", err)
		}
		items = append(items, job)
	}
	if err := rows.Err(); err != nil {
		return domain.JobPage{}, wrapQueryErr("iterate farm jobs", err)
	}

	return domain.JobPage{
		Items:  items,
		Total:  total,
		Limit:  filter.Limit,
		Offset: filter.Offset,
	}, nil
}

func (s *Store) GetJobDebug(ctx context.Context, id uuid.UUID) (domain.JobDebug, error) {
	job, err := s.GetCheck(ctx, id)
	if err != nil {
		return domain.JobDebug{}, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, job_id, kind, content_type, octet_length(data)::int AS size_bytes, meta_json, created_at
		FROM farm_job_artifacts
		WHERE job_id = $1
		ORDER BY created_at ASC
	`, id)
	if err != nil {
		return domain.JobDebug{}, wrapQueryErr("list job artifacts", err)
	}
	defer rows.Close()

	artifacts := make([]domain.ArtifactMeta, 0)
	for rows.Next() {
		var meta domain.ArtifactMeta
		if err := rows.Scan(
			&meta.ID, &meta.JobID, &meta.Kind, &meta.ContentType,
			&meta.SizeBytes, &meta.Meta, &meta.CreatedAt,
		); err != nil {
			return domain.JobDebug{}, wrapQueryErr("scan artifact meta", err)
		}
		artifacts = append(artifacts, meta)
	}
	if err := rows.Err(); err != nil {
		return domain.JobDebug{}, wrapQueryErr("iterate job artifacts", err)
	}

	return domain.JobDebug{
		FarmJob:   job,
		Artifacts: artifacts,
	}, nil
}

func (s *Store) GetJobArtifact(ctx context.Context, jobID, artifactID uuid.UUID) (domain.Artifact, error) {
	var art domain.Artifact
	err := s.pool.QueryRow(ctx, `
		SELECT id, job_id, kind, content_type, octet_length(data)::int AS size_bytes, meta_json, created_at, data
		FROM farm_job_artifacts
		WHERE job_id = $1 AND id = $2
	`, jobID, artifactID).Scan(
		&art.ID, &art.JobID, &art.Kind, &art.ContentType,
		&art.SizeBytes, &art.Meta, &art.CreatedAt, &art.Data,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Artifact{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Artifact{}, wrapQueryErr("get job artifact", err)
	}
	return art, nil
}

func findJobByIdempotencyKey(ctx context.Context, tx pgx.Tx, key string) (domain.FarmJob, bool, error) {
	var job domain.FarmJob
	err := scanJob(tx.QueryRow(ctx, `SELECT `+selectJobCols+` FROM farm_jobs WHERE idempotency_key = $1`, key), &job)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FarmJob{}, false, nil
	}
	if err != nil {
		return domain.FarmJob{}, false, wrapQueryErr("lookup job by idempotency key", err)
	}
	return job, true, nil
}

func verifyIdempotencyMatch(existing domain.FarmJob, input domain.CreateCheckInput) error {
	if existing.MerchantSlug != input.MerchantSlug ||
		existing.Code != input.Code ||
		existing.Platform != input.Platform ||
		existing.CustomerType != input.CustomerType ||
		existing.Region != input.Region ||
		!canonicalJSONEqual(existing.BasketHint, input.BasketHint) {
		return domain.ErrIdempotencyConflict
	}
	return nil
}

func canonicalJSONEqual(a, b json.RawMessage) bool {
	ta := bytes.TrimSpace(a)
	tb := bytes.TrimSpace(b)
	emptyA := len(ta) == 0 || bytes.Equal(ta, []byte("null"))
	emptyB := len(tb) == 0 || bytes.Equal(tb, []byte("null"))
	if emptyA && emptyB {
		return true
	}
	if emptyA != emptyB {
		return false
	}

	ca, errA := canonicalizeJSON(ta)
	cb, errB := canonicalizeJSON(tb)
	if errA != nil || errB != nil {
		return bytes.Equal(ta, tb)
	}
	return bytes.Equal(ca, cb)
}

func canonicalizeJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func ensureAdapterSupports(ctx context.Context, tx pgx.Tx, merchantSlug, platform string) error {
	var enabled bool
	var platforms []string
	err := tx.QueryRow(ctx, `
		SELECT enabled, platforms
		FROM adapters
		WHERE merchant_slug = $1
	`, merchantSlug).Scan(&enabled, &platforms)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrAdapterUnavailable
	}
	if err != nil {
		return wrapQueryErr("check adapter availability", err)
	}
	if !enabled || !slices.Contains(platforms, platform) {
		return domain.ErrAdapterUnavailable
	}
	return nil
}

func scanJob(row pgx.Row, job *domain.FarmJob) error {
	return row.Scan(
		&job.ID, &job.IdempotencyKey, &job.MerchantSlug, &job.Code, &job.Platform, &job.CustomerType,
		&job.Region, &job.BasketHint, &job.Priority, &job.TimeoutSec, &job.Status, &job.Outcome,
		&job.DiscountMinor, &job.Currency, &job.DiscountPercent, &job.AppliedConditionsNote,
		&job.RejectReason, &job.RawReason, &job.InconclusiveReason, &job.AssignedNodeID,
		&job.AssignedDeviceID, &job.AssignedSessionID, &job.LeaseExpiresAt, &job.Attempts,
		&job.MaxAttempts, &job.CreatedAt, &job.StartedAt, &job.FinishedAt, &job.UpdatedAt,
	)
}
