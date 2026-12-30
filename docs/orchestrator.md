# Оркестратор `ai-runner`: контракт

Go-оркестратор `orchestrator/` реализует модель **Control Plane / Data Plane**: бинарник собирается один раз в `ai-hub`, а подключаемый репозиторий хранит только конфигурацию `.claude/ai-runner.yaml` и артефакты `.ai-workspace/`. Этот документ — единственный владелец контракта команд, флагов, конфигурации, событий и ограничений MVP. Внутреннее устройство модуля (пакеты, волновой планировщик, FSM задачи, `git worktree`, Merge Queue и восстановление) описано в [`orchestrator/README.md`](../orchestrator/README.md).

## Сборка и установка

```bash
./bin/build-runner.sh
./bin/build-runner.sh --output /usr/local/bin/ai-runner
```

* Скрипт неинтерактивен, возвращает ненулевой код при ошибке сборки и печатает путь установленного бинарника.
* По умолчанию бинарник устанавливается в `~/.local/bin/ai-runner`; `--output <path>` переопределяет путь и создаёт родительский каталог.
* Сборка выполняется из `orchestrator/` с `CGO_ENABLED=0`, `-trimpath` и встраиванием версии через `-ldflags "-X main.version=..."`; версия берётся из `git describe --tags --always --dirty`, при недоступности Git — `0.1.0`.

### Команды и флаги

```text
ai-runner run --sprint=<sprint-id> [--max-workers=<n>] [--config=<path>] [--workspace=<dir>] [--model <role>=<name>]... [--dry-run]
ai-runner daemon --sprint=<sprint-id> [--interval=<duration>] [--max-workers=<n>] [--config=<path>] [--workspace=<dir>]
ai-runner plan --sprint=<sprint-id> --statement=<NNNN> [--feedback=<path.json> | --prompt=<text> | --approve] [--config=<path>] [--workspace=<dir>]
ai-runner version
```

* `run` — одноразовый прогон спринта до `done`/`blocked`; `--dry-run` печатает разрешённый план без запуска шагов. Это чисто исполнительная команда.
* `daemon` — на каждом тике сначала обрабатывает команды планирования, затем запускает исполнение, если после `tasks.sliced` план перешёл в `ReadyToRun` или в очереди появились задачи; работает до `SIGINT`/`SIGTERM` и сохраняет worktree для resume.
* `plan` — один шаг интерактивного цикла: первый запуск печатает `plan_path`, `questions` и `session_id` (код `3`); `--feedback=<path.json>` доставляет гибридный ответ и несовместим с `--prompt`/`--approve`; `--prompt` работает без ответов на вопросы (prompt-only), а при непустом `prompt` допустимы частичные `answers`; `--approve` (допустим вместе с `--prompt`) только нарезает задачи, печатает `task_ids` и завершается кодом `0`, не запуская исполнение. Флаги проверяются с учётом состояния: `New`/`Drafting`/`Blocked` принимают только запуск без флагов (черновик, восстановление черновика с сохранённым feedback или no-op), `AwaitingFeedback` — `--feedback`/`--prompt` или `--approve`, `Slicing` — отсутствие флагов или чистый `--approve` (возобновление нарезки), `ReadyToRun` — отсутствие флагов или `--approve` (идемпотентный no-op). Несовместимые с состоянием флаги завершаются кодом `2` без plan-событий. Контракт и FSM описаны в [ADR 0003](adr/0003-orchestrator-interactive-planning.md).
* `version` — печать встроенной версии бинарника.
* Флаги: `--sprint` обязателен для `run`, `daemon` и `plan`; `--max-workers` ограничивает параллелизм между задачами; `--config` задаёт путь к YAML-конфигурации (относительный путь трактуется от `cwd`); `--workspace` переопределяет корень `.ai-workspace/` (иначе `AI_WORKSPACE_ROOT`, затем `cwd`); `--model <role>=<name>` повторяем и переопределяет модель роли (`coder`, `tester`, `reviewer`, `security-reviewer`) и поддерживается только в `run`.
* Коды выхода: `0` — все задачи `done` или успешная нарезка `plan --approve` (а также идемпотентный `ReadyToRun` без `--feedback`/`--prompt`); `1` — есть `blocked`/недостижимые задачи, незавершённый прогон или `plan` в состоянии `Blocked`; `2` — ошибка аргументов, конфигурации, workspace, отсутствующая постановка, ошибка валидации feedback или флаги, несовместимые с состоянием плана (включая остаточное промежуточное состояние); `3` — `plan` ожидает утверждения (`AwaitingFeedback`).

