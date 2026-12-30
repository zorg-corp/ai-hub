# Быстрый старт

Подключение `ai-hub` к новому или существующему проекту: удалённая инициализация, флаги `init-project.sh`, локальный запуск, доверие папке и атомарный шаг для внешних оркестраторов. Полное описание скриптов `bin/` — в [`bin-scripts.md`](bin-scripts.md), состав шаблона — в [`project-skeleton.md`](project-skeleton.md).

## Инициализация нового проекта

Одна команда скачивает `init-project.sh`, разворачивает шаблон и подключает плагины выбранного стека:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project --stack=go
```

Указать набор модулей и клиентские приложения:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project \
  --stack=go \
  --modules="api-gateway,order-service,billing-service" \
  --client="api-gateway" \
  --time-tracking \
  --context7
```

Включить аналитику и MCP-расширения:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project \
  --stack=go \
  --analyst \
  --memory \
  --sequential-thinking \
  --fetch
```

### Доступные опции

* `--stack=symfony` PHP / Symfony проект
* `--stack=go` Go-сервис или CLI-утилита
* `--stack=frontend` Фронтенд-приложение (Angular / Vue / React / TS)
* `--stack=go,frontend` Монорепозиторий с несколькими стеками
* `--stack=ml` ML / RecSys проект с трекингом экспериментов
* `--stack=ai-platform` AI-платформа на LangGraph, Langfuse v3 и `agent-chat-ui`; автоматически подключает `devops`
* `--devops` Инфраструктура: Docker Compose, гибридный WSL-рантайм и чек-лист безопасности (для любого стека)
* `--modules` Модули в проекте
* `--client` Клиентские приложения, получающие доступ к модулям
* `--time-tracking` Учёт времени
* `--context7` MCP Context7 для получения актуальной документации библиотек
* `--analyst` Слой аналитики до постановки задач и эскалации блокеров: субагент `analyst:analyst`, скиллы `/analyst:*` и one-shot `/analyst:consult`
* `--memory` Автономный MCP Knowledge Graph (`@modelcontextprotocol/server-memory`) и версионируемый граф знаний
* `--sequential-thinking` Автономный MCP Sequential Thinking для гипотез, ветвления сценариев и аудитов
* `--fetch` Автономный MCP Web Fetch (`uvx mcp-server-fetch`) для внешних спецификаций и документации API
* `--worktrees` Добавить `.worktrees/` в `.gitignore` для изоляции `git worktree`
* `--local` Подключить локальный маркетплейс из клона `ai-hub` вместо GitHub
* `--ref=<branch>` Использовать указанную ветку `ai-hub` при удалённой инициализации

## Локальная инициализация

Из корня `ai-hub` запусти скрипт, указав путь к проекту, стек и список сервисов:

```bash
./bin/init-project.sh ../my-service --stack=go --modules="api-gateway,order-service,billing-service" --client="api-gateway" --time-tracking
```

Для уже существующего проекта каталог `.worktrees/` в `.gitignore` добавляет отдельный скрипт:

```bash
./bin/init-worktree.sh ../my-service
```

## Что сделает `init-project.sh`

1. Развернет `AGENTS.md`, `CLAUDE.md`, `.claude/settings.json` и `.claude/rules/workspace-paths.md`, подставив название репозитория, команды сборки/проверки, список модулей и клиентские приложения.
2. Сгенерирует навигационный индекс `docs/index.md` вместо пустых директорий.
3. Пополнит `.gitignore` служебными путями Claude Code, переменными окружения (сохраняя `.env.example`) и артефактами выбранного стека (`bin/`, `vendor/`, `node_modules/` и др.); при `--worktrees` — дополнительно `.worktrees/`.
4. Настроит `git pre-commit` хук, блокирующий имена файлов с пробелами.

Если флаги `--stack`, `--modules` и `--client` переданы при запуске, базовая конфигурация заполняется автоматически — вручную при необходимости дописываются только детали инфраструктуры и назначение модулей. После инициализации открой проект через `claude` и подтверди доверие папке (*Trust folder*).

## Внешние детерминированные оркестраторы (`claude -p` + `git worktree`)

`core-workflow` поддерживает атомарный шаг `/core-workflow:exec-step`, который запускает ровно одного субагента для одной задачи. Внешний оркестратор может строить детерминированный конвейер, вызывая шаги по одному:

```bash
export AI_WORKSPACE_ROOT=/path/to/main
claude -p --add-dir "$AI_WORKSPACE_ROOT" \
  "/core-workflow:exec-step sprint-01/0001 --role=coder"
```

Правила:

* С кодом работаем в текущем `cwd`/worktree; задачи, отчёты, `statements/` и архив берутся из `$AI_WORKSPACE_ROOT/.ai-workspace/...`.
* Один шаг — один субагент. Параллелить можно разные задачи, но не разные шаги одной задачи.
* Результат шага фиксируется в YAML-шапке задачи и в отдельном файле вердикта (`tester`, `reviewer`, `security`); последняя строка вывода — `EXEC_STEP_RESULT {...}` для парсинга.
* Для `security-reviewer` оркестратор сам сохраняет отчёт, так как агент не имеет прав записи.
* В headless-режиме при критической неоднозначности агент переводит задачу в `blocked`, а не ждёт ответа.
* Если project settings не загружены (свежий клон или `claude -p` без trust), используй `claude --plugin-dir ./plugins` или `CLAUDE_CODE_PLUGIN_DIRS`; при необходимости — `CLAUDE_CODE_SYNC_PLUGIN_INSTALL=1`.
