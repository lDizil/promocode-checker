# Changelog

Все заметные изменения проекта фиксируются в этом файле.
Формат основан на [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), каждая запись привязывается к задаче `BR-*` из YouTrack.

## [Unreleased]

### Added
- `BR-815`: реализованы анонимные гостевые сессии без ПД (`000004_guest_sessions.sql`, `internal/guest`, `POST /api/v1/guest/session` с host-only cookie `pc_guest` `HttpOnly; SameSite=Lax; Secure`, скользящим продлением, ротацией с 60-секундным grace-окном и фоновой сборкой мусора), многоуровневый 64-шардовый GCRA rate-limiter (`internal/ratelimit`, `ExtractClientIP` по `X-Forwarded-For` справа налево с fail-closed, `http.NewCrossOriginProtection()`, двухфазный `Auth-Fail Guard`, ответ `429` с заголовками `Retry-After` / `RateLimit-*`), расширение `api-proxy.ts` для `POST /api/v1/guest/session` и `pc_guest`, SSR-проброс `X-Forwarded-For` через `registerSsrRequestHeaderReader`, описание `pc_guest` на `/privacy` и настройка подсетей `DOCKER_SUBNET` / `PROMOCODE_TRUSTED_PROXIES` в Compose.
- `BR-810`: спроектированы гостевой доступ без персональных данных (`pc_guest` `HttpOnly; SameSite=Lax; Secure` → `SHA-256` в `guest_sessions`, привязка к отзывам, отправкам кодов и проверкам, проброс через `api-proxy.ts`), многоуровневый rate-limiting с контрактом `429 Too Many Requests` и схема входа по одноразовой ссылке на почту для Post-MVP (152-ФЗ, защита от перебора и link-prefetchers) в `docs/backend/specs/BR-810-guest-access.md`.
- `BR-819`: расширена модель каталога и поиска под требования ARD: миграция `000003_offers_and_search.sql` с поддержкой 8 типов офферов (`promo_code`, `sale`, `cashback`, `free_credit`, `free_tier`, `trial`, `student`, `startup`), полями `free`-офферов (`available_in_rf`, `availability_reason`, `requirements`, `clock_start`, `after_end`, `gotchas`, `eligibility`, `how_to_get`), источником (`source_*`), рекламной маркировкой (`ad_advertiser`, `ad_inn`, `ad_erid`), представлением `public_merchant_profiles` и таблицей истории `offer_history` без удаления завершённых карточек (`expired`/`ended`); в OpenAPI и бэкенд добавлены `/api/v1/offers`, `/api/v1/offers/recent`, `/api/v1/offers/{id}`, `/api/v1/merchants/{id}/offers`, расширенные поля `MerchantDto` на `/api/v1/merchants*`, серверные `/api/v1/search` и `/api/v1/search/suggest` с RU/EN фонетической транслитерацией и `did_you_mean`, а также серверная фильтрация и сортировка на стороне PostgreSQL при сохранении полной обратной совместимости с `/api/v1/promocodes*`; обновлены `backend/testdata/demo_catalog.sql`, `docs/backend/DATABASE.md`, `docs/backend/STRUCTURE.md` и `docs/ROADMAP.md`.
- `BR-811`: исследованы открытые источники и API (открытые Telegram-каналы, страницы акций, MCP ВкусВилла и Самоката), партнёрские сети (`Admitad Coupons API`, `Adv.Cake Publisher API`) и 8 приоритетных магазинов (`Самокат`, `Яндекс Лавка`, `Магнит`, `Пятёрочка`, `Ozon`, `Wildberries`, `Купер`, `ВкусВилл`); с учётом границы MVP (без юрлица и партнёрской модерации) выбран открытый контур сбора для `BR-818` и пилот для `BR-789` (`Яндекс Лавка` и `Купер`), партнёрские сети перенесены на пост-MVP — [docs/research/05-merchant-apis.md](docs/research/05-merchant-apis.md).
- `BR-814`: добавлены админское управление магазинами (`/api/v1/admin/merchants*`: список с фильтрами и поиском, скрытие/возврат из каталога и поиска, временное отключение/возобновление проверки промокодов с сообщением «Проверка временно недоступна» в публичном каталоге и архивирование с сохранением истории проверок), DB-backed RBAC (`admin` / `editor` по таблице `users` с HS256 JWT через `PROMOCODE_AUTH_TOKEN_SECRET` и обратной совместимостью с `PROMOCODE_CATALOG_WRITE_TOKEN`) и миграция `000002_admin_merchants.sql` с триггерной защитой `promo_checks`.
- `BR-812`: настроена ручная выкладка `test`-стенда из GitHub Actions (`.github/workflows/deploy-test.yml`) с выбором ветки/SHA, сборкой образов в GHCR, изолированным Compose-стеком (`deploy/compose.yaml`), smoke-проверкой и автоматическим/ручным откатом (`deploy/deploy.sh`, `deploy/tests/deploy_test.sh`, `.github/workflows/deploy-check.yml`, `deploy/README.md`, `README.md`).
- `BR-804`: настроен строгий Go-линтер (`backend/.golangci.yml`, `golangci-lint v2`), `buildinfo`-версионирование бинарников и расширенный `backend.yml` (линтер, сборка, миграции, `-race` тесты с `postgres:18-alpine`, smoke-test `/health`/`/ready`, проверка Compose и `backend/Dockerfile`).
- `BR-804`: добавлен деплой статического тестового UI с MSW-моками вместе со Storybook (`/storybook/`) на GitHub Pages (`.github/workflows/pages.yml`, `pnpm build:pages`).
- `BR-804`: настроены SemVer-релизы с GitHub Releases и Go-архивами (`.github/workflows/release.yml`), публикация multi-arch Docker-образов `backend` и `frontend` в GHCR (`.github/workflows/images.yml`) и бейджи в `README.md`.
- `BR-809`: Go API с проверками `/health` и `/ready`, локальный запуск с PostgreSQL через Docker Compose и CI для бэкенда.
- `BR-781`: верхнеуровневая архитектура бэкенда и фермы проверок (`Core Service` + `Checker Farm Control Plane` + `gRPC` Runner Nodes) в `docs/backend/ARCHITECTURE.md`.
- `BR-781`: подробный план реализации проекта по фазам в `docs/ROADMAP.md`.
- `BR-781`: добавлен `CHANGELOG.md` и правило его обязательного обновления в `AGENTS.md`.

