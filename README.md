# Ai-hub

Центральный репозиторий переиспользуемых плагинов, субагентов, скиллов и шаблонов инициализации проектов для **Claude Code** (с поддержкой совместимости с **Cursor**). Превращает хаотичную генерацию кода в детерминированный, проверяемый и воспроизводимый конвейер с разделением ответственности ролей, изоляцией контекста и контролем качества.

## Конвейер разработки (SDLC Pipeline)

```text
[Задача / Идея]
       │
       ▼
┌─────────────────┐     1. План, аудит, ADR и нарезка задач
│   @architect    │ ──► (строго до изменения исходного кода)
└────────┬────────┘
         │  [Утверждение человеком]
         ▼
┌─────────────────┐     2. Реализация строго в рамках скоупа
│     @coder      │ ──► + актуализация docs/
└────────┬────────┘
         │
         ▼
┌─────────────────┐     3. Покрытие закрытого списка test_cases
│     @tester     │ ──► (бюджет 3–6 кейсов) и прогон тестов
└────────┬────────┘
         │
         ▼
┌─────────────────┐     4. Глубокое ревью диффа + @security-reviewer
│    @reviewer    │ ──► (возврат на доработку при changes_requested)
└────────┬────────┘
         │
         ▼
[Ручной Git Commit / Merge Request] ──► [Архивация спринта + метрики времени]
```

## Структура репозитория

```text
ai-hub/
├── bin/
│   ├── lib/                     # Переиспользуемые модули инициализации (common, gitignore, hooks)
│   ├── build-runner.sh          # Сборка Go-оркестратора ai-runner
│   ├── init-project.sh          # CLI-инициализатор: конфиги, .gitignore, git-хуки, опционально .worktrees/
│   └── init-worktree.sh         # Добавляет .worktrees/ в .gitignore существующего проекта
├── docs/                        # Индекс документации и ADR оркестратора
├── orchestrator/                # Go-оркестратор ai-runner (Control Plane)
├── plugins/
│   ├── core-workflow/           # Ядро: конвейер ролей, очереди задач, отчёты, ADR и хуки безопасности
│   ├── go-stack/                # Профиль Go: идиомы, concurrency, микросервисы, security-reviewer
│   ├── symfony-ddd/             # Профиль PHP/Symfony: DDD/CQRS, Doctrine (защита от N+1), security-reviewer
│   ├── frontend-ts/             # Профиль Frontend: архитектура UI, строгий TS, API-слой, security-reviewer
│   ├── ml-engineering/          # Профиль ML: ClickHouse/Spark/MLflow, защита от data leakage, эксперименты
│   ├── time-tracking/           # Автоматический учёт чистого времени по интервалам статусов задач
│   ├── context7/                # Интеграция MCP Context7 для получения актуальной документации библиотек
│   ├── memory/                  # Автономный MCP Knowledge Graph и версионируемый граф знаний проекта
│   ├── sequential-thinking/     # Автономный MCP Sequential Thinking: гипотезы, ветвление сценариев, аудиты
│   ├── fetch/                   # Автономный MCP Web Fetch: внешние спецификации и документация API
│   └── analyst/                 # Опциональный слой аналитики: обсуждения, гипотезы, handoff в create-task
├── project-skeleton/            # Шаблоны AGENTS.md, CLAUDE.md, settings.json и правил для целевого проекта
├── shared-rules/                # Общие базовые соглашения и стандарты качества
├── .claude-plugin/              # Манифесты совместимости с Claude Code
└── .cursor-plugin/              # Манифесты совместимости с Cursor
```

## Архитектура

Система разделена на 3 слоя по принципу **«Механизм в плагинах — Политика и контекст в репозитории»**:

1. **Ядро (`plugins/core-workflow`)** — универсальный конвейер разработки (`architect` → `coder` → `tester` → `reviewer`), управление очередями задач, отчетами, ADR и защита от сбоев.
2. **Стековые, процессные и MCP-расширения (`plugins/*`)** — подключаются опционально под стек или задачи проекта (`symfony-ddd`, `go-stack`, `frontend-ts`, `ml-engineering`, `time-tracking`, `analyst`), а также автономные MCP-интеграции (`context7`, `memory`, `sequential-thinking`, `fetch`).
3. **Проект (`project-skeleton/`)** — локальные `AGENTS.md`, `CLAUDE.md`, `.claude/settings.json` и `.claude/rules/*.md` конкретного репозитория. Локальные правила проекта всегда имеют высший приоритет.

---

## Быстрый старт: подключение нового проекта

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project --stack=go
```

### Указать набор модулей:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project \
  --stack=go \
  --modules="api-gateway,order-service,billing-service" \
  --client="api-gateway" \
  --time-tracking \
  --context7
```

### Включить аналитику и MCP-расширения:

```bash
curl -fsSL https://raw.githubusercontent.com/zorg-corp/ai-hub/main/bin/init-project.sh | bash -s -- my-project \
  --stack=go \
  --analyst \
  --memory \
  --sequential-thinking \
  --fetch
```

### Доступные опции:
* `--stack=symfony` PHP / Symfony проект
* `--stack=go` Go-сервис или CLI-утилита
* `--stack=frontend` Фронтенд-приложение (Angular / Vue / React / TS)
* `--stack=go,frontend` Монорепозиторий с несколькими стеками
* `--stack=ml` ML / RecSys проект с трекингом экспериментов
* `--time-tracking` Учёт времени
* `--context7` MCP Context7 для получения актуальной документации библиотек
* `--analyst` Слой аналитики до постановки задач и эскалации блокеров: субагент `analyst:analyst`, скиллы `/analyst:*` и one-shot `/analyst:consult`
* `--memory` Автономный MCP Knowledge Graph (`@modelcontextprotocol/server-memory`) и версионируемый граф знаний
* `--sequential-thinking` Автономный MCP Sequential Thinking для гипотез, ветвления сценариев и аудитов
* `--fetch` Автономный MCP Web Fetch (`uvx mcp-server-fetch`) для внешних спецификаций и документации API
* `--modules` Модули в проекте
* `--worktrees` Добавить `.worktrees/` в `.gitignore` для изоляции `git worktree`

