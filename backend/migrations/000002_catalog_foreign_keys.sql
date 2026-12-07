-- +goose Up
ALTER TABLE promo_codes
    ADD CONSTRAINT promo_codes_merchant_id_fkey
    FOREIGN KEY (merchant_id) REFERENCES merchants (id) ON DELETE RESTRICT;

ALTER TABLE promo_checks
    ADD CONSTRAINT promo_checks_promo_code_id_fkey
    FOREIGN KEY (promo_code_id) REFERENCES promo_codes (id) ON DELETE RESTRICT;

-- +goose Down
ALTER TABLE promo_checks DROP CONSTRAINT promo_checks_promo_code_id_fkey;
ALTER TABLE promo_codes DROP CONSTRAINT promo_codes_merchant_id_fkey;
