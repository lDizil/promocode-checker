# Roadmap проекта «Рабочий код»

Единый план реализации продукта и бэкенда, структурированный так, чтобы каждый пункт можно было напрямую декомпозировать в задачу `BR-*` в YouTrack.

**Обозначения:**
- `[x]` — реализовано (в `main` или Figma);
- `[~]` — в разработке (есть открытый PR / активная задача `BR-*`);
- `[ ]` — запланировано к реализации.

**Связанные документы:** [ARD](ARD.md) · [GLOSSARY](../GLOSSARY.md) · [Архитектура бэкенда](backend/ARCHITECTURE.md) · [Спецификация дизайна](design/DESIGN_SPEC.md) · [CHANGELOG](../CHANGELOG.md).

---

## Фаза 0. Исследования, требования, дизайн и процессы (Выполнено)

- [x] **Провести исследования рынка, конкурентов, Telegram/права/валидации и free-офферов** (`BR-780`, `docs/research/01..04`)
- [x] **Зафиксировать требования продукта и ADR-01…ADR-08** (`BR-780`, `docs/ARD.md`, `GLOSSARY.md`)
- [x] **Настроить процесс YouTrack `BR` ↔ GitHub и правила для агентов** (`BR-804` docs, PR `#4`, `AGENTS.md`, `docs/YOUTRACK_GITHUB_INTEGRATION.md`)
- [x] **Спроектировать дизайн-систему и макеты MVP в Figma** (`BR-784`, `docs/design/DESIGN_SPEC.md`, `docs/design/PROGRESS.md`: светлая/тёмная темы, единая карточка `OfferCard`, все P0-экраны)

---

## Фаза 1. Фронтенд MVP на моках и автоматизация проверки UI (Выполнено)

- [x] **Собрать основу фронтенда** (`BR-786`, PR `#7`): роутинг, дизайн-токены, UI-компоненты, строгие Zod-DTO контракты, MSW-моки, CI-проверки `.github/workflows/frontend.yml`
- [x] **Настроить цикл проверки UI для агентов** (`BR-813`, PR `#9`): Playwright-верификация, visual diff, артефакты PR, git-хуки `.githooks/`
- [x] **Сверстать базовые экраны MVP на моках** (`BR-805`, PR `#10`): главная, каталог (включая «Бесплатно»), страница магазина, карточка оффера, поиск и подсказки, форма «Прислать код», «Как мы проверяем», контакты, privacy, 404/error/offline

---

## Фаза 2. Архитектура и фундамент бэкенда (В работе)

- [~] **Спроектировать верхнеуровневую архитектуру бэкенда и фермы проверок** (`BR-781`, PR `#12`, `docs/backend/ARCHITECTURE.md`) — схемы сервисов, обоснование систем, три оси статусов, идемпотентность попыток, опрос статусов через `Consumer Internal REST API` и два переключателя магазина в админке
- [~] **Подготовить каркас Go-бэкенда и локальный PostgreSQL** (`BR-809`, PR `#6`): конфиг, пул, `/health`, `/ready`, Docker Compose и CI.
- [ ] **Собрать общую обзорную схему проекта для команды** (`BR-785`)
- [~] **Схема Core DB и API чтения каталога** (`BR-782`): миграции Goose, внешние ключи и чтение магазинов и промокодов по UUID. [Схема и правила хранения](backend/DATABASE.md)
- [x] **Спроектировать гостевой доступ и лимиты запросов** (`BR-810`): `HttpOnly; SameSite=Lax` гостевая сессия для `feedback` / `submissions` / `checks`, rate-limiting; зафиксировать критерий, когда понадобится вход по одноразовой ссылке на почту. [Спецификация](backend/specs/BR-810-guest-access.md)
- [x] **Изучить официальные и партнёрские API магазинов** (`BR-811`): Admitad Coupons API, Adv.Cake Publisher API + проверка возможностей 5–7 приоритетных магазинов (Самокат, Яндекс Лавка, Магнит, Пятёрочка, Ozon и др.) → для MVP (без юрлица и партнёрской модерации) выбран контур открытых источников (Telegram `t.me/s/` / MTProto + `change_hash` + краудсорс) и 2 пилотных магазина для Веб-чекера Фазы 4: Яндекс Лавка и Купер; Admitad/Adv.Cake отложены на пост-MVP. [Отчёт](research/05-merchant-apis.md)
- [x] **Настроить CI сборки и тестов бэкенда** (`BR-804`): `go build`, `go test -race`, `golangci-lint`, интеграционные тесты подключения и миграций с `postgres:18-alpine`, деплой mock UI + Storybook на GitHub Pages, SemVer-релизы и публикация образов в GHCR

