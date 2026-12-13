-- name: ListMerchantsFiltered :many
WITH enriched AS (
    SELECT pm.id, pm.name, pm.site_url, pm.description, pm.verification_enabled,
           m.featured,
           COALESCE(
               m.category,
               (SELECT po.category
                FROM public_offers AS po
                WHERE po.merchant_id = pm.id AND po.effective_lifecycle IN ('active', 'changed')
                GROUP BY po.category
                ORDER BY count(*) DESC, po.category ASC
                LIMIT 1),
               'other'
           )::text AS resolved_category
    FROM public_merchants AS pm
    JOIN merchants AS m ON m.id = pm.id
)
SELECT id, name, site_url, description, verification_enabled
FROM enriched
WHERE (
    sqlc.arg(category)::text = ''
    OR sqlc.arg(category)::text = 'all'
    OR resolved_category = sqlc.arg(category)::text
    OR resolved_category LIKE (
        replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
    ) ESCAPE '\'
)
  AND (sqlc.narg(featured)::boolean IS NULL OR featured = sqlc.narg(featured)::boolean)
  AND (
      sqlc.arg(search)::text = ''
      OR strpos(normalize_search_text(name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(description, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR (
          search_phonetic_text(sqlc.arg(search)::text) <> ''
          AND strpos(search_phonetic_text(name), search_phonetic_text(sqlc.arg(search)::text)) > 0
      )
  )
ORDER BY name ASC, id ASC
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: GetMerchantProfile :one
SELECT pm.id, pm.name, pm.site_url, pm.description, pm.verification_enabled,
       m.logo_url, m.featured, m.how_to_apply, m.faq,
       COALESCE(
           m.category,
           (SELECT po.category
            FROM public_offers AS po
            WHERE po.merchant_id = pm.id AND po.effective_lifecycle IN ('active', 'changed')
            GROUP BY po.category
            ORDER BY count(*) DESC, po.category ASC
            LIMIT 1),
           'other'
       )::text AS category_slug,
       (SELECT count(*)
        FROM public_offers AS po
        WHERE po.merchant_id = pm.id AND po.effective_lifecycle IN ('active', 'changed'))::bigint AS offer_count,
       latest_check.effective_last_checked_at AS updated_at,
       last_working.effective_last_checked_at AS last_working_checked_at,
       last_working.ended_at AS last_working_ended_at
FROM public_merchants AS pm
JOIN merchants AS m ON m.id = pm.id
LEFT JOIN LATERAL (
    SELECT po.effective_last_checked_at
    FROM public_offers AS po
    WHERE po.merchant_id = pm.id AND po.effective_last_checked_at IS NOT NULL
    ORDER BY po.effective_last_checked_at DESC
    LIMIT 1
) AS latest_check ON true
LEFT JOIN LATERAL (
    SELECT po.effective_last_checked_at, po.ended_at
    FROM public_offers AS po
    WHERE po.merchant_id = pm.id
      AND (po.check_status = 'applied' OR (po.verification_score IS NOT NULL AND po.verification_score >= 40))
      AND COALESCE(po.effective_last_checked_at, po.ended_at) IS NOT NULL
    ORDER BY COALESCE(po.effective_last_checked_at, po.ended_at) DESC
    LIMIT 1
) AS last_working ON true
WHERE pm.id = sqlc.arg(id);

-- name: GetOffer :one
SELECT * FROM public_offers WHERE id = sqlc.arg(id);

-- name: ListOfferHistoryByOfferIDs :many
SELECT id, offer_id, event_type, occurred_at, title, description, old_values, new_values, change_hash
FROM offer_history
WHERE offer_id = ANY(sqlc.arg(offer_ids)::uuid[])
ORDER BY offer_id ASC, occurred_at ASC, id ASC;

-- name: ListOffers :many
SELECT * FROM public_offers AS o
WHERE (sqlc.narg(merchant_id)::uuid IS NULL OR o.merchant_id = sqlc.narg(merchant_id)::uuid)
  AND (sqlc.narg(offer_types)::text[] IS NULL OR o.offer_type = ANY(sqlc.narg(offer_types)::text[]))
  AND (
      sqlc.arg(kind)::text = ''
      OR (sqlc.arg(kind)::text = 'code' AND o.offer_type = 'promo_code')
      OR (sqlc.arg(kind)::text = 'sale' AND o.offer_type = 'sale')
      OR (sqlc.arg(kind)::text = 'cashback' AND o.offer_type = 'cashback')
      OR (sqlc.arg(kind)::text = 'free' AND o.offer_type IN ('free_credit', 'free_tier', 'trial', 'student', 'startup'))
  )
  AND (
      sqlc.arg(category)::text = ''
      OR sqlc.arg(category)::text = 'all'
      OR o.category = sqlc.arg(category)::text
      OR o.category LIKE (
          replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
      ) ESCAPE '\'
  )
  AND (
      sqlc.arg(customer_type)::text = ''
      OR (sqlc.arg(customer_type)::text = 'new' AND o.customer_type IN ('all', 'new'))
      OR (sqlc.arg(customer_type)::text = 'existing' AND o.customer_type IN ('all', 'existing'))
      OR (sqlc.arg(customer_type)::text IN ('all', 'unknown') AND o.customer_type = sqlc.arg(customer_type)::text)
  )
  AND (sqlc.narg(min_order_max)::bigint IS NULL OR o.min_order_minor IS NULL OR o.min_order_minor <= sqlc.narg(min_order_max)::bigint)
  AND (
      sqlc.narg(available_in_rf)::boolean IS NULL
      OR (sqlc.narg(available_in_rf)::boolean AND (o.available_in_rf IS NULL OR o.available_in_rf IN ('yes', 'partial')))
      OR (NOT sqlc.narg(available_in_rf)::boolean AND o.available_in_rf = 'no')
  )
  AND (NOT sqlc.arg(no_card)::boolean OR NOT (COALESCE(o.requirements, '{}') && ARRAY['card', 'foreign_card']::text[]))
  AND (NOT sqlc.arg(no_foreign_card)::boolean OR NOT ('foreign_card' = ANY(COALESCE(o.requirements, '{}'))))
  AND (NOT sqlc.arg(no_kyc)::boolean OR NOT ('kyc' = ANY(COALESCE(o.requirements, '{}'))))
  AND (NOT sqlc.arg(no_phone)::boolean OR NOT ('phone' = ANY(COALESCE(o.requirements, '{}'))))
  AND (NOT sqlc.arg(forever)::boolean OR (o.valid_until IS NULL AND o.benefit_duration_days IS NULL))
  AND (NOT sqlc.arg(reliable_only)::boolean OR (o.verification_score IS NOT NULL AND o.verification_score >= 40) OR o.check_status = 'applied')
  AND (sqlc.narg(audiences)::text[] IS NULL OR COALESCE(o.audience, ARRAY['individual']::text[]) && sqlc.narg(audiences)::text[])
  AND (
      (sqlc.narg(lifecycles)::text[] IS NOT NULL AND o.effective_lifecycle = ANY(sqlc.narg(lifecycles)::text[]))
      OR (
          sqlc.narg(lifecycles)::text[] IS NULL
          AND (sqlc.arg(include_ended)::boolean OR o.effective_lifecycle IN ('active', 'changed'))
      )
  )
  AND (
      sqlc.arg(search)::text = ''
      OR (sqlc.narg(matched_categories)::text[] IS NOT NULL AND (
          o.category = ANY(sqlc.narg(matched_categories)::text[])
          OR EXISTS (
              SELECT 1 FROM unnest(sqlc.narg(matched_categories)::text[]) AS mc(slug)
              WHERE o.category LIKE (replace(replace(replace(mc.slug, '\', '\\'), '%', '\%'), '_', '\_') || '/%') ESCAPE '\'
          )
      ))
      OR strpos(normalize_search_text(COALESCE(o.code, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.title, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.description_short, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.mechanic_text, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.benefit_label, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(o.category), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(o.merchant_name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR (
          search_phonetic_text(sqlc.arg(search)::text) <> ''
          AND (
              strpos(search_phonetic_text(COALESCE(o.code, '')), search_phonetic_text(sqlc.arg(search)::text)) > 0
              OR strpos(search_phonetic_text(COALESCE(o.title, '')), search_phonetic_text(sqlc.arg(search)::text)) > 0
              OR strpos(search_phonetic_text(o.merchant_name), search_phonetic_text(sqlc.arg(search)::text)) > 0
          )
      )
      OR EXISTS (
          SELECT 1 FROM unnest(COALESCE(o.include_products, '{}')) AS prod
          WHERE strpos(normalize_search_text(prod), normalize_search_text(sqlc.arg(search)::text)) > 0
      )
      OR EXISTS (
          SELECT 1 FROM unnest(COALESCE(o.gotchas, '{}')) AS g
          WHERE strpos(normalize_search_text(g), normalize_search_text(sqlc.arg(search)::text)) > 0
      )
  )
ORDER BY
    (o.effective_lifecycle IN ('expired', 'ended')) ASC,
    CASE WHEN sqlc.arg(sort)::text = 'reliable' OR sqlc.arg(sort)::text = '' THEN
        COALESCE(o.verification_score::numeric,
            CASE o.check_status
                WHEN 'applied' THEN -0.1
                WHEN 'rejected' THEN -1.0
                ELSE -0.5
            END)
    END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'value' THEN COALESCE(o.benefit_value::numeric, 0) END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'fresh' THEN o.effective_last_checked_at END DESC NULLS LAST,
    CASE WHEN sqlc.arg(sort)::text = 'expiring' THEN o.valid_until END ASC NULLS LAST,
    COALESCE(o.benefit_value::numeric, 0) DESC,
    o.merchant_name ASC,
    o.id ASC
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountOffers :one
SELECT count(*)::bigint AS total
FROM public_offers AS o
WHERE (sqlc.narg(merchant_id)::uuid IS NULL OR o.merchant_id = sqlc.narg(merchant_id)::uuid)
  AND (sqlc.narg(offer_types)::text[] IS NULL OR o.offer_type = ANY(sqlc.narg(offer_types)::text[]))
  AND (
      sqlc.arg(kind)::text = ''
      OR (sqlc.arg(kind)::text = 'code' AND o.offer_type = 'promo_code')
      OR (sqlc.arg(kind)::text = 'sale' AND o.offer_type = 'sale')
      OR (sqlc.arg(kind)::text = 'cashback' AND o.offer_type = 'cashback')
      OR (sqlc.arg(kind)::text = 'free' AND o.offer_type IN ('free_credit', 'free_tier', 'trial', 'student', 'startup'))
  )
  AND (
      sqlc.arg(category)::text = ''
      OR sqlc.arg(category)::text = 'all'
      OR o.category = sqlc.arg(category)::text
      OR o.category LIKE (
          replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
      ) ESCAPE '\'
  )
  AND (
      sqlc.arg(customer_type)::text = ''
      OR (sqlc.arg(customer_type)::text = 'new' AND o.customer_type IN ('all', 'new'))
      OR (sqlc.arg(customer_type)::text = 'existing' AND o.customer_type IN ('all', 'existing'))
      OR (sqlc.arg(customer_type)::text IN ('all', 'unknown') AND o.customer_type = sqlc.arg(customer_type)::text)
  )
  AND (sqlc.narg(min_order_max)::bigint IS NULL OR o.min_order_minor IS NULL OR o.min_order_minor <= sqlc.narg(min_order_max)::bigint)
  AND (
      sqlc.narg(available_in_rf)::boolean IS NULL
      OR (sqlc.narg(available_in_rf)::boolean AND (o.available_in_rf IS NULL OR o.available_in_rf IN ('yes', 'partial')))
      OR (NOT sqlc.narg(available_in_rf)::boolean AND o.available_in_rf = 'no')
  )
  AND (NOT sqlc.arg(no_card)::boolean OR NOT (COALESCE(o.requirements, '{}') && ARRAY['card', 'foreign_card']::text[]))
  AND (NOT sqlc.arg(no_foreign_card)::boolean OR NOT ('foreign_card' = ANY(COALESCE(o.requirements, '{}'))))
  AND (NOT sqlc.arg(no_kyc)::boolean OR NOT ('kyc' = ANY(COALESCE(o.requirements, '{}'))))
  AND (NOT sqlc.arg(no_phone)::boolean OR NOT ('phone' = ANY(COALESCE(o.requirements, '{}'))))
  AND (NOT sqlc.arg(forever)::boolean OR (o.valid_until IS NULL AND o.benefit_duration_days IS NULL))
  AND (NOT sqlc.arg(reliable_only)::boolean OR (o.verification_score IS NOT NULL AND o.verification_score >= 40) OR o.check_status = 'applied')
  AND (sqlc.narg(audiences)::text[] IS NULL OR COALESCE(o.audience, ARRAY['individual']::text[]) && sqlc.narg(audiences)::text[])
  AND (
      (sqlc.narg(lifecycles)::text[] IS NOT NULL AND o.effective_lifecycle = ANY(sqlc.narg(lifecycles)::text[]))
      OR (
          sqlc.narg(lifecycles)::text[] IS NULL
          AND (sqlc.arg(include_ended)::boolean OR o.effective_lifecycle IN ('active', 'changed'))
      )
  )
  AND (
      sqlc.arg(search)::text = ''
      OR (sqlc.narg(matched_categories)::text[] IS NOT NULL AND (
          o.category = ANY(sqlc.narg(matched_categories)::text[])
          OR EXISTS (
              SELECT 1 FROM unnest(sqlc.narg(matched_categories)::text[]) AS mc(slug)
              WHERE o.category LIKE (replace(replace(replace(mc.slug, '\', '\\'), '%', '\%'), '_', '\_') || '/%') ESCAPE '\'
          )
      ))
      OR strpos(normalize_search_text(COALESCE(o.code, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.title, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.description_short, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.mechanic_text, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(o.benefit_label, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(o.category), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(o.merchant_name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR (
          search_phonetic_text(sqlc.arg(search)::text) <> ''
          AND (
              strpos(search_phonetic_text(COALESCE(o.code, '')), search_phonetic_text(sqlc.arg(search)::text)) > 0
              OR strpos(search_phonetic_text(COALESCE(o.title, '')), search_phonetic_text(sqlc.arg(search)::text)) > 0
              OR strpos(search_phonetic_text(o.merchant_name), search_phonetic_text(sqlc.arg(search)::text)) > 0
          )
      )
      OR EXISTS (
          SELECT 1 FROM unnest(COALESCE(o.include_products, '{}')) AS prod
          WHERE strpos(normalize_search_text(prod), normalize_search_text(sqlc.arg(search)::text)) > 0
      )
      OR EXISTS (
          SELECT 1 FROM unnest(COALESCE(o.gotchas, '{}')) AS g
          WHERE strpos(normalize_search_text(g), normalize_search_text(sqlc.arg(search)::text)) > 0
      )
  );

-- name: GetRecentOffersStats :one
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT (SELECT count(*)
        FROM public_offers AS o, read_clock
        WHERE o.effective_lifecycle IN ('active', 'changed')
          AND o.effective_last_checked_at IS NOT NULL
          AND o.effective_last_checked_at >= read_clock.as_of - interval '24 hours')::bigint AS verified_today,
       (SELECT count(*) FROM public_merchants)::bigint AS merchants_count;

-- name: ListRecentOffers :many
SELECT * FROM public_offers AS o
WHERE o.effective_lifecycle IN ('active', 'changed')
ORDER BY (o.effective_last_checked_at IS NULL) ASC,
         o.effective_last_checked_at DESC NULLS LAST,
         o.verification_score DESC NULLS LAST,
         o.id ASC
LIMIT sqlc.arg(page_size)::bigint;

-- name: SearchPublicMerchants :many
WITH merchant_stats AS (
    SELECT pm.id, pm.name, pm.site_url, pm.description, pm.verification_enabled,
           m.logo_url, m.featured,
           COALESCE(
               m.category,
               (SELECT po.category
                FROM public_offers AS po
                WHERE po.merchant_id = pm.id AND po.effective_lifecycle IN ('active', 'changed')
                GROUP BY po.category
                ORDER BY count(*) DESC, po.category ASC
                LIMIT 1),
               'other'
           )::text AS category_slug,
           (SELECT count(*)
            FROM public_offers AS po
            WHERE po.merchant_id = pm.id AND po.effective_lifecycle IN ('active', 'changed'))::bigint AS offer_count
    FROM public_merchants AS pm
    JOIN merchants AS m ON m.id = pm.id
)
SELECT id, name, site_url, description, verification_enabled, logo_url, featured, category_slug, offer_count
FROM merchant_stats AS ms
WHERE (
    sqlc.arg(search)::text = ''
    OR (sqlc.narg(matched_categories)::text[] IS NOT NULL AND (
        ms.category_slug = ANY(sqlc.narg(matched_categories)::text[])
        OR EXISTS (
            SELECT 1 FROM unnest(sqlc.narg(matched_categories)::text[]) AS mc(slug)
            WHERE ms.category_slug LIKE (replace(replace(replace(mc.slug, '\', '\\'), '%', '\%'), '_', '\_') || '/%') ESCAPE '\'
        )
    ))
    OR strpos(normalize_search_text(ms.name), normalize_search_text(sqlc.arg(search)::text)) > 0
    OR strpos(normalize_search_text(COALESCE(ms.description, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
    OR strpos(normalize_search_text(ms.category_slug), normalize_search_text(sqlc.arg(search)::text)) > 0
    OR (
        search_phonetic_text(sqlc.arg(search)::text) <> ''
        AND strpos(search_phonetic_text(ms.name), search_phonetic_text(sqlc.arg(search)::text)) > 0
    )
)
ORDER BY ms.offer_count DESC, ms.name ASC, ms.id ASC
LIMIT sqlc.arg(page_size)::bigint;

-- name: CountSearchPublicMerchants :one
WITH merchant_stats AS (
    SELECT pm.id, pm.name, pm.description,
           COALESCE(
               m.category,
               (SELECT po.category
                FROM public_offers AS po
                WHERE po.merchant_id = pm.id AND po.effective_lifecycle IN ('active', 'changed')
                GROUP BY po.category
                ORDER BY count(*) DESC, po.category ASC
                LIMIT 1),
               'other'
           )::text AS category_slug
    FROM public_merchants AS pm
    JOIN merchants AS m ON m.id = pm.id
)
SELECT count(*)::bigint AS total
FROM merchant_stats AS ms
WHERE (
    sqlc.arg(search)::text = ''
    OR (sqlc.narg(matched_categories)::text[] IS NOT NULL AND (
        ms.category_slug = ANY(sqlc.narg(matched_categories)::text[])
        OR EXISTS (
            SELECT 1 FROM unnest(sqlc.narg(matched_categories)::text[]) AS mc(slug)
            WHERE ms.category_slug LIKE (replace(replace(replace(mc.slug, '\', '\\'), '%', '\%'), '_', '\_') || '/%') ESCAPE '\'
        )
    ))
    OR strpos(normalize_search_text(ms.name), normalize_search_text(sqlc.arg(search)::text)) > 0
    OR strpos(normalize_search_text(COALESCE(ms.description, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
    OR strpos(normalize_search_text(ms.category_slug), normalize_search_text(sqlc.arg(search)::text)) > 0
    OR (
        search_phonetic_text(sqlc.arg(search)::text) <> ''
        AND strpos(search_phonetic_text(ms.name), search_phonetic_text(sqlc.arg(search)::text)) > 0
    )
);

-- name: ListCategoryOfferCounts :many
SELECT category, count(*)::bigint AS offer_count
FROM public_offers
WHERE effective_lifecycle IN ('active', 'changed')
GROUP BY category;

-- name: ListPublicMerchantNames :many
SELECT id, name
FROM public_merchants
ORDER BY name ASC, id ASC;

-- name: LockOfferForUpdate :one
SELECT p.id, p.merchant_id, p.offer_type, p.title, p.description_short, p.mechanic_text,
       p.benefit_kind, COALESCE(p.benefit_value::text, '')::text AS benefit_value, p.currency, p.benefit_duration_days, p.benefit_label,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency,
       p.include_products, p.exclude_products, p.stackable_with, p.region_allow, p.region_deny, p.requirements,
       p.audience, p.available_in_rf, p.availability_reason,
       p.valid_from, p.valid_until, p.ended_at, p.clock_start, p.after_end, p.gotchas,
       p.target_url, p.source_kind, p.source_name, p.source_url, p.source_seen_at,
       p.ad_advertiser, p.ad_inn, p.ad_erid, p.lifecycle, p.changed_note, p.change_hash,
       p.terms_updated_at
FROM promo_codes AS p
WHERE p.id = sqlc.arg(id)
FOR UPDATE;

-- name: UpdateOffer :one
UPDATE promo_codes AS p
SET title = CASE WHEN sqlc.arg(set_title)::boolean THEN sqlc.narg(title)::text ELSE p.title END,
    description_short = CASE WHEN sqlc.arg(set_description_short)::boolean THEN sqlc.narg(description_short)::text ELSE p.description_short END,
    mechanic_text = CASE WHEN sqlc.arg(set_mechanic_text)::boolean THEN sqlc.narg(mechanic_text)::text ELSE p.mechanic_text END,
    benefit_kind = CASE WHEN sqlc.arg(set_value)::boolean THEN sqlc.arg(benefit_kind)::text ELSE p.benefit_kind END,
    benefit_value = CASE WHEN sqlc.arg(set_value)::boolean THEN sqlc.narg(benefit_value)::numeric ELSE p.benefit_value END,
    currency = CASE WHEN sqlc.arg(set_value)::boolean THEN sqlc.narg(currency)::text ELSE p.currency END,
    benefit_duration_days = CASE WHEN sqlc.arg(set_value)::boolean THEN sqlc.narg(benefit_duration_days)::integer ELSE p.benefit_duration_days END,
    benefit_label = CASE WHEN sqlc.arg(set_value)::boolean THEN sqlc.narg(benefit_label)::text ELSE p.benefit_label END,
    customer_type = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.arg(customer_type)::text ELSE p.customer_type END,
    platform = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.arg(platform)::text ELSE p.platform END,
    min_order_minor = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(min_order_minor)::bigint ELSE p.min_order_minor END,
    min_order_currency = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(min_order_currency)::text ELSE p.min_order_currency END,
    include_products = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(include_products)::text[] ELSE p.include_products END,
    exclude_products = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(exclude_products)::text[] ELSE p.exclude_products END,
    stackable_with = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(stackable_with)::text[] ELSE p.stackable_with END,
    region_allow = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(region_allow)::text[] ELSE p.region_allow END,
    region_deny = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(region_deny)::text[] ELSE p.region_deny END,
    requirements = CASE WHEN sqlc.arg(set_conditions)::boolean THEN sqlc.narg(requirements)::text[] ELSE p.requirements END,
    available_in_rf = CASE WHEN sqlc.arg(set_availability)::boolean THEN sqlc.narg(available_in_rf)::text ELSE p.available_in_rf END,
    availability_reason = CASE WHEN sqlc.arg(set_availability)::boolean THEN sqlc.narg(availability_reason)::text ELSE p.availability_reason END,
    valid_from = CASE WHEN sqlc.arg(set_starts_at)::boolean THEN sqlc.narg(valid_from)::timestamptz ELSE p.valid_from END,
    valid_until = CASE WHEN sqlc.arg(set_expires_at)::boolean THEN sqlc.narg(valid_until)::timestamptz ELSE p.valid_until END,
    ended_at = CASE
        WHEN sqlc.arg(set_ended_at)::boolean THEN sqlc.narg(ended_at)::timestamptz
        WHEN sqlc.arg(set_lifecycle)::boolean AND sqlc.arg(lifecycle)::text = 'ended' AND p.ended_at IS NULL THEN clock_timestamp()
        ELSE p.ended_at
    END,
    clock_start = CASE WHEN sqlc.arg(set_clock_start)::boolean THEN sqlc.narg(clock_start)::text ELSE p.clock_start END,
    after_end = CASE WHEN sqlc.arg(set_after_end)::boolean THEN sqlc.narg(after_end)::text ELSE p.after_end END,
    gotchas = CASE WHEN sqlc.arg(set_gotchas)::boolean THEN sqlc.narg(gotchas)::text[] ELSE p.gotchas END,
    audience = CASE WHEN sqlc.arg(set_audience)::boolean THEN sqlc.narg(audience)::text[] ELSE p.audience END,
    target_url = CASE WHEN sqlc.arg(set_target_url)::boolean THEN sqlc.narg(target_url)::text ELSE p.target_url END,
    source_kind = CASE WHEN sqlc.arg(set_source)::boolean THEN sqlc.narg(source_kind)::text ELSE p.source_kind END,
    source_name = CASE WHEN sqlc.arg(set_source)::boolean THEN sqlc.narg(source_name)::text ELSE p.source_name END,
    source_url = CASE WHEN sqlc.arg(set_source)::boolean THEN sqlc.narg(source_url)::text ELSE p.source_url END,
    source_seen_at = CASE WHEN sqlc.arg(set_source)::boolean THEN sqlc.narg(source_seen_at)::timestamptz ELSE p.source_seen_at END,
    ad_advertiser = CASE WHEN sqlc.arg(set_ad_marking)::boolean THEN sqlc.narg(ad_advertiser)::text ELSE p.ad_advertiser END,
    ad_inn = CASE WHEN sqlc.arg(set_ad_marking)::boolean THEN sqlc.narg(ad_inn)::text ELSE p.ad_inn END,
    ad_erid = CASE WHEN sqlc.arg(set_ad_marking)::boolean THEN sqlc.narg(ad_erid)::text ELSE p.ad_erid END,
    lifecycle = CASE WHEN sqlc.arg(set_lifecycle)::boolean THEN sqlc.arg(lifecycle)::text ELSE p.lifecycle END,
    changed_note = CASE WHEN sqlc.arg(set_changed_note)::boolean THEN sqlc.narg(changed_note)::text ELSE p.changed_note END,
    change_hash = CASE WHEN sqlc.arg(set_change_hash)::boolean THEN sqlc.narg(change_hash)::text ELSE p.change_hash END,
    terms_updated_at = CASE
        WHEN (sqlc.arg(set_value)::boolean AND ROW(p.benefit_kind, p.benefit_value, p.currency, p.benefit_duration_days, p.benefit_label) IS DISTINCT FROM
              ROW(sqlc.arg(benefit_kind)::text, sqlc.narg(benefit_value)::numeric, sqlc.narg(currency)::text, sqlc.narg(benefit_duration_days)::integer, sqlc.narg(benefit_label)::text))
          OR (sqlc.arg(set_conditions)::boolean AND
              ROW(p.customer_type, p.platform, p.min_order_minor, p.min_order_currency,
                  COALESCE(p.include_products, '{}'), COALESCE(p.exclude_products, '{}'),
                  p.stackable_with, COALESCE(p.region_allow, '{}'), COALESCE(p.region_deny, '{}'), COALESCE(p.requirements, '{}'))
                  IS DISTINCT FROM ROW(sqlc.arg(customer_type)::text, sqlc.arg(platform)::text, sqlc.narg(min_order_minor)::bigint,
                      sqlc.narg(min_order_currency)::text, COALESCE(sqlc.narg(include_products)::text[], '{}'),
                      COALESCE(sqlc.narg(exclude_products)::text[], '{}'),
                      sqlc.narg(stackable_with)::text[], COALESCE(sqlc.narg(region_allow)::text[], '{}'),
                      COALESCE(sqlc.narg(region_deny)::text[], '{}'), COALESCE(sqlc.narg(requirements)::text[], '{}')))
          OR (sqlc.arg(set_availability)::boolean AND ROW(p.available_in_rf, p.availability_reason) IS DISTINCT FROM ROW(sqlc.narg(available_in_rf)::text, sqlc.narg(availability_reason)::text))
          OR (sqlc.arg(set_starts_at)::boolean AND p.valid_from IS DISTINCT FROM sqlc.narg(valid_from)::timestamptz)
          OR (sqlc.arg(set_expires_at)::boolean AND p.valid_until IS DISTINCT FROM sqlc.narg(valid_until)::timestamptz)
          OR (sqlc.arg(set_gotchas)::boolean AND COALESCE(p.gotchas, '{}') IS DISTINCT FROM COALESCE(sqlc.narg(gotchas)::text[], '{}'))
        THEN GREATEST(clock_timestamp(), p.terms_updated_at + interval '1 microsecond')
        ELSE p.terms_updated_at
    END
WHERE p.id = sqlc.arg(id)
RETURNING p.id, p.terms_updated_at, p.lifecycle;

-- name: InsertOfferHistory :exec
INSERT INTO offer_history (offer_id, event_type, occurred_at, title, description, old_values, new_values, change_hash)
VALUES (
    sqlc.arg(offer_id),
    sqlc.arg(event_type),
    COALESCE(sqlc.narg(occurred_at)::timestamptz, clock_timestamp()),
    sqlc.arg(title),
    sqlc.narg(description)::text,
    sqlc.narg(old_values)::jsonb,
    sqlc.narg(new_values)::jsonb,
    sqlc.narg(change_hash)::text
);
