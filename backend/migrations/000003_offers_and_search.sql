-- +goose Up
ALTER TABLE merchants
    ADD COLUMN category text CHECK (category IS NULL OR btrim(category) <> ''),
    ADD COLUMN logo_url text CHECK (
        logo_url IS NULL
        OR logo_url ~* '^https?://[^/?#[:space:]]+($|[/?#])'
        OR logo_url ~ '^/[a-zA-Z0-9/._-]+$'
    ),
    ADD COLUMN featured boolean NOT NULL DEFAULT false,
    ADD COLUMN how_to_apply text[],
    ADD COLUMN faq jsonb CHECK (faq IS NULL OR jsonb_typeof(faq) = 'array');

ALTER TABLE promo_codes
    DROP CONSTRAINT promo_codes_benefit_kind_check,
    DROP CONSTRAINT promo_codes_publishable,
    DROP CONSTRAINT promo_codes_benefit_matches_kind,
    ALTER COLUMN code DROP NOT NULL,
    ADD COLUMN offer_type text NOT NULL DEFAULT 'promo_code'
        CHECK (offer_type IN ('promo_code', 'sale', 'cashback', 'free_credit', 'free_tier', 'trial', 'student', 'startup')),
    ADD COLUMN title text CHECK (title IS NULL OR btrim(title) <> ''),
    ADD COLUMN description_short text CHECK (description_short IS NULL OR btrim(description_short) <> ''),
    ADD COLUMN mechanic_text text CHECK (mechanic_text IS NULL OR btrim(mechanic_text) <> ''),
    ADD COLUMN benefit_duration_days integer CHECK (benefit_duration_days IS NULL OR benefit_duration_days > 0),
    ADD COLUMN benefit_label text CHECK (benefit_label IS NULL OR btrim(benefit_label) <> ''),
    ADD COLUMN stackable_with text[],
    ADD COLUMN region_allow text[],
    ADD COLUMN region_deny text[],
    ADD COLUMN requirements text[]
        CHECK (requirements IS NULL OR requirements <@ ARRAY['card', 'foreign_card', 'phone', 'kyc', 'corporate_domain', 'student_status']::text[]),
    ADD COLUMN audience text[]
        CHECK (audience IS NULL OR audience <@ ARRAY['individual', 'student', 'business']::text[]),
    ADD COLUMN is_personal boolean NOT NULL DEFAULT false,
    ADD COLUMN is_one_time boolean NOT NULL DEFAULT false,
    ADD COLUMN available_in_rf text CHECK (available_in_rf IN ('yes', 'partial', 'no')),
    ADD COLUMN availability_reason text CHECK (availability_reason IS NULL OR btrim(availability_reason) <> ''),
    ADD COLUMN clock_start text CHECK (clock_start IN ('registration', 'activation')),
    ADD COLUMN after_end text CHECK (after_end IS NULL OR btrim(after_end) <> ''),
    ADD COLUMN gotchas text[],
    ADD COLUMN eligibility jsonb CHECK (eligibility IS NULL OR jsonb_typeof(eligibility) = 'object'),
    ADD COLUMN how_to_get jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(how_to_get) = 'array'),
    ADD COLUMN source_kind text CHECK (source_kind IN ('partner_api', 'official_page', 'partner_channel', 'user_submission', 'user_forward')),
    ADD COLUMN source_name text CHECK (source_name IS NULL OR btrim(source_name) <> ''),
    ADD COLUMN source_seen_at timestamptz CHECK (
        source_seen_at IS NULL
        OR (source_seen_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND source_seen_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    ADD COLUMN ad_advertiser text CHECK (ad_advertiser IS NULL OR btrim(ad_advertiser) <> ''),
    ADD COLUMN ad_inn text CHECK (ad_inn IS NULL OR ad_inn ~ '^[0-9]{10}([0-9]{2})?$'),
    ADD COLUMN ad_erid text CHECK (ad_erid IS NULL OR btrim(ad_erid) <> ''),
    ADD COLUMN verification_score integer CHECK (verification_score IS NULL OR (verification_score >= 0 AND verification_score <= 100)),
    ADD COLUMN verification_method text CHECK (verification_method IN ('api', 'cart_test', 'crowd', 'manual')),
    ADD COLUMN last_checked_at timestamptz CHECK (
        last_checked_at IS NULL
        OR (last_checked_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND last_checked_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    ADD COLUMN success_7d integer NOT NULL DEFAULT 0 CHECK (success_7d >= 0),
    ADD COLUMN fail_7d integer NOT NULL DEFAULT 0 CHECK (fail_7d >= 0),
    ADD COLUMN fail_reasons jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(fail_reasons) = 'object'),
    ADD COLUMN lifecycle text NOT NULL DEFAULT 'active'
        CHECK (lifecycle IN ('draft', 'active', 'changed', 'expired', 'ended', 'rejected')),
    ADD COLUMN ended_at timestamptz CHECK (
        ended_at IS NULL
        OR (ended_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND ended_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    ADD COLUMN changed_note text CHECK (changed_note IS NULL OR btrim(changed_note) <> ''),
    ADD COLUMN change_hash text CHECK (change_hash IS NULL OR btrim(change_hash) <> ''),
    ADD CONSTRAINT promo_codes_code_required_for_promo CHECK (offer_type <> 'promo_code' OR code IS NOT NULL),
    ADD CONSTRAINT promo_codes_benefit_kind_check CHECK (benefit_kind IN ('percent', 'fixed', 'free_shipping', 'credit', 'quota')),
    ADD CONSTRAINT promo_codes_publishable CHECK (
        publication_status <> 'published'
        OR (category IS NOT NULL AND benefit_kind IS NOT NULL AND NOT is_personal AND NOT is_one_time)
    ),
    ADD CONSTRAINT promo_codes_benefit_matches_kind CHECK (
        CASE benefit_kind
            WHEN 'percent' THEN benefit_value IS NOT NULL AND benefit_value > 0 AND benefit_value <= 100
                AND currency IS NULL
            WHEN 'fixed' THEN (
                (benefit_label IS NULL AND benefit_value IS NOT NULL AND benefit_value > 0
                    AND benefit_value < 'Infinity'::numeric AND currency IS NOT NULL)
                OR (benefit_label IS NOT NULL AND offer_type <> 'promo_code'
                    AND (benefit_value IS NULL OR (benefit_value >= 0 AND benefit_value < 'Infinity'::numeric))
                    AND (benefit_value IS NULL OR benefit_value = 0 OR currency IS NOT NULL))
            )
            WHEN 'free_shipping' THEN benefit_value IS NULL AND currency IS NULL
            WHEN 'credit' THEN benefit_value IS NOT NULL AND benefit_value > 0 AND benefit_value < 'Infinity'::numeric
                AND currency IS NOT NULL
            WHEN 'quota' THEN (benefit_value IS NULL OR (benefit_value >= 0 AND benefit_value < 'Infinity'::numeric))
                AND (benefit_value IS NOT NULL OR benefit_label IS NOT NULL)
            ELSE benefit_value IS NULL AND currency IS NULL
        END
    ),
    ADD CONSTRAINT promo_codes_availability_reason_requires_status CHECK (
        availability_reason IS NULL OR available_in_rf IS NOT NULL
    ),
    ADD CONSTRAINT promo_codes_ad_marking_complete CHECK (
        (ad_advertiser IS NULL) = (ad_inn IS NULL) AND (ad_advertiser IS NULL) = (ad_erid IS NULL)
    ),
    ADD CONSTRAINT promo_codes_ended_at_matches_lifecycle CHECK (
        lifecycle <> 'ended' OR ended_at IS NOT NULL
    );

CREATE INDEX promo_codes_published_type_idx ON promo_codes (offer_type, category) WHERE publication_status = 'published';
CREATE INDEX promo_codes_published_lifecycle_idx ON promo_codes (lifecycle, available_in_rf) WHERE publication_status = 'published';
CREATE INDEX promo_codes_requirements_gin_idx ON promo_codes USING gin (requirements) WHERE publication_status = 'published';

CREATE TABLE offer_history (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    offer_id uuid NOT NULL,
    event_type text NOT NULL CHECK (event_type IN ('created', 'terms_changed', 'verified', 'expired', 'ended', 'reactivated')),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    title text NOT NULL CHECK (btrim(title) <> ''),
    description text CHECK (description IS NULL OR btrim(description) <> ''),
    old_values jsonb CHECK (old_values IS NULL OR jsonb_typeof(old_values) = 'object'),
    new_values jsonb CHECK (new_values IS NULL OR jsonb_typeof(new_values) = 'object'),
    change_hash text CHECK (change_hash IS NULL OR btrim(change_hash) <> ''),
    CONSTRAINT offer_history_offer_id_fkey FOREIGN KEY (offer_id) REFERENCES promo_codes (id) ON DELETE RESTRICT,
    CONSTRAINT offer_history_occurred_at_valid_range CHECK (
        occurred_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND occurred_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    )
);

CREATE INDEX offer_history_offer_occurred_idx ON offer_history (offer_id, occurred_at ASC, id ASC);

-- +goose StatementBegin
CREATE FUNCTION normalize_search_text(input text) RETURNS text
LANGUAGE sql
IMMUTABLE
STRICT
AS $$
    SELECT replace(lower(btrim(input)), 'ё', 'е');
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION search_phonetic_text(input text) RETURNS text
LANGUAGE sql
IMMUTABLE
STRICT
AS $$
    SELECT translate(
        replace(
            replace(
                replace(
                    replace(
                        replace(
                            replace(
                                replace(
                                    replace(
                                        replace(
                                            replace(normalize_search_text(input), 'ks', 'x'),
                                            'кс', 'x'
                                        ),
                                        'щ', 'shch'
                                    ),
                                    'ш', 'sh'
                                ),
                                'ч', 'ch'
                            ),
                            'ж', 'zh'
                        ),
                        'ю', 'yu'
                    ),
                    'я', 'ya'
                ),
                'х', 'kh'
            ),
            'ц', 'ts'
        ),
        'абвгдезийклмнопрстуфыэъь',
        'abvgdeziyklmnoprstufye'
    );
$$;
-- +goose StatementEnd

CREATE OR REPLACE VIEW public_promo_codes AS
-- Use the same wall-clock instant for every expiry and check comparison in this read.
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT p.id, m.id AS merchant_id, p.code, p.category, p.benefit_kind, p.benefit_value::text AS benefit_value, p.currency,
       CASE WHEN p.valid_from >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_from < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_from END AS valid_from,
       CASE WHEN p.valid_until >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_until < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_until END AS valid_until,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency, p.include_products, p.exclude_products,
       p.target_url, m.site_url, p.source_url, m.name AS merchant_name,
       c.method AS check_method, c.status AS check_status,
       CASE WHEN c.finished_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND c.finished_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN c.finished_at END AS check_finished_at,
       c.customer_type AS check_customer_type, c.platform AS check_platform,
       (m.verification_enabled AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND f.scope = 'promo_code' AND f.scope_id = p.id
       )) AS verification_enabled
FROM promo_codes AS p
JOIN public_merchants AS m ON m.id = p.merchant_id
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
      AND pc.status IN ('applied', 'rejected', 'inconclusive')
    ORDER BY pc.finished_at DESC, pc.id
    LIMIT 1
) AS c ON true
WHERE p.publication_status = 'published'
  AND p.offer_type = 'promo_code'
  AND p.code IS NOT NULL
  AND p.benefit_kind IN ('percent', 'fixed', 'free_shipping')
  AND p.lifecycle IN ('active', 'changed')
  AND NOT p.is_personal
  AND NOT p.is_one_time
  AND (p.valid_from IS NULL OR p.valid_from <= read_clock.as_of)
  AND (p.valid_until IS NULL OR p.valid_until >= read_clock.as_of)
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  );

CREATE VIEW public_offers AS
-- Use the same wall-clock instant for every expiry and check comparison in this read.
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT p.id, m.id AS merchant_id, m.name AS merchant_name, m.site_url AS merchant_site_url,
       merch.logo_url AS merchant_logo_url,
       p.offer_type, p.title, p.description_short, p.mechanic_text, p.code, p.category,
       p.benefit_kind, p.benefit_value::text AS benefit_value, p.currency,
       p.benefit_duration_days, p.benefit_label,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency,
       p.include_products, p.exclude_products, p.stackable_with, p.region_allow, p.region_deny,
       p.requirements, p.audience,
       p.available_in_rf, p.availability_reason,
       CASE WHEN p.valid_from >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_from < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_from END AS valid_from,
       CASE WHEN p.valid_until >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_until < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_until END AS valid_until,
       CASE WHEN p.ended_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.ended_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.ended_at END AS ended_at,
       p.clock_start, p.after_end, p.gotchas,
       p.eligibility, p.how_to_get,
       p.source_kind, p.source_name, p.source_url,
       CASE WHEN p.source_seen_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.source_seen_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.source_seen_at END AS source_seen_at,
       p.target_url,
       p.ad_advertiser, p.ad_inn, p.ad_erid,
       p.verification_score, p.success_7d, p.fail_7d, p.fail_reasons,
       CASE
           WHEN c.finished_at IS NOT NULL
                AND c.finished_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                AND c.finished_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
                AND (p.last_checked_at IS NULL OR c.finished_at >= p.last_checked_at)
               THEN c.finished_at
           WHEN p.last_checked_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                AND p.last_checked_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
               THEN p.last_checked_at
       END AS effective_last_checked_at,
       CASE
           WHEN c.finished_at IS NOT NULL
                AND (p.last_checked_at IS NULL OR c.finished_at >= p.last_checked_at)
               THEN c.method
           ELSE p.verification_method
       END AS effective_verification_method,
       c.status AS check_status,
       c.customer_type AS check_customer_type,
       c.platform AS check_platform,
       (m.verification_enabled AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND f.scope = 'promo_code' AND f.scope_id = p.id
       )) AS verification_enabled,
       (CASE
           WHEN p.lifecycle = 'ended' THEN 'ended'
           WHEN p.lifecycle = 'expired' OR (p.valid_until IS NOT NULL AND p.valid_until < read_clock.as_of) THEN 'expired'
           ELSE p.lifecycle
       END)::text AS effective_lifecycle,
       p.changed_note
FROM promo_codes AS p
JOIN public_merchants AS m ON m.id = p.merchant_id
JOIN merchants AS merch ON merch.id = m.id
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
WHERE p.publication_status = 'published'
  AND p.lifecycle IN ('active', 'changed', 'expired', 'ended')
  AND NOT p.is_personal
  AND NOT p.is_one_time
  AND (p.valid_from IS NULL OR p.valid_from <= read_clock.as_of)
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  );

