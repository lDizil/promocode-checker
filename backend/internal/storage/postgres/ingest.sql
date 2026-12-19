-- name: ListMerchantsForIngest :many
SELECT m.id, m.name, m.site_url, m.category
FROM merchants AS m
ORDER BY m.name ASC, m.id ASC;

-- name: AcquireIngestAdvisoryLock :exec
SELECT pg_advisory_xact_lock(hashtext(sqlc.arg(lock_key)::text));

-- name: GetIngestSource :one
SELECT id, adapter_kind, source_key, last_change_hash, last_cursor, last_status,
       last_seen_at, terms_updated_at
FROM ingest_sources
WHERE adapter_kind = sqlc.arg(adapter_kind)
  AND source_key = sqlc.arg(source_key);

-- name: LockIngestSourceForUpdate :one
SELECT id, last_change_hash, terms_updated_at
FROM ingest_sources
WHERE adapter_kind = sqlc.arg(adapter_kind)
  AND source_key = sqlc.arg(source_key)
FOR UPDATE;

-- name: InsertIngestSource :one
INSERT INTO ingest_sources (
    adapter_kind, source_key, source_name, source_url, merchant_id,
    last_change_hash, last_cursor, raw_excerpt, last_status, last_error,
    last_seen_at, terms_updated_at
) VALUES (
    sqlc.arg(adapter_kind), sqlc.arg(source_key), sqlc.arg(source_name), sqlc.arg(source_url),
    sqlc.narg(merchant_id), sqlc.narg(last_change_hash), sqlc.narg(last_cursor),
    sqlc.narg(raw_excerpt), sqlc.arg(last_status), sqlc.narg(last_error),
    sqlc.arg(last_seen_at), sqlc.narg(terms_updated_at)
)
RETURNING id;

-- name: UpdateIngestSource :exec
UPDATE ingest_sources
SET source_name = sqlc.arg(source_name),
    source_url = sqlc.arg(source_url),
    merchant_id = COALESCE(sqlc.narg(merchant_id), merchant_id),
    last_change_hash = COALESCE(sqlc.narg(last_change_hash), last_change_hash),
    last_cursor = COALESCE(sqlc.narg(last_cursor), last_cursor),
    raw_excerpt = COALESCE(sqlc.narg(raw_excerpt), raw_excerpt),
    last_status = sqlc.arg(last_status),
    last_error = sqlc.narg(last_error),
    last_seen_at = sqlc.arg(last_seen_at),
    terms_updated_at = COALESCE(sqlc.narg(terms_updated_at), terms_updated_at),
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(id);

-- name: InsertIngestSourceChange :exec
INSERT INTO ingest_source_changes (
    ingest_source_id, event_type, occurred_at, previous_hash, new_hash, excerpt, details
) VALUES (
    sqlc.arg(ingest_source_id), sqlc.arg(event_type), sqlc.arg(occurred_at),
    sqlc.narg(previous_hash), sqlc.narg(new_hash), sqlc.narg(excerpt), sqlc.narg(details)
);

-- name: GetMerchantNameForIngest :one
SELECT name
FROM merchants
WHERE id = sqlc.arg(id);

-- name: LockIngestOfferForUpdate :one
SELECT id, benefit_kind, COALESCE(benefit_value::text, '')::text AS benefit_value,
       currency, valid_until, customer_type, platform,
       min_order_minor, min_order_currency, lifecycle, ended_at, change_hash
FROM promo_codes
WHERE source_adapter = sqlc.arg(source_adapter)
  AND source_key = sqlc.arg(source_key)
  AND external_id = sqlc.arg(external_id)
FOR UPDATE;

-- name: LockIngestSubmissionForUpdate :one
SELECT id, status, change_hash, merchant_id
FROM promo_submissions
WHERE source_adapter = sqlc.arg(source_adapter)
  AND source_key = sqlc.arg(source_key)
  AND external_id = sqlc.arg(external_id)
FOR UPDATE;

-- name: InsertIngestSubmission :one
INSERT INTO promo_submissions (
    merchant_id,
    submitted_merchant_name,
    code,
    benefit_note,
    first_order_only,
    min_order_minor,
    app_only,
    expires_at,
    source_kind,
    source_url,
    self_checked,
    not_personal,
    is_personal_suspected,
    personal_flag_reason,
    source_adapter,
    source_key,
    external_id,
    ingest_source_kind,
    ingest_source_name,
    change_hash,
    raw_excerpt,
    source_seen_at
) VALUES (
    sqlc.narg(merchant_id),
    sqlc.arg(submitted_merchant_name),
    sqlc.arg(code),
    sqlc.arg(benefit_note),
    sqlc.arg(first_order_only),
    sqlc.narg(min_order_minor),
    sqlc.arg(app_only),
    sqlc.narg(expires_at),
    sqlc.arg(source_kind),
    sqlc.narg(source_url),
    false,
    true,
    sqlc.arg(is_personal_suspected),
    sqlc.narg(personal_flag_reason),
    sqlc.arg(source_adapter),
    sqlc.arg(source_key),
    sqlc.arg(external_id),
    sqlc.arg(ingest_source_kind),
    sqlc.narg(ingest_source_name),
    sqlc.arg(change_hash),
    sqlc.narg(raw_excerpt),
    sqlc.arg(source_seen_at)
)
RETURNING id;

