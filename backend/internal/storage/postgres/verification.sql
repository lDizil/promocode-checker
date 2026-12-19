-- name: GetOfferVerificationTarget :one
SELECT p.id, p.merchant_id, m.slug AS merchant_slug,
       p.offer_type, p.code, p.category, p.customer_type, p.platform,
       p.min_order_minor, p.min_order_currency, p.include_products,
       p.is_personal, p.is_one_time, p.terms_updated_at,
       m.archived_at AS merchant_archived_at,
       (m.id IS NOT NULL AND m.archived_at IS NULL AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND (
                 f.scope = 'global'
                 OR (f.scope = 'merchant' AND f.scope_id = m.id)
                 OR (f.scope = 'promo_code' AND f.scope_id = p.id)
             )
       ))::boolean AS verification_enabled
FROM promo_codes AS p
LEFT JOIN merchants AS m ON m.id = p.merchant_id
WHERE p.id = sqlc.arg(id);

-- name: LockOfferVerificationTarget :one
SELECT p.id, p.merchant_id, m.slug AS merchant_slug,
       p.offer_type, p.code, p.category, p.customer_type, p.platform,
       p.min_order_minor, p.min_order_currency, p.include_products,
       p.is_personal, p.is_one_time, p.terms_updated_at,
       m.archived_at AS merchant_archived_at,
       (m.id IS NOT NULL AND m.archived_at IS NULL AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND (
                 f.scope = 'global'
                 OR (f.scope = 'merchant' AND f.scope_id = m.id)
                 OR (f.scope = 'promo_code' AND f.scope_id = p.id)
             )
       ))::boolean AS verification_enabled
FROM promo_codes AS p
LEFT JOIN merchants AS m ON m.id = p.merchant_id
WHERE p.id = sqlc.arg(id)
FOR UPDATE OF p;

-- name: FindCachedDecisiveCheck :one
SELECT id, promo_code_id, method, status, result, created_at, started_at, finished_at,
       guest_session_id, farm_job_id, idempotency_key, merchant_slug,
       requested_platform, requested_customer_type, region, priority, expires_at, updated_at
FROM promo_checks
WHERE promo_code_id = sqlc.arg(promo_code_id)
  AND method IN ('cart_test', 'api')
  AND status IN ('applied', 'rejected')
  AND requested_platform = sqlc.arg(requested_platform)::text
  AND requested_customer_type = sqlc.arg(requested_customer_type)::text
  AND started_at >= sqlc.arg(terms_updated_at)::timestamptz
  AND finished_at >= sqlc.arg(min_finished_at)::timestamptz
  AND (expires_at IS NULL OR expires_at > sqlc.arg(now)::timestamptz)
ORDER BY finished_at DESC, id ASC
LIMIT 1;

-- name: FindActiveCheckForCoalesce :one
SELECT id, promo_code_id, method, status, result, created_at, started_at, finished_at,
       guest_session_id, farm_job_id, idempotency_key, merchant_slug,
       requested_platform, requested_customer_type, region, priority, expires_at, updated_at
FROM promo_checks
WHERE promo_code_id = sqlc.arg(promo_code_id)
  AND method IN ('cart_test', 'api')
  AND status IN ('queued', 'running')
  AND requested_platform = sqlc.arg(requested_platform)::text
  AND requested_customer_type = sqlc.arg(requested_customer_type)::text
ORDER BY created_at DESC, id ASC
LIMIT 1;

-- name: InsertQueuedFarmCheck :one
INSERT INTO promo_checks (
    id,
    promo_code_id,
    method,
    status,
    idempotency_key,
    merchant_slug,
    requested_platform,
    requested_customer_type,
    region,
    priority,
    created_at,
    updated_at
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(promo_code_id),
    'cart_test',
    'queued',
    sqlc.arg(idempotency_key)::text,
    sqlc.arg(merchant_slug)::text,
    sqlc.arg(requested_platform)::text,
    sqlc.arg(requested_customer_type)::text,
    sqlc.arg(region)::text,
    sqlc.arg(priority)::text,
    sqlc.arg(now)::timestamptz,
    sqlc.arg(now)::timestamptz
)
RETURNING id, promo_code_id, method, status, result, created_at, started_at, finished_at,
          guest_session_id, farm_job_id, idempotency_key, merchant_slug,
          requested_platform, requested_customer_type, region, priority, expires_at, updated_at;

