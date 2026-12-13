-- name: ListMerchantProfiles :many
SELECT id, name, site_url, description, verification_enabled,
       logo_url, featured, how_to_apply, faq, category_slug, offer_count,
       updated_at, last_working_code_at
FROM public_merchant_profiles AS mp
WHERE (
    sqlc.arg(category)::text = ''
    OR sqlc.arg(category)::text = 'all'
    OR mp.category_slug = sqlc.arg(category)::text
    OR mp.category_slug LIKE (
        replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
    ) ESCAPE '\'
)
  AND (sqlc.narg(featured)::boolean IS NULL OR mp.featured = sqlc.narg(featured)::boolean)
  AND (
      sqlc.arg(search)::text = ''
      OR strpos(normalize_search_text(mp.name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(mp.description, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR (
          search_phonetic_text(sqlc.arg(search)::text) <> ''
          AND strpos(search_phonetic_text(mp.name), search_phonetic_text(sqlc.arg(search)::text)) > 0
      )
  )
ORDER BY mp.name ASC, mp.id ASC
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountMerchantProfiles :one
SELECT count(*)::bigint AS total
FROM public_merchant_profiles AS mp
WHERE (
    sqlc.arg(category)::text = ''
    OR sqlc.arg(category)::text = 'all'
    OR mp.category_slug = sqlc.arg(category)::text
    OR mp.category_slug LIKE (
        replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
    ) ESCAPE '\'
)
  AND (sqlc.narg(featured)::boolean IS NULL OR mp.featured = sqlc.narg(featured)::boolean)
  AND (
      sqlc.arg(search)::text = ''
      OR strpos(normalize_search_text(mp.name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(mp.description, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR (
          search_phonetic_text(sqlc.arg(search)::text) <> ''
          AND strpos(search_phonetic_text(mp.name), search_phonetic_text(sqlc.arg(search)::text)) > 0
      )
  );

-- name: GetMerchantProfile :one
SELECT id, name, site_url, description, verification_enabled,
       logo_url, featured, how_to_apply, faq, category_slug, offer_count,
       updated_at, last_working_code_at
FROM public_merchant_profiles
WHERE id = sqlc.arg(id);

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
  AND (
      NOT sqlc.arg(reliable_only)::boolean
      OR o.verification_score >= 40
      OR (o.verification_score IS NULL AND o.check_status = 'applied')
  )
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
  AND (
      NOT sqlc.arg(reliable_only)::boolean
      OR o.verification_score >= 40
      OR (o.verification_score IS NULL AND o.check_status = 'applied')
  )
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
SELECT mp.id, mp.name, mp.site_url, mp.description, mp.verification_enabled,
       mp.logo_url, mp.featured, mp.category_slug, mp.offer_count,
       count(*) OVER ()::bigint AS total_count
FROM public_merchant_profiles AS mp
WHERE (
    sqlc.arg(category)::text = ''
    OR sqlc.arg(category)::text = 'all'
    OR mp.category_slug = sqlc.arg(category)::text
    OR mp.category_slug LIKE (
        replace(replace(replace(sqlc.arg(category)::text, '\', '\\'), '%', '\%'), '_', '\_') || '/%'
    ) ESCAPE '\'
)
  AND (
      sqlc.arg(search)::text = ''
      OR (sqlc.narg(matched_categories)::text[] IS NOT NULL AND (
          mp.category_slug = ANY(sqlc.narg(matched_categories)::text[])
          OR EXISTS (
              SELECT 1 FROM unnest(sqlc.narg(matched_categories)::text[]) AS mc(slug)
              WHERE mp.category_slug LIKE (replace(replace(replace(mc.slug, '\', '\\'), '%', '\%'), '_', '\_') || '/%') ESCAPE '\'
          )
      ))
      OR strpos(normalize_search_text(mp.name), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(COALESCE(mp.description, '')), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR strpos(normalize_search_text(mp.category_slug), normalize_search_text(sqlc.arg(search)::text)) > 0
      OR (
          search_phonetic_text(sqlc.arg(search)::text) <> ''
          AND strpos(search_phonetic_text(mp.name), search_phonetic_text(sqlc.arg(search)::text)) > 0
      )
  )
ORDER BY mp.featured DESC, mp.offer_count DESC, mp.name ASC, mp.id ASC
LIMIT sqlc.arg(page_size)::bigint;

-- name: ListCategoryOfferCounts :many
SELECT category, count(*)::bigint AS offer_count
FROM public_offers
WHERE effective_lifecycle IN ('active', 'changed')
GROUP BY category;

-- name: ListPublicMerchantNames :many
SELECT id, name
FROM public_merchants
ORDER BY name ASC, id ASC;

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
