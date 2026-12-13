BEGIN;

INSERT INTO merchants (id, name, site_url, description, category, featured, how_to_apply)
VALUES
    ('6336e68e-dd21-41db-96a1-e0f8e01118a1', 'Demo Food', 'https://food.example', 'Локальные данные для примера',
     'food', true, ARRAY['Соберите корзину в приложении или на сайте', 'Введите промокод перед оплатой']),
    ('6336e68e-dd21-41db-96a1-e0f8e01118a2', 'Demo Market', 'https://market.example', 'Маркетплейс с акциями и кешбэком',
     'marketplaces', true, ARRAY['Добавьте подходящие товары в корзину', 'Проверьте начисление кешбэка до оплаты']),
    ('6336e68e-dd21-41db-96a1-e0f8e01118a3', 'Demo Cloud', 'https://cloud.example', 'Облачная платформа в РФ',
     'free/cloud', true, ARRAY['Создайте новый платёжный аккаунт', 'Привяжите карту РФ и активируйте грант']),
    ('6336e68e-dd21-41db-96a1-e0f8e01118a4', 'Demo Global Cloud', 'https://global-cloud.example', 'Зарубежная облачная платформа',
     'free/cloud', false, NULL),
    ('6336e68e-dd21-41db-96a1-e0f8e01118a5', 'Demo Dev Tools', 'https://devtools.example', 'Инструменты для разработчиков и студентов',
     'free/students', true, ARRAY['Подтвердите статус студента или учебную почту'])
ON CONFLICT (id) DO NOTHING;

-- Existing promo_code seeds preserved with identical IDs and v1 fields.
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, code, category, benefit_kind, benefit_value,
    customer_type, platform, min_order_minor, min_order_currency, target_url,
    source_kind, source_name, source_url, source_seen_at,
    ad_advertiser, ad_inn, ad_erid,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d, fail_reasons,
    publication_status, lifecycle
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c081', '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    'promo_code', 'Скидка 10% на первый заказ', 'DEMO10',
    'food', 'percent', 10, 'new', 'web', 100000, 'RUB', 'https://food.example/demo10',
    'partner_api', 'Admitad', 'https://food.example/promos', clock_timestamp() - interval '3 hours',
    'ООО «Демо Фуд»', '7701234567', '2VtzqDEMO10',
    86, 'manual', clock_timestamp() - interval '1 hour', 41, 6, '{"только первый заказ": 4, "сумма меньше 1 000 ₽": 2}'::jsonb,
    'published', 'active'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, code, category, benefit_kind,
    customer_type, platform, source_kind, source_name, source_seen_at,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d,
    publication_status, lifecycle
)
VALUES (
    '6db865f7-3193-4381-830c-62f6f90e4a77', '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    'promo_code', 'Бесплатная доставка', 'DEMOSHIP',
    'food', 'free_shipping', 'unknown', 'unknown',
    'official_page', 'Сайт магазина', clock_timestamp() - interval '4 hours',
    72, 'manual', clock_timestamp() - interval '90 minutes', 18, 4,
    'published', 'active'
)
ON CONFLICT (id) DO NOTHING;

-- Sale offer (no promo code).
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, description_short, mechanic_text, code, category,
    benefit_kind, benefit_value, benefit_label,
    customer_type, platform, stackable_with, target_url,
    source_kind, source_name, source_url, source_seen_at,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d,
    publication_status, lifecycle
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c082', '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    'sale', 'Две позиции по цене одной по вторникам',
    'Автоматическая акция на молочные продукты по вторникам',
    'Скидка применится автоматически при добавлении двух товаров', NULL, 'food',
    'fixed', 0, '2 по цене 1',
    'all', 'both', ARRAY['баллы лояльности'], 'https://food.example/tuesday',
    'official_page', 'Demo Food', 'https://food.example/tuesday', clock_timestamp() - interval '6 hours',
    74, 'manual', clock_timestamp() - interval '3 hours', 12, 3,
    'published', 'active'
)
ON CONFLICT (id) DO NOTHING;

