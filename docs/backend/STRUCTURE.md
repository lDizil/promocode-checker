# Как устроен бэкенд

Пример сквозного сценария: запросить актуальные коды магазина, взять данные из PostgreSQL, отфильтровать скрытое и вернуть JSON. Запуск и проверочные команды — в [backend/README.md](../../backend/README.md), состав таблиц — в [DATABASE.md](DATABASE.md).

## Карта файлов

```text
backend/
├── api/openapi.yaml                # Контракт публичного и админского REST API (OpenAPI 3.0.3)
├── cmd/
│   ├── api/main.go                 # Собирает зависимости, запускает HTTP, GC, поллер проверок и планировщик перепроверок, останавливает по сигналу
│   ├── api/main_test.go            # Тесты сборки оркестратора, остановки поллера и планировщика перепроверок
│   ├── ingest/main.go              # Разовый или интервальный импорт открытых источников (`t.me/s/` и `official_page`) в `promo_submissions` и обновление `promo_codes`
│   ├── migrate/main.go             # Отдельная команда up / down / status
│   └── seed/main.go                # Идемпотентный сид 8 базовых магазинов РФ (BR-811) без перезаписи правок
├── internal/
│   ├── auth/
│   │   ├── auth.go                 # HS256 JWT, статический admin-токен и DB-backed RBAC (editor / admin)
│   │   └── auth_test.go
│   ├── buildinfo/buildinfo.go      # Метаданные сборки (Version, Commit, Date через -ldflags)
│   ├── config/
│   │   ├── config.go               # Viper: YAML и env-секреты/переопределения
│   │   └── ingest.go               # Конфигурация импортера и списков каналов/страниц
│   ├── database/
│   │   ├── postgres.go             # pgxpool для API/ingest, database/sql для Goose, готовность схемы и обязательных колонок
│   │   ├── migrations.go           # Настраивает Goose и путь к SQL
│   │   └── migrations_test.go      # Применение, откат и готовность схемы
│   ├── farmclient/
│   │   ├── client.go               # Интерфейс Client, контракты Consumer Internal REST API (BR-823/BR-824) и sentinel-ошибки
│   │   ├── http_client.go          # HTTP-клиент с Bearer-авторизацией, таймаутами и защитой от утечки токена на редиректах
│   │   ├── disabled.go             # Безопасная stub-реализация при выключенной ферме
│   │   └── client_test.go
│   ├── verification/
│   │   ├── model.go                # Модели оркестратора проверок, публичных проверок, планировщика, sentinel-ошибки и интерфейс Repository
│   │   ├── orchestrator.go         # Kill-switch, ADR-02, TTL-кеш, коалесинг, отмена и идемпотентная финализация проверок
│   │   ├── public_checks.go        # Публичный список доступных магазинов, эвристика ADR-02, on-demand запуск (check_only) и чтение из Core DB
│   │   ├── scheduler.go            # Фоновый планировщик перепроверок каталога (last_checked_at < 24h, headroom по max_active_global)
│   │   ├── validate.go             # Валидация параметров/цели проверки, checkContext и маппинг ошибок FarmClient
│   │   ├── payload.go              # Формирование запросов к ферме, JSONB-результатов и событий offer_history
│   │   ├── orchestrator_test.go
│   │   └── public_checks_test.go
│   ├── ingest/
│   │   ├── model.go                # SourceAdapter, Repository, модели и итоги прогона
│   │   ├── htmlutil.go             # Общие HTML/текстовые хелперы парсеров
│   │   ├── httpfetch.go            # Вежливый HTTP-клиент и пассивный детект WAF/CAPTCHA без обхода
│   │   ├── telegram.go             # Сборщик открытых Telegram-каналов через веб-превью t.me/s/
│   │   ├── official_page.go        # Монитор открытых официальных страниц по change_hash
│   │   ├── merchant_resolver.go    # Сопоставление магазинов по БД, доменам и алиасам
│   │   ├── extractor.go            # Извлечение условий и фильтр ADR-02
│   │   ├── normalize.go            # Нормализация под CHECK-инварианты и расчёт change_hash
│   │   ├── pipeline.go             # Двухстадийный оркестратор Collector → Extractor/Normalizer → Storage
│   │   ├── testdata/               # Реалистичные HTML-фикстуры t.me/s/ и официальных страниц
│   │   └── *_test.go
│   ├── catalog/
│   │   ├── model.go                # Доменные модели без JSON-тегов
│   │   ├── categories.go           # Справочник категорий, транслитерация и typo-подсказки
│   │   ├── offers.go               # Расширенная модель офферов, истории изменений и поиска
│   │   ├── service.go              # Пагинация, фильтры, sentinel-ошибки и контракт Repository
│   │   ├── offers_service.go       # OfferService и валидация фильтров офферов/поиска
│   │   ├── editor.go               # Валидация PATCH/DELETE каталога
│   │   ├── admin.go                # AdminService и AdminMerchantRepository для админки магазинов
│   │   ├── offer_write.go          # Общие входные модели и нормализация записи офферов (publish / admin create)
│   │   ├── submissions.go          # SubmissionService, ADR-02 эвристика, дубли и модерация заявок
│   │   ├── staff_catalog.go        # AdminCatalogService (создание магазинов/офферов и manual-проверки)
│   │   ├── slug.go                 # Нормализация и детерминированная генерация канонического merchants.slug
│   │   ├── feedback.go             # FeedbackService, валидация отзывов и контракт FeedbackRepository
│   │   ├── scoring.go              # Движок расчёта verification_score (0–100) и затухание свежести
│   │   └── *_test.go
│   ├── guest/
│   │   ├── session.go              # Домен гостевых сессий pc_guest, SHA-256, touch/renew/rotate, ленивое PrepareCreate, GC
│   │   └── session_test.go
│   ├── ratelimit/
│   │   ├── limiter.go              # Интерфейс Limiter, политики BR-815/BR-816/BR-817/BR-827 и NoopLimiter
│   │   ├── memory.go               # 64-шардовый GCRA MemoryLimiter с HMAC-ключами и min-tat eviction
│   │   ├── client_ip.go            # ExtractClientIP (XFF справа налево, fail-closed), нормализация IPv4/IPv6
│   │   └── *_test.go
│   ├── storage/postgres/
│   │   ├── catalog.go              # DB/withTx и чтение публичного каталога
│   │   ├── catalog_write.go        # Запись каталога под FOR UPDATE и маппинг constraint-ошибок
│   │   ├── offers.go               # OfferRepository, чтение профилей/офферов, поиск и offer_history
│   │   ├── admin.go                # Репозиторий админки магазинов и EnqueuePromoCheck
│   │   ├── feedback.go             # Транзакционный upsert отзывов (ленивая сессия + пересчёт score/fail_reasons)
│   │   ├── guest.go                # Репозиторий гостевых сессий (маппинг ErrNoRows -> ErrSessionNotFound)
│   │   ├── ingest.go               # Транзакционный репозиторий импорта (мост в promo_submissions, обновление promo_codes, ingest_sources)
│   │   ├── seed.go                 # Идемпотентный сид базовых магазинов РФ (UUID / имя / домен)
│   │   ├── submissions.go          # Репозиторий заявок и модерации (promo_submissions + перенос source_* в promo_codes)
│   │   ├── staff_catalog.go        # Репозиторий админского создания магазинов/офферов (с автопривязкой pending-заявок) и manual-проверок
│   │   ├── verification.go         # Транзакционный репозиторий оркестратора проверок (TTL-кеш, коалесинг, финализация и пересчёт score)
│   │   ├── verification_public.go  # Репозиторий публичных проверок (check_only, advisory locks, лимиты 2/100, ленивая сессия) и планировщика
│   │   ├── users.go                # Адаптер auth.UserStore к таблице users
│   │   ├── catalog.sql             # Запросы публичного каталога и редактирования
│   │   ├── offers.sql              # Запросы public_offers, поиска, suggest и offer_history
│   │   ├── admin.sql               # Запросы админки магазинов, блокировок, проверок и users
│   │   ├── feedback.sql            # Запросы promo_feedback, блокировки оффера и пересчёта 7-дневного score
│   │   ├── guest.sql               # Запросы guest_sessions (CRUD, touch, rotate, batch GC)
│   │   ├── ingest.sql              # Запросы идемпотентного импорта, promo_submissions и истории изменений источников
│   │   ├── seed.sql                # SQL-запросы проверки и вставки базовых магазинов
│   │   ├── submissions.sql         # SQL-запросы дублей, promo_submissions, автопривязки заявок, создания и ручных проверок
│   │   ├── verification.sql        # SQL-запросы оркестратора, публичных проверок (check_only, лимиты, чтение из Core DB) и планировщика перепроверок
│   │   ├── catalogsql/             # Код, сгенерированный sqlc
│   │   └── *_test.go               # Интеграционные тесты, триггеры и конкурентные блокировки на PostgreSQL
│   └── httpapi/
│       ├── httpapi.go              # Сборка HTTP, health/ready, rate-limit, CSRF и маршрутизация
│       ├── catalog.go              # Связывает HTTP с доменом, NewError и публичные DTO
│       ├── catalog_write.go        # SecurityHandler (StaffBearer / AdminBearer) и PATCH/DELETE каталога
│       ├── offers.go               # Ручки /api/v1/offers*, /api/v1/search* и Offer DTO
│       ├── feedback.go             # POST /api/v1/offers/{id}/feedback, ленивый pc_guest и 7-уровневый rate-limit
│       ├── admin_merchants.go      # Ручки /api/v1/admin/merchants* и AdminMerchant DTO
│       ├── guest.go                # POST /api/v1/guest/session, разбор pc_guest и 429 TooManyRequests
│       ├── submissions.go          # Ручки /api/v1/offers/check-duplicate, /api/v1/submissions и админской модерации
│       ├── staff_catalog.go        # Ручки админского создания магазинов/офферов и ручных проверок
│       ├── verification.go         # Ручки /api/v1/admin/verification/capabilities, /api/v1/admin/offers/{id}/checks/farm, /api/v1/admin/checks/{id}*
│       ├── public_checks.go        # Публичные ручки /api/v1/checks/merchants, POST /api/v1/checks, GET /api/v1/checks/{id} с лимитами BR-810 §4.2
│       ├── oas/                    # Сервер и DTO, сгенерированные ogen
│       └── *_test.go
├── migrations/
│   ├── 000001_core_schema.sql      # Таблицы, связи и публичные представления
│   ├── 000002_admin_merchants.sql  # archived_at, verification_enabled и триггеры promo_checks
│   ├── 000003_offers_and_search.sql # Типы офферов ARD, free-поля, ad_marking, offer_history и поиск
│   ├── 000004_guest_sessions.sql   # guest_sessions и привязка к promo_codes / promo_checks
│   ├── 000005_open_sources_ingest.sql # Поля идемпотентности импорта, ingest_sources и ingest_source_changes
│   ├── 000006_submissions_and_moderation.sql # Таблица promo_submissions, статусы модерации и индексы
│   ├── 000007_offer_feedback.sql   # promo_feedback (verdict/reason/comment) и частичный UNIQUE на голос гостя
│   ├── 000008_ingest_submissions_bridge.sql # Поля идентификации/метаданных импорта на promo_submissions и частичные индексы
│   ├── 000009_verification_orchestrator.sql # merchants.slug, поля/индексы оркестратора на promo_checks, cart_test в триггере и public_offers
│   └── 000010_public_checks_and_scheduler.sql # Частичные индексы для активных проверок гостя, поиска check_only и планировщика перепроверок
├── testdata/demo_catalog.sql       # Вымышленные данные, загружаются вручную
├── config.yaml                     # Настройки без секретов
├── .golangci.yml                   # Конфигурация golangci-lint v2
├── Dockerfile                      # Собирает четыре команды (api, migrate, ingest, seed) в один образ
└── go.mod / go.sum                 # Версии Go-зависимостей
```

