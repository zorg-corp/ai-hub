# Оркестратор `ai-runner`

Go-модуль `orchestrator/` реализует детерминированный оркестратор конвейера `core-workflow`: он читает очередь задач подключённого репозитория, запускает шаги ролей через `claude -p`, изолирует каждую задачу в `git worktree` и сливает результат в ветку спринта. Бинарник `ai-runner` собирается в `ai-hub`, а подключаемый репозиторий хранит только конфигурацию и артефакты.

## 1. Назначение и модель Control Plane / Data Plane

* **Control Plane** — бинарник `ai-runner` и его пакеты: планировщик, FSM, запуск агентов, Merge Queue. Код Control Plane живёт только в `ai-hub`.
* **Data Plane** — подключённый рабочий репозиторий: файл `.claude/ai-runner.yaml`, очередь `.ai-workspace/tasks/`, журнал `.ai-workspace/events.jsonl`, отчёты и вердикты `.ai-workspace/reports/`, рабочие деревья `.worktrees/`. Data Plane не содержит Go-кода оркестратора.
* **Источник истины** — YAML-шапки задач и журнал событий. Шаги агентов читают и атомарно перезаписывают шапку задачи (`status`, `active_agent`), поэтому для одной задачи одновременно выполняется ровно один шаг, а параллелизм допускается только между разными задачами (см. [ADR 0001](../docs/adr/0001-orchestrator-exec-step-serialization.md)).
* **Границы полномочий** — оркестратор выполняет только локальные коммиты и `git merge --ff-only` в собственных worktree; `git push` и `git reset --hard` запрещены (см. [ADR 0002](../docs/adr/0002-orchestrator-merge-authority.md)).

## 2. Структура пакетов и зоны ответственности

| Пакет | Зона ответственности |
| :--- | :--- |
| `cmd/ai-runner` | Точка входа, разбор команд и флагов, коды выхода, сборка зависимостей (`buildEngine`) и файловые адаптеры портов в `adapters.go`. |
| `internal/model` | Доменные типы: `SprintID`, `TaskID`, `Role`, `Status`, `Task`, `Event`, `Config`; валидация идентификаторов и ролей. |
| `internal/config` | Загрузка и валидация `.claude/ai-runner.yaml`, дефолты, строгий разбор (неизвестные ключи отклоняются), переопределения моделей. |
| `internal/proc` | Безопасный запуск дочерних процессов через `exec.CommandContext`: allowlist окружения, группа процессов, `SIGTERM` → `SIGKILL`, grace-период. |
| `internal/gitx` | Обёртка над `git`: argv-массивы без `sh -c`, allowlist окружения, `CommandError` с кодом выхода и stderr. |
| `internal/store` | Файловые адаптеры Data Plane: `FileTaskSource`, `FileTaskWriter`, `FilePlanSource`, `JSONLFileSink`; чтение/запись YAML-шапок, append-only журнал, replay, файловые блокировки. |
| `internal/plan` | Контур планирования: чистый FSM (`New`/`Drafting`/`AwaitingFeedback`/`Slicing`/`ReadyToRun`/`Blocked`), гибридный `Feedback`, `Question`, восстановление из журнала, порты `TaskSource`/`EventLog`/`Agent` и сервис итераций. |
| `internal/fsm` | Конечный автомат задачи: состояния, вердикты, переходы, лимиты попыток и попыток слияния, порт `EventSink`. |
| `internal/scheduler` | Волновой DAG-планировщик: готовность по `depends_on`, семафор `max_workers`, недостижимые задачи, пер-задачные блокировки, события `task.started`/`task.finished`. |
| `internal/sandbox` | `GitWorktreeSandbox`: идемпотентный `Ensure`, создание/удаление worktree и ветки `feat/<sprint-id>/<NNNN>`. |
| `internal/worker` | `ClaudeRunner` (`AgentRunner`): формирование argv вызова `/core-workflow:exec-step`, таймауты по роли, парсинг JSON-результата, диагностика `ExitCode`/`Stderr`. |
| `internal/merge` | Merge Queue: единый диспетчер слияний, integration-worktree, rebase, проверки, `merge --ff-only`, очистка. |
| `internal/engine` | Композиция конвейера: replay журнала, восстановление состояния, шаги FSM, изоляция вердиктов, события `step.*`/`merge.*`/`task.blocked`, диагностика сбоев. |

