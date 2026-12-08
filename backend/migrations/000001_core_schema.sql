-- +goose Up
CREATE TABLE merchants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (btrim(name) <> ''),
    site_url text NOT NULL,
    description text,
    CONSTRAINT merchants_site_url_http CHECK (site_url ~* '^https?://[^/?#[:space:]]+($|[/?#])')
);

CREATE TABLE promo_codes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id uuid,
    submitted_merchant_name text,
    code text NOT NULL CHECK (btrim(code) <> ''),
    category text CHECK (btrim(category) <> ''),
    benefit_kind text CHECK (benefit_kind IN ('percent', 'fixed', 'free_shipping')),
    benefit_value numeric,
    currency text CHECK (currency ~ '^[A-Z]{3}$'),
    valid_from timestamptz,
    valid_until timestamptz,
    customer_type text NOT NULL DEFAULT 'unknown'
        CHECK (customer_type IN ('unknown', 'all', 'new', 'existing')),
    platform text NOT NULL DEFAULT 'unknown'
        CHECK (platform IN ('unknown', 'both', 'web', 'app')),
    min_order_minor bigint CHECK (min_order_minor >= 0),
    min_order_currency text CHECK (min_order_currency ~ '^[A-Z]{3}$'),
    include_products text[],
    exclude_products text[],
    target_url text,
    source_url text,
    publication_status text NOT NULL DEFAULT 'pending'
        CHECK (publication_status IN ('check_only', 'pending', 'published', 'rejected')),
    terms_updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT promo_codes_merchant_id_fkey FOREIGN KEY (merchant_id) REFERENCES merchants (id) ON DELETE RESTRICT,
    CONSTRAINT promo_codes_target_url_http CHECK (target_url ~* '^https?://[^/?#[:space:]]+($|[/?#])'),
    CONSTRAINT promo_codes_source_url_http CHECK (source_url ~* '^https?://[^/?#[:space:]]+($|[/?#])'),
    CONSTRAINT promo_codes_merchant_present CHECK (
        merchant_id IS NOT NULL OR (
            publication_status IN ('pending', 'rejected')
            AND submitted_merchant_name IS NOT NULL AND btrim(submitted_merchant_name) <> ''
        )
    ),
    CONSTRAINT promo_codes_publishable CHECK (
        publication_status <> 'published' OR (category IS NOT NULL AND benefit_kind IS NOT NULL)
    ),
    CONSTRAINT promo_codes_valid_period CHECK (valid_until >= valid_from),
    CONSTRAINT promo_codes_min_order_currency CHECK ((min_order_minor IS NULL) = (min_order_currency IS NULL)),
    CONSTRAINT promo_codes_benefit_matches_kind CHECK (
        CASE benefit_kind
            WHEN 'percent' THEN benefit_value IS NOT NULL AND benefit_value > 0 AND benefit_value <= 100
                AND currency IS NULL
            WHEN 'fixed' THEN benefit_value IS NOT NULL AND benefit_value > 0 AND benefit_value < 'Infinity'::numeric
                AND currency IS NOT NULL
            ELSE benefit_value IS NULL AND currency IS NULL
        END
    )
);

CREATE INDEX promo_codes_merchant_code_idx ON promo_codes (merchant_id, code);
CREATE INDEX promo_codes_published_category_idx ON promo_codes (category) WHERE publication_status = 'published';

CREATE TABLE promo_checks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    promo_code_id uuid NOT NULL,
    method text NOT NULL CHECK (method IN ('manual', 'api')),
    status text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'running', 'applied', 'rejected', 'inconclusive')),
    result jsonb CHECK (jsonb_typeof(result) = 'object'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    CONSTRAINT promo_checks_promo_code_id_fkey FOREIGN KEY (promo_code_id) REFERENCES promo_codes (id) ON DELETE RESTRICT,
    CONSTRAINT promo_checks_start_time CHECK (
        (status <> 'queued' OR started_at IS NULL)
        AND (status NOT IN ('running', 'applied', 'rejected') OR started_at IS NOT NULL)
    ),
    CONSTRAINT promo_checks_final_result CHECK (
        (status IN ('applied', 'rejected', 'inconclusive')) = (finished_at IS NOT NULL AND result IS NOT NULL)
        AND ((finished_at IS NULL) = (result IS NULL))
    ),
    CONSTRAINT promo_checks_finished_after_start CHECK (finished_at >= started_at),
    CONSTRAINT promo_checks_manual_is_final CHECK (method <> 'manual' OR finished_at IS NOT NULL)
);

CREATE INDEX promo_checks_promo_history_idx ON promo_checks (promo_code_id, finished_at DESC);
CREATE INDEX promo_checks_queue_idx ON promo_checks (created_at) WHERE status = 'queued';

CREATE TABLE feature_flags (
    scope text NOT NULL CHECK (scope IN ('global', 'merchant', 'promo_code')),
    scope_id uuid,
    flag text NOT NULL CHECK (flag IN ('visible', 'check_button', 'auto_check')),
    enabled boolean NOT NULL,
    UNIQUE NULLS NOT DISTINCT (scope, scope_id, flag),
    CHECK ((scope = 'global') = (scope_id IS NULL))
);

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    auth_subject text NOT NULL UNIQUE CHECK (btrim(auth_subject) <> ''),
    role text NOT NULL CHECK (role IN ('editor', 'admin'))
);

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

-- +goose Down
DROP VIEW public_promo_codes;
DROP VIEW public_merchants;
DROP TABLE users;
DROP TABLE feature_flags;
DROP TABLE promo_checks;
DROP TABLE promo_codes;
DROP TABLE merchants;