### Локальная инициализация:

Из корня `ai-hub` запустите скрипт, указав путь к проекту, стек и список сервисов:
```bash
./bin/init-project.sh ../my-service --stack=go --modules="api-gateway,order-service,billing-service" --client="api-gateway" --time-tracking
```

### Что сделает `init-project.sh`:
1. Развернет `AGENTS.md`, `CLAUDE.md`, `.claude/settings.json` и `.claude/rules/workspace-paths.md`, подставив название репозитория, команды сборки/проверки, список модулей и клиентские приложения.
2. Сгенерирует навигационный индекс `docs/index.md` вместо пустых директорий.
3. Пополнит `.gitignore` служебными путями Claude Code, переменными окружения (сохраняя `.env.example`) и артефактами выбранного стека (`bin/`, `vendor/`, `node_modules/` и др.); при `--worktrees` — дополнительно `.worktrees/`.
4. Настроит `git pre-commit` хук, блокирующий имена файлов с пробелами.

Для уже существующего проекта каталог `.worktrees/` в `.gitignore` добавляет отдельный скрипт:
```bash
./bin/init-worktree.sh ../my-service
```

Если флаги `--stack`, `--modules` и `--client` переданы при запуске, базовая конфигурация заполняется автоматически — вручную при необходимости дописываются только детали инфраструктуры и назначение модулей. После инициализации откройте проект через `claude` и подтвердите доверие папке (*Trust folder*).

### Внешние детерминированные оркестраторы (`claude -p` + `git worktree`)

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
* Если project settings не загружены (свежий клон или `claude -p` без trust), используйте `claude --plugin-dir ./plugins` или `CLAUDE_CODE_PLUGIN_DIRS`; при необходимости — `CLAUDE_CODE_SYNC_PLUGIN_INSTALL=1`.

## Оркестратор `ai-runner` (Go)

Go-оркестратор `orchestrator/` реализует модель **Control Plane / Data Plane**: бинарник собирается один раз в `ai-hub`, а подключаемый репозиторий хранит только конфигурацию `.claude/ai-runner.yaml` и артефакты `.ai-workspace/`. Навигация по архитектурной документации — [`docs/index.md`](docs/index.md), подробное описание устройства — [`orchestrator/README.md`](orchestrator/README.md).

### Сборка и установка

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
* `plan` — один шаг интерактивного цикла: первый запуск печатает `plan_path`, `questions` и `session_id` (код `3`); `--feedback=<path.json>` доставляет гибридный ответ и несовместим с `--prompt`/`--approve`; `--prompt` работает без ответов на вопросы (prompt-only), а при непустом `prompt` допустимы частичные `answers`; `--approve` (допустим вместе с `--prompt`) только нарезает задачи, печатает `task_ids` и завершается кодом `0`, не запуская исполнение. Флаги проверяются с учётом состояния: `New`/`Drafting`/`Blocked` принимают только запуск без флагов (черновик, восстановление черновика с сохранённым feedback или no-op), `AwaitingFeedback` — `--feedback`/`--prompt` или `--approve`, `Slicing` — отсутствие флагов или чистый `--approve` (возобновление нарезки), `ReadyToRun` — отсутствие флагов или `--approve` (идемпотентный no-op). Несовместимые с состоянием флаги завершаются кодом `2` без plan-событий. Контракт и FSM описаны в [ADR 0003](docs/adr/0003-orchestrator-interactive-planning.md).
* `version` — печать встроенной версии бинарника.
* Флаги: `--sprint` обязателен для `run`, `daemon` и `plan`; `--max-workers` ограничивает параллелизм между задачами; `--config` задаёт путь к YAML-конфигурации (относительный путь трактуется от `cwd`); `--workspace` переопределяет корень `.ai-workspace/` (иначе `AI_WORKSPACE_ROOT`, затем `cwd`); `--model <role>=<name>` повторяем и переопределяет модель роли (`coder`, `tester`, `reviewer`, `security-reviewer`) и поддерживается только в `run`.
* Коды выхода: `0` — все задачи `done` или успешная нарезка `plan --approve` (а также идемпотентный `ReadyToRun` без `--feedback`/`--prompt`); `1` — есть `blocked`/недостижимые задачи, незавершённый прогон или `plan` в состоянии `Blocked`; `2` — ошибка аргументов, конфигурации, workspace, отсутствующая постановка, ошибка валидации feedback или флаги, несовместимые с состоянием плана (включая остаточное промежуточное состояние); `3` — `plan` ожидает утверждения (`AwaitingFeedback`).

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

### События

Журнал `.ai-workspace/events.jsonl` — append-only поток событий с полями `schema_version`, `event_id`, `event`, `project_id`, `sprint_id`, `task_id`, `role`, `status`, `payload`, `timestamp`. Запись идёт под `flock`; при старте журнал проигрывается для восстановления счётчиков попыток и незавершённых шагов. Источник истины — YAML-шапки задач в `.ai-workspace/tasks/`. Цикл планирования публикует в тот же журнал `statement.submitted`, `plan.ready`, `plan.feedback`, `plan.approved` и `tasks.sliced` с пустыми `task_id`/`role`/`status`; эти события не меняют прогресс задач, а `plan.Service` восстанавливает по ним состояние плана и `session_id`.

### Планирование

