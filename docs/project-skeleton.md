# Шаблон проекта `project-skeleton/`

Шаблон инициализации целевого репозитория: `bin/init-project.sh` копирует файлы в новый проект и подставляет значения, полученные из флагов `--stack`, `--modules` и `--client`.

## Состав шаблона

* **`AGENTS.md`** — главные инструкции проекта: стек и окружение, команды проверки, карта модулей, команды `core-workflow`, контракты `time-tracking` и `analyst`, базовые инварианты.
* **`CLAUDE.md`** — подключает `@AGENTS.md` и добавляет специфику Claude Code: изоляция рабочего пространства, graceful degradation MCP, read-only DB MCP, `AI_WORKSPACE_ROOT` в `git worktree`.
* **`.claude/settings.json`** — маркетплейс `ai-hub`, список включённых плагинов, `subagentModels` и разрешения/запреты инструментов. Плейсхолдеры `__MARKETPLACE_SOURCE__` и `__ENABLED_PLUGINS__` заменяются при инициализации.
* **`.claude/rules/workspace-paths.md`** — локальные переопределения путей, активные модули (`app_id`), клиентские приложения, правила аналитики, памяти и read-only DB MCP. Базовые пути наследуются из `core-workflow:workspace-paths`.
* **`docs/index.md`** — навигационный индекс документации проекта; заменяет пустые директории и ссылается на `docs/adr/` и `docs/audits/`.
* **`.gitignore.append`** — дополнительный фрагмент правил `.gitignore` для служебных путей Claude Code и версионируемого графа знаний.

## Плейсхолдеры

* **`<PROJECT_NAME>`** — имя каталога проекта; подставляется в `AGENTS.md`, `docs/index.md` и `.claude/rules/workspace-paths.md`.
* **`<STACK_LABEL>`** — человекочитаемый стек (`Go`, `PHP / Symfony`, `TypeScript / Frontend`, `Python / ML Engineering` или `Не указан` при комбинации стеков).
* **`<DEV_ENV>`** — окружение разработки; `Ubuntu WSL` или `Ubuntu WSL, Docker Compose (./docker-compose.yml)` при наличии `docker-compose.yml`.
* **`<INFRA_DESCRIPTION>`** — описание локальной инфраструктуры.
* **`<LINT_COMMAND>`** — команда статического анализа выбранного стека.
* **`<TEST_COMMAND>`** — команда тестов выбранного стека.
* **`<MODULES_LIST>`** — Markdown-список модулей; всегда начинается с `shared`.
* **`<WORKSPACE_MODULES>`** — список активных модулей для `.claude/rules/workspace-paths.md`.
* **`<WORKSPACE_CLIENTS>`** — список клиентских приложений или `Не определены`.
* **`__MARKETPLACE_SOURCE__`** — источник маркетплейса (`github` или локальный каталог при `--local`).
* **`__ENABLED_PLUGINS__`** — блок `enabledPlugins` с выбранными плагинами.

## Что править вручную после инициализации

* **Инфраструктура:** описание БД, брокеров и инфраструктурных контейнеров в разделе «Стек и окружение» `AGENTS.md`.
* **Назначение модулей:** строки `* <module> — назначение модуля` в карте модулей; автоподстановка оставляет шаблонный текст.
* **Клиентские приложения:** список и триггеры безопасности в `.claude/rules/workspace-paths.md`.
* **Документация:** контракты API, схемы данных и первые ADR в `docs/index.md`, `docs/adr/` и `docs/audits/`.
* **Разрешения:** при необходимости расширить `permissions.allow` в `.claude/settings.json`; запреты `git commit`, `git push`, `rm -rf` и чтения `.env` сохраняются.

Флаги `--stack`, `--modules` и `--client` заполняют базовую конфигурацию автоматически; после инициализации открой проект через `claude` и подтверди доверие папке (*Trust folder*).