-- Cashback offer.
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, mechanic_text, category,
    benefit_kind, benefit_value,
    customer_type, platform, min_order_minor, min_order_currency, stackable_with, target_url,
    source_kind, source_name, source_seen_at,
    ad_advertiser, ad_inn, ad_erid,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d,
    publication_status, lifecycle
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c083', '6336e68e-dd21-41db-96a1-e0f8e01118a2',
    'cashback', 'Кешбэк 10% баллами на товары для дома',
    'Баллы начисляются через 14 дней после получения заказа', 'marketplaces',
    'percent', 10,
    'all', 'both', 250000, 'RUB', '{}', 'https://market.example/cashback',
    'partner_api', 'Adv.Cake', clock_timestamp() - interval '5 hours',
    'ООО «Демо Маркет»', '7704217370', '2VtzqMARKET10',
    79, 'api', clock_timestamp() - interval '40 minutes', 22, 5,
    'published', 'active'
)
ON CONFLICT (id) DO NOTHING;

-- Free credit (available in RF).
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, description_short, mechanic_text, category,
    benefit_kind, benefit_value, currency, benefit_duration_days, benefit_label,
    customer_type, platform, region_allow, requirements, audience,
    available_in_rf, clock_start, after_end, gotchas, eligibility, how_to_get, target_url,
    source_kind, source_name, source_url, source_seen_at,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d,
    publication_status, lifecycle, changed_note
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c084', '6336e68e-dd21-41db-96a1-e0f8e01118a3',
    'free_credit', 'Стартовый грант на облако',
    'Резиденты РФ могут оформить грант при создании нового платёжного аккаунта',
    'Грант начисляется после привязки карты РФ и подтверждения телефона', 'free/cloud',
    'credit', 4000, 'RUB', 60, '≥ 4 000 ₽ на 60 дней',
    'new', 'web', ARRAY['RU'], ARRAY['card', 'phone'], ARRAY['individual', 'business'],
    'yes', 'registration', 'После 60 дней потребление становится платным',
    ARRAY['Только новый платёжный аккаунт', 'Не тратится на GPU и Marketplace'],
    '{"region":"РФ","account_type":"Физлица и юрлица","account_rule":"Только новый платёжный аккаунт","duration":"60 дней с регистрации","requirements_note":"Нужна карта РФ и телефон"}'::jsonb,
    '[{"title":"Создайте аккаунт","description":"Зарегистрируйтесь и подтвердите телефон"},{"title":"Активируйте грант","description":"Привяжите карту РФ в биллинге"}]'::jsonb,
    'https://cloud.example/grant',
    'official_page', 'Документация Demo Cloud', 'https://cloud.example/docs/grant', clock_timestamp() - interval '1 day',
    92, 'manual', clock_timestamp() - interval '5 hours', 14, 1,
    'published', 'changed', 'Уточнён список сервисов: GPU исключены из гранта'
)
ON CONFLICT (id) DO NOTHING;

-- Free credit (unavailable in RF).
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, description_short, category,
    benefit_kind, benefit_value, currency, benefit_duration_days, benefit_label,
    customer_type, platform, region_deny, requirements, audience,
    available_in_rf, availability_reason, clock_start, after_end, gotchas, target_url,
    source_kind, source_name, source_url, source_seen_at,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d,
    publication_status, lifecycle
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c085', '6336e68e-dd21-41db-96a1-e0f8e01118a4',
    'free_credit', 'Стартовые кредиты на глобальное облако',
    'Стартовый кредит для новых аккаунтов с зарубежной картой', 'free/cloud',
    'credit', 200, 'USD', 180, 'до $200 на 6 месяцев',
    'new', 'web', ARRAY['RU', 'BY'], ARRAY['foreign_card', 'phone'], ARRAY['individual', 'business'],
    'no', 'Регистрация из РФ закрыта, карты РФ не принимаются', 'registration',
    'Аккаунт переходит на стандартную оплату',
    ARRAY['Требуется зарубежная карта (prepaid не подходит)'],
    'https://global-cloud.example/free',
    'official_page', 'Global Cloud Free', 'https://global-cloud.example/free', clock_timestamp() - interval '2 days',
    25, 'manual', clock_timestamp() - interval '12 hours', 0, 5,
    'published', 'active'
)
ON CONFLICT (id) DO NOTHING;

