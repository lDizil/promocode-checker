-- +goose Up
ALTER TABLE merchants
    ADD COLUMN slug text
        CONSTRAINT merchants_slug_format CHECK (slug IS NULL OR slug ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$');

CREATE UNIQUE INDEX merchants_slug_uidx ON merchants (slug) WHERE slug IS NOT NULL;

WITH canonical(slug, norm_name, host) AS (
    VALUES
        ('yandex-lavka', 'яндекс лавка', 'lavka.yandex.ru'),
        ('kuper', 'купер', 'kuper.ru'),
        ('vkusvill', 'вкусвилл', 'vkusvill.ru'),
        ('samokat', 'самокат', 'samokat.ru'),
        ('magnit', 'магнит', 'magnit.ru'),
        ('pyaterochka', 'пятерочка', '5ka.ru'),
        ('ozon', 'ozon', 'ozon.ru'),
        ('wildberries', 'wildberries', 'wildberries.ru')
),
matched_by_slug AS (
    SELECT DISTINCT ON (c.slug)
           m.id,
           c.slug
    FROM canonical AS c
    JOIN merchants AS m
      ON m.slug IS NULL
     AND (
         normalize_search_text(m.name) = c.norm_name
         OR lower(regexp_replace(m.site_url, '^https?://(?:www\.)?([^/?#:]+).*$', '\1', 'i')) = c.host
     )
    WHERE NOT EXISTS (
        SELECT 1
        FROM merchants AS existing
        WHERE existing.slug = c.slug
    )
    ORDER BY c.slug, (m.archived_at IS NULL) DESC, m.id ASC
),
deduped_by_merchant AS (
    SELECT DISTINCT ON (id)
           id,
           slug
    FROM matched_by_slug
    ORDER BY id ASC, slug ASC
)
UPDATE merchants AS m
SET slug = d.slug
FROM deduped_by_merchant AS d
WHERE m.id = d.id
  AND m.slug IS NULL;

ALTER TABLE promo_checks
    DROP CONSTRAINT promo_checks_method_check,
    ADD CONSTRAINT promo_checks_method_check CHECK (method IN ('manual', 'api', 'cart_test')),
    ADD COLUMN farm_job_id text CHECK (farm_job_id IS NULL OR btrim(farm_job_id) <> ''),
    ADD COLUMN idempotency_key text CHECK (idempotency_key IS NULL OR btrim(idempotency_key) <> ''),
    ADD COLUMN merchant_slug text CHECK (merchant_slug IS NULL OR btrim(merchant_slug) <> ''),
    ADD COLUMN requested_platform text
        CHECK (requested_platform IS NULL OR requested_platform IN ('web', 'mobile_web', 'app')),
    ADD COLUMN requested_customer_type text
        CHECK (requested_customer_type IS NULL OR requested_customer_type IN ('all', 'new', 'existing')),
    ADD COLUMN region text CHECK (region IS NULL OR btrim(region) <> ''),
    ADD COLUMN priority text NOT NULL DEFAULT 'user_request'
        CHECK (priority IN ('user_request', 'scheduled', 'admin')),
    ADD COLUMN expires_at timestamptz CHECK (
        expires_at IS NULL
        OR (expires_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND expires_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK (
        updated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND updated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    );

CREATE UNIQUE INDEX promo_checks_farm_job_id_uidx
    ON promo_checks (farm_job_id)
    WHERE farm_job_id IS NOT NULL;

CREATE UNIQUE INDEX promo_checks_idempotency_key_uidx
    ON promo_checks (idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX promo_checks_active_coalesce_idx
    ON promo_checks (promo_code_id, requested_platform, requested_customer_type)
    WHERE status IN ('queued', 'running');

CREATE INDEX promo_checks_active_farm_poll_idx
    ON promo_checks (updated_at ASC)
    WHERE status IN ('queued', 'running') AND farm_job_id IS NOT NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enforce_promo_check_merchant_state() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_merchant_id uuid;
    v_archived_at timestamptz;
BEGIN
    SELECT p.merchant_id
    INTO v_merchant_id
    FROM promo_codes AS p
    WHERE p.id = NEW.promo_code_id;

    -- Let FK promo_checks_promo_code_id_fkey report missing promo codes with SQLSTATE 23503.
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    IF v_merchant_id IS NULL THEN
        RAISE EXCEPTION 'promo code must belong to a merchant before starting a check'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_merchant_required';
    END IF;

    SELECT m.archived_at
    INTO v_archived_at
    FROM merchants AS m
    WHERE m.id = v_merchant_id
    FOR KEY SHARE;

    IF v_archived_at IS NOT NULL THEN
        RAISE EXCEPTION 'cannot create or start promo check for archived merchant'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_merchant_archived';
    END IF;

    IF NEW.method IN ('api', 'cart_test') AND EXISTS (
        SELECT 1
        FROM feature_flags AS f
        WHERE f.flag = 'auto_check'
          AND NOT f.enabled
          AND (
              f.scope = 'global'
              OR (f.scope = 'merchant' AND f.scope_id = v_merchant_id)
              OR (f.scope = 'promo_code' AND f.scope_id = NEW.promo_code_id)
          )
    ) THEN
        RAISE EXCEPTION 'cannot create or start promo check while verification is disabled'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_verification_disabled';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE OR REPLACE VIEW public_offers AS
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
                AND (p.last_checked_at IS NULL OR p.verification_method = 'crowd' OR c.finished_at >= p.last_checked_at)
               THEN c.finished_at
           WHEN p.last_checked_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                AND p.last_checked_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
               THEN p.last_checked_at
       END AS effective_last_checked_at,
       CASE
           WHEN c.finished_at IS NOT NULL
                AND (p.last_checked_at IS NULL OR p.verification_method = 'crowd' OR c.finished_at >= p.last_checked_at)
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
           CASE
                WHEN (pc.result #>> '{context,platform}') IN ('unknown', 'both', 'web', 'app')
                     THEN pc.result #>> '{context,platform}'
                WHEN (pc.result #>> '{context,platform}') = 'mobile_web'
                     THEN 'web'
           END AS platform
    FROM promo_checks AS pc
    WHERE pc.promo_code_id = p.id
      AND pc.method IN ('manual', 'api', 'cart_test')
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

-- +goose Down
CREATE OR REPLACE VIEW public_offers AS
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enforce_promo_check_merchant_state() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_merchant_id uuid;
    v_archived_at timestamptz;
BEGIN
    SELECT p.merchant_id
    INTO v_merchant_id
    FROM promo_codes AS p
    WHERE p.id = NEW.promo_code_id;

    -- Let FK promo_checks_promo_code_id_fkey report missing promo codes with SQLSTATE 23503.
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    IF v_merchant_id IS NULL THEN
        RAISE EXCEPTION 'promo code must belong to a merchant before starting a check'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_merchant_required';
    END IF;

    SELECT m.archived_at
    INTO v_archived_at
    FROM merchants AS m
    WHERE m.id = v_merchant_id
    FOR KEY SHARE;

    IF v_archived_at IS NOT NULL THEN
        RAISE EXCEPTION 'cannot create or start promo check for archived merchant'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_merchant_archived';
    END IF;

    IF NEW.method = 'api' AND EXISTS (
        SELECT 1
        FROM feature_flags AS f
        WHERE f.flag = 'auto_check'
          AND NOT f.enabled
          AND (
              f.scope = 'global'
              OR (f.scope = 'merchant' AND f.scope_id = v_merchant_id)
              OR (f.scope = 'promo_code' AND f.scope_id = NEW.promo_code_id)
          )
    ) THEN
        RAISE EXCEPTION 'cannot create or start promo check while verification is disabled'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_verification_disabled';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

DROP INDEX promo_checks_active_farm_poll_idx;
DROP INDEX promo_checks_active_coalesce_idx;
DROP INDEX promo_checks_idempotency_key_uidx;
DROP INDEX promo_checks_farm_job_id_uidx;

DELETE FROM promo_checks WHERE method = 'cart_test';

ALTER TABLE promo_checks
    DROP CONSTRAINT promo_checks_method_check,
    DROP COLUMN updated_at,
    DROP COLUMN expires_at,
    DROP COLUMN priority,
    DROP COLUMN region,
    DROP COLUMN requested_customer_type,
    DROP COLUMN requested_platform,
    DROP COLUMN merchant_slug,
    DROP COLUMN idempotency_key,
    DROP COLUMN farm_job_id,
    ADD CONSTRAINT promo_checks_method_check CHECK (method IN ('manual', 'api'));

DROP INDEX merchants_slug_uidx;
ALTER TABLE merchants
    DROP COLUMN slug;
