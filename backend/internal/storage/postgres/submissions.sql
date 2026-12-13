-- name: FindDuplicateOfferByMerchantID :one
SELECT id, merchant_id, code, verification_score, effective_last_checked_at
FROM public_offers
WHERE merchant_id = sqlc.arg(merchant_id)
  AND code IS NOT NULL
  AND upper(btrim(code)) = upper(btrim(sqlc.arg(code)::text))
  AND effective_lifecycle IN ('active', 'changed')
ORDER BY verification_score DESC NULLS LAST, effective_last_checked_at DESC NULLS LAST, id ASC
LIMIT 1;

-- name: FindDuplicateOfferByMerchantName :one
SELECT id, merchant_id, code, verification_score, effective_last_checked_at
FROM public_offers
WHERE normalize_search_text(merchant_name) = normalize_search_text(sqlc.arg(merchant_name)::text)
  AND code IS NOT NULL
  AND upper(btrim(code)) = upper(btrim(sqlc.arg(code)::text))
  AND effective_lifecycle IN ('active', 'changed')
ORDER BY verification_score DESC NULLS LAST, effective_last_checked_at DESC NULLS LAST, id ASC
LIMIT 1;

-- name: GetMerchantStateForSubmission :one
SELECT m.id,
       m.archived_at,
       (m.archived_at IS NULL AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'visible' AND NOT f.enabled
             AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
       ))::boolean AS publicly_visible
FROM merchants AS m
WHERE m.id = sqlc.arg(id);

-- name: AcquirePendingSubmissionLock :exec
SELECT pg_advisory_xact_lock(hashtext('promo_submissions_pending_cap'));

-- name: CountPendingSubmissions :one
SELECT count(*)::bigint AS total
FROM promo_submissions
WHERE status = 'pending';

-- name: GetGuestSubmissionDailyUsage :one
SELECT count(*)::bigint AS total,
       COALESCE(min(created_at), clock_timestamp())::timestamptz AS oldest_created_at
FROM promo_submissions
WHERE guest_session_id = sqlc.arg(guest_session_id)
  AND created_at >= sqlc.arg(cutoff)::timestamptz;

-- name: InsertPromoSubmission :one
INSERT INTO promo_submissions (
    guest_session_id,
    merchant_id,
    submitted_merchant_name,
    code,
    benefit_note,
    first_order_only,
    min_order_minor,
    categories_note,
    app_only,
    expires_at,
    source_kind,
    source_url,
    self_checked,
    not_personal,
    is_personal_suspected,
    personal_flag_reason
)
VALUES (
    sqlc.arg(guest_session_id),
    sqlc.narg(merchant_id),
    sqlc.arg(submitted_merchant_name),
    sqlc.arg(code),
    sqlc.arg(benefit_note),
    sqlc.arg(first_order_only),
    sqlc.narg(min_order_minor),
    sqlc.narg(categories_note),
    sqlc.arg(app_only),
    sqlc.narg(expires_at),
    sqlc.arg(source_kind),
    sqlc.narg(source_url),
    sqlc.arg(self_checked),
    sqlc.arg(not_personal),
    sqlc.arg(is_personal_suspected),
    sqlc.narg(personal_flag_reason)
)
RETURNING id;

-- name: GetAdminSubmission :one
SELECT ps.id, ps.merchant_id, ps.submitted_merchant_name,
       COALESCE(m.name, '')::text AS merchant_name,
       ps.code, ps.benefit_note, ps.first_order_only, ps.min_order_minor,
       ps.categories_note, ps.app_only, ps.expires_at,
       ps.source_kind, ps.source_url, ps.self_checked, ps.not_personal,
       ps.is_personal_suspected, ps.personal_flag_reason,
       ps.status, ps.rejection_reason, ps.promo_code_id,
       ps.moderated_at, ps.created_at
