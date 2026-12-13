-- +goose Up
ALTER TABLE promo_codes
    ADD COLUMN source_adapter text
        CHECK (source_adapter IS NULL OR source_adapter IN ('telegram_channel', 'official_page', 'community_feed', 'user_submission', 'partner_api')),
    ADD COLUMN source_key text
        CHECK (source_key IS NULL OR btrim(source_key) <> ''),
    ADD COLUMN external_id text
        CHECK (external_id IS NULL OR btrim(external_id) <> ''),
    ADD COLUMN raw_excerpt text
        CHECK (raw_excerpt IS NULL OR btrim(raw_excerpt) <> ''),
    ADD CONSTRAINT promo_codes_source_identity_complete CHECK (
        (source_adapter IS NULL) = (source_key IS NULL)
        AND (source_key IS NULL) = (external_id IS NULL)
    );

CREATE UNIQUE INDEX promo_codes_source_identity_idx
    ON promo_codes (source_adapter, source_key, external_id)
    WHERE source_adapter IS NOT NULL;

CREATE INDEX promo_codes_source_key_idx
    ON promo_codes (source_adapter, source_key)
    WHERE source_adapter IS NOT NULL;

CREATE TABLE ingest_sources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    adapter_kind text NOT NULL
        CHECK (adapter_kind IN ('telegram_channel', 'official_page', 'community_feed', 'partner_api')),
    source_key text NOT NULL CHECK (btrim(source_key) <> ''),
    source_name text NOT NULL CHECK (btrim(source_name) <> ''),
    source_url text NOT NULL
        CHECK (source_url ~* '^https?://[^/?#[:space:]]+($|[/?#])'),
    merchant_id uuid REFERENCES merchants (id) ON DELETE RESTRICT,
    last_change_hash text CHECK (last_change_hash IS NULL OR btrim(last_change_hash) <> ''),
    last_cursor text CHECK (last_cursor IS NULL OR btrim(last_cursor) <> ''),
    raw_excerpt text CHECK (raw_excerpt IS NULL OR btrim(raw_excerpt) <> ''),
    last_status text NOT NULL DEFAULT 'pending'
        CHECK (last_status IN ('pending', 'ok', 'unchanged', 'blocked', 'error')),
    last_error text CHECK (last_error IS NULL OR btrim(last_error) <> ''),
    last_seen_at timestamptz CHECK (
        last_seen_at IS NULL
        OR (last_seen_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND last_seen_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    terms_updated_at timestamptz CHECK (
        terms_updated_at IS NULL
        OR (terms_updated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND terms_updated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT ingest_sources_identity_unique UNIQUE (adapter_kind, source_key)
);

CREATE TABLE ingest_source_changes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ingest_source_id uuid NOT NULL REFERENCES ingest_sources (id) ON DELETE RESTRICT,
    event_type text NOT NULL
        CHECK (event_type IN ('baseline', 'terms_changed', 'blocked', 'error')),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    previous_hash text CHECK (previous_hash IS NULL OR btrim(previous_hash) <> ''),
    new_hash text CHECK (new_hash IS NULL OR btrim(new_hash) <> ''),
    excerpt text CHECK (excerpt IS NULL OR btrim(excerpt) <> ''),
    details text CHECK (details IS NULL OR btrim(details) <> ''),
    CONSTRAINT ingest_source_changes_occurred_at_valid_range CHECK (
        occurred_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND occurred_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    )
);

CREATE INDEX ingest_source_changes_source_occurred_idx
    ON ingest_source_changes (ingest_source_id, occurred_at DESC, id DESC);

-- +goose Down
DROP INDEX ingest_source_changes_source_occurred_idx;
DROP TABLE ingest_source_changes;
DROP TABLE ingest_sources;

DROP INDEX promo_codes_source_key_idx;
DROP INDEX promo_codes_source_identity_idx;

ALTER TABLE promo_codes
    DROP CONSTRAINT promo_codes_source_identity_complete,
    DROP COLUMN raw_excerpt,
    DROP COLUMN external_id,
    DROP COLUMN source_key,
    DROP COLUMN source_adapter;