Пакет `orchestrator/internal/plan` реализует чистый FSM `New → Drafting → AwaitingFeedback → Slicing → ReadyToRun` с терминальным `Blocked`, гибридный `Feedback` и порты `TaskSource`, `EventLog`, `Agent` без файловых путей. Файловые адаптеры `store.FilePlanSource` и `planAgent` собираются в `cmd/ai-runner`; для подключения NATS JetStream или gRPC достаточно реализовать те же порты. `worker` переиспользует `session_id` через `--resume`, а при недоступности сессии делает одну повторную попытку без неё и фиксирует `resume_fallback: true` в payload события. Ошибочный feedback отклоняется с кодом `2`, план остаётся в `AwaitingFeedback`, plan-события не публикуются. Полный набор ответов требуется только при пустом `prompt` и `approved: false`: непустой `prompt` (prompt-only) разрешает пустой или частичный `answers`. Путь доставленного feedback пишется в payload `plan.feedback` необязательным `feedback_path`: старые журналы без него читаются, а адаптер материализует feedback при пустом пути идемпотентно по `feedback_id`. Восстановление из журнала сохраняет pending feedback для повторного черновика из `Drafting` и возобновляет нарезку из `Slicing`: `plan.approved` повторно публикуется только при его отсутствии (ровно один раз), `tasks.sliced` — ровно один раз, `max_iterations` восстановлением не растёт. Параметры цикла задаются секцией `plan` файла `.claude/ai-runner.yaml`.

### Git и слияние

`ai-runner` выполняет локальные коммиты в ветках `feat/<sprint-id>/<NNNN>` и `git merge --ff-only` в локальную ветку `sprint/<sprint-id>` через выделенный integration-worktree. `git push` и `git reset --hard` из оркестратора запрещены; публикацию веток выполняет разработчик вручную. Подробности — в [ADR 0002](docs/adr/0002-orchestrator-merge-authority.md).

### Ограничения MVP

* Review одной задачи выполняется последовательно: `security-reviewer` → `reviewer`; параллелизм допускается только между разными задачами (см. [ADR 0001](docs/adr/0001-orchestrator-exec-step-serialization.md)).
* Реализованы только локальные файловые адаптеры `FileTaskSource`, `FilePlanSource` и `JSONLFileSink`; сетевых адаптеров (NATS JetStream, gRPC) нет.
* `daemon` — polling-цикл без сетевого API, UI и распределённого запуска.
* Ручной `plan --approve` только нарезает задачи и не запускает исполнение; автоматический handoff после `tasks.sliced` выполняет только `daemon` (см. [ADR 0003](docs/adr/0003-orchestrator-interactive-planning.md)).

---

## Состав плагинов

### Синтаксис вызова субагентов и скиллов

| Сущность | Claude Code | Cursor |
| :--- | :--- | :--- |
| **Субагент напрямую** | `@agent-<plugin>:<role>` (напр. `@agent-core-workflow:architect`) | `/<role>` (напр. `/architect`) |
| **Скилл / команда** | `/<plugin>:<skill>` (напр. `/core-workflow:create-task`) | `/<skill>` |

* **Claude Code:** напрямую через `/` запускаются только скиллы. Для прямого `@`-вызова плагинного субагента из чата обязателен префикс `agent-` (`@agent-core-workflow:architect`), при этом в параметре `subagent_type` инструмента `Agent` префикс не используется (`core-workflow:architect`). Для запуска архитектора через слэш-команду с гарантированным уходом в фон используй скилл-обёртку `/core-workflow:create-task`.
* **Cursor:** префикс `agent-` не используется — субагенты и скиллы вызываются через `/` по своему имени (`name`).

### 1. `core-workflow` (включен по умолчанию)
Базовый пайплайн разработки и контракт рабочего пространства. Спринты нумеруются `sprint-NN` (минимум две цифры, `sprint-01`, `sprint-02`, …); активные спринты определяются по директориям очередей и отчётов, а новый спринт автоматически создаётся через `create-task`, если активных спринтов нет.

* **Агенты (`@agent-core-workflow:<role>`):**
  * `architect` — проектирование, аудиты, ADR и декомпозиция задач (строго после утверждения отчета-плана пользователем; без прав на изменение исходного кода). На Этапе 1 до Write-Gate применяет Tree of Thoughts: ветвление 2–3 архитектурных подходов, оценка по влиянию на тесты и контракты, риску возвратов и стоимости поддержки, выбор оптимальной ветки и компактная таблица «Подход / Плюсы / Минусы / Почему выбран или отклонён» в разделе «Архитектурное решение» отчёта-плана; `sequential-thinking` используется только при наличии.
  * `coder` — реализация задач в рамках скоупа, актуализация документации и самопроверка (без права на `git commit`/`push` и временные тесты).
  * `tester` — покрытие закрытого списка `test_cases` (бюджет 3–6 кейсов) и прогон тестов.
  * `reviewer` — глубокое архитектурное и код-ревью диффа, проверка гигиены тестов и документации. Проходит три изолированные линзы в заданном порядке (контракты и тесты; краевые случаи и деградация, включая fallback и headless; синхронизация документации и правил), затем выполняет Self-Critique (Reflexion): расхождение с заявленным контрактом или согласованностью документации возвращается как `CHANGES_REQUESTED`, а не маскируется `NOTE-XX`.