-- name: AttachFarmJobID :one
UPDATE promo_checks
SET farm_job_id = sqlc.arg(farm_job_id)::text,
    updated_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)
RETURNING id, promo_code_id, method, status, result, created_at, started_at, finished_at,
          guest_session_id, farm_job_id, idempotency_key, merchant_slug,
          requested_platform, requested_customer_type, region, priority, expires_at, updated_at;

-- name: DrainQueuedCheckInconclusive :one
UPDATE promo_checks
SET status = 'inconclusive',
    result = sqlc.arg(result)::jsonb,
    finished_at = sqlc.arg(now)::timestamptz,
    updated_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)
  AND status = 'queued'
RETURNING id, promo_code_id, method, status, result, created_at, started_at, finished_at,
          guest_session_id, farm_job_id, idempotency_key, merchant_slug,
          requested_platform, requested_customer_type, region, priority, expires_at, updated_at;

-- name: GetPromoCheckByID :one
SELECT id, promo_code_id, method, status, result, created_at, started_at, finished_at,
       guest_session_id, farm_job_id, idempotency_key, merchant_slug,
       requested_platform, requested_customer_type, region, priority, expires_at, updated_at
FROM promo_checks
WHERE id = sqlc.arg(id);

-- name: LockPromoCheckForUpdate :one
SELECT id, promo_code_id, method, status, result, created_at, started_at, finished_at,
       guest_session_id, farm_job_id, idempotency_key, merchant_slug,
       requested_platform, requested_customer_type, region, priority, expires_at, updated_at
FROM promo_checks
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: TouchPromoCheckUpdatedAt :exec
UPDATE promo_checks
SET updated_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)
  AND status IN ('queued', 'running');

-- name: MarkPromoCheckRunning :one
UPDATE promo_checks
SET status = 'running',
    started_at = sqlc.arg(started_at)::timestamptz,
    updated_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)
  AND status = 'queued'
RETURNING id, promo_code_id, method, status, result, created_at, started_at, finished_at,
          guest_session_id, farm_job_id, idempotency_key, merchant_slug,
          requested_platform, requested_customer_type, region, priority, expires_at, updated_at;

-- name: UpdatePromoCheckTerminal :one
UPDATE promo_checks
SET status = sqlc.arg(status)::text,
    result = sqlc.arg(result)::jsonb,
    started_at = COALESCE(sqlc.narg(started_at)::timestamptz, started_at),
    finished_at = sqlc.arg(finished_at)::timestamptz,
    expires_at = sqlc.narg(expires_at)::timestamptz,
    updated_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)
  AND status IN ('queued', 'running')
RETURNING id, promo_code_id, method, status, result, created_at, started_at, finished_at,
          guest_session_id, farm_job_id, idempotency_key, merchant_slug,
          requested_platform, requested_customer_type, region, priority, expires_at, updated_at;

-- name: UpdateOfferAfterDecisiveCartTest :exec
UPDATE promo_codes
SET verification_score = sqlc.arg(verification_score)::integer,
    success_7d = sqlc.arg(success_7d)::integer,
    fail_7d = sqlc.arg(fail_7d)::integer,
    fail_reasons = sqlc.arg(fail_reasons)::jsonb,
    verification_method = CASE
        WHEN verification_method IS NULL
             OR verification_method = 'crowd'
             OR last_checked_at IS NULL
             OR sqlc.arg(checked_at)::timestamptz >= last_checked_at
            THEN 'cart_test'
        ELSE verification_method
    END,
    last_checked_at = CASE
        WHEN verification_method IS NULL
             OR verification_method = 'crowd'
             OR last_checked_at IS NULL
             OR sqlc.arg(checked_at)::timestamptz >= last_checked_at
            THEN sqlc.arg(checked_at)::timestamptz
        ELSE last_checked_at
    END
WHERE id = sqlc.arg(id);

-- name: ListActiveFarmChecks :many
SELECT id, promo_code_id, method, status, result, created_at, started_at, finished_at,
       guest_session_id, farm_job_id, idempotency_key, merchant_slug,
       requested_platform, requested_customer_type, region, priority, expires_at, updated_at
FROM promo_checks
WHERE status IN ('queued', 'running')
  AND farm_job_id IS NOT NULL
ORDER BY updated_at ASC, id ASC
LIMIT sqlc.arg(page_size)::bigint;