## 3. Логика работы

### 3.1 Волновой DAG-планировщик

1. `engine.Run` проигрывает `events.jsonl`, читает задачи спринта из `.ai-workspace/tasks/<sprint-id>/<role>/` и восстанавливает счётчики попыток.
2. Задачи со статусом `done`/`blocked` сразу фиксируются в графе; зависимые от `blocked`/`unreachable` задачи помечаются `unreachable`, циклы также становятся `unreachable`.
3. Планировщик формирует «волну» задач, у которых все `depends_on` имеют статус `done`, и запускает их параллельно.
4. Параллелизм ограничен семафором `max_workers`; событие `task.started` публикуется только после захвата слота семафора.
5. Внутри задачи шаги сериализованы пер-задачным `sync.Mutex`: одновременно выполняется ровно один шаг, поэтому `status`/`active_agent` в шапке не конкурируют.
6. По завершении волны определяются `done`/`blocked`, затем строится следующая волна. Итог содержит `completed`, `blocked`, `unreachable` и причины `failures`.

### 3.2 Конечный автомат задачи (FSM)

```text
New ──(coder)──► Coding ──► Testing ──PASS──► SecurityReview ──APPROVED──► CodeReview ──APPROVED──► Merging ──SUCCESS──► Done
                  ▲            │ FAIL / CHANGES_REQUESTED (retry)                                  │
                  │            └──────────────────────────────────────────────────────────────────┤
                  │                                                                                │ CONFLICT / CHECKS_FAILED
              Rework ◄──────────────────────────── (merge attempts не исчерпаны) ─────────────────┘
                  │
                  └──► Testing

Любой шаг: status=blocked или verdict=BLOCKED ──► Blocked
Исчерпан MaxAttempts (tester/reviewer/security) или MaxMergeAttempts ──► Blocked
```

| Состояние | Роль шага | Успешный переход | Возврат/блокировка |
| :--- | :--- | :--- | :--- |
| `New` | — | `Coding` для роли `coder`, `Testing` для роли `tester` | Другие роли не могут стартовать конвейер |
| `Coding` | `coder` | `Testing`, если шапка стала `review` | `status: blocked` → `Blocked` |
| `Testing` | `tester` | `PASS` → `SecurityReview` | `FAIL` → `Coding` (инкремент `attempts`) или `Blocked` при лимите; `BLOCKED` → `Blocked` |
| `SecurityReview` | `security-reviewer` | `APPROVED` → `CodeReview` | `CHANGES_REQUESTED` → `Coding` или `Blocked` при лимите; `BLOCKED` → `Blocked` |
| `CodeReview` | `reviewer` | `APPROVED` → `Merging` | `CHANGES_REQUESTED` → `Coding` или `Blocked` при лимите; `BLOCKED` → `Blocked` |
| `Merging` | Merge Queue | `SUCCESS` → `Done` | `CONFLICT`/`CHECKS_FAILED` → `Rework` (инкремент `merge_attempts`) или `Blocked` при лимите |
| `Rework` | `coder` | `Testing`, если шапка стала `review` | `status: blocked` → `Blocked` |
| `Done`, `Blocked` | — | Терминальные состояния | Переходы отсутствуют |

Особенности:

* Лимиты `max_attempts` и `max_merge_attempts` считаются раздельно; счётчики восстанавливаются из журнала событий.
* Перед каждым шагом не-`coder` роли предыдущий файл вердикта архивируется в `.ai-workspace/reports/<sprint-id>/<role>/archive/<NNNN>-attempt-<N>-merge-<M>.md`, поэтому устаревший `PASS`/`APPROVED` не может продвинуть новую попытку.
* `engine` читает вердикт после завершения шага и нормализует его по роли: `tester` — `PASS`/`FAIL`/`BLOCKED`, `reviewer` и `security-reviewer` — `APPROVED`/`CHANGES_REQUESTED`/`BLOCKED`. Противоречие «approve при `status: blocked`» блокирует задачу.
* При сбое шага событие `step.finished` получает `status: blocked`, `exit_code` и `stderr` дочернего процесса (обрезанный до 4096 байт по границе UTF-8), а `task.blocked` фиксирует причину с кодом выхода.

