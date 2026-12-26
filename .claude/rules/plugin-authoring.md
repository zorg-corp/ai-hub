---
paths:
  - "plugins/**"
  - ".claude-plugin/**"
  - ".cursor-plugin/**"
  - "bin/**"
  - "project-skeleton/**"
---
# Правила оформления и синхронизации компонентов плагина

1. **Манифесты маркетплейса и плагинов:**
   * В `.claude-plugin/marketplace.json` и `.cursor-plugin/marketplace.json` обязательно указывать `name`, `description` и `owner`.
   * В `plugin.json` обязательно указывать `name` (`kebab-case`), `version` (SemVer), `description` и `author`.

2. **Синхронизация `.claude-plugin/` и `.cursor-plugin/` (Обязательно):**
   * При изменении любой версии (`version`), описания (`description`) или состава компонентов внутри `plugins/<plugin-name>/` обновляй **оба** манифеста одновременно:
     * `plugins/<plugin-name>/.claude-plugin/plugin.json`
     * `plugins/<plugin-name>/.cursor-plugin/plugin.json`
   * При добавлении новой папки верхнего уровня в плагин (например, `skills/` или `agents/`) убедись, что соответствующий путь (`"skills": "./skills/"`, `"agents": "./agents/"`) прописан в `.cursor-plugin/plugin.json`.
   * При добавлении или удалении плагина в репозитории синхронизируй списки в корневых `.claude-plugin/marketplace.json` и `.cursor-plugin/marketplace.json`.

3. **Субагенты (`agents/*.md`):**
   * Обязательные поля frontmatter: `name` (без префикса плагина) и `description`.
   * Не фиксируй жесткие имена моделей в YAML-шапке (используй наследование модели сессии для совместимости с Claude Code и Cursor).
   * Запрещены поля `hooks`, `mcpServers` и `permissionMode` в frontmatter плагинного агента (игнорируются Claude Code).
   * Если агент не должен править исходный код, но записывает артефакты (задачи, отчёты, ADR — как `architect` и `reviewer`), `Write` и `Edit` оставляются доступными, а запрет на правку исходного кода задаётся правилом в теле агента. `disallowedTools: Write, Edit` ставится только агентам строго без записи файлов (например, `security-reviewer`, если он возвращает отчёт только в ответ).

4. **Скиллы (`skills/<name>/SKILL.md`):**
   * Имя папки `<name>` должно точно совпадать с полем `name` в YAML-шапке.
   * Для относительных путей к скриптам и шаблонам внутри плагина используй `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}`.
   * Фоновые справочники помечать флагом `user-invocable: false`.
   * Интерактивные скиллы (`discuss`), `create-task`, `analyst:handoff` и one-shot `analyst:consult` модельно-инвокабельны (без флага `disable-model-invocation`), чтобы модель могла вести диалог в главном контексте, выполнять handoff между скиллами (например, автозапуск `create-task` из `analyst:to-task` или `analyst:handoff` из меню `discuss`/`finish`/`resume`) и принимать эскалацию блокера. Write-Gate при этом подтверждается человеком: `create-task` создаёт файлы задач только после явного утверждения плана пользователем, и это остаётся единственным подтверждением записи файлов задач. Две развилки `create-task` оформляются меню `AskUserQuestion` с обязательным текстовым дублем: меню после Этапа 1 — единственное подтверждение Write-Gate (утвердить план `(Recommended)`, внести правки, отправить план аналитику `/analyst:consult`, остановиться на отчёте-плане), а меню после нарезки задач выполняет выбранный пункт: «Запустить весь спринт» вызывает `Skill(skill="core-workflow:run-sprint", args="<sprint-id>")`, «Запустить первую задачу» — `Skill(skill="core-workflow:run-task", args="<sprint-id>/<NNNN>")` с фактическими идентификаторами. `Skill` входит в `allowed-tools` `create-task` строго для `analyst:consult`, `core-workflow:run-sprint` и `core-workflow:run-task`: при ошибке `Skill` для эскалации `analyst:consult` печатается копируемая fallback-команда, а меню повторяется без слота эскалации (три варианта), чтобы не зациклиться; при ошибке `Skill` для `core-workflow:run-sprint` или `core-workflow:run-task` печатается копируемая fallback-команда запуска, и шаг завершается без повторного меню; в headless-режиме и без `AskUserQuestion` `Skill` не вызывается, выводятся только текстовые варианты и команды, а Write-Gate не меняется — меню после Этапа 1 остаётся единственным подтверждением записи файлов задач и `create-task` не правит статусы задач и файлы задач. Скиллы `discuss`, `finish` и `resume` вправе вызывать инструмент `Skill` исключительно для `analyst:handoff` по выбору пользователя в меню `AskUserQuestion`; прямой вызов `create-task` и любых других скиллов через `Skill` из них запрещён. `consult` модельно-инвокабелен и не получает `Write` и `Edit`: разбор и запись в `notes.md` выполняет субагент `analyst:analyst` как Worker и возвращает между маркерами `ANSWER_BEGIN`/`ANSWER_END` сжатую фактологическую выжимку (главный вывод, 2–3 риска, принятые по умолчанию решения, 1–2 развилки с последствиями), из которой главный контекст как Synthesizer синтезирует вне маркеров короткий живой разговорный ответ без канцелярских заголовков и номеров строк. `Skill` входит в `allowed-tools` `consult` строго для `core-workflow:create-task`: вызов выполняется по явному выбору пользователя в меню из четырёх вариантов, передаёт `--no-menu`, а при ошибке `Skill` печатается копируемая fallback-команда и шаг продолжается без ошибки и без зацикливания. Четвёртый вариант меню — «Обсудить детальнее в живом диалоге (/analyst:discuss)»: переход выполняется печатью копируемой команды `/analyst:discuss --session=<идентификатор>` без нового вызова `Skill`. Живой ответ `discuss` и `consult` строится по правилу `plugins/analyst/rules/dialogue-style.md` по паттерну Context Isolation + Response Synthesis (Worker → Synthesizer): субагент собирает факты и возвращает сжатую фактологическую выжимку, а главный контекст синтезирует из неё живой разговорный ответ без канцелярских заголовков, номеров строк, путей к файлам и имён тестов; практики Progressive Disclosure, Assume & Verify, сократического диалога 1–2 развилки за ход и разделения формального отчёта и живого ответа сохраняются. `discuss` принимает выжимку между маркерами `RESPONSE_BEGIN`/`RESPONSE_END`, а `consult` — между `ANSWER_BEGIN`/`ANSWER_END`; маркеры, меню `consult` из четырёх вариантов, флаг `--no-menu` и лимит 1–2 развилки сохраняются. Флаг `--no-menu` подавляет меню `consult`; вызывающие скиллы (`create-task`, `run-task`, `run-sprint`, `sprint-status`) передают его при вызове через `Skill`. Тяжёлую статистику (`sprint-stats`) и атомарные скиллы (`exec-step`, `plan-step`) помечать флагом `disable-model-invocation: true`, а оркестраторы (`run-task`, `run-sprint`, `archive-sprint`) оставлять доступными для вызова по фразе пользователя и вложенного делегирования. Архивную `summary.md` формирует субагент `architect` и возвращает текстом между маркерами `SUMMARY_BEGIN`/`SUMMARY_END`, а файл по валидированному пути внутри `archive/YYYY-MM_<sprint-id>/` пишет главный контекст `archive-sprint` инструментом `Write`; при отсутствии или пустом блоке маркеров архивация останавливается без переноса артефактов.
   * Атомарные скиллы для внешних оркестраторов (`exec-step`, `plan-step`) выполняют ровно один шаг, помечаются `disable-model-invocation: true`, а вердикты `tester`/`reviewer`/`security` оформляются по `templates/verdict.md` с путями из `workspace-paths`. `plan-step` выполняет один шаг цикла планирования (`PLAN_STEP_RESULT` и sidecar `<NNNN>-<slug>-plan.json`), не создаёт задачи без `--approved` и не ведёт интерактивный диалог.