-- name: TouchIngestSubmissionSeen :exec
UPDATE promo_submissions
SET merchant_id = COALESCE(merchant_id, sqlc.narg(merchant_id)),
    source_url = COALESCE(sqlc.narg(source_url), source_url),
    ingest_source_name = COALESCE(sqlc.narg(ingest_source_name), ingest_source_name),
    source_seen_at = sqlc.arg(source_seen_at)
WHERE id = sqlc.arg(id)
  AND status = 'pending';

-- name: UpdatePendingIngestSubmission :exec
UPDATE promo_submissions
SET merchant_id = COALESCE(merchant_id, sqlc.narg(merchant_id)),
    benefit_note = sqlc.arg(benefit_note),
    first_order_only = sqlc.arg(first_order_only),
    min_order_minor = sqlc.narg(min_order_minor),
    app_only = sqlc.arg(app_only),
    expires_at = sqlc.narg(expires_at),
    source_url = COALESCE(sqlc.narg(source_url), source_url),
    is_personal_suspected = sqlc.arg(is_personal_suspected),
    personal_flag_reason = sqlc.narg(personal_flag_reason),
    ingest_source_kind = sqlc.arg(ingest_source_kind),
    ingest_source_name = COALESCE(sqlc.narg(ingest_source_name), ingest_source_name),
    change_hash = sqlc.arg(change_hash),
    raw_excerpt = sqlc.narg(raw_excerpt),
    source_seen_at = sqlc.arg(source_seen_at)
WHERE id = sqlc.arg(id)
  AND status = 'pending';

-- name: TouchIngestOfferSeen :exec
UPDATE promo_codes
SET source_seen_at = sqlc.arg(source_seen_at),
    source_name = COALESCE(sqlc.narg(source_name), source_name),
    source_url = COALESCE(sqlc.narg(source_url), source_url)
WHERE id = sqlc.arg(id);

-- name: ReactivateIngestOffer :exec
UPDATE promo_codes
SET lifecycle = 'active',
    ended_at = NULL,
    changed_note = NULL,
    source_seen_at = sqlc.arg(source_seen_at),
    source_name = COALESCE(sqlc.narg(source_name), source_name),
    source_url = COALESCE(sqlc.narg(source_url), source_url)
WHERE id = sqlc.arg(id);

-- name: UpdateIngestOfferTerms :one
UPDATE promo_codes
SET merchant_id = COALESCE(merchant_id, sqlc.narg(merchant_id)),
    title = COALESCE(sqlc.narg(title), title),
    description_short = COALESCE(sqlc.narg(description_short), description_short),
    category = COALESCE(category, sqlc.narg(category)),
    benefit_kind = sqlc.narg(benefit_kind),
    benefit_value = sqlc.narg(benefit_value)::numeric,
    currency = sqlc.narg(currency),
    valid_until = sqlc.narg(valid_until),
    customer_type = sqlc.arg(customer_type),
    platform = sqlc.arg(platform),
    min_order_minor = sqlc.narg(min_order_minor),
    min_order_currency = sqlc.narg(min_order_currency),
    target_url = COALESCE(sqlc.narg(target_url), target_url),
    source_name = COALESCE(sqlc.narg(source_name), source_name),
    source_url = COALESCE(sqlc.narg(source_url), source_url),
    source_seen_at = sqlc.arg(source_seen_at),
    raw_excerpt = sqlc.narg(raw_excerpt),
    change_hash = sqlc.arg(change_hash),
    lifecycle = sqlc.arg(lifecycle),
    ended_at = sqlc.narg(ended_at),
    changed_note = sqlc.narg(changed_note),
    publication_status = CASE
        WHEN publication_status = 'published' AND sqlc.narg(benefit_kind)::text IS NULL THEN 'pending'
        ELSE publication_status
    END,
    terms_updated_at = GREATEST(clock_timestamp(), terms_updated_at + interval '1 microsecond')
WHERE id = sqlc.arg(id)
RETURNING terms_updated_at;

-- name: EndMissingIngestOffers :many
UPDATE promo_codes
SET lifecycle = 'ended',
    ended_at = COALESCE(ended_at, sqlc.arg(seen_at)::timestamptz),
    source_seen_at = sqlc.arg(seen_at)::timestamptz
WHERE source_adapter = sqlc.arg(source_adapter)
  AND source_key = sqlc.arg(source_key)
  AND lifecycle IN ('active', 'changed')
  AND NOT (external_id = ANY(sqlc.arg(keep_external_ids)::text[]))
RETURNING id, change_hash;
