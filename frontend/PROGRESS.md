# PROGRESS — фронтенд (BR-821, часть 1)

YouTrack: BR-821 «Сделать базовый интерфейс админки на фронтенде» (`В разработке`), ветка `BR-821-admin-merchants-ui` (от `origin/main` `e58e575`).

## State

- Завершены и влиты в `main`: `BR-786`, `BR-813`, `BR-805`, `BR-787` (подключение каталога к v1 API) и бэкенд `BR-814` (админка магазинов и DB-backed RBAC).
- Поддержаны новые поля публичного API из `BR-814` (`verification_enabled`, `verification_message`) в `common/catalog-v1.ts`, `merchant`, `offer`, `OfferCard`, `pages/merchant.tsx` и `pages/offer.tsx` («Проверка временно недоступна» без стирания `latest_check`).
- Расширен `common/ui`: добавлены `Switch` (`@ui-sdk/react/switch`) и `AlertDialog` (`@ui-sdk/react/alert-dialog`) со сторис и a11y-тестами; расширены `Button` (`variant="danger"`, `loading`), `TextField` (`password`, `datetime-local`, `autoComplete`), `Tag` (`warning`, `neutral`), `Drawer` (`size="md"`), `Icon/icons.ts`.
- Реализован модуль `modules/admin/` по FEOD:
  - BFF на `createServerFn` (`admin.functions.ts`) с `HttpOnly; SameSite=Strict; Path=/` cookie `admin_token` и проксированием `Authorization: Bearer` к `API_ORIGIN` (публичный `api-proxy.ts` остался строго `GET`/`HEAD`); для `VITE_STATIC_DEMO=on` (GitHub Pages) — клиентский in-memory MSW fallback (`admin.api.ts`).
  - Строгие Zod-схемы (`admin.dto.ts`), чистые модели и diff-патч-билдеры (`admin.ts`, `merchant-patch.ts`, `promocode-patch.ts`) с unit-тестами, stateful MSW-моки (`admin.mocks.ts`) с демо-токенами `demo-admin-token` / `demo-editor-token`.
  - Отдельный `AdminShell` (`noindex, nofollow`, без публичного поиска/футера, декларативный `ADMIN_NAV` с заделом под `BR-817`), экран входа (`AdminLoginCard`), таблица/карточки магазинов (`AdminMerchantsTable` + `AdminMerchantsToolbar`), подтверждение архивации по названию (`ArchiveMerchantDialog`), карточка магазина (`MerchantEditForm`, `PromoCodeList`, `PromoCodeEditDrawer` + подтверждение скрытия промокода).
- Пройдены `oxfmt --check`, `tsc --noEmit`, `oxlint` (0 ошибок/предупреждений, 345 файлов), `lint:tokens` (259 файлов), `pnpm test` (15 файлов, 96 тестов), `pnpm test:stories` (64 файла, 322 теста, axe a11y + геометрия), `pnpm test:verify` (28/28), `pnpm build` и `pnpm build:pages`.
- Пройдены живая проверка в изолированном браузере (`chrome-devtools` MCP) и 12-шаговый E2E против реального Go API + PostgreSQL 18 + production Nitro SSR (403 для `editor` JWT, вход `admin` JWT с `HttpOnly` cookie, перезагрузка с сохранением сессии, kill-switch с отражением «Проверка временно недоступна» на `/m/<id>`, `PATCH` магазина 204, `PATCH`/`DELETE` промокода 204, архивация 200 -> read-only и 404 на витрине, выход).
- Пройдена визуальная и геометрическая проверка `pnpm verify:ui --base origin/main` (16 сценариев, 62 снимка; 0 регрессий на 11 публичных экранах; проверены 5 новых сценариев админки в Light/Dark × Mobile/Desktop).

## Next step

- Создать GitHub Issue `[BR-821]` (локально `gh` не авторизован), закоммитить ветку `BR-821-admin-merchants-ui` с префиксом `BR-821:` и открыть PR в `main`.
- После merge оставить `BR-821` в `В разработке` до готовности бэкенда `BR-817` (очередь `submissions`, создание магазинов/кодов, ручная проверка `manual`).

## Known issues

- У бэкенда пока нет `/auth/me` и read-only `StaffBearer`-ручек — вход в `/admin` проверяется через `GET /api/v1/admin/merchants?limit=1` (роль `admin`), для `editor` показывается понятное сообщение о нехватке прав до `BR-817`.
- `GET /api/v1/promocodes?merchant_id=<id>` читает `public_promo_codes`, поэтому у скрытого или архивного магазина список кодов недоступен — UI показывает явную подсказку со счётчиком `promo_code_count` из БД.
- `@custom-media` не используется: Lightning CSS компилирует каждый CSS Module отдельно; брейкпоинт — литерал `(width >= 1024px)`.
- `oxfmt` 0.x и `jsPlugins` oxlint в alpha — версии зафиксированы точно.

## Rejected

- Хранение админского Bearer-токена в `localStorage`/`sessionStorage` и открытие мутаций/Authorization на публичном `api-proxy.ts`: выбран TanStack Start BFF + `HttpOnly` cookie.
- Отображение неактивных заглушек «Скоро» для `BR-817` в меню админки: оставлен чистый UI с декларативным `ADMIN_NAV` под расширение.
- Размытие архивных строк через CSS `opacity`: снижает контраст `text-muted` ниже WCAG 4.5:1 (поймано axe); заменено токенным фоном и бейджем «В архиве».