### 3.3 Изоляция в `git worktree`

* Для каждой задачи создаётся worktree `.worktrees/wt-<sprint-id>-<NNNN>` на ветке `feat/<sprint-id>/<NNNN>` от `base_branch`.
* `GitWorktreeSandbox.Ensure` идемпотентен: повторный запуск проверяет регистрацию worktree, наличие каталога и текущую ветку; отсутствующий каталог восстанавливается через `git worktree prune` и повторное добавление.
* Шаги `claude -p` выполняются в каталоге worktree задачи, поэтому изменения не затрагивают основной checkout.
* Worktree задачи удаляется после успешного слияния; при конфликте и возврате на доработку сохраняется для продолжения работы.

### 3.4 Merge Queue

2. Проверяется, что task-worktree зарегистрирован, находится на ветке `feat/...` и чист (нет незавершённых git-операций).
3. Integration-worktree `.worktrees/_integration` готовится на ветке `sprint/<sprint-id>`; при отсутствии ветка создаётся от `base_branch`.
4. Task-ветка ребейзится на ветку спринта; при конфликте выполняется `git rebase --abort`, integration-worktree сбрасывается, результат — `rework` с видом `CONFLICT`.
5. В worktree задачи последовательно выполняются команды `checks` (argv-массивы, без shell); при провале результат — `rework` с видом `CHECKS_FAILED`.
6. Выполняется `git merge --ff-only` в integration-worktree; затем task-worktree удаляется, а ветка задачи удаляется только при `keep_task_branches: false` и только если она полностью слита в ветку спринта.
7. Ошибки инфраструктуры, отмена контекста и провал `ff-only` переводят задачу в `blocked`, но integration-worktree в этих случаях гарантированно сбрасывается. Ошибка очистки после успешного слияния не меняет исход `merged`, а попадает в `reason`.

`.ai-workspace/memory/**` оркестратор не коммитит и не считает признаком «грязного» worktree: граф знаний исключён из `git add -A` рабочей ветки задачи (pathspec `:(exclude).ai-workspace/memory`) и из `git status --porcelain` dirty-check, поэтому изменённый граф не попадает в коммит задачи и не блокирует merge. Локальные изменения памяти в worktree задачи сбрасываются перед коммитом, чтобы rebase и удаление worktree оставались работоспособными. MCP-сервер памяти наследует `AI_WORKSPACE_ROOT` и пишет граф в основной checkout, а не в worktree задачи; коммит графа выполняет разработчик отдельно от задач (см. [ADR 0006](../docs/adr/0006-knowledge-graph-memory-contract.md)).

### 3.5 Интерактивный цикл планирования

Отдельный от исполнения Human-in-the-Loop контур (см. [ADR 0003](../docs/adr/0003-orchestrator-interactive-planning.md)):

```text
New ──statement.submitted──► Drafting ──plan.ready──► AwaitingFeedback
                                 ▲                          │
                                 │                    plan.feedback (approved=false)
                                 └──────────────────────────┘
                                                        │ plan.feedback + plan.approved (approved=true)
                                                        ▼
                                                     Slicing ──tasks.sliced──► ReadyToRun

Любая ошибка агента, явная блокировка или превышение plan.max_iterations ──► Blocked
```