* **Команды и скиллы (`/core-workflow:<skill>`):**
  * `/core-workflow:create-task [--quick] [--sprint=<sprint-id>] <описание | @файл>` — проектирование и нарезка задач через `architect`; исходная постановка пользователя сохраняется дословно и неизменяемо в `.ai-workspace/reports/<sprint-id>/statements/<NNNN>-<slug>.md`, а отчёт-план и задачи ссылаются на неё. Без `--sprint` спринт определяется детерминированно: единственный активный спринт используется, при их отсутствии создаётся новый `sprint-NN` с автоинкрементом; при нескольких активных спринтах команда останавливается и просит уточнить `<sprint-id>`. После Этапа 1 главный контекст выводит меню `AskUserQuestion` с четырьмя вариантами — утвердить план и нарезать задачи `(Recommended)`, ответить на открытые вопросы или внести правки, отправить план аналитику `/analyst:consult`, остановиться на отчёте-плане: это меню — единственное подтверждение Write-Gate, а его вопрос и варианты дублируются текстом. При ошибке `Skill` или отсутствии плагина `analyst` печатается копируемая fallback-команда, и меню повторяется без слота эскалации (три варианта), чтобы не зацикливаться. После нарезки задач (Этап 2 и `--quick`) выводится меню запуска, которое выполняет выбранный пункт через `Skill`: «Запустить весь спринт» вызывает `core-workflow:run-sprint <sprint-id>`, «Запустить первую задачу» — `core-workflow:run-task <sprint-id>/<NNNN>` с фактическими идентификаторами; при ошибке `Skill` печатается копируемая fallback-команда и шаг завершается без зацикливания, а `Skill` разрешён для закрытого перечня из трёх скиллов (`analyst:consult`, `core-workflow:run-sprint`, `core-workflow:run-task`) без изменения Write-Gate. Без `AskUserQuestion` оба меню деградируют до текстового списка вариантов (fallback) и завершают ход без ошибки.
  * `/core-workflow:run-task [sprint-id/NNNN]` — автоматическая оркестрация цикла coder → tester → reviewer с обработкой возвратов и автообновлением сводного отчёта спринта (`.ai-workspace/reports/<sprint-id>/sprint-report.md`) при закрытии очереди задач, включая опциональный раздел «Затраченное время» (делегирование в `time-tracking` или fallback по `by_agent` / YAML-шапкам). Перед каждым этапом выставляет `status: in_progress` и `active_agent` исполнителя (включая этап ревью из `review`). На точках остановки — `coder` `blocked`, `tester` `FAIL` и `CHANGES_REQUESTED` сверх `MAX_ATTEMPTS`, `reviewer` `BLOCKED` — показывает меню эскалации из трёх вариантов и fallback-команды `/analyst:consult --no-menu --task ... [--report ...]`; статусы задачи и `attempt` при эскалации не меняются.
  * `/core-workflow:run-sprint [sprint-id]` — пакетный прогон всей очереди задач спринта батчами разблокированных задач с контролем зависимостей (`depends_on`) и автосборкой `sprint-report.md`. На каждой итерации собираются все `pending`-задачи с закрытыми `depends_on` и делятся на параллельную группу (непересекающиеся изменяемые файлы либо изолированные `git worktree`) и последовательную очередь по возрастанию `<NNNN>`; параллельную группу оркестратор проводит волнами параллельных вызовов `Agent` на этапах coder → tester → reviewer с предварительным переводом каждой задачи в `in_progress` и установкой `active_agent`, а последовательную очередь — по одной через `run-task` как источник правил вердиктов и `MAX_ATTEMPTS`; брать только первую разблокированную задачу запрещено. Задачи из `in_progress`/`review` доводятся через `run-task` со стоп-гардом: после каждого дренажа итоговый статус перечитывается, и `blocked` либо сохранившийся `in_progress`/`review` (включая исчерпание `MAX_ATTEMPTS`) немедленно останавливают прогон с меню. Запрет повторного `run-task` по той же задаче и счётчик `attempt` действуют в рамках одного прогона; исключение — явный выбор пользователя «Запустить run-sprint/run-task» в меню остановки, который начинает новый прогон, снимает запрет повторного дренажа и не переносит `attempt` и исчерпание `MAX_ATTEMPTS` прежнего прогона, не меняя статусы задач и `active_agent`. `attempt` по каждой задаче параллельной группы ведётся в памяти прогона (`attempt = 1` перед первой волной, инкремент при `tester` `FAIL` и `reviewer` `CHANGES_REQUESTED`, исключение из волн при `attempt > MAX_ATTEMPTS`, `MAX_ATTEMPTS = 3`) без записи в YAML-шапку; при недоступном или ошибочном `Agent` весь батч последовательно проходит через `run-task` без повторных параллельных попыток, а меню эскалации в волне откладывается до единого меню остановки после её завершения. На точках дедлока зависимостей, остановки после `blocked` и после завершения спринта сначала печатается сводка прогона, затем единое условное меню из четырёх вариантов: «Отправить разбор аналитику» — только при `blocked`, «Запустить run-sprint/run-task» — при задачах в `pending`/`in_progress`/`review` и отсутствии `blocked`, «Архивировать спринт» — при отсутствии задач в `pending`/`in_progress`/`review`/`blocked`, в том числе при открытых `NOTE-XX`, и «Завершить» — всегда; пометка `(Recommended)` соответствует фактическому состоянию очереди (при `blocked` — разбор, при чистой очереди — архив, при активных задачах — запуск), а подписи меню и текстового дубля совпадают дословно. При чистой очереди или очереди без активных задач (только `done`/`blocked`) Шаг 0 переходит к сводке и меню «после спринта», а работа завершается только при пустой директории задач или отсутствии активного спринта; после ответа аналитика меню повторно выводится через `AskUserQuestion` с оставшимися вариантами. Эскалация вызывает `/analyst:consult` с `--no-menu` и передаёт `--report` при наличии сводного отчёта либо `--task` последней заблокированной задачи, когда отчёта ещё нет; при недоступном `Skill` печатаются копируемые fallback-команды с пометкой «если подключён плагин `analyst`».
  * `/core-workflow:systematic-debugging [описание бага]` — протокол пошагового поиска первопричины багов и падений тестов без хаотичных правок.
  * `/core-workflow:code-review [ветка | файл]` — ручное глубокое ревью текущего `git diff` перед коммитом.
  * `/core-workflow:adr-writer <название>` — создание записи об архитектурном решении в `docs/adr/`.
  * `/core-workflow:docs-sync [модуль]` — проверка и актуализация `docs/` при изменении контрактов или схемы БД.
  * `/core-workflow:archive-sprint [sprint-id]` — закрытие спринта и перенос в `.ai-workspace/archive/YYYY-MM_<sprint-id>/` (включая `reports/statements/`): содержимое `summary.md` (включая опциональный раздел «Затраченное время») формирует субагент `architect` и возвращает текстом между маркерами `SUMMARY_BEGIN`/`SUMMARY_END`, а файл по валидированному пути внутри `archive/YYYY-MM_<sprint-id>/` записывает главный контекст инструментом `Write`; при отсутствии или пустом блоке маркеров архивация останавливается без переноса артефактов и без пустого `summary.md`.
  * `/core-workflow:sprint-status [sprint-id]` — быстрая сводка прогресса спринта, блокеров, затраченного времени (колонка «Время» по `duration_min` / `intervals_count`, при наличии `by_agent` — с разбивкой по агентам) и следующего шага по YAML-шапкам задач; скилл read-only по задачам и отчётам. Показывает тот же условный набор из четырёх вариантов, что и `run-sprint` (архив доступен и при открытых `NOTE-XX`, а после ответа аналитика меню повторно выводится с оставшимися вариантами), с дословным текстовым дублем и зависимостью `(Recommended)` от состояния очереди; косвенная запись возможна только в `notes.md` через `/analyst:consult` по явному выбору пользователя и с `--no-menu`.
  * `/core-workflow:exec-step <sprint-id>/<NNNN> --role=<coder|tester|reviewer|security-reviewer>` — атомарный шаг для внешних детерминированных оркестраторов: ровно один субагент, обновление `active_agent`, проверка отчёта/вердикта и финализация статуса.
  * `/core-workflow:plan-step <sprint-id>/<NNNN> [--approved] [--feedback=<path.json>]` — атомарный шаг цикла планирования для внешних оркестраторов: ровно один субагент `architect`, sidecar `<NNNN>-<slug>-plan.json` и маркер `PLAN_STEP_RESULT`; без `--approved` создаёт только план и вопросы, задачи не нарезаются.