-- Free tier (partial availability in RF).
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, description_short, category,
    benefit_kind, benefit_value, benefit_label,
    customer_type, platform, requirements, audience,
    available_in_rf, availability_reason, after_end, gotchas, target_url,
    source_kind, source_name, source_url, source_seen_at,
    verification_score, verification_method, last_checked_at, success_7d, fail_7d,
    publication_status, lifecycle
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c086', '6336e68e-dd21-41db-96a1-e0f8e01118a4',
    'free_tier', 'Бесплатный базовый тариф DNS и CDN',
    'Бесплатный DNS, CDN и edge-функции с дневным лимитом', 'free/hosting',
    'quota', 100000, '100 000 запросов в день бесплатно',
    'all', 'web', '{}', ARRAY['individual', 'business'],
    'partial', 'Возможны сетевые ограничения у провайдеров РФ',
    'Бесплатно бессрочно', ARRAY['Лимит 10 мс CPU на запрос'],
    'https://global-cloud.example/free-tier',
    'official_page', 'Global Cloud Pricing', 'https://global-cloud.example/pricing', clock_timestamp() - interval '1 day',
    68, 'manual', clock_timestamp() - interval '8 hours', 5, 2,
    'published', 'active'
)
ON CONFLICT (id) DO NOTHING;

-- Trial, Student, Startup, and Ended examples.
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, description_short, category,
    benefit_kind, benefit_value, currency, benefit_duration_days, benefit_label,
    customer_type, platform, requirements, audience,
    available_in_rf, clock_start, after_end, gotchas, target_url,
    source_kind, source_name, source_seen_at,
    verification_score, verification_method, last_checked_at,
    publication_status, lifecycle
)
VALUES
    (
        '50f3288e-21bc-49ef-876c-84b41028c087', '6336e68e-dd21-41db-96a1-e0f8e01118a2',
        'trial', '30 дней подписки бесплатно',
        'Пробный период с доступом к быстрой доставке', 'subscriptions',
        'credit', 299, 'RUB', 30, '30 дней бесплатно',
        'new', 'both', ARRAY['card'], ARRAY['individual'],
        'yes', 'activation', 'Авто-списание 299 ₽/мес после окончания триала',
        ARRAY['Нужно отменить подписку до 30-го дня, если не планируете продление'],
        'https://market.example/plus-trial',
        'official_page', 'Demo Market', clock_timestamp() - interval '10 hours',
        81, 'manual', clock_timestamp() - interval '4 hours',
        'published', 'active'
    ),
    (
        '50f3288e-21bc-49ef-876c-84b41028c088', '6336e68e-dd21-41db-96a1-e0f8e01118a5',
        'student', 'Студенческий пакет разработчика',
        'Бесплатный доступ к IDE, облачным квотам и доменам на 2 года', 'free/students',
        'quota', 80, NULL, 730, '80+ инструментов на 2 года',
        'all', 'web', ARRAY['student_status'], ARRAY['student'],
        'yes', 'activation', 'Через 2 года требуется повторное подтверждение статуса',
        ARRAY['У партнёров действуют отдельные лимиты'],
        'https://devtools.example/student-pack',
        'official_page', 'Demo Dev Tools Education', clock_timestamp() - interval '1 day',
        89, 'manual', clock_timestamp() - interval '7 hours',
        'published', 'active'
    ),
    (
        '50f3288e-21bc-49ef-876c-84b41028c089', '6336e68e-dd21-41db-96a1-e0f8e01118a5',
        'startup', 'Программа для стартапов',
        'Кредиты на инфраструктуру для технологических компаний', 'free/cloud',
        'credit', 150000, 'RUB', 365, 'до 150 000 ₽ на год',
        'new', 'web', ARRAY['kyc', 'corporate_domain'], ARRAY['business'],
        'yes', 'activation', 'После года или расхода гранта — переход на коммерческий тариф',
        ARRAY['Требуется юрлицо и подтверждённый корпоративный домен'],
        'https://devtools.example/startups',
        'official_page', 'Demo Dev Tools Startups', clock_timestamp() - interval '2 days',
        75, 'manual', clock_timestamp() - interval '1 day',
        'published', 'active'
    )
ON CONFLICT (id) DO NOTHING;

