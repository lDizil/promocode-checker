-- +goose Up
CREATE TABLE guest_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE,
    prev_token_hash bytea,
    prev_token_expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    token_rotated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL,
    CONSTRAINT guest_sessions_token_hash_len CHECK (octet_length(token_hash) = 32),
    CONSTRAINT guest_sessions_prev_token_hash_len CHECK (
        prev_token_hash IS NULL OR octet_length(prev_token_hash) = 32
    ),
    CONSTRAINT guest_sessions_prev_token_pair CHECK (
        (prev_token_hash IS NULL) = (prev_token_expires_at IS NULL)
    ),
    CONSTRAINT guest_sessions_prev_token_distinct CHECK (
        prev_token_hash IS NULL OR prev_token_hash <> token_hash
    ),
    CONSTRAINT guest_sessions_created_at_valid_range CHECK (
        created_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND created_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_last_seen_at_valid_range CHECK (
        last_seen_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND last_seen_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_token_rotated_at_valid_range CHECK (
        token_rotated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND token_rotated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_expires_at_valid_range CHECK (
        expires_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND expires_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_prev_expires_at_valid_range CHECK (
        prev_token_expires_at IS NULL OR (
            prev_token_expires_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
            AND prev_token_expires_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
        )
    ),
    CONSTRAINT guest_sessions_expires_after_created CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX guest_sessions_prev_token_hash_uidx
    ON guest_sessions (prev_token_hash)
    WHERE prev_token_hash IS NOT NULL;

CREATE INDEX guest_sessions_expires_at_idx ON guest_sessions (expires_at);

ALTER TABLE promo_codes
    ADD COLUMN submitted_by_guest_session_id uuid,
    ADD CONSTRAINT promo_codes_submitted_by_guest_session_id_fkey
        FOREIGN KEY (submitted_by_guest_session_id) REFERENCES guest_sessions (id) ON DELETE SET NULL;

CREATE INDEX promo_codes_submitted_guest_idx
    ON promo_codes (submitted_by_guest_session_id, id)
    WHERE submitted_by_guest_session_id IS NOT NULL;

ALTER TABLE promo_checks
    ADD COLUMN guest_session_id uuid,
    ADD CONSTRAINT promo_checks_guest_session_id_fkey
        FOREIGN KEY (guest_session_id) REFERENCES guest_sessions (id) ON DELETE SET NULL;

CREATE INDEX promo_checks_guest_session_idx
    ON promo_checks (guest_session_id, created_at DESC)
    WHERE guest_session_id IS NOT NULL;

-- +goose Down
DROP INDEX promo_checks_guest_session_idx;
ALTER TABLE promo_checks
    DROP CONSTRAINT promo_checks_guest_session_id_fkey,
    DROP COLUMN guest_session_id;

DROP INDEX promo_codes_submitted_guest_idx;
ALTER TABLE promo_codes
    DROP CONSTRAINT promo_codes_submitted_by_guest_session_id_fkey,
    DROP COLUMN submitted_by_guest_session_id;

DROP INDEX guest_sessions_expires_at_idx;
DROP INDEX guest_sessions_prev_token_hash_uidx;
DROP TABLE guest_sessions;
