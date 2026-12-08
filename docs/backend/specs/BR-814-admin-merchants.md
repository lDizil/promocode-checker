# Техническая спецификация: BR-814 — Админка: управление магазинами

- **YouTrack:** [BR-814](https://goddev.myjetbrains.com/youtrack/issue/BR-814) («Админка: управление магазинами»)
- **GitHub Issue:** [#19](https://github.com/lDizil/promocode-checker/issues/19)
- **Ветка:** `BR-814-admin-merchants`
- **Статус:** реализовано (PR #20)
- **Связанные документы:** [ARD](../../ARD.md) · [ROADMAP](../../ROADMAP.md) · [ARCHITECTURE](../ARCHITECTURE.md) · [DATABASE](../DATABASE.md) · [STRUCTURE](../STRUCTURE.md) · [GLOSSARY](../../../GLOSSARY.md)

---

## 1. Трассировка требований и проверка на противоречия

### 1.1. Исходная формулировка BR-814

> «Добавляем список магазинов в админке. Только администратор может:
> - скрыть магазин и его предложения из каталога и поиска, затем вернуть их;
> - временно отключить и возобновить проверку промокодов, не скрывая магазин;
> - отправить магазин в архив с сохранением истории проверок.
>
> Если проверка отключена, новые задания не запускаем, а пользователю показываем «Проверка временно недоступна». Изменения храним в БД и применяем без нового релиза.»

### 1.2. Матрица трассировки требований

| Источник | Требование | Конкретная реализация в BR-814 |
|---|---|---|
| **BR-814** | Список магазинов в админке | `GET /api/v1/admin/merchants` (все состояния: `visible`, `hidden`, `archived`, фильтры `status`, `verification_enabled`, `search`, пагинация `limit`/`offset`/`has_more`) и `GET /api/v1/admin/merchants/{id}` с метаданными, флагами, `archived_at`, счётчиками `promo_code_count` и `promo_check_count`. |
| **BR-814**, `DATABASE.md` | Доступ только для администратора (`admin` vs `editor` vs аноним) | DB-backed RBAC по таблице `users(auth_subject, role)`: анонимный/невалидный токен → `401 Unauthorized` + `WWW-Authenticate: Bearer`; аутентифицированный `editor` или субъект без роли → `403 Forbidden`; `admin` → доступ разрешён. Поддержана обратная совместимость с локальным break-glass токеном `PROMOCODE_CATALOG_WRITE_TOKEN`. |
| **BR-814**, `ARCHITECTURE.md` §3.1, `DATABASE.md` | Скрыть магазин и его предложения из каталога и поиска, затем вернуть их | `PUT /api/v1/admin/merchants/{id}/visibility` (`{"visible": false\|true}`) + существующий `DELETE /api/v1/merchants/{id}` (`admin`-only). Записывает `feature_flags(scope='merchant', scope_id=id, flag='visible')`. Представления `public_merchants` и `public_promo_codes` мгновенно исключают/возвращают магазин и все его промокоды (включая поиск `GET /api/v1/promocodes?search=...` и прямые `GET` по UUID). Не затрагивает `check_button`/`auto_check`. |
| **BR-814**, `ARCHITECTURE.md` §3.1, `DATABASE.md` | Временно отключить и возобновить проверку промокодов, не скрывая магазин | `PUT /api/v1/admin/merchants/{id}/verification` (`{"enabled": false\|true}`). Атомарно обновляет `feature_flags` для `flag = 'auto_check'` в `scope='merchant'`, не меняя `visible` и не перезаписывая `check_button`. Магазин и промокоды остаются в публичном каталоге и поиске. |
| **BR-814**, `ARCHITECTURE.md` §3.1, `ROADMAP.md` | При отключённой проверке новые задания не запускаем, пользователю показываем «Проверка временно недоступна» | 1) Публичные `GET /api/v1/merchants`, `GET /api/v1/merchants/{id}`, `GET /api/v1/promocodes`, `GET /api/v1/promocodes/{id}` отдают `verification_enabled: false` и `verification_message: "Проверка временно недоступна"` (не скрывая записи и не стирая `latest_check`).<br>2) PostgreSQL trigger `enforce_promo_check_merchant_state()` на `promo_checks` (`BEFORE INSERT` и `BEFORE UPDATE` `queued → running \| applied \| rejected`) + метод `CatalogStore.EnqueuePromoCheck` блокируют создание/старт новых `api`-заданий (`ErrVerificationDisabled` / constraint `promo_checks_verification_disabled`). |
| **BR-814**, `ARD.md` C-09, `DATABASE.md` | Отправить магазин в архив с сохранением истории проверок | `POST /api/v1/admin/merchants/{id}/archive`. Атомарно устанавливает `merchants.archived_at = clock_timestamp()` и `feature_flags` (`visible=false`, `auto_check=false`, не перезаписывая `check_button`). Физического `DELETE` нет (`ON DELETE RESTRICT` на `promo_codes` и `promo_checks` сохранён). Все записи `merchants`, `promo_codes` и `promo_checks` сохраняются; новые проверки (`api` и `manual`) запрещены триггером (`promo_checks_merchant_archived`); мутации архивного магазина возвращают `409 Conflict`. |
| **BR-814** | Изменения храним в БД и применяем без нового релиза | Состояния (`merchants.archived_at`, `feature_flags`, `users.role`) хранятся исключительно в PostgreSQL. In-memory кеш флагов отсутствует: каждое чтение, проверка и проверка прав выполняются напрямую к PostgreSQL и вступают в силу немедленно без рестарта и редеплоя. |
| `DATABASE.md` | Иерархия флагов: `false` на более высоком уровне сильнее локального `true` | `global` `visible=false` скрывает каталог даже при `merchant.visible=true`. `global` `auto_check=false` отключает эффективную проверку даже при `merchant.auto_check=true`. `check_button` отвечает только за показ кнопки в UI и не блокирует фоновые задачи. В `AdminMerchant` разделены локальные (`visible`, `verification_enabled`) и эффективные (`effective_visible`, `effective_verification_enabled`) значения. |

### 1.3. Проверка противоречий с `docs/ARD.md`, `DESIGN_SPEC.md`, `ARCHITECTURE.md` и `DATABASE.md`

**Противоречий, требующих остановки и перевода задачи в `To be discussed`, не обнаружено:**

1. **`docs/ARD.md` ADR-05 («MVP без аккаунтов»):** относится к публичным посетителям сайта (снимает 152-ФЗ на старте за счёт анонимных гостевых сессий `BR-810`). Учётные записи команды (`editor`, `admin`) уже предусмотрены в `docs/backend/DATABASE.md` (таблица `users`, созданная в `000001_core_schema.sql`): посетители без входа в эту таблицу не попадают.
2. **`docs/ARD.md` §5.2 (C-09) и `docs/backend/DATABASE.md`:** запрещают физическое удаление сущностей с историей проверок — архивирование через `merchants.archived_at` полностью соответствует этому требованию.
3. **`docs/design/DESIGN_SPEC.md`:** описывает только публичные экраны MVP; экраны админки в Figma не зафиксированы, конфликта с макетом нет.
4. **Граница скоупа с Фазой 5 (`ROADMAP.md`):** публичный on-demand эндпоинт `POST /api/checks` зависит от гостевых сессий и rate-limiting (`BR-810`) и `Checker Farm` (Фаза 4–5). Поэтому в BR-814 **не открывается неавторизованный публичный `POST /api/v1/checks`** (чтобы не создавать DoS-вектор без rate-limit). Вместо этого запрет запуска новых заданий обеспечивается на уровне БД (триггер на `promo_checks`) и доменно-хранилищного API (`EnqueuePromoCheck`), а пользовательский текст `«Проверка временно недоступна»` отдаётся в публичных ответах каталога (`Merchant`, `PromoCode`) и фиксируется как контракт для будущего `POST /api/v1/checks`.
5. **Версия OpenAPI (`openapi: 3.0.3`):** существующий генератор `ogen v1.27.0` поддерживает OpenAPI 3.0.x (не 3.1). `backend/api/openapi.yaml` остаётся на **`openapi: 3.0.3`** с `nullable: true` и `x-ogen-time-format: '2006-01-02T15:04:05.999999999Z07:00'` для полной совместимости с `ogen v1.27.0`.

### 1.4. Явные допущения и зафиксированные решения

- **Архивирование однонаправленное (терминальное в BR-814):** в формулировке BR-814 явно указано «скрыть …, затем вернуть» и «отключить и возобновить», но для архива — только «отправить магазин в архив с сохранением истории проверок». Терминальность архива задаёт чёткое различие между временным `hidden` и постоянным `archived`. Если позднее потребуется разархивирование, колонка `archived_at` позволит добавить его без изменения схемы.
- **Ручная проверка (`method = 'manual'`) при паузе автопроверок:** согласно `DATABASE.md` («Ручная проверка — запись уже полученного факта, а не задание для worker») и `ARCHITECTURE.md` §3.1 («ручная запись результата проверки (fallback)»), временное отключение проверки (`auto_check=false`) блокирует новые задания `method = 'api'`, но не запрещает запись ручного факта `manual` для неархивного магазина и не изменяет настройку кнопки `check_button`. Для **архивного** магазина заблокированы любые новые записи в `promo_checks` (и `api`, и `manual`).
- **Терминология (`GLOSSARY.md`):** используем «магазин» (`Merchant`), «промокод» (`PromoCode`), «проверка» (`Verification` / `promo_checks`); избегаем «провайдер / бренд / купон».

---

## 2. Аутентификация и RBAC

### 2.1. Текущее состояние (`BR-782`) и цель эволюции

В `BR-782` уже создана таблица `users(id uuid PK, auth_subject text UNIQUE NOT NULL, role text CHECK (role IN ('editor', 'admin')))`, но Go-код её не читает: сейчас работает временный статический Bearer-токен `PROMOCODE_CATALOG_WRITE_TOKEN` (`AdminBearer` в `openapi.yaml`, SHA-256 + `subtle.ConstantTimeCompare`), без идентификации пользователя и ролей.

Для BR-814 необходимо реальное разделение ролей **`admin`** vs **`editor`** vs **анонимный клиент** с опорой на таблицу `users` в PostgreSQL, без внешних зависимостей и без поломки существующих контрактов и тестов `BR-782`.

### 2.2. Механизм аутентификации и авторизации

Вводится пакет `backend/internal/auth` и двухпутевая Bearer-аутентификация (оба пути используют стандартный заголовок `Authorization: Bearer <token>`):

1. **Основной механизм RBAC (подписанные HS256 JWT + проверка роли в PostgreSQL `users`):**
   - Переменная окружения `PROMOCODE_AUTH_TOKEN_SECRET` (опциональна, читается **только** из `os.Getenv`, игнорируется в YAML-конфиге, минимум 32 байта, без ведущих/замыкающих пробелов и управляющих символов; значение секрета никогда не попадает в ошибки и логи).
   - Формат токена: компактный RFC 7519 JWT (`<header>.<payload>.<signature>`, base64url без padding — полностью укладывается в алфавит Bearer-токена), реализованный на стандартной библиотеке Go (`crypto/hmac`, `crypto/sha256`, `encoding/base64`, `encoding/json`) без добавления сторонних пакетов.
   - Строгие правила проверки JWT:
     - токен **не содержит** `\r` или `\n` и состоит ровно из 3 непустых сегментов из строгого base64url-алфавита `^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$` (Go `base64.RawURLEncoding.DecodeString` молча пропускает `\r`/`\n`, поэтому проверка алфавита/запрет `\r\n` обязательна до декодирования, а декодирование выполняется через `base64.RawURLEncoding.Strict().DecodeString`);
     - заголовок: `alg` обязан быть строго `"HS256"` (отклонять `none`, `RS256` и др.); `typ`, если задан, обязан быть `"JWT"`;
     - подпись: проверка через `hmac.Equal` (constant-time);
     - полезная нагрузка (`claims`, проверяется на уровне JSON-токенов, чтобы явно отвергать `null` и нечисловые типы):
       - `sub` — обязательная непустая строка **без ведущих и замыкающих пробелов** (`sub == "" || strings.TrimSpace(sub) != sub` → отклонять, а не обрезать молча);
       - `exp` — обязательное конечное JSON-число (Unix seconds; отклонять отсутствие, `null`, строку, bool, `NaN`/`Inf`), строго `exp > now`;
       - `nbf` — опциональное конечное JSON-число (если ключ присутствует, отклонять `null`/нечисловые/неконечные значения); при наличии `nbf <= now`;
       - `iat` — опциональное конечное JSON-число (если ключ присутствует, отклонять `null`/нечисловые/неконечные значения).
     - Любая ошибка формата, алфавита, алгоритма, подписи, `exp`, `nbf`, `iat`, `sub` → `auth.ErrUnauthenticated` → HTTP **`401 Unauthorized`** + `WWW-Authenticate: Bearer`.
   - Поиск пользователя в PostgreSQL на каждый запрос:
     - `SELECT id, auth_subject, role FROM users WHERE auth_subject = $1` (через `sqlc`).
     - Изменение роли (`editor` ↔ `admin`) или удаление пользователя из `users` вступает в силу **немедленно без рестарта**.
     - Если запись в `users` не найдена (`pgx.ErrNoRows`) → `auth.ErrForbidden` → HTTP **`403 Forbidden`** (`{"error": "forbidden"}`, без заголовка `WWW-Authenticate`).
     - Если `user.role` не входит в множество требуемых ролей операции → `auth.ErrForbidden` → HTTP **`403 Forbidden`**.
     - Если БД вернула техническую ошибку → пробрасывается внутренняя ошибка (НЕ `ErrUnauthenticated` и НЕ `ErrForbidden`) → безопасный лог через `logFailure` + HTTP **`500 Internal Server Error`**.

2. **Обратно совместимый локальный/break-glass токен (`PROMOCODE_CATALOG_WRITE_TOKEN`) и порядок проверки:**
   - Сохраняется без изменений формата валидации (`>= 32` байт, Bearer-алфавит `^[A-Za-z0-9._~+/-]+=*$`, только из env).
   - Точный алгоритм `Authenticator.Authenticate(ctx, token, allowedRoles...)`:
     1. Если `token == ""` → `auth.ErrUnauthenticated` (`401`).
     2. Если настроен `StaticAdminToken != ""` и `subtle.ConstantTimeCompare(sha256(StaticAdminToken), sha256(token)) == 1` → возвращается синтетический `Principal{Role: RoleAdmin, IsStaticToken: true}` (без парсинга JWT и без обращения к `UserStore`, удовлетворяет и `AdminBearer`, и `StaffBearer`).
     3. Иначе, если `TokenSecret == ""` → `auth.ErrUnauthenticated` (`401`, fallback отключён).
     4. Иначе проверяется HS256 JWT с ключом `TokenSecret`; при любой ошибке парсинга/подписи/срока → `auth.ErrUnauthenticated` (`401`).
     5. Запрашивается `Users.GetUserByAuthSubject(ctx, sub)`:
        - `errors.Is(err, auth.ErrUserNotFound)` → `auth.ErrForbidden` (`403`);
        - иная ошибка БД → возвращается как есть (оборачивается `ogen` в `*ogenerrors.SecurityError`, обрабатывается веткой `default` в `NewError` → `logFailure` + `500`).
     6. Если `user.Role` не входит в `allowedRoles` → `auth.ErrForbidden` (`403`).
     7. Иначе возвращается `Principal{UserID: user.ID, AuthSubject: user.AuthSubject, Role: user.Role}`.
   - Если **обе** переменные (`PROMOCODE_CATALOG_WRITE_TOKEN` и `PROMOCODE_AUTH_TOKEN_SECRET`) пусты (`!auth.Enabled()`) → все защищённые ручки отключены и возвращают **`401 Unauthorized`** (fail-closed по умолчанию).

3. **Контекст, `ogen` `SecurityError` и проверки при инициализации:**
   - Аутентифицированный `Principal{UserID, AuthSubject, Role, IsStaticToken}` помещается в `context.Context` под неэкспортируемым типизированным ключом (`type principalContextKey struct{}`).
   - `ogen` вызывает `SecurityHandler` **до** декодирования параметров и **до** чтения тела запроса (`TestCatalogPatchTransportErrors` / `unreadRequestBody` сохраняется и расширяется на `403` для `editor`).
   - В `oas_handlers_gen.go` любая ошибка из `SecurityHandler` оборачивается в `*ogenerrors.SecurityError` — включая ошибки БД из `UserStore`. Поэтому `httpapi/catalog.go:NewError` обязан различать причины внутри `errors.AsType[*ogenerrors.SecurityError](err)`:
     - `errors.Is(err, auth.ErrForbidden)` → `403 {"error":"forbidden"}` (без `WWW-Authenticate`, без логов);
     - `errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, ogenerrors.ErrSecurityRequirementIsNotSatisfied)` → `401 {"error":"unauthorized"}` + `WWW-Authenticate: Bearer` (без логов);
     - любая иная обёрнутая ошибка (например, сбой PostgreSQL) → fall-through в `h.logFailure(...)` + `500 {"error":"internal server error"}`.
   - Проверки при старте:
     - `auth.NewAuthenticator(cfg)` возвращает ошибку, если `cfg.TokenSecret != ""` и `cfg.Users == nil`.
     - `httpapi.New(deps)` возвращает ошибку, если `deps.Auth != nil && deps.Auth.Enabled()` и при этом `deps.Writer == nil || deps.AdminMerchants == nil`. Если `deps.Auth == nil` или `!deps.Auth.Enabled()`, все защищённые эндпоинты fail-closed (`401`), и `Writer`/`AdminMerchants` могут быть `nil` (сохраняя совместимость с read-only unit-тестами `httpapi_test.go`).

### 2.3. Матрица прав доступа (RBAC) по эндпоинтам

В `backend/api/openapi.yaml` используются две схемы HTTP Bearer (`[]` в `security`, строго по OpenAPI 3.0.3):
- `StaffBearer`: допускает роли `editor` и `admin`.
- `AdminBearer`: допускает **только** роль `admin`.

| Маршрут | `operationId` | Схема в OpenAPI | Аноним / невалидный токен | `editor` | `admin` |
|---|---|---|---|---|---|
| `GET /health`, `GET /ready` | — | публичный | `200` / `503` | `200` / `503` | `200` / `503` |
| `GET /api/v1/merchants`, `GET /api/v1/merchants/{id}` | `listMerchants`, `getMerchant` | публичный | `200` / `404` | `200` / `404` | `200` / `404` |
| `GET /api/v1/promocodes`, `GET /api/v1/promocodes/{id}` | `listPromoCodes`, `getPromoCode` | публичный | `200` / `404` | `200` / `404` | `200` / `404` |
| `PATCH /api/v1/merchants/{id}` | `updateMerchant` | `StaffBearer` | `401` | `204` / `409`* | `204` / `409`* |
| `PATCH /api/v1/promocodes/{id}` | `updatePromoCode` | `StaffBearer` | `401` | `204` | `204` |
| `DELETE /api/v1/merchants/{id}` | `hideMerchant` | `AdminBearer` | `401` | **`403`** | `204` / `409`* |
| `DELETE /api/v1/promocodes/{id}` | `hidePromoCode` | `AdminBearer` | `401` | **`403`** | `204` |
| `GET /api/v1/admin/merchants` | `listAdminMerchants` | `AdminBearer` | `401` | **`403`** | `200` |
| `GET /api/v1/admin/merchants/{id}` | `getAdminMerchant` | `AdminBearer` | `401` | **`403`** | `200` / `404` |
| `PUT /api/v1/admin/merchants/{id}/visibility` | `setAdminMerchantVisibility` | `AdminBearer` | `401` | **`403`** | `200` / `409`* |
| `PUT /api/v1/admin/merchants/{id}/verification` | `setAdminMerchantVerification` | `AdminBearer` | `401` | **`403`** | `200` / `409`* |
| `POST /api/v1/admin/merchants/{id}/archive` | `archiveAdminMerchant` | `AdminBearer` | `401` | **`403`** | `200` |

`*` — `409 Conflict`, если магазин находится в архиве (`archived_at IS NOT NULL`).

---

## 3. Схема БД и миграция `000002_admin_merchants.sql`

Существующая миграция `000001_core_schema.sql` **не редактируется**. Все изменения вносятся новой Goose-миграцией `backend/migrations/000002_admin_merchants.sql`.

### 3.1. Обзор изменений схемы

1. **`merchants.archived_at` (`timestamptz NULL`)**:
   - Хранит момент перевода магазина в архив (UTC). `NULL` означает неархивный магазин.
   - Ограничение `merchants_archived_at_valid_range` исключает `-infinity`/`infinity` и годы вне `0001..9999` (RFC 3339-совместимость, как в `000001`).
   - Частичный индекс `merchants_archived_at_idx` по неархивным/архивным строкам (`WHERE archived_at IS NOT NULL`) ускоряет фильтрацию архива в админке.
2. **Обновление представлений `public_merchants` и `public_promo_codes`**:
   - `public_merchants` исключает архивные магазины (`m.archived_at IS NULL`) и вычисляет колонку `verification_enabled boolean` (добавлена в конец списка колонок, поэтому в `Up` работает `CREATE OR REPLACE VIEW`).
   - `public_promo_codes` (через `JOIN public_merchants`) автоматически исключает промокоды архивных и скрытых магазинов и добавляет колонку `verification_enabled boolean` (учитывающую уровни `global`, `merchant` и `promo_code` для флага `auto_check`; `check_button` управляет только показом кнопки и не влияет на `verification_enabled`).
3. **Защита от запуска новых проверок на уровне БД (`promo_checks`)**:
   - Функция `enforce_promo_check_merchant_state()` и два триггера:
     - `promo_checks_enforce_merchant_state_insert` (`BEFORE INSERT ON promo_checks`);
     - `promo_checks_enforce_merchant_state_start` (`BEFORE UPDATE OF status ON promo_checks WHEN (OLD.status = 'queued' AND NEW.status IN ('running', 'applied', 'rejected'))`).
   - **Закрытие обхода через прямой `UPDATE`:** условие `NEW.status IN ('running', 'applied', 'rejected')` блокирует не только старт `queued → running`, но и прямое завершение `queued → applied | rejected` в обход состояния `running`, когда проверка отключена или магазин в архиве. При этом дренаж/отмена устаревшей задачи (`queued → inconclusive`) и завершение уже выполнявшейся задачи (`running → applied | rejected | inconclusive`) остаются разрешёнными.
   - **Без outer-join locking bug:** сначала выполняется `SELECT p.merchant_id FROM promo_codes WHERE id = NEW.promo_code_id`, затем отдельный `SELECT m.archived_at FROM merchants WHERE id = v_merchant_id FOR KEY SHARE`. Это избегает ошибки PostgreSQL `FOR KEY SHARE cannot be applied to the nullable side of an outer join`, сохраняет срабатывание FK `promo_checks_promo_code_id_fkey` (`23503`) для несуществующего `promo_code_id` и сериализует конкурирующий `INSERT` с админской мутацией (`FOR UPDATE` на `merchants`).
   - Ограничения с явным `ERRCODE = '23514'` и именем `CONSTRAINT` (единообразно с `catalogWriteResult` и `catalog_constraints_test.go`):
     - `promo_checks_merchant_required` — у промокода отсутствует `merchant_id` (`DATABASE.md`: для проверки нужен известный магазин);
     - `promo_checks_merchant_archived` — магазин в архиве (`m.archived_at IS NOT NULL`), запрещает **любые** новые `promo_checks` (`api` и `manual`) и переходы `queued → running | applied | rejected`;
     - `promo_checks_verification_disabled` — `NEW.method = 'api'` при любом `enabled = false` для `flag = 'auto_check'` на уровне `global`, `merchant` или `promo_code` (`check_button = false` не блокирует фоновые задания).
   - Исторические строки `promo_checks` не изменяются; уже запущенные (`running → applied | rejected | inconclusive`) и отменяемые (`queued → inconclusive`) строки свободно завершаются.
   - Без хардкода схемы `public.` и без `SECURITY DEFINER`, чтобы корректно работать в изолированных тестовых схемах `migrations_test.go` (`search_path = test_goose_<hex>`).
4. **Readiness (`backend/internal/database/postgres.go`)**:
   - В `database.Ready()` помимо `has_table_privilege(..., 'SELECT')` на все 7 отношений (включая `users`) проверяются обязательные колонки актуальной схемы (`merchants.archived_at`, `public_merchants.verification_enabled`, `public_promo_codes.verification_enabled`, `users.id`, `users.auth_subject`, `users.role`) через `pg_attribute` + `has_column_privilege(a.attrelid, a.attnum, 'SELECT')` без SQLSTATE `42703`, чтобы на схеме v1 `/ready` возвращал `503`, а на схеме v2 — `200`.

### 3.2. Точный SQL миграции `backend/migrations/000002_admin_merchants.sql`

```sql
-- +goose Up
ALTER TABLE merchants
    ADD COLUMN archived_at timestamptz
        CONSTRAINT merchants_archived_at_valid_range CHECK (
            archived_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
            AND archived_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
        );

CREATE INDEX merchants_archived_at_idx ON merchants (archived_at) WHERE archived_at IS NOT NULL;

CREATE OR REPLACE VIEW public_merchants AS
SELECT m.id, m.name, m.site_url, m.description,
       NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
       ) AS verification_enabled
FROM merchants AS m
WHERE m.archived_at IS NULL
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
  );

CREATE OR REPLACE VIEW public_promo_codes AS
-- Use the same wall-clock instant for every expiry and check comparison in this read.
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT p.id, m.id AS merchant_id, p.code, p.category, p.benefit_kind, p.benefit_value::text AS benefit_value, p.currency,
       CASE WHEN p.valid_from >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_from < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_from END AS valid_from,
       CASE WHEN p.valid_until >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_until < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_until END AS valid_until,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency, p.include_products, p.exclude_products,
       p.target_url, m.site_url, p.source_url, m.name AS merchant_name,
       c.method AS check_method, c.status AS check_status,
       CASE WHEN c.finished_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND c.finished_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN c.finished_at END AS check_finished_at,
       c.customer_type AS check_customer_type, c.platform AS check_platform,
       (m.verification_enabled AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS f
           WHERE f.flag = 'auto_check' AND NOT f.enabled
             AND f.scope = 'promo_code' AND f.scope_id = p.id
       )) AS verification_enabled
FROM promo_codes AS p
JOIN public_merchants AS m ON m.id = p.merchant_id
CROSS JOIN read_clock
LEFT JOIN LATERAL (
    SELECT pc.method, pc.status, pc.finished_at,
           CASE WHEN (pc.result #>> '{context,customer_type}') IN ('unknown', 'all', 'new', 'existing')
                THEN pc.result #>> '{context,customer_type}' END AS customer_type,
           CASE WHEN (pc.result #>> '{context,platform}') IN ('unknown', 'both', 'web', 'app')
                THEN pc.result #>> '{context,platform}' END AS platform
    FROM promo_checks AS pc
    WHERE pc.promo_code_id = p.id
      AND pc.method = 'manual'
      AND pc.started_at >= p.terms_updated_at
      AND pc.finished_at <= read_clock.as_of
      AND pc.status IN ('applied', 'rejected', 'inconclusive')
    ORDER BY pc.finished_at DESC, pc.id
    LIMIT 1
) AS c ON true
WHERE p.publication_status = 'published'
  AND (p.valid_from IS NULL OR p.valid_from <= read_clock.as_of)
  AND (p.valid_until IS NULL OR p.valid_until >= read_clock.as_of)
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  );

-- +goose StatementBegin
CREATE FUNCTION enforce_promo_check_merchant_state() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_merchant_id uuid;
    v_archived_at timestamptz;
BEGIN
    SELECT p.merchant_id
    INTO v_merchant_id
    FROM promo_codes AS p
    WHERE p.id = NEW.promo_code_id;

    -- Let FK promo_checks_promo_code_id_fkey report missing promo codes with SQLSTATE 23503.
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    IF v_merchant_id IS NULL THEN
        RAISE EXCEPTION 'promo code must belong to a merchant before starting a check'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_merchant_required';
    END IF;

    SELECT m.archived_at
    INTO v_archived_at
    FROM merchants AS m
    WHERE m.id = v_merchant_id
    FOR KEY SHARE;

    IF v_archived_at IS NOT NULL THEN
        RAISE EXCEPTION 'cannot create or start promo check for archived merchant'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_merchant_archived';
    END IF;

    IF NEW.method = 'api' AND EXISTS (
        SELECT 1
        FROM feature_flags AS f
        WHERE f.flag = 'auto_check'
          AND NOT f.enabled
          AND (
              f.scope = 'global'
              OR (f.scope = 'merchant' AND f.scope_id = v_merchant_id)
              OR (f.scope = 'promo_code' AND f.scope_id = NEW.promo_code_id)
          )
    ) THEN
        RAISE EXCEPTION 'cannot create or start promo check while verification is disabled'
            USING ERRCODE = '23514', CONSTRAINT = 'promo_checks_verification_disabled';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER promo_checks_enforce_merchant_state_insert
    BEFORE INSERT ON promo_checks
    FOR EACH ROW
    EXECUTE FUNCTION enforce_promo_check_merchant_state();

CREATE TRIGGER promo_checks_enforce_merchant_state_start
    BEFORE UPDATE OF status ON promo_checks
    FOR EACH ROW
    WHEN (OLD.status = 'queued' AND NEW.status IN ('running', 'applied', 'rejected'))
    EXECUTE FUNCTION enforce_promo_check_merchant_state();

-- +goose Down
DROP TRIGGER promo_checks_enforce_merchant_state_start ON promo_checks;
DROP TRIGGER promo_checks_enforce_merchant_state_insert ON promo_checks;
DROP FUNCTION enforce_promo_check_merchant_state();

DROP VIEW public_promo_codes;
DROP VIEW public_merchants;

CREATE VIEW public_merchants AS
SELECT m.id, m.name, m.site_url, m.description
FROM merchants AS m
WHERE NOT EXISTS (
    SELECT 1
    FROM feature_flags AS f
    WHERE f.flag = 'visible' AND NOT f.enabled
      AND (f.scope = 'global' OR (f.scope = 'merchant' AND f.scope_id = m.id))
);

CREATE VIEW public_promo_codes AS
-- Use the same wall-clock instant for every expiry and check comparison in this read.
WITH read_clock AS MATERIALIZED (SELECT clock_timestamp() AS as_of)
SELECT p.id, m.id AS merchant_id, p.code, p.category, p.benefit_kind, p.benefit_value::text AS benefit_value, p.currency,
       CASE WHEN p.valid_from >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_from < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_from END AS valid_from,
       CASE WHEN p.valid_until >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND p.valid_until < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN p.valid_until END AS valid_until,
       p.customer_type, p.platform, p.min_order_minor, p.min_order_currency, p.include_products, p.exclude_products,
       p.target_url, m.site_url, p.source_url, m.name AS merchant_name,
       c.method AS check_method, c.status AS check_status,
       CASE WHEN c.finished_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
                 AND c.finished_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
            THEN c.finished_at END AS check_finished_at,
       c.customer_type AS check_customer_type, c.platform AS check_platform
FROM promo_codes AS p
JOIN public_merchants AS m ON m.id = p.merchant_id
CROSS JOIN read_clock
LEFT JOIN LATERAL (
    SELECT pc.method, pc.status, pc.finished_at,
           CASE WHEN (pc.result #>> '{context,customer_type}') IN ('unknown', 'all', 'new', 'existing')
                THEN pc.result #>> '{context,customer_type}' END AS customer_type,
           CASE WHEN (pc.result #>> '{context,platform}') IN ('unknown', 'both', 'web', 'app')
                THEN pc.result #>> '{context,platform}' END AS platform
    FROM promo_checks AS pc
    WHERE pc.promo_code_id = p.id
      AND pc.method = 'manual'
      AND pc.started_at >= p.terms_updated_at
      AND pc.finished_at <= read_clock.as_of
      AND pc.status IN ('applied', 'rejected', 'inconclusive')
    ORDER BY pc.finished_at DESC, pc.id
    LIMIT 1
) AS c ON true
WHERE p.publication_status = 'published'
  AND (p.valid_from IS NULL OR p.valid_from <= read_clock.as_of)
  AND (p.valid_until IS NULL OR p.valid_until >= read_clock.as_of)
  AND NOT EXISTS (
      SELECT 1
      FROM feature_flags AS f
      WHERE f.flag = 'visible' AND NOT f.enabled
        AND f.scope = 'promo_code' AND f.scope_id = p.id
  );

DROP INDEX merchants_archived_at_idx;
ALTER TABLE merchants DROP COLUMN archived_at;
```

### 3.3. Поведение Goose `Up` / `Down`

- **`Up`:** Goose выполняет `000002_admin_merchants.sql` в транзакции под `PostgresSessionLocker`. Блок `CREATE FUNCTION` обёрнут в `-- +goose StatementBegin` / `-- +goose StatementEnd`, чтобы Goose не разбивал PL/pgSQL по `;`.
- **`Down` (откат к версии 1):** PostgreSQL не позволяет `CREATE OR REPLACE VIEW` удалять колонки, поэтому `Down` сначала удаляет триггеры и функцию, затем пересоздаёт `public_merchants` и `public_promo_codes` в точном виде `000001_core_schema.sql`, затем удаляет индекс и колонку `merchants.archived_at`.
- **`DownTo(0)`:** откатывает `000002` → `000001` полностью чисто (0 таблиц, 0 представлений, 0 триггеров/функций).
- **Обновление `backend/internal/database/migrations_test.go`:** обновить проверку версии (`len(got) == 2`, версии `[1, 2]`), добавить проверку `DownTo(1)` (проверить, что `archived_at` и триггеры исчезли, `public_merchants` вернулась к 4 колонкам, а `Ready()` возвращает `unavailable` / HTTP `503`), `DownTo(0)` и повторного `Up()` (`Ready()` → `nil` / HTTP `200`).

---

## 4. Конечный автомат состояний и инварианты

### 4.1. Диаграмма состояний

Состояние магазина описывается **двумя независимыми осями** (видимость и проверка) для активных магазинов и **терминальным состоянием `archived`**:

```mermaid
stateDiagram-v2
    [*] --> Visible_VerifOn : Создан магазин (флаги по умолчанию true)

    Visible_VerifOn --> Hidden_VerifOn : PUT /visibility {visible:false}\nили DELETE /api/v1/merchants/{id}
    Hidden_VerifOn --> Visible_VerifOn : PUT /visibility {visible:true}

    Visible_VerifOn --> Visible_VerifOff : PUT /verification {enabled:false}
    Visible_VerifOff --> Visible_VerifOn : PUT /verification {enabled:true}

    Hidden_VerifOn --> Hidden_VerifOff : PUT /verification {enabled:false}
    Hidden_VerifOff --> Hidden_VerifOn : PUT /verification {enabled:true}

    Visible_VerifOff --> Hidden_VerifOff : PUT /visibility {visible:false}\nили DELETE /api/v1/merchants/{id}
    Hidden_VerifOff --> Visible_VerifOff : PUT /visibility {visible:true}

    Visible_VerifOn --> Archived : POST /archive
    Hidden_VerifOn --> Archived : POST /archive
    Visible_VerifOff --> Archived : POST /archive
    Hidden_VerifOff --> Archived : POST /archive

    Archived --> Archived : POST /archive (идемпотентно, 200,\narchived_at не перезаписывается)
```

### 4.2. Полная матрица переходов

| Текущее состояние `(visibility, verification)` | Операция | Итоговое состояние | HTTP | Инварианты и побочные эффекты |
|---|---|---|---|---|
| `(visible, on)` | `PUT /visibility {visible:false}` / `DELETE /api/v1/merchants/{id}` | `(hidden, on)` | `200` / `204` | Upsert `merchant.visible=false`. Магазин и все его промокоды пропадают из публичного каталога и поиска (`GET` по ID → `404`). `verification_enabled` остаётся `true`; фоновые `api`-проверки по-прежнему допустимы. |
| `(hidden, on\|off)` | `PUT /visibility {visible:false}` / `DELETE /api/v1/merchants/{id}` | без изменений | `200` / `204` | Идемпотентно. |
| `(hidden, on)` | `PUT /visibility {visible:true}` | `(visible, on)` | `200` | Upsert `merchant.visible=true`. Магазин и его опубликованные актуальные промокоды (не скрытые индивидуально) возвращаются в каталог и поиск. |
| `(hidden, off)` | `PUT /visibility {visible:true}` | `(visible, off)` | `200` | Магазин возвращается в каталог и поиск, **но проверка остаётся отключённой** (`verification_enabled=false`, `"Проверка временно недоступна"`). |
| `(visible, on\|off)` | `PUT /visibility {visible:true}` | без изменений | `200` | Идемпотентно. |
| `(visible, on)` | `PUT /verification {enabled:false}` | `(visible, off)` | `200` | Атомарный upsert `merchant.auto_check=false`. `visible` и `check_button` **не меняются** — магазин остаётся в каталоге и поиске, публичный API возвращает `verification_enabled: false` и `verification_message: "Проверка временно недоступна"`. Новые `api`-задания и переходы `queued → running \| applied \| rejected` заблокированы. |
| `(visible\|hidden, off)` | `PUT /verification {enabled:false}` | без изменений | `200` | Идемпотентно. |
| `(visible, off)` | `PUT /verification {enabled:true}` | `(visible, on)` | `200` | Атомарный upsert `merchant.auto_check=true` (не затрагивая `check_button`). Если нет `global` kill-switch `auto_check=false`, публичный API сразу возвращает `verification_enabled: true` (без `verification_message`), и новые `api`-проверки снова разрешены. |
| `(hidden, on\|off)` | `PUT /verification {enabled:false\|true}` | `(hidden, off\|on)` | `200` | Магазин остаётся скрытым; меняется только переключатель проверок (`auto_check`). |
| Любое неархивное | `POST /archive` | `(archived, off)` | `200` | В одной транзакции под `FOR UPDATE`: `archived_at = clock_timestamp()` + upsert `visible=false`, `auto_check=false` (не перезаписывая `check_button`). Магазин и промокоды пропадают из каталога и поиска; **все `merchants`, `promo_codes` и `promo_checks` сохраняются**; любые новые проверки (`api` и `manual`) и переходы `queued → running \| applied \| rejected` запрещены. |
| `(archived, off)` | `POST /archive` | `(archived, off)` | `200` | Идемпотентно; исходный `archived_at` **не перезаписывается**. |
| `(archived, off)` | `PUT /visibility`, `PUT /verification`, `PATCH /api/v1/merchants/{id}`, `DELETE /api/v1/merchants/{id}` | `(archived, off)` | **`409`** | Запрещено (`{"error": "merchant is archived"}`); БД не изменяется. |
| Несуществующий UUID | Любая операция | — | **`404`** | `{"error": "not found"}`; сиротские строки в `feature_flags` не создаются. |

### 4.3. Конкурентность и порядок блокировок

Для исключения гонок между админскими переключениями и постановкой новых проверок соблюдается единый порядок блокировок: **`merchants` → `promo_codes` → `feature_flags` → `promo_checks`**:
- Все админские мутации (`SetMerchantVisibility`, `SetMerchantVerification`, `ArchiveMerchant`, `UpdateMerchant`, `HideMerchant`) выполняются в транзакции, начиная с `SELECT id, archived_at FROM merchants WHERE id = $1 FOR UPDATE`.
- Триггер `enforce_promo_check_merchant_state()` на `promo_checks` берёт `FOR KEY SHARE` на строку `merchants`.
- `FOR UPDATE` и `FOR KEY SHARE` взаимно блокируются до `COMMIT` — конкурирующий `INSERT INTO promo_checks` никогда не проскочит мимо параллельного `ArchiveMerchant` или `SetMerchantVerification(false)`.

### 4.4. Применение без нового релиза

- Состояние не кешируется в памяти Go-процесса (`Cache-Control: no-store` на всех ответах).
- Любое изменение в PostgreSQL (как через HTTP API, так и напрямую в БД) мгновенно отражается на всех инстансах `Core Service`.

---

## 5. Контракт OpenAPI (`backend/api/openapi.yaml`)

> **Важно:** `backend/api/openapi.yaml` сохраняет версию **`openapi: 3.0.3`**, так как `ogen v1.27.0` поддерживает OpenAPI 3.0.x (и использует `nullable: true` + `x-ogen-time-format`).

### 5.1. Схемы безопасности и коды ответов

- **Схемы безопасности (`components.securitySchemes`):**
  - `AdminBearer` (`type: http`, `scheme: bearer`): доступ **только** для `admin` (подписанный HS256 JWT с `users.role = 'admin'` либо `PROMOCODE_CATALOG_WRITE_TOKEN`).
  - `StaffBearer` (`type: http`, `scheme: bearer`): доступ для `editor` и `admin` (подписанный HS256 JWT с `users.role IN ('editor', 'admin')` либо `PROMOCODE_CATALOG_WRITE_TOKEN`).
- **Переиспользуемые ответы (`components.responses`):**
  - `Forbidden` (`403`): `application/json` → `Error` (`{"error": "forbidden"}`), без заголовка `WWW-Authenticate`.
  - `Conflict` (`409`): `application/json` → `Error` (`{"error": "merchant is archived"}`).
- **Политика кодов ошибок (`400` vs `422` и `409`):**
  - По конвенции `BR-782` все ошибки парсинга параметров, JSON-схемы (`additionalProperties: false`, enum, диапазоны, типы) и доменной валидации (`catalog.ErrInvalidInput`) возвращают **`400 Bad Request`**. Код `422 Unprocessable Entity` намеренно не смешивается с `400`, чтобы клиенты обрабатывали валидацию единообразно по всему API.
  - **`409 Conflict`** зарезервирован для конфликтов жизненного цикла ресурса (`catalog.ErrMerchantArchived`).
  - **`413 Payload Too Large`** (> 64 KiB) и **`415 Unsupported Media Type`** (не `application/json`) применяются к `PATCH` и `PUT` с телом, строго **после** проверки аутентификации и роли.
  - **Задел под Фазу 5 (`POST /api/v1/checks`):** при попытке поставить проверку при `catalog.ErrVerificationDisabled` HTTP-слой маппит ошибку в `503 Service Unavailable` с `{"error": "Проверка временно недоступна"}`.

### 5.2. Изменения публичных эндпоинтов и схем

Поведение существующих публичных маршрутов (`GET /api/v1/merchants`, `GET /api/v1/merchants/{id}`, `GET /api/v1/promocodes`, `GET /api/v1/promocodes/{id}`):

- **Скрытый или архивный магазин:** полностью отсутствует в `GET /api/v1/merchants` и `GET /api/v1/promocodes` (включая `?merchant_id=`, `?category=`, `?search=`); прямые `GET /api/v1/merchants/{id}` и `GET /api/v1/promocodes/{promo_id}` возвращают **`404 Not Found`**.
- **Видимый магазин с отключённой проверкой:** остаётся в списках, поиске и прямом `GET` (`200 OK`), возвращая `verification_enabled: false` и `verification_message: "Проверка временно недоступна"`; поле `latest_check` (исторический результат) сохраняется.
- **Видимый магазин с включённой проверкой (и без глобального отключения):** `verification_enabled: true`, поле `verification_message` опускается.

Изменения в `components.schemas`:

```yaml
    Merchant:
      type: object
      required: [id, name, site_url, verification_enabled]
      properties:
        id:
          type: string
          format: uuid
        name: { type: string }
        site_url:
          type: string
          description: Пустая строка, если у магазина нет безопасного HTTP(S)-адреса.
        description: { type: string }
        verification_enabled:
          type: boolean
          description: Доступна ли проверка промокодов для этого магазина.
        verification_message:
          type: string
          description: >-
            Сообщение пользователю при недоступной проверке
            («Проверка временно недоступна»). Отсутствует при verification_enabled=true.

    PromoCode:
      type: object
      required: [id, merchant_id, code, category, benefit, conditions, apply_url, verification_enabled]
      properties:
        # ... существующие поля без изменений ...
        verification_enabled:
          type: boolean
          description: Доступна ли проверка этого промокода с учётом флагов магазина и глобальных флагов.
        verification_message:
          type: string
          description: >-
            Сообщение пользователю при недоступной проверке
            («Проверка временно недоступна»). Отсутствует при verification_enabled=true.
```

Также на `PATCH /api/v1/merchants/{id}` (`StaffBearer`), `PATCH /api/v1/promocodes/{id}` (`StaffBearer`), `DELETE /api/v1/merchants/{id}` (`AdminBearer`) и `DELETE /api/v1/promocodes/{id}` (`AdminBearer`) добавляется ответ `'403': $ref: '#/components/responses/Forbidden'`, а на `PATCH /api/v1/merchants/{id}` и `DELETE /api/v1/merchants/{id}` — ответ `'409': $ref: '#/components/responses/Conflict'`.

### 5.3. Новые эндпоинты админки магазинов

| Метод и путь | `operationId` | Security | Параметры / Тело | Успех | Ошибки |
|---|---|---|---|---|---|
| `GET /api/v1/admin/merchants` | `listAdminMerchants` | `AdminBearer` | Query: `limit` (1..100, default 20), `offset` (0..10000, default 0), `status` (`visible\|hidden\|archived`), `verification_enabled` (`boolean`), `search` (`string`, без `maxLength` в OpenAPI; trim + валидация ≤100 рун в `AdminService`) | `200` `AdminMerchantPage` | `400`, `401`, `403`, `500`, `default` |
| `GET /api/v1/admin/merchants/{id}` | `getAdminMerchant` | `AdminBearer` | Path: `id` (UUID) | `200` `AdminMerchant` | `400`, `401`, `403`, `404`, `500`, `default` |
| `PUT /api/v1/admin/merchants/{id}/visibility` | `setAdminMerchantVisibility` | `AdminBearer` | Path: `id` (UUID); Body (≤64 KiB, `application/json`): `MerchantVisibilityUpdate` | `200` `AdminMerchant` | `400`, `401`, `403`, `404`, `409`, `413`, `415`, `500`, `default` |
| `PUT /api/v1/admin/merchants/{id}/verification` | `setAdminMerchantVerification` | `AdminBearer` | Path: `id` (UUID); Body (≤64 KiB, `application/json`): `MerchantVerificationUpdate` | `200` `AdminMerchant` | `400`, `401`, `403`, `404`, `409`, `413`, `415`, `500`, `default` |
| `POST /api/v1/admin/merchants/{id}/archive` | `archiveAdminMerchant` | `AdminBearer` | Path: `id` (UUID); без тела | `200` `AdminMerchant` | `400`, `401`, `403`, `404`, `500`, `default` |

**Семантика фильтров `GET /api/v1/admin/merchants`:**
- `?status=visible|hidden|archived` фильтрует строго по **локальному** `visibility_status` магазина (не зависит от глобального `global.visible=false`, чтобы администратор видел локально видимые магазины даже при глобальном скрытии каталога).
- `?verification_enabled=true|false` фильтрует строго по **локальному** переключателю `verification_enabled` магазина (`auto_check`, не затрагивает `check_button`; для архивных магазинов он всегда `false`, даже при отсутствии строк в `feature_flags`, и не зависит от глобального флага `auto_check`).
- `?search=` в `openapi.yaml` намеренно **не задаёт `maxLength`** (аналогично `listPromoCodes.search`): пробелы по краям обрезаются, а длина (≤ 100 рун), UTF-8 и отсутствие NUL-байтов валидируются в `catalog.AdminService`.

### 5.4. Новые схемы OpenAPI

```yaml
    AdminMerchantVisibility:
      type: string
      enum: [visible, hidden, archived]

    AdminMerchant:
      type: object
      additionalProperties: false
      required:
        - id
        - name
        - site_url
        - visibility_status
        - visible
        - effective_visible
        - verification_enabled
        - effective_verification_enabled
        - promo_code_count
        - promo_check_count
      properties:
        id:
          type: string
          format: uuid
        name: { type: string }
        site_url:
          type: string
          description: Пустая строка, если у магазина нет безопасного HTTP(S)-адреса.
        description: { type: string }
        visibility_status:
          $ref: '#/components/schemas/AdminMerchantVisibility'
        visible:
          type: boolean
          description: Локальный флаг видимости магазина (false для скрытого или архивного).
        effective_visible:
          type: boolean
          description: Итоговая видимость в публичном каталоге с учётом archived_at и глобального флага visible.
        verification_enabled:
          type: boolean
          description: Локальный переключатель проверки промокодов магазина (auto_check; не затрагивает check_button; всегда false для архивного магазина).
        effective_verification_enabled:
          type: boolean
          description: Итоговая доступность проверки с учётом archived_at и глобального флага auto_check.
        verification_message:
          type: string
          description: Сообщение при недоступной проверке («Проверка временно недоступна»). Отсутствует при effective_verification_enabled=true.
        archived_at:
          type: string
          format: date-time
          x-ogen-time-format: '2006-01-02T15:04:05.999999999Z07:00'
          description: Время перевода магазина в архив (UTC); отсутствует у неархивных магазинов.
        promo_code_count:
          type: integer
          format: int64
          minimum: 0
        promo_check_count:
          type: integer
          format: int64
          minimum: 0

    AdminMerchantPage:
      type: object
      additionalProperties: false
      required: [items, limit, offset, has_more]
      properties:
        items:
          type: array
          items:
            $ref: '#/components/schemas/AdminMerchant'
        limit: { type: integer }
        offset: { type: integer }
        has_more: { type: boolean }

    MerchantVisibilityUpdate:
      type: object
      additionalProperties: false
      required: [visible]
      properties:
        visible:
          type: boolean
          description: true — вернуть магазин в каталог и поиск; false — скрыть.

    MerchantVerificationUpdate:
      type: object
      additionalProperties: false
      required: [enabled]
      properties:
        enabled:
          type: boolean
          description: true — возобновить проверку промокодов; false — временно отключить.
```

**Примечание по `search` и malformed query на `GET /api/v1/admin/merchants`:**
В `httpapi/httpapi.go` проверка `url.ParseQuery(r.URL.RawQuery)` для `ListAdminMerchantsOperation` должна выполняться **после** `ogen` `SecurityHandler` (в `catalogOperationErrors` middleware или в начале handler), а не до `server.ServeHTTP`, чтобы неавторизованный запрос с битой query-строкой (`?status=%XX`) возвращал `401 Unauthorized`, а `editor` — `403 Forbidden`, не раскрывая валидацию админских параметров.

---

## 6. Архитектура Go-пакетов и слоёв

### 6.1. Карта изменяемых и новых файлов

```text
backend/
├── api/openapi.yaml                              # [EDIT] OpenAPI 3.0.3: StaffBearer/AdminBearer, public verification fields, /api/v1/admin/merchants*
├── migrations/
│   └── 000002_admin_merchants.sql                # [NEW]  archived_at, views, promo_checks triggers (Up + Down)
├── sqlc.yaml                                     # [EDIT] добавить admin.sql + overrides для verification_enabled
├── .mockery.yaml                                 # [EDIT] опционально добавить AdminMerchantRepository (или мок в admin_test.go)
├── cmd/api/main.go                               # [EDIT] wired auth.Authenticator, catalog.NewAdminService(store), httpapi.New(...)
├── internal/
│   ├── auth/
│   │   ├── auth.go                               # [NEW]  Role, Principal, UserStore, Authenticator (HS256 JWT + static admin token), SignHS256Token
│   │   └── auth_test.go                          # [NEW]  unit-тесты аутентификации и RBAC
│   ├── config/
│   │   ├── config.go                             # [EDIT] CoreService.AuthTokenSecret (env-only PROMOCODE_AUTH_TOKEN_SECRET, >=32 bytes)
│   │   └── config_test.go                        # [EDIT] тесты PROMOCODE_AUTH_TOKEN_SECRET
│   ├── database/
│   │   ├── postgres.go                           # [EDIT] Ready() проверяет SELECT-привилегии на 7 отношений и обязательные колонки схемы v2/users через pg_attribute
│   │   └── migrations_test.go                    # [EDIT] поддержка 2 миграций, проверка DownTo(1) (Ready=false), DownTo(0), Up (Ready=true)
│   ├── catalog/
│   │   ├── model.go                              # [EDIT] VerificationUnavailableMessage, VerificationEnabled на Merchant/PromoCode, AdminMerchant, AdminMerchantFilter, VisibilityStatus, PromoCheckJob
│   │   ├── service.go                            # [EDIT] ErrMerchantArchived, ErrVerificationDisabled
│   │   ├── admin.go                              # [NEW]  AdminMerchantRepository, AdminService (ListMerchants, GetMerchant, SetMerchantVisibility, SetMerchantVerification, ArchiveMerchant)
│   │   └── admin_test.go                         # [NEW]  unit-тесты валидации фильтров, пагинации и проброса ошибок
│   ├── storage/postgres/
│   │   ├── admin.sql                             # [NEW]  SQLC-запросы: GetUserByAuthSubject, LockMerchantForUpdate, ListAdminMerchants, GetAdminMerchant, UpsertMerchantVisibilityFlag, UpsertMerchantVerificationFlag, MarkMerchantArchived, UpsertMerchantArchiveFlags, EnqueuePromoCheck
│   │   ├── catalogsql/                           # [GEN]  регенерируется через sqlc v1.31.1
│   │   ├── catalog.go                            # [EDIT] DB interface (DBTX + Begin), withTx, маппинг VerificationEnabled
│   │   ├── catalog_write.go                      # [EDIT] UpdateMerchant/HideMerchant под FOR UPDATE + проверка archived_at; маппинг promo_checks_* constraint-ошибок
│   │   ├── admin.go                              # [NEW]  реализация auth.UserStore, catalog.AdminMerchantRepository, EnqueuePromoCheck
│   │   ├── admin_test.go                         # [NEW]  PG интеграционные тесты админки, архива, kill-switch, поиска, конкурентности
│   │   ├── catalog_test.go                       # [EDIT] актуализация ожидаемых полей VerificationEnabled
│   │   ├── catalog_write_test.go                 # [EDIT] актуализация + кейсы archived merchant
│   │   └── catalog_constraints_test.go           # [EDIT] кейсы триггеров promo_checks (archived, verification disabled, queued->running, manual fallback)
│   └── httpapi/
│       ├── oas/                                  # [GEN]  регенерируется через ogen v1.27.0
│       ├── httpapi.go                            # [EDIT] AdminMerchants interface, auth.Authenticator, 64KiB/415 для PATCH и PUT, порядок проверки malformed query
│       ├── catalog.go                            # [EDIT] NewError (401/403/500 для SecurityError), catalogOperationErrors (409 ErrMerchantArchived, 503 ErrVerificationDisabled), VerificationEnabled/Message в DTO, invalidParamMessage (status, verification_enabled, 4 админские операции для id), invalidBodyMessage (visible, enabled)
│       ├── catalog_write.go                      # [EDIT] securityHandler (HandleAdminBearer + HandleStaffBearer) через auth.Authenticator
│       ├── admin_merchants.go                    # [NEW]  5 обработчиков /api/v1/admin/merchants* + adminMerchantDTO
│       ├── admin_merchants_test.go               # [NEW]  HTTP-тесты RBAC (401/403/500/200), hide/restore, verification toggle, archive, 409, 413/415, no log leaks
│       ├── httpapi_test.go                       # [EDIT] актуализация сигнатуры New и VerificationEnabled в DTO
│       └── catalog_write_test.go                 # [EDIT] актуализация + editor 403 на DELETE /merchants и 204 на PATCH /merchants
```

Также обновить инфраструктуру и документацию (без секретов):
- `compose.yaml`, `deploy/compose.yaml`, `deploy/.env.test.example` — проброс `PROMOCODE_AUTH_TOKEN_SECRET: "${PROMOCODE_AUTH_TOKEN_SECRET:-}"`.
- `docs/backend/DATABASE.md`, `docs/backend/STRUCTURE.md`, `docs/ROADMAP.md` (`BR-814`), `CHANGELOG.md` (`## [Unreleased]`).

### 6.2. Ключевые Go-интерфейсы и сигнатуры

**`backend/internal/auth/auth.go`:**
```go
type Role string

const (
    RoleEditor Role = "editor"
    RoleAdmin  Role = "admin"
)

type User struct {
    ID          uuid.UUID
    AuthSubject string
    Role        Role
}

type Principal struct {
    UserID        uuid.UUID
    AuthSubject   string
    Role          Role
    IsStaticToken bool
}

var (
    ErrUnauthenticated = errors.New("unauthenticated")
    ErrForbidden       = errors.New("forbidden")
    ErrUserNotFound    = errors.New("user not found")
)

type UserStore interface {
    GetUserByAuthSubject(ctx context.Context, authSubject string) (User, error)
}

type Config struct {
    StaticAdminToken string
    TokenSecret      string
    Users            UserStore
    Now              func() time.Time
}

func NewAuthenticator(cfg Config) (*Authenticator, error)
func (a *Authenticator) Enabled() bool
func (a *Authenticator) Authenticate(ctx context.Context, token string, allowedRoles ...Role) (Principal, error)
func SignHS256Token(secret, subject string, expiresAt time.Time) (string, error)
func WithPrincipal(ctx context.Context, principal Principal) context.Context
func PrincipalFromContext(ctx context.Context) (Principal, bool)
```

**`backend/internal/catalog/model.go` (дополнение) и `backend/internal/catalog/admin.go`:**
```go
type PromoCheckJob struct {
    ID          uuid.UUID
    PromoCodeID uuid.UUID
    Method      string
    Status      string
    CreatedAt   time.Time
}

type VisibilityStatus string

const (
    VisibilityVisible  VisibilityStatus = "visible"
    VisibilityHidden   VisibilityStatus = "hidden"
    VisibilityArchived VisibilityStatus = "archived"
)

const VerificationUnavailableMessage = "Проверка временно недоступна"

type AdminMerchant struct {
    ID                           uuid.UUID
    Name                         string
    SiteURL                      string
    Description                  *string
    VisibilityStatus             VisibilityStatus
    Visible                      bool
    EffectiveVisible             bool
    VerificationEnabled          bool
    EffectiveVerificationEnabled bool
    ArchivedAt                   *time.Time
    PromoCodeCount               int64
    PromoCheckCount              int64
}

type AdminMerchantFilter struct {
    Page                Page
    Status              VisibilityStatus
    VerificationEnabled *bool
    Query               string
}

type AdminMerchantRepository interface {
    ListAdminMerchants(ctx context.Context, filter AdminMerchantFilter) ([]AdminMerchant, error)
    GetAdminMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error)
    SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (AdminMerchant, error)
    SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (AdminMerchant, error)
    ArchiveMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error)
}

type AdminService struct {
    repo AdminMerchantRepository
}

func NewAdminService(repo AdminMerchantRepository) *AdminService
func (s *AdminService) ListMerchants(ctx context.Context, filter AdminMerchantFilter) (PageResult[AdminMerchant], error)
func (s *AdminService) GetMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error)
func (s *AdminService) SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (AdminMerchant, error)
func (s *AdminService) SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (AdminMerchant, error)
func (s *AdminService) ArchiveMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error)
```

**`backend/internal/storage/postgres/admin.sql` (точные SQLC-запросы):**

```sql
-- name: GetUserByAuthSubject :one
SELECT id, auth_subject, role
FROM users
WHERE auth_subject = sqlc.arg(auth_subject);

-- name: LockMerchantForUpdate :one
SELECT id, archived_at
FROM merchants
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: GetAdminMerchant :one
SELECT m.id, m.name, m.site_url, m.description, m.archived_at,
       (CASE
           WHEN m.archived_at IS NOT NULL THEN 'archived'
           WHEN NOT COALESCE(fv.enabled, true) THEN 'hidden'
           ELSE 'visible'
       END)::text AS visibility_status,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true))::boolean AS visible,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag = 'visible' AND NOT fg.enabled
       ))::boolean AS effective_visible,
       (m.archived_at IS NULL AND COALESCE(fac.enabled, true))::boolean AS verification_enabled,
       (m.archived_at IS NULL AND COALESCE(fac.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag = 'auto_check' AND NOT fg.enabled
       ))::boolean AS effective_verification_enabled,
       (SELECT count(*) FROM promo_codes AS p WHERE p.merchant_id = m.id)::bigint AS promo_code_count,
       (SELECT count(*)
        FROM promo_checks AS pc
        JOIN promo_codes AS p ON p.id = pc.promo_code_id
        WHERE p.merchant_id = m.id)::bigint AS promo_check_count
FROM merchants AS m
LEFT JOIN feature_flags AS fv
    ON fv.scope = 'merchant' AND fv.scope_id = m.id AND fv.flag = 'visible'
LEFT JOIN feature_flags AS fac
    ON fac.scope = 'merchant' AND fac.scope_id = m.id AND fac.flag = 'auto_check'
WHERE m.id = sqlc.arg(id);

-- name: ListAdminMerchants :many
SELECT m.id, m.name, m.site_url, m.description, m.archived_at,
       (CASE
           WHEN m.archived_at IS NOT NULL THEN 'archived'
           WHEN NOT COALESCE(fv.enabled, true) THEN 'hidden'
           ELSE 'visible'
       END)::text AS visibility_status,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true))::boolean AS visible,
       (m.archived_at IS NULL AND COALESCE(fv.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag = 'visible' AND NOT fg.enabled
       ))::boolean AS effective_visible,
       (m.archived_at IS NULL AND COALESCE(fac.enabled, true))::boolean AS verification_enabled,
       (m.archived_at IS NULL AND COALESCE(fac.enabled, true) AND NOT EXISTS (
           SELECT 1
           FROM feature_flags AS fg
           WHERE fg.scope = 'global' AND fg.flag = 'auto_check' AND NOT fg.enabled
       ))::boolean AS effective_verification_enabled,
       (SELECT count(*) FROM promo_codes AS p WHERE p.merchant_id = m.id)::bigint AS promo_code_count,
       (SELECT count(*)
        FROM promo_checks AS pc
        JOIN promo_codes AS p ON p.id = pc.promo_code_id
        WHERE p.merchant_id = m.id)::bigint AS promo_check_count
FROM merchants AS m
LEFT JOIN feature_flags AS fv
    ON fv.scope = 'merchant' AND fv.scope_id = m.id AND fv.flag = 'visible'
LEFT JOIN feature_flags AS fac
    ON fac.scope = 'merchant' AND fac.scope_id = m.id AND fac.flag = 'auto_check'
WHERE (
    sqlc.arg(status)::text = ''
    OR CASE
        WHEN m.archived_at IS NOT NULL THEN 'archived'
        WHEN NOT COALESCE(fv.enabled, true) THEN 'hidden'
        ELSE 'visible'
    END = sqlc.arg(status)::text
)
  AND (
    sqlc.narg(verification_enabled)::boolean IS NULL
    OR (m.archived_at IS NULL AND COALESCE(fac.enabled, true))
       = sqlc.narg(verification_enabled)::boolean
)
  AND (
    sqlc.arg(search)::text = ''
    OR strpos(lower(m.name), lower(sqlc.arg(search)::text)) > 0
    OR strpos(lower(m.site_url), lower(sqlc.arg(search)::text)) > 0
)
ORDER BY m.name, m.id
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: UpsertMerchantVisibilityFlag :exec
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
VALUES ('merchant', sqlc.arg(id), 'visible', sqlc.arg(visible))
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: UpsertMerchantVerificationFlag :exec
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
VALUES ('merchant', sqlc.arg(id), 'auto_check', sqlc.arg(enabled))
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: MarkMerchantArchived :exec
UPDATE merchants
SET archived_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND archived_at IS NULL;

-- name: UpsertMerchantArchiveFlags :exec
INSERT INTO feature_flags (scope, scope_id, flag, enabled)
VALUES ('merchant', sqlc.arg(id), 'visible', false),
       ('merchant', sqlc.arg(id), 'auto_check', false)
ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled;

-- name: EnqueuePromoCheck :one
INSERT INTO promo_checks (promo_code_id, method, status)
SELECT id, 'api', 'queued'
FROM promo_codes
WHERE id = sqlc.arg(promo_code_id)
RETURNING id, promo_code_id, method, status, created_at;
```

**`backend/internal/storage/postgres/admin.go` и `catalog.go` (детали реализации):**
- `CatalogStore.withTx(ctx, fn)`: открывает транзакцию (или savepoint на тестовом `pgx.Tx`) через `s.db.Begin(ctx)`; в `defer` при незакоммиченной транзакции вызывает `tx.Rollback` с `rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second); defer cancel()`, чтобы отменённый клиентский контекст не оставлял транзакцию/savepoint незакрытыми.
- `mapAdminMerchant`: применяет `safeHTTPURL(row.SiteURL)` и `utcTime(row.ArchivedAt)` (аналогично `mapMerchant` и `mapPromoCode`).
- `func (s *CatalogStore) EnqueuePromoCheck(ctx context.Context, promoCodeID uuid.UUID) (catalog.PromoCheckJob, error)`:
  - `errors.Is(err, pgx.ErrNoRows)` → `catalog.ErrNotFound`;
  - `*pgconn.PgError` с `Code == "23514"`:
    - `ConstraintName == "promo_checks_merchant_archived"` → `catalog.ErrMerchantArchived`;
    - `ConstraintName == "promo_checks_verification_disabled"` → `catalog.ErrVerificationDisabled`;
    - `ConstraintName == "promo_checks_merchant_required"` → `fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)`;
  - прочие ошибки → `fmt.Errorf("enqueue promo check: %w", err)`;
  - возвращаемый `CreatedAt` нормализуется в UTC (`row.CreatedAt.UTC()`).

**`backend/internal/httpapi/httpapi.go` и `catalog.go`:**
Для чистой инициализации используется структура `httpapi.Dependencies` в `httpapi.New(deps Dependencies) (http.Handler, error)` (пакет `internal/httpapi` приватный, единственные вызывающие — `cmd/api/main.go` и `httpapi/*_test.go`):
- `Catalog Catalog`
- `Writer catalog.WriteRepository`
- `AdminMerchants AdminMerchants`
- `Auth *auth.Authenticator`
- `CheckReady func(context.Context) error`
- `Logger *slog.Logger`

Проверки в `httpapi.New`:
- Если `deps.Auth != nil && deps.Auth.Enabled()`, то `deps.Writer == nil || deps.AdminMerchants == nil` → возвращается ошибка инициализации.
- Точный dispatch в `httpapi/catalog.go:NewError`:
```go
if _, ok := errors.AsType[*ogenerrors.SecurityError](err); ok {
    switch {
    case errors.Is(err, auth.ErrForbidden):
        return errorDTO(http.StatusForbidden, "forbidden")
    case errors.Is(err, auth.ErrUnauthenticated),
        errors.Is(err, ogenerrors.ErrSecurityRequirementIsNotSatisfied):
        res := errorDTO(http.StatusUnauthorized, "unauthorized")
        res.WWWAuthenticate = oas.NewOptString("Bearer")
        return res
    default:
        // Storage/internal error from UserStore inside SecurityHandler:
        // fall through to safe h.logFailure + 500 Internal Server Error.
    }
}
```
- Доменные ошибки обрабатываются строго в `catalogOperationErrors` middleware (`ErrInvalidInput` → `400`, `ErrNotFound` → `404`, `ErrMerchantArchived` → `409 {"error":"merchant is archived"}`, `ErrVerificationDisabled` → `503 {"error":"Проверка временно недоступна"}`).
- Расширение сообщений ошибок валидации в `httpapi/catalog.go`:
  - `invalidParamMessage`: добавить кейсы `"status"` (`"status must be visible, hidden, or archived"`), `"verification_enabled"` (`"verification_enabled must be a single boolean"`), и в кейс `"id"` добавить 4 новые операции (`oas.GetAdminMerchantOperation`, `oas.SetAdminMerchantVisibilityOperation`, `oas.SetAdminMerchantVerificationOperation`, `oas.ArchiveAdminMerchantOperation` → `"merchant ID must be a UUID"`).
  - `invalidBodyMessage`: добавить поля `"visible"` и `"enabled"`.

### 6.3. Команды кодогенерации и ограничения линтера

Все команды запускаются из `backend/` (инструменты закешированы в `GOMODCACHE`, `golangci-lint v2.15.0` в `~/go/bin`):

```sh
# 1. Регенерация OpenAPI-сервера (ogen v1.27.0)
go run github.com/ogen-go/ogen/cmd/ogen --config api/.ogen.yaml --target internal/httpapi/oas --package oas --clean api/openapi.yaml

# 2. Регенерация SQLC (sqlc v1.31.1)
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

# 3. Регенерация моков (при обновлении .mockery.yaml, mockery v3.9.2)
go run github.com/vektra/mockery/v3@v3.9.2

# 4. Применение миграций на тестовой БД
go run ./cmd/migrate up

# 5. Линтер (строгий конфиг .golangci.yml: funlen<=100L/60stmts, gocyclo<=15, nestif<=5, sloglint, gosec, revive, exhaustive, modernize, gofumpt)
PATH="$HOME/go/bin:$PATH" golangci-lint run --config=.golangci.yml ./...
```

---

## 7. Обязательный план тестирования

Все проверки должны проходить с детектором гонок (`go test -race -count=1 ./...`) и без предупреждений `golangci-lint`.

### 7.1. Unit-тесты (без БД)

1. **`internal/config/config_test.go`:**
   - `PROMOCODE_AUTH_TOKEN_SECRET`: пустой (отключён), валидный `>= 32` байт, `< 32` байт, ведущие/замыкающие пробелы, управляющие символы, игнорирование значения из YAML, отсутствие утечки секрета в тексте ошибки.
2. **`internal/auth/auth_test.go`:**
   - Статический `PROMOCODE_CATALOG_WRITE_TOKEN`: совпадение даёт `RoleAdmin` для `AdminBearer` и `StaffBearer`, несовпадение → `ErrUnauthenticated` (и fallback к JWT при настроенном `TokenSecret`).
   - HS256 JWT: валидный `admin` → проходит `AdminBearer` и `StaffBearer`; валидный `editor` → проходит `StaffBearer`, получает `ErrForbidden` на `AdminBearer`; валидный токен с неизвестным `sub` → `ErrForbidden`.
   - Ошибки JWT (все → `ErrUnauthenticated`): пустой токен, битый формат, символы `\r`/`\n` внутри сегментов, не-канонический base64url, `alg: "none"`, `alg: "RS256"`, изменённый payload/подпись, отсутствующий/`null`/строковый/истёкший `exp`, `null`/будущий `nbf`, `null`/строковый `iat`, пустой `sub` или `sub` с ведущими/замыкающими пробелами.
   - Проброс технической ошибки `UserStore` без подмены на `401`/`403`.
   - Конструктор: ошибка при `TokenSecret != ""` и `Users == nil`; `Enabled() == false` и fail-closed при обоих пустых секретах.
   - `WithPrincipal` / `PrincipalFromContext`.
3. **`internal/catalog/admin_test.go`:**
   - `ListMerchants`: пагинация (`limit + 1` → `has_more`), пустой slice вместо `nil`, нормализация пробелов в `Query`, валидные фильтры `status` (`visible`, `hidden`, `archived`) и `verification_enabled` (`true`, `false`).
   - Отклонение невалидного ввода до обращения к репозиторию (`ErrInvalidInput`): неизвестный `status`, невалидный `limit`/`offset`, `search` > 100 рун / NUL / битый UTF-8.
   - Проброс `ErrNotFound` и `ErrMerchantArchived` из `GetMerchant`, `SetMerchantVisibility`, `SetMerchantVerification`, `ArchiveMerchant`.

### 7.2. Тесты миграций и SQL-ограничений (PostgreSQL)

4. **`internal/database/migrations_test.go`:**
   - `Up` применяет ровно версии `[1, 2]`, `Ready()` возвращает `nil` (включая проверку `users` SELECT privilege).
   - Повторный `Up` применяет 0 миграций.
   - `DownTo(1)` откатывает `000002`: удаляет триггеры, функцию, индекс и `merchants.archived_at`, возвращает `public_merchants` (4 колонки) и `public_promo_codes` к схеме v1 (`Ready()` → `unavailable`, `/ready` → `503`).
   - `DownTo(0)` полностью очищает схему (`Ready()` → unavailable), последующий `Up` снова чисто поднимает `[1, 2]` (`Ready()` → `nil`, `/ready` → `200`).
5. **`internal/storage/postgres/catalog_constraints_test.go`:**
   - `INSERT INTO promo_checks` (`method='api'`) для архивного магазина → SQLSTATE `23514`, constraint `promo_checks_merchant_archived`.
   - `INSERT INTO promo_checks` (`method='manual'`) для архивного магазина → SQLSTATE `23514`, constraint `promo_checks_merchant_archived`.
   - `INSERT INTO promo_checks` (`method='api'`) при `merchant.auto_check=false`, `global.auto_check=false` и `promo_code.auto_check=false` → SQLSTATE `23514`, constraint `promo_checks_verification_disabled`; при `check_button=false` на любом уровне `INSERT` и `queued → running` **успешны**.
   - `INSERT INTO promo_checks` (`method='manual'`) при отключённой проверке у **неархивного** магазина → **успешно** (ручной fallback работает).
   - `UPDATE promo_checks SET status='running', started_at=now()` из `queued` после отключения проверки или архивирования → SQLSTATE `23514` (`promo_checks_verification_disabled` / `promo_checks_merchant_archived`).
   - `UPDATE promo_checks SET status='applied', started_at=now(), finished_at=now(), result='{}'` и `status='rejected'` напрямую из `queued` после отключения проверки или архивирования → SQLSTATE `23514` (`promo_checks_verification_disabled` / `promo_checks_merchant_archived`).
   - `UPDATE promo_checks SET status='inconclusive', finished_at=now(), result='{"reason_code":"cancelled"}'` из `queued` после отключения проверки или архивирования → **успешно** (дренаж/отмена очереди разрешены).
   - `UPDATE promo_checks SET status='applied', finished_at=now(), result='{}'` из `running` после отключения проверки или архивирования → **успешно** (уже идущая проверка завершается корректно).
   - `INSERT INTO promo_checks` для `promo_code` с `merchant_id IS NULL` → SQLSTATE `23514`, constraint `promo_checks_merchant_required`.
   - `INSERT INTO promo_checks` для несуществующего `promo_code_id` по-прежнему отдаёт SQLSTATE `23503`, `promo_checks_promo_code_id_fkey`.
   - `merchants.archived_at = 'infinity'` → SQLSTATE `23514`, constraint `merchants_archived_at_valid_range`.

### 7.3. Интеграционные тесты PostgreSQL-репозитория (`internal/storage/postgres/admin_test.go`)

6. **Список и фильтры админки (`ListAdminMerchants` / `GetAdminMerchant`):**
   - Возвращает `visible`, `hidden` и `archived` магазины, стабильная сортировка `(name, id)`, корректная пагинация.
   - Фильтры `status`, `verification_enabled`, буквальный `search` по `name` и `site_url` (включая спецсимволы `%` и `_`).
   - Корректный подсчёт `promo_code_count` (все статусы `published`/`pending`/`check_only`/`rejected`) и `promo_check_count`.
   - Разделение локальных (`visible`, `verification_enabled`) и эффективных (`effective_visible`, `effective_verification_enabled`) флагов при активном `global` `false`.
7. **Скрытие и возврат магазина (`SetMerchantVisibility`):**
   - `visible=false` убирает магазин из `ListMerchants`/`GetMerchant` (`ErrNotFound`) и все его промокоды (даже с `promo_code.visible=true`) из `ListPromoCodes` (включая `search`) и `GetPromoCode` (`ErrNotFound`).
   - Фоновая постановка проверки `EnqueuePromoCheck` для скрытого магазина с включённой проверкой **продолжает работать**.
   - `visible=true` возвращает магазин и его опубликованные актуальные промокоды в каталог и поиск, не раскрывая индивидуально скрытые/просроченные/неопубликованные коды.
   - Ортогональность: скрытие и возврат не сбрасывают `verification_enabled=false`.
   - Повторные вызовы идемпотентны; несуществующий UUID → `ErrNotFound` без сиротских строк в `feature_flags`.
8. **Временное отключение и возобновление проверки (`SetMerchantVerification`):**
   - `enabled=false` **не скрывает** магазин и его промокоды в публичном каталоге и поиске; `GetMerchant`/`ListMerchants`/`GetPromoCode`/`ListPromoCodes` возвращают `VerificationEnabled == false`, сохраняя `latest_check`.
   - `EnqueuePromoCheck` возвращает `ErrVerificationDisabled`, количество строк в `promo_checks` не растёт.
   - `enabled=true` возвращает `VerificationEnabled == true` (если нет `global` `false`), `EnqueuePromoCheck` снова создаёт `queued` задачу.
   - При активном `global.auto_check=false` локальное `enabled=true` не включает эффективную проверку; `check_button=false` на любом уровне не влияет на `verification_enabled`, не блокирует `EnqueuePromoCheck` и не перезаписывается операциями `SetMerchantVerification` и `ArchiveMerchant`.
9. **Архивирование с сохранением истории (`ArchiveMerchant`):**
   - Магазин с промокодами и историей `promo_checks` переходит в `archived` с непустым `archived_at`.
   - Исчезает из публичного каталога и поиска (`ErrNotFound` на `GetMerchant` / `GetPromoCode`), остаётся доступен в `ListAdminMerchants`/`GetAdminMerchant` с неизменным `promo_code_count` и `promo_check_count` и всеми исходными строками `promo_checks` в БД.
   - `EnqueuePromoCheck` → `ErrMerchantArchived`; `SetMerchantVisibility`, `SetMerchantVerification`, `UpdateMerchant`, `HideMerchant` → `ErrMerchantArchived`.
   - Повторный `ArchiveMerchant` идемпотентен и сохраняет исходный `archived_at`.
10. **RBAC-чтение `users` (`GetUserByAuthSubject`) и конкурентные блокировки:**
    - Возвращает `admin`/`editor`, `auth.ErrUserNotFound` для отсутствующего субъекта; обновление роли в `users` сразу читается следующим запросом.
    - **Тест конкурентности `FOR UPDATE` vs `FOR KEY SHARE`:** запускается в **отдельной временной схеме PostgreSQL** (`CREATE SCHEMA test_admin_concurrent_<hex>` + Goose `Up` + отдельный `*pgxpool.Pool` с `search_path`, удаляется через `DROP SCHEMA ... CASCADE` в `t.Cleanup` — аналогично `database/migrations_test.go`, а НЕ внутри одиночной `pgx.Tx` из `openCatalogTest`, которая не может проверять межтранзакционные блокировки и требует пустую default-схему). Проверяет, что параллельные транзакции `ArchiveMerchant` / `SetMerchantVerification(false)` и `EnqueuePromoCheck` сериализуются на строке `merchants` без гонок и без проскочивших проверок после коммита отключения/архивации.

### 7.4. HTTP API и сквозные тесты (`internal/httpapi/admin_merchants_test.go` + `catalog_write_test.go`)

11. **RBAC и безопасность транспорта:**
    - Анонимный / неверный / истёкший / подделанный токен на всех 5 `/api/v1/admin/merchants*` и на `DELETE /api/v1/merchants/{id}` → `401 {"error":"unauthorized"}` + `WWW-Authenticate: Bearer`, пустые логи, тело запроса не читается.
    - Аутентифицированный `editor` на всех 5 `/api/v1/admin/merchants*` и на `DELETE /api/v1/merchants/{id}` → `403 {"error":"forbidden"}`, без `WWW-Authenticate`, пустые логи, тело запроса не читается.
    - Аутентифицированный `editor` на `PATCH /api/v1/merchants/{id}` и `PATCH /api/v1/promocodes/{id}` → `204 No Content`.
    - Аутентифицированный субъект без записи в `users` → `403 Forbidden`.
    - Техническая ошибка `UserStore` внутри `SecurityHandler` → `500 {"error":"internal server error"}` (а не `401`!), с безопасным логом `logFailure` без утечки токена/`auth_subject`/деталей БД.
    - `httpapi.New` отклоняет конфигурацию, когда `Auth.Enabled() == true`, а `Writer == nil` или `AdminMerchants == nil`.
    - `GET /api/v1/admin/merchants?status=%XX`: без токена → `401`, с `editor` → `403`, с `admin` → `400 {"error":"invalid query string"}`.
    - `PUT /visibility` и `PUT /verification`: > 64 KiB → `413`, не `application/json` / пустой `Content-Type` → `415`, неизвестные поля / пустой JSON / неверный тип boolean → `400`, `Cache-Control: no-store` на всех ответах.
12. **Функциональные HTTP-сценарии (в т.ч. end-to-end с реальным PostgreSQL или полным стеком `httpapi → service → postgres`):**
    - Полный цикл `admin`: список → скрыть (`200`, публичный `GET` → `404`) → вернуть (`200`, публичный `GET` → `200`) → отключить проверку (`200`, публичный `GET` магазина и промокодов → `200` с `verification_enabled: false` и `verification_message: "Проверка временно недоступна"`) → возобновить проверку (`200`, публичный `GET` → `verification_enabled: true`, `verification_message` отсутствует) → отправить в архив (`200` с `archived_at` и сохранённым `promo_check_count > 0`, публичный `GET` → `404`) → попытка скрыть/вернуть/переключить проверку/отредактировать архивный магазин → `409 {"error":"merchant is archived"}`.
    - Проверка отсутствия утечки секретов, токенов, `auth_subject`, UUID и деталей БД в логах при `401`, `403`, `409` и `500`.

### 7.5. Финальная проверка качества (gate перед PR)

```sh
cd backend
go build ./...
PROMOCODE_TEST_DATABASE_URL="<empty-migrated-pg-dsn>" go test -race -count=1 ./...
PATH="$HOME/go/bin:$PATH" golangci-lint run --config=.golangci.yml ./...
```