* **Файлы вердиктов:** `tester`, `reviewer` и `security` сохраняют отдельные отчёты с обязательным `verdict` (`PASS`/`FAIL` для `tester`; `APPROVED`/`CHANGES_REQUESTED`/`BLOCKED` для `reviewer` и `security`) по шаблону `templates/verdict.md`.
* **Фоновые справочники (подключаются автоматически):** `workspace-paths`, `work-queue`, `task-reports`.
* **Хуки безопасности:** блокировка зависающих интерактивных CLI-команд (`PreToolUse: Bash`) и пробелов в путях создаваемых файлов (`PreToolUse: Write|Edit`).
* **MCP-изоляция:** `coder`, `tester` и `reviewer` не получают MCP-инструменты `memory`, `sequential-thinking` и `fetch` (`disallowedTools`), чтобы не загружать их JSON-схемы в контекст; `architect` работает с памятью read-only, полный набор инструментов — у `analyst`. Отсутствие MCP-плагинов не является ошибкой (graceful degradation).
* **Документация плагина:** [`plugins/core-workflow/README.md`](plugins/core-workflow/README.md) — назначение, агенты, публичные скиллы, контракт рабочего пространства, параллельный батч `run-sprint`, Tree of Thoughts, три линзы ревью с Reflexion и локальная проверка.

### 2. `time-tracking` (опционально)
* **Хуки `PreToolUse` / `PostToolUse` / `UserPromptSubmit` / `SessionStart` / `SessionEnd` / `Stop`:** автоматически ведут чистые рабочие интервалы (`work_intervals` с полем `agent`, `duration_min`, `intervals_count`, `by_agent`) в YAML-шапке файла задачи при смене статуса `in_progress` ↔ `review`/`blocked`/`done`. Поле `active_agent` задаёт текущего исполнителя; при его смене без выхода из `in_progress` хук закрывает предыдущий интервал и открывает новый (эстафета агентов). Heartbeat активности пишется в лёгкий state-файл `.ai-workspace/time-tracking/state.json`, поэтому `Read`/`Bash` не переписывают файлы задач. При простое дольше `AI_TIME_TRACKING_IDLE_TIMEOUT_MIN` (по умолчанию 15 минут) зависший интервал закрывается по последней активности, а не по текущему времени; `SessionEnd` закрывает интервал сессии немедленно, `Stop` интервал не закрывает. После idle recovery или `SessionEnd` второй рабочий отрезок возобновляется на `UserPromptSubmit`/`PreToolUse`/`PostToolUse` (но не на `SessionStart`/`Stop`/`SessionEnd`): задача выбирается по привязке сессии или единственному якорю `suspended_intervals` в `worktree`, при двух и более кандидатах возобновление пропускается. Обновление шапки выполняется атомарно под межпроцессным локом `.ai-workspace/.locks/<sprint-id>-<NNNN>.lock` (временный файл + `mv`), общим с Go-оркестратором `ai-runner`; state-лок находится в `.ai-workspace/.locks/time-tracking-state.lock`. Параллельные воркеры изолированы по `session_id`/`worktree` и не теряют интервалы.
* **Документация плагина:** [`plugins/time-tracking/README.md`](plugins/time-tracking/README.md) — хук-события, схема state-файла, `AI_TIME_TRACKING_IDLE_TIMEOUT_MIN`, привязка по единственной активной задаче, ограничения и совместимость.
* **Команда `/time-tracking:sprint-stats [sprint-id]`:** выводит сводную таблицу затрат времени по агентам и задачам с разбивкой по агентам для активного или архивного спринта; учитывает `AI_WORKSPACE_ROOT`.
* **Интеграция с `core-workflow`:** при формировании `sprint-report.md` и архивного `summary.md` `architect` сначала использует аналитику `time-tracking` (если плагин доступен), а при его отсутствии рассчитывает сводку по полям `by_agent` / `duration_min` / `intervals_count` из YAML-шапок задач (для legacy-задач — по `role`). Без данных о времени раздел не создаётся, а `core-workflow` работает полностью автономно.
* **Контракт исполнителя:** любой плагинный или локальный субагент (`.claude/agents/`, `.cursor/agents/`), работающий над задачей из `.ai-workspace/tasks/`, получает от оркестратора `status: in_progress` и `active_agent`; по завершении возвращает целевой статус и очищает `active_agent` (при возврате в `in_progress` — пустое значение, закрывающее интервал этапа). Агенты без прав записи (`security-reviewer` и подобные) файл задачи не меняют — `active_agent` выставляет и очищает оркестратор.

### 3. `symfony-ddd` (опционально, `--stack=symfony`)
* **Агент:** `@agent-symfony-ddd:security-reviewer` (аудит IDOR, Voters, SQLi/DQLi, DTO и секретов).
* **Скиллы:** `symfony-architecture` (слои DDD/CQRS), `doctrine-patterns` (Entity, защита от N+1, миграции), `php-quality` (строгий PHP 8.x, гигиена отладки).

