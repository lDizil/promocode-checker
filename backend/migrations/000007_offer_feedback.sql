-- +goose Up
CREATE TABLE promo_feedback (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    promo_code_id uuid NOT NULL,
    guest_session_id uuid,
    verdict text NOT NULL CHECK (verdict IN ('worked', 'failed')),
    reason text CHECK (
        reason IS NULL OR reason IN (
            'expired', 'min_order', 'products', 'new_customers',
            'not_stackable', 'smaller_discount', 'offer_ended',
            'card_rejected', 'ineligible', 'region_unavailable', 'other'
        )
    ),
    comment text CHECK (comment IS NULL OR char_length(comment) <= 200),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT promo_feedback_promo_code_id_fkey FOREIGN KEY (promo_code_id) REFERENCES promo_codes (id) ON DELETE RESTRICT,
    CONSTRAINT promo_feedback_guest_session_id_fkey FOREIGN KEY (guest_session_id) REFERENCES guest_sessions (id) ON DELETE SET NULL,
    CONSTRAINT promo_feedback_created_at_valid_range CHECK (
        created_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND created_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT promo_feedback_updated_at_valid_range CHECK (
        updated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND updated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT promo_feedback_updated_after_created CHECK (updated_at >= created_at),
    CONSTRAINT promo_feedback_verdict_reason CHECK (
        (verdict = 'worked' AND reason IS NULL AND comment IS NULL)
        OR (verdict = 'failed' AND reason IS NOT NULL AND (reason = 'other' OR comment IS NULL))
    )
);

CREATE UNIQUE INDEX promo_feedback_promo_guest_uidx
    ON promo_feedback (promo_code_id, guest_session_id)
    WHERE guest_session_id IS NOT NULL;

CREATE INDEX promo_feedback_recent_idx
    ON promo_feedback (promo_code_id, updated_at DESC);

-- +goose Down
DROP INDEX promo_feedback_recent_idx;
DROP INDEX promo_feedback_promo_guest_uidx;
DROP TABLE promo_feedback;
