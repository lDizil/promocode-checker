-- +goose Up
-- +goose StatementBegin
CREATE TABLE nodes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL UNIQUE CHECK (btrim(name) <> ''),
    node_type text NOT NULL CHECK (node_type IN ('web', 'android')),
    status text NOT NULL DEFAULT 'online' CHECK (status IN ('online', 'draining', 'offline')),
    version text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    last_heartbeat_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE devices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    node_id uuid NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    external_id text NOT NULL CHECK (btrim(external_id) <> ''),
    platform text NOT NULL CHECK (platform IN ('web', 'mobile_web', 'app')),
    is_physical boolean NOT NULL DEFAULT false,
    os_version text NOT NULL DEFAULT '',
    installed_apps text[] NOT NULL DEFAULT '{}',
    slot_status text NOT NULL DEFAULT 'idle' CHECK (slot_status IN ('idle', 'busy', 'offline')),
    rotation_status text NOT NULL DEFAULT 'active' CHECK (rotation_status IN ('active', 'draining', 'disabled')),
    battery_pct integer CHECK (battery_pct IS NULL OR (battery_pct >= 0 AND battery_pct <= 100)),
    temp_c real,
    last_heartbeat_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (node_id, external_id)
);

CREATE TABLE proxies (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    label text NOT NULL UNIQUE CHECK (btrim(label) <> ''),
    scheme text NOT NULL CHECK (scheme IN ('http', 'https', 'socks5')),
    endpoint text NOT NULL CHECK (btrim(endpoint) <> ''),
    auth_encrypted bytea,
    region text NOT NULL DEFAULT 'RU-MOW' CHECK (btrim(region) <> ''),
    health_status text NOT NULL DEFAULT 'healthy' CHECK (health_status IN ('healthy', 'degraded', 'disabled')),
    fail_count integer NOT NULL DEFAULT 0 CHECK (fail_count >= 0),
    cooldown_until timestamptz,
    last_checked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE adapters (
    merchant_slug text PRIMARY KEY CHECK (btrim(merchant_slug) <> ''),
    display_name text NOT NULL CHECK (btrim(display_name) <> ''),
    platforms text[] NOT NULL CHECK (
        cardinality(platforms) > 0
        AND platforms <@ ARRAY['web', 'mobile_web', 'app']::text[]
    ),
    enabled boolean NOT NULL DEFAULT true,
    max_rps double precision NOT NULL DEFAULT 0.2 CHECK (max_rps > 0),
    cooldown_sec integer NOT NULL DEFAULT 300 CHECK (cooldown_sec >= 0),
    circuit_failure_threshold integer NOT NULL DEFAULT 3 CHECK (circuit_failure_threshold >= 1),
    circuit_state text NOT NULL DEFAULT 'closed' CHECK (circuit_state IN ('closed', 'open', 'half_open')),
    circuit_failures integer NOT NULL DEFAULT 0 CHECK (circuit_failures >= 0),
    circuit_open_until timestamptz,
    last_dispatch_at timestamptz,
    config_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_slug text NOT NULL REFERENCES adapters(merchant_slug) ON DELETE RESTRICT,
    platform text NOT NULL CHECK (platform IN ('web', 'mobile_web', 'app')),
    customer_type text NOT NULL DEFAULT 'existing' CHECK (customer_type IN ('all', 'new', 'existing')),
    region text NOT NULL DEFAULT 'RU-MOW' CHECK (btrim(region) <> ''),
    account_label text NOT NULL CHECK (btrim(account_label) <> ''),
    auth_state_encrypted bytea NOT NULL CHECK (octet_length(auth_state_encrypted) > 0),
    proxy_id uuid REFERENCES proxies(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'ready' CHECK (status IN ('ready', 'busy', 'cooldown', 'needs_reauth', 'banned', 'disabled')),
    cooldown_until timestamptz,
    last_used_at timestamptz,
    fail_streak integer NOT NULL DEFAULT 0 CHECK (fail_streak >= 0),
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (merchant_slug, account_label)
);

CREATE TABLE farm_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    idempotency_key text NOT NULL UNIQUE CHECK (btrim(idempotency_key) <> ''),
    merchant_slug text NOT NULL REFERENCES adapters(merchant_slug) ON DELETE RESTRICT,
    code text NOT NULL CHECK (btrim(code) <> ''),
    platform text NOT NULL CHECK (platform IN ('web', 'mobile_web', 'app')),
    customer_type text NOT NULL DEFAULT 'all' CHECK (customer_type IN ('all', 'new', 'existing')),
    region text NOT NULL DEFAULT 'RU-MOW' CHECK (btrim(region) <> ''),
    basket_hint jsonb,
    priority text NOT NULL DEFAULT 'user_request' CHECK (priority IN ('user_request', 'scheduled', 'admin')),
    timeout_sec integer NOT NULL DEFAULT 90 CHECK (timeout_sec BETWEEN 15 AND 300),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'completed', 'failed', 'cancelled')),
    outcome text CHECK (outcome IS NULL OR outcome IN ('applied', 'rejected', 'inconclusive')),
    discount_minor bigint,
    currency text,
    discount_percent double precision,
    applied_conditions_note text,
    reject_reason text CHECK (
        reject_reason IS NULL OR reject_reason IN (
            'expired',
            'min_order',
            'products',
            'new_customers',
            'not_stackable',
            'smaller_discount',
            'region_unavailable',
            'other'
        )
    ),
    raw_reason text,
    inconclusive_reason text CHECK (
        inconclusive_reason IS NULL OR inconclusive_reason IN (
            'captcha',
            'session_banned',
            'needs_reauth',
            'no_healthy_session',
            'timeout',
            'shop_unavailable',
            'cancelled',
            'internal_error'
        )
    ),
    assigned_node_id uuid REFERENCES nodes(id) ON DELETE SET NULL,
    assigned_device_id uuid REFERENCES devices(id) ON DELETE SET NULL,
    assigned_session_id uuid REFERENCES sessions(id) ON DELETE SET NULL,
    lease_expires_at timestamptz,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts integer NOT NULL DEFAULT 2 CHECK (max_attempts >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE farm_job_artifacts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id uuid NOT NULL REFERENCES farm_jobs(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('screenshot', 'html', 'ui_dump', 'log')),
    content_type text NOT NULL CHECK (btrim(content_type) <> ''),
    data bytea NOT NULL,
    meta_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX nodes_status_heartbeat_idx ON nodes (status, last_heartbeat_at);
CREATE INDEX devices_node_platform_active_idx ON devices (node_id, platform) WHERE rotation_status = 'active';
CREATE INDEX sessions_dispatch_idx ON sessions (merchant_slug, platform, status, last_used_at ASC NULLS FIRST);
CREATE INDEX sessions_cooldown_idx ON sessions (cooldown_until) WHERE status = 'cooldown';
CREATE INDEX farm_jobs_queue_idx ON farm_jobs (status, created_at ASC) WHERE status = 'queued';
CREATE INDEX farm_jobs_lease_idx ON farm_jobs (lease_expires_at) WHERE status = 'running';
CREATE INDEX farm_jobs_merchant_created_idx ON farm_jobs (merchant_slug, created_at DESC);
CREATE INDEX farm_job_artifacts_job_idx ON farm_job_artifacts (job_id, created_at ASC);

INSERT INTO adapters (merchant_slug, display_name, platforms, enabled, max_rps, cooldown_sec)
VALUES
    ('yandex-lavka', 'Яндекс Лавка', ARRAY['web', 'mobile_web'], true, 0.2, 300),
    ('kuper', 'Купер', ARRAY['web', 'mobile_web'], true, 0.2, 300)
ON CONFLICT (merchant_slug) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS farm_job_artifacts;
DROP TABLE IF EXISTS farm_jobs;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS adapters;
DROP TABLE IF EXISTS proxies;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS nodes;
-- +goose StatementEnd
