# Backend

Каркас Go API с подключением к PostgreSQL. `GET /health` проверяет, работает ли HTTP-сервер; `GET /ready` возвращает `503`, если PostgreSQL или обязательная схема/колонки недоступны.

## Запуск локально

Из корня проекта:

```sh
test -f .env || cp compose.local.example .env
docker compose --profile backend up -d --wait --build
curl http://127.0.0.1:8080/health
curl http://127.0.0.1:8080/ready
```

Compose запускает API после проверки PostgreSQL. По умолчанию API доступен на `127.0.0.1:8080`, а PostgreSQL — на `127.0.0.1:5433`. При необходимости поменяйте `API_PORT` или `POSTGRES_PORT` в `.env`. Данные базы сохраняются в томе при остановке через `docker compose --profile backend down` без `-v`.

Для запуска только PostgreSQL: `docker compose up -d --wait postgres`. Из `backend/` можно запустить API без контейнера (Go 1.26+); пример для параметров из [`compose.local.example`](../compose.local.example):

```sh
export PROMOCODE_DATABASE_URL="postgres://promocode:local_dev_only_change_me@127.0.0.1:5433/promocode_checker?sslmode=disable"
go run ./cmd/api
```

Обычные настройки хранятся в [`config.yaml`](config.yaml); их можно переопределить переменными `PROMOCODE_HTTP_ADDR`, `PROMOCODE_DB_MAX_CONNS`, `PROMOCODE_STARTUP_TIMEOUT` и `PROMOCODE_SHUTDOWN_TIMEOUT`. Для другого файла используйте `PROMOCODE_CONFIG_PATH`. Подключение задаётся через `PROMOCODE_DATABASE_URL` или переменные `PG*`.

## Аутентификация, RBAC и админка магазинов

Защищённые ручки используют `Authorization: Bearer <token>` и поддерживают два секрета (оба читаются **только** из переменных окружения, игнорируются в `config.yaml` и должны быть длиной от 32 байт; если оба пусты, все защищённые ручки возвращают `401`):

- `PROMOCODE_AUTH_TOKEN_SECRET` — ключ подписи HS256 JWT (`sub`, `exp`, опционально `nbf`/`iat`). Роль (`editor` или `admin`) читается из таблицы `users` в PostgreSQL на каждый запрос, поэтому смена прав применяется немедленно без рестарта.
- `PROMOCODE_CATALOG_WRITE_TOKEN` — обратно совместимый локальный/break-glass токен с правами `admin` (проверяется до разбора JWT).

Разделение прав:

- `editor` и `admin` (`StaffBearer`): `PATCH /api/v1/merchants/{id}`, `PATCH /api/v1/promocodes/{id}`.
- Только `admin` (`AdminBearer`; `editor` и неизвестный `sub` получают `403`, аноним/невалидный токен — `401`):
  - `DELETE /api/v1/merchants/{id}`, `DELETE /api/v1/promocodes/{id}`;
  - `GET /api/v1/admin/merchants` (фильтры `status=visible|hidden|archived`, `verification_enabled=true|false`, `search`, пагинация `limit`/`offset`);
  - `GET /api/v1/admin/merchants/{id}` (локальные и эффективные флаги, `archived_at`, счётчики `promo_code_count` и `promo_check_count`);
  - `PUT /api/v1/admin/merchants/{id}/visibility` (`{"visible": true|false}`) — скрыть/вернуть магазин и его промокоды в каталоге и поиске;
  - `PUT /api/v1/admin/merchants/{id}/verification` (`{"enabled": true|false}`) — временно отключить/возобновить проверку промокодов (`auto_check`) без скрытия магазина и без изменения настройки кнопки `check_button` (публичный каталог отдаёт `verification_enabled: false` и `verification_message: "Проверка временно недоступна"`, а БД блокирует новые `api`-задания);
  - `POST /api/v1/admin/merchants/{id}/archive` — перевести магазин в архив с сохранением истории проверок (последующие мутации магазина возвращают `409 Conflict`).

## Миграции, кодогенерация, тесты и линтер

Из `backend/`:

```sh
go run ./cmd/migrate up
go test -race -count=1 ./...
golangci-lint run --config=.golangci.yml ./...
```

Регенерация кода после изменения `api/openapi.yaml`, `internal/storage/postgres/*.sql` или интерфейсов `internal/catalog`:

```sh
go run github.com/ogen-go/ogen/cmd/ogen@v1.27.0 --config api/.ogen.yaml --target internal/httpapi/oas --package oas --clean api/openapi.yaml
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
go run github.com/vektra/mockery/v3@v3.9.2
```

Unit-тесты не требуют запущенной базы. Для интеграционных тестов миграций и PostgreSQL задайте `PROMOCODE_TEST_DATABASE_URL` на пустую мигрированную тестовую БД (в CI поднимается отдельный сервис `postgres:18-alpine`).

Проверка версии собранных бинарников: `go run ./cmd/api --version` и `go run ./cmd/migrate --version`.
