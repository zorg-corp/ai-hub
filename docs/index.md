# Документация проекта: ai-hub

Навигационный индекс архитектурной документации, контрактов взаимодействия и принятых решений.

## Начало работы
* [README.md](../README.md) — лендинг: назначение репозитория, схема конвейера, быстрый старт, карта репозитория и состав плагинов.
* [getting-started.md](getting-started.md) — удалённая и локальная инициализация, флаги `init-project.sh`, доверие папке и атомарный шаг `exec-step`.
* [project-skeleton.md](project-skeleton.md) — состав шаблона проекта, плейсхолдеры и ручные правки после инициализации.
* [workspace.md](workspace.md) — концепция `.ai-workspace/`, корень рабочего пространства, изоляция в Git и архивы.
* [bin-scripts.md](bin-scripts.md) — все скрипты `bin/` и `bin/lib/`: назначение, аргументы, коды выхода, предусловия и идемпотентность.
* [maintenance.md](maintenance.md) — гейт проверок, общие правила, версии плагинов, миграция и dogfooding.
* [AGENTS.md](../AGENTS.md) — главные архитектурные правила и инварианты репозитория.

## Плагины
* [plugins.md](plugins.md) — указатель страниц плагинов и синтаксис вызова; детали каждого плагина — в `docs/plugins/<name>.md`.
* [core-workflow](plugins/core-workflow.md) — базовый конвейер ролей, очереди задач, отчёты, ADR и хуки безопасности.
* [time-tracking](plugins/time-tracking.md) — автоматический учёт чистых рабочих интервалов по задачам и аналитика спринтов.
* [symfony-ddd](plugins/symfony-ddd.md) — профиль PHP/Symfony: DDD/CQRS, Doctrine и security-reviewer.
* [go-stack](plugins/go-stack.md) — профиль Go: идиомы, concurrency, микросервисы и security-reviewer.
* [frontend-ts](plugins/frontend-ts.md) — профиль Frontend: архитектура UI, строгий TypeScript и security-reviewer.
* [ml-engineering](plugins/ml-engineering.md) — профиль ML: ClickHouse/Spark/MLflow, защита от data leakage и эксперименты.
* [memory](plugins/memory.md) — автономный MCP Knowledge Graph и версионируемый граф знаний.
* [sequential-thinking](plugins/sequential-thinking.md) — автономный MCP Sequential Thinking и границы применения.
* [fetch](plugins/fetch.md) — автономный MCP Web Fetch, предусловия `uvx` и ограничения.
* [analyst](plugins/analyst.md) — слой аналитики: обсуждения, гипотезы, handoff и эскалация блокеров.
* [context7](plugins/context7.md) — удалённый MCP Context7 по HTTP и протокол получения документации библиотек.
* [devops](plugins/devops.md) — горизонтальный профиль инфраструктуры: Docker Compose, гибридный WSL-рантайм и чек-лист безопасности.
* [ai-platform-stack](plugins/ai-platform-stack.md) — стековый профиль локальной AI-платформы: LangGraph, Langfuse v3 и agent-chat-ui.

## Обзор архитектуры
* [core-workflow](plugins/core-workflow.md) — ядро конвейера: роли, очереди задач и контракт рабочего пространства.

## Модули системы (`app_id`)
Модули в `ai-hub` не выделены: приложение единое, `target_apps` в задачах остаётся `[]`.

## Контракты и схемы данных
* CLI, конфигурация и события оркестратора: [orchestrator.md](orchestrator.md) и пакеты `orchestrator/cmd/ai-runner`, `orchestrator/internal/config`, `orchestrator/internal/store`, `orchestrator/internal/plan`.
* Схемы баз данных и миграции: не применимо (файловые артефакты и JSONL-журнал событий).
* Граф знаний и аналитические артефакты: `.ai-workspace/memory/knowledge-graph.jsonl` — единственный версионируемый файл рабочего пространства, `.ai-workspace/analysis/**` и автономный архив аналитики описаны в [ADR 0006](adr/0006-knowledge-graph-memory-contract.md) и [ADR 0007](adr/0007-analyst-analysis-workspace.md).

## Аналитика и память
* [analyst](plugins/analyst.md) — субагент `analyst:analyst`, скиллы `/analyst:*`, текущая сессия, артефакты анализа, барьер записи и handoff в `create-task`.
* [memory](plugins/memory.md) — автономный MCP Knowledge Graph, резолв `MEMORY_FILE_PATH`, имена инструментов и graceful degradation.
* [sequential-thinking](plugins/sequential-thinking.md) — автономный MCP Sequential Thinking и границы применения.
* [fetch](plugins/fetch.md) — автономный MCP Web Fetch, предусловия `uvx` и ограничения.
* [context7](plugins/context7.md) — удалённый MCP Context7 по HTTP, инструменты `resolve-library-id` и `query-docs`, опциональный `CONTEXT7_API_KEY` и graceful degradation.
* [time-tracking](plugins/time-tracking.md) — автоматический учёт чистых рабочих интервалов по задачам, heartbeat активности, отсечение простоя и аналитика спринтов.