---

## Фаза 3. Core Service MVP и подключение фронтенда

Цель фазы: рабочий продакшн-сайт с реальным бэкендом, каталогом из партнёрских API, краудсорс-проверкой и админкой — без блокировки на разработку фермы.

- [x] **Реализовать слой хранения (`internal/storage`) и тестовые сиды** (`BR-819`) — репозитории на `pgxpool`, транзакции, хранение всех типов офферов и `offer_history`, начальные данные для локального запуска и `test`-стенда (`backend/testdata/demo_catalog.sql`)
- [x] **Реализовать Public REST API каталога и поиска** (`BR-819`, фронтенд подключён в `BR-820`):
  - `GET /api/v1/merchants` (`?category=&featured=&search=`), `GET /api/v1/merchants/{id}`, `GET /api/v1/merchants/{id}/offers`
  - `GET /api/v1/offers` (`?category=&kind=&type=&customer_type=&min_order_max=&available_in_rf=&sort=&search=`), `GET /api/v1/offers/recent`, `GET /api/v1/offers/{id}`
  - `GET /api/v1/search?q=`, `GET /api/v1/search/suggest?q=` (+ совместимые `/api/v1/promocodes*`)
- [x] **Реализовать гостевые сессии и rate-limiting API** (`BR-815`) — миграция `000004_guest_sessions.sql`, `POST /api/v1/guest/session` (`pc_guest` `HttpOnly; SameSite=Lax; Secure`), `http.CrossOriginProtection`, многоуровневый GCRA rate-limiter с контрактом `429` и проброс `pc_guest` в `api-proxy.ts` ([спецификация BR-810](backend/specs/BR-810-guest-access.md))
- [x] **Реализовать API отзывов и движок расчёта `Score`** (`BR-816`) — `POST /api/v1/offers/{id}/feedback`, привязка к гостевой сессии (ленивое создание в одной транзакции + upsert «Изменить»), 7-уровневый rate-limit, пересчёт `score` (0–100), экспоненциальное затухание свежести, агрегация `fail_reasons` и проксирование в `api-proxy.ts`
- [x] **Реализовать приём присланных кодов (`Submission`) и проверку дублей** (`BR-817`) — `POST /api/v1/submissions`, `GET /api/v1/offers/check-duplicate`, очередь модерации
- [x] **Реализовать админку каталога и управления магазинами** (`BR-814`, `BR-817`, `BR-821`):
  - [x] управление магазинами и DB-backed RBAC (`BR-814`): список/деталь `/api/v1/admin/merchants*` только для `admin`, видимость (`visible / hidden / archived`, при скрытии фон может продолжать проверки, возврат вручную), `verification_enabled` (kill-switch — отключает новые `api`-проверки триггером БД и отдаёт «Проверка временно недоступна» в каталоге) и архивирование с сохранением истории проверок (`000002_admin_merchants.sql`);
  - [x] веб-интерфейс админки (`BR-821`): BFF на `createServerFn` + `HttpOnly` cookies (`admin_token`, `admin_role` для `admin` и `editor` без лишних `403`), `AdminShell`, список, создание (`CreateMerchantDrawer`) и карточка магазина, видимость, kill-switch, архивация, редактирование/скрытие промокодов, очередь модерации `/admin/submissions` (`PublishSubmissionDrawer` + `RejectSubmissionDialog`), раздел `/admin/offers` (`CreateOfferDrawer` для всех 8 типов офферов и `erid`, `ManualCheckDrawer`) и отображение «Проверка временно недоступна» на витрине;
  - [x] модерация `submissions` (опубликовать / отклонить) и создание магазинов/офферов (`BR-817`, `BR-821`);
  - [x] ручная запись результата проверки (`manual` fallback с указанием метода, даты и условий — `BR-817`, `BR-821`).
