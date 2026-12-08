# PROGRESS — фронтенд (BR-787)

YouTrack: BR-787 «Подключить фронтенд к реальному Core Service API» (`В разработке`), ветка `BR-787-connect-frontend-api` (от `main` `27a80b3`).

## State

- Завершены и влиты в `main` базовые страницы на моках (`BR-805`), verification gate (`BR-813`) и инфраструктура деплоя/CI (`BR-804`, `BR-812`).
- Адаптированы API-клиент и доменные модели под OpenAPI `/api/v1/merchants` и `/api/v1/promocodes` (`src/common/catalog-v1.ts`, модули `merchant`, `offer`, `search`): пагинация по `has_more`, мгновенный `404` на не-UUID без лишнего запроса к бэкенду, строгие Zod-схемы, поддержка `latest_check` (`applied` / `rejected` / `inconclusive`), `min_order_currency`, неизвестных `customer_type` / `platform` (`unknown`) и пустых `site_url` / `apply_url` без фабрикации условий.
- Переключён режим разработки по умолчанию на реальный API (`VITE_API_MOCKS=off` в `.env.development`, Vite `server.proxy` `/api → API_ORIGIN`, SSR fallback `http://127.0.0.1:8080`); `pnpm dev:mocks`, Storybook и `pnpm build:pages` остаются на MSW.
- Выделены фича-флаги `apiFeatures` (`feedback`, `submissions`); пройдены unit/contract-тесты (`pnpm test`: 11 файлов, 79 тестов) и `oxlint`/`oxfmt` по контрактному и тестовому слоям.

## Next step

- Дождаться завершения адаптации UI-компонентов и страниц под реальный API и пустые/ручные состояния проверки (`ScoreBadge`, `OfferCard`, `MerchantHeader`, `pages/*`, сторис).
- Выполнить полную проверку: `pnpm build`, `pnpm typecheck`, `pnpm lint --deny-warnings`, `pnpm lint:tokens`, `pnpm format:check`, `pnpm test`, `pnpm test:stories`, `pnpm verify:ui --base main` и smoke-проверку против локального Go API (`docker compose --profile backend up` + `backend/testdata/demo_catalog.sql`).
- Зафиксировать коммит(ы) `BR-787:` и открыть PR `BR-787-connect-frontend-api` → `main`.

## Known issues

- `@custom-media` не используется: Lightning CSS компилирует каждый CSS Module отдельно, общий `@custom-media` не виден. Брейкпоинт — литерал `(width >= 1024px)`.
- Логгер в `src/common/logger.ts`, а не в `app/integrations`: его вызывает `common/http.ts`, а `common` не может импортировать `app`. Транспорт подменяется `setLogTransport` из `app`.
- Прод: Vite `server.proxy` работает только в `dev`, а SSR ходит на бэкенд через `API_ORIGIN`; в production перед контейнерами `frontend` и `api` по-прежнему нужен reverse proxy `/api → backend`.
- Публичные эндпоинты отзывов (`feedback`), отправки кодов (`submissions`) и on-demand проверки («Проверить код») ещё не реализованы на бэкенде — в режиме реального API соответствующие формы и ссылки скрыты через `apiFeatures`.
- `Illustration/qr` (160×160) не выгружена: пока не используется ни одной страницей.
- Отступ Toast от сайдбара — `--layout-sidebar-width` в `global.css`, дублирует 240 px из `AppShell.module.css`.
- `oxfmt` 0.x и `jsPlugins` oxlint в alpha — версии зафиксированы точно.

## Rejected

- Подмена `customer_type: 'unknown'` / `platform: 'unknown'` на `'all'` или подстановка `stackable_with: []` при отсутствии поля в OpenAPI: искажает условия акции и ломает фильтрацию (`customer: 'new'`).
- Удаление MSW-режима ради реального API: Storybook, `test:stories` и статический стенд GitHub Pages (`pnpm build:pages`) зависят от MSW-моков.
- SPA на TanStack Router без SSR: SEO страниц магазинов — P0 (ADR 0001).
- `modules/ui-kit` по канону FEOD: команда выбрала `common/ui` (ADR 0002).
- Отдельный слой `shared` с ключами всех запросов: ключи живут в модулях, в `common` только соглашение.
- Открытие детали оффера P-05/P-08 модальным окном/шторкой: выбран прямой маршрут `/m/$slug/o/$offerId` и `/catalog/free/$slug` (решение по BR-805).
