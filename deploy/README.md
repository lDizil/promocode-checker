# Выкладка на `test`-стенд (и основа для `prod`)

В каталоге `deploy/` лежит универсальная конфигурация изолированного Docker Compose стека, которую можно запускать в отдельных каталогах на одном или разных VPS (`/opt/promocode-checker/test/`, позже `/opt/promocode-checker/prod/`) со своими `.env`, портами, Docker-сетями и volume PostgreSQL.

## Состав каталога

- [`compose.yaml`](compose.yaml) — сервисы `postgres` (`postgres:18-alpine`, без публикации портов наружу), `migrate` (профиль `migrate`, `/app/migrate up`), `seed` (профиль `seed`, идемпотентный `/app/seed` для базовых магазинов РФ), `ingest` (фоновый импортёр открытых источников `/app/ingest` с интервалом `PROMOCODE_INGEST_INTERVAL`, без публикации портов), `api` (`127.0.0.1:${API_PORT:-18080}:8080`) и `frontend` (`127.0.0.1:${FRONTEND_PORT:-13000}:3000`, `API_ORIGIN=http://api:8080`).
- [`.env.test.example`](.env.test.example) — шаблон серверного `.env` (пароли БД, порты, настройки `ingest` и параметры smoke-проверки).
- [`deploy.sh`](deploy.sh) — скрипт выкладки (`deploy`), ручного отката (`rollback`), проверки (`smoke`) и статуса (`status`). Хранит состояние релизов в `.state/` (`current.env`, `previous.env`, `history.log`).
- [`ssh-gate.sh`](ssh-gate.sh) — root-owned SSH `ForceCommand`-шлюз с жёстким белым списком команд (`deploy`, `rollback`, `smoke`, `status`) и образов (`ghcr.io/ldizil/promocode-checker/{backend,frontend}`).
- [`proxy/nginx.test.conf.example`](proxy/nginx.test.conf.example) и [`proxy/caddy.test.conf.example`](proxy/caddy.test.conf.example) — готовые конфиг-сниппеты для host reverse proxy.
- [`tests/deploy_test.sh`](tests/deploy_test.sh) и [`tests/ssh_gate_test.sh`](tests/ssh_gate_test.sh) — локальные и CI-тесты сценариев выкладки, отката и безопасности шлюза.

## Как устроен деплой, права и откат

1. Workflow [`.github/workflows/deploy-test.yml`](../.github/workflows/deploy-test.yml) запускается вручную из `main` с параметром `ref` (любая ветка, тег или commit SHA).
2. На раннере GitHub собираются Docker-образы `backend` и `frontend` из выбранного `ref` и публикуются в GHCR с тегом `test-<short-sha>` и точным digest (`@sha256:...`).
3. По SSH под непривилегированным пользователем `promocode-deploy` вызывается `ForceCommand`-шлюз [`ssh-gate.sh`](ssh-gate.sh):
   - пользователь `promocode-deploy` **не состоит в группе `docker`** (чтобы исключить эскалацию в root через `docker.sock`);
   - в `sshd` для него отключены shell/TTY, `scp`, `AllowTcpForwarding`, `AllowStreamLocalForwarding`, `PermitTunnel` и `X11Forwarding`;
   - `compose.yaml`, `deploy.sh`, `.env` и `.state/` принадлежат `root:root` (`.env` с правами `600`) — ключ деплоя не может ни прочитать пароль БД, ни подменить Compose-файл;
   - шлюз разрешает **только** `deploy`/`rollback`/`smoke`/`status` и **только** образы из `ghcr.io/ldizil/promocode-checker/{backend,frontend}`.
4. `deploy.sh deploy`:
   - авторизуется в `ghcr.io` временным токеном через stdin во временный изолированный `DOCKER_CONFIG` (удаляется в `trap EXIT` — учётные данные на диске не сохраняются);
   - вытягивает новые образы;
   - убеждается, что `postgres` запущен и `healthy`, запускает миграции (`docker compose --profile migrate run --rm migrate`), а затем идемпотентный сид базовых реальных магазинов РФ (`docker compose --profile seed run --rm seed`, `/app/seed` — добавляет только отсутствующие из 8 приоритетных магазинов и не перезаписывает ручные правки, видимость или `archived_at`);
   - обновляет контейнеры `api`, `ingest` и `frontend` и прогоняет smoke-проверку (`GET /health`, `GET /ready`, `GET /api/v1/merchants`, `GET ${FRONTEND_SMOKE_PATH}` + опционально внешний `PUBLIC_SMOKE_URL`).
5. **Автоматический и ручной откат:** если старт контейнеров или smoke-проверка падают, `deploy.sh` печатает последние логи `api`, `ingest` и `frontend`, возвращает контейнеры на образы из `.state/current.env` **без повторного запуска `migrate` и `seed`** (чтобы откат работал даже на старые образы без `/app/seed`), повторно проверяет доступность и завершается с кодом ошибки `1` (запуск в GitHub Actions помечается красным, но `test`-стенд остаётся рабочим). Если при откате целевой образ не поддерживает `/app/ingest`, скрипт останавливает контейнер `ingest`, чтобы сломанный новый образ не остался запущенным, и завершает откат `api` и `frontend`.
6. **Правило для миграций БД и сида:** при откате `migrate down` и `seed` не выполняются во избежание потери данных и несовместимости со старыми образами; новые SQL-миграции должны быть обратно совместимы с предыдущим релизом (`expand/contract`), а `/app/seed` строго идемпотентен.
7. **Фоновый импорт (`ingest`):** контейнер `ingest` запускает `/app/ingest` с интервалом `PROMOCODE_INGEST_INTERVAL` (по умолчанию `30m`), не публикует портов и отправляет найденные кандидаты в очередь модерации `/admin/submissions` (`promo_submissions`) без автопубликации. Настройки таймаутов, задержки между запросами и опциональные переопределения каналов/страниц задаются в `.env` (см. [`.env.test.example`](.env.test.example)); для фоновой работы `PROMOCODE_INGEST_INTERVAL` должен быть положительной длительностью (например `30m`).