* **Команды.** `FilePlanSource` читает существующие постановки `.ai-workspace/reports/<sprint-id>/statements/<NNNN>-*.md` и файлы обратной связи `.ai-workspace/plan/<sprint-id>/<NNNN>/feedback-<NNNN>.json`; `plan.Service` идемпотентно проигрывает команды по журналу.
* **Feedback.** Контракт `{feedback_id, sprint, statement, answers, prompt, approved}`: ключи `answers` обязаны совпадать с `id` вопросов, значение либо входит в `options`, либо при `allow_free_text: true` является непустым текстом; `prompt` ограничен 64 КиБ без нулевых байтов; полный набор ответов требуется только при пустом `prompt` и `approved: false` — непустой `prompt` (prompt-only) разрешает пустой или частичный `answers`, а `approved: true` допустим без ответов. Ошибка валидации отклоняется без изменения состояния: план остаётся в `AwaitingFeedback`, plan-события не публикуются. Путь доставленного файла пишется в payload `plan.feedback` необязательным полем `feedback_path`; журналы без него читаются, а `planAgent` при пустом пути материализует feedback через `WriteFeedback` (идемпотентно по `feedback_id`).
* **События.** В общий `.ai-workspace/events.jsonl` пишутся `statement.submitted`, `plan.ready`, `plan.feedback`, `plan.approved`, `tasks.sliced`; поля `task_id`, `role`, `status` у них пустые, и `engine` не меняет по ним прогресс задач.
* **Сессии.** `worker` извлекает `session_id` из JSON-конверта `claude -p` и добавляет `--resume`; при недоступности сессии выполняется ровно одна повторная попытка без `--resume`, а в payload события появляется `resume_fallback: true`.
* **Восстановление.** `statement.submitted` без `plan.ready` → `Drafting` с сохранёнными `PendingFeedback` и `feedback_path` (повторный черновик использует их, не дублируя `plan.feedback`); последний `plan.ready` без `plan.feedback` → `AwaitingFeedback` с `session_id`, `plan_path` и `questions`; `plan.approved` без `tasks.sliced` → `Slicing`; `tasks.sliced` → `ReadyToRun` без повторной нарезки. Из `Slicing` шаг нарезки возобновляется с approved feedback: `plan.approved` публикуется только при отсутствии в журнале (ровно один раз), `tasks.sliced` — ровно один раз, а `max_iterations` восстановлением не растёт.
* **Sidecar.** Машинное состояние плана хранится в `.ai-workspace/reports/<sprint-id>/architect/<NNNN>-<slug>-plan.json` и обновляется последним; Markdown-план остаётся человекочитаемым документом.

## 4. Команды, флаги и коды выхода

```text
ai-runner run --sprint=<sprint-id> [--max-workers=<n>] [--config=<path>] [--workspace=<dir>] [--model <role>=<name>]... [--dry-run]
ai-runner daemon --sprint=<sprint-id> [--interval=<duration>] [--max-workers=<n>] [--config=<path>] [--workspace=<dir>]
ai-runner plan --sprint=<sprint-id> --statement=<NNNN> [--feedback=<path.json> | --prompt=<text> | --approve] [--config=<path>] [--workspace=<dir>]
ai-runner version
```

Флаги `run`:

* `--sprint=<sprint-id>` — обязательный идентификатор спринта (`sprint-NN`).
* `--max-workers=<n>` — максимальное число параллельных задач, минимум `1`.
* `--config=<path>` — путь к YAML-конфигурации; по умолчанию `.claude/ai-runner.yaml`.
* `--workspace=<dir>` — корень `.ai-workspace/`; по умолчанию `AI_WORKSPACE_ROOT`, затем текущий каталог.
* `--model <role>=<name>` — переопределение модели роли, флаг повторяемый; допустимы `coder`, `tester`, `reviewer`, `security-reviewer`.
* `--dry-run` — печать разрешённого плана без запуска шагов.

Флаги `daemon` (совпадают с `printDaemonUsage`):

```text
daemon flags:
  --sprint=<sprint-id>      required sprint identifier
  --interval=<duration>     queue polling interval, default 30s
  --max-workers=<n>         maximum parallel tasks
  --config=<path>           configuration file path, relative to cwd
  --workspace=<dir>         workspace root override
```

