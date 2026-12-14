# PROGRESS — фронтенд (BR-820 + BR-821, часть 2)

YouTrack: `BR-820` «Подключить отзывы, отправку кодов, поиск и модерацию на фронтенде» и `BR-821` «Сделать базовый интерфейс админки на фронтенде» (`В разработке`), ветка `BR-820-reviews-submissions-admin` (от `origin/main` `9f2ef712`).

## State

- Завершены и влиты в `main`: `BR-786`, `BR-813`, `BR-805`, `BR-787`, `BR-814`, `BR-815`, `BR-816`, `BR-817`, `BR-818`, `BR-819` и первая часть `BR-821` (`9f2ef712`).
- Реализована полная интеграция публичной витрины с живым API v1 (`BR-820`):
  - включены `apiFeatures = { feedback: true, submissions: true }`, расширен `ApiError` (`serverMessage`, `retryAfterSeconds` + `Retry-After`) и изолирован проброс `pc_guest` при SSR-чтениях и same-origin мутациях;
  - подключены отзывы `POST /api/v1/offers/{id}/feedback` с `FailReasonSheet`, идемпотентным «Изменить», русскими сообщениями для `409`/`429`/`503` и маппингом enum-причин бэкенда (`formatFailReasonLabel`), а также форма `/submit` (`POST /api/v1/submissions`, `GET /api/v1/offers/check-duplicate`) с поддержкой UUID-магазинов и непривязанного `merchant_name`;
  - в режиме `!isMockApi` каталог, бесплатные программы (`free`), карточки магазинов/офферов, `erid`, 5-й тип источника `user_forward` и поиск/подсказки полностью переведены на `/api/v1/merchants*`, `/api/v1/offers*`, `/api/v1/search` и `/api/v1/search/suggest` со строгими OpenAPI Zod-схемами и защитой `!isV1Uuid -> 404` (ветки MSW сохранены без регрессий).
- Реализована вторая часть веб-интерфейса админки (`BR-821` поверх `BR-817`):
  - двухшаговая rate-limit-safe классификация ролей `editor` / `admin` в BFF (`HttpOnly; SameSite=Strict` cookies `admin_token` + `admin_role`), редирект `editor` с `/admin` и `/admin/merchants*` на `/admin/submissions` до монтирования `AdminBearer`-запросов (0 ответов `403`);
  - очередь модерации `/admin/submissions` с фильтрами, предупреждением по эвристике персональных кодов (`ADR-02`), `PublishSubmissionDrawer` (`forbidPersonal`, `ad_marking`, встроенный `CreateMerchantDrawer` с автоподстановкой нового магазина) и `RejectSubmissionDialog` (с обработкой `409`);
  - раздел `/admin/offers` для `editor` и `admin`, `CreateOfferDrawer` (все 8 `OfferType`, условия `free`-программ, источники, ОРД/`erid`) и `ManualCheckDrawer` (`POST /api/v1/admin/offers/{id}/checks/manual`) на `/admin/offers` и в карточке магазина.
- Добавлены 6 новых сценариев в `scripts/verify/scenarios.ts` (`offer-feedback-sheet`, `submit-duplicate`, `admin-editor-submissions`, `admin-publish-submission-drawer`, `admin-offers-editor`, `admin-manual-check-drawer`).
- Пройдены `pnpm format:check`, `pnpm typecheck`, `pnpm lint --deny-warnings`, `pnpm lint:tokens`, `pnpm test` (20 файлов, 124 теста), `pnpm test:verify`, `pnpm test:stories` (71 файл, 337 тестов browser + axe + геометрия), `pnpm build:pages`, `pnpm build` и `go test ./...`.
- Пройдена сверка `pnpm verify:ui --base origin/main` (22 сценария, 86 снимков: 0 отличий на всех 13 публичных сценариях витрины, проверены все экраны и панели админки в Light/Dark × 390×844 и 1440×900) и полный живой Playwright E2E против Go API + PostgreSQL 18 + production Nitro SSR (`VITE_API_MOCKS=off`, 0 ошибок консоли/страницы, 0 ответов `403` под `editor`).

## Next step

- Открыть PR ветки `BR-820-reviews-submissions-admin` в `main` (после пуша по запросу пользователя), связав с задачами `BR-820` и `BR-821` в YouTrack и зеркальными GitHub Issues.
- После реализации публичного API on-demand проверок (`POST /api/v1/checks`, Фаза 5) добавить пользовательский сценарий «Проверить код» на витрине.

## Known issues

- У бэкенда нет отдельной ручки `/api/v1/auth/me`: роль сессии определяется при входе через `GET /api/v1/admin/submissions?limit=1` (`StaffBearer`) и один проверочный запрос `GET /api/v1/admin/merchants?limit=1` (`AdminBearer`), после чего кэшируется в `HttpOnly` cookie `admin_role`, чтобы `editor` не расходовал лимит `AuthFailIPPolicy` на `403`.
- Публичный `GET /api/v1/promocodes?merchant_id=<id>` читает `public_promo_codes`, поэтому для скрытых и архивных магазинов список кодов в карточке `/admin/merchants/$merchantId` остаётся скрыт с пояснением и счётчиками из БД.
- `@custom-media` не используется из-за изолированной компиляции CSS Modules в Lightning CSS; десктопный брейкпоинт фиксируется литералом `(width >= 1024px)`.
- Версии `oxfmt` 0.x и `jsPlugins` oxlint зафиксированы точно.

## Rejected

- Пробинг `GET /api/v1/admin/merchants?limit=1` на каждый SSR-запрос роли `editor`: вызывает повторяющиеся `403` и бьёт в `AuthFailIPPolicy`; заменено сохранением `admin_role` в `HttpOnly` cookie с проверкой `editor` только через `StaffBearer`.
- Проксирование staff/admin мутаций через публичный `api-proxy.ts` или хранение JWT в `localStorage`: сохранён изолированный BFF на TanStack Start server functions + `HttpOnly` cookies, а `api-proxy.ts` пропускает только публичные `GET`/`HEAD` и гостевые `POST` (`/api/v1/guest/session`, `/api/v1/submissions`, `/api/v1/offers/{id}/feedback`).
- Фоновые тосты для ошибок голосования в `FailReasonSheet` и CSS `opacity`-затемнение карточек в админке: оставлены inline `role="alert"` внутри открытого шита и высококонтрастные токенные бейджи (WCAG AA).
