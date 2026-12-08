# PromoCode Checker

[![Backend CI](https://github.com/lDizil/promocode-checker/actions/workflows/backend.yml/badge.svg)](https://github.com/lDizil/promocode-checker/actions/workflows/backend.yml)
[![Frontend CI](https://github.com/lDizil/promocode-checker/actions/workflows/frontend.yml/badge.svg)](https://github.com/lDizil/promocode-checker/actions/workflows/frontend.yml)
[![GitHub Pages](https://github.com/lDizil/promocode-checker/actions/workflows/pages.yml/badge.svg)](https://github.com/lDizil/promocode-checker/actions/workflows/pages.yml)
[![Docker Images](https://github.com/lDizil/promocode-checker/actions/workflows/images.yml/badge.svg)](https://github.com/lDizil/promocode-checker/actions/workflows/images.yml)
[![Deploy Test](https://github.com/lDizil/promocode-checker/actions/workflows/deploy-test.yml/badge.svg)](https://github.com/lDizil/promocode-checker/actions/workflows/deploy-test.yml)
[![Release](https://github.com/lDizil/promocode-checker/actions/workflows/release.yml/badge.svg)](https://github.com/lDizil/promocode-checker/actions/workflows/release.yml)

[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](backend/go.mod)
[![Node 24](https://img.shields.io/badge/Node-24-339933?logo=nodedotjs&logoColor=white)](frontend/.nvmrc)
[![Mock UI](https://img.shields.io/badge/Demo-Mock%20UI-6C47FF?logo=githubpages&logoColor=white)](https://ldizil.github.io/promocode-checker/)
[![Storybook](https://img.shields.io/badge/Storybook-UI%20Kit-FF4785?logo=storybook&logoColor=white)](https://ldizil.github.io/promocode-checker/storybook/)
[![GHCR](https://img.shields.io/badge/GHCR-Images-2496ED?logo=docker&logoColor=white)](https://github.com/lDizil?tab=packages&repo_name=promocode-checker)
[![Releases](https://img.shields.io/badge/GitHub-Releases-181717?logo=github&logoColor=white)](https://github.com/lDizil/promocode-checker/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Учебный сервис для поиска и проверки промокодов.

## Идея

Пользователь выбирает поддерживаемый сервис, задаёт параметры покупки и получает актуальные промокоды с понятными условиями. Также можно ввести свой код и проверить, работает ли он для выбранной корзины.

## MVP

- выбор одного поддерживаемого сервиса;
- поиск промокодов по товару или категории и сумме корзины;
- ручная проверка своего промокода;
- результат проверки: статус, скидка, ограничения и время проверки;
- проверка на контролируемых тестовых аккаунтах без пользовательских паролей, cookies и сессий.

Нейросеть можно использовать для разбора и объяснения условий промокода. Финальный статус «работает» подтверждается фактической проверкой корзины.

## Структура

```text
frontend/  — клиентское приложение (TanStack Start, React 19, MSW, Storybook)
backend/   — Go API, миграции Core DB и проверка кодов
deploy/    — Docker Compose, скрипт выкладки/отката и шаблоны reverse proxy для стендов
docs/      — продуктовые и архитектурные материалы
```

Запуск Go API и PostgreSQL описан в [backend/README.md](backend/README.md), фронтенда — в [frontend/README.md](frontend/README.md).

## CI/CD, демо и релизы

| Workflow | Назначение |
| --- | --- |
| [`backend.yml`](.github/workflows/backend.yml) | `golangci-lint` ([`.golangci.yml`](backend/.golangci.yml)), `go build`, миграции и `go test -race` с `postgres:18-alpine`, smoke-test `/health` и `/ready`, валидация Compose и сборка `backend/Dockerfile` |
| [`frontend.yml`](.github/workflows/frontend.yml) | Сборка SSR, `tsc`, `oxlint` (FEOD), `lint:tokens`, `oxfmt`, unit-тесты, Storybook и Playwright UI-проверка |
| [`pages.yml`](.github/workflows/pages.yml) | Сборка и публикация на GitHub Pages статического тестового UI с MSW-моками (`/`) и Storybook (`/storybook/`) |
| [`images.yml`](.github/workflows/images.yml) | Проверка Dockerfiles на PR и публикация multi-arch образов (`linux/amd64`, `linux/arm64`) в GHCR на `push` в `main` |
| [`deploy-test.yml`](.github/workflows/deploy-test.yml) | Ручная выкладка выбранной ветки на `test`-стенд с миграциями, smoke-проверкой, автооткатом при сбое и ручным откатом |
| [`deploy-check.yml`](.github/workflows/deploy-check.yml) | Валидация `deploy/compose.yaml`, `shellcheck` и автоматические тесты сценариев выкладки/отката `deploy/deploy.sh` |
| [`release.yml`](.github/workflows/release.yml) | Полный цикл SemVer-релиза: проверки backend + frontend, публикация версионированных образов в GHCR, сборка Go-архивов с `checksums.txt` и создание GitHub Release |

### Контейнеры (GHCR)

- `ghcr.io/ldizil/promocode-checker/backend` (`:main`, `:vX.Y.Z`, `:X.Y`, `:latest`, `:sha-<short>`)
- `ghcr.io/ldizil/promocode-checker/frontend` (`:main`, `:vX.Y.Z`, `:X.Y`, `:latest`, `:sha-<short>`)

### GitHub Pages (Mock UI + Storybook)

Для включения публикации достаточно один раз выставить в репозитории **Settings → Pages → Build and deployment → Source: GitHub Actions**. Локально бандл собирается командой `pnpm build:pages` в `frontend/` (`frontend/dist-pages/`).

### Тестовый стенд (`test`)

- **Где запустить и как выбрать ветку:** открыть **Actions → deploy-test → Run workflow**, оставить `Use workflow from: Branch: main`, указать нужную ветку, тег или SHA в поле **`ref`** (по умолчанию `main`), выбрать `action: deploy` и нажать **Run workflow**.
- **Проверка и автооткат:** после сборки образов в GHCR и миграций скрипт [`deploy/deploy.sh`](deploy/deploy.sh) проверяет `/health`, `/ready`, `/api/v1/merchants` и SSR-ответ фронтенда. Если проверка не проходит, стенд автоматически возвращается на последний рабочий образ `test`.
- **Как вернуться к рабочему образу вручную:**
  - через GitHub Actions: **Actions → deploy-test → Run workflow** (из `main`), выбрать `action: rollback` (оставьте `rollback_tag` пустым, чтобы вернуть предыдущий рабочий релиз с сервера, либо укажите конкретный тег в GHCR, например `test-b44b3b7` или `main`);
  - либо на сервере: `cd /opt/promocode-checker/test && sudo ./deploy.sh rollback` (посмотреть историю релизов: `sudo ./deploy.sh status`).

Подготовка VPS, настройка host reverse proxy (Nginx / Caddy) и список секретов GitHub Environment `test` описаны в [deploy/README.md](deploy/README.md).

### Выпуск релиза

1. Перенести записи из `## [Unreleased]` в секцию `## [X.Y.Z] - YYYY-MM-DD` в [CHANGELOG.md](CHANGELOG.md) и влить в `main`.
2. Запустить релиз любым из способов:
   - запушить SemVer-тег: `git tag -a vX.Y.Z -m "Release vX.Y.Z" && git push origin vX.Y.Z`;
   - либо вручную через **Actions → release → Run workflow** с указанием `version` (например, `0.2.0`).

## License

MIT

## Процесс разработки

- [Kanban-доска YouTrack](https://goddev.myjetbrains.com/youtrack/agiles/204-3/current)
- [Настройка интеграции YouTrack ↔ GitHub](docs/YOUTRACK_GITHUB_INTEGRATION.md)
- Правила для агентов и участников: [AGENTS.md](AGENTS.md)