### 4. `go-stack` (опционально, `--stack=go`)
* **Агент:** `@agent-go-stack:security-reviewer` (аудит SQLi, SSRF, утечек секретов, ресурсов и гонок).
* **Скиллы:** `go-idioms` (ошибки, `context.Context`, интерфейсы у потребителя, table-driven тесты), `go-concurrency` (`errgroup`, жизненный цикл горутин, graceful shutdown), `go-microservices` (контракты, идемпотентность, Transactional Outbox).

### 5. `frontend-ts` (опционально, `--stack=frontend`)
* **Агент:** `@agent-frontend-ts:security-reviewer` (аудит XSS, санитизации, хранения токенов, утечек в бандл).
* **Скиллы:** `frontend-architecture` (декомпозиция UI/логики, изоляция модулей, очистка эффектов), `ts-quality` (строгий TypeScript без `any`), `api-integration` (слой API, состояния загрузки/ошибок, защита от гонок).

### 6. `ml-engineering` (опционально, `--stack=ml`)

Пайплайн для задач машинного обучения, ранжирования (Learning to Rank / RecSys), инженерии признаков и управления ML-инфраструктурой.

* **Агенты (`@agent-ml-engineering:<role>`):**
  * `ml-infra-architect` — проектирование и проверка Docker-инфраструктуры, сервисов хранения/вычислений (ClickHouse, Spark, MLflow, Qdrant/векторные БД) и воспроизводимости окружения.
  * `ml-data-engineer` — генерация синтетических данных, проектирование ETL/ELT-пайплайнов, feature engineering (PySpark, SQL) и контроль качества/утечек данных (data leakage).
  * `ml-ranking-scientist` — постановка ML-экспериментов, обучение и тюнинг моделей (CatBoost, LightGBM, XGBoost), выбор метрик ранжирования (NDCG, MAP, MRR) и трекинг в MLflow.
* **Команды и скиллы (`/ml-engineering:<skill>`):**
  * `/ml-engineering:ml-env-up` — поднятие и проверка работоспособности локального ML-стенда и инфраструктурных контейнеров.
  * `/ml-engineering:ml-experiment` — запуск воспроизводимого цикла эксперимента (подготовка фичей → обучение → валидация → логирование артефактов в MLflow).

### 7. `memory` (опционально, `--memory`)

Автономный плагин долговременной памяти: MCP Knowledge Graph и правила ведения графа знаний проекта. Не зависит от других плагинов и не требует `analyst`.

* **MCP-сервер `memory` (stdio):** `npx -y @modelcontextprotocol/server-memory`; инструменты `mcp__plugin_memory_memory__*` (при проектном подключении — `mcp__memory__*`).
* **Путь графа:** `MEMORY_FILE_PATH = ${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}/.ai-workspace/memory/knowledge-graph.jsonl`; при заданной `AI_WORKSPACE_ROOT` граф живёт в основном checkout, а не в worktree задачи.
* **Версионирование:** `knowledge-graph.jsonl` — единственный отслеживаемый Git-файл внутри `.ai-workspace/`; остальное содержимое рабочего пространства остаётся в `.gitignore` (см. [ADR 0006](docs/adr/0006-knowledge-graph-memory-contract.md)).
* **Владение записью:** `architect` — read-only (`read_graph`, `search_nodes`, `open_nodes`); куратор графа — `/analyst:memory-sync`; `coder`, `tester` и `reviewer` инструменты памяти не получают.
* **Экономия контекста:** по умолчанию `search_nodes` + `open_nodes`; полный `read_graph` — только при полной ревизии графа.
* **Документация плагина:** [`plugins/memory/README.md`](plugins/memory/README.md) — предусловия `node`/`npx`, резолв `MEMORY_FILE_PATH`, имена инструментов и graceful degradation.

### 8. `sequential-thinking` (опционально, `--sequential-thinking`)

Автономный плагин пошагового рассуждения для гипотез, ветвления сценариев, поиска противоречий и сложных архитектурных аудитов.

* **MCP-сервер `sequential-thinking` (stdio):** `npx -y @modelcontextprotocol/server-sequential-thinking`; инструмент `mcp__plugin_sequential-thinking_sequential-thinking__sequentialthinking`.
* **Границы применения:** рекомендован аналитическим и архитектурным этапам; не подключается к `coder`, `tester` и `reviewer`, чтобы не загружать схему инструмента в контекст реализации, тестов и ревью.
* **Graceful degradation:** при отсутствии `node`/`npx` или плагина шаги выполняются штатным рассуждением без ошибок и шумных предупреждений.
* **Документация плагина:** [`plugins/sequential-thinking/README.md`](plugins/sequential-thinking/README.md) — предусловия, параметры инструмента и fallback.

### 9. `fetch` (опционально, `--fetch`)

Автономный плагин чтения внешних спецификаций, документации API, стандартов и конкурентного анализа.

* **MCP-сервер `fetch` (stdio):** `uvx mcp-server-fetch` (PyPI-пакет `mcp-server-fetch`); инструмент `mcp__plugin_fetch_fetch__fetch`. Официальной npm-альтернативы нет, поэтому `npx` не используется.
* **Ограничения:** сервер не выполняет JavaScript страницы, соблюдает `robots.txt`, блокирует частные и локальные адреса (SSRF-защита) и не предназначен для передачи секретов в URL.
* **Приоритет источников:** для документации библиотек — MCP Context7; `fetch` — для внешних спецификаций, API и стандартов.
* **Документация плагина:** [`plugins/fetch/README.md`](plugins/fetch/README.md) — предусловия `python`/`uvx`, проверка npm-альтернативы, параметры и graceful degradation.

### 10. `analyst` (опционально, `--analyst`)

Слой исследований до постановки задач: обсуждения, гипотезы, анализ влияния и handoff в `core-workflow`. Аналитик не является ролью конвейера и не изменяет исходный код.

