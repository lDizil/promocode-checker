# Changelog

Все заметные изменения проекта фиксируются в этом файле.
Формат основан на [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), каждая запись привязывается к задаче `BR-*` из YouTrack.

## [Unreleased]

### Added
- `BR-821`: реализована первая часть веб-интерфейса админки (`/admin/merchants`, `/admin/merchants/$merchantId`) поверх готового бэкенда `BR-814` и `PATCH`/`DELETE` каталога: BFF-авторизация через TanStack Start server functions и `HttpOnly` cookie `admin_token` (`admin`-доступ), отдельный `AdminShell` в дизайн-токенах «Рабочий код» (`noindex, nofollow`), управление видимостью и независимым kill-switch проверки промокодов, необратимая архивация с подтверждением по названию магазина, редактирование реквизитов магазина и промокодов (`Drawer`), новые примитивы `common/ui/Switch` и `common/ui/AlertDialog`, а также отображение «Проверка временно недоступна» на публичной витрине при `verification_enabled=false`.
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
