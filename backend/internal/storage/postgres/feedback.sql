-- name: CheckOfferForFeedback :one
SELECT effective_lifecycle
FROM public_offers
WHERE id = sqlc.arg(id);

-- name: LockOfferRowForFeedback :one
SELECT id,
       source_kind,
       verification_score,
       verification_method,
       last_checked_at,
       terms_updated_at,
       clock_timestamp()::timestamptz AS as_of
FROM promo_codes
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: GetLatestDecisiveOfferCheck :one
SELECT method, status, finished_at
FROM promo_checks
WHERE promo_code_id = sqlc.arg(promo_code_id)
  AND method IN ('manual', 'api', 'cart_test')
  AND started_at >= sqlc.arg(terms_updated_at)::timestamptz
  AND finished_at <= sqlc.arg(as_of)::timestamptz
  AND status IN ('applied', 'rejected')
ORDER BY finished_at DESC, id ASC
LIMIT 1;

-- name: UpsertPromoFeedback :one
INSERT INTO promo_feedback (
    promo_code_id,
    guest_session_id,
    verdict,
    reason,
    comment,
    created_at,
    updated_at
)
VALUES (
    sqlc.arg(promo_code_id),
    sqlc.arg(guest_session_id)::uuid,
    sqlc.arg(verdict),
    sqlc.narg(reason)::text,
    sqlc.narg(comment)::text,
    sqlc.arg(now)::timestamptz,
    sqlc.arg(now)::timestamptz
)
ON CONFLICT (promo_code_id, guest_session_id) WHERE guest_session_id IS NOT NULL
DO UPDATE SET
    verdict = EXCLUDED.verdict,
    reason = EXCLUDED.reason,
    comment = EXCLUDED.comment,
    updated_at = GREATEST(promo_feedback.updated_at, EXCLUDED.updated_at)
RETURNING promo_code_id, verdict, reason;

-- name: ListRecentOfferFeedback :many
SELECT verdict, reason, updated_at
FROM promo_feedback
WHERE promo_code_id = sqlc.arg(promo_code_id)
  AND updated_at >= sqlc.arg(since)::timestamptz
ORDER BY updated_at DESC, id ASC;

-- name: UpdateOfferFeedbackMetrics :exec
UPDATE promo_codes
SET verification_score = sqlc.arg(verification_score)::integer,
    success_7d = sqlc.arg(success_7d)::integer,
    fail_7d = sqlc.arg(fail_7d)::integer,
    fail_reasons = sqlc.arg(fail_reasons)::jsonb,
    verification_method = COALESCE(sqlc.narg(verification_method)::text, verification_method),
    last_checked_at = COALESCE(sqlc.narg(last_checked_at)::timestamptz, last_checked_at)
WHERE id = sqlc.arg(id);