* `run` выполняет один прогон спринта до `done`/`blocked` и печатает сводку; это чисто исполнительная команда.
* `daemon` на каждом тике сначала обрабатывает команды планирования, затем запускает `engine.Run`, если после `tasks.sliced` план перешёл в `ReadyToRun` или в очереди появились задачи; цикл продолжается до `SIGINT`/`SIGTERM`, а при отмене дочерние группы процессов завершаются, worktree сохраняются для продолжения.
* `plan` выполняет один шаг цикла планирования: первый запуск без обратной связи печатает `plan_path`, `questions` и `session_id` и завершается кодом `3`; `--feedback=<path.json>` доставляет гибридный ответ (несовместим с `--prompt` и `--approve`); `--prompt` и `--approve` создают файл обратной связи в `.ai-workspace/plan/`; `--prompt` работает без ответов на вопросы (prompt-only), а частичные `answers` допустимы при непустом `prompt`; `--approve --prompt` допустим. `--approve` только нарезает задачи, печатает `task_ids` и завершается кодом `0`, не запуская исполнение.
* Флаги `plan` проверяются с учётом состояния: `New`/`Drafting`/`Blocked` принимают только запуск без флагов (черновик, восстановление черновика с сохранённым feedback или no-op с печатью состояния); `AwaitingFeedback` принимает `--feedback`/`--prompt` (итерация), `--approve` (нарезка) и `--approve --prompt` (нарезка с финальным prompt); `Slicing` — только отсутствие флагов или чистый `--approve` (возобновление нарезки); `ReadyToRun` — отсутствие флагов или `--approve` (идемпотентный no-op с печатью `task_ids`). Несовместимые с состоянием флаги завершаются кодом `2` без plan-событий.
* `version` печатает `ai-runner <version>`; версия встраивается при сборке (`bin/build-runner.sh`), при недоступности Git используется `0.1.0`.

Коды выхода:

* `0` — все задачи спринта `done`; для `daemon` — также штатное завершение по сигналу; для `plan` — успешная нарезка (`task_ids`) либо идемпотентный `ReadyToRun` без `--feedback`/`--prompt`.
* `1` — прогон незавершён: есть `blocked`/`unreachable`/`failures` или ошибка выполнения; для `plan` — только план в состоянии `Blocked`.
* `2` — ошибка аргументов, конфигурации, workspace, отсутствующая постановка, ошибка валидации feedback или флаги, несовместимые с состоянием плана (план при этом не меняется, plan-события не публикуются); сюда же относится остаточное промежуточное состояние `Drafting`/`Slicing` после шага.
* `3` — `plan` ожидает утверждения (`AwaitingFeedback`).

### Реакция внешних адаптеров на эскалацию

Внешние адаптеры (UI, CI, сторонние детерминированные оркестраторы) обрабатывают эскалацию к аналитику из `core-workflow` только по существующим сигналам и не требуют новых кодов выхода и событий:

* `awaiting_approval` + `questions` (код `3`) — `plan` ожидает утверждения перед нарезкой: адаптер показывает вопросы из `plan.ready` и доставляет ответ через `--feedback`/`--prompt` либо утверждает через `--approve`. Точка эскалации `create-task` перед нарезкой использует тот же сигнал и не публикует новых событий.
* `blocked` (код `1`, событие `task.blocked`, FSM `Blocked`) — блок задачи в `run`/`daemon`: адаптер сообщает о блокере и оставляет задачу в `Blocked`. Эскалация из `run-task`/`run-sprint` не меняет `status` задач, `active_agent` и счётчик `attempt` и не публикует событий.

Новые коды выхода, события и поля `schema_version` для эскалации не вводятся: набор кодов `0/1/2/3`, `schema_version: 1` и события `plan.*`/`task.*` остаются неизменными; в headless-режиме меню выводится текстом, `Skill` не вызывается, а шаг завершается без ожидания пользователя.

### Формат `.claude/ai-runner.yaml`

Файл опционален; при отсутствии используются дефолты, неизвестные ключи отклоняются.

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

Вызов шага формируется как:

```text
claude -p "/core-workflow:exec-step <sprint-id>/<NNNN> --role=<role>" \
  --add-dir <workspace-root> --model <model> --output-format json \
  --json-schema '{"type":"string"}' --permission-mode <mode> [extra_args...]
```

## 5. Пошаговый сценарий на подключённом репозитории

