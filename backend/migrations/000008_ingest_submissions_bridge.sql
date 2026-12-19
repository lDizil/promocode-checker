-- +goose Up
ALTER TABLE promo_submissions
    ADD COLUMN source_adapter text
        CHECK (source_adapter IS NULL OR source_adapter IN ('telegram_channel', 'official_page', 'community_feed', 'user_submission', 'partner_api')),
    ADD COLUMN source_key text
        CHECK (source_key IS NULL OR btrim(source_key) <> ''),
    ADD COLUMN external_id text
        CHECK (external_id IS NULL OR btrim(external_id) <> ''),
    ADD COLUMN ingest_source_kind text
        CHECK (ingest_source_kind IS NULL OR ingest_source_kind IN ('partner_api', 'official_page', 'partner_channel', 'user_submission', 'user_forward')),
    ADD COLUMN ingest_source_name text
        CHECK (ingest_source_name IS NULL OR btrim(ingest_source_name) <> ''),
    ADD COLUMN change_hash text
        CHECK (change_hash IS NULL OR btrim(change_hash) <> ''),
    ADD COLUMN raw_excerpt text
        CHECK (raw_excerpt IS NULL OR btrim(raw_excerpt) <> ''),
    ADD COLUMN source_seen_at timestamptz CHECK (
        source_seen_at IS NULL
        OR (source_seen_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND source_seen_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    ADD CONSTRAINT promo_submissions_source_identity_complete CHECK (
        (source_adapter IS NULL) = (source_key IS NULL)
        AND (source_key IS NULL) = (external_id IS NULL)
    );

CREATE UNIQUE INDEX promo_submissions_source_identity_uidx
    ON promo_submissions (source_adapter, source_key, external_id)
    WHERE source_adapter IS NOT NULL;

CREATE INDEX promo_submissions_source_key_idx
    ON promo_submissions (source_adapter, source_key)
    WHERE source_adapter IS NOT NULL;

-- +goose Down
DROP INDEX promo_submissions_source_key_idx;
DROP INDEX promo_submissions_source_identity_uidx;

ALTER TABLE promo_submissions
    DROP CONSTRAINT promo_submissions_source_identity_complete,
    DROP COLUMN source_seen_at,
    DROP COLUMN raw_excerpt,
    DROP COLUMN change_hash,
    DROP COLUMN ingest_source_name,
    DROP COLUMN ingest_source_kind,
    DROP COLUMN external_id,
    DROP COLUMN source_key,
    DROP COLUMN source_adapter;
