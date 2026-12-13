# Техническая спецификация: BR-810 — Гостевой доступ, rate-limiting и вход

- **YouTrack:** [BR-810](https://goddev.myjetbrains.com/youtrack/issue/BR-810) («Спроектировать гостевой доступ и вход») · реализация MVP-части: [BR-815](https://goddev.myjetbrains.com/youtrack/issue/BR-815)
- **GitHub Issue:** [#24](https://github.com/lDizil/promocode-checker/issues/24)
- **Ветка:** `BR-810-guest-access-design`
- **Статус:** спроектировано (готово к прямой реализации гостевых сессий и rate-limiting в `BR-815`; контур входа по почте — для Post-MVP Фазы 6)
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
| **ARD** ADR-05, L-03, §8.1.3 | MVP без аккаунтов и персональных данных (152-ФЗ); «10 секунд до кода. Без регистрации» | Анонимная host-only cookie `pc_guest` (`HttpOnly; SameSite=Lax; Path=/; Secure`) с непрозрачным случайным 256-битным токеном; в БД `guest_sessions` хранится только `SHA-256` хеш токена без email, телефона, User-Agent и открытого IP. |
| **ARD** §11, **BR-810** | Защита от накрутки отзывов (`Feedback`), спама присланными кодами (`Submission`) и злоупотребления проверками (`promo_checks`) | Таблица `guest_sessions` с привязкой к `promo_feedback` (`UNIQUE (promo_code_id, guest_session_id)` с upsert для «Изменить»), `promo_codes.submitted_by_guest_session_id` / `promo_submissions`, `promo_checks.guest_session_id` + `check_requests`. |
| **BR-810**, **DESIGN_SPEC** §4.9 | Ограничение частоты запросов к API и корректная обработка `429` | Многоуровневый rate-limiting (`guest_session`, IP `/32`·`/64`, подсеть `/24`·`/48`, глобальные квоты) с атомарной проверкой `AllowAll` (без сжигания чужих квот на отказах); контракт `429 Too Many Requests` (`Retry-After`, `RateLimit-*`, `RateLimitError`); гибрид In-Memory GCRA + PostgreSQL с интерфейсом `ratelimit.Limiter` под Redis. |
| **ARCHITECTURE** §2.1, §3.1 | `Guard & Scoring Engine` в `Core Service`, изоляция `Checker Farm` | Rate-limiting и `CrossOriginProtection` работают в `Core Service` до чтения тяжёлого тела и до постановки заданий в `Checker Farm`; cache-hit не расходует глобальную квоту фермы. |
| **ARD** L-03, **ROADMAP** Фаза 6 | Вход по одноразовой ссылке на почту (P1+ / Post-MVP) | Продуктовый, количественный и правовой триггер запуска; чек-лист 152-ФЗ (РКН, локализация в РФ, аудит раздельного согласия, изоляция от админской `users`); защищённая схема `magic_link_tokens` (POST-подтверждение через `#token` против link-prefetchers, anti-enumeration, `logout`, безопасная привязка `guest_session`). |
| **BR-810** | Синхронизация с продуктом (Викой) по личным функциям Post-MVP | Зафиксированный перечень открытых продуктовых развилок (§8) с рекомендованным вариантом по умолчанию. |

### 1.3. Проверка противоречий с существующей архитектурой и кодом

Критических противоречий с `docs/ARD.md`, `docs/backend/ARCHITECTURE.md` и `docs/backend/DATABASE.md`, требующих остановки (`To be discussed`), не обнаружено. Зафиксированы **5 точек интеграции с живым кодом**, которые обязательно учитываются при реализации `BR-815`:

1. **`frontend/src/app/api-proxy.ts` (локальный SSR/Vite proxy):**
   - Сейчас `api-proxy.ts` пропускает только `GET` и `HEAD` (`405` для остальных методов), не передаёт `body` и вырезает `cookie`, `set-cookie`, `retry-after`, `ratelimit-*` (закреплено в `api-proxy.test.ts`).
   - В `BR-815` прокси расширяется строго по whitelist: добавляется `POST /api/v1/guest/session` (а в Фазах 3/5 — остальные публичные `POST`), проверка same-origin, проброс только cookie `pc_guest` и `Set-Cookie` для `pc_guest`, а также `Retry-After` / `RateLimit-*`. `x-forwarded-for` и `Authorization` **не пробрасываются** (защита от IP-спуфинга).
2. **Единый префикс публичных путей (`/api/v1/*`):**
   - В ранних MSW-моках (`BR-786`: `feedback.mutations.ts`, `submission.mutations.ts`, `submission.queries.ts`) использовались неверсионированные пути `/api/offers/:id/feedback`, `/api/offers/check-duplicate`, `/api/submissions`.
   - После `BR-782`, `BR-787`, `BR-814` и `BR-819` реальный `Core Service` и `backend/api/openapi.yaml` работают под версионированным префиксом `/api/v1/*` с основными ресурсами `/api/v1/merchants*`, `/api/v1/offers*` (все 8 типов офферов по ADR-07), `/api/v1/search*` и обратно совместимым `/api/v1/promocodes*`. Все новые ручки фиксируются под `/api/v1/`: `POST /api/v1/guest/session` (`BR-815`), а в Фазах 3/5 — `POST /api/v1/offers/{id}/feedback`, `GET /api/v1/offers/check-duplicate`, `POST /api/v1/submissions`, `POST /api/v1/checks`, `GET /api/v1/checks/{id}`.
3. **Разделение контуров аутентификации (`users` vs `guest_sessions` vs будущая `accounts`):**
   - Таблица `users` (`000001_core_schema.sql`) предназначена исключительно для команды (`editor`, `admin`) и Bearer-аутентификации (`StaffBearer`/`AdminBearer`, `BR-814`).
   - Гостевые сессии (`guest_sessions`) и будущие пользовательские аккаунты P1+ (`accounts`) полностью изолированы от `users`, чтобы ни одна ошибка в публичном контуре не могла выдать права `editor`/`admin`.
4. **Локализация БД при будущем переходе к P1+ (152-ФЗ):**
   - Текущий `test`-стенд (`BR-812`) развёрнут без ПД на внешнем VPS (`exit-1`). При вводе email-аккаунтов (Фаза 6) БД с ПД должна находиться на территории РФ (ч. 5 ст. 18 152-ФЗ) — это обязательный pre-launch gate.
5. **Политика конфиденциальности (`frontend/src/pages/privacy.tsx`):**
   - Сейчас `privacy.tsx` сообщает, что используется только cookie `theme`. В `BR-815` страница дополняется описанием технической cookie `pc_guest` (без ПД и рекламного трекинга).

---

## 2. Модель гостевых сессий (MVP без ПД, ADR-05 / 152-ФЗ)

### 2.1. Формат, атрибуты cookie `pc_guest` и защита от CSRF

| Параметр | Значение | Обоснование |
|---|---|---|
| **Имя cookie** | `pc_guest` | Единое имя для HTTPS (`prod`/`test`) и локального HTTP (`vite dev`), без ветвления имени в `api-proxy.ts`. Префикс `__Host-` не используется из-за локальной работы без TLS, но эквивалентная изоляция достигается отсутствием `Domain` и `Path=/`. |
| **Значение (токен)** | `base64.RawURLEncoding` от **32 криптографически случайных байт** (`crypto/rand.Read`) | Ровно **43 символа** строго из алфавита `^[A-Za-z0-9_-]{43}$` (256 бит энтропии). Непрозрачный (opaque) токен без UUID, timestamp и подписи. |
| **Хранение на сервере** | `SHA-256([]byte(rawToken))` (32 байта, `bytea`) | Односторонний хеш в PostgreSQL; утечка дампа БД не позволяет выдать себя за активного гостя. |
| **`HttpOnly`** | `true` (всегда) | Запрещает чтение токена из JS (`document.cookie`) при XSS. |
| **`SameSite`** | `Lax` (всегда) | Базовая защита от CSRF при сохранении cookie на верхнеуровневых переходах с внешних ссылок (поисковики, Telegram, будущий magic-link). |
| **`Secure`** | `true` по умолчанию (`PROMOCODE_GUEST_COOKIE_SECURE=true`) | В `prod` и `test` за Nginx/Caddy передаётся строго по HTTPS. В локальной HTTP-разработке (`compose.yaml`, `vite dev`) явно задаётся `false`. |
| **`Path`** | `/` | Доступна для `/api/v1/*` и SSR-страниц. |
| **`Domain`** | Не задаётся (host-only) | Не передаётся на соседние и посторонние поддомены. |
| **`Max-Age`** | `int(cfg.Guest.SessionTTL / time.Second)` (по умолчанию `7776000` = 90 дней) | Всегда вычисляется из `PROMOCODE_GUEST_SESSION_TTL`, без расхождения с БД. |

**Защита от CSRF и sibling-поддоменов (`http.NewCrossOriginProtection`):**
- Одного `SameSite=Lax` недостаточно: соседние поддомены того же eTLD+1 (например `*.graypier.xyz` на тестовом стенде) считаются same-site, а `POST /api/v1/guest/session` без JSON-тела допускает cross-site `<form method="POST">` / `fetch(..., {mode: 'no-cors'})`, способный выжигать IP-квоту пользователя.
- В Go 1.26 (`backend/go.mod`) на уровне `catalogRoutes` подключается стандартный `http.NewCrossOriginProtection()` для всех state-changing публичных маршрутов (`POST` в `BR-815` и Фазах 3/5/6). Запросы без браузерных `Origin`/`Sec-Fetch-Site` (curl, smoke-скрипты, Go-тесты) пропускаются, а любые cross-origin браузерные `POST` (включая sibling-поддомены) отклоняются с `403 {"error":"cross-origin request rejected"}` и `Cache-Control: no-store`.

**Быстрая валидация входящей cookie до БД:**
- HTTP-слой читает все экземпляры cookie через `r.CookiesNamed("pc_guest")`:
  - `0` значений → состояние `CookieAbsent`;
  - `> 1` значения → состояние `CookieDuplicate` (мгновенный отказ от поиска в БД, защита от cookie-tossing);
  - `1` значение → проверка `len(v) == 43`, строгого алфавита `[A-Za-z0-9_-]` и `base64.RawURLEncoding.Strict().DecodeString(v)` → ровно 32 байта; при нарушении → состояние `CookieMalformed` (без запроса в PostgreSQL), иначе → `CookieValid(rawToken)`.

### 2.2. Жизненный цикл, TTL, продление и ротация

1. **Когда сессия НЕ создаётся:**
   - На `GET /health`, `GET /ready`, статике и на публичных read-only маршрутах каталога и поиска (`GET /api/v1/merchants*`, `GET /api/v1/offers*`, `GET /api/v1/promocodes*`, `GET /api/v1/search*`, включая будущий `GET /api/v1/offers/check-duplicate`).
   - Причина: публичный каталог читается SSR-рендером, краулерами и prefetch-запросами; отсутствие выдачи cookie на чтении предотвращает раздувание `guest_sessions` и сохраняет минимальность cookie (152-ФЗ).
2. **Когда сессия создаётся:**
   - **Явно (bootstrap, реализуется в `BR-815`):** `POST /api/v1/guest/session` — идемпотентный эндпоинт без тела запроса. При валидной активной cookie возвращает `200 OK` (при необходимости продлевает/ротирует cookie); при отсутствии, битой или истёкшей cookie проверяет квоту `guest_session_create`, создаёт новую запись в `guest_sessions` и возвращает `201 Created` с `Set-Cookie: pc_guest=...`.
   - **Лениво (auto-issue, Фазы 3/5):** при первом успешном write-запросе (`POST /api/v1/offers/{id}/feedback`, `POST /api/v1/submissions`, `POST /api/v1/checks`) без валидной cookie новая запись `guest_sessions` создаётся **в той же транзакции БД** (`withTx`), что и полезная запись, **после** прохождения rate-limiting, проверки `guest_session_create` и валидации payload. Ошибочные запросы (`400`/`403`/`404`/`409`/`413`/`415`/`429`) не создают сиротских записей в `guest_sessions`.
3. **Упорядоченные пороги жизни сессии (`0 < TouchInterval <= RenewAfter < RotateAfter < SessionTTL`):**
   - `SessionTTL = 2160h` (**90 дней**): полный срок жизни сессии.
   - `TouchInterval = 1h` (**1 час**): debounce обновления `last_seen_at`, чтобы частые запросы (например, поллинг `GET /api/v1/checks/{id}`) не создавали лишней write-нагрузки на PostgreSQL.
   - `RenewAfter = 360h` (**15 дней**): скользящее продление без смены токена — если совпало по текущему `token_hash` (НЕ `prev_token_hash`), `now - token_rotated_at < RotateAfter` (30 дней) и до `expires_at` осталось `<= SessionTTL - RenewAfter` (`<= 75 дней`), сервер обновляет `last_seen_at = now`, `expires_at = now + SessionTTL` и перевыставляет `Set-Cookie` с текущим токеном и новым `Max-Age`.
   - `RotateAfter = 720h` (**30 дней**): криптографическая ротация токена без разрыва `guest_sessions.id` — если совпало по текущему `token_hash` и `now - token_rotated_at >= RotateAfter`, сервер генерирует новый 32-байтовый `new_raw_token` и выполняет условный `UPDATE`:
     - `prev_token_hash = token_hash`
     - `prev_token_expires_at = now + RotateGrace` (**60 секунд**)
     - `token_hash = sha256(new_raw_token)`
     - `token_rotated_at = now`
     - `last_seen_at = now`
     - `expires_at = now + SessionTTL`
     - `WHERE id = $1 AND token_hash = $current_hash AND expires_at > $now`
     и отправляет `Set-Cookie: pc_guest=<new_raw_token>; ...`.
   - **Обработка конкурентной ротации (гонка параллельных запросов):** если браузер одновременно отправил два запроса `R1` и `R2` со старым токеном `H0`, оба прочитают `token_hash = H0`; победитель `R1` обновит строку и получит новый `Set-Cookie`, а проигравший `R2` получит `guest.ErrSessionNotFound` (маппится из `pgx.ErrNoRows` в `storage/postgres/guest.go`) от условного `UPDATE`. В этой ветке `guest.Service` выполняет повторный поиск `GetGuestSessionByTokenHash(ctx, H0, now)`: находит ту же запись `guest_sessions.id` через `prev_token_hash` (`matched_prev = true`, в пределах 60-секундного `RotateGrace`) и продолжает запрос **без ошибки `500`, без повторной ротации и без перезаписи `Set-Cookie`**.
   - **Очистка истёкшего `prev_token_hash`:** при любом последующем запросе, совпавшем по новому `token_hash` (`!matched_prev`), если `prev_token_expires_at != nil && !prev_token_expires_at.After(now)`, выполняется обновление (независимо от `TouchInterval`), которое сбрасывает `prev_token_hash = NULL, prev_token_expires_at = NULL` и обновляет `last_seen_at = now`.
   - **Инвариант:** при скользящем продлении и при ротации `guest_sessions.id` никогда не меняется; все связанные отзывы, присланные коды и проверки сохраняются.

### 2.3. Матрица поведения в граничных сценариях

| Сценарий | Read каталога и поиска (`GET /merchants*`, `/offers*`, `/promocodes*`, `/search*`) | Write (`POST /guest/session`, `POST feedback / submissions / checks`) | Приватное чтение (`GET /api/v1/checks/{id}`, Фаза 5) |
|---|---|---|---|
| **Первый запрос (`CookieAbsent`)** | `200`, cookie не требуется и не выдаётся | Проверка endpoint IP/Subnet лимитов + `guest_session_create`; создание `guest_sessions`, `Set-Cookie: pc_guest=...` | `404 Not Found` (новая сессия не создаётся) |
| **Валидная активная cookie** | `200`, таблица `guest_sessions` не опрашивается | Используется `guest_session_id`; при выполнении порогов срабатывает `touch` / `renew` / `rotate` | Проверка принадлежности `guest_session_id`; чужой или несуществующий ID → `404` |
| **Битая / дублирующаяся / истёкшая cookie** | Игнорируется, каталог работает | Трактуется как отсутствие сессии: при прохождении `guest_session_create` создаётся новая сессия и перезаписывается `Set-Cookie` | `404 Not Found` + очистка битой cookie (`Set-Cookie: pc_guest=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax[; Secure]`) |
| **Пользователь очистил cookies** | Каталог работает без изменений | Создаётся новая `guest_session`; накрутка ограничивается IP/Subnet лимитами (§4.2). Исторические агрегаты `promo_feedback` сохраняются в БД | `404 Not Found` (повторная проверка попадает в TTL-кеш без лишней нагрузки на ферму) |

### 2.4. Совместимость с Nginx/Caddy, Docker Compose, SSR и `api-proxy.ts`

```mermaid
flowchart LR
    B["Браузер\n(Cookie: pc_guest=...)"]
    subgraph Prod["Prod / Test (один origin HTTPS)"]
        RP["Nginx / Caddy\n(X-Forwarded-For, Host)"]
        RP -->|"/api/*"| GoAPI["Go Core Service\n(Docker net, trusted proxy)"]
        RP -->|"/* (HTML/SSR)"| SSR["TanStack Start SSR"]
        SSR -->|"SSR GET /api/v1/*\n(проброс клиентского XFF)"| GoAPI
    end
    subgraph Local["Local Dev (pnpm dev)"]
        Vite["TanStack Start / Vite\n(:3000)"]
        Proxy["api-proxy.ts\n(same-origin POST + pc_guest)"]
        Vite --> Proxy -->|"http://127.0.0.1:8080"| GoLocal["Go API (:8080)"]
    end
    B -->|"HTTPS"| RP
    B -->|"HTTP dev"| Vite
```

1. **Prod и Test (`deploy/compose.yaml`, `deploy/proxy/nginx.test.conf.example`, `caddy.test.conf.example`):**
   - Фронтенд и `/api/` работают на одном HTTPS-origin: браузер автоматически прикрепляет `pc_guest` ко всем `fetch('/api/v1/...')`.
   - **Обязательное правило для Docker-деплоя:** в `deploy/compose.yaml` (и локальном `compose.yaml`) трафик от хостового Nginx/Caddy (через `127.0.0.1:18080:8080`) и от контейнера `frontend` приходит в контейнер `api` с IP-адреса шлюза Docker bridge-сети, а не с `127.0.0.1`. Чтобы поддерживать многостендовый деплой на одном VPS (`deploy/README.md`), в `deploy/compose.yaml` задаётся параметризованная подсеть из `.env` (`DOCKER_SUBNET=${DOCKER_SUBNET:-172.28.0.0/24}`, например `172.28.0.0/24` для `test` и `172.29.0.0/24` для `prod`) и этот CIDR **обязательно** передаётся в `PROMOCODE_TRUSTED_PROXIES` (`${PROMOCODE_TRUSTED_PROXIES-127.0.0.1/32,::1/128,${DOCKER_SUBNET:-172.28.0.0/24}}`, без двоеточия в `-`, чтобы явное пустое значение в `.env` не перезаписывалось). *(При обновлении уже существующего `test`-стенда с динамической `default`-сетью потребуется разовое пересоздание Docker-сети `docker compose down && docker compose up -d`.)*
   - `nginx.test.conf.example` уже передаёт `X-Real-IP` и `X-Forwarded-For` и не кеширует `/api/`. `Core Service` на всех ответах ставит `Cache-Control: no-store`.
2. **SSR-лоадеры (`frontend/src/common/http.ts` + `frontend/src/app/server.ts`):**
   - В MVP SSR обращается только к read-only каталогу и поиску (`GET /api/v1/merchants*`, `GET /api/v1/offers*`, `GET /api/v1/promocodes*`, `GET /api/v1/search*`), которые не читают и не выдают `pc_guest`.
   - Так как `frontend/src/common/http.ts` является изоморфным модулем (импортируется клиентскими маршрутами, Storybook через `frontend/.storybook/preview.tsx:12`, статическим демо `VITE_STATIC_DEMO=on` и Node unit-тестами `offer.v1.test.ts`), он **не должен импортировать `@tanstack/react-start/server`** (ни статически, ни через `import(...)` — в dev-режиме Vite `vite:import-analysis` и TanStack Start Import Protection перехватывают серверный спецификатор в клиентском/Storybook графе).
   - Вместо этого в `frontend/src/common/http.ts` добавляется реестр без серверных зависимостей `registerSsrRequestHeaderReader(reader: (name: string) => string | undefined): void` (по умолчанию `undefined`). В `apiGet` при `import.meta.env.SSR` ридер вызывается внутри `try/catch` для `'x-forwarded-for'`, и заголовок пробрасывается **только если значение непустое** (пустая строка от `getRequestHeader` вызвала бы fail-closed в `ExtractClientIP`).
   - Регистрация выполняется один раз в строго серверной точке входа `frontend/src/app/server.ts` (где серверные импорты штатны):
     ```ts
     import { getRequestHeader } from '@tanstack/react-start/server'
     import { registerSsrRequestHeaderReader } from '@/common/http.ts'

     if (import.meta.env.VITE_STATIC_DEMO !== 'on') {
       registerSsrRequestHeaderReader((name) => getRequestHeader(name))
     }
     ```
   - Благодаря этому SSR-запросы учитываются в IP-бакете конечного пользователя, а клиентский бандл, Storybook и Node unit-тесты полностью изолированы от серверных модулей. Внутренний Docker healthcheck (`1` запрос раз в 5 с = `12 req/min`) свободно укладывается в базовый `read`-лимит (`120 req/min`).
3. **Локальный dev-proxy (`frontend/src/app/api-proxy.ts` — точный контракт для `BR-815`):**
   - **Методы и whitelist путей в `BR-815`:**
     - для точного пути `/api/v1/guest/session` допускается **только `POST`**; любые другие методы (`GET`, `HEAD`, `PUT`, `PATCH`, `DELETE`) отклоняются с `405` и `Allow: POST` без обращения к upstream (в Фазах 3/5 аналогично добавляются `POST` для `^/api/v1/offers/[0-9a-fA-F-]{36}/feedback$`, `/api/v1/submissions`, `/api/v1/checks`);
     - для остальных путей `/api/v1/*` (кроме path traversal) допускаются только `GET` и `HEAD`; `POST`, `PUT`, `PATCH`, `DELETE` (включая `POST /api/v1/admin/*`) отклоняются с `405` и `Allow: GET, HEAD`.
   - **Same-origin защита на `POST` в `api-proxy.ts`:** проверять `Sec-Fetch-Site` (если задан, допускать только `same-origin` или `none`) и `Origin` (если задан, обязан строго совпадать с `url.origin`); при несовпадении возвращать `403 {"error":"cross-origin request rejected"}` без обращения к upstream. Заголовки `origin`, `sec-fetch-site`, `authorization` и **`x-forwarded-for` НЕ пробрасываются** в upstream (исключает IP-спуфинг в dev и production SSR-образе!).
   - **Тело `POST`:** читать тело в `Uint8Array` с жёстким лимитом `64 KiB` (`65536` байт; при превышении возвращать `413 {"error":"request body exceeds 64 KiB"}` без обращения к upstream), передавать буфер `body` в `fetch()` (не поток `ReadableStream`, чтобы не зависеть от Node/Undici `duplex: 'half'`), и пробрасывать `content-type` только при непустом теле.
   - **Cookie `pc_guest` (запрос → upstream):** разбирать входящий `Cookie` на пары `name=value`; отбирать **все** пары с точным именем `pc_guest` (не теряя дубликаты и не обрезая невалидное значение, фильтруя только управляющие символы `\r`/`\n` — чтобы Go-валидатор корректно детектировал дубль/битую cookie и мог выполнить сброс `Max-Age=0`). Все остальные cookie (`theme` и т.п.) отбрасываются.
   - **Ответ upstream → браузер:**
     - В `SAFE_RESPONSE_HEADERS` добавить `allow`, `retry-after`, `ratelimit-limit`, `ratelimit-remaining`, `ratelimit-reset`, `ratelimit-policy`.
     - Из `upstream.headers.getSetCookie()` отбирать только заголовки, начинающиеся строго с `pc_guest=` (точный префикс с `=`, чтобы не пропустить `pc_guest_other=`), и добавлять через `responseHeaders.append('set-cookie', header)`.
4. **Статический демо-режим / MSW (`VITE_API_MOCKS=on`):**
   - Работает в браузерном Service Worker без Go-бэкенда; эмуляция `429` сохраняется в MSW (`LIMIT429` в `submission.mocks.ts`).

### 2.5. Соответствие ADR-05 и 152-ФЗ (исключение ПД)

- **Что НЕ хранится в `guest_sessions` и `Core DB`:** email, телефон, ФИО, открытый или постоянно хешированный IP, `User-Agent`, `Accept-Language`, браузерный fingerprint.
- **Логирование (`slog`):** `raw_token`, `token_hash`, `Cookie`, `Set-Cookie` и клиентский IP запрещено записывать в логи. Логируются только безопасные метаданные (`route`, `error_type`, `sqlstate`, имя сработавшей policy без ключей/IP).
- **Фоновая сборка мусора (GC):** раз в `1h` (`guestGCInterval`) фоновый воркер удаляет батчами по `1000` (`guestGCBatchSize`) записи с `expires_at < now - 30d` (`guestGCRetention`), используя `FOR UPDATE SKIP LOCKED` (§5.3). Благодаря `ON DELETE SET NULL` история отзывов, присланных кодов и проверок сохраняется.

---

## 3. Схема БД и привязки к сущностям (`000004_guest_sessions.sql`)

### 3.1. Изменения в `Core DB` для `BR-815`

Существующие миграции `000001_core_schema.sql`, `000002_admin_merchants.sql` и `000003_offers_and_search.sql` не редактируются. В `BR-815` добавляется обратно совместимая (`expand`) Goose-миграция **`backend/migrations/000004_guest_sessions.sql`**:

1. **Таблица `guest_sessions`:** хранит `id`, `token_hash` (32 байта SHA-256), `prev_token_hash` / `prev_token_expires_at` (grace-окно ротации), `created_at`, `last_seen_at`, `token_rotated_at`, `expires_at`, с RFC 3339 CHECK-ограничениями дат (`0001..9999`), уникальным индексом на `token_hash`, частичным уникальным индексом `guest_sessions_prev_token_hash_uidx` и индексом `guest_sessions_expires_at_idx`.
2. **Привязка к присланным кодам (`promo_codes`):** nullable колонка `submitted_by_guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL` и частичный индекс `promo_codes_submitted_guest_idx`. Представления `public_promo_codes` и `public_offers` не меняются и не раскрывают эту колонку.
3. **Привязка к проверкам (`promo_checks`):** nullable колонка `guest_session_id uuid REFERENCES guest_sessions (id) ON DELETE SET NULL` и частичный индекс `promo_checks_guest_session_idx (guest_session_id, created_at DESC)`. Для `manual` и фоновых проверок значение `NULL`; для пользовательских on-demand проверок (Фаза 5) заполняется ID гостевой сессии.

### 3.2. Точный SQL миграции `backend/migrations/000004_guest_sessions.sql`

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

### 3.3. Целевые привязки для `promo_feedback`, `promo_submissions` и `check_requests` (Фазы 3 и 5)

Реализация бизнес-эндпоинтов отзывов, приёма присланных кодов и фермы проверок идёт отдельными задачами Фаз 3 и 5 (`ROADMAP.md`), но контракт привязки к `guest_sessions` фиксируется здесь:

1. **Отзывы (`promo_feedback` — дедупликация отзывов и поддержка «Изменить»):**
   - Список `reason` строго совпадает с `failReasonDto` фронтенда (11 причин).
   - Частичный уникальный индекс `(promo_code_id, guest_session_id) WHERE guest_session_id IS NOT NULL` гарантирует **ровно 1 актуальный отзыв одного гостя на 1 промокод**.
   - Повторный отзыв от того же гостя (кнопка «Изменить» в `DESIGN_SPEC` §3.18) выполняет `INSERT ... ON CONFLICT (promo_code_id, guest_session_id) WHERE guest_session_id IS NOT NULL DO UPDATE`, перезаписывая `verdict`, `reason`, `comment`, `updated_at` без накрутки `success_7d` / `fail_7d`.
   - При удалении истёкшей сессии GC обнуляет `guest_session_id` (`ON DELETE SET NULL`), сохраняя статистику отзывов.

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
    CONSTRAINT promo_feedback_created_at_valid_range CHECK (
        created_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND created_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT promo_feedback_updated_at_valid_range CHECK (
        updated_at >= TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND updated_at < TIMESTAMPTZ '10000-01-01 00:00:00+00'
    ),
    CONSTRAINT promo_feedback_updated_after_created CHECK (updated_at >= created_at),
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

2. **Присланные коды (`promo_submissions` + `promo_codes.submitted_by_guest_session_id`):**
   - В `000001_core_schema.sql` у таблицы `promo_codes` нет колонки `created_at` (только `terms_updated_at`), а форма `P-09` (`submission.dto.ts`) передаёт неструктурированные поля до модерации (`value` строкой, `categories_note`, `source_kind`, `self_checked`).
   - Предпочтительный вариант для задачи Фазы 3 (`POST /api/v1/submissions`): завести таблицу `promo_submissions(id, guest_session_id REFERENCES guest_sessions(id) ON DELETE SET NULL, merchant_id, submitted_merchant_name, code, ..., promo_code_id REFERENCES promo_codes(id) ON DELETE SET NULL, status, created_at)` с индексом `(guest_session_id, created_at DESC)` — именно по нему проверяются суточные квоты присланных кодов в PostgreSQL, статус модерации и будущая репутация автора (`S-03`). При публикации модератором в `promo_codes` дополнительно заполняется `promo_codes.submitted_by_guest_session_id` (добавлена уже в `000004`). *(Если команда решит обходиться без `promo_submissions`, в миграции Фазы 3 к `promo_codes` потребуется добавить колонку `created_at` и индекс `(submitted_by_guest_session_id, created_at DESC)`.)*

3. **Запросы проверки и coalescing (`promo_checks` + `check_requests` в Фазе 5):**
   - В `000004` в `promo_checks` добавляется `guest_session_id` с индексом `(guest_session_id, created_at DESC)`.
   - Когда в Фазе 5 включается `Verification Orchestrator` с дедупликацией одновременных проверок (два разных гостя запрашивают проверку одного `promo_code_id` одновременно или в окне TTL-кеша), поверх `promo_checks` добавляется связующая таблица `check_requests(id uuid PK, guest_session_id uuid REFERENCES guest_sessions(id) ON DELETE SET NULL, promo_code_id uuid NOT NULL, promo_check_id uuid NOT NULL REFERENCES promo_checks(id) ON DELETE RESTRICT, created_at timestamptz)`: оба гостя получают свой `check_request_id` и проверку владения по `guest_session_id`, а ферма выполняет ровно одну задачу `promo_checks`.

---

## 4. Схема rate-limiting API и антиабьюза

### 4.1. Извлечение и нормализация клиентского IP (Trust Boundary)

1. **Алгоритм `ExtractClientIP(r *http.Request, trustedProxies []netip.Prefix) netip.Addr`:**
   - Извлекаем `remoteIP` из `r.RemoteAddr` (`netip.ParseAddrPort`, при отсутствии порта — `netip.ParseAddr`) и приводим IPv4-mapped IPv6 к IPv4 (`addr.Unmap()`).
   - Если `remoteIP` **не** входит в `trustedProxies` → возвращаем `remoteIP` (заголовки `X-Forwarded-For` и `X-Real-IP` полностью игнорируются).
   - Если `remoteIP` входит в `trustedProxies`:
     1. Собираем **все** заголовки `r.Header.Values("X-Forwarded-For")` (НЕ `r.Header.Get`, который видит только первый заголовок и уязвим к обходу при дублировании заголовка), разбиваем каждое значение по `,` и делаем `strings.TrimSpace`.
     2. Проходим полученный список **справа налево**:
        - если элемент пуст или `netip.ParseAddr` возвращает ошибку → **fail-closed**: немедленно прекращаем обход и возвращаем `remoteIP` (нельзя перескакивать на левые клиентские значения);
        - нормализуем `addr = addr.Unmap()`: если `addr` входит в `trustedProxies` → переходим к следующему элементу левее; иначе → возвращаем `addr`;
        - если все элементы списка принадлежат `trustedProxies` → возвращаем `remoteIP`.
     3. Если заголовков `X-Forwarded-For` нет вообще, проверяем `r.Header.Values("X-Real-IP")`: при наличии ровно одного валидного IP возвращаем `addr.Unmap()`, иначе `remoteIP`.
2. **Нормализация контуров (IPv4 и IPv6):**
   - **Контур IP:** IPv4 → `/32`; IPv6 → **`/64`** (`addr.Prefix(64).Masked()`, т.к. провайдер выделяет клиенту `/64`-префикс и лимитирование по `/128` легко обходится).
   - **Контур подсети (Subnet):** IPv4 → `/24`; IPv6 → **`/48`**.
3. **Защита от утечки IP в памяти и логах (152-ФЗ):**
   - При старте `MemoryLimiter` генерируется случайный 32-байтовый `ephemeralHashKey` (живёт только в RAM процесса).
   - Ключ бакета вычисляется как `HMAC-SHA256(ephemeralHashKey, scope || policyName || normalizedKeyBytes)[:16]`. Сырые IP-адреса не пишутся в PostgreSQL и не попадают в `slog`.

### 4.2. Матрица уровней, числовых лимитов и этапов внедрения

Все лимиты проверяются атомарно (`AllowAll`): если отказал любой контур, **ни один** из остальных бакетов не списывается (отсутствует burn-on-reject), а клиенту возвращается ограничение отказавшего бакета с максимальным `Retry-After`. Параметр `burst` задан явно для каждой политики (`1 <= burst <= limit`).

| Этап | Категория | Маршруты | Per `guest_session` | Per IP (`/32` v4, `/64` v6) | Per Subnet (`/24` v4, `/48` v6) | Глобальный лимит / Антиабьюз |
|---|---|---|---|---|---|---|
| `BR-815` | **Технические пробы** | `GET /health`, `GET /ready` | — | **без лимита** | **без лимита** | Не блокировать healthcheck/smoke |
| `BR-815` | **Read (каталог и unmatched 404/405)** | `GET /api/v1/merchants*`, `GET /api/v1/offers*`, `GET /api/v1/promocodes*` (без `search`), unmatched `/api/v1/*` (вкл. `HEAD`, `404`, `405`) | — | **120 / мин** (burst **30**) | **600 / мин** (burst **120**) | Защита от скрейпинга и сканирования 404/405 |
| `BR-815` | **Read Search / Duplicate** | `GET /api/v1/search`, `GET /api/v1/search/suggest`, list-ручки (`merchants`, `offers`, `merchants/{id}/offers`, `promocodes`) с непустым `search`, позже `GET /api/v1/offers/check-duplicate` | — | **40 / мин** (burst **15**) | **200 / мин** (burst **40**) | Защита PostgreSQL от тяжёлого фонетического поиска (`normalize_search_text`/`search_phonetic_text`/`unnest`) |
| `BR-815` | **Endpoint `/guest/session`** (pre-DB) | `POST /api/v1/guest/session` (любой вызов, вкл. идемпотентный `200`) | — | **30 / мин** (burst **10**) | **150 / мин** (burst **50**) | Защита БД от флуда фейковыми 43-симв. токенами; не мешает повторным `200 OK` |
| `BR-815` | **Выдача новой сессии** (`guest_session_create`) | Фактический `INSERT INTO guest_sessions` (в `/guest/session` и при ленивом создании в Фазах 3/5) | — | **5 / час** (burst **3**), **15 / сутки** (burst **15**) | **30 / час** (burst **30**) | **500 / мин** (burst **500**) глобально; списывается только перед `INSERT` |
| `BR-815` | **Auth-Fail Guard (Staff/Admin)** | Защищённые ручки (`StaffBearer`/`AdminBearer`) при ответе `401`/`403` | — | **20 ошибок / 5 мин** (burst **20**) | — | Двухфазно: pre-auth `Peek`, post-auth списание только при `401`/`403`. Валидные запросы без ошибок квоту не тратят; в период cooldown после 20 провалов IP временно блокируется до проверки токена |
| Фаза 3 | **Отзывы (`Feedback`)** | `POST /api/v1/offers/{id}/feedback` | **10 / час** (burst **5**), **30 / сутки** (burst **30**); + **3 смены отзыва / сутки** (burst **3**) на 1 `promo_code_id` | **15 / час** (burst **5**); + **3 отзыва / сутки** (burst **3**) на 1 `promo_code_id` | **60 / час** (burst **60**); + **15 отзывов / сутки** (burst **15**) на 1 `promo_code_id` | В БД `UNIQUE (promo_code_id, guest_session_id)`; правило `3 / сутки` (burst 3) на `(IP, promo_code_id)` останавливает *Clear Cookies → Feedback*, не ломая кнопку «Изменить» |
| Фаза 3 | **Присланные коды (`Submission`)** | `POST /api/v1/submissions` | **3 / час** (burst **2**), **10 / сутки** (burst **10**) | **5 / час** (burst **2**), **15 / сутки** (burst **15**) | **20 / час** (burst **20**) | **200 / час** (burst **200**) глобально; потолок очереди модерации `2 000` активных `pending` |
| Фаза 5 | **Проверка кода (`Checks`)** | `POST /api/v1/checks` | **5 / час** (burst **2**), **15 / сутки** (burst **15**), макс. **2 активные** (`queued`/`running`) | **8 / час** (burst **2**), **20 / сутки** (burst **20**) | **30 / час** (burst **30**) | **30 новых задач / мин** (burst **30**) глобально в ферму, макс. **100** `queued+running`; **cache-hit** не тратит глобальную квоту фермы |
| Фаза 5 | **Опрос статуса проверки** | `GET /api/v1/checks/{id}` | **30 / мин** (burst **10**) | **60 / мин** (burst **15**) | **300 / мин** (burst **300**) | Чтение только из `Core DB` |

**Точный порядок проверок в `catalogRoutes` (`httpapi.go`):**
1. Запросы `GET /health` и `GET /ready` обслуживаются отдельными обработчиками `mux` и не проходят через `catalogRoutes` / rate-limiter.
2. Извлекается `ClientIP` (`ExtractClientIP`) и сохраняется в контекст.
3. **Проверка trailing-slash ДО `server.FindPath`:** если `strings.HasSuffix(r.URL.EscapedPath(), "/")` — сразу классифицировать запрос как `Read` (unmatched), выполнить `AllowAll(IP, Subnet)` (`429` при превышении) и при успехе немедленно вернуть `http.NotFound(w, r)` (`404`), не вызывая `FindPath`, чтение cookie/БД и `server.ServeHTTP`. *(Причина: роутер `ogen v1.27.0` матчит trailing-slash на `/{id}`-путях, включая 5 защищённых `GET /api/v1/admin/merchants/`, `PATCH/DELETE /api/v1/merchants/`, `PATCH/DELETE /api/v1/promocodes/`, как пустой `{id}` с `ok == true` — проверка trailing-slash после `FindPath` открыла бы обход rate-limiting на этих маршрутах.)*
4. Классифицируется маршрут строго по исходному методу через `server.FindPath(r.Method, r.URL)` (без подмены `HEAD → GET`, т.к. `ogen` отдаёт `405` на `HEAD` без `SecurityHandler` — см. `httpapi_test.go:365`; любой `HEAD` попадает в `!ok` под `Read`-лимит):
   - **Публичный read / search / unmatched (`!ok`, включая `HEAD`):** `SearchCatalogOperation`, `SuggestSearchOperation`, а также `ListMerchantsOperation`, `ListOffersOperation`, `ListMerchantOffersOperation` и `ListPromoCodesOperation` при непустом `strings.TrimSpace(r.URL.Query().Get("search"))` → `Read Search`; остальные публичные `GET` (`GetMerchantOperation`, `GetOfferOperation`, `GetRecentOffersOperation`, `GetPromoCodeOperation` и list-операции с пустым `search`) и unmatched (`!ok`) → `Read`. Сразу выполняется `AllowAll(IP, Subnet)` — до malformed query (`400`) и `ogen`.
   - **Защищённые операции (`StaffBearer` / `AdminBearer`, включая `ArchiveAdminMerchantOperation`):** выполняется `Peek(authFailCheck(IP))` — при исчерпанной квоте сразу отдаётся `429` до `verifyHS256` и БД `users`. На обратном пути (через status-capturing `ResponseWriter`) при ответе `401` или `403` списывается 1 единица `authFailCheck(IP)`. `CrossOriginProtection` на Bearer-операции не накладывается.
   - **Публичные stateful-маршруты (`EnsureGuestSessionOperation` в `BR-815`, и в Фазах 3/5 — `POST feedback / submissions / checks`, `GET /api/v1/checks/{id}`):**
     - сначала для публичных state-changing операций (`POST`, по `route.Name()`) выполняется `cop.Check(r)` (`http.NewCrossOriginProtection()`, O(1) в RAM) — при отказе сразу возвращается `writeJSON(w, http.StatusForbidden, oas.Error{Error: "cross-origin request rejected"})` **до** списания IP/Subnet-квот, чтобы сторонний сайт не мог выжечь квоту жертвы;
     - затем выполняется pre-DB `AllowAll` по IP/Subnet endpoint-лимитам.
5. Из `r.CookiesNamed("pc_guest")` разбирается состояние cookie (`absent | duplicate | malformed | valid`) и вместе с `cookieSetter` (`http.SetCookie(w, c)`) кладётся в `context.Context`. Для stateful-маршрутов Фаз 3/5 (`POST feedback / submissions / checks`, `GET /api/v1/checks/{id}`) при `valid` выполняется lookup `guest_sessions` и проверка `per guest_session` лимитов.
6. Выполняются оставшиеся проверки `httpapi.go`: malformed query для публичных списков (`400`), а также `MaxBytesReader(64 KiB)` + `Content-Type: application/octet-stream` fallback для операций с JSON `requestBody` (`PATCH`, `PUT` и будущих `POST` Фаз 3/5). Для bodyless-операций (`POST /api/v1/guest/session`, `POST /api/v1/admin/merchants/{id}/archive`) `ogen` не читает `r.Body` (при необходимости лимит тела на `POST /api/v1/guest/session` обеспечивается в `api-proxy.ts` и `http.Server`).
7. `server.ServeHTTP(...)` выполняет `ogen` декодирование/валидацию и вызывает бизнес-хендлер. Если нужна новая `guest_session`, квота `guest_session_create` (`AllowAll` по IP/Subnet/Global) проверяется и списывается непосредственно перед `INSERT INTO guest_sessions` внутри бизнес-операции.

### 4.3. Формулы GCRA и контракт ответа `429 Too Many Requests`

**Математика GCRA (Generic Cell Rate Algorithm):**
- Для политики `Policy{Name, Limit, Window, Burst}` (`1 <= Burst <= Limit`):
  - интервал эмиссии: `T = Window / time.Duration(Limit)`;
  - допуск всплеска: `tau = time.Duration(Burst - 1) * T`.
- Состояние ключа — одно 64-битное значение `tat` (theoretical arrival time, Unix nanoseconds); функция `ceilSeconds(d)`: `0` при `d <= 0`, иначе `((d + time.Second - 1) / time.Second) * time.Second`.
- В момент `now`:
  - `baseTAT = max(storedTAT, now)`
  - `allowAt = baseTAT - tau`
  - Если `now < allowAt` (**отказ**, `storedTAT` не меняется):
    - `Allowed = false`, `Remaining = 0`
    - `RetryAfter = max(time.Second, ceilSeconds(allowAt - now))` (ожидание следующего слота)
    - `ResetAfter = max(RetryAfter, ceilSeconds(baseTAT - now))` (время до полного восстановления `Burst`)
  - Если `now >= allowAt` (**разрешено**):
    - при `AllowAll` (списание): `effectiveTAT = baseTAT + T`, сохраняем `storedTAT = effectiveTAT`;
    - при `Peek` (без списания): `effectiveTAT = baseTAT`, состояние не меняется;
    - `diff = effectiveTAT - now`
    - `Remaining = min(Burst, max(0, int64((tau - diff + T) / T)))` (в `Peek` на чистом бакете `diff = 0` → `Remaining = Burst`, `ResetAfter = 0`)
    - `ResetAfter = ceilSeconds(diff)`

**HTTP-заголовки ответа `429` (RFC 9110 `Retry-After` + `draft-ietf-httpapi-ratelimit-headers-07`):**
- `Content-Type: application/json`
- `Cache-Control: no-store`
- `Retry-After`: `int64(d.RetryAfter / time.Second)` (`>= 1`)
- `RateLimit-Limit`: `d.Policy.Limit`
- `RateLimit-Remaining`: `0`
- `RateLimit-Reset`: `int64(d.ResetAfter / time.Second)` (`>= Retry-After`; при `tau >= 1s` строго больше `Retry-After`, т.к. показывает время до полного восстановления)
- `RateLimit-Policy`: `fmt.Sprintf("%d;w=%d", d.Policy.Limit, int64(d.Policy.Window/time.Second))` (например, `3;w=3600`). В заголовки **никогда** не выводятся IP, подсеть или `guest_session_id`.

**OpenAPI 3.0.3 (`backend/api/openapi.yaml`):**

```yaml
components:
  responses:
    TooManyRequests:
      description: Превышен лимит частоты запросов.
      headers:
        Retry-After:
          required: true
          description: Через сколько секунд можно повторить запрос (до следующего слота).
          schema:
            type: integer
            format: int64
            minimum: 1
        RateLimit-Limit:
          required: true
          description: Квота сработавшего окна.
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
          description: Через сколько секунд квота полностью восстановится.
          schema:
            type: integer
            format: int64
            minimum: 1
        RateLimit-Policy:
          required: true
          description: Политика сработавшего лимита в формате <limit>;w=<window_seconds>.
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

**Пример ответа** (сработал `Submissions: 3 / час, burst 2`, где `T = 1200s`, `tau = 1200s`; до следующего слота `42s`, до полного восстановления `42 + 1200 = 1242s`):

```http
HTTP/1.1 429 Too Many Requests
Content-Type: application/json
Cache-Control: no-store
Retry-After: 42
RateLimit-Limit: 3
RateLimit-Remaining: 0
RateLimit-Reset: 1242
RateLimit-Policy: 3;w=3600

{
  "error": "rate limit exceeded",
  "retry_after_seconds": 42
}
```

### 4.4. Хранилище счётчиков для MVP (In-Memory / PostgreSQL vs Redis) и масштабирование

| Подход | Плюсы | Минусы и риски для MVP | Решение |
|---|---|---|---|
| **Только Redis** | Общее состояние между репликами | Лишний stateful-контейнер в Compose/деплое/мониторинге, расход RAM на VPS (512 MiB cap), зависимость `go-redis` при 1 инстансе `api` | **Отложено до горизонтального масштабирования (> 1 реплики)** |
| **Только PostgreSQL** | Переживает рестарты | Write-амплификация на каждом `GET` исчерпает пул `PROMOCODE_DB_MAX_CONNS=8` при флуде | **Только для доменных инвариантов** |
| **Гибрид: In-Memory GCRA + PostgreSQL** | 0 сетевых задержек, отсекает флуд до БД, не пишет IP на диск, 0 новых сервисов; строгая дедупликация в PG | Счётчики минут/часов сбрасываются при рестарте контейнера; работает на 1 инстансе `api` | **Выбрано для MVP** |

**Инженерные инварианты `MemoryLimiter`:**
1. **Шардирование и deadlock-free `AllowAll`:** 64 шарда (`[64]shard`, каждый со своим `sync.Mutex` и `map[[16]byte]int64`). В `AllowAll` индексы шардов для переданных `checks` дедуплицируются и сортируются по возрастанию до вызова `Lock()`, проверяются все бакеты без записи, и только при успехе всех бакетов обновляются `tat`.
2. **Защита от OOM при IP-флуде (`PROMOCODE_RATELIMIT_MAX_KEYS=100000`):**
   - глобальный лимит распределяется по шардам (`maxPerShard = max(1, ceil(maxKeys / 64))`);
   - фоновый cleaner раз в `2m` (`rateLimitCleanInterval`) удаляет записи с `tat <= now`;
   - при попытке вставить новый ключ в переполненный шард сначала удаляются просроченные (`tat <= now`); если места всё ещё нет, вытесняется запись с **минимальным `tat`** (наименее ограниченный клиент — атака случайными IP не сможет вытеснить и сбросить длительные суточные блокировки нарушителей!).
3. **Персистентные инварианты в PostgreSQL (Фазы 3/5):**
   - дедупликация отзывов `UNIQUE (promo_code_id, guest_session_id)` в `promo_feedback`;
   - подсчёт активных `queued`/`running` проверок (`<= 2` на гостя, `<= 100` глобально) и потолок `2 000` активных `pending` присланных кодов;
   - суточный резерв квот по `promo_submissions(guest_session_id, created_at DESC)` и `promo_checks(guest_session_id, created_at DESC)`.
4. **Путь масштабирования (> 1 реплики `Core Service`):**
   - `httpapi` зависит только от интерфейса `ratelimit.Limiter`. Переход на Redis (`RedisLimiter` с атомарным Lua-скриптом GCRA для `AllowAll`/`Peek`) выполняется через `PROMOCODE_RATELIMIT_STORE=redis` + `PROMOCODE_REDIS_URL` без изменений в OpenAPI, БД и бизнес-слое. При сбое Redis используется локальный fallback на `MemoryLimiter` (с квотой `limit / replicas`).

---

## 5. Контракт OpenAPI, Go-архитектура, SQLC и конфигурация для `BR-815`

### 5.1. Контракт OpenAPI (`backend/api/openapi.yaml`, `openapi: 3.0.3`)

1. Ко **всем 19** существующим операциям (`listMerchants`, `getMerchant`, `listMerchantOffers`, `listOffers`, `getRecentOffers`, `getOffer`, `searchCatalog`, `suggestSearch`, `listPromoCodes`, `getPromoCode`, `updateMerchant`, `hideMerchant`, `updatePromoCode`, `hidePromoCode`, `listAdminMerchants`, `getAdminMerchant`, `setAdminMerchantVisibility`, `setAdminMerchantVerification`, `archiveAdminMerchant`) добавляется ответ:
   ```yaml
   '429':
     $ref: '#/components/responses/TooManyRequests'
   ```
2. Добавляется новый путь **`POST /api/v1/guest/session`** (без `Set-Cookie` в `headers` OpenAPI — `Set-Cookie` выставляется через `http.SetCookie` в `catalogRoutes` context-setter, чтобы избежать генерации некорректного `Access-Control-Expose-Headers: Set-Cookie` и перезаписи `Header.Set` в `ogen v1.27.0`):

```yaml
  /api/v1/guest/session:
    post:
      operationId: ensureGuestSession
      description: >-
        Идемпотентная инициализация или подтверждение анонимной гостевой сессии (cookie pc_guest).
        Тело запроса отсутствует. При создании, продлении или ротации выставляется Set-Cookie pc_guest.
      responses:
        '200':
          description: Активная гостевая сессия подтверждена (при необходимости продлена или ротирована).
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/GuestSession'
        '201':
          description: Создана новая гостевая сессия, выставлена cookie pc_guest.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/GuestSession'
        '403':
          $ref: '#/components/responses/Forbidden'
        '429':
          $ref: '#/components/responses/TooManyRequests'
        '500':
          $ref: '#/components/responses/Error'
        default:
          $ref: '#/components/responses/DefaultError'
```

И схема `GuestSession` (плюс `RateLimitError` и `TooManyRequests` из §4.3):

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

> В `ogen` два успешных ответа (`200` и `201`) с одинаковой схемой генерируют обёртки `*oas.EnsureGuestSessionOK` и `*oas.EnsureGuestSessionCreated` (реализующие `oas.EnsureGuestSessionRes`).

### 5.2. Карта файлов и Go-сигнатуры (`BR-815`)

```text
backend/
├── api/openapi.yaml                            # [EDIT] RateLimitError, TooManyRequests, GuestSession, POST /api/v1/guest/session, 429 на всех маршрутах
├── migrations/
│   └── 000004_guest_sessions.sql               # [NEW]  guest_sessions + FK на promo_codes и promo_checks (Up + Down)
├── sqlc.yaml                                   # [EDIT] добавить internal/storage/postgres/guest.sql в catalogsql
├── config.yaml                                 # [EDIT] плоские snake_case ключи guest_* / trusted_proxies / ratelimit_*
├── cmd/api/main.go                             # [EDIT] wiring guest.Service, ratelimit.MemoryLimiter, фоновый GC с graceful shutdown до pool.Close()
├── internal/
│   ├── config/
│   │   ├── config.go                           # [EDIT] GuestConfig, RateLimitConfig, SetDefault, строгий ParseBool/ParseInt/ParsePrefix + кросс-валидация
│   │   └── config_test.go                      # [EDIT] тесты новых настроек, опечаток bool, невалидных CIDR и кросс-инвариантов
│   ├── database/
│   │   ├── postgres.go                         # [EDIT] Ready() проверяет SELECT на guest_sessions + колонки guest_sessions, promo_codes.submitted_by_guest_session_id, promo_checks.guest_session_id
│   │   └── migrations_test.go                  # [EDIT] версии [1, 2, 3, 4], assertDomainRelations=11, assertCatalogForeignKeys=5/3/2/2/0, DownTo(3)/DownTo(2)/DownTo(1)/DownTo(0)
│   ├── guest/
│   │   ├── session.go                          # [NEW]  CookieName, TokenBytes, ValidateRawToken, HashToken, Session, Repository, Service, context helpers
│   │   └── session_test.go                     # [NEW]  unit-тесты валидации формата, touch/renew/rotate, конкурентного ErrSessionNotFound fallback
│   ├── ratelimit/
│   │   ├── limiter.go                          # [NEW]  Policy, Check, Decision, Limiter (AllowAll, Peek, Close), NoopLimiter, политики BR-815
│   │   ├── memory.go                           # [NEW]  64-шардовый GCRA MemoryLimiter, HMAC-анонимизация, min-tat eviction при maxKeys, cleaner + Close()
│   │   ├── client_ip.go                        # [NEW]  ExtractClientIP (all XFF values rightmost non-trusted, fail-closed), NormalizeIP / NormalizeSubnet
│   │   └── *_test.go                           # [NEW]  unit-тесты GCRA, AllowAll без burn-on-reject, RetryAfter/ResetAfter, XFF-спуфинг, IPv6 /64, eviction
│   ├── storage/postgres/
│   │   ├── guest.sql                           # [NEW]  5 SQLC-запросов (см. §5.3)
│   │   ├── catalogsql/                         # [GEN]  регенерируется sqlc v1.31.1
│   │   ├── guest.go                            # [NEW]  методы guest.Repository на *CatalogStore
│   │   └── guest_test.go                       # [NEW]  PG интеграционные тесты CRUD, grace-ротации в параллельных tx, CHECK-ов и GC ON DELETE SET NULL
│   └── httpapi/
│       ├── oas/                                # [GEN]  регенерируется ogen v1.27.0
│       ├── httpapi.go                          # [EDIT] Dependencies (+Guest, RateLimiter, TrustedProxies, GuestCookie), catalogRoutes (rate-limit, CrossOriginProtection, cookie ctx, POST body limit)
│       ├── guest.go                            # [NEW]  EnsureGuestSession, чтение r.CookiesNamed, cookieSetter, writeTooManyRequests
│       ├── guest_test.go                       # [NEW]  HTTP-тесты cookie-атрибутов, CSRF 403, 429 заголовков/тела, auth-fail 429, отсутствия утечек в логах
│       └── httpapi_test.go                     # [EDIT] актуализация TestReadyRejectsSchemaV1AndAcceptsV2WithPostgres для v4 + проверка /health и /ready без 429
```

Также в `BR-815` обновляются:
- `frontend/src/app/api-proxy.ts` и `frontend/src/app/api-proxy.test.ts` (см. §2.4 п.3);
- `frontend/src/common/http.ts` и `frontend/src/app/server.ts` (`registerSsrRequestHeaderReader` для проброса клиентского `X-Forwarded-For` при SSR-запросах без серверного импорта в `http.ts`);
- `frontend/src/pages/privacy.tsx` (описание технической cookie `pc_guest` без ПД);
- `compose.yaml`, `deploy/compose.yaml`, `deploy/.env.test.example` (явная Docker-сеть + `PROMOCODE_TRUSTED_PROXIES` и `PROMOCODE_GUEST_COOKIE_SECURE`);
- `docs/backend/DATABASE.md`, `docs/backend/STRUCTURE.md`, `backend/README.md`, `docs/ROADMAP.md`, `CHANGELOG.md`.

**Ключевые Go-интерфейсы и типы:**

```go
// backend/internal/guest/session.go
package guest

const (
	CookieName = "pc_guest"
	TokenBytes = 32
	TokenLen   = 43 // base64.RawURLEncoding.EncodedLen(32)
)

var ErrSessionNotFound = errors.New("guest session not found")

type CookieState uint8

const (
	CookieAbsent CookieState = iota
	CookieValid
	CookieMalformed
	CookieDuplicate
)

type CookieInput struct {
	State    CookieState
	RawToken string
}

type Session struct {
	ID                 uuid.UUID
	CreatedAt          time.Time
	LastSeenAt         time.Time
	TokenRotatedAt     time.Time
	ExpiresAt          time.Time
	PrevTokenExpiresAt *time.Time
	MatchedPrev        bool
}

type CookieAction uint8

const (
	CookieActionNone CookieAction = iota
	CookieActionSet
	CookieActionClear
)

type ResolveResult struct {
	Session      Session
	Created      bool
	CookieAction CookieAction
	RawToken     string // заполнен только при CookieActionSet
}

type Config struct {
	SessionTTL    time.Duration
	TouchInterval time.Duration
	RenewAfter    time.Duration
	RotateAfter   time.Duration
	RotateGrace   time.Duration
	Now           func() time.Time
}

type Repository interface {
	CreateGuestSession(ctx context.Context, tokenHash []byte, now, expiresAt time.Time) (Session, error)
	GetGuestSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (Session, error)
	TouchGuestSession(ctx context.Context, id uuid.UUID, now, expiresAt time.Time, clearPrev bool) (Session, error)
	RotateGuestSessionToken(ctx context.Context, id uuid.UUID, currentHash, newHash []byte, now, prevExpiresAt, expiresAt time.Time) (Session, error)
	DeleteExpiredGuestSessions(ctx context.Context, cutoff time.Time, batchLimit int32) (int64, error)
}

type Service struct { /* repo, cfg, randReader */ }

func NewService(repo Repository, cfg Config) (*Service, error)
func ValidateRawToken(raw string) bool
func HashToken(raw string) [32]byte
func (s *Service) Resolve(ctx context.Context, rawToken string) (ResolveResult, error)
func (s *Service) Create(ctx context.Context) (ResolveResult, error)
func (s *Service) CleanupExpired(ctx context.Context, retention time.Duration, batchLimit int32) (int64, error)
```

```go
// backend/internal/ratelimit/limiter.go
package ratelimit

type Scope string

const (
	ScopeIP      Scope = "ip"
	ScopeSubnet  Scope = "subnet"
	ScopeSession Scope = "session"
	ScopeGlobal  Scope = "global"
)

type Policy struct {
	Name   string
	Limit  int64
	Window time.Duration
	Burst  int64 // 1 <= Burst <= Limit
}

type Check struct {
	Scope  Scope
	Key    string // для ScopeIP/ScopeSubnet — нормализованный префикс; для ScopeGlobal — ""
	Policy Policy
}

type Decision struct {
	Allowed    bool
	Policy     Policy
	Remaining  int64
	RetryAfter time.Duration // >= 1s при Allowed == false
	ResetAfter time.Duration // >= RetryAfter при Allowed == false
}

type Limiter interface {
	AllowAll(ctx context.Context, checks []Check) (Decision, error)
	Peek(ctx context.Context, check Check) (Decision, error)
	Close()
}

// MemoryLimiter создаётся через NewMemoryLimiter(maxKeys int, cleanInterval time.Duration, now func() time.Time) (*MemoryLimiter, error).
// NoopLimiter реализует Limiter (всегда Allowed: true) для режима ratelimit_enabled=false и unit-тестов.
```

```go
// Расширение backend/internal/httpapi/httpapi.go
type GuestSessions interface {
	Resolve(ctx context.Context, rawToken string) (guest.ResolveResult, error)
	Create(ctx context.Context) (guest.ResolveResult, error)
}

type GuestCookieConfig struct {
	Secure bool
	MaxAge int // вычисляется из cfg.Guest.SessionTTL
}

type Dependencies struct {
	Catalog        Catalog
	Offers         Offers
	Writer         catalog.WriteRepository
	AdminMerchants AdminMerchants
	Auth           *auth.Authenticator
	Guest          GuestSessions        // nil допускается в read-only тестах httpapi_test.go (POST /guest/session -> 500)
	RateLimiter    ratelimit.Limiter    // nil -> ratelimit.NoopLimiter{}
	TrustedProxies []netip.Prefix       // nil/empty -> не доверять XFF/X-Real-IP
	GuestCookie    GuestCookieConfig
	CheckReady     func(context.Context) error
	Logger         *slog.Logger
}
```

**Завершение фоновых горутин в `cmd/api/main.go`:**
- `MemoryLimiter` запускает cleaner-горутину с `stop chan struct{}` и `sync.WaitGroup`; `defer limiter.Close()` вызывается до выхода из `run()`.
- Фоновый GC `guest_sessions` (`guestGCInterval = 1h`, `guestGCRetention = 30d`, `guestGCBatchSize = 1000`) запускается с `gcCtx, gcCancel := context.WithCancel(ctx)` и `var gcWG sync.WaitGroup`; при остановке HTTP-сервера вызываются `gcCancel()` и `gcWG.Wait()` **до** `defer pool.Close()`, гарантируя отсутствие гонок с закрытым пулом БД.

### 5.3. Точные SQLC-запросы (`backend/internal/storage/postgres/guest.sql`)

```sql
-- name: CreateGuestSession :one
INSERT INTO guest_sessions (
    token_hash,
    created_at,
    last_seen_at,
    token_rotated_at,
    expires_at
)
VALUES (
    sqlc.arg(token_hash),
    sqlc.arg(now),
    sqlc.arg(now),
    sqlc.arg(now),
    sqlc.arg(expires_at)
)
RETURNING id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at;

-- name: GetGuestSessionByTokenHash :one
SELECT id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at, matched_prev
FROM (
    SELECT id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at,
           false::boolean AS matched_prev
    FROM guest_sessions
    WHERE token_hash = sqlc.arg(token_hash)
      AND expires_at > sqlc.arg(now)
    UNION ALL
    SELECT id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at,
           true::boolean AS matched_prev
    FROM guest_sessions
    WHERE prev_token_hash IS NOT NULL
      AND prev_token_hash = sqlc.arg(token_hash)
      AND prev_token_expires_at > sqlc.arg(now)
      AND expires_at > sqlc.arg(now)
) AS matched
LIMIT 1;

-- name: TouchGuestSession :one
UPDATE guest_sessions
SET last_seen_at = GREATEST(last_seen_at, sqlc.arg(now)::timestamptz),
    expires_at = GREATEST(expires_at, sqlc.arg(expires_at)::timestamptz),
    prev_token_hash = CASE
        WHEN sqlc.arg(clear_prev)::boolean AND prev_token_expires_at <= sqlc.arg(now)::timestamptz THEN NULL
        ELSE prev_token_hash
    END,
    prev_token_expires_at = CASE
        WHEN sqlc.arg(clear_prev)::boolean AND prev_token_expires_at <= sqlc.arg(now)::timestamptz THEN NULL
        ELSE prev_token_expires_at
    END
WHERE id = sqlc.arg(id)
  AND expires_at > sqlc.arg(now)::timestamptz
RETURNING id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at;

-- name: RotateGuestSessionToken :one
UPDATE guest_sessions
SET prev_token_hash = token_hash,
    prev_token_expires_at = sqlc.arg(prev_expires_at),
    token_hash = sqlc.arg(new_token_hash),
    token_rotated_at = sqlc.arg(now),
    last_seen_at = sqlc.arg(now),
    expires_at = sqlc.arg(expires_at)
WHERE id = sqlc.arg(id)
  AND token_hash = sqlc.arg(current_token_hash)
  AND expires_at > sqlc.arg(now)
RETURNING id, created_at, last_seen_at, token_rotated_at, expires_at, prev_token_expires_at;

-- name: DeleteExpiredGuestSessions :execrows
DELETE FROM guest_sessions
WHERE id IN (
    SELECT id
    FROM guest_sessions
    WHERE expires_at < sqlc.arg(cutoff)
    ORDER BY expires_at
    LIMIT sqlc.arg(batch_limit)::integer
    FOR UPDATE SKIP LOCKED
);
```

- В `backend/sqlc.yaml` добавить `- internal/storage/postgres/guest.sql` в `queries` (в существующий пакет `catalogsql`; явные `::boolean` касты в `GetGuestSessionByTokenHash` и `::timestamptz` в `TouchGuestSession` обеспечивают строгие типы `bool` / `time.Time` без column-override; `bytea` в `pgx/v5` генерируется как `[]byte`).
- В `backend/internal/storage/postgres/guest.go` все `:one`-методы (`GetGuestSessionByTokenHash`, `TouchGuestSession`, `RotateGuestSessionToken`) маппят `pgx.ErrNoRows` → `guest.ErrSessionNotFound`, чтобы доменный пакет `internal/guest` не зависел от `pgx/v5`.
- В `backend/internal/database/postgres.go` `Ready()` дополняется проверкой `has_table_privilege(to_regclass('guest_sessions'), 'SELECT')` и обязательных колонок: `guest_sessions.(id, token_hash, prev_token_hash, prev_token_expires_at, created_at, last_seen_at, token_rotated_at, expires_at)`, `promo_codes.submitted_by_guest_session_id`, `promo_checks.guest_session_id`.

### 5.4. Конфигурация (`backend/config.yaml` и `internal/config/config.go`)

В `config.go` используется `viper` с **плоскими snake_case ключами** без `SetEnvKeyReplacer` (префикс `PROMOCODE`). Для совместимости с минимальными `config.yaml` в существующих `config_test.go` в `read()` задаются `env.SetDefault(...)` для всех новых ключей. Булевы и числовые параметры читаются строго через `strconv.ParseBool` / `strconv.ParseInt` (НЕ `viper.GetBool`, который при опечатке молча возвращает `false`!).

| YAML-ключ (`config.yaml`) | Переменная окружения | По умолчанию | Валидация |
|---|---|---|---|
| `guest_cookie_secure` | `PROMOCODE_GUEST_COOKIE_SECURE` | `true` (в локальном `compose.yaml`: `false`) | `strconv.ParseBool` (`true`/`false`); опечатка → ошибка старта |
| `guest_session_ttl` | `PROMOCODE_GUEST_SESSION_TTL` | `2160h` (90д) | `>= 1m` |
| `guest_touch_interval` | `PROMOCODE_GUEST_TOUCH_INTERVAL` | `1h` | `> 0`, `<= guest_renew_after` |
| `guest_renew_after` | `PROMOCODE_GUEST_RENEW_AFTER` | `360h` (15д) | `>= guest_touch_interval`, `< guest_rotate_after` |
| `guest_rotate_after` | `PROMOCODE_GUEST_ROTATE_AFTER` | `720h` (30д) | `> guest_renew_after`, `< guest_session_ttl` |
| `guest_rotate_grace` | `PROMOCODE_GUEST_ROTATE_GRACE` | `60s` | `> 0`, `< guest_rotate_after` |
| `trusted_proxies` | `PROMOCODE_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128` (в `deploy/compose.yaml`: `+${DOCKER_SUBNET:-172.28.0.0/24}`) | Читается через `os.LookupEnv("PROMOCODE_TRUSTED_PROXIES")` (если env задана, включая `""` → пустой список «никому не доверять», т.к. `viper` имеет `AllowEmptyEnv=false` и проигнорировал бы `""`; если env не задана → `env.GetString("trusted_proxies")`). Каждый непустой элемент через `,` обязан пройти `netip.ParsePrefix` |
| `ratelimit_enabled` | `PROMOCODE_RATELIMIT_ENABLED` | `true` | `strconv.ParseBool`; опечатка → ошибка старта |
| `ratelimit_max_keys` | `PROMOCODE_RATELIMIT_MAX_KEYS` | `100000` | `strconv.ParseInt`, `1..1000000` |

*Внутренние неконфигурируемые константы MVP:* `guestGCInterval = 1h`, `guestGCRetention = 30 * 24h`, `guestGCBatchSize = 1000`, `rateLimitCleanInterval = 2m`.

### 5.5. Команды кодогенерации и проверки (`BR-815`)

```sh
cd backend
go run github.com/ogen-go/ogen/cmd/ogen --config api/.ogen.yaml --target internal/httpapi/oas --package oas --clean api/openapi.yaml
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
go build ./...
PROMOCODE_TEST_DATABASE_URL="<empty-migrated-pg-dsn>" go test -race -count=1 ./...
PATH="$HOME/go/bin:$PATH" golangci-lint run --config=.golangci.yml ./...
```

---

## 6. План тестирования и критерии готовности `BR-815`

Все проверки обязаны проходить с `go test -race -count=1 ./...`, `golangci-lint` и `pnpm test` во фронтенде:

1. **Unit-тесты (`internal/guest`, `internal/ratelimit`, `internal/config`):**
   - `config_test.go`: сохранение прохождения всех существующих минимальных `config.yaml` через `SetDefault`; строгий отказ при опечатках в `PROMOCODE_GUEST_COOKIE_SECURE` и `PROMOCODE_RATELIMIT_ENABLED`; невалидные CIDR и пустой `PROMOCODE_TRUSTED_PROXIES=""`; нарушения инвариантов `TouchInterval <= RenewAfter < RotateAfter < SessionTTL` и `RotateGrace < RotateAfter`.
   - `guest/session_test.go`: генерация токена (43 символа, 32 байта), отбрасывание невалидных токенов (`\r`/`\n`, длина != 43, `=`, не-base64url) без обращения к `Repository`; все 4 ветки `Resolve` (`no-op` внутри `TouchInterval`, `touch`, `renew` в окне `[RenewAfter, RotateAfter)` с `CookieActionSet`, `rotate` при `>= RotateAfter`); конкурентный fallback при `guest.ErrSessionNotFound` из `RotateGuestSessionToken` → повторный поиск по `prev_token_hash` без ошибки и с `CookieActionNone`; очистка протухшего `prev_token_hash` даже внутри `TouchInterval`.
   - `ratelimit/*_test.go`: `ExtractClientIP` — игнорирование `XFF` от недоверенного `RemoteAddr`, обработка нескольких заголовков `X-Forwarded-For` (`Values`), fail-closed при мусорном элементе справа, `Unmap()` для `::ffff:127.0.0.1`, нормализация IPv4 `/32`·`/24` и IPv6 `/64`·`/48`; `MemoryLimiter` — точные формулы GCRA (`RetryAfter`, `ResetAfter >= RetryAfter`, `Remaining`), атомарность `AllowAll` (при отказе 2-го бакета 1-й не списан), `Peek` без списания, min-`tat` eviction при `maxKeys`, чистый `Close()` без утечки горутин.
2. **Тесты миграций и БД (`internal/database/migrations_test.go`, `internal/storage/postgres/guest_test.go`):**
   - `migrations_test.go`: `Up` применяет версии `[1, 2, 3, 4]`; `assertDomainRelations(t, db, 11)` (добавлена `guest_sessions`: `11` на v4, `10` на v3, `7` на v2 и v1, `0` на v0); `assertCatalogForeignKeys`: **`5` на v4, `3` на v3, `2` на v2 и v1, `0` на v0**; `Ready()` → `nil` на v4 и `schemaUnavailableError` при `DownTo(3)`, `DownTo(2)`, `DownTo(1)`, `DownTo(0)` и при переименовании `guest_sessions` / колонок `guest_sessions`.
   - `guest_test.go`: проверка всех CHECK-ограничений `guest_sessions` (длина `token_hash = 32`, пара `prev_token_*`, `prev_token_hash <> token_hash`, `expires_at > created_at`, диапазон `0001..9999`); конкурентная ротация из двух параллельных транзакций в отдельной тестовой схеме (обе завершаются успешно, `id` неизменен, ротация происходит один раз); `DeleteExpiredGuestSessions` удаляет только просроченные батчами и выставляет `NULL` в `promo_codes.submitted_by_guest_session_id` и `promo_checks.guest_session_id`, сохраняя сами записи.
3. **HTTP-тесты и прокси (`internal/httpapi/guest_test.go`, `httpapi_test.go`, `frontend/src/app/api-proxy.test.ts`):**
   - `httpapi_test.go`: обновить `TestReadyRejectsSchemaV1AndAcceptsV2WithPostgres` (добавить проверку `UpTo(3)` → `503`, `Up` (v4) → `200`, `DownTo(3)` → `503`); проверить, что `GET /health` и `GET /ready` возвращают `200` при исчерпанном `Read`-лимите с того же IP.
   - `guest_test.go`: `GET /api/v1/merchants` и `GET /api/v1/promocodes` не выставляют `Set-Cookie`; `POST /api/v1/guest/session`: первый вызов → `201` + `Set-Cookie: pc_guest=...; Path=/; Max-Age=...; HttpOnly; SameSite=Lax[; Secure]`, повторный вызов с валидной cookie → `200` (не тратит `guest_session_create`), с битой/дублированной/истёкшей cookie → `201` с новой cookie; cross-origin `POST` (`Origin: https://evil.example` или sibling-поддомен) → `403` без списания IP-квоты; превышение лимитов (read, search, unmatched 404, trailing-slash на защищённых маршрутах вроде `GET /api/v1/admin/merchants/` и `PATCH /api/v1/merchants/`, `HEAD /api/v1/admin/merchants`, `guest/session`, `guest_session_create`, `auth_fail` после 20 ответов `401`/`403`) → `429` с JSON `RateLimitError` и всеми 5 заголовками (`Retry-After`, `RateLimit-Limit`, `RateLimit-Remaining: 0`, `RateLimit-Reset`, `RateLimit-Policy`), `Cache-Control: no-store`; отсутствие токена, `token_hash` и IP в логах `slog`.
   - `api-proxy.test.ts`: `POST /api/v1/guest/session` пропускается при same-origin и отклоняется с `403` при cross-origin; `GET`/`HEAD` на `/api/v1/guest/session` → `405` с `Allow: POST`; `POST` на неразрешённые пути и `/api/v1/admin/*` → `405` с `Allow: GET, HEAD`; `body > 64 KiB` → `413`; пробрасываются только `pc_guest` (включая дубли/битые значения для валидации в Go), `Set-Cookie` строго с префиксом `pc_guest=` через `append`, и заголовки `Allow`, `Retry-After`, `RateLimit-*`; `x-forwarded-for`, `authorization` и посторонние cookie вырезаются.

---

## 7. Вход по одноразовой ссылке на почту (P1+ / Post-MVP)

### 7.1. Критерии необходимости: когда вход становится нужен

По `ADR-05` и `ARD.md` §8.1.3 («10 секунд до кода. Без регистрации») обязательный логин в MVP снижает конверсию и сразу подводит проект под 152-ФЗ. Базовые сценарии (поиск, каталог, копирование кодов, быстрые отзывы, отправка присланного кода и разовая проверка) **остаются доступными гостям без входа и после запуска P1+**.

Вход по email внедряется только при одновременном выполнении **продуктового и юридическо-технического критериев**:

1. **Продуктовый критерий (функции, невозможные без аккаунта):**
   - **Личная история между устройствами:** история проверок и статус присланных кодов доступны и на десктопе, и на смартфоне у кассы/в приложении.
   - **Подписки и уведомления (`ARD` §5.3 N-01, N-02, N-03; отложены в ADR-08):** подписка на магазин/категорию, алерты по ключевым словам («Xiaomi», «VPS бесплатно») и напоминания об окончании trial/кредита — email выступает идентификатором и каналом доставки.
   - **Репутация автора (`ARD` §5.5 S-03):** накопительная доля сработавших присланных кодов и доверенный вес отзывов не сгорают при очистке cookies или смене телефона.
2. **Количественный и этапный триггер запуска:**
   - MVP подтвердил базовый спрос (ориентиры `ARD` §10: возвраты за 7 дней `≥ 25%`, доля сессий с отзывом `≥ 10%`), и команда берёт в работу **Фазу 6** (`ROADMAP.md`).
   - Закрыты все юридические и инфраструктурные требования 152-ФЗ (§7.2).

### 7.2. Правовые требования 152-ФЗ (Pre-Launch Gate для P1+)

Сбор `email` в связке с историей действий делает сервис **оператором персональных данных (ПД)** по 152-ФЗ. До включения любого эндпоинта сбора `email` в продакшне обязательно:

1. **Уведомление Роскомнадзора (РКН):** подать уведомление об обработке ПД в реестр операторов РКН до начала сбора адресов, указав цели (аутентификация, хранение истории/подписок, уведомления) и категории ПД (`email`, технические метаданные сессий).
2. **Локализация ПД в РФ (ч. 5 ст. 18 152-ФЗ):** первичная запись, систематизация, накопление и хранение `email` (таблицы `accounts`, `magic_link_tokens` и журналы отправки) обязаны находиться в **БД на территории РФ**. Перед запуском Фазы 6 база с ПД переносится с внешнего VPS (`exit-1`) в российский ЦОД, а SMTP-провайдер выбирается с соблюдением требований локализации.
3. **Раздельное согласие и аудит доказательства (ст. 9 152-ФЗ, с учётом требований с 01.09.2025):**
   - Отдельный незаполненный чекбокс согласия на обработку ПД для входа и хранения истории (отдельно от «Политики конфиденциальности» и оферты); в `accounts` фиксируются `pd_consent_at` и `pd_consent_version`.
   - Отдельный независимый чекбокс согласия на подписочные/рекламные рассылки (`marketing_consent_at`, с маркировкой `erid` для писем с партнёрскими ссылками).
4. **Отзыв согласия, удаление аккаунта и минимизация хранения:**
   - Кнопка «Удалить аккаунт и данные» удаляет `email`, `account_sessions` и активные `magic_link_tokens`, сохраняя обезличенные вклады в публичный каталог и статистику через `ON DELETE SET NULL`.
   - Неподтверждённые и истёкшие `magic_link_tokens` (содержащие введённый `email`) удаляются фоновым GC не позднее чем через **1 час** после истечения 15-минутного TTL.
5. **Меры безопасности и инцидент-регламент:** TLS везде, запрет вывода `email` и токенов в логи, разграничение доступа команды, регламент уведомления РКН об утечке ПД (первичное — за **24 часа**, итоги расследования — за **72 часа**).
6. **Изоляция от админского контура:** `accounts` и `account_sessions` полностью отделены от командной таблицы `users` (`editor`/`admin`).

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
    API->>API: Нормализация email + rate-limit (IP, email, guest_session) + anti-enumeration
    API->>DB: Сохранить sha256(token), email_normalized, TTL=15m
    API->>Mail: Письмо со ссылкой /auth/magic#token=<raw>
    API-->>B: 202 Accepted (одинаковый ответ для новых и существующих email)

    opt Почтовый антивирус / префетчер
        Prefetch->>B: GET /auth/magic (фрагмент #token не уходит на сервер)
        Note right of Prefetch: GET не мутирует БД — токен НЕ сгорает!
    end

    U->>B: Открывает ссылку; JS читает #token и очищает URL (replaceState), пользователь жмёт «Войти»
    B->>API: POST /api/v1/auth/magic-link/consume {token} (CrossOriginProtection)
    API->>DB: Атомарно погасить token_hash (consumed_at IS NULL AND expires_at > now)
    API->>DB: Upsert accounts + создать account_sessions + перенос истории pc_guest (с дедупликацией отзывов)
    API-->>B: 200 OK + Set-Cookie: pc_session=<new> + сброс/обновление pc_guest
```

**Ключевые защитные механизмы схемы:**

1. **Нормализация `email`, криптография и одноразовость:**
   - `email_normalized`: `strings.ToLower(strings.TrimSpace(email))` с приведением доменной части к ASCII Punycode, проверкой RFC 5322 (`<= 254` символа) и запретом `\r`/`\n` — предотвращает обход per-email лимитов и дубли аккаунтов сменой регистра.
   - Токен: 32 случайных байта (`crypto/rand`) → 43 символа `base64.RawURLEncoding` (256 бит энтропии); в `magic_link_tokens` хранится только `SHA-256` и `TTL = 15m`.
   - Погашение строго атомарно: `UPDATE magic_link_tokens SET consumed_at = clock_timestamp() WHERE token_hash = $1 AND consumed_at IS NULL AND expires_at > clock_timestamp() RETURNING ...`. При успешном входе (или новом запросе ссылки) все прежние непогашенные токены этого `email_normalized` инвалидируются.
2. **Защита от Link-Prefetchers и утечки из адресной строки:**
   - Ссылка ведёт на **`/auth/magic#token=<raw_token>`**: URL-фрагмент `#` не передаётся на сервер при `GET`/`HEAD` почтовых сканеров и не попадает в access-логи; выставляются `Referrer-Policy: no-referrer` и `Cache-Control: no-store`.
   - Фронтенд сразу считывает токен в память и очищает адресную строку через `history.replaceState(null, '', '/auth/magic')`, после чего пользователь подтверждает вход кнопкой «Войти в аккаунт» → `POST /api/v1/auth/magic-link/consume`.
3. **Защита от перебора, Login CSRF и email-bombing:**
   - **Anti-enumeration:** `POST /magic-link/request` всегда отвечает одинаковым `202 Accepted`.
   - **Rate-limiting:** на `/request` — max 5 / 10 мин (burst 3) и 15 / час (burst 15) на IP, max 5 / час (burst 3) на `guest_session`, max 1 / 60 сек и 5 / час на `email_normalized` (превышение per-email квоты от чужих IP сбрасывается тихо с `202`); на `/consume` — max 10 попыток / 10 мин на IP + `http.NewCrossOriginProtection()` против Login CSRF.
   - Обязательные `SPF` + `DKIM` + `DMARC` на домене-отправителе.
4. **Сессия аккаунта, привязка `guest_session` и безопасный `Logout`:**
   - **Отдельная cookie `pc_session`:** при `consume` создаётся новая запись `account_sessions` и выставляется cookie `pc_session` (`HttpOnly; SameSite=Lax; Secure; Path=/`, TTL 30 дней). Гостевая `pc_guest` никогда не авторизует аккаунт (защита от Session Fixation).
   - **Перенос истории текущей `guest_session`:** при `consume` в одной транзакции выполняется разовый backfill `account_id` в исторических записях текущей (не привязанной ранее) `guest_session` текущего браузера (`promo_checks`, `promo_submissions`, `promo_feedback` с дедупликацией отзывов по правилу **`latest updated_at wins`**, чтобы слияние устройств не удваивало отзыв в `Score`), после чего старая `pc_guest` сбрасывается (`Max-Age=0`), т.к. дальнейшие действия авторизованного пользователя привязываются напрямую к `account_id` из `pc_session`.
   - **Обязательный `POST /api/v1/auth/logout` (`CrossOriginProtection`):** отзывает текущую запись `account_sessions` в БД и сбрасывает **обе** cookie (`pc_session` и `pc_guest` с `Max-Age=0`), исключая утечку истории или смешивание действий следующего пользователя на общем ПК.

---

## 8. Вопросы на согласование с продуктом (Викой)

Ниже — продуктовые развилки для утверждения до старта Post-MVP входа (Фаза 6); **для реализации гостевых сессий и rate-limiting в MVP (`BR-815`) блокеры отсутствуют**:

1. **Первый драйвер входа по почте (приоритет Фазы 6):**
   - Какую первую функцию открывает вход по почте после MVP: (а) подписки на магазины и уведомления об окончании trial (`N-01..N-03`), (б) личную историю проверок и статус присланных кодов между устройствами, или (в) репутацию автора (`S-03`)?
   - *Рекомендация:* начать с **подписок + личной истории проверок и присланных кодов**, репутацию подключить вторым шагом.
2. **Сохранение безаккаунтного режима после запуска входа:**
   - Подтверждаем, что отзывы, отправка присланных кодов и базовая проверка остаются доступными гостям без email, а вход остаётся добровольным (только для истории между устройствами, подписок и репутации)?
   - *Рекомендация:* **да**, сохранять гостевой режим навсегда (ADR-05, «10 секунд до кода»).
3. **Сервисные письма о статусе присланных кодов:**
   - Отправлять ли письмо «Ваш присланный код проверен и опубликован» (требует отдельной формулировки в согласии), или статус показывается только в личном кабинете на сайте?
   - *Рекомендация:* на первом этапе показывать статус только на сайте (меньше писем и проще согласие).
4. **Кросс-девайсный перенос истории (если ссылку запросили на ноутбуке, а открыли на телефоне):**
   - Привязывать только гостевую сессию браузера, где завершён `POST /consume` (на ноутбуке история подтянется после такого же входа в 1 клик), или сохранять `requested_guest_session_id` в `magic_link_tokens` и переносить историю ноутбука автоматически?
   - *Рекомендация:* привязывать только сессию браузера, где выполнен `POST /consume` (безопаснее на общих компьютерах).
5. **Публичность репутации автора (`S-03`):**
   - Нужен ли публичный псевдоним/бейдж «Проверенный автор: N рабочих кодов» на карточке оффера, или репутация используется только как скрытый вес при расчёте `Score`?
   - *Рекомендация:* на старте использовать как внутренний вес и обезличенный бейдж без публичных никнеймов (не требует модерации имён и снижает объём ПД).
6. **Инфраструктурный бюджет на 152-ФЗ перед Фазой 6:**
   - Запланирован ли перенос/выделение БД с ПД в российский ЦОД и подача уведомления в РКН до релиза аккаунтов?
   - *Рекомендация:* зафиксировать как обязательный gate перед выходом в Фазу 6.