* **Агент (`@agent-analyst:analyst`):** барьер записи — только `.ai-workspace/analysis/**`, `.ai-workspace/memory/**` (через MCP Memory) и `docs/**` (аудиты и аналитические документы); исходный код, конфиги, `.claude/**`, `plugins/**`, `bin/**` и `orchestrator/**` запрещены, `Bash` и `Agent` из инструментов исключены.
* **Скиллы (`/analyst:<skill>`):** `discuss`, `handoff`, `finish`, `resume`, `hypothesis`, `impact-analysis`, `status`, `to-task`, `archive`, `memory-sync` и one-shot `consult`. Мутирующие скиллы — оркестраторы записи через субагента (`allowed-tools: Agent`, `disable-model-invocation: true`); `discuss` модельно-инвокабельный (без `disable-model-invocation`) и ведёт диалог в главном контексте с `allowed-tools: Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill`; `handoff` — модельно-инвокабельный оркестратор полного цикла (`allowed-tools: Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill`), а `discuss`, `finish` и `resume` вправе вызывать `Skill` исключительно для `analyst:handoff` по выбору пользователя в меню; `consult` — модельно-инвокабельный one-shot (`allowed-tools: Agent, AskUserQuestion, Read, Glob, Skill`) для эскалации блокеров из `core-workflow`: принимает текст, `@файл` или пути `--task`/`--plan`/`--report`/`--session`, синтезирует из выжимки Worker между маркерами `ANSWER_BEGIN`/`ANSWER_END` короткий живой разговорный ответ (главный вывод, 2–3 риска, принятые по умолчанию решения, 1–2 развилки с последствиями) без канцелярских заголовков и номеров строк. Относительные ссылки на переданные и созданные артефакты записываются от корня проекта без ведущего слэша и без URL-схем. Полный разбор пишется в `notes.md` через субагента; при прямом интерактивном вызове показывает меню из четырёх вариантов с переходом в живое обсуждение `/analyst:discuss`, где «Запустить create-task с этими результатами» получает `(Recommended)` только при наличии действия, а `Skill` разрешён исключительно для `core-workflow:create-task` с копируемой fallback-командой при ошибке; флаг `--no-menu` подавляет меню и передаётся всеми вызывающими скиллами; `archive` дополнительно получает `Bash` (`allowed-tools: Agent, Bash, Read, Glob, Edit`) и физически переносит артефакты в архив после проверки кандидатов субагентом, `status` работает read-only.
* **Текущая сессия и диалог:** указатель текущей сессии, его структура и порядок резолва — в `core-workflow:workspace-paths`; указатель обновляют `/analyst:discuss`, `/analyst:finish`, `/analyst:resume`, `/analyst:impact-analysis`, `/analyst:consult` и `/analyst:to-task`, а `/analyst:status` только читает его. `/analyst:discuss` ведёт живой интерактивный диалог: принимает сжатую выжимку Worker между маркерами `RESPONSE_BEGIN`/`RESPONSE_END` и синтезирует из неё живой связный ответ, задаёт 1–2 смысловых вопроса и навигационный вопрос «Как двигаемся дальше?» через `AskUserQuestion` с текстовым fallback, а живой стиль ответа `discuss` и `consult` задаёт правило `plugins/analyst/rules/dialogue-style.md` с разделением ролей Worker и Synthesizer; `/analyst:finish` завершает текущую или указанную сессию и формирует `summary.md` по валидированному пути.
* **Handoff:** `/analyst:handoff` выполняет полный цикл одной командой — `finish` → `memory-sync` → `to-task` → `create-task`; флаги `--sprint=<sprint-id>`, `--skip-memory` и `--no-create-task` управляют целевым спринтом, синхронизацией памяти и автозапуском. Модельно-инвокабельный `handoff` также запускается через `Skill` из меню `discuss`, `finish` и `resume`; для уже финализированной сессии (`summarized`) этап `finish` пропускается. Конвейер идемпотентен по статусам сессии, при отсутствии Memory или `Skill` деградирует без ошибки. `/analyst:to-task` готовит черновик постановки и автоматически запускает `/core-workflow:create-task` через инструмент `Skill` (fallback — готовая команда `/core-workflow:create-task --sprint=<sprint-id> @<путь черновика>`; `--no-create-task` отключает автозапуск); файлы задач создаются только после утверждения плана пользователем.
* **Эскалация из `core-workflow`:** `/analyst:consult` — единственная точка эскалации: `create-task` (перед нарезкой задач), `run-task` (блок `coder`, `FAIL`/`CHANGES_REQUESTED` сверх лимита, `BLOCKED`), `run-sprint` (дедлок зависимостей, остановка после `blocked`, после спринта) и `sprint-status` (тот же условный набор вариантов по задачам и отчётам) вызывают его через `Skill` только по явному выбору пользователя, всегда с `--no-menu`, и передают контекст текстом и путями. `consult` не меняет статусы задач и `attempt`; при отсутствии плагина печатается копируемая fallback-команда, и шаг продолжается без ошибки.
* **Артефакты и архивы:** сессии, гипотезы и черновики в `.ai-workspace/analysis/`; артефакты без `target_sprint` переносит `/analyst:archive` в `.ai-workspace/archive/analysis/YYYY-MM/`, артефакты с `target_sprint` — `archive-sprint` (см. [ADR 0007](docs/adr/0007-analyst-analysis-workspace.md)).
* **Опциональные MCP:** `memory`, `sequential-thinking`, `fetch`, `context7` и read-only DB MCP (`mcp__postgres__*`, `mcp__clickhouse__*` — только `SELECT` и интроспекция схемы); при отсутствии любого из них анализ продолжается в markdown без ошибок.
* **Документация плагина:** [`plugins/analyst/README.md`](plugins/analyst/README.md) — модель, скиллы, артефакты, барьер записи и graceful degradation.

---

### 11. `context7` (опционально, `--context7`)

Плагин интеграции удалённого MCP-сервера Context7 для получения актуальной документации библиотек, SDK и фреймворков агентами.