- [x] **Реализовать импорт каталога из открытых источников и официальных страниц** (`BR-818`, [отчёт BR-811](research/05-merchant-apis.md)) — source-agnostic пайплайн (`SourceAdapter` → Collector → Extractor/Normalizer → Storage), сборщик открытых Telegram-каналов `t.me/s/` (включая пилотные `@yandex_lavka_tg` и `@kuper_ru`), мониторинг официальных страниц по `change_hash` (`yandex.ru/legal/promocode_eda`, `vkusvill.ru/offers/`), карантин (`pending`/`check_only`), фильтр `ADR-02`, идемпотентный ключ `(source_adapter, source_key, external_id)` и обновление условий/`source_seen_at` без записи в `promo_checks` и без перезаписи `last_checked_at`; партнёрские API Admitad / Adv.Cake перенесены в пост-MVP Фазу 6
- [x] **Связать парсеры открытых источников с модерацией админки, добавить сид базовых магазинов и запустить фоновый `ingest` в деплое** (`BR-822`) — миграция `000008_ingest_submissions_bridge.sql`, идемпотентный мост `cmd/ingest` → `promo_submissions` (`/admin/submissions`, резерв 500 мест под пользовательские заявки внутри потолка `2000`, перенос `source_*` в `promo_codes` при публикации и обновление уже опубликованных офферов без дублей и без воскрешения `published`/`rejected`), идемпотентный сид 8 базовых магазинов РФ (`cmd/seed`, `/app/seed`, профиль `seed` в `deploy/compose.yaml`) и фоновый сервис `ingest` (`PROMOCODE_INGEST_INTERVAL`, без открытых портов) с безопасным откатом в `deploy/deploy.sh`
- [x] **Реализовать `Verification Orchestrator` и интерфейс `FarmClient`** (`BR-823`) — миграция `000009_verification_orchestrator.sql` (`merchants.slug`, колонки и индексы оркестрации на `promo_checks`, поддержка `cart_test` в триггере `enforce_promo_check_merchant_state()` и `public_offers`), клиент `internal/farmclient` (`HTTPClient` + `DisabledClient` stub по общему контракту `Consumer Internal REST API` с `BR-824`), оркестратор `internal/verification` (kill-switch, `ADR-02`, TTL-кеш, дедупликация активных задач, идемпотентный учёт `UNIQUE (farm_job_id)`, правило «`inconclusive` не затирает прошлый `applied` и не снижает `score`», фоновый поллер `SyncActiveChecks`), админские ручки `/api/v1/admin/verification/capabilities`, `/api/v1/admin/offers/{id}/checks/farm`, `/api/v1/admin/checks/{id}` и `/api/v1/admin/checks/{id}/cancel`, а также автопривязка `pending`-заявок при `CreateAdminMerchant`
- [x] **Подключить фронтенд к реальному `Core Service` API** (`BR-787`, `BR-820`) — переключить каталог, бесплатные офферы, карточки магазинов/офферов и серверный поиск/подсказки на `/api/v1/merchants*`, `/api/v1/offers*` и `/api/v1/search*` со строгим Zod-парсингом, подключить живые отзывы (`POST /api/v1/offers/{id}/feedback` с `pc_guest`) и форму отправки кодов с проверкой дублей (`POST /api/v1/submissions`, `GET /api/v1/offers/check-duplicate`), сохранить MSW-режим для `dev:mocks`, Storybook и GitHub Pages («Проверить код» on-demand — Фаза 5 поверх `/api/v1/checks`)
- [~] **Настроить выкладку на `test` и `prod`** (`BR-812`, `BR-822`) — ручной деплой `test` из GitHub Actions с миграциями, идемпотентным сидом базовых магазинов, фоновым `ingest`, smoke-проверкой и откатом реализован (`deploy/`, `.github/workflows/deploy-test.yml`); автоматический деплой `prod` из `main` после CI — следующим этапом

---

## Фаза 4. Checker Farm v1 — Control Plane и Web Runner (Playwright)

Цель фазы: отдельный сервис фермы проверок для веб-корзин (`web` и `mobile_web`), обкатанный сначала через ручной запуск из админки.