-- Ended offer preserved in history (not deleted).
INSERT INTO promo_codes (
    id, merchant_id, offer_type, title, code, category, benefit_kind, benefit_value, currency,
    customer_type, platform, ended_at, after_end, target_url,
    source_kind, source_name, source_seen_at,
    publication_status, lifecycle
)
VALUES (
    '50f3288e-21bc-49ef-876c-84b41028c090', '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    'promo_code', 'Осенняя скидка (архивный пример)', 'AUTUMN200', 'food', 'fixed', 200, 'RUB',
    'all', 'both', clock_timestamp() - interval '14 days', 'Акция завершена досрочно', 'https://food.example',
    'partner_api', 'Admitad', clock_timestamp() - interval '20 days',
    'published', 'ended'
)
ON CONFLICT (id) DO NOTHING;

WITH check_clock AS MATERIALIZED (SELECT clock_timestamp() AS checked_at)
INSERT INTO promo_checks (id, promo_code_id, method, status, result, started_at, finished_at)
SELECT '350f4fdc-b212-48cf-9308-6123952b8a95'::uuid, '50f3288e-21bc-49ef-876c-84b41028c081'::uuid,
       'manual', 'applied', '{"context":{"customer_type":"new","platform":"web"},"discount_minor":10000,"currency":"RUB"}'::jsonb,
       checked_at, checked_at
FROM check_clock
ON CONFLICT (id) DO NOTHING;

-- History entries for offers.
INSERT INTO offer_history (id, offer_id, event_type, occurred_at, title, description, old_values, new_values)
VALUES
    (
        '91000000-0000-4000-8000-000000000001', '50f3288e-21bc-49ef-876c-84b41028c081',
        'created', clock_timestamp() - interval '10 days',
        'Появился в каталоге', 'Импортирован из партнёрской сети Admitad',
        NULL, '{"min_order_minor": 150000}'::jsonb
    ),
    (
        '91000000-0000-4000-8000-000000000002', '50f3288e-21bc-49ef-876c-84b41028c081',
        'terms_changed', clock_timestamp() - interval '5 days',
        'Мин. сумма снизилась с 1 500 до 1 000 ₽', 'Магазин обновил условия акции',
        '{"min_order_minor": 150000}'::jsonb, '{"min_order_minor": 100000}'::jsonb
    ),
    (
        '91000000-0000-4000-8000-000000000003', '50f3288e-21bc-49ef-876c-84b41028c081',
        'verified', clock_timestamp() - interval '1 hour',
        'Проверен', 'Сработал у 41 из 47 за 7 дней',
        NULL, '{"score": 86}'::jsonb
    ),
    (
        '91000000-0000-4000-8000-000000000004', '50f3288e-21bc-49ef-876c-84b41028c084',
        'created', clock_timestamp() - interval '30 days',
        'Появился в каталоге', 'Добавлен с официальной страницы Demo Cloud',
        NULL, '{"benefit_value": 4000}'::jsonb
    ),
    (
        '91000000-0000-4000-8000-000000000005', '50f3288e-21bc-49ef-876c-84b41028c084',
        'terms_changed', clock_timestamp() - interval '2 days',
        'Обновлены исключения гранта', 'Уточнён список сервисов: GPU исключены из гранта',
        '{"gotchas": ["Только новый платёжный аккаунт"]}'::jsonb,
        '{"gotchas": ["Только новый платёжный аккаунт", "Не тратится на GPU и Marketplace"]}'::jsonb
    ),
    (
        '91000000-0000-4000-8000-000000000006', '50f3288e-21bc-49ef-876c-84b41028c090',
        'created', clock_timestamp() - interval '45 days',
        'Появился в каталоге', 'Импортирован из партнёрской сети Admitad',
        NULL, NULL
    ),
    (
        '91000000-0000-4000-8000-000000000007', '50f3288e-21bc-49ef-876c-84b41028c090',
        'ended', clock_timestamp() - interval '14 days',
        'Оффер завершён', 'Акция завершена досрочно',
        '{"lifecycle": "active"}'::jsonb, '{"lifecycle": "ended"}'::jsonb
    )
ON CONFLICT (id) DO NOTHING;

COMMIT;
