# Backend

Каркас Go API с подключением к PostgreSQL. `GET /health` проверяет, работает ли HTTP-сервер; `GET /ready` возвращает `503`, если PostgreSQL недоступен.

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

## Тесты и линтер

Из `backend/`:

```sh
go test -race ./...
golangci-lint run ./...
```

Unit-тесты не требуют запущенной базы. Для интеграционных тестов миграций и PostgreSQL задайте `PROMOCODE_TEST_DATABASE_URL` на пустую тестовую БД (в CI поднимается отдельный сервис `postgres:18-alpine`).

Проверка версии собранных бинарников: `go run ./cmd/api --version` и `go run ./cmd/migrate --version`.