* **MCP-сервер `context7` (HTTP):** `https://mcp.context7.com/mcp` (`.mcp.json` плагина); инструменты `mcp__plugin_context7_context7__resolve-library-id` и `mcp__plugin_context7_context7__query-docs`, при проектном подключении — `mcp__context7__*`.
* **Переменная окружения `CONTEXT7_API_KEY` (опционально):** задаётся в окружении или `.env` и даёт повышенные лимиты запросов; без ключа действуют публичные лимиты.
* **Приоритет источников:** документация библиотек, SDK и фреймворков — Context7; `fetch` (см. §9) — внешние спецификации, API и стандарты.
* **Протокол вызова:** фоновый скилл `context7-usage` задаёт порядок `resolve-library-id` → `query-docs` для ролей `architect`, `coder`, `tester` и `reviewer`.
* **Graceful degradation:** при недоступности сервера или отсутствии библиотеки факт фиксируется в отчёте, и только затем используются резервные способы.
* **Документация плагина:** [`plugins/context7/README.md`](plugins/context7/README.md) — HTTP-сервер, состав, переменная окружения и graceful degradation.

---

## Обслуживание и развитие `ai-hub`

* **Валидация перед коммитом:**
  ```bash
  ./bin/check.sh
  ```
  Гейт при наличии `claude` в `PATH` запускает `claude plugin validate` через `./bin/sync-plugins.sh`, затем обязательные шаг генератора копий общих правил `./bin/generate-shared-rules.sh --check`, `go test -count=1 ./...` и проверку пустого `gofmt -l .` в каталоге `orchestrator/`. Без `claude` CLI-шаг печатает явную строку пропуска, а флаг `./bin/check.sh --require-cli` превращает пропуск в ошибку. Чистые проверки (равенство версий пары манифестов, права `+x` у хуков, валидность `.mcp.json`) выполняют Go-тесты без `python3`. `./bin/sync-plugins.sh` — внутренний CLI-валидатор; без `claude` он возвращает `0` с предупреждением. Единственный источник общих правил — `shared-rules/agent-standards.md`; копии `plugins/*/rules/shared-standards.md` создаёт генератор `./bin/generate-shared-rules.sh`, а гейт только проверяет их на расхождение.
* **Миграция старого рабочего пространства:** перенос артефактов из `.claude/workspace` в `.ai-workspace/` выполняет отдельный скрипт `bin/migrate-workspace.sh`. После переноса он идемпотентно очищает легаси-локи (`*.md.lock` в `tasks/` и `time-tracking/state.json.lock`), удаляя файл только при успешном неблокирующем захвате `flock`; удерживаемые файлы пропускаются с предупреждением.
* **Флаг `--memory`:** `bin/migrate-workspace.sh --memory` идемпотентно приводит `.gitignore` к блоку правил версионирования графа знаний (`/.ai-workspace/*`, `!/.ai-workspace/memory/`, `/.ai-workspace/memory/*`, `!/.ai-workspace/memory/knowledge-graph.jsonl`), создаёт каталог `.ai-workspace/memory/` и пустой `knowledge-graph.jsonl`, если файла ещё нет. Существующий граф не перезаписывается; повторный запуск безопасен.
* **Обновление установленных плагинов:** `bin/update-plugins.sh [project-dir]` (по умолчанию — текущий каталог) последовательно обновляет плагины, включённые в проекте, через `claude plugin update <id> --scope project --json`. Список `enabledPlugins` объединяется из `.claude/settings.json` и `.claude/settings.local.json`: при совпадении ключа побеждает локальный файл (`false` в local отключает плагин даже при `true` в project), порядок обработки — ключи project-файла, затем дополнительные ключи local-файла, обрабатываются только значения `true`. Вывод — ровно одна строка на плагин: `[OK] <plugin-id> <old-version> -> <new-version>` для обновлённого, `[  ] <plugin-id> <version>` (ровно два пробела внутри скобок) для актуального, `[ERROR] <plugin-id>: <message>` в `stderr` при ошибке (остальные плагины продолжают обрабатываться). Цвет применяется только к статусному токену и только в терминале: `[OK]` — зелёный, `[ERROR]` — красный, `[  ]` всегда без цвета; при перенаправлении `stdout`/`stderr` в файл, pipe или буфер вывод не содержит ANSI-последовательностей. Коды выхода: `0` — все плагины обновлены или актуальны (включая пустой список), `1` — ошибка обновления или отсутствие `claude`, обязательного `.claude/settings.json` либо `python3`, `2` — неизвестный аргумент или несуществующий каталог проекта. Подсказка о перезапуске сессии не выводится; повторный запуск на актуальных версиях идемпотентен.

### Dogfooding `ai-hub`
* Локальные плагины из `./plugins/` подключаются через `.claude/settings.json` (`extraKnownMarketplaces` с `"path": "."` и `enabledPlugins`).
* Запускайте `claude` из корня репозитория: относительный путь маркетплейса резолвится от `cwd`.
* В `.claude/agents/` живут только мета-агенты маркетплейса (`plugin-reviewer`); плагинные роли (`architect`, `coder`, `tester`, `reviewer`, `security-reviewer`) не дублируются.
* Плагины dogfooding в `.claude/settings.json` (`enabledPlugins`): `core-workflow`, `go-stack`, `time-tracking`, `context7`, `memory`, `sequential-thinking`, `fetch`, `analyst`. Новые компоненты репозитория проверяются ими до коммита.
* `.ai-workspace/` и `.worktrees/` исключены из Git, кроме версионируемого графа знаний `.ai-workspace/memory/knowledge-graph.jsonl` (см. [ADR 0006](docs/adr/0006-knowledge-graph-memory-contract.md)); остальное содержимое рабочего пространства остаётся в `.gitignore`.
* Для `claude -p` в свежем клоне примите trust или используйте `--plugin-dir ./plugins` / `CLAUDE_CODE_PLUGIN_DIRS`; при необходимости — `CLAUDE_CODE_SYNC_PLUGIN_INSTALL=1`.
* Стандарты Go-оркестратора — `.claude/rules/orchestrator.md` (path-scoped правило для `orchestrator/**`).