### Changed
- `BR-787`: фронтенд адаптирован к OpenAPI `/api/v1/*` бэкенда (`merchants`, `promocodes`) со строгой Zod-валидацией; `pnpm dev` переключён на реальный API через proxy (`VITE_API_MOCKS=off`, SSR `API_ORIGIN`) с сохранением `pnpm dev:mocks`, Storybook и GitHub Pages на MSW; неподключённые формы отзывов и отправки кодов скрываются в режиме реального API.

## [0.1.0] - 2026-11-23

### Added
- `BR-805` (PR `#10`): свёрстаны базовые экраны фронтенда MVP на моках (главная, каталог, страница магазина, карточка оффера, поиск и подсказки, отправка кода, «Как мы проверяем», контакты, privacy, состояния ошибок и offline).
- `BR-813` (PR `#9`): добавлен цикл автоматической проверки UI для агентов (Playwright, visual diff, артефакты PR, git-хуки `.githooks/`).
- `BR-786` (PR `#7`): создана основа фронтенда (роутинг, дизайн-токены, UI-кит, Zod-DTO контракты, MSW-моки, CI `frontend.yml`).
- `BR-804` (PR `#4`): настроены и задокументированы правила работы агентов и интеграция YouTrack `BR` ↔ GitHub (`AGENTS.md`, `docs/YOUTRACK_GITHUB_INTEGRATION.md`).
- `BR-780`, `BR-784`: добавлены требования продукта (`docs/ARD.md`), глоссарий (`GLOSSARY.md`), исследования (`docs/research/01..04`), спецификация дизайна и прогресс макетов Figma (`docs/design/`).