CREATE VIEW public_merchant_profiles AS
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
       (SELECT max(po.effective_last_checked_at)
        FROM public_offers AS po
        WHERE po.merchant_id = pm.id) AS updated_at,
       COALESCE(
           (SELECT max(po.effective_last_checked_at)
            FROM public_offers AS po
            WHERE po.merchant_id = pm.id
              AND (po.verification_score >= 40 OR (po.verification_score IS NULL AND po.check_status = 'applied'))),
           (SELECT max(po.ended_at)
            FROM public_offers AS po
            WHERE po.merchant_id = pm.id)
       ) AS last_working_code_at
FROM public_merchants AS pm
JOIN merchants AS m ON m.id = pm.id;

-- +goose Down
DROP VIEW public_merchant_profiles;
DROP VIEW public_offers;

CREATE OR REPLACE VIEW public_promo_codes AS
-- Use the same wall-clock instant for every expiry and check comparison in this read.
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT p.id, m.id AS merchant_id, p.code, p.category, p.benefit_kind, p.benefit_value::text AS benefit_value, p.currency,
       CASE WHEN p.valid_from >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_from < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_from END AS valid_from,
       CASE WHEN p.valid_until >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_until < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_until END AS valid_until,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency, p.include_products, p.exclude_products,
       p.target_url, m.site_url, p.source_url, m.name AS merchant_name,
       c.method AS check_method, c.status AS check_status,
       CASE WHEN c.finished_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND c.finished_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN c.finished_at END AS check_finished_at,
       c.customer_type AS check_customer_type, c.platform AS check_platform,
       (m.verification_enabled AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND f.scope = 'promo_code' AND f.scope_id = p.id
       )) AS verification_enabled
