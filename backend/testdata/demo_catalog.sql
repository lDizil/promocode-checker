BEGIN;

INSERT INTO merchants (id, name, site_url, description)
VALUES ('6336e68e-dd21-41db-96a1-e0f8e01118a1', 'Demo Food', 'https://food.example', 'Локальные данные для примера')
ON CONFLICT (id) DO NOTHING;

INSERT INTO promo_codes (id, merchant_id, code, category, benefit_kind, benefit_value,
                         customer_type, platform, min_order_minor, min_order_currency, target_url, publication_status)
VALUES ('50f3288e-21bc-49ef-876c-84b41028c081', '6336e68e-dd21-41db-96a1-e0f8e01118a1', 'DEMO10',
        'food', 'percent', 10, 'new', 'web', 100000, 'RUB', 'https://food.example/demo10', 'published')
ON CONFLICT (id) DO NOTHING;

INSERT INTO promo_codes (id, merchant_id, code, category, benefit_kind, publication_status)
VALUES ('6db865f7-3193-4381-830c-62f6f90e4a77', '6336e68e-dd21-41db-96a1-e0f8e01118a1', 'DEMOSHIP',
        'food', 'free_shipping', 'published')
ON CONFLICT (id) DO NOTHING;

WITH check_clock AS MATERIALIZED (SELECT clock_timestamp() AS checked_at)
INSERT INTO promo_checks (id, promo_code_id, method, status, result, started_at, finished_at)
SELECT '350f4fdc-b212-48cf-9308-6123952b8a95'::uuid, '50f3288e-21bc-49ef-876c-84b41028c081'::uuid,
       'manual', 'applied', '{"context":{"customer_type":"new","platform":"web"},"discount_minor":10000,"currency":"RUB"}'::jsonb,
       checked_at, checked_at
FROM check_clock
ON CONFLICT (id) DO NOTHING;

COMMIT;