Флаги `daemon` (совпадают с `printDaemonUsage`):

```text
daemon flags:
  --sprint=<sprint-id>      required sprint identifier
  --interval=<duration>     queue polling interval, default 30s
  --max-workers=<n>         maximum parallel tasks
  --config=<path>           configuration file path, relative to cwd
  --workspace=<dir>         workspace root override
```

### Конфигурация

Файл `.claude/ai-runner.yaml` опционален: при отсутствии используются встроенные дефолты, неизвестные ключи отклоняются.

```yaml
project_id: my-project
base_branch: main
sprint_branch: "sprint/{sprint}"
max_workers: 3
max_attempts: 3
max_merge_attempts: 2
models:
  coder: sonnet
  tester: sonnet
  reviewer: opus
  security-reviewer: opus
timeouts_min:
  coder: 60
  tester: 30
  reviewer: 20
  security-reviewer: 20
checks: []
git:
  allow_local_commits: true
  keep_task_branches: true
claude:
  extra_args: []
  allowed_tools: []
  permission_mode: acceptEdits
  structured_output: false
plan:
  model: opus
  timeout_min: 30
  max_iterations: 10
env_allowlist:
  - PATH
  - HOME
  - ANTHROPIC_API_KEY
```

Поведение полей:

* `project_id` подставляется в события; если пусто — используется имя каталога workspace.
* `base_branch` — базовая ветка для task-веток и новой ветки спринта.
* `sprint_branch` принимается и валидируется, но в MVP имя ветки спринта фиксировано: `sprint/<sprint-id>`.
* `models` — только `fable`, `haiku`, `opus`, `sonnet`; допустимые роли перечислены выше.
* `timeouts_min` — таймаут шага роли в минутах.
* `checks` — список argv-массивов, выполняемых в worktree задачи после rebase; пустой список отключает проверки.
* `git.allow_local_commits` принимается для совместимости; в MVP локальные коммиты разрешены всегда.
* `git.keep_task_branches: false` удаляет слитую ветку `feat/...` после успешного merge.
* `claude.permission_mode` передаётся в `--permission-mode`; `extra_args` добавляются в argv. Поля `allowed_tools` и `structured_output` разбираются и валидируются, но в текущей версии не влияют на вызов.
* `plan.model` — модель шага `plan-step`, по умолчанию `opus`; `plan.timeout_min` — таймаут шага планирования; `plan.max_iterations` — предел feedback-итераций (по умолчанию `10`, при превышении план переходит в `Blocked`).
* `env_allowlist` — переменные окружения, наследуемые дочерними процессами; `AI_WORKSPACE_ROOT` добавляется всегда.

### Вызов шага

```text
claude -p "/core-workflow:exec-step <sprint-id>/<NNNN> --role=<role>" \
  --add-dir <workspace-root> --model <model> --output-format json \
  --json-schema '{"type":"string"}' --permission-mode <mode> [extra_args...]
```

### События

Журнал `.ai-workspace/events.jsonl` — append-only поток событий с полями `schema_version`, `event_id`, `event`, `project_id`, `sprint_id`, `task_id`, `role`, `status`, `payload`, `timestamp`. Запись идёт под `flock`; при старте журнал проигрывается для восстановления счётчиков попыток и незавершённых шагов. Источник истины — YAML-шапки задач в `.ai-workspace/tasks/`. Цикл планирования публикует в тот же журнал `statement.submitted`, `plan.ready`, `plan.feedback`, `plan.approved` и `tasks.sliced` с пустыми `task_id`/`role`/`status`; эти события не меняют прогресс задач, а `plan.Service` восстанавливает по ним состояние плана и `session_id`.

