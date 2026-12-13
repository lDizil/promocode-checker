# Техническая спецификация: BR-810 — Гостевой доступ, rate-limiting и вход

- **YouTrack:** [BR-810](https://goddev.myjetbrains.com/youtrack/issue/BR-810) («Спроектировать гостевой доступ и вход»)
- **GitHub Issue:** [#24](https://github.com/lDizil/promocode-checker/issues/24)
- **Ветка:** `BR-810-guest-access-design`
- **Статус:** спроектировано (готово к реализации гостевых сессий и rate-limiting в `BR-815`; контур входа по почте — для Post-MVP Фазы 6)
- **Связанные документы:** [ARD](../../ARD.md) · [ROADMAP](../../ROADMAP.md) · [ARCHITECTURE](../ARCHITECTURE.md) · [DATABASE](../DATABASE.md) · [STRUCTURE](../STRUCTURE.md) · [DESIGN_SPEC](../../design/DESIGN_SPEC.md) · [GLOSSARY](../../../GLOSSARY.md) · [BR-814](BR-814-admin-merchants.md)

---

## 1. Трассировка требований и проверка на противоречия

### 1.1. Исходная постановка BR-810

> «Предлагаем гостевой поиск, отправку и проверку. Результат проверки привязываем к гостевой сессии; ограничиваем частоту запросов к нашему API.
>
> Если нужна личная история между устройствами, предлагаем вход по одноразовой ссылке на почту. С продуктом решаем, какие личные функции этот вход должен открывать.»

### 1.2. Матрица трассировки требований

| Источник | Требование | Решение в спецификации |
|---|---|---|
| **ARD** ADR-05, L-03, §8.1.3 | MVP без аккаунтов и персональных данных (152-ФЗ); «10 секунд до кода. Без регистрации» | Анонимная `HttpOnly; SameSite=Lax; Secure` cookie `pc_guest` с непрозрачным случайным 256-битным токеном; в БД `guest_sessions` хранится только `SHA-256` хеш токена без email, телефона, User-Agent и открытого IP. |
| **ARD** §11, **BR-810** | Защита от накрутки отзывов (`Feedback`), спама присланными кодами (`Submission`) и злоупотребления проверками (`promo_checks`) | Таблица `guest_sessions` с привязкой к `promo_feedback` (`UNIQUE (promo_code_id, guest_session_id)` с upsert при «Изменить»), `promo_codes.submitted_by_guest_session_id` / `promo_submissions`, `promo_checks.guest_session_id` + `check_requests`. |
| **BR-810**, **DESIGN_SPEC** §4.9 | Ограничение частоты запросов к API и корректная обработка `429` | Многоуровневый rate-limiting (`guest_session`, IP `/32`·`/64`, подсеть `/24`·`/48`, глобальные квоты); контракт `429 Too Many Requests` с `Retry-After`, `RateLimit-*` и OpenAPI-схемой `RateLimitError`; гибридное хранение (In-Memory GCRA + доменные инварианты в PostgreSQL) с интерфейсом под Redis. |
| **ARCHITECTURE** §2.1, §3.1 | `Guard & Scoring Engine` в `Core Service`, отсутствие синхронной зависимости от `Checker Farm` | Rate-limit работает в `Core Service` до парсинга тяжёлого тела и до постановки заданий в `Checker Farm`; cache-hit не расходует глобальную квоту фермы. |
| **ARD** L-03, **ROADMAP** Фаза 6 | Вход по одноразовой ссылке на почту (P1+ / Post-MVP) | Чёткий продуктовый/правовой/технический триггер запуска; чек-лист 152-ФЗ (РКН, локализация в РФ, отдельное согласие, изоляция от админского RBAC `users`); защищённая схема `magic_link_tokens` (POST-подтверждение против link-prefetchers, anti-enumeration, слияние `guest_session`). |
| **BR-810** | Синхронизация с продуктом (Викой) по личным функциям Post-MVP | Зафиксированный перечень открытых продуктовых развилок (§8) с рекомендованным вариантом по умолчанию. |

### 1.3. Проверка противоречий с существующей архитектурой и кодом

Критических противоречий с `docs/ARD.md`, `docs/backend/ARCHITECTURE.md` и `docs/backend/DATABASE.md`, требующих остановки (`To be discussed`), не обнаружено. Выявлены **5 технических расхождений/деталей интеграции**, которые явно разрешаются этой спецификацией для `BR-815`:

1. **`frontend/src/app/api-proxy.ts` (локальный SSR/Vite proxy):**
   - Сейчас `api-proxy.ts` пропускает только `GET` и `HEAD` (`405` для `POST`), а `SAFE_REQUEST_HEADERS` / `SAFE_RESPONSE_HEADERS` вырезают `cookie` и `set-cookie` (это закреплено в `api-proxy.test.ts`).
   - В `BR-815` прокси необходимо расширить строго по whitelist: пропускать `POST` для публичных клиентских маршрутов, передавать **только** cookie `pc_guest` в upstream, возвращать `Set-Cookie` **только** для `pc_guest` и пробрасывать `Retry-After` / `RateLimit-*`, **не** открывая админские маршруты и **не** передавая `Authorization` или посторонние cookie.
2. **Префикс публичных путей (`/api/v1/*` vs `/api/*` в старых моках):**
   - В `ROADMAP.md` и фронтенд-моках `BR-786` (`feedback.mutations.ts`, `submission.mutations.ts`) фигурируют пути `/api/offers/:id/feedback`, `/api/submissions`, `/api/checks`.
   - После `BR-782`, `BR-787` и `BR-814` реальный `Core Service` и `backend/api/openapi.yaml` используют версионированный префикс **`/api/v1/*`**. Все новые эндпоинты (`POST /api/v1/guest/session`, отзывы, отправка кодов, проверки) проектируются под `/api/v1/...`.
3. **Разделение контуров аутентификации (`users` vs `guest_sessions` vs будущий `accounts`):**
   - Таблица `users` в `000001_core_schema.sql` предназначена исключительно для команды (`editor`, `admin`) и аутентификации `StaffBearer`/`AdminBearer` (`BR-814`).
   - Гостевые сессии (`guest_sessions`) и будущие публичные аккаунты P1+ (`accounts`) **полностью изолированы** от таблицы `users`, чтобы ни одна ошибка в публичном контуре не могла привести к эскалации прав в админке.
4. **Локализация при будущем переходе к P1+ (152-ФЗ):**
   - Текущий `test`-стенд (`BR-812`) развёрнут без ПД на внешнем VPS (`exit-1`). При вводе email-аккаунтов (P1+) база с ПД обязана находиться в РФ (ч. 5 ст. 18 152-ФЗ) — это зафиксировано как жёсткий pre-launch gate для Фазы 6.
5. **Политика конфиденциальности (`frontend/src/pages/privacy.tsx`):**
   - В текущей `privacy.tsx` указано, что используется только cookie `theme`. При активации гостевых cookie в `BR-815` / Фазе 3 текст `privacy.tsx` дополняется описанием технической cookie `pc_guest` (без ПД и рекламного трекинга).

---

## 2. Модель гостевых сессий (MVP без ПД, ADR-05 / 152-ФЗ)

### 2.1. Формат и атрибуты cookie `pc_guest`

Для идентификации гостя используется непрозрачный (opaque) случайный токен в host-only HTTP cookie:

| Параметр | Значение | Обоснование |
|---|---|---|
| **Имя cookie** | `pc_guest` | Единое имя для HTTPS (`prod`/`test`) и локального HTTP (`vite dev`), без ветвления в `api-proxy.ts`. Префикс `__Host-` не используется из-за работы без TLS в локальном dev, но эквивалентная изоляция достигается отсутствием атрибута `Domain` и `Path=/`. |
| **Значение (токен)** | `base64.RawURLEncoding` от **32 криптографически случайных байт** (`crypto/rand.Read`) | Ровно **43 символа** строго из алфавита `^[A-Za-z0-9_-]{43}$` (256 бит энтропии). Не содержит UUID, timestamp, подписи или метаданных; не требует URL-экранирования. |
| **Хранение на сервере** | `SHA-256([]byte(rawToken))` (32 байта, `bytea` в PostgreSQL) | В БД и памяти хранится только односторонний хеш; утечка дампа БД не позволяет выдать себя за активного гостя. |
| **`HttpOnly`** | `true` (всегда) | Блокирует чтение токена через `document.cookie` при XSS. |
| **`SameSite`** | `Lax` (всегда) | Защищает `POST`-мутации от CSRF со сторонних сайтов, но сохраняет cookie при переходе по внешним ссылкам на наш сайт (поисковики, Telegram, в будущем magic-link). |
| **`Secure`** | `true` по умолчанию (`PROMOCODE_GUEST_COOKIE_SECURE=true`) | В `prod` и `test` за Nginx/Caddy передаётся строго по HTTPS. В локальной HTTP-разработке без TLS отключается явно через `PROMOCODE_GUEST_COOKIE_SECURE=false`. |
| **`Path`** | `/` | Доступна для `/api/v1/*` и SSR-страниц (если потребуется в будущем). |
| **`Domain`** | Не задаётся (host-only) | Cookie не утекает на соседние или посторонние поддомены. |
| **`Max-Age`** | `7776000` (90 дней) | Согласуется с TTL сессии в БД (`PROMOCODE_GUEST_SESSION_TTL=2160h`). |

**Быстрая валидация формата до БД:** любой заголовок `Cookie: pc_guest=<val>`, который содержит более одного значения `pc_guest`, имеет длину `!= 43`, содержит символы вне `[A-Za-z0-9_-]` или не декодируется через `base64.RawURLEncoding.Strict().DecodeString` в ровно 32 байта, немедленно отвергается в Go-процессе **без обращения к PostgreSQL**.

### 2.2. Жизненный цикл, TTL, продление и ротация

1. **Когда сессия НЕ создаётся:**
   - На `GET /health`, `GET /ready`, статике и на публичных read-only маршрутах каталога (`GET /api/v1/merchants*`, `GET /api/v1/promocodes*`, `GET /api/v1/offers/check-duplicate`).
   - Причина: read-запросы каталога вызываются в том числе SSR-рендером (`frontend` → `http://api:8080`), краулерами и prefetch-запросами; массовое создание `guest_sessions` на чтении переполнит БД и нарушит принцип минимальности cookie (152-ФЗ).
2. **Когда сессия создаётся:**
   - **Лениво (auto-issue)** при первом успешном state-changing запросе от клиента без валидной cookie (`POST /api/v1/promocodes/{id}/feedback`, `POST /api/v1/submissions`, `POST /api/v1/checks`). Новая запись `guest_sessions` вставляется **в той же транзакции БД**, что и полезная запись, **после** прохождения rate-limiting и валидации запроса (`400`/`404`/`409`/`413`/`415`/`429` никогда не плодят пустые сессии!).
   - **Явно (bootstrap)** через `POST /api/v1/guest/session` — идемпотентный эндпоинт для клиентской инициализации/проверки поддержки cookies до отправки формы (например, перед `POST /api/v1/checks`). Если валидная cookie уже есть — возвращает `200 OK`, если нет — создаёт сессию и возвращает `201 Created` с `Set-Cookie`.
3. **Скользящее продление (Sliding Renewal) и debounce:**
   - TTL сессии = **90 дней** (`90 * 24h`).
   - Чтобы избежать записи в PostgreSQL на каждый запрос (например, поллинг `GET /api/v1/checks/{id}`), `last_seen_at` обновляется не чаще **1 раза в 1 час** (`touch_interval = 1h`).
   - Если при обновлении `last_seen_at` до `expires_at` осталось **меньше 60 дней**, сервер сдвигает `expires_at = now + 90d` и повторно отправляет `Set-Cookie: pc_guest=<token>; ...; Max-Age=7776000`.
4. **Безопасная ротация токена без гонок (`prev_token_hash` + grace-окно):**
   - Чтобы долгоживущий токен в cookie периодически обновлялся без потери привязки к `guest_sessions.id`, если возраст текущего токена (`now - token_rotated_at`) **≥ 30 дней** (`rotate_after = 720h`):
     - сервер генерирует новый `new_raw_token` и атомарно обновляет строку `guest_sessions` (`WHERE id = $1 AND token_hash = $current_hash`):
       - `prev_token_hash = token_hash`
       - `prev_token_expires_at = now + 60s`
       - `token_hash = sha256(new_raw_token)`
       - `token_rotated_at = now`
       - `last_seen_at = now`
       - `expires_at = now + 90d`
     - в ответ добавляется `Set-Cookie: pc_guest=<new_raw_token>; ...`.
   - **Защита от параллельных запросов:** если браузер одновременно отправил два запроса со старым токеном, второй запрос в течение **60 секунд** (`prev_token_expires_at > clock_timestamp()`) успешно распознаётся по `prev_token_hash` (без повторной ротации!). При обычном запросе с новым токеном после истечения 60 секунд `prev_token_hash` и `prev_token_expires_at` очищаются в `NULL`.
   - **Инвариант:** `guest_sessions.id` при ротации токена не меняется; все связанные отзывы, отправки и проверки остаются привязаны к той же сессии.

### 2.3. Матрица поведения в граничных сценариях

| Сценарий | Read-эндпоинты каталога (`GET /merchants*`, `/promocodes*`) | Write-эндпоинты (`POST feedback / submissions / checks`, `POST /guest/session`) | Приватное чтение (`GET /api/v1/checks/{id}`) |
|---|---|---|---|
| **Первый запрос (нет cookie)** | `200`, cookie не создаётся и не требуется | Проверяется IP/Subnet rate-limit + квота `guest_session_create`; создаётся `guest_sessions`, выставляется `Set-Cookie: pc_guest=...` | `404 Not Found` (новая сессия не создаётся) |
| **Валидная активная cookie** | `200`, БД `guest_sessions` не опрашивается | Используется найденный `guest_session_id`; при необходимости срабатывает touch/sliding renewal/rotation | Проверка принадлежности `guest_session_id`; если чужой или не найден — `404` |
| **Битая / подделанная / истекшая cookie** | Игнорируется (или не читается), каталог работает | Трактуется как отсутствие сессии: при прохождении IP-лимита создаётся новая `guest_session` и перезаписывается `Set-Cookie` | `404 Not Found` + сброс битой cookie (`Set-Cookie: pc_guest=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax; ...`) |
| **Пользователь очистил cookies** | Каталог работает без изменений | Создаётся новая `guest_session`; защита от накруток обеспечивается IP/Subnet лимитами (см. §4.2). Прошлые агрегаты `promo_feedback` сохраняются в БД | `404 Not Found` (при повторной проверке пользователь попадает в TTL-кеш без повторной нагрузки на ферму) |

### 2.4. Совместимость с Nginx/Caddy, SSR и локальным Vite/Nitro proxy

```mermaid
flowchart LR
    B["Браузер\n(Cookie: pc_guest=...)"]
    subgraph Prod["Prod / Test (один origin HTTPS)"]
        RP["Nginx / Caddy"]
        RP -->|"/api/*"| GoAPI["Go Core Service\n(:18080)"]
        RP -->|"/* (HTML/SSR)"| SSR["TanStack Start SSR\n(:13000)"]
        SSR -->|"SSR GET /api/v1/*\n(без cookie, trusted proxy)"| GoAPI
    end
    subgraph Local["Local Dev (pnpm dev)"]
        Vite["TanStack Start / Vite\n(:3000)"]
        Proxy["api-proxy.ts\n(whitelist POST + pc_guest)"]
        Vite --> Proxy -->|"http://127.0.0.1:8080"| GoLocal["Go API (:8080)"]
    end
    B -->|"HTTPS"| RP
    B -->|"HTTP dev"| Vite
```

1. **Prod и Test (`deploy/proxy/nginx.test.conf.example`, `caddy.test.conf.example`):**
   - Фронтенд и `/api/` работают на одном origin: браузер автоматически прикрепляет `pc_guest` ко всем `fetch('/api/v1/...')`.
   - `nginx.test.conf.example` уже передаёт `X-Real-IP` и `X-Forwarded-For` и не кеширует `/api/`. `Core Service` на всех ответах выставляет `Cache-Control: no-store` (`httpapi.go:103`).
2. **SSR-лоадеры (`frontend/src/common/http.ts`, `import.meta.env.SSR`):**
   - В MVP SSR запрашивает только публичные read-only ручки (`GET /api/v1/merchants*`, `GET /api/v1/promocodes*`), которые не читают и не выдают `pc_guest`.
   - Чтобы трафик SSR от контейнера `frontend` к `http://api:8080` не считался одним общим клиентом в IP rate-limiter'е:
     - В `Core Service` настраивается `PROMOCODE_TRUSTED_PROXIES` (в Docker Compose добавляется loopback + подсеть Docker/хоста или явный CIDR прокси).
     - В `frontend/src/common/http.ts` при SSR-запросе каталога следует пробрасывать `X-Forwarded-For` исходного HTTP-запроса (через серверный request context TanStack Start); до добавления этого проброса запросы от trusted proxy без клиентского `X-Forwarded-For` используют отдельный сервисный `read`-бюджет, чтобы SSR не заблокировал каталог.
3. **Локальный dev-proxy (`frontend/src/app/api-proxy.ts` — обязательная доработка в `BR-815`):**
   - Текущий `api-proxy.ts` режет `POST`, `cookie`, `set-cookie` и `Retry-After` / `RateLimit-*`.
   - Для локальной разработки (`pnpm dev`) в `api-proxy.ts` (и `api-proxy.test.ts`) вносится точечное расширение при сохранении прежней изоляции:
     - Разрешить `POST` **только** для явного списка публичных клиентских путей (`/api/v1/guest/session`, `/api/v1/promocodes/{id}/feedback`, `/api/v1/submissions`, `/api/v1/checks`). `PATCH`, `PUT`, `DELETE` и `/api/v1/admin/*` остаются заблокированными (`405`).
     - Из входящего `Cookie` извлекать и передавать в upstream **исключительно** cookie с именем `pc_guest` (валидируя базовые символы); `theme`, `Authorization` и прочие cookie по-прежнему отбрасываются.
     - Пробрасывать заголовок `content-type` (только для `POST`) и `x-forwarded-for`.
     - В `SAFE_RESPONSE_HEADERS` добавить `retry-after`, `ratelimit-limit`, `ratelimit-remaining`, `ratelimit-reset`, `ratelimit-policy`.
     - Из `upstream.headers.getSetCookie()` передавать клиенту **только** `Set-Cookie` с именем `pc_guest=...`.
4. **Статический демо-режим / MSW (`VITE_API_MOCKS=on`):**
   - Работает полностью в браузерном Service Worker без Go-бэкенда; эмуляция `429` сохраняется на уровне MSW-хендлеров (`LIMIT429` в `submission.mocks.ts`).

### 2.5. Соответствие ADR-05 и 152-ФЗ (исключение ПД)

- **Что НЕ хранится в `guest_sessions` и `Core DB`:** email, телефон, имя, ФИО, открытый или длительно хешированный IP-адрес, `User-Agent`, `Accept-Language`, браузерный fingerprint.
- **Логирование (`slog`):** `raw_token`, `token_hash`, заголовок `Cookie`, `Set-Cookie` и клиентский IP **запрещено** записывать в структурированные логи приложения. Допускается логирование только обобщённых событий (`route`, `error_type`, `sqlstate`, счётчики rate-limit по policy-типу без идентификаторов).
- **Сборка мусора (GC):** периодическая (например, 1 раз в час фоновой горутиной или задачей планировщика) пакетная очистка истёкших записей старше 30 дней после `expires_at` (`LIMIT 1000` за батч). Благодаря `ON DELETE SET NULL` на всех внешних ключах история отзывов, кодов и проверок сохраняется без «сиротских» блокировок.

---

## 3. Схема БД и привязки к сущностям (`000003_guest_sessions.sql`)

### 3.1. Изменения в `Core DB` для `BR-815`

Существующие миграции `000001_core_schema.sql` и `000002_admin_merchants.sql` не изменяются. В `BR-815` добавляется обратно совместимая (`expand`) Goose-миграция **`backend/migrations/000003_guest_sessions.sql`**:

1. **Новая таблица `guest_sessions`:**
   - `id uuid PRIMARY KEY DEFAULT gen_random_uuid()`
   - `token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32)`
   - `prev_token_hash bytea CHECK (prev_token_hash IS NULL OR octet_length(prev_token_hash) = 32)`
   - `prev_token_expires_at timestamptz`
   - `created_at timestamptz NOT NULL DEFAULT clock_timestamp()`
   - `last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp()`
   - `token_rotated_at timestamptz NOT NULL DEFAULT clock_timestamp()`
   - `expires_at timestamptz NOT NULL`
   - Ограничения диапазона дат `0001..9999` (RFC 3339-совместимость, как в `000001`/`000002`), `expires_at > created_at`, консистентность пары `(prev_token_hash IS NULL) = (prev_token_expires_at IS NULL)`, `prev_token_hash IS DISTINCT FROM token_hash`.
   - Индексы:
     - `guest_sessions_prev_token_hash_uidx` (`UNIQUE (prev_token_hash) WHERE prev_token_hash IS NOT NULL`);
     - `guest_sessions_expires_at_idx` (`(expires_at)` для быстрого GC).
2. **Привязка к отправкам кодов (`promo_codes`):**
   - В `000001_core_schema.sql` присланные коды со статусом `pending` хранятся в `promo_codes` (`submitted_merchant_name`, `publication_status`).
   - Добавляем `submitted_by_guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL` и частичный индекс `promo_codes_submitted_guest_idx ON promo_codes (submitted_by_guest_session_id, id) WHERE submitted_by_guest_session_id IS NOT NULL`.
   - Для кодов из партнёрских фидов или импорта значение остаётся `NULL`. Представление `public_promo_codes` не меняется и **не** экспонирует `submitted_by_guest_session_id`.
3. **Привязка к проверкам (`promo_checks`):**
   - Добавляем `guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL` и частичный индекс `promo_checks_guest_session_idx ON promo_checks (guest_session_id, created_at DESC) WHERE guest_session_id IS NOT NULL`.
   - Для `manual` и фоновых `scheduled`-проверок значение остаётся `NULL`; для пользовательских on-demand проверок (`POST /api/v1/checks` в Фазе 5) заполняется ID текущей гостевой сессии.

### 3.2. Точный SQL миграции `backend/migrations/000003_guest_sessions.sql`

```sql
-- +goose Up
CREATE TABLE guest_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE,
    prev_token_hash bytea,
    prev_token_expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    token_rotated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL,
    CONSTRAINT guest_sessions_token_hash_len CHECK (octet_length(token_hash) = 32),
    CONSTRAINT guest_sessions_prev_token_hash_len CHECK (
        prev_token_hash IS NULL OR octet_length(prev_token_hash) = 32
    ),
    CONSTRAINT guest_sessions_prev_token_pair CHECK (
        (prev_token_hash IS NULL) = (prev_token_expires_at IS NULL)
    ),
    CONSTRAINT guest_sessions_prev_token_distinct CHECK (
        prev_token_hash IS NULL OR prev_token_hash <> token_hash
    ),
    CONSTRAINT guest_sessions_created_at_valid_range CHECK (
        created_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND created_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_last_seen_at_valid_range CHECK (
        last_seen_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND last_seen_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_token_rotated_at_valid_range CHECK (
        token_rotated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND token_rotated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_expires_at_valid_range CHECK (
        expires_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND expires_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT guest_sessions_prev_expires_at_valid_range CHECK (
        prev_token_expires_at IS NULL OR (
            prev_token_expires_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
            AND prev_token_expires_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
        )
    ),
    CONSTRAINT guest_sessions_expires_after_created CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX guest_sessions_prev_token_hash_uidx
    ON guest_sessions (prev_token_hash)
    WHERE prev_token_hash IS NOT NULL;

CREATE INDEX guest_sessions_expires_at_idx ON guest_sessions (expires_at);

ALTER TABLE promo_codes
    ADD COLUMN submitted_by_guest_session_id uuid,
    ADD CONSTRAINT promo_codes_submitted_by_guest_session_id_fkey
        FOREIGN KEY (submitted_by_guest_session_id) REFERENCES guest_sessions (id) ON DELETE SET NULL;

CREATE INDEX promo_codes_submitted_guest_idx
    ON promo_codes (submitted_by_guest_session_id, id)
    WHERE submitted_by_guest_session_id IS NOT NULL;

ALTER TABLE promo_checks
    ADD COLUMN guest_session_id uuid,
    ADD CONSTRAINT promo_checks_guest_session_id_fkey
        FOREIGN KEY (guest_session_id) REFERENCES guest_sessions (id) ON DELETE SET NULL;

CREATE INDEX promo_checks_guest_session_idx
    ON promo_checks (guest_session_id, created_at DESC)
    WHERE guest_session_id IS NOT NULL;

-- +goose Down
DROP INDEX promo_checks_guest_session_idx;
ALTER TABLE promo_checks
    DROP CONSTRAINT promo_checks_guest_session_id_fkey,
    DROP COLUMN guest_session_id;

DROP INDEX promo_codes_submitted_guest_idx;
ALTER TABLE promo_codes
    DROP CONSTRAINT promo_codes_submitted_by_guest_session_id_fkey,
    DROP COLUMN submitted_by_guest_session_id;

DROP INDEX guest_sessions_expires_at_idx;
DROP INDEX guest_sessions_prev_token_hash_uidx;
DROP TABLE guest_sessions;
```

### 3.3. Целевая привязка для `promo_feedback`, `promo_submissions` и `check_requests` (Фазы 3 и 5)

Реализация самих бизнес-эндпоинтов отзывов, формы приёма кодов и фермы проверок идёт отдельными задачами Фаз 3 и 5 (`ROADMAP.md`), однако их схема привязки к `guest_sessions` фиксируется здесь, чтобы гарантировать единую модель дедупликации и квотирования:

1. **Отзывы (`promo_feedback` — дедупликация голосования и поддержка «Изменить»):**
   - `FailReason` строго согласован с `frontend/src/modules/offer/modules/feedback/api/feedback.dto.ts` (11 причин).
   - Частичный уникальный индекс `(promo_code_id, guest_session_id) WHERE guest_session_id IS NOT NULL` обеспечивает **ровно 1 актуальный отзыв одного гостя на 1 промокод**.
   - Повторная отправка от того же гостя (кнопка «Изменить» в `DESIGN_SPEC` §3.18) выполняет `INSERT ... ON CONFLICT (promo_code_id, guest_session_id) WHERE guest_session_id IS NOT NULL DO UPDATE`, перезаписывая `verdict`, `reason`, `comment`, `updated_at` без накрутки счётчиков `success_7d` / `fail_7d`.
   - При удалении просроченной сессии (`GC`) `ON DELETE SET NULL` обнуляет `guest_session_id`, сохраняя обезличенную статистику отзывов.

```sql
-- Целевая таблица для задачи реализации Feedback API (Фаза 3)
CREATE TABLE promo_feedback (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    promo_code_id uuid NOT NULL REFERENCES promo_codes (id) ON DELETE RESTRICT,
    guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL,
    verdict text NOT NULL CHECK (verdict IN ('worked', 'failed')),
    reason text CHECK (
        reason IS NULL OR reason IN (
            'expired', 'min_order', 'products', 'new_customers',
            'not_stackable', 'smaller_discount', 'offer_ended',
            'card_rejected', 'ineligible', 'region_unavailable', 'other'
        )
    ),
    comment text CHECK (comment IS NULL OR char_length(comment) <= 200),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT promo_feedback_verdict_reason CHECK (
        (verdict = 'worked' AND reason IS NULL AND comment IS NULL)
        OR (verdict = 'failed' AND reason IS NOT NULL AND (reason = 'other' OR comment IS NULL))
    )
);

CREATE UNIQUE INDEX promo_feedback_promo_guest_uidx
    ON promo_feedback (promo_code_id, guest_session_id)
    WHERE guest_session_id IS NOT NULL;

CREATE INDEX promo_feedback_recent_idx
    ON promo_feedback (promo_code_id, updated_at DESC);
```

2. **Отправка кодов (`promo_submissions` + `promo_codes.submitted_by_guest_session_id`):**
   - Форма `P-09` (`submission.dto.ts`) передаёт неструктурированные поля до модерации (`value` строкой `"−300 ₽ или −15%"`, `categories_note`, `source_kind`, `self_checked`). До момента структурирования модератором они сохраняются либо в отдельной таблице заявок `promo_submissions(id, guest_session_id REFERENCES guest_sessions(id) ON DELETE SET NULL, merchant_id, submitted_merchant_name, code, ..., promo_code_id, status, created_at)`, либо создаётся черновая запись в `promo_codes` (`publication_status = 'pending'`, `submitted_by_guest_session_id`).
   - В любом варианте индекс `(guest_session_id, created_at DESC)` позволяет проверять суточные квоты отправок на уровне БД, показывать пользователю статус его заявок (после входа в P1+) и рассчитывать долю принятых кодов (`S-03`).

3. **Запросы проверки и дедупликация/coalescing (`promo_checks` + `check_requests` в Фазе 5):**
   - В `000003` в `promo_checks` добавляется `guest_session_id`.
   - Когда в Фазе 5 включается `Verification Orchestrator` с дедупликацией одновременных проверок (два разных гостя запрашивают проверку одного и того же `promo_code_id` одновременно или в окне TTL-кеша), рекомендуется поверх `promo_checks` ввести лёгкую связующую таблицу `check_requests(id uuid PK, guest_session_id uuid REFERENCES guest_sessions(id) ON DELETE SET NULL, promo_code_id uuid NOT NULL, promo_check_id uuid NOT NULL REFERENCES promo_checks(id) ON DELETE RESTRICT, created_at timestamptz)`:
     - оба гостя получают свой случайный `check_request_id` для опроса `GET /api/v1/checks/{id}` и проверку владения по `guest_session_id`, а ферма выполняет ровно **одну** задачу `promo_checks`;
     - лимит «макс. 2 одновременно активные проверки на гостя» считается по количеству активных запросов этого гостя, не мешая другим пользователям, попавшим в тот же TTL-кеш.

---

## 4. Схема rate-limiting API и антиабьюза

### 4.1. Извлечение и нормализация клиентского IP (Trust Boundary)

1. **Доверенные прокси (`PROMOCODE_TRUSTED_PROXIES`):**
   - Конфигурируемый список CIDR (по умолчанию `127.0.0.1/32,::1/128`; в `compose.yaml` при необходимости дополняется внутренней Docker-подсетью для `frontend` SSR).
   - Если `r.RemoteAddr` **не** входит в `trustedProxies`, заголовки `X-Forwarded-For` и `X-Real-IP` полностью **игнорируются** (защита от подмены IP клиентом).
   - Если `r.RemoteAddr` входит в `trustedProxies`, из `X-Forwarded-For` берётся **самый правый IP, не принадлежащий `trustedProxies`** (rightmost non-trusted IP); при отсутствии `X-Forwarded-For` используется `X-Real-IP` (если валиден), иначе `r.RemoteAddr`.
2. **Нормализация адресов (защита от IPv6-ротации и обхода по подсети):**
   - **Контур IP:**
     - для IPv4 → точный адрес `/32`;
     - для IPv6 → маска **`/64`** (провайдеры выделяют клиенту `/64`-префикс; лимитирование по `/128` легко обходится перебором адресов внутри одного префикса).
   - **Контур подсети (Subnet):**
     - для IPv4 → маска **`/24`** (защита от бот-пулов в одной подсети, с широким порогом, не задевающим CGNAT);
     - для IPv6 → маска **`/48`**.
3. **Защита от утечки IP в памяти и логах (152-ФЗ):**
   - При старте `Core Service` генерируется эфемерный случайный 32-байтовый ключ `ephemeralHashKey` (живёт только в RAM процесса).
   - Ключи бакетов в памяти вычисляются как `HMAC-SHA256(ephemeralHashKey, scope || normalized_prefix_bytes)[:16]`. Сырые IP-адреса не записываются в PostgreSQL и не попадают в `slog`.

### 4.2. Матрица уровней и числовых лимитов

Все лимиты применяются по принципу **самого строгого сработавшего ограничения**: запрос пропускается только если прошли все применимые контуры (`IP` → `Subnet` → `GuestSession` → `Global`).

| Категория | Маршруты | Per `guest_session` | Per IP (`/32` v4, `/64` v6) | Per Subnet (`/24` v4, `/48` v6) | Глобальный лимит / Антиабьюз |
|---|---|---|---|---|---|
| **Технические пробы** | `GET /health`, `GET /ready` | — | **без лимита** | **без лимита** | Не блокировать healthcheck/smoke-проверки |
| **Read (каталог)** | `GET /api/v1/merchants*`, `GET /api/v1/promocodes*` (без `search`) | — | **120 req/min** (burst **30**) | **600 req/min** (burst **120**) | Внутренний SSR-трафик без клиентского `XFF` (см. §2.4) идёт по отдельному сервисному бюджету `1200 req/min` |
| **Read Search / Duplicate** | `GET /api/v1/promocodes?search=...`, `GET /api/v1/search*`, `GET /api/v1/offers/check-duplicate` | — | **40 req/min** (burst **15**) | **200 req/min** (burst **40**) | Защита БД от тяжёлого `strpos`/`ILIKE` перебора |
| **Выдача сессии** | `POST /api/v1/guest/session` и ленивое создание `guest_sessions` | — | **5 сессий / час** (burst **3**), **15 / сутки** | **30 сессий / час** | **500 новых сессий / мин** глобально (защита от раздувания таблицы) |
| **Отзывы (`Feedback`)** | `POST /api/v1/promocodes/{id}/feedback` | **10 / час** (burst **5**), **30 / сутки**; + **3 смены голоса / сутки на 1 `promo_code_id`** | **15 / час** (burst **5**); + **3 отзыва / сутки на 1 `promo_code_id`** | **60 / час**; + **15 отзывов / сутки на 1 `promo_code_id`** | В БД `UNIQUE (promo_code_id, guest_session_id)`; правило «3/сутки на пару (IP, promo_code_id)» останавливает цикл *Clear Cookies → Vote* |
| **Отправка кодов (`Submission`)** | `POST /api/v1/submissions` | **3 / час** (burst **2**), **10 / сутки** | **5 / час** (burst **2**), **15 / сутки** | **20 / час** | **200 новых заявок / час** глобально; жёсткий потолок очереди модерации `2 000` активных `pending`-записей |
| **Проверка кода (`Checks`, Фаза 5)** | `POST /api/v1/checks` | **5 / час** (burst **2**), **15 / сутки**, макс. **2 активные** (`queued`/`running`) | **8 / час** (burst **2**), **20 / сутки** | **30 / час** | **30 новых задач / мин** глобально в ферму, макс. **100** `queued+running` в очереди; **cache-hit** не тратит глобальную квоту фермы |
| **Опрос статуса проверки** | `GET /api/v1/checks/{id}` | **30 req/min** (burst **10**) | **60 req/min** (burst **15**) | **300 req/min** | Чтение только из `Core DB` (не касается фермы) |
| **Защита auth (Staff/Admin)** | Неудачные Bearer-попытки (`401`/`403`) на защищённых ручках | — | **20 ошибок / 5 мин** (burst **10**) | — | Успешные запросы `admin`/`editor` с валидным токеном не ограничиваются |

**Порядок проверок в HTTP-пайплайне (защита от дешёвого DoS до БД):**
1. Запросы `GET /health` и `GET /ready` проходят мимо rate-limiter.
2. По `server.FindPath(r.Method, r.URL)` определяется целевая операция OpenAPI (`route.Name()`).
3. Проверяются быстрые **in-memory** бакеты `IP` → `Subnet` → `Global` (без чтения тела запроса и без обращения к PostgreSQL).
4. Для write-операций проверяется формат cookie `pc_guest` в памяти; если формат валиден — выполняется поиск в `guest_sessions` и проверка `per guest_session` бакетов.
5. `ogen` разбирает параметры и тело (`≤ 64 KiB`, `application/json`) — при ошибке `400`/`413`/`415` новая `guest_session` **не создаётся**.
6. Выполняется доменная проверка (например, `<= 2` активных проверок у сессии или наличие `verification_enabled`) и запись в PostgreSQL (с ленивым созданием `guest_session` внутри той же транзакции при её отсутствии).

### 4.3. Контракт ответа `429 Too Many Requests`

Совместим с RFC 9110 (`Retry-After`), IETF RateLimit headers и OpenAPI `3.0.3` (`ogen v1.27.0`, единый ключ `error` как в `BR-814`):

**HTTP-заголовки ответа `429`:**
- `Content-Type: application/json`
- `Cache-Control: no-store`
- `Retry-After: <int>` — целое число секунд (`>= 1`) до возможности повторить запрос по самому жёсткому сработавшему бакету (`ceil(wait)`).
- `RateLimit-Limit: <int>` — лимит сработавшего окна (например, `3`).
- `RateLimit-Remaining: 0` — остаток квоты (`0` при отказе).
- `RateLimit-Reset: <int>` — целое число секунд (`>= 1`) до сброса/полного восстановления квоты.
- `RateLimit-Policy: <limit>;w=<window_seconds>` — например, `3;w=3600` (для 3 запросов в час). В заголовки **никогда** не выводятся IP, подсеть или `guest_session_id`.

*(Опционально на успешных `2xx` ответах мутаций `feedback`/`submissions`/`checks` можно также отдавать `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset` по основному пользовательскому бакету.)*

**OpenAPI 3.0.3 (`backend/api/openapi.yaml`):**

```yaml
components:
  responses:
    TooManyRequests:
      description: Превышен лимит частоты запросов.
      headers:
        Retry-After:
          required: true
          description: Через сколько секунд можно повторить запрос.
          schema:
            type: integer
            format: int64
            minimum: 1
        RateLimit-Limit:
          required: true
          schema:
            type: integer
            format: int64
            minimum: 1
        RateLimit-Remaining:
          required: true
          schema:
            type: integer
            format: int64
            minimum: 0
        RateLimit-Reset:
          required: true
          schema:
            type: integer
            format: int64
            minimum: 1
        RateLimit-Policy:
          schema:
            type: string
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/RateLimitError'

  schemas:
    RateLimitError:
      type: object
      additionalProperties: false
      required: [error, retry_after_seconds]
      properties:
        error:
          type: string
          description: Стабильное сообщение об ошибке («rate limit exceeded»).
        retry_after_seconds:
          type: integer
          format: int64
          minimum: 1
          description: Задержка в секундах до повторного запроса (дублирует заголовок Retry-After).
```

**Пример ответа:**

```http
HTTP/1.1 429 Too Many Requests
Content-Type: application/json
Cache-Control: no-store
Retry-After: 42
RateLimit-Limit: 3
RateLimit-Remaining: 0
RateLimit-Reset: 42
RateLimit-Policy: 3;w=3600

{
  "error": "rate limit exceeded",
  "retry_after_seconds": 42
}
```

### 4.4. Хранилище счётчиков для MVP (In-Memory / PostgreSQL vs Redis) и масштабирование

| Подход | Плюсы | Минусы и риски для MVP | Решение |
|---|---|---|---|
| **Только Redis** | Общее состояние между репликами из коробки | Лишний stateful-сервис в Compose/деплое/мониторинге, память на VPS (лимит 512 MiB на тестовом стенде), зависимость `go-redis` при 1 инстансе `api` | **Отложено до горизонтального масштабирования** |
| **Только PostgreSQL** | Переживает рестарты, не требует Redis | Запись в БД на каждый `GET` создаёт write-амплификацию и при флуде исчерпает пул `PROMOCODE_DB_MAX_CONNS=8` | **Только для доменных инвариантов** (не для HTTP-счётчиков) |
| **Гибрид: In-Memory GCRA + PostgreSQL** | 0 сетевых задержек, отсекает DDoS до БД, не хранит IP на диске, 0 новых сервисов в деплое; строгая дедупликация в PG | Счётчики минут/часов сбрасываются при рестарте контейнера; работает на 1 инстансе `api` (при >1 нужен Redis) | **Выбрано для MVP** |

**Детали реализации для MVP (`internal/ratelimit`):**
1. **Алгоритм GCRA (Generic Cell Rate Algorithm / виртуальный Token Bucket):** хранит одно `int64` (`tat` — theoretical arrival time в наносекундах) на ключ, поддерживая точный `burst` и плавное восстановление, а также точный расчёт `Retry-After` и `RateLimit-Reset`.
2. **Шардирование и защита от OOM при IP-флуде:**
   - 64 шарда (`sync.Mutex` на шард) для минимизации lock contention;
   - жёсткий потолок `PROMOCODE_RATELIMIT_MAX_KEYS` (по умолчанию `100 000` ключей, ~8–12 МБ RAM);
   - фоновый cleaner раз в 2 минуты удаляет просроченные бакеты; если лимит `maxKeys` достигнут до плановой очистки, принудительно очищаются протухшие записи, а при переполнении вытесняются самые старые (LRU/sampled eviction), чтобы атака случайными адресами не уронила процесс по OOM.
3. **Персистентный слой в PostgreSQL:**
   - дедупликация отзывов `UNIQUE (promo_code_id, guest_session_id)` в `promo_feedback`;
   - подсчёт активных `queued`/`running` проверок (`<= 2` на гостя, `<= 100` глобально) и потолок очереди модерации (`<= 2000` `pending`);
   - суточный резерв квот для `submissions` / `checks` на случай частых рестартов.
4. **Путь масштабирования (при росте до 2+ реплик `Core Service`):**
   - `httpapi` зависит исключительно от интерфейса `ratelimit.Limiter` (`Allow(ctx, bucketKey, policy) (Decision, error)`).
   - Переход на кластерный режим происходит заменой реализации за тем же интерфейсом (`PROMOCODE_RATELIMIT_STORE=redis` + `PROMOCODE_REDIS_URL` с атомарным Lua-скриптом GCRA в Redis) без изменения бизнес-логики, БД и OpenAPI.
   - При временной недоступности Redis в многорепликовой схеме: `read`-лимиты деградируют на локальный in-memory fallback (`limit / replicas`), а тяжёлые `checks`/`submissions` применяют строгий локальный fallback (защита фермы без падения всего сайта).

---

## 5. Контракт API, Go-пакеты и конфигурация для реализации в `BR-815`

### 5.1. Новые эндпоинты и обновления OpenAPI (`backend/api/openapi.yaml`)

> Сохраняется версия `openapi: 3.0.3` (требование `ogen v1.27.0`).

1. **Эндпоинт `POST /api/v1/guest/session` (`operationId: ensureGuestSession`):**
   - Безопасность: публичный (без Bearer-схемы в `security`; работает с опциональной cookie `pc_guest`).
   - Тело запроса: отсутствует.
   - Успешные ответы:
     - `200 OK` — активная гостевая сессия уже существовала (или продлена/ротирована), заголовок `Set-Cookie` выставляется при продлении/ротации;
     - `201 Created` — создана новая гостевая сессия, заголовок `Set-Cookie: pc_guest=...` выставляется обязательно.
   - Схема тела ответа `GuestSession`:
     ```yaml
     GuestSession:
       type: object
       additionalProperties: false
       required: [expires_at]
       properties:
         expires_at:
           type: string
           format: date-time
           x-ogen-time-format: '2006-01-02T15:04:05.999999999Z07:00'
           description: Время истечения гостевой сессии (UTC). Внутренний ID сессии не раскрывается.
     ```
   - Ошибки: `'429': $ref: '#/components/responses/TooManyRequests'`, `'500'`, `default`.
   - **Почему не используем `securitySchemes` для cookie в `ogen`:** на write-эндпоинтах (`feedback`, `submissions`, `checks`) отсутствие cookie не должно автоматически давать `401` от `ogen SecurityHandler` — при отсутствии cookie сервер лениво создаёт гостевую сессию. Поэтому проверка/создание гостевой cookie выполняется в `httpapi`-слое/доменных методах, а в `openapi.yaml` все публичные операции получают ответ `'429': $ref: '#/components/responses/TooManyRequests'`.

### 5.2. Карта Go-пакетов и файлов (`BR-815`)

```text
backend/
├── api/openapi.yaml                            # [EDIT] RateLimitError, TooManyRequests, GuestSession, POST /api/v1/guest/session, 429 на публичных путях
├── migrations/
│   └── 000003_guest_sessions.sql               # [NEW]  guest_sessions + FK на promo_codes и promo_checks (Up + Down)
├── sqlc.yaml                                   # [EDIT] добавить guest.sql
├── config.yaml                                 # [EDIT] дефолты guest_session и rate_limit (без секретов)
├── cmd/api/main.go                             # [EDIT] инициализация guest.Service, ratelimit.Limiter, фоновый GC истёкших сессий
├── internal/
│   ├── config/
│   │   ├── config.go                           # [EDIT] Guest (CookieSecure, SessionTTL, TouchInterval, RotateAfter, RotateGrace) и RateLimit (Enabled, TrustedProxies, MaxKeys)
│   │   └── config_test.go                      # [EDIT] тесты новых конфигов и валидации CIDR PROMOCODE_TRUSTED_PROXIES
│   ├── database/
│   │   ├── postgres.go                         # [EDIT] Ready() проверяет SELECT-привилегии guest_sessions и колонки promo_codes.submitted_by_guest_session_id, promo_checks.guest_session_id
│   │   └── migrations_test.go                  # [EDIT] версии [1, 2, 3], DownTo(2) (Ready=false), DownTo(0), Up (Ready=true), проверка 4 FK на promo_codes/promo_checks
│   ├── guest/
│   │   ├── session.go                          # [NEW]  генерация/валидация 43-символьного токена, SHA-256, Service (Resolve, Ensure, TouchOrRotate, CleanupExpired)
│   │   └── session_test.go                     # [NEW]  unit-тесты криптографии, строгого алфавита, скользящего продления и grace-ротации
│   ├── ratelimit/
│   │   ├── limiter.go                          # [NEW]  интерфейс Limiter, Policy, Decision, политики по категориям маршрутов
│   │   ├── memory.go                           # [NEW]  шардированный GCRA-лимитер, HMAC-анонимизация IP, защита от OOM (maxKeys), cleaner
│   │   ├── client_ip.go                        # [NEW]  извлечение ClientIP (rightmost non-trusted XFF), нормализация IPv4 /32·/24 и IPv6 /64·/48
│   │   └── *_test.go                           # [NEW]  unit-тесты GCRA, burst, Retry-After, IP-спуфинга, IPv6 /64, eviction при maxKeys
│   ├── storage/postgres/
│   │   ├── guest.sql                           # [NEW]  SQLC-запросы: CreateGuestSession, GetGuestSessionByTokenHash, TouchGuestSession, RotateGuestSessionToken, DeleteExpiredGuestSessions
│   │   ├── guest.go                            # [NEW]  реализация guest.Repository (включая tx-aware создание при записи feedback/submission/check)
│   │   └── guest_test.go                       # [NEW]  PG интеграционные тесты CRUD, grace-окна prev_token_hash, ON DELETE SET NULL, конкурентной ротации
│   └── httpapi/
│       ├── httpapi.go                          # [EDIT] middleware rate-limiting в catalogRoutes (после FindPath, до ogen), корректное определение ClientIP
│       ├── guest.go                            # [NEW]  чтение/установка pc_guest cookie, EnsureGuestSession, helper writeTooManyRequests
│       ├── guest_test.go                       # [NEW]  HTTP-тесты cookie-атрибутов, 429 + Retry-After/RateLimit-*, proxy headers, отсутствия утечек в логах
│       └── httpapi_test.go                     # [EDIT] обновление Dependencies и проверка, что /health и /ready не лимитируются
```

Также в `BR-815` обновляются:
- `frontend/src/app/api-proxy.ts` и `api-proxy.test.ts` (точечный проброс `POST` публичных ручек, `pc_guest` cookie, `Set-Cookie` для `pc_guest`, `Retry-After` / `RateLimit-*`);
- `frontend/src/pages/privacy.tsx` (1 абзац о технической cookie `pc_guest` без ПД);
- `compose.yaml`, `deploy/compose.yaml`, `deploy/.env.test.example` (проброс `PROMOCODE_GUEST_COOKIE_SECURE`, `PROMOCODE_TRUSTED_PROXIES`).

### 5.3. Параметры конфигурации (`config.yaml` и env)

| Переменная / ключ | По умолчанию | Назначение |
|---|---|---|
| `PROMOCODE_GUEST_COOKIE_SECURE` | `true` | Ставить ли атрибут `Secure` у `pc_guest`. В локальном HTTP dev выставляется `false`. |
| `PROMOCODE_GUEST_SESSION_TTL` | `2160h` (90д) | Полный срок жизни гостевой сессии и `Max-Age` cookie. |
| `PROMOCODE_GUEST_TOUCH_INTERVAL` | `1h` | Минимальный интервал обновления `last_seen_at` в БД (снижает write-нагрузку). |
| `PROMOCODE_GUEST_ROTATE_AFTER` | `720h` (30д) | Через сколько дней с момента выдачи/прошлой ротации перевыпускать `raw_token`. |
| `PROMOCODE_GUEST_ROTATE_GRACE` | `60s` | Время действия `prev_token_hash` для параллельных запросов при ротации. |
| `PROMOCODE_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128` | Доверенные CIDR прокси для чтения `X-Forwarded-For` / `X-Real-IP`. |
| `PROMOCODE_RATELIMIT_ENABLED` | `true` | Включение HTTP rate-limiter middleware. |
| `PROMOCODE_RATELIMIT_MAX_KEYS` | `100000` | Максимальное число ключей бакетов в памяти процесса. |

---

## 6. План тестирования и критерии готовности `BR-815`

Все проверки обязаны проходить с `go test -race -count=1 ./...` и `golangci-lint run --config=.golangci.yml ./...`:

1. **Unit-тесты (`internal/guest`, `internal/ratelimit`, `internal/config`):**
   - Генерация токена (ровно 43 символа base64url, 32 байта), отбрасывание невалидных токенов (`\r`/`\n`, неверная длина, padding `=`, не-base64url) без обращения к хранилищу.
   - `ClientIP`: защита от спуфинга `X-Forwarded-For` с недоверенного `RemoteAddr`; выбор rightmost non-trusted IP из цепочки доверенных прокси; маскирование IPv4 `/32`·`/24` и IPv6 `/64`·`/48`.
   - `MemoryLimiter`: burst и пополнение GCRA, корректный расчёт `Retry-After` (`>= 1`) и `RateLimit-Reset`, независимость разных бакетов, принудительная очистка/eviction при достижении `maxKeys`.
   - `guest.Service`: логика debounce `last_seen_at`, sliding renewal (при остатке `< 60d`), ротация токена (при возрасте `>= 30d`) и вход по `prev_token_hash` внутри 60-секундного grace-окна без повторной ротации.
2. **Тесты миграций и БД (`internal/database/migrations_test.go`, `internal/storage/postgres/guest_test.go`):**
   - Применение версий `[1, 2, 3]`, проверка `Ready()` (`true` на v3, `false` при `DownTo(2)` и `DownTo(0)`), проверка числа FK на `promo_codes` и `promo_checks` (`4` на v3, `2` на v2, `0` на v1/v0).
   - CHECK-ограничения `guest_sessions` (длина `token_hash = 32`, консистентность пары `prev_token_*`, `expires_at > created_at`, диапазон дат `0001..9999`).
   - Конкурентный тест ротации токена в параллельных транзакциях (оба параллельных запроса в grace-окне корректно определяют `guest_sessions.id`, токен обновляется ровно один раз).
   - Тест GC истёкших сессий: удаление старой `guest_sessions` выставляет `NULL` в `promo_codes.submitted_by_guest_session_id` и `promo_checks.guest_session_id`, не удаляя сами промокоды и проверки.
3. **HTTP-тесты и прокси (`internal/httpapi/guest_test.go`, `frontend/src/app/api-proxy.test.ts`):**
   - `GET /api/v1/merchants` и `GET /api/v1/promocodes` не выставляют `Set-Cookie: pc_guest`.
   - `POST /api/v1/guest/session`: первый вызов → `201` + `Set-Cookie` с `HttpOnly; SameSite=Lax; Path=/` (и `Secure` по конфигу); повторный вызов с валидной cookie → `200`; с протухшей/подделанной cookie → `201` с новой cookie.
   - Превышение лимита на любом публичном маршруте → `429 Too Many Requests`, валидный JSON `RateLimitError`, заголовки `Retry-After`, `RateLimit-Limit`, `RateLimit-Remaining: 0`, `RateLimit-Reset`, `RateLimit-Policy`, `Cache-Control: no-store`.
   - `GET /health` и `GET /ready` возвращают `200` даже при исчерпанном лимите чтения с того же IP.
   - Отсутствие `pc_guest` токена, `token_hash` и IP-адреса в логах `slog` и в HTTP-ответах.
   - `api-proxy.test.ts`: пропускает только разрешённые `POST`-пути и только cookie `pc_guest`, вырезает сторонние cookie и `Authorization`, пробрасывает `Retry-After` и `RateLimit-*`.

---

## 7. Вход по одноразовой ссылке на почту (P1+ / Post-MVP)

### 7.1. Критерии необходимости: когда вход становится нужен

Согласно `ADR-05` и `ARD.md` §8.1.3 («10 секунд до кода. Без регистрации»), обязательный логин в MVP вреден для конверсии и сразу подводит проект под требования 152-ФЗ. Базовые сценарии (поиск, каталог, копирование кодов, быстрые отзывы, отправка кода и разовая проверка) **остаются доступными гостям без входа и после запуска P1+**.

Вход по email внедряется только при одновременном выполнении **продуктового и юридическо-технического критериев**:

1. **Продуктовый критерий (какие функции невозможны без аккаунта):**
   - **Личная история между устройствами:** пользователь нашёл/проверил код на десктопе и хочет открыть его (или статус своих присланных кодов) на смартфоне в магазине/приложении.
   - **Подписки и уведомления (`ARD` §5.3 N-01, N-02, N-03; отложенные в ADR-08):** подписка на магазин/категорию, алерты по ключевым словам («Xiaomi», «VPS бесплатно») и напоминания за N дней до окончания trial/кредита — email здесь служит как идентификатором, так и адресом доставки уведомлений.
   - **Репутация автора (`ARD` §5.5 S-03) и повышенное доверие:** накопительный показатель доли сработавших присланных кодов и доверенный вес отзывов не должны сгорать при очистке cookies или смене устройства.
2. **Количественный и этапный триггер запуска:**
   - MVP-каталог подтвердил базовый спрос (целевые ориентиры по `ARD` §10: возвраты за 7 дней `≥ 25%`, доля сессий с отзывом `≥ 10%`), и команда берёт в работу эпик **Фазы 6** (`ROADMAP.md`).
   - Закрыты юридические и инфраструктурные пререквизиты 152-ФЗ (см. §7.2).

### 7.2. Правовые требования 152-ФЗ (Pre-Launch Gate для P1+)

Наличие `email` в сочетании с историей действий превращает сервис в **оператора персональных данных (ПД)** по 152-ФЗ. До включения в продакшне хотя бы одного эндпоинта сбора `email` обязательно выполнить:

1. **Уведомление Роскомнадзора (РКН):** подать уведомление об обработке ПД в реестр операторов РКН до начала сбора адресов, зафиксировав цели (аутентификация, хранение истории/подписок, сервисные/подписочные уведомления) и состав ПД (`email`, технические данные сессий).
2. **Локализация ПД в РФ (ч. 5 ст. 18 152-ФЗ):** первичная запись, систематизация, накопление и хранение `email` (включая таблицы `accounts`, `magic_link_tokens` и журналы отправки писем) должны находиться в **БД на территории РФ**. *Важно:* если до P1+ серверы стенда находятся за пределами РФ (как текущий `exit-1`), перед запуском аккаунтов базу с ПД необходимо перенести в российский ЦОД, а также выбрать SMTP-провайдера, не нарушающего требование первичной локализации.
3. **Раздельное согласие на обработку ПД (с учётом требований с 01.09.2025):**
   - Отдельный незаполненный по умолчанию чекбокс согласия на обработку ПД для входа и хранения истории (отдельно от общей «Политики конфиденциальности» и оферты).
   - Отдельный независимый чекбокс согласия на информационные/подписочные рассылки (алерты по магазинам/офферам, с маркировкой `erid`, если письмо содержит партнёрские ссылки).
4. **Право на отзыв согласия и удаление аккаунта:** кнопка «Удалить аккаунт и данные» в настройках профиля:
   - удаляет `email`, `account_sessions` и активные `magic_link_tokens`;
   - сохраняет обезличенные вклады в публичный каталог/статистику (опубликованные промокоды, агрегированные отзывы) через обнуление `account_id` (`ON DELETE SET NULL`), полностью разрывая связь с ПД субъекта.
5. **Меры безопасности и инцидент-регламент:** TLS везде, запрет вывода `email` и токенов в открытые логи, ограничение доступа команды к ПД, регламент уведомления РКН об утечке ПД (первичное уведомление за **24 часа**, итоги расследования за **72 часа**).
6. **Изоляция от админского контура:** таблица публичных аккаунтов (`accounts`) и их сессии (`account_sessions`) **не объединяются** с командой в таблице `users` (`editor`/`admin`).

### 7.3. Безопасная схема Magic-Link

```mermaid
sequenceDiagram
    actor U as Пользователь
    participant B as Браузер (pc_guest)
    participant API as Core Service
    participant DB as Core DB (РФ)
    participant Mail as SMTP (SPF/DKIM/DMARC)
    participant Prefetch as Почтовый сканер / Preview Bot

    U->>B: Вводит email + ставит согласие 152-ФЗ
    B->>API: POST /api/v1/auth/magic-link/request {email, consent: true}
    API->>API: Rate-limit (IP, email, guest_session) + anti-enumeration
    API->>DB: Сохранить sha256(token), email, requested_guest_session_id, TTL=15m
    API->>Mail: Письмо со ссылкой /auth/magic#token=<raw>
    API-->>B: 202 Accepted (одинаковый ответ для новых и существующих email)

    opt Почтовый антивирус / префетчер
        Prefetch->>B: GET /auth/magic (фрагмент #token не уходит на сервер)
        Note right of Prefetch: GET не мутирует БД — токен НЕ сгорает!
    end

    U->>B: Открывает ссылку из письма и жмёт «Войти»
    B->>API: POST /api/v1/auth/magic-link/consume {token}
    API->>DB: Атомарно погасить token_hash (consumed_at IS NULL AND expires_at > now)
    API->>DB: Upsert accounts + создать account_sessions + привязать guest_session (с дедупликацией голосов)
    API-->>B: 200 OK + Set-Cookie: pc_session=<new_session> (HttpOnly, SameSite=Lax, Secure)
```

**Ключевые защитные механизмы схемы:**

1. **Криптография и одноразовость:**
   - Токен: 32 случайных байта (`crypto/rand`) → 43 символа `base64.RawURLEncoding` (256 бит энтропии).
   - В `magic_link_tokens` хранится только `token_hash = sha256(raw_token)` и `TTL = 15 минут`.
   - Погашение строго атомарно в SQL: `UPDATE magic_link_tokens SET consumed_at = clock_timestamp() WHERE token_hash = $1 AND consumed_at IS NULL AND expires_at > clock_timestamp() RETURNING ...` — параллельный двойной клик не сможет активировать токен дважды.
   - При успешном входе (или при выпуске новой ссылки на тот же email) все более старые непогашенные токены этого email немедленно инвалидируются.
2. **Защита от Link-Prefetchers (почтовых сканеров Safe Links / Mail.ru / Telegram Preview):**
   - Ссылка в письме ведёт на фронтенд-маршрут **`/auth/magic#token=<raw_token>`** (токен передаётся в URL-фрагменте `#`, а не в query-строке, и страница на `GET` не делает мутирующих запросов к API).
   - Устанавливаются заголовки `Referrer-Policy: no-referrer` и `Cache-Control: no-store`.
   - Фактическое погашение токена выполняется **только** по явному клику пользователя кнопкой «Войти в аккаунт» через `POST /api/v1/auth/magic-link/consume` с телом `{"token": "..."}`. Почтовые сканеры, выполняющие `GET`/`HEAD`, не видят `#token` и не гасят ссылку.
3. **Защита от перебора, enum-атак и email-bombing:**
   - **Anti-enumeration:** `POST /magic-link/request` всегда отвечает одинаковым `202 Accepted` вне зависимости от наличия email в `accounts`.
   - **Rate-limiting:** на `/request` — max 5 / 10 мин и 15 / час на IP, max 5 / час на `guest_session`, max 1 / 60 сек и 5 / час на нормализованный `email` (превышение per-email квоты от чужих IP сбрасывается тихо с `202`, чтобы не раскрывать активность ящика и не допустить спам-бомбинга); на `/consume` — max 10 попыток / 10 мин на IP (256 бит делают угадывание токена невозможным).
   - Обязательный настроенный `SPF` + `DKIM` + `DMARC` домена-отправителя.
4. **Сессия аккаунта и безопасная привязка прежней `guest_session`:**
   - **Отдельная cookie `pc_session`:** после `consume` выдаётся **новая** сессия аккаунта (`account_sessions`, cookie `pc_session`, `HttpOnly; SameSite=Lax; Secure; Path=/`, TTL 30 дней со скользящим продлением). Гостевая cookie `pc_guest` **никогда** не используется для авторизации аккаунта напрямую (защита от Session Fixation и разделения доступа на общем устройстве).
   - **Привязка `guest_session` → `account_id`:**
     - В таблице `guest_sessions` (в миграции P1+) добавляется колонка `linked_account_id uuid NULL REFERENCES accounts(id) ON DELETE SET NULL` и `linked_at timestamptz NULL`.
     - Если текущая гостевая сессия браузера ещё не привязана (`linked_account_id IS NULL`), она привязывается к вошедшему `account_id`:
       - прошлые `promo_checks` и присланные `promo_codes`/`promo_submissions` переносятся в личную историю аккаунта (либо явно копируется `account_id` в истории на момент входа);
       - **дедупликация отзывов при объединении устройств:** если в аккаунте уже был отзыв по `promo_code_id = X` с другого устройства, а у присоединяемой `guest_session` тоже есть отзыв по `promo_code_id = X`, применяется правило **`latest updated_at wins`** (остаётся более свежий голос, второй помечается/удаляется в транзакции), чтобы пользователь с 3 устройствами не мог утроить свой голос в `Score`!
     - Если гостевая сессия уже была привязана к *другому* аккаунту (например, на общем семейном ПК вошли под другим email), перепривязка не выполняется (`AND linked_account_id IS NULL`), исключая утечку чужой истории.

---

## 8. Вопросы на согласование с продуктом (Викой)

Ниже — продуктовые развилки для утверждения до старта Post-MVP входа (Фаза 6); **для реализации гостевых сессий в MVP (`BR-815`) блокеры отсутствуют**:

1. **Первый драйвер входа по почте (приоритет Фазы 6):**
   - Какую первую функцию открывает вход по почте после MVP: (а) подписки на магазины и уведомления об окончании trial (`N-01..N-03`), (б) личную историю проверок и статус присланных кодов между устройствами, или (в) репутацию автора (`S-03`)?
   - *Рекомендация:* начать с **подписок + личной истории проверок/отправок** (дает возвращаемость и закрывает `N-01..N-03`), репутацию подключить вторым шагом.
2. **Сохранение безаккаунтного режима после запуска входа:**
   - Подтверждаем, что отзывы, отправка кодов и базовая проверка остаются доступными гостям без email, а вход остаётся добровольным (только для истории между устройствами, подписок и репутации)?
   - *Рекомендация:* **да**, сохранять гостевой режим навсегда (ADR-05, «10 секунд до кода»).
3. **Сервисные письма о статусе присланных кодов:**
   - Хотим ли отправлять пользователю письмо «Ваш присланный код проверен и опубликован» (требует отдельной формулировки в согласии), или статус будет виден только в личном кабинете на сайте?
   - *Рекомендация:* на первом этапе показывать статус только на сайте (без лишних писем и усложнения согласия).
4. **Кросс-девайсная привязка истории (`requested_guest_session_id`):**
   - Если пользователь запросил magic-link на ноутбуке, а открыл письмо и вошёл на телефоне: переносим автоматически и историю ноутбука тоже, или привязываем только сессию того браузера, где завершён вход (на втором устройстве история подтянется после такого же входа в 1 клик)?
   - *Рекомендация:* привязывать только гостевую сессию того браузера, где завершён `POST /consume` (минимальный риск на общих/чужих компьютерах).
5. **Публичность репутации автора (`S-03`):**
   - Нужен ли публичный псевдоним/бейдж «Проверенный автор: N рабочих кодов» на карточке оффера, или репутация используется только как скрытый вес при расчёте `Score`?
   - *Рекомендация:* на старте использовать как внутренний вес и обезличенный бейдж без публичных никнеймов (не требует модерации имён и снижает объём ПД).
6. **Инфраструктурный бюджет на 152-ФЗ перед Фазой 6:**
   - Запланирован ли перенос/выделение базы данных в российский ЦОД и оформление уведомления в РКН до релиза аккаунтов?
   - *Рекомендация:* зафиксировать как обязательное условие выхода из MVP в Фазу 6.