## Как слои взаимодействуют

```mermaid
flowchart LR
    Entry["cmd/api"] --> Config["config"]
    Entry --> Pool["database · pgxpool"]
    Entry --> Auth["auth.Authenticator"]
    Entry --> Guest["guest.Service"]
    Entry --> RL["ratelimit.MemoryLimiter"]
    Entry --> Handler["httpapi"]
    Entry --> Verif["verification.Orchestrator · poll loop · recheck scheduler"]
    Handler --> Auth
    Handler --> Guest
    Handler --> RL
    Handler --> Verif
    Handler --> Catalog["catalog.Service · Editor · AdminService · FeedbackService · SubmissionService · AdminCatalogService"]
    Verif --> Store
    Verif --> Farm["farmclient · HTTP / Disabled"]
    Auth --> Store["postgres.CatalogStore"]
    Guest --> Store
    Catalog --> Store
    Store --> DB[("PostgreSQL")]
    Migrate["cmd/migrate · Goose"] --> DB
    Seed["cmd/seed · Базовые магазины"] --> Store
    Ingest["cmd/ingest · t.me/s и official_page"] --> Store
```

1. `cmd/api` загружает конфиг, открывает пул и проверяет подключение. Потом создаёт репозиторий, передаёт его в сервис каталога и подключает HTTP.
2. Сервер, сгенерированный `ogen` из [OpenAPI](../../backend/api/openapi.yaml), разбирает запрос, а каталог проверяет значения. Например, `merchant_id` должен быть UUID, поиск не длиннее 100 символов, `limit` не больше 100. Ошибочные данные не доходят до SQL.
3. Репозиторий читает PostgreSQL параметризованными запросами через `sqlc`. Фильтр видимости один и тот же для выдачи по ID и для списков. Скрытый ресурс недоступен и по прямому адресу API.
4. Для `/api/v1/promocodes*` сервис запрашивает на один элемент больше (`limit+1`), чтобы посчитать `has_more` без отдельного `COUNT`; для расширенных ручек `/api/v1/merchants`, `/api/v1/offers*` и `/api/v1/search`, возвращающих `total`/`offers_total`/`merchants_total`, подсчёт и выборка выполняются в одной транзакции чтения PostgreSQL. HTTP преобразует результат в публичный DTO или возвращает понятный код ошибки.
5. При остановке HTTP завершает запросы в пределах таймаута, затем останавливаются фоновый GC гостевых сессий, поллер активных проверок фермы, планировщик перепроверок каталога (если включены) и cleaner rate-limiter, после чего закрывается пул БД.