5. **Скрипты хуков (`hooks/*.sh`, `hooks/*.py`):**
   * Все исполняемые скрипты должны иметь права на запуск (`chmod +x`) и возвращать валидный JSON с `hookSpecificOutput`.
   * После любых изменений в компонентах плагина запускай единый гейт `./bin/check.sh`: он проверяет манифесты и версии, права `+x` у хуков, дрейф копий общих правил и Go-тесты. Копии `plugins/*/rules/shared-standards.md` не правь вручную — их пересоздаёт генератор `./bin/generate-shared-rules.sh`, а `./bin/generate-shared-rules.sh --check` проверяет расхождения без записи.

6. **Актуализация `README.md` и `bin/`:**
   * При добавлении или удалении плагина, субагента, публичной команды (`/plugin:skill`) или изменении флагов `bin/init-project.sh` и `bin/migrate-workspace.sh` обязательно обнови соответствующие разделы в корневом `README.md`.
   * При добавлении нового стекового плагина с агентом `security-reviewer` не забудь добавить его в `subagentModels` файла `project-skeleton/.claude/settings.json` и в словарь `stack_map` скрипта `bin/init-project.sh`.

7. **Исключения из `kebab-case` для Go-кода:**
   * Стандартные файлы тестов Go (`*_test.go`) и служебные каталоги с префиксом `_` (например, `_integration`), имена которых задаются инструментами Go, сохраняют своё написание; правило `kebab-case` к ним не применяется.

8. **MCP-плагины (`.mcp.json`):**
   * В корне плагина обязателен `.mcp.json` с валидным JSON: верхнеуровневый объект `mcpServers`, каждый сервер — `stdio` (`command` + `args`) или `http` (`url`). Синтаксис проверяется чистым Go-тестом в составе `./bin/check.sh`; эталонная структура — `plugins/context7/.mcp.json` (http) и `plugins/fetch/.mcp.json` (stdio).
   * Плагин полностью автономен: не зависит от других плагинов и не содержит упоминаний `analyst` в текстах `README.md`, `SKILL.md` и комментариях конфигов. Подключение MCP-серверов не должно требовать установки `analyst`.
   * Обязательный `README.md` содержит: предусловия рантайма (версии `node`/`npx`, `python`/`uvx` и команды проверки), имена инструментов в формате `mcp__plugin_<plugin>_<server>__<tool>`, описанный fallback при отсутствии MCP-рантайма и правила graceful degradation.
   * Graceful degradation и экономия контекста: при отсутствии MCP-инструментов агенты продолжают работу без ошибок; для Memory закрепляется поиск `search_nodes` + `open_nodes` вместо полного `read_graph` (полный граф читается только при полной ревизии `memory-sync`).
   * При изменении пакета или команды запуска (`npx`, `uvx`) фактически проверяй рантайм и актуальную версию пакета, фиксируя дату и результат проверки в `README.md`; несуществующие пакеты и сторонние альтернативы не используются.
