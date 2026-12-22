# Документация проекта: ai-hub

Навигационный индекс архитектурной документации, контрактов взаимодействия и принятых решений.

## Обзор архитектуры
* [README.md](../README.md) — назначение репозитория, состав плагинов, установка и локальная проверка.
* [AGENTS.md](../AGENTS.md) — главные архитектурные правила и инварианты репозитория.

## Модули системы (`app_id`)
Модули в `ai-hub` не выделены: приложение единое, `target_apps` в задачах остаётся `[]`.

## Контракты и схемы данных
* CLI, конфигурация и события оркестратора: раздел [«Оркестратор `ai-runner`» в README](../README.md#оркестратор-ai-runner-go) и пакеты `orchestrator/cmd/ai-runner`, `orchestrator/internal/config`, `orchestrator/internal/store`, `orchestrator/internal/plan`.
* Схемы баз данных и миграции: не применимо (файловые артефакты и JSONL-журнал событий).

## Оркестратор `ai-runner`
* `orchestrator/` — Control Plane на Go; `ai-runner.yaml` (`.claude/ai-runner.yaml`) — Data Plane подключённого репозитория. Сборка и установка — `bin/build-runner.sh`.
* Команды `run`, `daemon`, `version`, флаги, дефолты конфигурации и ограничения MVP описаны в [README](../README.md#оркестратор-ai-runner-go).
* Внутреннее устройство модуля — пакеты, волновой планировщик, FSM, `git worktree`, Merge Queue и восстановление после сбоев — в [orchestrator/README.md](../orchestrator/README.md).
* Контракт событий: append-only `.ai-workspace/events.jsonl`; шапки задач в `.ai-workspace/tasks/` — источник истины.

## Архитектурные решения (ADR) и аудиты
* [0001 — Сериализация шагов `exec-step` и последовательный порядок review-этапов](adr/0001-orchestrator-exec-step-serialization.md) — один шаг на задачу, параллелизм только между задачами, `security-reviewer` → `reviewer`.
* [0002 — Локальные коммиты и слияние в Merge Queue без `git push`](adr/0002-orchestrator-merge-authority.md) — локальные коммиты в `feat/...` и `merge --ff-only` в `sprint/...`, `push` и `reset --hard` запрещены.
* [0003 — Интерактивный цикл планирования и нарезки задач](adr/0003-orchestrator-interactive-planning.md) — FSM планирования, `PLAN_STEP_RESULT` и обязательный sidecar, `--resume` с `resume_fallback`, гибридный `Feedback` (prompt-only), `feedback_path`, восстановление `Drafting`/`Slicing` с однократной публикацией `plan.approved`, идемпотентная нарезка по sidecar и `statement_path`, события в общем журнале, коды выхода `0/1/2/3`.
* [0004 — Учёт времени: heartbeat активности, ленивый recovery простоя и возобновление на событиях активности](adr/0004-time-tracking-heartbeat-recovery.md) — state-файл `.ai-workspace/time-tracking/state.json`, порог `AI_TIME_TRACKING_IDLE_TIMEOUT_MIN`, закрытие по `last_activity_at`, `SessionEnd` и `Stop`, изоляция по `session_id`/`worktree`, якорь `suspended_intervals` и возобновление интервала на `UserPromptSubmit`/`PreToolUse`/`PostToolUse` при однозначном кандидате (статус: amended by 0005).
* [0005 — Централизация lock-файлов в `.ai-workspace/.locks/`](adr/0005-lock-files-centralization.md) — единая директория межпроцессных локов, каноническое имя task-лока `<sprint-id>-<NNNN>.lock` для Python и Go, перенос `state.json.lock` в `.locks/time-tracking-state.lock`, инвариант порядка захвата, запрет двойного лока и очистка легаси только при простое (`flock -n`).
* `docs/audits/` — отчеты архитектурных и security-аудитов.