- [x] **Согласовать ADR по тестовым сессиям фермы** (`BR-824`, [ADR-09](backend/adr/ADR-09-checker-farm-test-sessions.md)) — зафиксированы границы использования выделенных тестовых аккаунтов и браузерных сессий относительно `ARD.md` (D-06, N-03, ADR-06) и утверждены пилотные веб-магазины **Яндекс Лавка** (`yandex-lavka`) и **Купер** (`kuper`) по результатам `BR-811`
- [x] **Поднять каркас `Checker Farm Control Plane` (Go) и `Farm DB` (PostgreSQL)** (`BR-824`, `farm/`) — изолированный Go-модуль, `cmd/control-plane`, `cmd/migrate`, шифрование секретов сессий и прокси (AES-256-GCM), `Dockerfile`, CI `.github/workflows/farm.yml`, миграция `000001_farm_schema.sql` (`nodes`, `devices`, `sessions`, `proxies`, `adapters` с пилотными сидами, `farm_jobs`, `farm_job_artifacts`)
- [x] **Реализовать `Consumer Internal REST API`** (`BR-824`, доступ по `FARM_CONSUMER_TOKEN` для `Core Service`): `GET /internal/v1/capabilities`, `POST /internal/v1/checks` (с `idempotency_key` → `202 Accepted`, `409` при конфликте, `422` при недоступном адаптере), `GET /internal/v1/checks/{job_id}`, `POST /internal/v1/checks/{job_id}/cancel`
- [x] **Реализовать `Farm Admin REST API`** (`BR-824`, доступ по `FARM_ADMIN_TOKEN`): просмотр и управление нодами/устройствами/сессиями/прокси (`active | draining | disabled`, ротация зашифрованных `auth_state` без раскрытия plaintext), адаптерами и сбросом circuit breaker, журнал заданий `/admin/v1/jobs`, `/admin/v1/jobs/{job_id}/debug` и безопасная выдача артефактов
- [x] **Реализовать `Dispatcher & Pool Manager` и фоновый Reaper** (`BR-824`) — транзакционный подбор по приоритету (`admin > user_request > scheduled`), per-merchant `max_rps`, подбор здоровой сессии по региону и `last_used_at`, cooldown, circuit breaker (`closed → open → half_open`), возврат истёкших lease и перевод неактивных нод в `offline`; чтение итогов со стороны Core через polling `GET /internal/v1/checks/{job_id}`
- [x] **Описать Protobuf-контракт и реализовать `gRPC Server`** (`BR-824`, `farm/proto/farm/v1/runner.proto`) — `RegisterNode`, двунаправленный стрим `Heartbeat`, `LeaseJob`, `ReportResult` (проверка `x-farm-node-token` и опциональный TLS/mTLS)
- [x] **Реализовать `Web Runner Node` (gRPC-агент + Playwright) и 2 пилотных веб-адаптера (`yandex-lavka`, `kuper`)** (`BR-825`, `farm/runners/web/`) — gRPC-агент поверх `runner.proto` (`RegisterNode`, стрим `Heartbeat` с реконнектом и обработкой директив `draining`/`disabled`, `LeaseJob`, `ReportResult`, семафор `FARM_MAX_CONCURRENT_BROWSERS=1`), изолированные `BrowserContext` для `Desktop Web` и `Mobile Web` (`storageState` + опциональный proxy), сетевой блокировщик оплаты и оформления заказа `PaymentGuard`, пилотные адаптеры **Яндекс Лавка** (`yandex-lavka`) и **Купер** (`kuper`) с обязательным cleanup в `finally`, сохранением PNG-скриншота и отредактированного лога при `inconclusive`, CLI захвата тестовых сессий `capture-session`, `Dockerfile` и CI `.github/workflows/farm-web-runner.yml`
- [x] **Включить запуск проверки на ферме из админки** (`BR-826`) — в админке добавлены индикатор статуса Checker Farm (`GET /api/v1/admin/verification/capabilities`), кнопка «На ферме» и панель `FarmCheckDrawer` (выбор контекста, запуск `POST /api/v1/admin/offers/{id}/checks/farm`, live-поллинг `GET /api/v1/admin/checks/{id}?refresh=true`, отмена `POST /api/v1/admin/checks/{id}/cancel`, русскоязычная обработка статусов и ошибок) на `/admin/offers` и карточке магазина
- [ ] **Провести контрольную проверку на эталонном наборе промокодов** (`BR-789`) — подтвердить корректную классификацию `applied` (со скидкой), `rejected` (просрочен / невыполненные условия), `inconclusive` (капча / недоступность магазина)

---

## Фаза 5. Пользовательская проверка «Проверить код» и Android Runner (`app-only`)

Цель фазы: открыть проверку промокода пользователям (по магазинам с доступной проверкой) и закрыть акции «только в мобильном приложении».

