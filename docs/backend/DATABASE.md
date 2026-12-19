# Core DB

[BR-782](https://goddev.myjetbrains.com/youtrack/issue/BR-782) · [BR-814](https://goddev.myjetbrains.com/youtrack/issue/BR-814) · [BR-819](https://goddev.myjetbrains.com/youtrack/issue/BR-819) · [BR-815](https://goddev.myjetbrains.com/youtrack/issue/BR-815) · [BR-818](https://goddev.myjetbrains.com/youtrack/issue/BR-818) · [BR-817](https://goddev.myjetbrains.com/youtrack/issue/BR-817) · [BR-816](https://goddev.myjetbrains.com/youtrack/issue/BR-816) · [BR-822](https://goddev.myjetbrains.com/youtrack/issue/BR-822) · [BR-823](https://goddev.myjetbrains.com/youtrack/issue/BR-823) · [BR-827](https://goddev.myjetbrains.com/youtrack/issue/BR-827) · [Начальная миграция](../../backend/migrations/000001_core_schema.sql) · [Миграция админки магазинов](../../backend/migrations/000002_admin_merchants.sql) · [Миграция офферов и поиска](../../backend/migrations/000003_offers_and_search.sql) · [Миграция гостевых сессий](../../backend/migrations/000004_guest_sessions.sql) · [Миграция импорта открытых источников](../../backend/migrations/000005_open_sources_ingest.sql) · [Миграция приёма кодов и модерации](../../backend/migrations/000006_submissions_and_moderation.sql) · [Миграция отзывов на офферы](../../backend/migrations/000007_offer_feedback.sql) · [Миграция связки импорта и модерации](../../backend/migrations/000008_ingest_submissions_bridge.sql) · [Миграция оркестратора проверок](../../backend/migrations/000009_verification_orchestrator.sql) · [Миграция публичных проверок и перепроверок](../../backend/migrations/000010_public_checks_and_scheduler.sql) · [Локальный запуск](../../backend/README.md)

```mermaid
erDiagram
    MERCHANTS |o..o{ PROMO_CODES : "merchant_id"
    GUEST_SESSIONS |o..o{ PROMO_CODES : "submitted_by_guest_session_id"
    MERCHANTS |o..o{ INGEST_SOURCES : "merchant_id"
    INGEST_SOURCES ||..o{ INGEST_SOURCE_CHANGES : "ingest_source_id"
    PROMO_CODES ||..o{ PROMO_CHECKS : "promo_code_id"
    GUEST_SESSIONS |o..o{ PROMO_CHECKS : "guest_session_id"
    GUEST_SESSIONS |o..o{ PROMO_SUBMISSIONS : "guest_session_id"
    MERCHANTS |o..o{ PROMO_SUBMISSIONS : "merchant_id"
    PROMO_CODES |o..o| PROMO_SUBMISSIONS : "promo_code_id"
    USERS |o..o{ PROMO_SUBMISSIONS : "moderated_by_user_id"
    PROMO_CODES ||..o{ PROMO_FEEDBACK : "promo_code_id"
    GUEST_SESSIONS |o..o{ PROMO_FEEDBACK : "guest_session_id"
    PROMO_CODES ||..o{ OFFER_HISTORY : "offer_id"
    MERCHANTS |o..o{ FEATURE_FLAGS : "scope_id при merchant"
    PROMO_CODES |o..o{ FEATURE_FLAGS : "scope_id при promo_code"

    MERCHANTS {
        uuid id PK
        text slug UK "NULL"
        text name
        text site_url
        text logo_url "NULL"
        text category "NULL"
        boolean featured
        text description "NULL"
        text[] how_to_apply
        jsonb faq
        timestamptz archived_at "NULL"
    }

    PROMO_CODES {
        uuid id PK
        uuid merchant_id FK "NULL"
        text submitted_merchant_name "NULL"
        text offer_type
        text title "NULL"
        text description_short "NULL"
        text mechanic_text "NULL"
        text code "NULL"
        text category "NULL"
        text benefit_kind "NULL"
        numeric benefit_value "NULL"
        text currency "NULL"
        integer benefit_duration_days "NULL"
        text benefit_label "NULL"
        timestamptz valid_from "NULL"
        timestamptz valid_until "NULL"
        timestamptz ended_at "NULL"
        text customer_type
        text platform
        bigint min_order_minor "NULL"
        text min_order_currency "NULL"
        text[] include_products "NULL"
        text[] exclude_products "NULL"
        text[] stackable_with "NULL"
        text[] region_allow "NULL"
        text[] region_deny "NULL"
        text[] requirements
        text[] audience
        text available_in_rf "NULL"
        text availability_reason "NULL"
        text clock_start "NULL"
        text after_end "NULL"
        text[] gotchas
        jsonb eligibility "NULL"
        jsonb how_to_get
        text target_url "NULL"
        text source_kind "NULL"
        text source_name "NULL"
        text source_url "NULL"
        timestamptz source_seen_at "NULL"
        text source_adapter "NULL"
        text source_key "NULL"
        text external_id "NULL"
        text raw_excerpt "NULL"
        text ad_advertiser "NULL"
        text ad_inn "NULL"
        text ad_erid "NULL"
        boolean is_personal
        boolean is_one_time
        text lifecycle
        text changed_note "NULL"
        text change_hash "NULL"
        integer verification_score "NULL"
        text verification_method "NULL"
        timestamptz last_checked_at "NULL"
        integer success_7d
        integer fail_7d
        jsonb fail_reasons
        text publication_status
        uuid submitted_by_guest_session_id FK "NULL"
        timestamptz terms_updated_at
    }

    OFFER_HISTORY {
        uuid id PK
        uuid offer_id FK
        text event_type
        timestamptz occurred_at
        text title
        text description "NULL"
        jsonb old_values "NULL"
        jsonb new_values "NULL"
        text change_hash "NULL"
    }

    PROMO_CHECKS {
        uuid id PK
        uuid promo_code_id FK
        uuid guest_session_id FK "NULL"
        text method
        text status
        jsonb result "NULL"
        text farm_job_id UK "NULL"
        text idempotency_key UK "NULL"
        text merchant_slug "NULL"
        text requested_platform "NULL"
        text requested_customer_type "NULL"
        text region "NULL"
        text priority
        timestamptz expires_at "NULL"
        timestamptz updated_at
        timestamptz created_at
        timestamptz started_at "NULL"
        timestamptz finished_at "NULL"
    }

    PROMO_FEEDBACK {
        uuid id PK
        uuid promo_code_id FK
        uuid guest_session_id FK "NULL"
        text verdict
        text reason "NULL"
        text comment "NULL"
        timestamptz created_at
        timestamptz updated_at
    }

    FEATURE_FLAGS {
        text scope
        uuid scope_id "NULL для global"
        text flag
        boolean enabled
    }

    USERS {
        uuid id PK
        text auth_subject UK
        text role
    }

    GUEST_SESSIONS {
        uuid id PK
        bytea token_hash UK
        bytea prev_token_hash "NULL"
        timestamptz prev_token_expires_at "NULL"
        timestamptz created_at
        timestamptz last_seen_at
        timestamptz token_rotated_at
        timestamptz expires_at
    }

    INGEST_SOURCES {
        uuid id PK
        text adapter_kind
        text source_key
        text source_name
        text source_url
        uuid merchant_id FK "NULL"
        text last_change_hash "NULL"
        text last_cursor "NULL"
        text raw_excerpt "NULL"
        text last_status
        text last_error "NULL"
        timestamptz last_seen_at "NULL"
        timestamptz terms_updated_at "NULL"
    }

    INGEST_SOURCE_CHANGES {
        uuid id PK
        uuid ingest_source_id FK
        text event_type
        timestamptz occurred_at
        text previous_hash "NULL"
        text new_hash "NULL"
        text excerpt "NULL"
        text details "NULL"
    }

    PROMO_SUBMISSIONS {
        uuid id PK
        uuid guest_session_id FK "NULL"
        uuid merchant_id FK "NULL"
        text submitted_merchant_name
        text code
        text benefit_note
        boolean first_order_only
        bigint min_order_minor "NULL"
        text categories_note "NULL"
        boolean app_only
        timestamptz expires_at "NULL"
        text source_kind
        text source_url "NULL"
        text source_adapter "NULL"
        text source_key "NULL"
        text external_id "NULL"
        text ingest_source_kind "NULL"
        text ingest_source_name "NULL"
        text change_hash "NULL"
        text raw_excerpt "NULL"
        timestamptz source_seen_at "NULL"
        boolean self_checked
        boolean not_personal
        boolean is_personal_suspected
        text personal_flag_reason "NULL"
        text status
        text rejection_reason "NULL"
        uuid promo_code_id FK "NULL"
        uuid moderated_by_user_id FK "NULL"
        text moderated_by_subject "NULL"
        timestamptz moderated_at "NULL"
        timestamptz created_at
    }
```

Пометка `NULL` означает, что столбец необязателен. Внешние ключи не позволяют удалить магазин, пока на него ссылаются промокоды, или промокод, пока у него есть проверки. Магазины и коды с историей скрываем или переводим в архив (`merchants.archived_at`), а не физически удаляем. `feature_flags.scope_id` остаётся логической ссылкой: её таблицу определяет `scope`, а комбинация `(scope, scope_id, flag)` уникальна в том числе для глобальных записей без `scope_id`.

## Каталог и офферы

Модель офферов (`BR-819`) расширяет таблицу `promo_codes` до единого каталога всех типов из ARD при сохранении полной обратной совместимости с `/api/v1/promocodes*`.

- Публичный каталог читаем из `public_merchants`, `public_merchant_profiles`, `public_promo_codes` и `public_offers`. Представления исключают скрытые и архивные (`merchants.archived_at IS NULL`) магазины и скрытые офферы:
  - `public_promo_codes` остаётся ограниченной активными промокодами (`offer_type = 'promo_code'`, непустой `code`, `lifecycle IN ('active', 'changed')`, действующий срок, `NOT is_personal AND NOT is_one_time`), сохраняя строгую совместимость с фронтовым `v1PromoCodeSchema`;
  - `public_offers` отдаёт все опубликованные типы офферов (включая `expired` и `ended` с вычисленным `effective_lifecycle`) без удаления завершённых карточек; из `promo_checks` выбираются только решающие проверки (`method IN ('manual', 'api', 'cart_test')` со статусом `applied` или `rejected`, с нормализацией `mobile_web → web` для публичного поля платформы и приоритетом над `crowd`), чтобы `inconclusive`-таймауты и технические ошибки не перезатирали прошлый подтверждённый результат;
  - `public_merchant_profiles` агрегирует публичные данные магазина (`category_slug`, `offer_count`, вычисляемые `updated_at` и `last_working_code_at`);
  - представления вычисляют `verification_enabled` по флагу `auto_check` (`global`, `merchant`, `promo_code`); `check_button` на `verification_enabled` не влияет.
- `merchants`: название, канонический `slug` (`CHECK (slug ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$')`, частичный уникальный индекс `merchants_slug_uidx WHERE slug IS NOT NULL`, backfill 8 базовых магазинов РФ в `000009_verification_orchestrator.sql` и детерминированная генерация при создании через `POST /api/v1/admin/merchants`), сайт, описание, `logo_url`, базовая `category` (включая ветки вроде `free/cloud`), `featured`, пошаговые инструкции `how_to_apply`, `faq` (JSONB) и `archived_at` (RFC 3339-совместимый диапазон `0001..9999`, частичный индекс `merchants_archived_at_idx WHERE archived_at IS NOT NULL`). При создании нового магазина через `CreateAdminMerchant` в той же транзакции автоматически проставляется `merchant_id` у ожидающих (`status = 'pending'`, `merchant_id IS NULL`) заявок `promo_submissions` с совпадающим `normalize_search_text(submitted_merchant_name)`. Поля `updated_at` и `last_working_code_at` вычисляются в представлении `public_merchant_profiles` по актуальным проверкам офферов. Перевод в архив атомарно выставляет `archived_at` и `visible = false`, `auto_check = false` (не перезаписывая `check_button`), не удаляя связанные записи и историю. Базовый набор из 8 приоритетных магазинов РФ (`Яндекс Лавка` / `yandex-lavka`, `Купер` / `kuper`, `ВкусВилл` / `vkusvill`, `Самокат` / `samokat`, `Магнит` / `magnit`, `Пятёрочка` / `pyaterochka`, `Ozon` / `ozon`, `Wildberries` / `wildberries` — `BR-811`/`BR-822`/`BR-823`) создаётся идемпотентной командой `cmd/seed` (`/app/seed`) с сопоставлением по детерминированному UUID, нормализованному названию или домену без перезаписи ручных правок, флагов, `slug` и `archived_at` и без конфликта с `backend/testdata/demo_catalog.sql`.
- `promo_codes` (офферы):
  - `offer_type`: `promo_code`, `sale`, `cashback`, `free_credit`, `free_tier`, `trial`, `student`, `startup`; для `promo_code` поле `code` обязательно (`promo_codes_code_required_for_promo`), для бескупонных типов `code` может быть `NULL`;
  - метаданные и выгода: `title`, `description_short`, `mechanic_text`, `category` (с поддержкой иерархий `free/cloud`, `free/ai` и др.), `benefit_kind` (`percent | fixed | free_shipping | credit | quota`), `benefit_value`, `currency`, `benefit_duration_days`, `benefit_label`;
  - условия: `customer_type` (`unknown / all / new / existing`), `platform` (`unknown / both / web / app`), `min_order_minor` / `min_order_currency`, `include_products`, `exclude_products`, `stackable_with`, `region_allow`, `region_deny`, `requirements` (`card`, `foreign_card`, `phone`, `kyc`, `corporate_domain`, `student_status`), `audience` (`individual`, `student`, `business`);
  - free-поля и доступность: `available_in_rf` (`yes | partial | no`), `availability_reason` (`promo_codes_availability_reason_requires_status`), `clock_start` (`registration | activation`), `after_end`, `gotchas`, `eligibility` (`jsonb`), `how_to_get` (`jsonb`);
  - источник и маркировка рекламы: `source_kind` (`partner_api`, `official_page`, `partner_channel`, `user_submission`, `user_forward`), `source_name`, `source_url`, `source_seen_at`, поля идемпотентности импорта `source_adapter` (`telegram_channel`, `official_page`, `community_feed`, `user_submission`, `partner_api`), `source_key`, `external_id`, `raw_excerpt` с уникальным частичным индексом `(source_adapter, source_key, external_id)` и проверкой полноты тройки `promo_codes_source_identity_complete`, а также обязательный при публикации с маркировкой полный набор `ad_advertiser`, `ad_inn`, `ad_erid` (`promo_codes_ad_marking_complete`);
  - жизненный цикл и публикация: `publication_status` (`check_only | pending | published | rejected`), защита от публикации одноразовых/персональных кодов (`is_personal`, `is_one_time` в `promo_codes_publishable`), `lifecycle` (`draft | active | changed | expired | ended | rejected`; в `public_offers` попадают `active | changed | expired | ended`), `ended_at` (`promo_codes_ended_at_matches_lifecycle`), `changed_note`, `change_hash`, `verification_score`, `verification_method`, `last_checked_at`, `success_7d`, `fail_7d`, `fail_reasons`.
- `offer_history`: хронологический лог событий по офферу (`created`, `terms_changed`, `verified`, `expired`, `ended`, `reactivated`) с diff-объектами `old_values`/`new_values` (`jsonb`), обновляется в одной транзакции при изменении условий или жизненного цикла и читается для таймлайна на карточке оффера.
- `ingest_sources` и `ingest_source_changes`: состояние и история мониторинга открытых источников (`telegram_channel`, `official_page`, `community_feed`, `partner_api`), включая `last_change_hash`, `last_cursor`, `last_status` (`pending | ok | unchanged | blocked | error`), `last_seen_at` и `terms_updated_at`. Импортер (`cmd/ingest`, `BR-818`/`BR-822`) направляет новые кандидаты в очередь модерации `promo_submissions` (`status = 'pending'`, маппинг `telegram_channel → telegram`, `official_page → site`), останавливая вставку новых кандидатов при `1500` `pending` (резервируя `500` слотов для пользовательских заявок внутри общего потолка `2000`), а для уже существующих в `promo_codes` офферов по ключу `(source_adapter, source_key, external_id)` обновляет `source_seen_at`, условия и `change_hash` либо переводит исчезнувшие со снимка официальной страницы коды в `ended` без физического `DELETE`, без автопубликации, без воскрешения `published`/`rejected` заявок и **никогда** не пишет в `promo_checks` и не перезаписывает `last_checked_at`.
- `promo_feedback` (`BR-816`, `000007_offer_feedback.sql`): краудсорс-отзывы пользователей по офферам (`verdict`: `worked | failed`, 11 причин `reason`, необязательный `comment <= 200`, `guest_session_id ON DELETE SET NULL`). Частичный уникальный индекс `(promo_code_id, guest_session_id) WHERE guest_session_id IS NOT NULL` позволяет сценарий «Изменить» голос через `INSERT ... ON CONFLICT DO UPDATE` без дублирования счётчиков `success_7d` / `fail_7d`, а индекс `(promo_code_id, updated_at DESC)` ускоряет транзакционный пересчёт 7-дневного скора, `fail_reasons` и `verification_score` (0–100) под `FOR UPDATE`.
- Поисковые SQL-функции `normalize_search_text(text)` (нормализация регистра и `ё` → `е`) и `search_phonetic_text(text)` (транслитерация кириллицы в латиницу) работают совместно с серверной фильтрацией и сортировкой (`reliable`, `value`, `fresh`, `expiring`) в `/api/v1/offers`, `/api/v1/search` и `/api/v1/search/suggest`.

## Проверки

Сам код хранится в `promo_codes`, из `promo_checks` ссылаемся на него обязательным `promo_code_id`. Если строки в каталоге нет, сначала сохраняем код со статусом `check_only`. Проверка ничего не публикует: в каталог проходят только неперсональные и неодноразовые коды после модерации. После первой проверки не меняем код или магазин у существующей записи: у другого кода свой ID.

- Метод: `manual / api / cart_test`. Ручная проверка — запись уже полученного факта, а не задание для worker; `cart_test` — автоматическая проверка корзины через Checker Farm (`BR-823`). Подключение проверок начинаем с веба; мобильные сценарии — следующий этап.
- Статус: `queued → running → applied / rejected / inconclusive`. Таймаут или технический сбой — `inconclusive`, не отказ магазина; `inconclusive` никогда не снижает `verification_score` и не затирает прошлый подтверждённый `applied`. `not_checked` вычисляем, когда подходящей проверки нет.
- Оркестрация и идемпотентность (`000009_verification_orchestrator.sql`): колонки `farm_job_id`, `idempotency_key`, `merchant_slug`, `requested_platform` (`web | mobile_web | app`), `requested_customer_type` (`all | new | existing`), `region`, `priority` (`user_request | scheduled | admin`), `expires_at` (горизонт TTL-кеша решающих проверок) и `updated_at`; частичные уникальные индексы `promo_checks_farm_job_id_uidx` и `promo_checks_idempotency_key_uidx`, а также операционные индексы `promo_checks_active_coalesce_idx` (дедупликация активных задач по `(promo_code_id, requested_platform, requested_customer_type)`) и `promo_checks_active_farm_poll_idx` (опрос активных задач фермы). При финализации решающей проверки (`applied`/`rejected`) пересчёт `promo_codes.verification_score` (с учётом 7-дневных голосов `promo_feedback`) и запись события `verified` в `offer_history` выполняются в одной транзакции под `FOR UPDATE` (сначала `promo_codes`, затем `promo_checks`) и идемпотентны при повторном опросе.
- Публичные on-demand проверки и фоновые перепроверки каталога (`BR-827`, `000010_public_checks_and_scheduler.sql`):
  - добавлены четыре целевых индекса: `promo_checks_guest_active_idx` на `promo_checks (guest_session_id) WHERE status IN ('queued', 'running') AND guest_session_id IS NOT NULL` (быстрый контроль лимита `<= 2` активных проверок на гостевую сессию), `promo_checks_guest_daily_idx` на `promo_checks (guest_session_id, created_at DESC) WHERE guest_session_id IS NOT NULL` (персистентная 24h-квота `15 / сутки` на гостя в PostgreSQL по `BR-810` §4.4, переживающая рестарт API), `promo_codes_merchant_upper_code_idx` на `promo_codes (merchant_id, upper(btrim(code))) WHERE merchant_id IS NOT NULL AND code IS NOT NULL` (разрешение существующего `published`/`check_only` оффера без автопубликации и проверка `ADR-02` по `is_personal`/`is_one_time`) и `promo_codes_recheck_due_idx` на `promo_codes (merchant_id, last_checked_at ASC NULLS FIRST, verification_score DESC NULLS LAST, id ASC) WHERE publication_status = 'published' AND offer_type = 'promo_code' AND lifecycle IN ('active', 'changed') AND NOT is_personal AND NOT is_one_time AND code IS NOT NULL` (выборка устаревших офферов для планировщика);
  - при `POST /api/v1/checks` в одной транзакции с иерархией 2-аргументных advisory-блокировок с раздельными пространствами имён `(82701, hashtext(merchant_id:code)) → (82702, hashtext(guest_session_id)) → (82703, 1)` проверяется запрет `is_personal`/`is_one_time`, переиспользуется существующая запись `published`/`check_only` либо создаётся приватная строка `publication_status = 'check_only'` (невидимая в `public_offers` и `public_promo_codes`, с маппингом `mobile_web → web` в `promo_codes.platform` при сохранении точного `requested_platform` в `promo_checks`), при cache-hit/коалесинге не расходуется глобальная квота фермы, а при новой задаче соблюдаются лимиты `<= 2` активных и `<= 15 / 24h` суточных проверок на `guest_session_id` и `<= 100` глобально активных проверок с ленивым созданием `guest_sessions`. В фоновом `SyncActiveChecks` зависшие строки `status = 'queued' AND farm_job_id IS NULL` старше `60s` автоматически дренируются в `inconclusive` (`reason_code = 'farm_submit_abandoned'`), освобождая слоты гостя и коалесинг;
  - чтение `GET /api/v1/checks/{id}` обращается строго к Core DB по случайному capability-UUID (допускаются только автоматические проверки `method IN ('cart_test', 'api')` для неперсональных `published`/`check_only` промокодов видимых неархивных магазинов, исключая ручные проверки, `pending`/`rejected` и скрытые `visible = false` опубликованные офферы);
  - фоновый планировщик перепроверок отбирает опубликованные видимые неархивные неперсональные промокоды доступных на ферме магазинов с `verification_enabled = true` с фильтрацией совместимой платформы (`web_slugs` / `app_slugs`) прямо в SQL (исключая голодание `web`-офферов из-за `app`-only кодов) и проверкой совместимости `customer_type`, у которых `last_checked_at IS NULL`, `last_checked_at < now - freshness_ttl` (по умолчанию `24h`), `last_checked_at < terms_updated_at` либо есть только `crowd`-оценка без свежей `cart_test`-проверки, исключая офферы с уже активной проверкой `queued`/`running`.
- В `result` сохраняем фактическую выгоду и контекст проверки либо код причины отказа/сбоя (`reject_reason`, `raw_reason`, `inconclusive_reason`, `reason_code`, `conditions_note`). Не храним данные аккаунта магазина, cookies или наполнение корзины.
- При изменении условий обновляем `terms_updated_at`. Для актуального результата и TTL-кеша сверяем контекст и время начала проверки (`started_at >= terms_updated_at`), а не время получения ответа. Проверку прежних условий сохраняем в истории.
- Для просмотра анонимного результата используем случайный ID проверки. Публичный список не выдаёт ID, входные коды и результаты чужих непубличных проверок.
- Триггерная функция `enforce_promo_check_merchant_state()` на `promo_checks` (`BEFORE INSERT` и `BEFORE UPDATE OF status` при `OLD.status = 'queued' AND NEW.status IN ('running', 'applied', 'rejected')`) блокирует строку магазина через `FOR KEY SHARE` (сериализуя постановку/старт проверок с админскими мутациями под `FOR UPDATE`) и проверяет инварианты с `SQLSTATE 23514`:
  - промокод обязан принадлежать магазину (`promo_checks_merchant_required`);
  - для архивного магазина (`archived_at IS NOT NULL`) запрещены любые новые проверки (`api`, `cart_test` и `manual`) и переходы `queued → running / applied / rejected` (`promo_checks_merchant_archived`);
  - при `enabled = false` у `auto_check` на уровне `global`, `merchant` или `promo_code` запрещены новые задания `method IN ('api', 'cart_test')` и старт из `queued` (`promo_checks_verification_disabled`), при этом ручная запись `manual` для неархивного магазина остаётся доступной, а флаг `check_button = false` управляет только показом кнопки и не блокирует фоновые задания;
  - исторические записи `promo_checks` сохраняются, уже выполняющиеся проверки (`running → applied / rejected / inconclusive`) и дренаж очереди (`queued → inconclusive`) не блокируются.

## Настройки и роли

- `feature_flags`: один флаг на `global / merchant / promo_code` и конкретный ID, если область не глобальная. `visible` скрывает из публичных представлений без остановки фоновой работы, `check_button` управляет кнопкой, `auto_check` запрещает старт новых автопроверок. `false` любого применимого уровня сильнее локального `true`. Флаг не включает проверку, пока нет доступного способа. Изменения читаются напрямую из PostgreSQL без in-memory кеша и применяются без нового релиза.
- `users`: ID учётной записи (`auth_subject`) и роль (`editor` / `admin`). Проверка роли выполняется в PostgreSQL на каждый запрос (смена роли или отзыв доступа вступают в силу немедленно, а `GET /ready` проверяет `SELECT`-доступ ко всем таблицам/представлениям и обязательным колонкам актуальной схемы, включая `merchants.archived_at`, `merchants.slug`, `offer_history`, `guest_sessions`, `ingest_sources`, `ingest_source_changes`, `promo_submissions` вместе с полями моста импорта `source_adapter/source_key/external_id/ingest_source_kind/ingest_source_name/change_hash/raw_excerpt/source_seen_at`, `promo_feedback`, `promo_codes.submitted_by_guest_session_id`, `promo_codes.source_adapter/source_key/external_id/raw_excerpt`, `promo_checks.guest_session_id` и поля оркестрации `farm_job_id/idempotency_key/merchant_slug/requested_platform/requested_customer_type/region/priority/expires_at/updated_at`, `public_merchants.verification_enabled`, `public_promo_codes.verification_enabled`, `public_offers.effective_lifecycle`, `public_merchant_profiles.category_slug` и колонки `users`): `editor` редактирует каталог, модерирует `promo_submissions`, создаёт магазины/офферы, вносит ручные результаты и запускает/отменяет проверки на ферме; `admin` дополнительно управляет видимостью, переключателями проверки, архивом магазинов (`/api/v1/admin/merchants*`) и доступом. Посетитель без входа не получает запись в этой таблице.

## Гостевые сессии и приём заявок (без ПД)

- `guest_sessions` (`000004_guest_sessions.sql`): анонимные технические сессии без персональных данных (без email, телефона, User-Agent или открытого IP). В таблице хранится только 32-байтовый `SHA-256` хеш токена cookie `pc_guest`, а также `prev_token_hash` / `prev_token_expires_at` для 60-секундного grace-окна при конкурентной ротации токена.
- `promo_codes.submitted_by_guest_session_id`, `promo_checks.guest_session_id`, `promo_submissions.guest_session_id` и `promo_feedback.guest_session_id`: необязательные внешние ключи на `guest_sessions (id)` с `ON DELETE SET NULL` и частичными индексами.
- `promo_submissions` (`000006_submissions_and_moderation.sql`, расширена в `000008_ingest_submissions_bridge.sql`): единая очередь модерации для пользовательских отправок и кандидатов `cmd/ingest` с подтверждением `not_personal` и эвристической отметкой `is_personal_suspected` / `personal_flag_reason` по ADR-02, жёстким потолком `2000` активных `pending`-заявок под `pg_advisory_xact_lock` (импорт останавливается на `1500` `pending`, оставляя `500` мест для пользовательских заявок), суточной 24h-квотой по `guest_session_id` (10 в сутки) и ленивым созданием новой `guest_session` в одной транзакции со вставкой пользовательской заявки строго после прохождения валидации и лимитов. Для кандидатов импорта хранятся необязательные поля `source_adapter`, `source_key`, `external_id`, `ingest_source_kind`, `ingest_source_name`, `change_hash`, `raw_excerpt`, `source_seen_at` с проверкой полноты тройки `promo_submissions_source_identity_complete`, частичным уникальным индексом `promo_submissions_source_identity_uidx` по `(source_adapter, source_key, external_id) WHERE source_adapter IS NOT NULL` и частичным индексом `promo_submissions_source_key_idx` по `(source_adapter, source_key) WHERE source_adapter IS NOT NULL`. Модерация переводит статус `pending → published` (создавая `promo_codes` + `offer_history` `created` с переносом метаданных источника `source_adapter`, `source_key`, `external_id`, `change_hash`, `raw_excerpt`, `source_seen_at`, `source_kind` и `source_name` в `promo_codes`) либо `pending → rejected` (с обязательной причиной `rejection_reason`); повторные прогоны `ingest` не воскрешают `published`/`rejected` строки.
- Фоновый сборщик мусора (GC) удаляет просроченные записи `guest_sessions` (`expires_at < now - 30d`) батчами с `FOR UPDATE SKIP LOCKED`, сохраняя историю промокодов, заявок и проверок.
