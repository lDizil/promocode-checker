-- +goose Up
ALTER TABLE merchants
    ADD COLUMN archived_at timestamptz
        CONSTRAINT merchants_archived_at_valid_range CHECK (
            archived_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
            AND archived_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
        );

CREATE INDEX merchants_archived_at_idx ON merchants (archived_at) WHERE archived_at IS NOT NULL;

CREATE OR REPLACE VIEW public_merchants AS
SELECT m.id, m.name, m.site_url, m.description,
       NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag IN ('check_button', 'auto_check') AND NOT f.enabled
             AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
       ) AS verification_enabled
FROM merchants AS m
WHERE m.archived_at IS NULL
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
  );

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
           WHERE f.flag IN ('check_button', 'auto_check') AND NOT f.enabled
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

-- +goose StatementBegin
CREATE FUNCTION enforce_promo_check_merchant_state() RETURNS trigger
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
        WHERE f.flag IN ('check_button', 'auto_check')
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

CREATE TRIGGER promo_checks_enforce_merchant_state_insert
    BEFORE INSERT ON promo_checks
    FOR EACH ROW
    EXECUTE FUNCTION enforce_promo_check_merchant_state();

CREATE TRIGGER promo_checks_enforce_merchant_state_start
    BEFORE UPDATE OF status ON promo_checks
    FOR EACH ROW
    WHEN (OLD.status = 'queued' AND NEW.status IN ('running', 'applied', 'rejected'))
    EXECUTE FUNCTION enforce_promo_check_merchant_state();

-- +goose Down
DROP TRIGGER promo_checks_enforce_merchant_state_start ON promo_checks;
DROP TRIGGER promo_checks_enforce_merchant_state_insert ON promo_checks;
DROP FUNCTION enforce_promo_check_merchant_state();

DROP VIEW public_promo_codes;
DROP VIEW public_merchants;

CREATE VIEW public_merchants AS
SELECT m.id, m.name, m.site_url, m.description
FROM merchants AS m
WHERE NOT EXISTS (
    SELECT 1
    FROM feature_flags AS f
    WHERE f.flag = 'visible' AND NOT f.enabled
      AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
);

CREATE VIEW public_promo_codes AS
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
       c.customer_type AS check_customer_type, c.platform AS check_platform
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

DROP INDEX merchants_archived_at_idx;
ALTER TABLE merchants DROP COLUMN archived_at;