FROM promo_codes AS p
JOIN public_merchants AS m ON m.id = p.merchant_id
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
      AND pc.status IN ('applied', 'rejected', 'inconclusive')
    ORDER BY pc.finished_at DESC, pc.id
    LIMIT 1
) AS c ON true
WHERE p.publication_status = 'published'
  AND (p.valid_from IS NULL OR p.valid_from <= read_clock.as_of)
  AND (p.valid_until IS NULL OR p.valid_until >= read_clock.as_of)
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  );

DROP FUNCTION search_phonetic_text(text);
DROP FUNCTION normalize_search_text(text);

DROP INDEX offer_history_offer_occurred_idx;
DROP TABLE offer_history;

DROP INDEX promo_codes_requirements_gin_idx;
DROP INDEX promo_codes_published_lifecycle_idx;
DROP INDEX promo_codes_published_type_idx;

DELETE FROM promo_checks
WHERE promo_code_id IN (
    SELECT id FROM promo_codes
    WHERE code IS NULL
       OR offer_type <> 'promo_code'
       OR benefit_kind NOT IN ('percent', 'fixed', 'free_shipping')
       OR (benefit_kind = 'fixed' AND (benefit_value IS NULL OR benefit_value <= 0 OR currency IS NULL))
);

DELETE FROM feature_flags
WHERE scope = 'promo_code'
  AND scope_id IN (
      SELECT id FROM promo_codes
      WHERE code IS NULL
         OR offer_type <> 'promo_code'
         OR benefit_kind NOT IN ('percent', 'fixed', 'free_shipping')
         OR (benefit_kind = 'fixed' AND (benefit_value IS NULL OR benefit_value <= 0 OR currency IS NULL))
  );