### Планирование

Пакет `orchestrator/internal/plan` реализует чистый FSM `New → Drafting → AwaitingFeedback → Slicing → ReadyToRun` с терминальным `Blocked`, гибридный `Feedback` и порты `TaskSource`, `EventLog`, `Agent` без файловых путей. Файловые адаптеры `store.FilePlanSource` и `planAgent` собираются в `cmd/ai-runner`; для подключения NATS JetStream или gRPC достаточно реализовать те же порты. `worker` переиспользует `session_id` через `--resume`, а при недоступности сессии делает одну повторную попытку без неё и фиксирует `resume_fallback: true` в payload события. Ошибочный feedback отклоняется с кодом `2`, план остаётся в `AwaitingFeedback`, plan-события не публикуются. Полный набор ответов требуется только при пустом `prompt` и `approved: false`: непустой `prompt` (prompt-only) разрешает пустой или частичный `answers`. Путь доставленного feedback пишется в payload `plan.feedback` необязательным `feedback_path`: старые журналы без него читаются, а адаптер материализует feedback при пустом пути идемпотентно по `feedback_id`. Восстановление из журнала сохраняет pending feedback для повторного черновика из `Drafting` и возобновляет нарезку из `Slicing`: `plan.approved` повторно публикуется только при его отсутствии (ровно один раз), `tasks.sliced` — ровно один раз, `max_iterations` восстановлением не растёт. Параметры цикла задаются секцией `plan` файла `.claude/ai-runner.yaml`.

### Git и слияние

`ai-runner` выполняет локальные коммиты в ветках `feat/<sprint-id>/<NNNN>` и `git merge --ff-only` в локальную ветку `sprint/<sprint-id>` через выделенный integration-worktree. `git push` и `git reset --hard` из оркестратора запрещены; публикацию веток выполняет разработчик вручную. Подробности — в [ADR 0002](adr/0002-orchestrator-merge-authority.md).

### Реакция внешних адаптеров на эскалацию

Внешние адаптеры (UI, CI, сторонние детерминированные оркестраторы) обрабатывают эскалацию к аналитику из `core-workflow` только по существующим сигналам и не требуют новых кодов выхода и событий:

* `awaiting_approval` + `questions` (код `3`) — `plan` ожидает утверждения перед нарезкой: адаптер показывает вопросы из `plan.ready` и доставляет ответ через `--feedback`/`--prompt` либо утверждает через `--approve`. Точка эскалации `create-task` перед нарезкой использует тот же сигнал и не публикует новых событий.
* `blocked` (код `1`, событие `task.blocked`, FSM `Blocked`) — блок задачи в `run`/`daemon`: адаптер сообщает о блокере и оставляет задачу в `Blocked`. Эскалация из `run-task`/`run-sprint` не меняет `status` задач, `active_agent` и счётчик `attempt` и не публикует событий.

Новые коды выхода, события и поля `schema_version` для эскалации не вводятся: набор кодов `0/1/2/3`, `schema_version: 1` и события `plan.*`/`task.*` остаются неизменными; в headless-режиме меню выводится текстом, `Skill` не вызывается, а шаг завершается без ожидания пользователя.

### Ограничения MVP

* Review одной задачи выполняется последовательно: `security-reviewer` → `reviewer`; параллелизм допускается только между разными задачами (см. [ADR 0001](adr/0001-orchestrator-exec-step-serialization.md)).
* Реализованы только локальные файловые адаптеры `FileTaskSource`, `FilePlanSource` и `JSONLFileSink`; сетевых адаптеров (NATS JetStream, gRPC) нет.
* `daemon` — polling-цикл без сетевого API, UI и распределённого запуска.
* Ручной `plan --approve` только нарезает задачи и не запускает исполнение; автоматический handoff после `tasks.sliced` выполняет только `daemon` (см. [ADR 0003](adr/0003-orchestrator-interactive-planning.md)).
