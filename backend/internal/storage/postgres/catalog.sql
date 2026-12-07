-- name: FindMerchants :many
SELECT m.id::text AS id, m.name, m.site_url, m.description
FROM merchants AS m
WHERE (sqlc.narg(id)::text IS NULL OR m.id = sqlc.narg(id)::text::uuid)
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
  )
ORDER BY m.name, m.id
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: FindPromoCodes :many
SELECT p.id::text AS id, p.merchant_id::text AS merchant_id, p.code, COALESCE(p.category, '') AS category,
       COALESCE(p.benefit_kind, '') AS benefit_kind, COALESCE(p.benefit_value::text, '')::text AS benefit_value, p.currency,
       p.valid_from, p.valid_until, p.customer_type, p.platform,
       p.min_order_minor, p.min_order_currency, p.include_products, p.exclude_products,
       p.target_url, m.site_url, p.source_url,
       COALESCE(c.method, '') AS check_method, COALESCE(c.status, '') AS check_status,
       c.finished_at AS check_finished_at, COALESCE(c.customer_type::text, '')::text AS check_customer_type,
       COALESCE(c.platform::text, '')::text AS check_platform, COALESCE(c.reason_code::text, '')::text AS check_reason_code
FROM promo_codes AS p
JOIN merchants AS m ON m.id = p.merchant_id
LEFT JOIN LATERAL (
    SELECT pc.method, pc.status, pc.finished_at,
           CASE WHEN (pc.result #>> '{context,customer_type}') IN ('unknown', 'all', 'new', 'existing')
                THEN pc.result #>> '{context,customer_type}' END AS customer_type,
           CASE WHEN (pc.result #>> '{context,platform}') IN ('unknown', 'both', 'web', 'app')
                THEN pc.result #>> '{context,platform}' END AS platform,
           CASE WHEN (pc.status = 'inconclusive' AND (pc.result ->> 'reason_code') IN ('timeout', 'shop_unavailable'))
                  OR (pc.status = 'rejected' AND (pc.result ->> 'reason_code') IN (
                      'expired', 'min_order', 'products', 'new_customers', 'not_stackable',
                      'smaller_discount', 'region_unavailable', 'other'
                  ))
                THEN pc.result ->> 'reason_code' END AS reason_code
    FROM promo_checks AS pc
    WHERE pc.promo_code_id = p.id
      AND pc.method = 'manual'
      AND pc.started_at >= p.terms_updated_at
      AND pc.finished_at <= statement_timestamp()
      AND pc.status IN ('applied', 'rejected', 'inconclusive')
    ORDER BY pc.finished_at DESC, pc.id
    LIMIT 1
) AS c ON true
WHERE p.publication_status = 'published'
  AND (sqlc.narg(id)::text IS NULL OR p.id = sqlc.narg(id)::text::uuid)
  AND (sqlc.narg(merchant_id)::text IS NULL OR p.merchant_id = sqlc.narg(merchant_id)::text::uuid)
  AND (sqlc.arg(category)::text = '' OR p.category = sqlc.arg(category)::text)
  AND (sqlc.arg(search)::text = ''
       OR strpos(lower(p.code), lower(sqlc.arg(search)::text)) > 0
       OR strpos(lower(m.name), lower(sqlc.arg(search)::text)) > 0)
  AND (p.valid_from IS NULL OR p.valid_from <= statement_timestamp())
  AND (p.valid_until IS NULL OR p.valid_until >= statement_timestamp())
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
  )
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  )
ORDER BY m.name, p.code, p.id
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: UpdateMerchant :execrows
UPDATE merchants AS m
SET name = COALESCE(sqlc.narg(name)::text, m.name),
    site_url = COALESCE(sqlc.narg(site_url)::text, m.site_url),
    description = CASE WHEN sqlc.arg(set_description)::boolean THEN sqlc.narg(description)::text ELSE m.description END
WHERE m.id = sqlc.arg(id)::text::uuid;

-- name: UpdatePromoCode :execrows
UPDATE promo_codes AS p
SET benefit_kind = CASE WHEN sqlc.arg(set_benefit)::boolean THEN sqlc.arg(benefit_kind)::text ELSE p.benefit_kind END,
    benefit_value = CASE WHEN sqlc.arg(set_benefit)::boolean THEN sqlc.narg(benefit_value)::text::numeric ELSE p.benefit_value END,
    currency = CASE WHEN sqlc.arg(set_benefit)::boolean THEN sqlc.narg(currency)::text ELSE p.currency END,
    customer_type = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.arg(customer_type)::text ELSE p.customer_type END,
    platform = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.arg(platform)::text ELSE p.platform END,
    min_order_minor = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(min_order_minor)::bigint ELSE p.min_order_minor END,
    min_order_currency = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(min_order_currency)::text ELSE p.min_order_currency END,
    include_products = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(include_products)::text[] ELSE p.include_products END,
    exclude_products = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(exclude_products)::text[] ELSE p.exclude_products END,
    valid_from = CASE WHEN sqlc.arg(set_valid_from)::boolean THEN sqlc.narg(valid_from)::timestamptz ELSE p.valid_from END,
    valid_until = CASE WHEN sqlc.arg(set_valid_until)::boolean THEN sqlc.narg(valid_until)::timestamptz ELSE p.valid_until END,
    target_url = CASE WHEN sqlc.arg(set_target_url)::boolean THEN sqlc.narg(target_url)::text ELSE p.target_url END,
    terms_updated_at = CASE
        WHEN (sqlc.arg(set_benefit)::boolean AND ROW(p.benefit_kind, p.benefit_value, p.currency) IS DISTINCT FROM
              ROW(sqlc.arg(benefit_kind)::text, sqlc.narg(benefit_value)::text::numeric, sqlc.narg(currency)::text))
          OR (sqlc.arg(set_conditions)::boolean AND
              ROW(p.customer_type, p.platform, p.min_order_minor, p.min_order_currency,
                  COALESCE(p.include_products, '{}'), COALESCE(p.exclude_products, '{}'))
                  IS DISTINCT FROM ROW(sqlc.arg(customer_type)::text, sqlc.arg(platform)::text, sqlc.narg(min_order_minor)::bigint,
                      sqlc.narg(min_order_currency)::text, COALESCE(sqlc.narg(include_products)::text[], '{}'),
                      COALESCE(sqlc.narg(exclude_products)::text[], '{}')))
          OR (sqlc.arg(set_valid_from)::boolean AND p.valid_from IS DISTINCT FROM sqlc.narg(valid_from)::timestamptz)
          OR (sqlc.arg(set_valid_until)::boolean AND p.valid_until IS DISTINCT FROM sqlc.narg(valid_until)::timestamptz)
        THEN GREATEST(clock_timestamp(), p.terms_updated_at + interval '1 microsecond')
        ELSE p.terms_updated_at
    END
WHERE p.id = sqlc.arg(id)::text::uuid;

-- name: HideMerchant :execrows
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
SELECT 'merchant', id, 'visible', false FROM merchants WHERE id = sqlc.arg(id)::text::uuid
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: HidePromoCode :execrows
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
SELECT 'promo_code', id, 'visible', false FROM promo_codes WHERE id = sqlc.arg(id)::text::uuid
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;