DELETE FROM promo_codes
WHERE code IS NULL
   OR offer_type <> 'promo_code'
   OR benefit_kind NOT IN ('percent', 'fixed', 'free_shipping')
   OR (benefit_kind = 'fixed' AND (benefit_value IS NULL OR benefit_value <= 0 OR currency IS NULL));

ALTER TABLE promo_codes
    DROP CONSTRAINT promo_codes_ended_at_matches_lifecycle,
    DROP CONSTRAINT promo_codes_ad_marking_complete,
    DROP CONSTRAINT promo_codes_availability_reason_requires_status,
    DROP CONSTRAINT promo_codes_benefit_matches_kind,
    DROP CONSTRAINT promo_codes_publishable,
    DROP CONSTRAINT promo_codes_benefit_kind_check,
    DROP CONSTRAINT promo_codes_code_required_for_promo,
    DROP COLUMN change_hash,
    DROP COLUMN changed_note,
    DROP COLUMN ended_at,
    DROP COLUMN lifecycle,
    DROP COLUMN fail_reasons,
    DROP COLUMN fail_7d,
    DROP COLUMN success_7d,
    DROP COLUMN last_checked_at,
    DROP COLUMN verification_method,
    DROP COLUMN verification_score,
    DROP COLUMN ad_erid,
    DROP COLUMN ad_inn,
    DROP COLUMN ad_advertiser,
    DROP COLUMN source_seen_at,
    DROP COLUMN source_name,
    DROP COLUMN source_kind,
    DROP COLUMN how_to_get,
    DROP COLUMN eligibility,
    DROP COLUMN gotchas,
    DROP COLUMN after_end,
    DROP COLUMN clock_start,
    DROP COLUMN availability_reason,
    DROP COLUMN available_in_rf,
    DROP COLUMN is_one_time,
    DROP COLUMN is_personal,
    DROP COLUMN audience,
    DROP COLUMN requirements,
    DROP COLUMN region_deny,
    DROP COLUMN region_allow,
    DROP COLUMN stackable_with,
    DROP COLUMN benefit_label,
    DROP COLUMN benefit_duration_days,
    DROP COLUMN mechanic_text,
    DROP COLUMN description_short,
    DROP COLUMN title,
    DROP COLUMN offer_type,
    ALTER COLUMN code SET NOT NULL,
    ADD CONSTRAINT promo_codes_benefit_kind_check CHECK (benefit_kind IN ('percent', 'fixed', 'free_shipping')),
    ADD CONSTRAINT promo_codes_publishable CHECK (
        publication_status <> 'published' OR (category IS NOT NULL AND benefit_kind IS NOT NULL)
    ),
    ADD CONSTRAINT promo_codes_benefit_matches_kind CHECK (
        CASE benefit_kind
            WHEN 'percent' THEN benefit_value IS NOT NULL AND benefit_value > 0 AND benefit_value <= 100
                AND currency IS NULL
            WHEN 'fixed' THEN benefit_value IS NOT NULL AND benefit_value > 0 AND benefit_value < 'Infinity'::numeric
                AND currency IS NOT NULL
            ELSE benefit_value IS NULL AND currency IS NULL
        END
    );

ALTER TABLE merchants
    DROP COLUMN faq,
    DROP COLUMN how_to_apply,
    DROP COLUMN featured,
    DROP COLUMN logo_url,
    DROP COLUMN category;
