-- name: GetMerchant :one
SELECT * FROM public_merchants WHERE id = sqlc.arg(id);

-- name: ListMerchants :many
SELECT * FROM public_merchants
ORDER BY name, id
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: GetPromoCode :one
SELECT * FROM public_promo_codes WHERE id = sqlc.arg(id);

-- name: ListPromoCodes :many
SELECT * FROM public_promo_codes
WHERE (sqlc.narg(merchant_id)::uuid IS NULL OR merchant_id = sqlc.narg(merchant_id)::uuid)
  AND (
      sqlc.arg(category)::text = ''
      OR category = sqlc.arg(category)::text
      OR category LIKE (
          replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
      ) ESCAPE '\'
  )
  AND (sqlc.arg(search)::text = ''
       OR strpos(lower(code), lower(sqlc.arg(search)::text)) > 0
       OR strpos(lower(merchant_name), lower(sqlc.arg(search)::text)) > 0)
  AND (
      sqlc.arg(customer_type)::text = ''
      OR (sqlc.arg(customer_type)::text = 'new' AND customer_type IN ('all', 'new'))
      OR (sqlc.arg(customer_type)::text = 'existing' AND customer_type IN ('all', 'existing'))
      OR (sqlc.arg(customer_type)::text IN ('all', 'unknown') AND customer_type = sqlc.arg(customer_type)::text)
  )
  AND (sqlc.narg(min_order_max)::bigint IS NULL OR min_order_minor IS NULL OR min_order_minor <= sqlc.narg(min_order_max)::bigint)
ORDER BY
    CASE WHEN sqlc.arg(sort)::text = 'reliable' THEN
        CASE check_status
            WHEN 'applied' THEN 1
            WHEN 'inconclusive' THEN 0
            WHEN 'rejected' THEN -1
            ELSE 0
        END
    END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'value' THEN COALESCE(benefit_value::numeric, 0) END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'fresh' THEN check_finished_at END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'expiring' THEN valid_until END ASC NULLS LAST,
    merchant_name ASC,
    code ASC,
    id ASC
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: LockPromoCodeForUpdate :one
SELECT id, benefit_kind, COALESCE(benefit_value::text, '')::text AS benefit_value, currency,
       customer_type, platform, min_order_minor, min_order_currency,
       include_products, exclude_products, valid_from, valid_until, terms_updated_at
FROM promo_codes
WHERE id = sqlc.arg(id)
  AND offer_type = 'promo_code'
FOR UPDATE;

-- name: UpdateMerchant :execrows
UPDATE merchants AS m
SET name = COALESCE(sqlc.narg(name)::text, m.name),
    site_url = COALESCE(sqlc.narg(site_url)::text, m.site_url),
    description = CASE WHEN sqlc.arg(set_description)::boolean THEN sqlc.narg(description)::text ELSE m.description END
WHERE m.id = sqlc.arg(id);

-- name: UpdatePromoCode :one
UPDATE promo_codes AS p
SET benefit_kind = CASE WHEN sqlc.arg(set_benefit)::boolean THEN sqlc.arg(benefit_kind)::text ELSE p.benefit_kind END,
    benefit_value = CASE WHEN sqlc.arg(set_benefit)::boolean THEN sqlc.narg(benefit_value)::numeric ELSE p.benefit_value END,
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
              ROW(sqlc.arg(benefit_kind)::text, sqlc.narg(benefit_value)::numeric, sqlc.narg(currency)::text))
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
WHERE p.id = sqlc.arg(id)
  AND p.offer_type = 'promo_code'
RETURNING p.id, p.terms_updated_at;

-- name: HideMerchant :execrows
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
SELECT 'merchant', id, 'visible', false FROM merchants WHERE id = sqlc.arg(id)
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: HidePromoCode :execrows
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
SELECT 'promo_code', id, 'visible', false FROM promo_codes WHERE id = sqlc.arg(id)
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;
