-- +goose Up
CREATE TABLE promo_submissions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL,
    merchant_id uuid REFERENCES merchants (id) ON DELETE RESTRICT,
    submitted_merchant_name text NOT NULL CHECK (btrim(submitted_merchant_name) <> ''),
    code text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{3,32}$'),
    benefit_note text NOT NULL CHECK (btrim(benefit_note) <> ''),
    first_order_only boolean NOT NULL DEFAULT false,
    min_order_minor bigint CHECK (min_order_minor IS NULL OR min_order_minor >= 0),
    categories_note text CHECK (categories_note IS NULL OR btrim(categories_note) <> ''),
    app_only boolean NOT NULL DEFAULT false,
    expires_at timestamptz CHECK (
        expires_at IS NULL
        OR (expires_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND expires_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    source_kind text NOT NULL CHECK (source_kind IN ('telegram', 'email', 'site', 'blogger', 'other')),
    source_url text CHECK (source_url IS NULL OR source_url ~* '^https?://[^/?#[:space:]]+($|[/?#])'),
    self_checked boolean NOT NULL,
    not_personal boolean NOT NULL CHECK (not_personal),
    is_personal_suspected boolean NOT NULL DEFAULT false,
    personal_flag_reason text CHECK (personal_flag_reason IS NULL OR btrim(personal_flag_reason) <> ''),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'published', 'rejected')),
    rejection_reason text CHECK (rejection_reason IS NULL OR btrim(rejection_reason) <> ''),
    promo_code_id uuid REFERENCES promo_codes (id) ON DELETE RESTRICT,
    moderated_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    moderated_by_subject text CHECK (moderated_by_subject IS NULL OR btrim(moderated_by_subject) <> ''),
    moderated_at timestamptz CHECK (
        moderated_at IS NULL
        OR (moderated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00' AND moderated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00')
    ),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT promo_submissions_created_at_valid_range CHECK (
        created_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND created_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT promo_submissions_personal_flag_consistency CHECK (
        (NOT is_personal_suspected AND personal_flag_reason IS NULL)
        OR (is_personal_suspected AND personal_flag_reason IS NOT NULL)
    ),
    CONSTRAINT promo_submissions_moderation_consistency CHECK (
        (status = 'pending' AND promo_code_id IS NULL AND rejection_reason IS NULL AND moderated_at IS NULL)
        OR (status = 'published' AND promo_code_id IS NOT NULL AND merchant_id IS NOT NULL AND rejection_reason IS NULL AND moderated_at IS NOT NULL)
        OR (status = 'rejected' AND promo_code_id IS NULL AND rejection_reason IS NOT NULL AND moderated_at IS NOT NULL)
    )
);

CREATE INDEX promo_submissions_guest_created_idx
    ON promo_submissions (guest_session_id, created_at DESC)
    WHERE guest_session_id IS NOT NULL;

CREATE INDEX promo_submissions_pending_created_idx
    ON promo_submissions (created_at ASC, id ASC)
    WHERE status = 'pending';

CREATE INDEX promo_submissions_status_created_idx
    ON promo_submissions (status, created_at DESC, id DESC);

CREATE INDEX promo_submissions_merchant_idx
    ON promo_submissions (merchant_id)
    WHERE merchant_id IS NOT NULL;

-- +goose Down
DROP INDEX promo_submissions_merchant_idx;
DROP INDEX promo_submissions_status_created_idx;
DROP INDEX promo_submissions_pending_created_idx;
DROP INDEX promo_submissions_guest_created_idx;
DROP TABLE promo_submissions;
