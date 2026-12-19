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
    guest_session_id,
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
    sqlc.narg(guest_session_id),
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

-- name: DrainAbandonedUnattachedChecks :execrows
UPDATE promo_checks
SET status = 'inconclusive',
    result = jsonb_build_object(
        'context', jsonb_build_object(
            'customer_type', COALESCE(requested_customer_type, 'all'),
            'platform', COALESCE(requested_platform, 'web'),
            'region', COALESCE(region, 'RU-MOW')
        ),
        'inconclusive_reason', 'internal_error',
        'reason_code', 'farm_submit_abandoned'
    ),
    finished_at = sqlc.arg(now)::timestamptz,
    updated_at = sqlc.arg(now)::timestamptz
WHERE status = 'queued'
  AND farm_job_id IS NULL
  AND created_at < sqlc.arg(abandoned_before)::timestamptz;

-- name: ListPublicMerchantsBySlugs :many
SELECT pm.id,
       pm.name,
       COALESCE(m.slug, '')::text AS slug,
       pm.site_url,
       m.logo_url,
       pm.verification_enabled
FROM public_merchants AS pm
JOIN merchants AS m ON m.id = pm.id
WHERE m.slug IS NOT NULL
  AND m.slug = ANY(sqlc.arg(slugs)::text[])
ORDER BY m.featured DESC, pm.name ASC, pm.id ASC;

-- name: GetPublicCheckMerchantByID :one
SELECT pm.id,
       pm.name,
       m.slug,
       pm.site_url,
       m.logo_url,
       pm.verification_enabled
FROM public_merchants AS pm
JOIN merchants AS m ON m.id = pm.id
WHERE pm.id = sqlc.arg(id);

-- name: AcquirePublicCheckOfferLock :exec
SELECT pg_advisory_xact_lock(
    82701,
    hashtext(sqlc.arg(merchant_id)::text || ':' || upper(btrim(sqlc.arg(code)::text)))
);

-- name: AcquirePublicCheckGuestLock :exec
SELECT pg_advisory_xact_lock(
    82702,
    hashtext(sqlc.arg(guest_session_id)::text)
);

-- name: AcquireGlobalActiveChecksLock :exec
SELECT pg_advisory_xact_lock(82703, 1);

-- name: HasPersonalOrOneTimeCodeForMerchant :one
SELECT EXISTS (
    SELECT 1
    FROM promo_codes
    WHERE merchant_id = sqlc.arg(merchant_id)
      AND code IS NOT NULL
      AND upper(btrim(code)) = upper(btrim(sqlc.arg(code)::text))
      AND (is_personal OR is_one_time)
)::boolean AS has_personal;

-- name: FindExistingCheckOfferForMerchantCode :one
SELECT p.id,
       p.publication_status,
       (p.publication_status = 'published' AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'visible' AND NOT f.enabled
             AND f.scope = 'promo_code' AND f.scope_id = p.id
       ))::boolean AS is_in_catalog
FROM promo_codes AS p
WHERE p.merchant_id = sqlc.arg(merchant_id)
  AND p.offer_type = 'promo_code'
  AND p.code IS NOT NULL
  AND upper(btrim(p.code)) = upper(btrim(sqlc.arg(code)::text))
  AND p.publication_status IN ('published', 'check_only')
  AND NOT p.is_personal
  AND NOT p.is_one_time
ORDER BY
    CASE
        WHEN p.publication_status = 'published' AND p.lifecycle IN ('active', 'changed') THEN 0
        WHEN p.publication_status = 'published' THEN 1
        ELSE 2
    END ASC,
    p.verification_score DESC NULLS LAST,
    p.id ASC
LIMIT 1;

-- name: InsertCheckOnlyOffer :one
INSERT INTO promo_codes (
    merchant_id,
    offer_type,
    code,
    customer_type,
    platform,
    is_personal,
    is_one_time,
    lifecycle,
    publication_status,
    submitted_by_guest_session_id
)
VALUES (
    sqlc.arg(merchant_id),
    'promo_code',
    sqlc.arg(code)::text,
    sqlc.arg(customer_type)::text,
    sqlc.arg(platform)::text,
    false,
    false,
    'active',
    'check_only',
    sqlc.narg(submitted_by_guest_session_id)
)
RETURNING id, terms_updated_at;

