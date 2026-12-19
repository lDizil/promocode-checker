# Checker Farm Web Runner Node (`farm/runners/web`)

Playwright-раннер (`Desktop Web` + `Mobile Web`) и gRPC-агент для `Checker Farm Control Plane` ([ADR-09](../../../docs/backend/adr/ADR-09-checker-farm-test-sessions.md), [`runner.proto`](../../proto/farm/v1/runner.proto)).

## Возможности и инварианты безопасности

- **Изолированный `BrowserContext` на каждое задание:** отдельные профили `web` (`1366x900`, Desktop Chrome UA, `ru-RU`, `Europe/Moscow`) и `mobile_web` (`390x844`, `isMobile: true`, `hasTouch: true`, Mobile Chrome UA), загрузка Playwright `storageState` и опционального прокси, гарантированное закрытие контекста в `finally`.
- **Защита от оплаты и оформления заказа (`PaymentGuard`):** до любой навигации на контекст вешается `context.route('**/*', ...)`, блокирующий платёжные шлюзы (`yookassa`, `sberpay`, `pay.yandex`, `trust.yandex`, `sberbank.ru/payment`, `tinkoff/tbank`, `mirpay`, `sbp`) и мутирующие маршруты создания/подтверждения заказа (`/order/create`, `/orders/create`, `/checkout/complete`, `/checkout/confirm`, `/checkout/pay` и др.), пропуская операции корзины и промокодов.
- **Обязательный cleanup в `finally`:** после каждой проверки адаптер снимает применённый промокод и очищает добавленные тестовые товары.
- **Нулевое логирование секретов:** `FARM_NODE_TOKEN`, `auth_state_json`, cookies и учётные данные `proxy_url` редактируются в структурированных JSON-логах и текстовых артефактах.
- **Семафор браузеров (`FARM_MAX_CONCURRENT_BROWSERS=1`):** позволяет рекламировать оба слота (`web-1` и `mobile-web-1`) на VPS с ограниченной RAM (`exit-1`), запуская одновременно не более `N` экземпляров Chromium.
- **Пилотные адаптеры:**
  - `yandex-lavka` ([`src/adapters/yandexLavka.ts`](src/adapters/yandexLavka.ts)) — пропуск исключённых категорий §1.8, сборка эталонной корзины, XHR + DOM проверка, детект SmartCaptcha / разлогина Яндекс ID / 5xx;
  - `kuper` ([`src/adapters/kuper.ts`](src/adapters/kuper.ts)) — ожидание/детект JS-челленджа ServicePipe (`/exhkqyad`), проверка авторизации (телефон / Сбер ID), XHR + DOM проверка, cleanup в `finally`.
- **Артефакты при `inconclusive`:** PNG-скриншот (с автоматическим сжатием строго ниже лимита Control Plane 5 MiB) и отредактированный текстовый лог.

## Переменные окружения

Обязательные:

- `FARM_NODE_TOKEN` — токен ноды, передаваемый в gRPC-метаданных `x-farm-node-token` (никогда не логируется).

Опциональные:

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `FARM_GRPC_ADDR` | `127.0.0.1:9090` | Адрес gRPC Control Plane |
| `FARM_GRPC_TLS_ENABLED` | `false` | Включить TLS для gRPC |
| `FARM_GRPC_CA_CERT_PATH` | — | Путь к CA-сертификату при TLS |
| `FARM_GRPC_CLIENT_CERT_PATH` | — | Клиентский сертификат для mTLS |
| `FARM_GRPC_CLIENT_KEY_PATH` | — | Приватный ключ клиента для mTLS |
| `FARM_NODE_NAME` | `web-runner-<hostname>` | Уникальное имя ноды |
| `FARM_NODE_VERSION` | `0.1.0` | Версия раннера |
| `FARM_WEB_SLOTS` | `1` | Количество пар слотов на платформу |
| `FARM_WEB_PLATFORMS` | `web,mobile_web` | Рекламируемые платформы (`web`, `mobile_web`) |
| `FARM_MAX_CONCURRENT_BROWSERS` | `1` | Максимум одновременно исполняемых заданий в Chromium |
| `FARM_POLL_INTERVAL_MS` | `2000` | Интервал опроса `LeaseJob` |
| `FARM_HEADLESS` | `true` | Headless-режим Chromium |
| `FARM_CHROME_ARGS` | `--disable-dev-shm-usage` | Доп. аргументы Chromium (`--disable-dev-shm-usage` добавляется всегда) |
| `FARM_PROTO_PATH` | автопоиск `runner.proto` | Явный путь к `farm/proto/farm/v1/runner.proto` |
| `FARM_ADAPTER_OVERRIDES_JSON` | `{}` | JSON-переопределения URL адаптеров (для локальных fixture-серверов/тестов) |
| `FARM_SHUTDOWN_TIMEOUT_MS` | `15000` | Таймаут graceful shutdown для завершения активного задания |
| `FARM_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

## Локальный запуск и тесты

```bash
cd farm/runners/web
npm ci
npx playwright install chromium

