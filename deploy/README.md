# Выкладка на `test`-стенд (и основа для `prod`)

В каталоге `deploy/` лежит универсальная конфигурация изолированного Docker Compose стека, которую можно запускать в отдельных каталогах на одном или разных VPS (`/opt/promocode-checker/test/`, позже `/opt/promocode-checker/prod/`) со своими `.env`, портами, Docker-сетями и volume PostgreSQL.

## Состав каталога

- [`compose.yaml`](compose.yaml) — сервисы `postgres` (`postgres:18-alpine`, без публикации портов наружу), `migrate` (профиль `migrate`, `/app/migrate up`), `api` (`127.0.0.1:${API_PORT:-18080}:8080`) и `frontend` (`127.0.0.1:${FRONTEND_PORT:-13000}:3000`, `API_ORIGIN=http://api:8080`).
- [`.env.test.example`](.env.test.example) — шаблон серверного `.env` (пароли БД, порты, параметры smoke-проверки).
- [`deploy.sh`](deploy.sh) — скрипт выкладки (`deploy`), ручного отката (`rollback`), проверки (`smoke`) и статуса (`status`). Хранит состояние релизов в `.state/` (`current.env`, `previous.env`, `history.log`).
- [`proxy/nginx.test.conf.example`](proxy/nginx.test.conf.example) и [`proxy/caddy.test.conf.example`](proxy/caddy.test.conf.example) — готовые конфиг-сниппеты для host reverse proxy.
- [`tests/deploy_test.sh`](tests/deploy_test.sh) — локальные и CI-тесты сценариев выкладки и отката.

## Как устроен деплой и откат

1. Workflow [`.github/workflows/deploy-test.yml`](../.github/workflows/deploy-test.yml) запускается вручную из `main` с параметром `ref` (любая ветка, тег или commit SHA).
2. На раннере GitHub собираются Docker-образы `backend` и `frontend` из выбранного `ref` и публикуются в GHCR с тегом `test-<short-sha>` и точным digest (`@sha256:...`).
3. По SSH в `${DEPLOY_DIR}` обновляются `compose.yaml` и `deploy.sh` (серверный `.env` не перезаписывается).
4. `deploy.sh deploy`:
   - авторизуется в `ghcr.io` временным токеном через stdin (с обязательным `docker logout` в `trap EXIT` — секрет на диске не сохраняется);
   - вытягивает новые образы;
   - убеждается, что `postgres` запущен и `healthy`, затем запускает миграции (`docker compose --profile migrate run --rm migrate`);
   - обновляет контейнеры `api` и `frontend` и прогоняет smoke-проверку (`GET /health`, `GET /ready`, `GET /api/v1/merchants`, `GET ${FRONTEND_SMOKE_PATH}` + опционально внешний `PUBLIC_SMOKE_URL`).
5. **Автоматический откат:** если старт контейнеров или smoke-проверка падают, `deploy.sh` печатает последние логи `api` и `frontend`, возвращает контейнеры на образы из `.state/current.env` (без повторного `migrate`), повторно проверяет доступность и завершается с кодом ошибки `1` (запуск в GitHub Actions помечается красным, но `test`-стенд остаётся рабочим).
6. **Правило для миграций БД:** при откате `migrate down` не выполняется во избежание потери данных; новые SQL-миграции должны быть обратно совместимы с предыдущим релизом (`expand/contract`).

## Первичная подготовка VPS

1. Установить Docker Engine и плагин `docker compose`:
   ```bash
   sudo apt-get update
   sudo apt-get install -y docker.io docker-compose-v2
   ```
2. Создать отдельного непривилегированного пользователя для деплоя (без `sudo`) и каталог стенда:
   ```bash
   sudo useradd --create-home --shell /bin/bash promocode-deploy
   sudo usermod -aG docker promocode-deploy
   sudo install -d -o promocode-deploy -g promocode-deploy -m 750 /opt/promocode-checker/test
   ```
   Добавить открытый SSH-ключ деплоя в `/home/promocode-deploy/.ssh/authorized_keys` (права `700`/`600`) и при наличии `AllowUsers` в `/etc/ssh/sshd_config*` разрешить вход `promocode-deploy`.
3. Создать `/opt/promocode-checker/test/.env` из [`.env.test.example`](.env.test.example), задать надёжный `POSTGRES_PASSWORD` (права `600`, владелец `promocode-deploy`) и указать `PUBLIC_SMOKE_URL`.
4. Настроить DNS (`A`-запись поддомена на IP сервера), получить TLS-сертификат и добавить изолированный vhost из [`proxy/nginx.test.conf.example`](proxy/nginx.test.conf.example) (или [`proxy/caddy.test.conf.example`](proxy/caddy.test.conf.example)), проверив `sudo nginx -t && sudo systemctl reload nginx`.

## Настройка GitHub Environment `test`

В репозитории **Settings → Environments → `test`**:

| Тип | Имя | Описание |
| --- | --- | --- |
| Secret | `VPS_HOST` | IP или хост VPS |
| Secret | `VPS_PORT` | SSH-порт (опционально, по умолчанию `22`) |
| Secret | `VPS_USER` | Пользователь деплоя (например, `promocode-deploy`) |
| Secret | `VPS_SSH_KEY` | Приватный Ed25519-ключ пользователя деплоя |
| Secret | `VPS_SSH_KNOWN_HOSTS` | Вывод `ssh-keyscan -p <port> <host>` для строгой проверки хоста |
| Variable | `DEPLOY_DIR` | Каталог стека на VPS (по умолчанию `/opt/promocode-checker/test`) |
| Variable | `PUBLIC_URL` | Публичный HTTPS-адрес стенда (отображается ссылкой в GitHub Deployments) |
| Variable | `VPS_PLATFORM` | Опционально на уровне репозитория: целевая платформа сборки (по умолчанию `linux/amd64`) |

## Команды управления на сервере

```bash
cd /opt/promocode-checker/test

./deploy.sh status    # текущая и предыдущая версии, статус контейнеров, история релизов
./deploy.sh smoke     # повторная проверка /health, /ready, /api/v1/merchants и фронтенда
./deploy.sh rollback  # ручной откат к предыдущему рабочему образу (.state/previous.env)
```
