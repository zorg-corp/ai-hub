# Обслуживание и развитие `ai-hub`

Правила локальной проверки, синхронизации общих правил и версий, миграции рабочего пространства, обновления плагинов и dogfooding. Назначение и коды выхода скриптов `bin/` — в [`bin-scripts.md`](bin-scripts.md).

## Валидация перед коммитом

```bash
./bin/check.sh
```

Гейт при наличии `claude` в `PATH` запускает `claude plugin validate` через `./bin/sync-plugins.sh`, затем обязательный шаг генератора копий общих правил `./bin/generate-shared-rules.sh --check`, `go test -count=1 ./...` и проверку пустого `gofmt -l .` в каталоге `orchestrator/`. Без `claude` CLI-шаг печатает явную строку пропуска, а флаг `./bin/check.sh --require-cli` превращает пропуск в ошибку. Чистые проверки (равенство версий пары манифестов, права `+x` у хуков, валидность `.mcp.json`) выполняют Go-тесты без `python3`. `./bin/sync-plugins.sh` — внутренний CLI-валидатор; без `claude` он возвращает `0` с предупреждением.

## Общие правила агентов

Единственный источник общих правил — `shared-rules/agent-standards.md`. Копии `plugins/*/rules/shared-standards.md` создаёт генератор `./bin/generate-shared-rules.sh`, а гейт только проверяет их на расхождение. Копии не правятся вручную, иначе `--check` завершится ошибкой.

## Версии плагинов

* При любом изменении файлов внутри `plugins/<plugin-name>/` синхронно увеличивай `version` в `plugins/<plugin-name>/.claude-plugin/plugin.json` и `plugins/<plugin-name>/.cursor-plugin/plugin.json`.
* Поля `version` в `.claude-plugin/marketplace.json` и `.cursor-plugin/marketplace.json` (там, где они заданы) должны совпадать с манифестами.
* Пины версий в Go-тестах обновляются вместе с манифестами; расхождение ловит гейт.
* Имена файлов и каталогов — в `kebab-case`; исключение — стандартные `*_test.go` и служебные каталоги с префиксом `_`.

## Миграция старого рабочего пространства

Перенос артефактов из `.claude/workspace` в `.ai-workspace/` выполняет отдельный скрипт `bin/migrate-workspace.sh`. После переноса он идемпотентно очищает легаси-локи (`*.md.lock` в `tasks/` и `time-tracking/state.json.lock`), удаляя файл только при успешном неблокирующем захвате `flock`; удерживаемые файлы пропускаются с предупреждением.

Флаг `--memory` идемпотентно приводит `.gitignore` к блоку правил версионирования графа знаний, создаёт каталог памяти и пустой `knowledge-graph.jsonl`, если файла ещё нет. Существующий граф не перезаписывается; повторный запуск безопасен.

## Обновление установленных плагинов

`bin/update-plugins.sh [project-dir]` (по умолчанию — текущий каталог) приводит включённые плагины к актуальному состоянию. Список `enabledPlugins` объединяется из `.claude/settings.json` и `.claude/settings.local.json`; при совпадении ключа побеждает локальный файл. Перед обновлением скрипт однократно читает `claude plugin list --json` и для плагинов без project-записи реестра выполняет `claude plugin install <id> --scope project --json`, затем `update`; при недоступности `plugin list` используется реактивный путь `update` → `not_installed` → `install` → `update`. Настройки `.claude/settings.json` и `.claude/settings.local.json` восстанавливаются побайтно, если установка изменила только форматирование. Коды выхода, формат вывода (`[OK]`, `[  ]`, `[NEW]`, `[ERROR]`) и идемпотентность описаны в [`bin-scripts.md`](bin-scripts.md): повторный запуск на актуальных версиях выполняет только `update`.

## Dogfooding `ai-hub`

* Локальные плагины из `./plugins/` подключаются через `.claude/settings.json` (`extraKnownMarketplaces` с `"path": "."` и `enabledPlugins`).
* Запускай `claude` из корня репозитория: относительный путь маркетплейса резолвится от `cwd`.
* В `.claude/agents/` живут только мета-агенты маркетплейса (`plugin-reviewer`); плагинные роли (`architect`, `coder`, `tester`, `reviewer`, `security-reviewer`) не дублируются.
* Плагины dogfooding в `.claude/settings.json` (`enabledPlugins`): `core-workflow`, `go-stack`, `time-tracking`, `context7`, `memory`, `sequential-thinking`, `fetch`, `analyst`. Новые компоненты репозитория проверяются ими до коммита.
* `enabledPlugins` — декларация включения, а не запись в реестре `~/.claude/plugins/installed_plugins.json`: включённый плагин может загружаться из marketplace-каталога, не имея project-записи. Записи реестра создаёт `claude plugin install <id> --scope project` (так делает `bin/init-project.sh`), а отсутствующие project-записи восстанавливает `./bin/update-plugins.sh`.
* `.ai-workspace/` и `.worktrees/` исключены из Git, кроме версионируемого графа знаний (см. [ADR 0006](adr/0006-knowledge-graph-memory-contract.md)); остальное содержимое рабочего пространства остаётся в `.gitignore`.
* Для `claude -p` в свежем клоне прими trust или используй `--plugin-dir ./plugins` / `CLAUDE_CODE_PLUGIN_DIRS`; при необходимости — `CLAUDE_CODE_SYNC_PLUGIN_INSTALL=1`.
* Стандарты Go-оркестратора — `.claude/rules/orchestrator.md` (path-scoped правило для `orchestrator/**`).