Когда добавляем новый фильтр, HTTP только разбирает параметр, валидация живёт в `catalog`, а условие запроса — в репозитории. Так выборка из БД и контракт ручки проверяются отдельно.

### Что попадает в каталог

При подключении фронтенд опирается на обратно совместимые ручки `/api/v1/merchants/{id}` и `/api/v1/promocodes*`, а расширенная модель ARD (`promo_code`, `sale`, `cashback`, `free_credit`, `free_tier`, `trial`, `student`, `startup`) доступна через `/api/v1/offers*`, `/api/v1/merchants/{id}/offers`, `/api/v1/search` и `/api/v1/search/suggest`.

- Код опубликован, уже начался и не истёк, если сроки известны. `check_only` и `pending` не возвращаются ни списком, ни по ID.
- Любой подходящий `visible=false` или архивный статус магазина (`archived_at IS NOT NULL`) выключает показ: глобально, для магазина или для одного кода. `auto_check=false` не скрывает записи, а переводит `verification_enabled` в `false` и добавляет в ответ `verification_message: "Проверка временно недоступна"`; `check_button` отвечает только за показ кнопки и не останавливает фоновые проверки.
- В `apply_url` берём допустимую HTTP(S)-ссылку из кода или из магазина. Если такой ссылки нет, `apply_url` остаётся пустым. Недопустимый `site_url` возвращаем пустым, а недопустимый `source_url` опускаем. В `/api/v1/promocodes*` сумму выгоды отдаём только строкой (`benefit.value`), чтобы не терялась десятичная точность; в `/api/v1/offers*` точное строковое значение `value.value` возвращается вместе с числовым `value.amount` для совместимости с фронтовым `OfferDto`.
- `latest_check` — последняя завершённая ручная проверка текущих условий, с методом, итогом, временем и известными типом клиента и платформой. Таймаут не означает отказ и не меняет прошлую запись об успешной проверке. `reason_code`, сырой `result` и приватные автопроверки в публичный ответ не попадают.