## Первичная подготовка VPS (least privilege)

1. Установить Docker Engine и плагин `docker compose`:
   ```bash
   sudo apt-get update
   sudo apt-get install -y docker.io docker-compose-v2
   ```
2. Создать каталог стенда и конфиги, принадлежащие `root:root`:
   ```bash
   sudo install -d -o root -g root -m 755 /opt/promocode-checker /opt/promocode-checker/test /etc/promocode-checker
   sudo install -o root -g root -m 644 deploy/compose.yaml /opt/promocode-checker/test/compose.yaml
   sudo install -o root -g root -m 755 deploy/deploy.sh /opt/promocode-checker/test/deploy.sh
   sudo install -o root -g root -m 755 deploy/ssh-gate.sh /usr/local/sbin/promocode-test-exec
   ```
   Создать `/opt/promocode-checker/test/.env` из [`.env.test.example`](.env.test.example) (`root:root`, права `600`, надёжный `POSTGRES_PASSWORD`, указать `PUBLIC_SMOKE_URL`) и конфиг шлюза `/etc/promocode-checker/test-gate.conf` (`root:root`, права `644`):
   ```ini
   DEPLOY_DIR=/opt/promocode-checker/test
   DEPLOY_SCRIPT=/opt/promocode-checker/test/deploy.sh
   ALLOWED_IMAGE_PREFIX=ghcr.io/ldizil/promocode-checker
   ```
3. Создать обёртку `/usr/local/sbin/promocode-test-gate` (`root:root`, `755`) и узкое правило `sudoers`:
   ```bash
   sudo tee /usr/local/sbin/promocode-test-gate >/dev/null <<'EOF'
   #!/usr/bin/env bash
   set -euo pipefail
   exec /usr/bin/sudo -n /usr/local/sbin/promocode-test-exec -- "${SSH_ORIGINAL_COMMAND:-}"
   EOF
   sudo chmod 755 /usr/local/sbin/promocode-test-gate

   sudo tee /etc/sudoers.d/promocode-test-deploy >/dev/null <<'EOF'
   Defaults!/usr/local/sbin/promocode-test-exec env_reset
   promocode-deploy ALL=(root) NOPASSWD: /usr/local/sbin/promocode-test-exec
   EOF
   sudo chmod 440 /etc/sudoers.d/promocode-test-deploy
   sudo visudo -cf /etc/sudoers.d/promocode-test-deploy
   ```
4. Создать непривилегированного пользователя `promocode-deploy` (не добавлять в группу `docker`!), положить открытый ключ в `/home/promocode-deploy/.ssh/authorized_keys` с префиксом `restrict ` и закрыть SSH-сессию через `/etc/ssh/sshd_config.d/10-promocode-deploy.conf`:
   ```sshconfig
   AllowUsers promocode-deploy

   Match User promocode-deploy
       AllowTcpForwarding no
       AllowStreamLocalForwarding no
       GatewayPorts no
       PermitTunnel no
       X11Forwarding no
       PermitTTY no
       ForceCommand /usr/local/sbin/promocode-test-gate
   ```
   Проверить `sudo sshd -t` и перезагрузить `sudo systemctl reload ssh`.
5. Настроить DNS (`A`-запись поддомена на IP сервера), получить TLS-сертификат и добавить изолированный vhost из [`proxy/nginx.test.conf.example`](proxy/nginx.test.conf.example) (или [`proxy/caddy.test.conf.example`](proxy/caddy.test.conf.example)), проверив `sudo nginx -t && sudo systemctl reload nginx`.

> **Обновление `compose.yaml` / `deploy.sh` / `ssh-gate.sh`:** выполняется администратором сервера (`root`/`sudo`), тогда как все выкладки веток и откаты проходят автоматически из GitHub Actions под `promocode-deploy`.

## Настройка GitHub Environment `test`

В репозитории **Settings → Environments → `test`** рекомендуется включить **Deployment branches and tags → Selected branches → `main`** (чтобы секреты были недоступны из PR-веток) и добавить:

| Тип | Имя | Описание |
| --- | --- | --- |
| Secret | `VPS_HOST` | IP или хост VPS |
| Secret | `VPS_PORT` | SSH-порт (опционально, по умолчанию `22`) |
| Secret | `VPS_USER` | Пользователь деплоя (`promocode-deploy`) |
| Secret | `VPS_SSH_KEY` | Приватный Ed25519-ключ пользователя деплоя |
| Secret | `VPS_SSH_KNOWN_HOSTS` | Вывод `ssh-keyscan -p <port> <host>` для строгой проверки хоста |
| Variable | `PUBLIC_URL` | Публичный HTTPS-адрес стенда (отображается ссылкой в GitHub Deployments) |
| Variable | `VPS_PLATFORM` | Опционально на уровне репозитория: целевая платформа сборки (по умолчанию `linux/amd64`) |

## Команды управления на сервере

```bash
cd /opt/promocode-checker/test

sudo ./deploy.sh status    # текущая и предыдущая версии, статус контейнеров, история релизов
sudo ./deploy.sh smoke     # повторная проверка /health, /ready, /api/v1/merchants и фронтенда
sudo ./deploy.sh rollback  # ручной откат к предыдущему рабочему образу (.state/previous.env)
```