-- name: CountActiveChecksByGuest :one
SELECT count(*)::bigint AS total
FROM promo_checks
WHERE guest_session_id = sqlc.arg(guest_session_id)
  AND status IN ('queued', 'running');

-- name: GetGuestCheckDailyUsage :one
SELECT count(*)::bigint AS total,
       COALESCE(min(created_at), clock_timestamp())::timestamptz AS oldest_created_at
FROM promo_checks
WHERE guest_session_id = sqlc.arg(guest_session_id)
  AND created_at >= sqlc.arg(cutoff)::timestamptz;

-- name: CountActiveChecksGlobal :one
SELECT count(*)::bigint AS total
FROM promo_checks
WHERE status IN ('queued', 'running');

-- name: GetPublicCheckByID :one
SELECT pc.id,
       pc.promo_code_id,
       m.id AS merchant_id,
       m.name AS merchant_name,
       COALESCE(p.code, '')::text AS code,
       (p.publication_status = 'published')::boolean AS is_in_catalog,
       pc.method,
       pc.status,
       pc.result,
       pc.merchant_slug,
       pc.requested_platform,
       pc.requested_customer_type,
       pc.region,
       pc.created_at,
       pc.started_at,
       pc.finished_at
FROM promo_checks AS pc
JOIN promo_codes AS p ON p.id = pc.promo_code_id
JOIN public_merchants AS m ON m.id = p.merchant_id
WHERE pc.id = sqlc.arg(id)
  AND pc.method IN ('cart_test', 'api')
  AND p.publication_status IN ('published', 'check_only')
  AND p.offer_type = 'promo_code'
  AND p.code IS NOT NULL
  AND NOT p.is_personal
  AND NOT p.is_one_time
  AND (
      p.publication_status = 'check_only'
      OR NOT EXISTS (
          SELECT 1
          FROM feature_flags AS f
          WHERE f.flag = 'visible' AND NOT f.enabled
            AND f.scope = 'promo_code' AND f.scope_id = p.id
      )
  );

-- name: ListOffersDueForRecheck :many
SELECT p.id,
       COALESCE(m.slug, '')::text AS merchant_slug,
       p.platform,
       p.customer_type
FROM promo_codes AS p
JOIN public_merchants AS pm ON pm.id = p.merchant_id
JOIN merchants AS m ON m.id = pm.id
WHERE p.publication_status = 'published'
  AND p.offer_type = 'promo_code'
  AND p.code IS NOT NULL
  AND p.lifecycle IN ('active', 'changed')
  AND NOT p.is_personal
  AND NOT p.is_one_time
  AND (p.valid_from IS NULL OR p.valid_from <= sqlc.arg(now)::timestamptz)
  AND (p.valid_until IS NULL OR p.valid_until >= sqlc.arg(now)::timestamptz)
  AND pm.verification_enabled
  AND m.slug IS NOT NULL
  AND (
      (m.slug = ANY(sqlc.arg(web_slugs)::text[]) AND p.platform IN ('unknown', 'both', 'web'))
      OR (m.slug = ANY(sqlc.arg(app_slugs)::text[]) AND p.platform IN ('unknown', 'both', 'app'))
  )
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  )
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'auto_check' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  )
  AND (
      p.last_checked_at IS NULL
      OR p.last_checked_at < sqlc.arg(stale_before)::timestamptz
      OR p.last_checked_at < p.terms_updated_at
      OR (
          p.verification_method = 'crowd'
          AND NOT EXISTS (
              SELECT 1
              FROM promo_checks AS pc
              WHERE pc.promo_code_id = p.id
                AND pc.method IN ('cart_test', 'api')
                AND pc.status IN ('applied', 'rejected')
                AND pc.started_at >= p.terms_updated_at
                AND pc.finished_at >= sqlc.arg(stale_before)::timestamptz
          )
      )
  )
  AND NOT EXISTS (
      SELECT 1
      FROM promo_checks AS pc
      WHERE pc.promo_code_id = p.id
        AND pc.status IN ('queued', 'running')
  )
ORDER BY p.last_checked_at ASC NULLS FIRST,
         p.verification_score DESC NULLS LAST,
         p.id ASC
LIMIT sqlc.arg(page_size)::bigint;