## Конфигурация

По умолчанию Go-команды (`api`, `migrate`, `ingest`, `seed`) читают `backend/config.yaml` при запуске из `backend/`. В образе этот файл и каталог `migrations/` лежат рядом с командами в `/app`. Для локального Docker Compose параметры подключения и внешние порты задаются по `compose.local.example`, а на `test`-стенде [`deploy/compose.yaml`](../../deploy/compose.yaml) запускает одноразовый `seed` (`--profile seed`, `/app/seed`) сразу после `migrate up` и фоновый сервис `ingest` (`/app/ingest`, без открытых портов, `PROMOCODE_INGEST_INTERVAL` по умолчанию `30m`, `PROMOCODE_INGEST_DB_MAX_CONNS` по умолчанию `4`).

| Переменная | Назначение | По умолчанию |
|---|---|---|
| `PROMOCODE_CONFIG_PATH` | Другой YAML-файл настроек для Go-команд | `config.yaml` в рабочей папке |
| `PROMOCODE_HTTP_ADDR` | HTTP-адрес. Compose переопределяет на `:8080` внутри контейнера | `127.0.0.1:8080` |
| `PROMOCODE_CATALOG_WRITE_TOKEN` | Обратно совместимый серверный Bearer-токен с правами `admin` (env-only, ≥ 32 байт) | Отключён |
| `PROMOCODE_AUTH_TOKEN_SECRET` | Секрет подписи HS256 JWT для DB-backed RBAC по таблице `users` (env-only, ≥ 32 байт) | Отключён |
| `PROMOCODE_DATABASE_URL` | DSN для обеих команд | параметры `PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`, `PGSSLMODE` |
| `PROMOCODE_DB_MAX_CONNS` | Максимум соединений API | `8` |
| `PROMOCODE_STARTUP_TIMEOUT` | Сколько ждём начального подключения | `5s` |
| `PROMOCODE_SHUTDOWN_TIMEOUT` | Сколько ждём завершения HTTP-запросов | `10s` |
| `PROMOCODE_MIGRATION_TIMEOUT` | Таймаут отдельной команды миграций | `2m` |
| `PROMOCODE_MIGRATIONS_DIR` | Папка с SQL. Относительный путь — от каталога YAML-файла | `migrations` |
| `PROMOCODE_GUEST_COOKIE_SECURE` | Флаг `Secure` для cookie `pc_guest` (`true`/`false`) | `true` |
| `PROMOCODE_GUEST_SESSION_TTL` | Полный срок жизни гостевой сессии (`>= 1m`) | `2160h` (90д) |
| `PROMOCODE_GUEST_TOUCH_INTERVAL` | Debounce обновления `last_seen_at` (`<= guest_renew_after`) | `1h` |
| `PROMOCODE_GUEST_RENEW_AFTER` | Порог скользящего продления (`< guest_rotate_after`) | `360h` (15д) |
| `PROMOCODE_GUEST_ROTATE_AFTER` | Порог ротации токена (`< guest_session_ttl`) | `720h` (30д) |
| `PROMOCODE_GUEST_ROTATE_GRACE` | Grace-окно прежнего токена при параллельных запросах (`< guest_rotate_after`) | `60s` |
| `PROMOCODE_TRUSTED_PROXIES` | Доверенные CIDR прокси для `X-Forwarded-For`/`X-Real-IP` (пустое значение отключает доверие) | `127.0.0.1/32,::1/128` |
| `PROMOCODE_RATELIMIT_ENABLED` | Включение in-memory GCRA rate-limiter (`true`/`false`) | `true` |
| `PROMOCODE_RATELIMIT_MAX_KEYS` | Лимит активных ключей rate-limiter (`1..1000000`) | `100000` |
| `PROMOCODE_INGEST_INTERVAL` | Интервал фонового опроса `cmd/ingest` (`0s` — разовый прогон) | `0s` |
| `PROMOCODE_INGEST_RUN_TIMEOUT` | Таймаут одного цикла импорта | `2m` |
| `PROMOCODE_INGEST_REQUEST_TIMEOUT` | HTTP-таймаут запроса к открытому источнику | `15s` |
| `PROMOCODE_INGEST_REQUEST_DELAY` | Вежливая пауза между запросами к одному хосту | `1s` |
| `PROMOCODE_INGEST_MAX_PAGES_PER_CHANNEL` | Лимит страниц `t.me/s/` на канал за один прогон (`1..10`) | `1` |
| `PROMOCODE_INGEST_MAX_ITEMS_PER_SOURCE` | Лимит элементов на источник за прогон (`1..200`) | `30` |
| `PROMOCODE_INGEST_QUARANTINE_STATUS` | Карантинный статус новых кодов (`pending` или `check_only`) | `pending` |
| `PROMOCODE_INGEST_TELEGRAM_CHANNELS` | Переопределение списка открытых Telegram-каналов через запятую | Из `config.yaml` |
| `PROMOCODE_INGEST_OFFICIAL_PAGES` | Переопределение списка официальных страниц (`url` или `key=url`) | Из `config.yaml` |
| `PROMOCODE_INGEST_USER_AGENT` | Переопределение заголовка `User-Agent` для HTTP-клиента импорта | Встроенный `User-Agent` |
| `PROMOCODE_FARM_BASE_URL` | Базовый HTTP(S)-адрес Checker Farm Control Plane (пустое значение — stub/выключено) | Отключён |
| `PROMOCODE_FARM_SERVICE_TOKEN` | Bearer-токен для `Consumer Internal REST API` фермы (env-only, ≥ 32 байт, обязателен при заданном `PROMOCODE_FARM_BASE_URL`) | Отключён |
| `PROMOCODE_FARM_REQUEST_TIMEOUT` | HTTP-таймаут одного запроса `FarmClient` к ферме | `10s` |
| `PROMOCODE_FARM_CHECK_TIMEOUT` | Таймаут проверки корзины, передаваемый в `POST /internal/v1/checks` (`timeout_sec`) | `90s` |
| `PROMOCODE_VERIFICATION_CACHE_TTL` | TTL-кеш решающих (`applied`/`rejected`) автопроверок в `Verification Orchestrator` | `6h` |
| `PROMOCODE_VERIFICATION_POLL_INTERVAL` | Интервал фонового опроса активных задач фермы (`SyncActiveChecks`) | `5s` |
| `PROMOCODE_RECHECK_ENABLED` | Включение фонового планировщика перепроверок каталога (`true`/`false`, требует активного `PROMOCODE_FARM_BASE_URL`) | `false` |
| `PROMOCODE_RECHECK_INTERVAL` | Интервал циклов фоновых перепроверок каталога (`RunRecheckCycle`) | `15m` |
| `PROMOCODE_RECHECK_FRESHNESS_TTL` | Порог свежести `last_checked_at`, после которого опубликованный код попадает в перепроверку | `24h` |
| `PROMOCODE_RECHECK_BATCH_SIZE` | Максимум офферов за один цикл планировщика (`1..50`) | `5` |
| `PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL` | Порог глобально активных проверок, при котором планировщик уступает очередь живым запросам (`1..100`) | `20` |