## Оркестратор `ai-runner`
* `orchestrator/` — Control Plane на Go; `ai-runner.yaml` (`.claude/ai-runner.yaml`) — Data Plane подключённого репозитория. Сборка и установка — `bin/build-runner.sh`.
* Команды `run`, `daemon`, `plan`, `version`, флаги, конфигурация, события и ограничения MVP описаны в [orchestrator.md](orchestrator.md).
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
* [0013 — Живой диалог в плагине `analyst`](adr/0013-analyst-dialogue-style.md) — правило `rules/dialogue-style.md` (Progressive Disclosure, Assume & Verify, сократический диалог 1–2 развилки за ход, разделение формального отчёта и живого ответа, смысловые ветки продолжения), маркеры `RESPONSE_BEGIN`/`RESPONSE_END` и `ANSWER_BEGIN`/`ANSWER_END`, четвёртый вариант меню `consult` с переходом в `/analyst:discuss`, раздел «Принятые допущения по умолчанию» в `session-notes.md`, версия `analyst` 1.7.0 (статус: amended by 0017, 0019).
* [0014 — Параллельный батч спринта и качественные гейты проектирования и ревью](adr/0014-parallel-sprint-batch-and-review-quality-gates.md) — параллельная группа непересекающихся задач и последовательная очередь в `run-sprint`, волновые параллельные вызовы `Agent` с предварительным `in_progress`/`active_agent`, Tree of Thoughts в `architect` (2–3 ветки, три критерия, таблица сравнения), три линзы ревью и Reflexion в `reviewer`, сохранение `exec-step`/`ai-runner`, `templates/verdict.md` и MCP-изоляции, версия `core-workflow` 1.19.0 (статус: amended by 0015).
* [0015 — Стоп-гард `run-sprint`, учёт `attempt` и деградация `Agent`](adr/0015-run-sprint-stop-guard-and-agent-degradation.md) — немедленная остановка прогона после дренажа через `run-task` при `blocked`/`in_progress`/`review` и контроль Шагом 1.4 всех обработанных задач, `attempt` в памяти прогона с признаком исчерпания `MAX_ATTEMPTS` без записи в YAML, последовательный fallback при недоступном `Agent`, отложенное единое меню эскалации на Шаге 1.4, обобщённая формулировка общих файлов проекта, версия `core-workflow` 1.19.1 (статус: amended by 0016).
* [0016 — Исключение из запрета повторного `run-task` в меню остановки `run-sprint`](adr/0016-run-sprint-menu-retry-exception.md) — область действия запрета повтора и `attempt` ограничена рамками одного прогона, явный выбор «Запустить run-sprint/run-task» начинает новый прогон, снимает запрет и не переносит исчерпание `MAX_ATTEMPTS` без изменения статусов и `active_agent`, сохранение стоп-гарда, батчевой модели, sequential-fallback и единого меню, версия `core-workflow` 1.19.2.
* [0017 — Context Isolation и Response Synthesis в плагине `analyst`](adr/0017-analyst-context-isolation-response-synthesis.md) — разделение Worker и Synthesizer: субагент `analyst:analyst` собирает факты и возвращает сжатую выжимку, а главный контекст `discuss` и `consult` синтезирует живой ответ без четырёх канцелярских заголовков и номеров строк, сохранение маркеров `RESPONSE_BEGIN`/`RESPONSE_END` и `ANSWER_BEGIN`/`ANSWER_END`, меню `consult` из четырёх вариантов, `Skill` только для `core-workflow:create-task`, флага `--no-menu`, graceful degradation и лимита 1–2 развилки, версия `analyst` 1.8.0 (статус: amended by 0019).
* [0018 — Портативный гейт проверок и владение копиями общих правил](adr/0018-portable-check-gate.md) — единая точка входа `bin/check.sh` с обязательными чистыми Go-проверками (версии пары манифестов, `+x` у хуков, `.mcp.json`) и опциональным CLI-набором через `bin/sync-plugins.sh`, явный пропуск без `claude` и строгий `--require-cli`, генератор `bin/generate-shared-rules.sh` с режимом `--check` из единственного источника `shared-rules/agent-standards.md`.
* [0019 — Синхронная проверка Worker и третий гибридный вариант в плагине `analyst`](adr/0019-analyst-synchronous-worker-and-hybrid-options.md) — синхронная проверка фактов и встречного аргумента внутри текущего вызова `analyst:analyst` без промежуточных статус-отчётов, обязательный третий гибридный вариант через разделение ответственности с `(Recommended)` вместо ложной дихотомии, третий контрастный пример `Плохо -> Хорошо` и счётчик примеров 2→3, patch-версия `analyst` 1.8.3 (amends 0013, 0017).
* [0020 — Отдельная страница документации на каждый плагин](adr/0020-per-plugin-docs-pages.md) — владельцем деталей плагина становится `docs/plugins/<name>.md`, `docs/plugins.md` сводится к глобальному разделу синтаксиса и списку 11 ссылок, карточки ссылаются на `../../docs/plugins/<name>.md`, Go-гарды читают страницы плагинов и требуют резолвящихся ссылок без ослабления утверждений.
* [0021 — Standalone-плагины `devops` и `ai-platform-stack` вне конвейера](adr/0021-devops-ai-platform-standalone-plugins.md) — разделение горизонтального `devops` и стекового `ai-platform-stack`, standalone-агенты как носители скиллов без изменения FSM, запрет второго провайдера `security-reviewer` из-за `exec-step`, профиль `--stack=ai-platform` с автоподключением `devops` и ортогональный `--devops`, обязательная регистрация в одном шаге с созданием плагина, верификация на внешнем пилоте и устаревание формулировки ADR 0020 о 11 ссылках без переписывания его истории.
* [audits/README.md](audits/README.md) — отчеты архитектурных и security-аудитов.
