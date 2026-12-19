# Checker Farm Control Plane (`farm/`)

Изолированный Go-сервис управления фермой проверок промокодов ([архитектура](../docs/backend/ARCHITECTURE.md), [ADR-09](../docs/backend/adr/ADR-09-checker-farm-test-sessions.md)).

Модуль `github.com/lDizil/promocode-checker/farm` полностью изолирован от `backend/` (Core Service) и использует отдельную БД `Farm DB` (PostgreSQL).

## Подсистемы

- **Farm DB + Goose миграции (`migrations/`, `cmd/migrate`)** — таблицы `nodes`, `devices`, `proxies`, `adapters` (с начальными пилотными адаптерами `yandex-lavka` и `kuper`), `sessions`, `farm_jobs`, `farm_job_artifacts`.
- **Шифрование секретов (`internal/crypto`)** — AES-256-GCM для `sessions.auth_state_encrypted` и `proxies.auth_encrypted`. Ключ передаётся только через переменную окружения `FARM_SESSION_ENCRYPTION_KEY` (32 байта в base64 или 64 hex-символа). Открытый `auth_state` и пароли прокси никогда не возвращаются через REST и не пишутся в логи; расшифровка выполняется только при выдаче lease аутентифицированной ноде по gRPC.
- **Consumer Internal REST API (`/internal/v1/*`)** — авторизация `Authorization: Bearer <FARM_CONSUMER_TOKEN>`:
  - `GET /internal/v1/capabilities`
  - `POST /internal/v1/checks` (`202 Accepted`, идемпотентность по `idempotency_key`)
  - `GET /internal/v1/checks/{job_id}`
  - `POST /internal/v1/checks/{job_id}/cancel`
- **Farm Admin REST API (`/admin/v1/*`)** — авторизация `Authorization: Bearer <FARM_ADMIN_TOKEN>`:
  - `GET /admin/v1/nodes`, `PATCH /admin/v1/nodes/{id}`
  - `GET /admin/v1/devices`, `PATCH /admin/v1/devices/{id}`
  - `GET /admin/v1/sessions`, `POST /admin/v1/sessions`, `PATCH /admin/v1/sessions/{id}`, `DELETE /admin/v1/sessions/{id}`
  - `GET /admin/v1/proxies`, `POST /admin/v1/proxies`, `PATCH /admin/v1/proxies/{id}`, `DELETE /admin/v1/proxies/{id}`
  - `GET /admin/v1/adapters`, `PUT /admin/v1/adapters/{merchant_slug}`, `POST /admin/v1/adapters/{merchant_slug}/reset-circuit`
  - `GET /admin/v1/jobs`, `GET /admin/v1/jobs/{job_id}/debug`, `GET /admin/v1/jobs/{job_id}/artifacts/{artifact_id}`
- **Health / Readiness**: `GET /health`, `GET /ready`.
- **Dispatcher, Pool Manager & Background Reaper (`internal/dispatcher`)** — транзакционный подбор заданий по приоритету (`admin > user_request > scheduled`), per-merchant `max_rps`, подбор здоровой сессии по региону и `last_used_at`, circuit breaker (`closed → open → half_open`), возврат истёкших lease, снятие cooldown и перевод неактивных нод в `offline`.
- **gRPC Server (`proto/farm/v1/runner.proto`, `internal/grpcserver`)** — `RegisterNode`, двунаправленный стрим `Heartbeat`, `LeaseJob`, `ReportResult` с проверкой токена `x-farm-node-token` и опциональным TLS/mTLS.
- **Web Runner Node (`runners/web/`, TypeScript + Node 22 + Playwright)** — gRPC-агент с семафором браузеров (`FARM_MAX_CONCURRENT_BROWSERS=1`), изолированными `BrowserContext` (`web` и `mobile_web`), защитным блокировщиком оплаты `PaymentGuard`, двумя пилотными веб-адаптерами (`yandex-lavka`, `kuper`) с cleanup в `finally`, захватом скриншотов при `inconclusive`, CLI захвата тестовых сессий `capture-session`, `Dockerfile` и CI `.github/workflows/farm-web-runner.yml` (подробнее — [`runners/web/README.md`](runners/web/README.md)).

## Переменные окружения

Обязательные для `cmd/control-plane`:

- `FARM_DATABASE_URL` — строка подключения к PostgreSQL (`Farm DB`);
- `FARM_SESSION_ENCRYPTION_KEY` — 32-байтный ключ AES-256 (base64 или 64 hex-символа);
- `FARM_CONSUMER_TOKEN` — Bearer-токен для Core Service (≥ 32 символов);
- `FARM_ADMIN_TOKEN` — Bearer-токен для операторов фермы (≥ 32 символов);
- `FARM_NODE_TOKEN` — токен Runner Nodes в gRPC-метаданных `x-farm-node-token` (≥ 32 символов).

Опциональные (перекрывают `config.yaml`):

- `FARM_CONFIG_PATH` (по умолчанию `config.yaml`)
- `FARM_HTTP_ADDR` (по умолчанию `127.0.0.1:8090`)
- `FARM_GRPC_ADDR` (по умолчанию `127.0.0.1:9090`)
- `FARM_GRPC_TLS_CERT_FILE`, `FARM_GRPC_TLS_KEY_FILE`, `FARM_GRPC_TLS_CLIENT_CA_FILE` (TLS / mTLS для gRPC)
- `FARM_REAPER_INTERVAL` (`10s`), `FARM_NODE_HEARTBEAT_TTL` (`45s`), `FARM_LEASE_GRACE_PERIOD` (`15s`), `FARM_EXPIRED_SESSION_COOLDOWN` (`60s`)

## Локальный запуск и проверка

```bash
# Применить миграции
FARM_DATABASE_URL="postgres://promocode:pass@127.0.0.1:5433/farm?sslmode=disable" \
  go run ./cmd/migrate up

# Запустить все unit + PostgreSQL integration + E2E тесты
FARM_TEST_DATABASE_URL="postgres://promocode:pass@127.0.0.1:5433/farm?sslmode=disable" \
  go test -race -count=1 ./...

# Линтер
golangci-lint run --config=.golangci.yml ./...
```

## Генерация Protobuf и gRPC

Из каталога `farm/` (требуются `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc`):

```bash
protoc -I proto \
  --go_out=gen --go_opt=paths=source_relative \
  --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
  proto/farm/v1/runner.proto
```