Без DSN надо явно задать цель подключения через `PGHOST`, `PGPORT`, `PGDATABASE` или `PGSERVICE`. Одних настроек пользователя или TLS недостаточно.

Compose пробрасывает порт API только на loopback. `API_PORT` меняет внешний порт; в контейнере остаётся `8080`.

### Миграции

[Goose](https://github.com/pressly/goose#sql-migrations) читает файлы из `migrations/`. В одном нумерованном файле `-- +goose Up` описывает изменение, `-- +goose Down` — его обратный ход. Внешние `BEGIN/COMMIT` не нужны: Goose сам запускает миграцию в транзакции.

`cmd/migrate` использует отдельное подключение и блокировку миграций PostgreSQL. Повторный `up` пропускает уже выполненные версии. API запускается после миграции в Compose, а при ручном запуске `/ready` проверяет, что схема доступна.

## HTTP

Маршруты, схемы безопасности (`StaffBearer` для `editor`/`admin`, `AdminBearer` только для `admin`) и форматы запросов — в [OpenAPI](../../backend/api/openapi.yaml). `DELETE` скрывает запись через `visible=false`, `/api/v1/admin/merchants*` управляет видимостью, доступностью проверок и переводом магазина в архив без удаления истории проверок (`409 Conflict` при попытке изменить архивный магазин), `POST /api/v1/guest/session`, `POST /api/v1/offers/{id}/feedback`, `POST /api/v1/submissions` и `POST /api/v1/checks` (защищённые `http.NewCrossOriginProtection()` и многоуровневыми лимитами) управляют анонимной cookie `pc_guest`, краудсорс-отзывами с атомарным пересчётом `verification_score` / `fail_reasons`, ленивым приёмом кодов с потолком `2000` заявок в очереди и публичными on-demand проверками (создавая приватные `check_only` записи без автопубликации, с защитой `ADR-02` `409`, лимитом `<= 2` активных на гостя, глобальным лимитом `30/мин` и `<= 100` активных только на cache-miss без расхода на cache-hit/коалесинг); `GET /api/v1/checks/merchants` возвращает пересечение `public_merchants` с живыми `capabilities` фермы (с мягкой деградацией в `{enabled: false, items: []}` без `500`), а `GET /api/v1/checks/{id}` читает статус строго из Core DB (`Cache-Control: no-store`, без создания `guest_sessions` и без синхронного опроса фермы). `StaffBearer`-ручки `/api/v1/admin/submissions*`, `POST /api/v1/admin/merchants`, `POST /api/v1/admin/offers`, `POST /api/v1/admin/offers/{id}/checks/manual`, `GET /api/v1/admin/verification/capabilities`, `POST /api/v1/admin/offers/{id}/checks/farm`, `GET /api/v1/admin/checks/{id}` и `POST /api/v1/admin/checks/{id}/cancel` обеспечивают модерацию, пополнение каталога, ручную фиксацию результатов и оркестрацию проверок на Checker Farm. Многоуровневый GCRA rate-limiter ограничивает чтение, поиск (включая `/api/v1/offers/check-duplicate`), создание гостевых сессий, отзывы (включая защиту `(IP, offer_id)` от сброса cookie), отправку заявок, запуск и polling публичных проверок (`BR-810` §4.2) и ошибки авторизации (`429 Too Many Requests` с заголовками `Retry-After` и `RateLimit-*`).

## Проверки

- `auth`: строгая проверка HS256 JWT, статический токен и RBAC (`401`/`403`/проброс ошибок БД).
- `guest`: формат и хеширование токена `pc_guest`, `Lookup` / `PrepareCreate`, `touch`/`renew`/`rotate`, конкурентный fallback по `prev_token_hash` и очистка истёкшего grace-токена.
- `ratelimit`: `ExtractClientIP` (недоверенный RemoteAddr, цепочка `X-Forwarded-For`, fail-closed), нормализация IPv4/IPv6, GCRA, атомарность `AllowAll` и min-`tat` eviction.
- `farmclient`: `Capabilities`, `SubmitCheck`, `GetCheck`, `CancelCheck`, Bearer-авторизация, запрет утечки токена на редиректах, маппинг `400`/`401`/`404`/`409`/`422`/`5xx` и режим `DisabledClient`.
- `verification`: валидация, ADR-02 (запрет `is_personal`/`is_one_time` и эвристика случайных одноразовых токенов), kill-switch, TTL-кеш, коалесинг, отмена, дренаж ошибок submit, правило «`inconclusive` не снижает `score` и не затирает `applied`», идемпотентный `SyncActiveChecks`, публичный список доступных магазинов с мягкой деградацией, on-demand запуск и фоновый `RecheckScheduler` (`last_checked_at < 24h`, headroom `max_active_global`).
- `catalog`: валидация входных данных, генерация/нормализация `merchants.slug`, фильтры админки, отзывы (`FailReason`, `comment <= 200`), расчёт `ComputeOfferScore`, заявок/ручных проверок/офферов, ADR-02 эвристика и пагинация без БД.
- `httpapi`: вызов публичных, гостевых, отзывных, админских, verification и public-check ручек (`GET /api/v1/checks/merchants`, `POST /api/v1/checks`, `GET /api/v1/checks/{id}`, включая сквозной тест с PostgreSQL и mock Checker Farm), RBAC-матрица, CSRF `403`, ленивый откат `pc_guest`, лимиты `429` (включая `BR-810` §4.2, обход глобальной квоты на cache-hit/coalesce, лимит `<= 2` активных на гостя, смену голоса и clear-cookies), `503` потолок очереди и отключённой фермы, JSON, HTTP-ошибки (`401`/`403`/`409`/`413`/`415`/`429`/`500`/`503`) и readiness.
- `postgres`: реальные запросы, фильтры, скрытие, отключение проверок, архив, триггеры `promo_checks` (`api` и `cart_test`), автопривязка `pending`-заявок при `CreateAdminMerchant`, гостевые сессии (включая конкурентную ротацию и batch GC с `ON DELETE SET NULL`), транзакционность `promo_submissions` (advisory lock потолка, суточная квота), upsert `promo_feedback`, конкурентная модерация, ручные проверки, конкурентный коалесинг (включая `check_only` без публикации в `public_offers`), лимиты активных проверок, выборка `ListOffersDueForRecheck` и идемпотентная финализация `Verification Orchestrator` на тестовой PostgreSQL.
- `migrations`: отдельная тестовая схема для проверки применения (`Up`) и отката (`DownTo(9)`…`DownTo(0)`) миграций Goose, включая конфликт-безопасный backfill `merchants.slug` и индексы публичных проверок/перепроверок.