- [x] **Реализовать публичный API on-demand проверки в `Core Service`** (`BR-827`) — `GET /api/v1/checks/merchants`, `POST /api/v1/checks`, `GET /api/v1/checks/{id}` (чтение статуса строго из Core DB, `Cache-Control: no-store`); выбор магазина ограничен пересечением `public_merchants` с живыми `capabilities` фермы и `verification_enabled` (мягкая деградация без `500`); полный контракт `BR-810` §4.2 (`CrossOriginProtection`, IP/subnet/session/global лимиты без расхода глобальной квоты на cache-hit и коалесинг, до 2 активных проверок на гостя и 100 глобально, ленивое создание `pc_guest` в транзакции); защита `ADR-02` (`409` для персональных/одноразовых кодов) и приватные `check_only` записи без автопубликации (публикация в каталог вынесена в `/submit`)
- [x] **Добавить UI-сценарий «Проверить код» на фронтенде** (`BR-828`) — страница `/check` (`frontend/src/modules/check/`), расширение whitelist `api-proxy.ts` для `POST /api/v1/checks` с CSRF/64 KiB/`pc_guest` и заголовками `429`, выбор магазина из доступных (`GET /api/v1/checks/merchants`), ввод кода и контекста, live-поллинг статусов («На проверке», «Применился + скидка», «Не подошёл по условиям», «Не удалось проверить», «Проверка временно недоступна»), отдельный CTA перехода на `/submit` с предзаполнением (или в каталог, если код уже опубликован) и обновление страницы «Как мы проверяем» (`verification.tsx`)
- [x] **Запустить фоновые перепроверки каталога по расписанию** (`BR-827`) — конфигурируемый планировщик `RecheckScheduler` (`PROMOCODE_RECHECK_*`, по умолчанию выключен) в `cmd/api` для поддержания `last_checked_at < 24ч` у опубликованных кодов доступных магазинов с учётом `batch_size`, `max_active_global` и приоритета `scheduled`
- [ ] **Реализовать `Android Runner Node` (`gRPC Agent + ADB + UiAutomator2`)** — работа на Android-эмуляторах (для разработки и CI) и на реальных Android-телефонах по USB (`is_physical = true`, отключение автообновлений Google Play, мониторинг батареи/heartbeat и watchdog на отвал ADB)
- [ ] **Реализовать адаптеры `app-only` магазинов** (по отдельной задаче на каждый магазин: Самокат, Яндекс Лавка, Магнит, Пятёрочка и др., с привязкой к контрольному набору `BR-789`)

---

## Фаза 6. Post-MVP и развитие (бэклог)

Реализуется после подтверждения продуктового спроса на MVP:

- [ ] **Юридическая подготовка монетизации** (L-01): ИП/юрлицо, договор с ОРД, передача данных и маркировка `erid`
- [ ] **Подключение партнёрских API (Admitad Coupons, Adv.Cake Publisher)** — коннекторы поверх `SourceAdapter` после оформления юрлица/самозанятости и модерации площадок (решение `BR-811`)
- [ ] **Масштабирование фермы**: вынос Runner Nodes на отдельные хосты (локальный мини-ПК с USB-хабом телефонов к облачному Control Plane, дополнительные Playwright-ноды), переключение доставки результатов на HMAC webhook
- [ ] **Личные аккаунты и история между устройствами** (`BR-810`, 152-ФЗ): вход по одноразовой ссылке на почту, уведомление РКН, локализация ПД ([спецификация](backend/specs/BR-810-guest-access.md))
- [ ] **Отложенные продуктовые фичи (ADR-08)**: подписки на магазины и ключевые слова, режим подбора под личную корзину (F-06), боты MAX и Telegram, партнёрские каналы
- [ ] **Дополнительные улучшения**: LLM-извлечение условий с confidence (D-05), сравнение выгоды «код + кешбэк + баллы» (F-07), браузерное расширение (P2), умное расписание перепроверок под периодичность акций

### Осознанно вне скоупа

- **iOS Runner Node** — официальная автоматизация реальных iPhone (`WebDriverAgent / XCUITest`) требует платного Apple Developer аккаунта и macOS-хоста; мобильные акции закрываются через Android.
- **Скрейпинг закрытых Telegram-каналов** (ADR-02) и **инструменты обхода KYC/гео** (ADR-06).
- **Публикация и автопроверка персональных / одноразовых кодов** (ADR-02).