1. **Инициализация Data Plane.** В целевом репозитории выполните `./bin/init-project.sh ../my-service --stack=go --worktrees`: скрипт создаёт `AGENTS.md`, `CLAUDE.md`, `.claude/settings.json`, `.claude/rules/workspace-paths.md`, `docs/index.md` и добавляет `.worktrees/` в `.gitignore`. Для уже существующего проекта каталог добавляет `./bin/init-worktree.sh ../my-service`.
2. **Сборка Control Plane.** В `ai-hub` выполните `./bin/build-runner.sh --output ~/.local/bin/ai-runner`.
3. **Конфигурация.** При необходимости создайте `.claude/ai-runner.yaml` в целевом репозитории (см. раздел 4); без файла используются дефолты.
4. **Создание постановки.** Через `core-workflow` (`/core-workflow:create-task`) исходная постановка сохраняется в `.ai-workspace/reports/sprint-01/statements/<NNNN>-<slug>.md`; файл неизменяем и создаётся внешним адаптером, UI или `create-task`.
5. **Планирование.** `ai-runner plan --sprint=sprint-01 --statement=0001` создаёт черновик плана, печатает `plan_path`, `questions` и `session_id` и завершается кодом `3`. Ответы доставляются `--feedback=<path.json>` или `--prompt`; `ai-runner plan --sprint=sprint-01 --statement=0001 --approve` нарезает задачи и печатает `task_ids` (код `0`). `daemon` делает то же автоматически и после `tasks.sliced` сразу запускает исполнение на том же тике.
6. **Создание задач.** Утверждённая нарезка создаёт `.ai-workspace/tasks/sprint-01/<role>/<NNNN>-<slug>.md` с YAML-шапкой (`status`, `depends_on`, `report_path`, `test_cases`).
7. **Проверка плана.** Из корня целевого репозитория: `ai-runner run --sprint=sprint-01 --dry-run` — печатает задачи, роли, статусы и зависимости без запуска.
8. **Прогон.** `ai-runner run --sprint=sprint-01` или `ai-runner daemon --sprint=sprint-01 --interval=30s` для постоянной обработки планирования и опроса очереди.
9. **Артефакты.** Шапки задач получают финальные `status`; вердикты сохраняются в `.ai-workspace/reports/sprint-01/{tester,reviewer,security}/<NNNN>.md` (архив прошлых попыток — в `archive/`); события пишутся в `.ai-workspace/events.jsonl`; результаты сливаются в локальную ветку `sprint/sprint-01`; временные worktree удаляются.
10. **Ручное слияние.** Разработчик вручную выполняет в основном checkout:

   ```bash
   git checkout main
   git merge sprint/sprint-01
   ```

   `git push` оркестратор не выполняет; публикация ветки остаётся ручной операцией разработчика.

## 6. Точки расширения (Ports & Adapters)

Движок зависит только от интерфейсов, поэтому файловую реализацию можно заменить сетевой без изменения FSM и планировщика (см. [ADR 0001](../docs/adr/0001-orchestrator-exec-step-serialization.md)).

| Порт | Контракт | Текущая реализация |
| :--- | :--- | :--- |
| `TaskSource` | `Tasks(ctx, sprint)` — чтение очереди задач | `store.FileTaskSource` (адаптер в `cmd/ai-runner/adapters.go`) |
| `TaskState` | `Status`, `SetStatus`, `Verdict`, `ResetVerdict` — шапка задачи и вердикты | `fileTaskState` в `cmd/ai-runner/adapters.go` |
| `EventSink` / `EventLog` | `Emit`, `Replay` — публикация и проигрывание событий | `store.JSONLFileSink`, адаптер `eventLog` |
| `plan.TaskSource` | `Pending(ctx, sprint)` — команды планирования (постановки и feedback) | `store.FilePlanSource` |
| `plan.EventLog` | `Emit`, `Replay` — plan-события в общем журнале | `store.JSONLFileSink`, адаптер `planEventLog` |
| `plan.Agent` | `Run(ctx, request)` — шаг `plan-step` с `SessionID`, `Approved` и `Feedback` | `worker.ClaudeRunner` в режиме `plan`, адаптер `planAgent` |
| `AgentRunner` / `Agent` | запуск шага роли и возврат `Status`/`Verdict`/`ExitCode`/`Stderr` | `worker.ClaudeRunner`, адаптер `claudeAgent` |
| `Sandbox` | `Ensure(ctx, sprint, task)` — изолированное рабочее дерево | `sandbox.GitWorktreeSandbox`, адаптер `worktreeSandbox` |
| `Merger` | `Merge(ctx, sprint, task)` — исход слияния `merged`/`rework`/`blocked` | `merge.Queue`, адаптер `mergeQueue` |