npm run typecheck
npm run lint
npm test
npm run build
```

Локальный запуск против Control Plane:

```bash
FARM_GRPC_ADDR="127.0.0.1:9090" \
FARM_NODE_TOKEN="<node-token>" \
FARM_NODE_NAME="web-runner-local" \
npm run dev
```

### Подключение удалённого Mac-раннера к Control Plane на VPS (3 шага)

Если Control Plane развёрнут на VPS (`deploy/compose.yaml`, профиль `farm`), его порты `18090` (HTTP Admin/Health) и `19090` (gRPC) привязаны строго к `127.0.0.1` на сервере. Запуск Web Runner Node на Mac (с домашнего / residential IP) позволяет обходить datacenter-блокировки и проходить пилотную проверку в 3 шага.

> **Важно:** используйте операторскую SSH-учётку с разрешённым `AllowTcpForwarding` (у CI-пользователя `promocode-deploy` форвардинг отключён по принципу наименьших привилегий).

#### Шаг 1. Открыть SSH-туннель

В отдельном терминале запустите [`scripts/tunnel.sh`](scripts/tunnel.sh) — он пробросит локальные `127.0.0.1:19090` (gRPC) и `127.0.0.1:18090` (HTTP Admin API) с `ExitOnForwardFailure=yes` и `ServerAliveInterval=30`:

```bash
cd farm/runners/web
VPS_HOST="<vps-host>" \
VPS_USER="<ssh-user>" \
SSH_KEY="$HOME/.ssh/id_ed25519" \
./scripts/tunnel.sh
```

При необходимости порты переопределяются через `VPS_PORT`, `LOCAL_GRPC_PORT`/`REMOTE_GRPC_PORT` и `LOCAL_HTTP_PORT`/`REMOTE_HTTP_PORT` (см. `./scripts/tunnel.sh --help`). Проверить туннель можно командой `curl -fsS http://127.0.0.1:18090/ready`.

#### Шаг 2. Захватить и загрузить реальные тестовые сессии (`capture-session --upload`)

Во втором терминале войдите в выделенный тестовый аккаунт (**без привязанных банковских карт и СБП!**) и загрузите зашифрованную сессию прямо в `Farm Control Plane` через проброшенный `http://127.0.0.1:18090`:

```bash
cd farm/runners/web

# Яндекс Лавка (Desktop Web)
FARM_ADMIN_TOKEN="<farm-admin-token>" \
npm run capture-session -- \
  --merchant=yandex-lavka \
  --label=lavka-main \
  --platform=web \
  --customer-type=existing \
  --region=RU-MOW \
  --upload \
  --admin-url=http://127.0.0.1:18090

# Купер (Mobile Web)
FARM_ADMIN_TOKEN="<farm-admin-token>" \
npm run capture-session -- \
  --merchant=kuper \
  --label=kuper-mobile-1 \
  --platform=mobile_web \
  --customer-type=existing \
  --region=RU-MOW \
  --upload \
  --admin-url=http://127.0.0.1:18090
```

#### Шаг 3. Запустить локальный Web Runner на Mac (residential IP)

В том же (или третьем) терминале подключите раннер к проброшенному gRPC Control Plane:

```bash
cd farm/runners/web
FARM_GRPC_ADDR="127.0.0.1:19090" \
FARM_NODE_TOKEN="<farm-node-token>" \
FARM_NODE_NAME="mac-web-runner-1" \
FARM_WEB_SLOTS=1 \
FARM_MAX_CONCURRENT_BROWSERS=1 \
npm run dev
```

После регистрации ноды (`RegisterNode` + `Heartbeat`) админка `/admin/offers` и публичная страница `/check` сразу увидят доступные магазины и начнут выполнять живые проверки через ваш локальный браузер.

## Захват реальной тестовой сессии (`capture-session`)

Утилита открывает видимый Chromium (`headless: false`) с нужным профилем (`web` или `mobile_web`) и активным `PaymentGuard`, позволяет оператору вручную войти в выделенный тестовый аккаунт (**без привязанных банковских карт и СБП!**), задать адрес доставки и сохранить `storageState` в локальный gitignored-файл либо напрямую загрузить его в `Farm Admin REST API` (где он шифруется AES-256-GCM в `Farm DB`).

```bash
# 1. Сохранить сессию Яндекс Лавки (Desktop Web) локально в ./sessions/
npm run capture-session -- \
  --merchant=yandex-lavka \
  --label=lavka-main \
  --platform=web \
  --customer-type=existing \
  --region=RU-MOW

# 2. Захватить и сразу загрузить сессию Купера (Mobile Web) в Farm Control Plane
FARM_ADMIN_TOKEN="<farm-admin-token>" \
npm run capture-session -- \
  --merchant=kuper \
  --label=kuper-mobile-1 \
  --platform=mobile_web \
  --customer-type=existing \
  --region=RU-MOW \
  --upload \
  --admin-url=http://127.0.0.1:8090

# 3. Переавторизовать (ротировать) существующую сессию в статусе needs_reauth
FARM_ADMIN_TOKEN="<farm-admin-token>" \
npm run capture-session -- \
  --merchant=yandex-lavka \
  --session-id=<session-uuid> \
  --platform=web \
  --upload \
  --admin-url=http://127.0.0.1:8090
```

Cookies и токены **никогда** не выводятся в stdout; локальные файлы сохраняются с правами `0600` в gitignored-каталоге `sessions/`.

## Сборка Docker-образа

Контекст сборки — каталог `farm/` (чтобы образ получил единый контракт `proto/farm/v1/runner.proto`):

```bash
docker build \
  -f farm/runners/web/Dockerfile \
  -t promocode-farm-web-runner:dev \
  farm
```
