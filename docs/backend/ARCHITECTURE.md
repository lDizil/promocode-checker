# Архитектура бэкенда и системы проверки промокодов

Статус: верхнеуровневый архитектурный план (задача [BR-781](https://goddev.myjetbrains.com/youtrack/issue/BR-781)).
Связанные документы: [ARD](../ARD.md) · [GLOSSARY](../../GLOSSARY.md) · [Исследование валидации и права](../research/03-telegram-legal-tech.md).
Связанные задачи: `BR-782` (схема БД), `BR-785` (общая схема проекта), `BR-809` (каркас Go + PostgreSQL), `BR-810` (гостевой доступ и лимиты), `BR-811` (изучение API магазинов), `BR-814` (админка магазинов и kill-switch).

---

## 1. Контекст и ключевая архитектурная дилемма

Сервис решает главную боль покупателя из [ARD](../ARD.md): быстро понять до оплаты, **сработает ли конкретный промокод в магазине и когда его проверяли**.

При проектировании бэкенда возникает противоречие:

1. **У крупных ритейлеров (Яндекс Лавка, Самокат, Магнит, Пятёрочка Доставка, Ozon и др.) нет открытых API** для проверки применения промокода в корзине.
2. **Часть промоакций зависит от платформы:** код может работать только в мобильном приложении (`app`), только на сайте (`web`) или на сайте исключительно с мобильного устройства (`mobile_web`).
3. **При этом строить сервис только на «живой проверке на каждый запрос» нельзя:**
   - проверка через браузер или мобильное устройство занимает 10–25 секунд и подвержена капчам и лимитам, тогда как продуктовая цель UX (N-01) — **≤ 10 секунд до скопированного кода**;
   - нестабильность или блокировка одного магазина не должна ломать каталог и выдачу остальных офферов;
   - партнёрские сети (Admitad, Adv.Cake) дают легальный базовый каталог, атрибуцию (`erid`) и метаданные офферов без затрат на автоматизацию.

### Принятое решение

Бэкенд строится как **два изолированных сервиса со своими БД** и **комбинированной моделью верификации** (`api`, `cart_test`, `crowd`, `manual` — совпадает с моделью данных фронтенда):

- **Core Service (Go + PostgreSQL)** — публичный продуктовый бэкенд: каталог, поиск, отзывы пользователей, скоринг (`score`), присланные коды, импорт из партнёрских API, админка каталога и оркестрация проверок с TTL-кешем и дедупликацией.
- **Checker Farm Service (Go Control Plane + PostgreSQL + gRPC Runner Nodes)** — отдельный внутренний сервис управления устройствами, браузерными сессиями, прокси и асинхронными проверками промокодов в корзине (без оплаты).

---

## 2. Схемы архитектуры

### 2.1. Core Service (основной бэкенд)

```mermaid
flowchart LR
    subgraph Clients["Входы"]
        FE["Frontend\n(Web)"]
        CatAdm["Админка каталога\n(BR-814)"]
    end

    subgraph Core["Core Service (Go)"]
        subgraph API["HTTP-слой"]
            PubAPI["Public REST API\nкаталог · поиск · отзывы · checks"]
            AdmAPI["Catalog Admin API\nмодерация · видимость · kill-switch"]
            HookIn["Webhook Endpoint\nприём итогов (HMAC)"]
        end

        subgraph Logic["Доменные модули"]
            Catalog["Catalog & Search\nофферы · фильтры · дубли"]
            Score["Guard & Scoring\nBR-810 · лимиты · score 0-100"]
            Orch["Verification Orchestrator\nTTL-кеш · дедупликация · fallback"]
            Ingest["Ingestion & Scheduler\nсинк фидов · cron 24ч"]
        end

        Storage["Storage Layer\n(pgxpool · транзакции)"]

        PubAPI --> Catalog
        PubAPI --> Score
        PubAPI --> Orch
        AdmAPI --> Catalog
        AdmAPI --> Orch
        HookIn --> Orch
        Ingest --> Orch
        Orch --> Score

        Catalog --> Storage
        Score --> Storage
        Orch --> Storage
        Ingest --> Storage
    end

    subgraph External["БД и внешние API"]
        CoreDB[("Core DB (PostgreSQL)\nmerchants · offers · feedback\nsubmissions · check_requests\ncheck_attempts · guest_sessions")]
        Partners["Партнёрские API\nAdmitad · Adv.Cake"]
        FarmOut["Checker Farm\nConsumer REST API"]
    end

    FE -->|"HTTPS / REST"| PubAPI
    CatAdm -->|"Admin REST"| AdmAPI

    Storage <-->|"SQL"| CoreDB
    Ingest -->|"HTTPS / REST"| Partners
    Orch -->|"Internal REST"| FarmOut
    FarmOut -.->|"Webhook (HMAC)"| HookIn
```

### 2.2. Checker Farm Service (ферма проверок)

```mermaid
flowchart TB
    subgraph Callers["Внешние клиенты фермы"]
        CoreIn["Core Service\n(service token)"]
        Ops["Оператор фермы\n(farm:admin)"]
    end

    subgraph CP["Checker Farm Control Plane (Go)"]
        direction TB
        ConsumerAPI["Consumer REST API\nPOST/GET checks · capabilities"]
        AdminAPI["Farm Admin REST API\ndevices · sessions · proxies · debug"]
        Disp["Dispatcher & Pool Manager\nротация · cooldown · circuit breaker"]
        Notifier["Webhook Notifier\nHMAC callback + ретраи"]
        GrpcSrv["gRPC Server\nRegister · Heartbeat · LeaseJob · ReportResult"]
        FarmDB[("Farm DB (PostgreSQL)\ndevices · sessions · proxies\nadapters · farm_jobs · artifacts")]

        ConsumerAPI --> Disp
        AdminAPI --> Disp
        Disp <-->|"SQL"| FarmDB
        Disp --> Notifier
        Disp <--> GrpcSrv
    end

    CoreIn -->|"Internal REST"| ConsumerAPI
    Notifier -.->|"Webhook (HMAC)"| CoreIn
    Ops -->|"Admin REST"| AdminAPI

    subgraph Nodes["Runner Nodes (подключение по gRPC)"]
        direction LR

        subgraph WebNode["Web Runner Node"]
            WebAg["gRPC Agent"] --> PW["Playwright"]
            PW --> DeskWeb["Desktop Web\n(Browser Session)"]
            PW --> MobWeb["Mobile Web\n(Mobile UA / Viewport)"]
        end

        subgraph AndNode["Android Runner Node"]
            AndAg["gRPC Agent"] --> ADB["ADB Bridge"]
            ADB --> Phones["Реальные телефоны (USB)\nUiAutomator2"]
            ADB --> Emus["Android-эмуляторы\nUiAutomator2"]
        end
    end

    GrpcSrv <==>|"gRPC"| WebAg
    GrpcSrv <==>|"gRPC"| AndAg
```

### 2.3. Схема соединения сервисов

```mermaid
flowchart TB
    subgraph L1["Клиенты"]
        Users["Пользователи\n(Frontend Web)"]
        CatAdm["Админ каталога"]
        FarmOps["Оператор фермы"]
    end

    subgraph L2["Сервисы и хранилища"]
        Core["Core Service\n(Go)"]
        CoreDB[("Core DB\nPostgreSQL")]
        Partners["Партнёрские API\nAdmitad · Adv.Cake"]
        FarmCP["Checker Farm\nControl Plane (Go)"]
        FarmDB[("Farm DB\nPostgreSQL")]

        Core <-->|"SQL"| CoreDB
        Core -->|"HTTPS / REST"| Partners
        Core -->|"Internal REST"| FarmCP
        FarmCP -.->|"Webhook (HMAC)"| Core
        FarmCP <-->|"SQL"| FarmDB
    end

    subgraph L3["Ноды агентов проверок"]
        WebN["Web Runner Node\nPlaywright · браузерные сессии"]
        AndN["Android Runner Node\nADB · телефоны + эмуляторы · UiAutomator2"]
    end

    Shops["Магазины (Web / Mobile App)\nтест промокода в корзине без оплаты"]

    Users -->|"HTTPS / REST"| Core
    CatAdm -->|"Admin REST"| Core
    FarmOps -->|"Farm Admin REST"| FarmCP

    FarmCP <==>|"gRPC (mTLS/VPN)"| WebN
    FarmCP <==>|"gRPC (mTLS/VPN)"| AndN

    WebN --> Shops
    AndN --> Shops
```

### 2.4. Сквозной поток проверки промокода

```mermaid
sequenceDiagram
    actor U as Пользователь / Scheduler
    participant C as Core Service
    participant CP as Farm Control Plane
    participant N as Runner Node (gRPC)
    participant T as Browser / Android UiAutomator2

    U->>C: Запрос проверки (merchant, code, platform)
    C->>C: Проверка kill-switch, TTL-кеша и активных дублей
    alt Есть свежий результат в кеше
        C-->>U: Мгновенный ответ из Core DB
    else Нужна проверка на ферме
        C->>CP: REST POST /internal/v1/checks (idempotency_key)
        CP-->>C: 202 Accepted (job_id, status=queued)
        C-->>U: Статус «Проверяем…» (check_request_id)

        N->>CP: gRPC LeaseJob(node_id, idle_devices)
        CP-->>N: FarmJob(merchant, code, session, basket_hint)
        N->>T: Подготовка корзины + ввод промокода (без оплаты)
        T-->>N: Скидка / отказ / капча + cleanup корзины
        N->>CP: gRPC ReportResult(outcome, discount, reason, artifacts)

        CP->>C: Webhook (HMAC) с итогом
        C->>C: Запись check_attempts + пересчёт score
        U->>C: GET /api/checks/{id}
        C-->>U: Итог: applied / rejected / inconclusive
    end
```

---

## 3. Описание систем: зачем добавлены и какие задачи решают

### 3.1. Core Service (Go, модульный монолит)

**Почему выбран модульный монолит, а не набор мелких микросервисов:** каталог, поиск, отзывы, модерация и скоринг работают над одной доменной моделью (`Merchant`, `Offer`, `Submission`, `CheckRequest`) и требуют согласованных транзакций. Модульный монолит на Go (`BR-809`: Viper, `pgxpool`, `golang-migrate`) минимален в эксплуатации, быстро деплоится на `test`/`prod` (`BR-812`) и не плодит сетевые задержки между простыми CRUD-операциями.

| Подсистема | Что делает | Почему добавлена и зачем нужна |
|---|---|---|
| **Public REST API** | Отдаёт каталог магазинов, поиск/подсказки, карточки офферов, принимает отзывы (`Feedback`), присланные коды (`Submission`) и запросы на проверку. | Реализует уже зафиксированный контракт фронтенда; всегда читает витрину из `Core DB` без синхронных походов в магазины, обеспечивая отклик < 100 мс и выполнение UX-цели ≤ 10 с до кода. |
| **Catalog Admin REST API** (`BR-814`) | Модерация присланных кодов, скрытие/возврат и архивация магазинов, включение и отключение проверок по каждому магазину. | Позволяет оперативно отключить проверку сломавшегося магазина (**kill-switch**) или убрать проблемный магазин из выдачи на лету, без нового релиза и с сохранением истории проверок. |
| **Catalog & Search** | Хранение и выборка единой сущности `Offer` (промокоды, акции, бесплатные офферы по ADR-07), фильтрация по условиям и доступности из РФ, проверка дублей при отправке кода. | Сводит разные типы выгод в одну витрину и единый поиск, предотвращает дублирование кодов из краудсорса. |
| **Guard & Scoring Engine** (`BR-810`) | Анонимные гостевые сессии, rate-limiting запросов и отзывов; расчёт `score` (0–100), экспоненциальное затухание от `last_checked_at`, агрегация причин отказов (`fail_reasons`). | По ADR-05 MVP запускается без обязательных аккаунтов (снижает барьер входа и снимает 152-ФЗ на старте), поэтому защита от спама/накрутки и привязка статуса проверки делаются через гостевую сессию. Скоринг объединяет сигналы API, фермы и краудсорса в один понятный показатель доверия. |
| **Ingestion & Scheduler** | Периодический импорт офферов из партнёрских API, отслеживание изменений официальных страниц по `change_hash`, постановка плановых фоновых перепроверок. | Обеспечивает наполнение каталога и свежесть данных (N-02: топ-магазины проверяются не реже раза в 24 ч), автоматически переводя протухшие или изменившиеся офферы в `changed` / `expired` / `ended`. |
| **Verification Orchestrator** | Проверяет kill-switch, TTL-кеш и активные дубликаты (coalescing), выбирает способ проверки (партнёрский API vs ферма), отправляет задания в ферму, принимает HMAC-webhook и выполняет fallback polling зависших задач. | Критически нужен, чтобы 50 пользователей на странице одного магазина не запускали 50 одинаковых проверок на ферме. Изолирует продуктовую логику от сбоев фермы: технический сбой (`inconclusive`) не понижает `score` рабочего промокода. |
| **Storage Layer + Core DB (PostgreSQL)** | Единый слой доступа к данным (`pgxpool`, транзакции, миграции); хранит продуктовую БД (`BR-782`). | Убирает дублирование SQL по модулям и чётко отделяет продуктовые данные от операционных секретов фермы. |

---

### 3.2. Партнёрские API (Admitad, Adv.Cake)

**Почему оставлены рядом с фермой:**
- **Легальность и атрибуция:** официальные фиды дают коды, разрешённые именно для нашей площадки (требование Admitad #80), вместе с данными для рекламной маркировки (`ad_marking` / `erid` по 38-ФЗ).
- **Широкий базовый каталог без затрат на автоматизацию:** позволяют наполнить десятки магазинов сразу на MVP, не дожидаясь написания адаптеров фермы под каждый магазин.
- **Отказоустойчивость:** если ферма временно недоступна или магазин не поддерживает автопроверку, сервис продолжает давать ценность за счёт партнёрских фидов, официальных страниц и отзывов пользователей.

---

### 3.3. Checker Farm Service (отдельный сервис со своей БД)

**Почему ферма вынесена в отдельный сервис со своей БД, а не встроена в Core Service:**
1. **Граница безопасности (изоляция секретов):** ферме нужны cookies/токены тестовых сессий, прокси-пулы и учётные данные устройств. Публичный `Core Service`, принимающий трафик из интернета, физически не имеет доступа к этим данным и к `Farm DB`.
2. **Изоляция отказов и независимый жизненный цикл:** поломка вёрстки магазина, волна капч или утечка памяти в браузерах/эмуляторах не затрагивают стабильность каталога и поиска. Адаптеры магазинов обновляются и выкатываются без редеплоя `Core Service`.
3. **Независимый стек и железо:** `Core Service` остаётся лёгким Go-сервисом на VPS, а ферма может сочетать Go control-plane, Docker-контейнеры Playwright и локальные хосты с USB-телефонами.
4. **Независимость запуска MVP:** `Core Service` общается с фермой через узкий клиентский интерфейс; пока ферма в разработке, основной сервис уже работает с фронтендом (`BR-787`), партнёрскими API и краудсорсом.

| Подсистема Control Plane | Что делает | Почему добавлена и зачем нужна |
|---|---|---|
| **Consumer Internal REST API** | Принимает запросы на проверку (`POST /internal/v1/checks`), отдаёт статус/результат (`GET /internal/v1/checks/{id}`), отмену и список текущих возможностей (`GET /internal/v1/capabilities`). | Принцип минимальных привилегий: `Core Service` получает только токен потребителя (`checks:*`) и умеет запускать/читать проверки, не имея доступа к управлению устройствами, аккаунтами и прокси. Ручка `capabilities` позволяет Core заранее знать, по каким магазинам и платформам сейчас есть живые сессии. |
| **Farm Admin REST API** | Управление устройствами, сессиями, прокси и адаптерами; мягкий вывод из ротации (`draining`), принудительное отключение, просмотр логов и скриншотов падений. | Ферма — живая операционная система, где сессии периодически попадают на капчу/разлогин, а приложения обновляются. Нужен отдельный защищённый контур (`farm:admin`), чтобы оператор мог диагностировать поломки и ротировать устройства без вмешательства в код и без доступа из публичного интернета. |
| **Dispatcher & Pool Manager** | Подбирает свободную здоровую сессию и устройство под `(merchant, platform, customer_type, region)`, управляет очередью, per-merchant rate-limit, cooldown, circuit breaker и lease-таймаутами. | Защищает сессии от массовых банов (при серии капч/ошибок переводит магазин в cooldown) и гарантирует, что при падении ноды задача не зависнет навсегда, а вернётся в очередь по истечении lease. |
| **Webhook Notifier** | Отправляет подписанный (HMAC) HTTP-callback в `Core Service` сразу по завершении проверки, с ретраями при сетевых сбоях. | Убирает лишнюю нагрузку постоянного поллинга со стороны Core и ускоряет доставку результата пользователю; страхуется редким fallback polling в Core на случай рестарта. |
| **gRPC Server** | Внутренний RPC-интерфейс для подключения нод агентов (`RegisterNode`, `Heartbeat`, `LeaseJob`, `ReportResult`). | Выбран вместо REST для слоя нод: поддерживает стабильные долгоживущие соединения и стримы heartbeat, строгую типизацию контрактов (protobuf) и эффективную передачу бинарных артефактов (скриншотов, XML-дампов UI). |
| **Farm DB (PostgreSQL)** | Хранит `devices`, `sessions`, `proxies`, `adapters`, очередь `farm_jobs` и `farm_job_artifacts`. | Полное разделение данных и миграций от `Core DB`; позволяет держать очередь задач фермы на PostgreSQL (`SKIP LOCKED`) без отдельного брокера на раннем этапе. |

---

### 3.4. Runner Nodes (агенты проверок на gRPC)

| Тип ноды | Как устроена | Почему добавлена и зачем нужна |
|---|---|---|
| **Web Runner Node** (`Playwright`: Desktop Web + Mobile Web) | `Node Agent (gRPC)` запускает изолированные браузерные контексты Playwright с профилями cookies/proxy: обычный десктопный и мобильный (mobile User-Agent + viewport). | Самый дешёвый и быстрый способ проверять веб-промокоды и акции вида «на сайте, но только с мобильных устройств». Легко масштабируется в Docker и запускается первым. |
| **Android Runner Node** (`ADB + UiAutomator2`: реальные телефоны + эмуляторы) | `Node Agent (gRPC)` на Linux-хосте управляет подключёнными по USB реальными телефонами и локальными эмуляторами через `ADB` и системный сервер `UiAutomator2` на устройстве. | Закрывает промоакции «только в мобильном приложении» (`app-only`). **Почему host-driven, а не отдельный APK с `AccessibilityService`:** логика адаптеров обновляется на хосте за секунды без пересборки APK; хост надёжно перезапускает зависшие приложения (`force-stop`), снимает скриншоты и следит за батареей; меньше риск детекта включённых Accessibility-сервисов. **Почему и телефоны, и эмуляторы:** протокол `ADB + UiAutomator2` у них одинаковый — сценарии разрабатываются и тестируются в CI на эмуляторах, а магазины со строгой проверкой среды маршрутизируются на физические устройства (`is_physical = true`). |

**Почему не реализуем iOS:** официальная автоматизация сторонних приложений на реальном iPhone (`WebDriverAgent / XCUITest`) платная — требует платного аккаунта Apple Developer ($99/год, иначе подпись истекает каждые 7 дней) и отдельного macOS-хоста. При этом мобильные промоакции в РФ практически всегда доступны и на Android, поэтому проверки `app-only` полностью закрываются `Android Runner Node`.

---

## 4. Контракты взаимодействия и инварианты

### 4.1. Consumer Internal REST API (для `Core Service`)

- `GET /internal/v1/capabilities` — список магазинов, платформ (`web | mobile_web | app`) и профилей (`new | existing`), доступных прямо сейчас (с учётом живых сессий и circuit breaker).
- `POST /internal/v1/checks` — постановка асинхронной проверки:
  - поля: `idempotency_key`, `merchant_slug`, `code`, `platform`, `customer_type`, `region`, `basket_hint`, `priority` (`user_request | scheduled`), `timeout_sec`;
  - ответ: `202 Accepted` + `{ job_id, status: "queued" }`.
- `GET /internal/v1/checks/{job_id}` — статус (`queued | running | completed | failed | cancelled`) и нормализованный результат.
- `POST /internal/v1/checks/{job_id}/cancel` — отмена задачи в очереди.

**Нормализованный исход (`outcome`)** — жёстко разделяет бизнес-ответ магазина и сбой фермы (`BR-782`):
- `applied` — промокод применился (`discount_minor`, `currency`, условия применённой корзины);
- `rejected` — явный отказ магазина (`expired | min_order | first_order_only | wrong_category | invalid`, сырой текст отказа);
- `inconclusive` — проверить не удалось (`captcha | session_banned | needs_reauth | no_healthy_session | timeout | shop_unavailable`). **Не снижает `score` промокода.**

### 4.2. Farm Admin REST API (для оператора фермы)

- `/admin/v1/devices` — список устройств с heartbeat, регистрация, перевод в `active | draining | disabled`.
- `/admin/v1/sessions` — сессии по магазинам (`ready | busy | cooldown | needs_reauth | banned`), добавление/ротация, сброс cooldown.
- `/admin/v1/proxies` — управление пулом прокси и их здоровьем.
- `/admin/v1/adapters/{merchant}` — включение/выключение адаптера, лимиты RPS, сброс circuit breaker, smoke-тест.
- `/admin/v1/jobs` и `/admin/v1/jobs/{job_id}/debug` — журнал запусков, технические ошибки, скриншоты и UI-дампы.

### 4.3. gRPC-контракт `Node Agent ↔ Control Plane`

- `RegisterNode(node_info, devices[])` — регистрация ноды и доступных устройств/слотов (`platform`, `is_physical`, `os_version`, `installed_apps`).
- `Heartbeat(stream)` — периодический статус ноды и устройств (`idle | busy | offline`, батарея/температура для телефонов).
- `LeaseJob(node_id, available_slots[])` — pull-выдача задания с lease-таймаутом.
- `ReportResult(job_id, outcome, discount, reject_reason, session_health, artifacts)` — возврат результата и сигнала о состоянии сессии (`ok | captcha | needs_reauth | banned`).

### 4.4. Жёсткие инварианты безопасности проверок

1. **Никаких оплат и оформлений заказа:** в адаптерах физически отсутствуют шаги подтверждения заказа; к тестовым аккаунтам не привязываются банковские карты.
2. **Обязательный cleanup (`finally`):** после каждой проверки применённый промокод снимается, а корзина приводится в чистое/эталонное состояние.
3. **Запрет автопроверки одноразовых и персональных кодов:** офферы с флагом `personal / one_time` не отправляются на ферму (и не публикуются в каталоге по ADR-02).
4. **Контролируемые обновления приложений на устройствах:** автообновления в Google Play на Android-устройствах фермы отключены, чтобы локаторы адаптеров не ломались внезапно.

---

## 5. Разделение баз данных

Сервисы не обращаются в чужую БД напрямую — обмен происходит только через REST API.

| Core DB (`Core Service`) | Farm DB (`Checker Farm`) |
|---|---|
| `merchants` (видимость, архив, `verification_enabled`, режим проверки) | `devices` и `nodes` (платформа, `is_physical`, heartbeat, статус ротации) |
| `offers`, `offer_history`, `offer_feedbacks` | `sessions` (учётные профили по магазинам, регион, `new/existing`, статус) |
| `submissions` (присланные коды и модерация) | `proxies` (пул и здоровье прокси) |
| `check_requests` и `check_attempts` (`BR-782`) | `adapters` (настройки адаптеров, лимиты RPS, circuit breaker) |
| `guest_sessions` и состояние rate-limit (`BR-810`) | `farm_jobs` (очередь фермы) и `farm_job_artifacts` (скриншоты/дампы) |

---

## 6. Поэтапный план внедрения

1. **Этап 1 — MVP Core Service (разблокировка фронтенда `BR-787`):**
   - поднять `Core Service` (Go + PostgreSQL по `BR-809`), схему БД (`BR-782`), Public REST API под текущие DTO фронтенда, гостевой rate-limit (`BR-810`) и админку магазинов (`BR-814`);
   - подключить импорт партнёрских фидов (Admitad / Adv.Cake) и краудсорс-скоринг;
   - закрыть интеграцию с фермой интерфейсом `FarmClient` (на первом шаге stub/выключено — фронт честно показывает условия из источника и статус «Не удалось проверить»).
2. **Этап 2 — Checker Farm Control Plane + Web Runner Node:**
   - развернуть `Checker Farm Control Plane` (Consumer REST + Admin REST + gRPC Server + `Farm DB`) и `Web Runner Node` (Playwright Desktop + Mobile Web) на той же машине через `localhost`;
   - подключить 1–2 пилотных магазина по результатам `BR-811` и обкатать сквозной цикл `Core → Farm → Webhook → Score`.
3. **Этап 3 — Android Runner Node (`app-only`):**
   - добавить `Android Runner Node` (`ADB + UiAutomator2`) сначала на эмуляторах для разработки и CI, затем подключить физические Android-телефоны на USB-хабе (`is_physical = true`) с управляемым питанием и watchdog.
4. **Этап 4 — Масштабирование нод:**
   - при росте нагрузки вынести ноды на отдельные хосты (локальный мини-ПК с Android-телефонами / дополнительные Playwright-ноды).

---

## 7. Вопросы на согласование с командой

1. **Согласование с [ARD](../ARD.md) (D-06, N-03, ADR-06):** текущая редакция `ARD.md` ограничивает автотесты незалогиненной корзиной с открытым `User-Agent` и выносит их в P2. Запуск боевых авторизованных сессий на ферме нужно зафиксировать отдельным ADR и согласовать с продуктом/тимлидом до реализации адаптеров.
2. **Выбор пилотных магазинов (`BR-811`):** определить первые 1–2 магазина для проверки гипотезы фермы (веб-корзина и/или Android-приложение).
3. **Параметры TTL и лимитов (`BR-810`):** зафиксировать TTL кешированного результата проверки (например, 15–30 минут для горячих промокодов) и квоту on-demand проверок на гостевую сессию.