FROM promo_submissions AS ps
LEFT JOIN merchants AS m ON m.id = ps.merchant_id
WHERE ps.id = sqlc.arg(id);

-- name: CountAdminSubmissions :one
SELECT count(*)::bigint AS total
FROM promo_submissions AS ps
LEFT JOIN merchants AS m ON m.id = ps.merchant_id
WHERE (sqlc.arg(status)::text = '' OR ps.status = sqlc.arg(status)::text)
  AND (sqlc.narg(merchant_id)::uuid IS NULL OR ps.merchant_id = sqlc.narg(merchant_id)::uuid)
  AND (sqlc.narg(personal_suspected)::boolean IS NULL OR ps.is_personal_suspected = sqlc.narg(personal_suspected)::boolean)
  AND (
      sqlc.arg(search)::text = ''
      OR strpos(normalize_search_text(ps.submitted_merchant_name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(m.name, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(ps.code), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(ps.benefit_note), normalize_search_text(sqlc.arg(search)::text)) > 0
  );

-- name: ListAdminSubmissions :many
SELECT ps.id, ps.merchant_id, ps.submitted_merchant_name,
       COALESCE(m.name, '')::text AS merchant_name,
       ps.code, ps.benefit_note, ps.first_order_only, ps.min_order_minor,
       ps.categories_note, ps.app_only, ps.expires_at,
       ps.source_kind, ps.source_url, ps.self_checked, ps.not_personal,
       ps.is_personal_suspected, ps.personal_flag_reason,
       ps.status, ps.rejection_reason, ps.promo_code_id,
       ps.moderated_at, ps.created_at
FROM promo_submissions AS ps
LEFT JOIN merchants AS m ON m.id = ps.merchant_id
WHERE (sqlc.arg(status)::text = '' OR ps.status = sqlc.arg(status)::text)
  AND (sqlc.narg(merchant_id)::uuid IS NULL OR ps.merchant_id = sqlc.narg(merchant_id)::uuid)
  AND (sqlc.narg(personal_suspected)::boolean IS NULL OR ps.is_personal_suspected = sqlc.narg(personal_suspected)::boolean)
  AND (
      sqlc.arg(search)::text = ''
      OR strpos(normalize_search_text(ps.submitted_merchant_name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(m.name, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(ps.code), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(ps.benefit_note), normalize_search_text(sqlc.arg(search)::text)) > 0
  )
ORDER BY (ps.status <> 'pending') ASC,
         CASE WHEN ps.status = 'pending' THEN ps.created_at END ASC,
         ps.created_at DESC,
         ps.id ASC
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: LockSubmissionForUpdate :one
SELECT id, guest_session_id, merchant_id, submitted_merchant_name, code,
       benefit_note, first_order_only, min_order_minor, categories_note,
       app_only, expires_at, source_kind, source_url, self_checked,
       status, created_at
FROM promo_submissions
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: MarkSubmissionPublished :execrows
UPDATE promo_submissions
SET status = 'published',
    merchant_id = sqlc.arg(merchant_id),
    promo_code_id = sqlc.arg(promo_code_id),
    moderated_by_user_id = sqlc.narg(moderated_by_user_id),
    moderated_by_subject = sqlc.narg(moderated_by_subject),
    moderated_at = clock_timestamp()
WHERE id = sqlc.arg(id)
  AND status = 'pending';

-- name: MarkSubmissionRejected :execrows
UPDATE promo_submissions
SET status = 'rejected',
    rejection_reason = sqlc.arg(rejection_reason),
    moderated_by_user_id = sqlc.narg(moderated_by_user_id),
    moderated_by_subject = sqlc.narg(moderated_by_subject),
    moderated_at = clock_timestamp()
WHERE id = sqlc.arg(id)
  AND status = 'pending';

-- name: InsertMerchant :one
INSERT INTO merchants (
    name,
    site_url,
    description,
    category,
    logo_url,
    featured,
    how_to_apply,
    faq
)
VALUES (
    sqlc.arg(name),
    sqlc.arg(site_url),
    sqlc.narg(description),
    sqlc.narg(category),
    sqlc.narg(logo_url),
    sqlc.arg(featured),
    sqlc.narg(how_to_apply)::text[],
    sqlc.narg(faq)::jsonb
)
RETURNING id;

-- name: InsertOffer :one
INSERT INTO promo_codes (
    merchant_id,
    submitted_merchant_name,
    offer_type,
    title,
    description_short,
    mechanic_text,
    code,
    category,
    benefit_kind,
    benefit_value,
    currency,
    benefit_duration_days,
    benefit_label,
    valid_from,
    valid_until,
    customer_type,
    platform,
    min_order_minor,
    min_order_currency,
    include_products,
    exclude_products,
    stackable_with,
    region_allow,
    region_deny,
    requirements,
    audience,
    available_in_rf,
    availability_reason,
    clock_start,
    after_end,
    gotchas,
    eligibility,
    how_to_get,
    target_url,
    source_kind,
    source_name,
    source_url,
    source_seen_at,
    ad_advertiser,
    ad_inn,
    ad_erid,
    is_personal,
    is_one_time,
    lifecycle,
    publication_status,
    submitted_by_guest_session_id
)
VALUES (
    sqlc.arg(merchant_id),
    sqlc.narg(submitted_merchant_name),
    sqlc.arg(offer_type),
    sqlc.narg(title),
    sqlc.narg(description_short),
    sqlc.narg(mechanic_text),
    sqlc.narg(code),
    sqlc.arg(category),
    sqlc.arg(benefit_kind),
    sqlc.narg(benefit_value),
    sqlc.narg(currency),
    sqlc.narg(benefit_duration_days),
    sqlc.narg(benefit_label),
    sqlc.narg(valid_from),
    sqlc.narg(valid_until),
    sqlc.arg(customer_type),
    sqlc.arg(platform),
    sqlc.narg(min_order_minor),
    sqlc.narg(min_order_currency),
    sqlc.narg(include_products)::text[],
    sqlc.narg(exclude_products)::text[],
    sqlc.narg(stackable_with)::text[],
    sqlc.narg(region_allow)::text[],
    sqlc.narg(region_deny)::text[],
    sqlc.narg(requirements)::text[],
    sqlc.narg(audience)::text[],
    sqlc.narg(available_in_rf),
    sqlc.narg(availability_reason),
    sqlc.narg(clock_start),
    sqlc.narg(after_end),
    sqlc.narg(gotchas)::text[],
    sqlc.narg(eligibility)::jsonb,
    COALESCE(sqlc.narg(how_to_get)::jsonb, '[]'::jsonb),
    sqlc.narg(target_url),
    sqlc.narg(source_kind),
    sqlc.narg(source_name),
    sqlc.narg(source_url),
    sqlc.narg(source_seen_at),
    sqlc.narg(ad_advertiser),
    sqlc.narg(ad_inn),
    sqlc.narg(ad_erid),
    sqlc.arg(is_personal),
    sqlc.arg(is_one_time),
    sqlc.arg(lifecycle),
    sqlc.arg(publication_status),
    sqlc.narg(submitted_by_guest_session_id)
)
RETURNING id;

-- name: GetOfferForAdmin :one
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT p.id, merch.id AS merchant_id, merch.name AS merchant_name, merch.site_url AS merchant_site_url,
       merch.logo_url AS merchant_logo_url,
       p.offer_type, p.title, p.description_short, p.mechanic_text, p.code, p.category::text AS category,
       COALESCE(p.benefit_kind, '')::text AS benefit_kind, COALESCE(p.benefit_value::text, '')::text AS benefit_value, p.currency,
       p.benefit_duration_days, p.benefit_label,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency,
       p.include_products, p.exclude_products, p.stackable_with, p.region_allow, p.region_deny,
       p.requirements, p.audience,
       p.available_in_rf, p.availability_reason,
       p.valid_from,
       p.valid_until,
       p.ended_at,
       p.clock_start, p.after_end, p.gotchas,
       p.eligibility, p.how_to_get,
       p.source_kind, p.source_name, p.source_url,
       p.source_seen_at,
       p.target_url,
       p.ad_advertiser, p.ad_inn, p.ad_erid,
       p.verification_score, p.success_7d, p.fail_7d, p.fail_reasons,
       p.last_checked_at,
       COALESCE(p.verification_method, '')::text AS verification_method,
       c.finished_at AS check_finished_at,
       COALESCE(c.method, '')::text AS check_method,
       COALESCE(c.status, '')::text AS check_status,
       COALESCE(c.customer_type, '')::text AS check_customer_type,
       COALESCE(c.platform, '')::text AS check_platform,
       (merch.archived_at IS NULL AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND (f.scope = 'global'
                  OR (f.scope = 'merchant' AND f.scope_id = merch.id)
                  OR (f.scope = 'promo_code' AND f.scope_id = p.id))
       ))::boolean AS verification_enabled,
       (CASE
           WHEN p.lifecycle = 'ended' THEN 'ended'
           WHEN p.lifecycle = 'expired' OR (p.valid_until IS NOT NULL AND p.valid_until < read_clock.as_of) THEN 'expired'
           ELSE p.lifecycle
       END)::text AS effective_lifecycle,
       p.changed_note
FROM promo_codes AS p
JOIN merchants AS merch ON merch.id = p.merchant_id
CROSS JOIN read_clock
LEFT JOIN LATERAL (
    SELECT pc.method, pc.status, pc.finished_at,
           CASE WHEN (pc.result #>> '{context,customer_type}') IN ('unknown', 'all', 'new', 'existing')
                THEN pc.result #>> '{context,customer_type}' END AS customer_type,
           CASE WHEN (pc.result #>> '{context,platform}') IN ('unknown', 'both', 'web', 'app')
                THEN pc.result #>> '{context,platform}' END AS platform
    FROM promo_checks AS pc
    WHERE pc.promo_code_id = p.id
      AND pc.method = 'manual'
      AND pc.started_at >= p.terms_updated_at
      AND pc.finished_at <= read_clock.as_of
      AND pc.status IN ('applied', 'rejected')
    ORDER BY pc.finished_at DESC, pc.id
    LIMIT 1
) AS c ON true
WHERE p.id = sqlc.arg(id);

-- name: LockAnyOfferForUpdate :one
SELECT id, merchant_id, terms_updated_at, last_checked_at
FROM promo_codes
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: InsertManualPromoCheck :one
INSERT INTO promo_checks (
    promo_code_id,
    method,
    status,
    result,
    started_at,
    finished_at
)
VALUES (
    sqlc.arg(promo_code_id),
    'manual',
    sqlc.arg(status),
    sqlc.arg(result)::jsonb,
    COALESCE(sqlc.narg(checked_at)::timestamptz, GREATEST(clock_timestamp(), sqlc.arg(terms_updated_at)::timestamptz)),
    COALESCE(sqlc.narg(checked_at)::timestamptz, GREATEST(clock_timestamp(), sqlc.arg(terms_updated_at)::timestamptz))
)
RETURNING id, promo_code_id, method, status, finished_at;

-- name: UpdateOfferLastChecked :exec
UPDATE promo_codes
SET verification_method = CASE
        WHEN last_checked_at IS NULL OR sqlc.arg(checked_at)::timestamptz >= last_checked_at THEN 'manual'
        ELSE verification_method
    END,
    last_checked_at = GREATEST(COALESCE(last_checked_at, '-infinity'::timestamptz), sqlc.arg(checked_at)::timestamptz)
WHERE id = sqlc.arg(id);
