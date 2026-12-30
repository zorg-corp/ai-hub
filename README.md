# Ai-hub

## Назначение

Центральный репозиторий переиспользуемых плагинов, субагентов, скиллов и шаблонов инициализации проектов для **Claude Code** (с поддержкой совместимости с **Cursor**). Превращает хаотичную генерацию кода в детерминированный, проверяемый и воспроизводимый конвейер с разделением ответственности ролей, изоляцией контекста и контролем качества. Детали каждого плагина — на страницах `docs/plugins/<name>.md` (указатель — [docs/plugins.md](docs/plugins.md)), устройство оркестратора — в [docs/orchestrator.md](docs/orchestrator.md).

## Схема конвейера (SDLC Pipeline)

```text
[Задача / Идея]
       │
       ▼
@architect ──► план, аудит, ADR и нарезка задач (до изменения кода)
       │ [Утверждение человеком]
       ▼
@coder ──► реализация строго в рамках скоупа + актуализация docs/
       ▼
@tester ──► покрытие закрытого списка test_cases и прогон тестов
       ▼
@reviewer ──► глубокое ревью диффа + @security-reviewer
       ▼
[Ручной Git Commit / Merge Request] ──► [Архивация спринта + метрики времени]
```

## Быстрый старт

Новый проект одной командой:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project --stack=go
```

Аналитика и MCP-расширения:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project \
  --stack=go --analyst --memory --sequential-thinking --fetch
```

Флаги: `--stack`, `--modules`, `--client`, `--worktrees`, `--time-tracking`, `--context7`, `--analyst`, `--memory`, `--sequential-thinking`, `--fetch`, `--devops`. Локальный запуск, доверие папке и атомарный шаг — в [docs/getting-started.md](docs/getting-started.md).

## Карта репозитория

```text
ai-hub/
├── bin/                        скрипты инициализации, гейта, сборки и обновления
├── docs/                       навигационный индекс, страницы документации и ADR
├── orchestrator/               Go-оркестратор ai-runner (Control Plane)
├── plugins/
│   ├── core-workflow/          ядро конвейера ролей и контракт рабочего пространства
│   ├── devops/                 горизонтальный профиль инфраструктуры: Compose, WSL, секреты
│   ├── ai-platform-stack/      стек локальной AI-платформы: LangGraph, Langfuse v3, UI
│   ├── go-stack/               профиль Go: идиомы, concurrency, микросервисы
│   ├── symfony-ddd/            профиль PHP/Symfony: DDD/CQRS, Doctrine
│   ├── frontend-ts/            профиль Frontend: архитектура UI, строгий TS
│   ├── ml-engineering/         профиль ML: ClickHouse/Spark/MLflow, эксперименты
│   ├── time-tracking/          автоматический учёт чистого времени по задачам
│   ├── context7/               MCP Context7 для документации библиотек
│   ├── memory/                 автономный MCP Knowledge Graph и граф знаний
│   ├── sequential-thinking/    автономный MCP Sequential Thinking
│   ├── fetch/                  автономный MCP Web Fetch
│   └── analyst/                слой аналитики, гипотезы и handoff в create-task
├── project-skeleton/           шаблоны AGENTS.md, CLAUDE.md, settings.json и правил
├── shared-rules/               общие стандарты качества агентов
├── .claude-plugin/             манифесты совместимости с Claude Code
└── .cursor-plugin/             манифесты совместимости с Cursor
```

## Три слоя архитектуры

1. **Ядро (`plugins/core-workflow`)** — универсальный конвейер разработки (`architect` → `coder` → `tester` → `reviewer`), очереди задач, отчёты, ADR и защита от сбоев.
2. **Стековые, процессные и MCP-расширения (`plugins/*`)** — подключаются опционально под стек или задачи проекта, а также автономные MCP-интеграции (`context7`, `memory`, `sequential-thinking`, `fetch`).
3. **Проект (`project-skeleton/`)** — локальные `AGENTS.md`, `CLAUDE.md`, `.claude/settings.json` и `.claude/rules/*.md` конкретного репозитория; локальные правила всегда имеют высший приоритет.

## Состав плагинов

### 1. `core-workflow` (включен по умолчанию)
Базовый пайплайн разработки и контракт рабочего пространства. [Подробнее](docs/plugins/core-workflow.md).

### 2. `time-tracking` (опционально)
Автоматический учёт чистых рабочих интервалов и аналитика спринтов. [Подробнее](docs/plugins/time-tracking.md).

### 3. `symfony-ddd` (опционально, `--stack=symfony`)
DDD/CQRS, Doctrine и аудит безопасности для PHP/Symfony. [Подробнее](docs/plugins/symfony-ddd.md).

### 4. `go-stack` (опционально, `--stack=go`)
Идиомы, конкурентность, микросервисы и аудит безопасности для Go. [Подробнее](docs/plugins/go-stack.md).

### 5. `frontend-ts` (опционально, `--stack=frontend`)
Архитектура UI, строгий TypeScript и аудит безопасности. [Подробнее](docs/plugins/frontend-ts.md).

### 6. `ml-engineering` (опционально, `--stack=ml`)
ML-инфраструктура, данные и эксперименты с защитой от утечек. [Подробнее](docs/plugins/ml-engineering.md).

### 7. `memory` (опционально, `--memory`)
Автономный MCP Knowledge Graph и версионируемый граф знаний. [Подробнее](docs/plugins/memory.md).

### 8. `sequential-thinking` (опционально, `--sequential-thinking`)
Автономный MCP Sequential Thinking для гипотез и аудитов. [Подробнее](docs/plugins/sequential-thinking.md).

### 9. `fetch` (опционально, `--fetch`)
Автономный MCP Web Fetch для внешних спецификаций и API. [Подробнее](docs/plugins/fetch.md).

### 10. `analyst` (опционально, `--analyst`)
Слой аналитики до постановки задач и эскалации блокеров. [Подробнее](docs/plugins/analyst.md).

### 11. `context7` (опционально, `--context7`)
MCP Context7 для актуальной документации библиотек и SDK. [Подробнее](docs/plugins/context7.md).

### 12. `devops` (опционально, `--devops`)
Инфраструктура: Docker Compose, гибридный WSL-рантайм и чек-лист безопасности. [Подробнее](docs/plugins/devops.md).

### 13. `ai-platform-stack` (опционально, `--stack=ai-platform`)
Локальная AI-платформа: LangGraph-графы, Langfuse v3 и `agent-chat-ui`. [Подробнее](docs/plugins/ai-platform-stack.md).

## Документация

* [docs/index.md](docs/index.md) — навигационный индекс документации и ADR.
* [docs/getting-started.md](docs/getting-started.md) — инициализация проекта и флаги.
* [docs/plugins.md](docs/plugins.md) — указатель страниц плагинов; детали каждого плагина — в `docs/plugins/<name>.md`.
* [docs/orchestrator.md](docs/orchestrator.md) — контракт `ai-runner`.
* [docs/workspace.md](docs/workspace.md) — концепция `.ai-workspace/`.
* [docs/bin-scripts.md](docs/bin-scripts.md) — скрипты `bin/`.
* [docs/project-skeleton.md](docs/project-skeleton.md) — шаблон проекта.
* [docs/maintenance.md](docs/maintenance.md) — гейт, версии и dogfooding.
* [AGENTS.md](AGENTS.md) — архитектурные правила репозитория.

## Лицензия

Проект распространяется по лицензии, описанной в [LICENSE](LICENSE).
