# Project: <PROJECT_NAME>

## Приоритет инструкций
Локальные правила из этого файла, `CLAUDE.md` и директории `.claude/rules/` имеют безусловный приоритет над дефолтами из подключенных плагинов (`core-workflow` и др.).

## Стек и окружение
* **Язык / Фреймворк:** <STACK_LABEL>
* **Окружение разработки:** <DEV_ENV>
* **Инфраструктура:** <INFRA_DESCRIPTION>

## Команды проверки
* **Статический анализ:** <LINT_COMMAND>
* **Тесты:** <TEST_COMMAND>

## Карта модулей (`app_id`)
Подробная документация по доменам, контрактам и принятым решениям (ADR) находится в [docs/index.md](docs/index.md).
<MODULES_LIST>

## Рабочий процесс и команды (`core-workflow`)
Проект использует базовый конвейер ролей (`architect`, `coder`, `tester`, `reviewer`) и единый контракт путей (`core-workflow:workspace-paths` + локальный `.claude/rules/workspace-paths.md`):
* **Постановка задач:** `/core-workflow:create-task [--quick] [--sprint=<sprint-id>]` (только после согласования плана с пользователем; без `--sprint` спринт выбирается автоматически или создаётся с автоинкрементом `sprint-NN`)
* **Запуск одной задачи по пайплайну:** `/core-workflow:run-task` (`coder` → `tester` → `reviewer`)
* **Пакетный прогон очереди спринта:** `/core-workflow:run-sprint` (последовательный запуск задач спринта через `run-task`)
* **Сводка состояния спринта:** `/core-workflow:sprint-status` (прогресс, блокеры, затраченное время и следующий шаг без правки файлов)
* **Фиксация архитектурных решений:** `/core-workflow:adr-writer` (в `docs/adr/`)
* **Актуализация документации:** `/core-workflow:docs-sync` (обязательна при изменении публичных контрактов и схемы БД)
* **Закрытие и архивация спринта:** `/core-workflow:archive-sprint`
* **Атомарный шаг для внешних оркестраторов:** `/core-workflow:exec-step <sprint-id>/<NNNN> --role=<coder|tester|reviewer|security-reviewer>` (ровно один субагент; headless-режим)

## Внешние оркестраторы и worktree
* При заданной `AI_WORKSPACE_ROOT` артефакты `.ai-workspace/` (задачи, отчёты, `statements/`, архив) берутся из неё, а исходный код, `docs/` и git-операции выполняются в текущем worktree.
* Для `claude -p` сессия должна иметь доступ к `AI_WORKSPACE_ROOT` (например, `--add-dir "$AI_WORKSPACE_ROOT"`).

## Учёт времени по агентам (`time-tracking`)
Если проект использует плагин `time-tracking`, все субагенты (плагинные и локальные из `.claude/agents/`, `.cursor/agents/`) соблюдают единый контракт исполнителя из `core-workflow:workspace-paths`: перед этапом получают `status: in_progress` и `active_agent`, по завершении возвращают целевой статус и очищают `active_agent` (при возврате в `in_progress` — `active_agent: ""`). Агенты без прав записи (`disallowedTools: Write, Edit`, например `security-reviewer`) файл задачи не меняют — `active_agent` выставляет и очищает оркестратор (`run-task`).

## Аналитика и память (`analyst`, `memory`)
Если проект подключает плагин `analyst`, исследования и анализ влияния выполняются до постановки задач через скиллы `/analyst:discuss`, `/analyst:resume`, `/analyst:hypothesis`, `/analyst:impact-analysis`, `/analyst:status`, `/analyst:to-task`, `/analyst:archive` и `/analyst:memory-sync`. Аналитик пишет только артефакты анализа и не изменяет исходный код.
* **Версионируемый граф знаний:** единственный отслеживаемый Git-файл в `.ai-workspace/` — `.ai-workspace/memory/knowledge-graph.jsonl`; остальное содержимое `.ai-workspace/` изолировано в `.gitignore`. Запись выполняется через MCP `memory`, JSONL вручную не редактируется, коммит графа выполняет разработчик.
* **Graceful degradation:** при отсутствии MCP-инструментов (`memory`, `sequential-thinking`, `fetch`, `context7`) агенты не вызывают их, не выводят ошибок и фиксируют знания в markdown-артефактах; источником истины остаются `docs/` и `.ai-workspace/`.
* **Read-only DB MCP:** локальные серверы баз данных подключаются только с доступом на чтение — разрешены `SELECT` и интроспекция схемы; изменяющие запросы и DDL запрещены. Гарантия read-only обеспечивается учётными данными и правилами проекта.
* **Изоляция MCP по ролям:** MCP `memory`, `sequential-thinking` и `fetch` не подключаются к `coder`, `tester` и `reviewer`; эти инструменты доступны `architect` и `analyst`.

## Базовые инварианты проекта
* **Без комментариев в коде:** Не оставлять комментарии в исходном коде; все технические пояснения фиксировать в отчетах выполнения задач.
* **Git-операции:** Коммиты и пуши выполняет только разработчик вручную; агентам запрещено выполнять `git commit` и `git push`.
* **Изоляция временных артефактов:** Очереди задач и рабочие отчеты хранятся в `.ai-workspace/` (исключено из Git); исключение — версионируемый граф знаний `.ai-workspace/memory/knowledge-graph.jsonl`. Долгосрочные аудиты и ADR сохраняются в `docs/audits/` и `docs/adr/` (фиксируются в Git).
* **Headless/фоновый режим:** при запуске без интерактивного пользователя (фоновый субагент, `claude -p`, внешний оркестратор) не ждать ответа в чате; при критической неоднозначности или нехватке требований переводить задачу в `status: blocked` и фиксировать причину в отчёте/вердикте.
