# Changelog

Все заметные изменения проекта фиксируются в этом файле.
Формат основан на [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), каждая запись привязывается к задаче `BR-*` из YouTrack.

## [Unreleased]

### Added
- `BR-809`: Go API с проверками `/health` и `/ready`, локальный запуск с PostgreSQL через Docker Compose и CI для бэкенда.
- `BR-781`: верхнеуровневая архитектура бэкенда и фермы проверок (`Core Service` + `Checker Farm Control Plane` + `gRPC` Runner Nodes) в `docs/backend/ARCHITECTURE.md`.
- `BR-781`: подробный план реализации проекта по фазам в `docs/ROADMAP.md`.
- `BR-781`: добавлен `CHANGELOG.md` и правило его обязательного обновления в `AGENTS.md`.

## [0.1.0] - 2026-11-23

### Added
- `BR-805` (PR `#10`): свёрстаны базовые экраны фронтенда MVP на моках (главная, каталог, страница магазина, карточка оффера, поиск и подсказки, отправка кода, «Как мы проверяем», контакты, privacy, состояния ошибок и offline).
- `BR-813` (PR `#9`): добавлен цикл автоматической проверки UI для агентов (Playwright, visual diff, артефакты PR, git-хуки `.githooks/`).
- `BR-786` (PR `#7`): создана основа фронтенда (роутинг, дизайн-токены, UI-кит, Zod-DTO контракты, MSW-моки, CI `frontend.yml`).
- `BR-804` (PR `#4`): настроены и задокументированы правила работы агентов и интеграция YouTrack `BR` ↔ GitHub (`AGENTS.md`, `docs/YOUTRACK_GITHUB_INTEGRATION.md`).
- `BR-780`, `BR-784`: добавлены требования продукта (`docs/ARD.md`), глоссарий (`GLOSSARY.md`), исследования (`docs/research/01..04`), спецификация дизайна и прогресс макетов Figma (`docs/design/`).
