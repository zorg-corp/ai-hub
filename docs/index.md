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
* Граф знаний и аналитические артефакты: `.ai-workspace/memory/knowledge-graph.jsonl` — единственный версионируемый файл рабочего пространства, `.ai-workspace/analysis/**` и автономный архив аналитики описаны в [ADR 0006](adr/0006-knowledge-graph-memory-contract.md) и [ADR 0007](adr/0007-analyst-analysis-workspace.md).

## Аналитика и память
* [plugins/analyst/README.md](../plugins/analyst/README.md) — субагент `analyst:analyst`, скиллы `/analyst:*` (включая интерактивный `discuss`, `/analyst:finish`, полный цикл `/analyst:handoff` и one-shot `/analyst:consult` для эскалации из `core-workflow`), текущая сессия, артефакты анализа, барьер записи и handoff в `create-task` с автозапуском.
* [plugins/memory/README.md](../plugins/memory/README.md) — автономный MCP Knowledge Graph, резолв `MEMORY_FILE_PATH`, имена инструментов и graceful degradation.
* [plugins/sequential-thinking/README.md](../plugins/sequential-thinking/README.md) — автономный MCP Sequential Thinking и границы применения.
* [plugins/fetch/README.md](../plugins/fetch/README.md) — автономный MCP Web Fetch, предусловия `uvx` и ограничения.
* `docs/audits/analyst/` — долгосрочные аналитические аудиты (`/analyst:impact-analysis` по явному запросу).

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
* [0006 — Контракт графа знаний в `.ai-workspace/memory/`](adr/0006-knowledge-graph-memory-contract.md) — единственный версионируемый файл памяти `knowledge-graph.jsonl`, резолв пути через `AI_WORKSPACE_ROOT`, точный блок `.gitignore`, read-only доступ `architect`, запись через `analyst:memory-sync`, исключение памяти из коммитов и dirty-check оркестратора.
* [0007 — Аналитическое рабочее пространство и плагин `analyst`](adr/0007-analyst-analysis-workspace.md) — пути и статусы сессий, гипотез и черновиков, указатель текущей сессии, владение `summary.md` главным контекстом по валидированному пути, интерактивный `discuss`, `/analyst:finish`, модельная инвокация `create-task`, модельный вызов `handoff` из меню `discuss`/`finish`/`resume` через `Skill`, единый пайплайн `/analyst:handoff` (`finish` → `memory-sync` → `to-task` → `create-task`) с идемпотентностью по статусам и graceful degradation, барьер записи агента, скиллы-оркестраторы, оптимистичный handoff через `create-task`, разграничение `analyst:archive` и `archive-sprint`, read-only DB MCP.
* [0008 — Интерактивные меню `AskUserQuestion` в `create-task`](adr/0008-create-task-interactive-menus.md) — два обязательных меню, меню Этапа 1 как единственное подтверждение Write-Gate, меню после нарезки запускает `/core-workflow:run-sprint` и `/core-workflow:run-task` через `Skill` с фактическими идентификаторами и fallback-командой при ошибке, graceful fallback без `AskUserQuestion`, неинтерактивность `plan-step`/`exec-step`, отсутствие новых путей и владения файлами, отказ от `disable-model-invocation` у `run-sprint`/`run-task` (статус: amended by 0009, 0010, 0011).
* [0009 — Эскалация к аналитику из `core-workflow` через `analyst:consult`](adr/0009-analyst-escalation-from-core-workflow.md) — one-shot скилл `consult` с барьером записи, меню эскалации в `create-task`/`run-task`/`run-sprint`, `Skill` в `create-task` только для `analyst:consult`, fallback-команда и повторный показ меню без эскалации, headless-контур `ai-runner` на существующих сигналах `exit 3`/`exit 1` без новых кодов и событий (статус: amended by 0010, 0011).
* [0010 — Относительные ссылки и меню эскалации аналитика](adr/0010-relative-links-and-analyst-menus.md) — правило относительных ссылок от корня проекта и две базы резолва (`.ai-workspace/**` от `WORKSPACE_ROOT`, репозиторий и `docs/**` от `cwd`), единственное исключение `SUMMARY_PATH`, условный набор из четырёх вариантов в меню `run-sprint`/`sprint-status`, краткий отчёт `consult`, `Skill` строго для `core-workflow:create-task` и флаг `--no-menu` (статус: amended by 0011, 0012).
* [0011 — Интерактивный запуск после нарезки и терминальное меню спринта](adr/0011-interactive-launch-and-terminal-menu.md) — запуск `run-sprint`/`run-task` из меню Шага 6 `create-task` через `Skill` с фактическими идентификаторами, fallback-команда и headless-деградация без `Skill`, неизменность Write-Gate, переход Шага 0 `run-sprint` к Шагу 2 при чистой очереди, архив при отсутствии активных/заблокированных задач независимо от открытых `NOTE-XX`, порядок рекомендации и повторный показ меню после эскалации.
* [0012 — Запись архивной `summary.md` главным контекстом `archive-sprint`](adr/0012-archive-summary-writer.md) — marker-контракт `SUMMARY_BEGIN`/`SUMMARY_END`, формирование содержимого субагентом `architect` без записи файла, запись главным контекстом по валидированному пути `archive/YYYY-MM_<sprint-id>/`, остановка без переноса артефактов при нарушении контракта.
* [0013 — Живой диалог в плагине `analyst`](adr/0013-analyst-dialogue-style.md) — правило `rules/dialogue-style.md` (Progressive Disclosure, Assume & Verify, сократический диалог 1–2 развилки за ход, разделение формального отчёта и живого ответа, смысловые ветки продолжения), маркеры `RESPONSE_BEGIN`/`RESPONSE_END` и четыре блока разбора в `discuss`, четырёхчастный ответ и четвёртый вариант меню `consult` с переходом в `/analyst:discuss`, раздел «Принятые допущения по умолчанию» в `session-notes.md`, версия `analyst` 1.7.0.
* `docs/audits/` — отчеты архитектурных и security-аудитов.
