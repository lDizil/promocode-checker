-- +goose Up
CREATE INDEX promo_checks_guest_active_idx
    ON promo_checks (guest_session_id)
    WHERE status IN ('queued', 'running') AND guest_session_id IS NOT NULL;

CREATE INDEX promo_checks_guest_daily_idx
    ON promo_checks (guest_session_id, created_at DESC)
    WHERE guest_session_id IS NOT NULL;

CREATE INDEX promo_codes_merchant_upper_code_idx
    ON promo_codes (merchant_id, upper(btrim(code)))
    WHERE merchant_id IS NOT NULL AND code IS NOT NULL;

CREATE INDEX promo_codes_recheck_due_idx
    ON promo_codes (merchant_id, last_checked_at ASC NULLS FIRST, verification_score DESC NULLS LAST, id ASC)
    WHERE publication_status = 'published'
      AND offer_type = 'promo_code'
      AND lifecycle IN ('active', 'changed')
      AND NOT is_personal
      AND NOT is_one_time
      AND code IS NOT NULL;

-- +goose Down
DROP INDEX promo_codes_recheck_due_idx;
DROP INDEX promo_codes_merchant_upper_code_idx;
DROP INDEX promo_checks_guest_daily_idx;
DROP INDEX promo_checks_guest_active_idx;
