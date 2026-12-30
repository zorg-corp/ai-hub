# Repository: ai-hub (Cross-Platform AI Plugins & Skeletons)

## Назначение
Центральный репозиторий переиспользуемых плагинов (`core-workflow`, стековые и аналитические плагины, автономные MCP-интеграции) и шаблонов инициализации (`project-skeleton/`) с поддержкой Claude Code и перспективой совместимости с Cursor.

## Главные архитектурные правила
1. **Single Source of Truth:**
   * Пути очередей, отчетов, архива, роли и статусы описываются **только** в `plugins/core-workflow/skills/workspace-paths/SKILL.md`.
   * Разметка файлов задач, отчетов, ADR и сводок спринта хранится **только** в `plugins/core-workflow/templates/*.md`.
   * Запрещено дублировать конкретные пути или шаблоны разметки внутри промптов агентов и скиллов.
   * Исключение для автономных MCP-плагинов: `plugins/memory` вправе указывать путь `.ai-workspace/memory/knowledge-graph.jsonl` напрямую в `.mcp.json` и собственной документации, чтобы не зависеть от `core-workflow`.
2. **Никакого хардкода проектов и языков в `core-workflow`:**
   * В базовом плагине запрещено упоминать конкретные модули (`app_id` задается опционально), пути к Docker-окружениям или конструкции конкретных языков программирования.
3. **Кросс-совместимость (Claude Code + Cursor):**
   * Не фиксировать жесткие имена моделей в YAML-шапке `agents/*.md` (использовать наследование модели сессии).
   * Для относительных путей внутри `SKILL.md` использовать `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}`.
   * Имена всех файлов и директорий в репозитории — строго в `kebab-case` (без пробелов).
4. **Бампинг версий (SemVer) и валидация:**
   * При любом изменении файлов внутри `plugins/<plugin-name>/` обязательно синхронно увеличивай поле `version` в `plugins/<plugin-name>/.claude-plugin/plugin.json` и `plugins/<plugin-name>/.cursor-plugin/plugin.json`.
   * Перед коммитом обязательно запускай единый гейт `./bin/check.sh`: он выполняет CLI-валидацию маркетплейса и плагинов через `./bin/sync-plugins.sh` при наличии `claude`, проверку дрейфа копий общих правил генератором `./bin/generate-shared-rules.sh --check`, `go test -count=1 ./...` и проверку пустого `gofmt -l .`. Единственный источник общих правил — `shared-rules/agent-standards.md`; копии `plugins/*/rules/shared-standards.md` не правятся вручную, их создаёт генератор, а гейт только проверяет расхождения.
5. **Ручные Git-операции:**
   * Коммиты и пуши выполняет только разработчик вручную; агентам запрещено выполнять `git commit` и `git push`.
   * Исключение — детерминированный оркестратор `ai-runner`: он вправе выполнять локальные `git commit` в собственных worktree задач и `git merge --ff-only` в локальную ветку спринта согласно ADR `docs/adr/0002-orchestrator-merge-authority.md`. `git push` из оркестратора по-прежнему запрещён.
6. **Относительные ссылки:** Ссылки на файлы и директории в задачах, отчётах, вердиктах, заметках, ADR, ответах агентов и наблюдениях Memory записывай от корня проекта (`cwd`), без ведущего слэша и без URL-схем, в том числе в `git worktree`; для артефактов `.ai-workspace/**` базой служит `WORKSPACE_ROOT` (значение `AI_WORKSPACE_ROOT`, если оно задано и непусто, иначе `cwd`). Абсолютный путь допускается ровно в одном месте — техническом маркере `SUMMARY_PATH`, по которому главный контекст `analyst` передаёт путь к `summary.md`: `SUMMARY_PATH` не является читаемой ссылкой и не переносится в задачи, отчёты и документы, а во всех остальных полях и текстах используется проектно-относительный путь.
7. **Карточка плагина обязательна:** каждый каталог `plugins/<name>/` содержит непустой `README.md` — карточку-указатель 10–15 строк с заголовком `# <name>`, назначением, блоком «когда включать» и ссылкой на страницу этого плагина в `docs/plugins/<name>.md`. Детали состава, команд, контрактов и рантаймов MCP живут только в `docs/plugins/<name>.md`; конкретные пути артефактов и шаблоны карточка не дублирует, а берёт из справочника `plugins/core-workflow/skills/workspace-paths/SKILL.md`.

## Внешние оркестраторы и dogfooding
* `ai-hub` использует собственные плагины из `./plugins/` через локальный marketplace в `.claude/settings.json` (dogfooding: `core-workflow`, `go-stack`, `time-tracking`, `context7`, `memory`, `sequential-thinking`, `fetch`, `analyst`); плагинные роли не дублируются в `.claude/agents/` — там живут только мета-агенты маркетплейса.
* Содержимое `.ai-workspace/` изолировано в `.gitignore`; единственное исключение — версионируемый граф знаний `.ai-workspace/memory/knowledge-graph.jsonl` (ADR `docs/adr/0006-knowledge-graph-memory-contract.md`). При работе в `git worktree` корень задаётся через `AI_WORKSPACE_ROOT`, а исходный код правится в текущем worktree.
* MCP-плагины `memory`, `sequential-thinking`, `context7` и `fetch` автономны: не зависят от других плагинов (включая `analyst`) и не требуют их установки. При отсутствии MCP-рантайма или отключённом плагине агенты продолжают работу без ошибок (graceful degradation) и не выводят шумных предупреждений.
* MCP-инструменты `memory`, `sequential-thinking` и `fetch` не предоставляются ролям `coder`, `tester` и `reviewer` (`disallowedTools`): роли конвейера не загружают их JSON-схемы. Память доступна `architect` в режиме read-only, полный набор инструментов — у `analyst`.
* Владение графом знаний: основную кураторскую запись ведёт `analyst` (`memory-sync`); `architect` работает строго read-only; `archive-sprint` при доступной Memory точечно обновляет статус реализованных и архивированных узлов.
* Атомарный шаг для внешних детерминированных оркестраторов — `/core-workflow:exec-step <sprint-id>/<NNNN> --role=<coder|tester|reviewer|security-reviewer>`: ровно один субагент, обновление `active_agent`, проверка вердикта.
* Стандарты Go-кода оркестратора — в `.claude/rules/orchestrator.md` (path-scoped правило).