Все адаптеры собираются в `buildEngine` (`orchestrator/cmd/ai-runner/adapters.go`), контур планирования — в `buildPlanDependencies`. Сетевые адаптеры (NATS JetStream, gRPC, UI) в MVP не реализованы: они добавляются как новые реализации этих портов в `cmd/ai-runner` или отдельном пакете `internal/...` и подключаются при сборке, не протекая файловыми путями в `internal/engine` и `internal/plan`.

## 7. Восстановление после сбоев

1. **Replay журнала.** При каждом `run`/цикле `daemon` движок проигрывает `events.jsonl`: восстанавливает `attempts`, `merge_attempts`, незавершённые роли и последний завершённый шаг, по которому выбирает стартовое состояние FSM. Задачи в `done` повторно не выполняются, а их зависимые корректно становятся готовыми.
2. **Незавершённые шаги.** Если задача осталась в `in_progress`, но в журнале нет завершённого шага (или шаг открыт), она считается «зависшей» и переводится в `blocked` с причиной `stale in_progress without a completed step`; повторный запуск агента не выполняется, чтобы не дублировать побочные эффекты.
3. **Разблокировка `blocked`.** Устраните причину (конфликт, падение проверок, ошибка конфигурации), затем в YAML-шапке задачи выставьте `status: in_progress` для продолжения с последнего завершённого шага или `status: pending` для перезапуска конвейера с начала. Счётчики попыток берутся из журнала; для полного сброса лимитов архивируйте `events.jsonl` и сбросьте задачу в `pending`.
4. **Целостность `events.jsonl`.** Перед append проверяется последний байт файла: при отсутствии `\n` корректная последняя строка дополняется переводом строки, а незавершённый фрагмент обрезается. Replay игнорирует незакрытую последнюю строку, поэтому обрыв записи не ломает восстановление.
5. **Очистка `.worktrees/`.** Посмотрите список: `git worktree list --porcelain`. Удалите оставшиеся task-worktree командой `git worktree remove --force .worktrees/wt-<sprint-id>-<NNNN>`, затем выполните `git worktree prune`. Integration-worktree `.worktrees/_integration` сбрасывается автоматически при ошибке ребейза, провале проверок и отмене контекста; вручную его можно удалить той же парой команд. Незавершённые ветки `feat/<sprint-id>/<NNNN>` удаляются через `git branch -D`.
6. **Контур планирования.** `plan.Service` восстанавливает состояние из тех же `events.jsonl`: `statement.submitted` без `plan.ready` возвращает `Drafting` вместе с сохранёнными `PendingFeedback`/`feedback_path` и повторяет черновик с этим feedback; последний `plan.ready` без `plan.feedback` — `AwaitingFeedback` с `session_id`, `plan_path` и `questions`; `plan.approved` без `tasks.sliced` — `Slicing`, из которого шаг нарезки возобновляется по approved feedback; `tasks.sliced` — `ReadyToRun`. Повторная доставка постановки или feedback с тем же идентификатором идемпотентна; `plan.approved` при восстановлении публикуется заново только если его нет в журнале (ровно один раз), `tasks.sliced` публикуется ровно один раз, а `max_iterations` восстановлением не увеличивается. При недоступности `--resume` выполняется одна повторная попытка без сессии, помеченная `resume_fallback: true`.
7. **Отмена и сигналы.** `SIGINT`/`SIGTERM` отменяют контекст: дочерние группы процессов завершаются (`SIGTERM`, затем `SIGKILL` после grace-периода), task-worktree сохраняются для resume, integration-worktree при слиянии сбрасывается.

## 8. Ограничения MVP

* Review одной задачи последователен: `security-reviewer` → `reviewer`; параллелизм допускается только между разными задачами ([ADR 0001](../docs/adr/0001-orchestrator-exec-step-serialization.md)).
* Реализованы только локальные файловые адаптеры; сетевых (NATS JetStream, gRPC) и UI нет.
* `daemon` — polling-цикл без распределённого запуска; лимиты попыток и слияний задаются конфигурацией.
* Разные постановки в MVP планируются последовательно; ручной `plan --approve` не запускает исполнение — handoff выполняет только `daemon`.
* `git push` и `git reset --hard` из оркестратора запрещены; слияние выполняется только локально ([ADR 0002](../docs/adr/0002-orchestrator-merge-authority.md)).
