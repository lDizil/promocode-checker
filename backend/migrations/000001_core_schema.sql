-- +goose Up
CREATE TABLE merchants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (btrim(name) <> ''),
    site_url text NOT NULL CHECK (btrim(site_url) <> ''),
    description text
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
    terms_updated_at timestamptz NOT NULL DEFAULT now(),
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
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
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

-- +goose Down
DROP TABLE users;
DROP TABLE feature_flags;
DROP TABLE promo_checks;
DROP TABLE promo_codes;
DROP TABLE merchants;
