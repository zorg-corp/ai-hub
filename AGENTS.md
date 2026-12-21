# Repository: ai-hub (Cross-Platform AI Plugins & Skeletons)

## Назначение
Центральный репозиторий переиспользуемых плагинов (`core-workflow`, групповые стековые плагины) и шаблонов инициализации (`project-skeleton/`) с поддержкой Claude Code и перспективой совместимости с Cursor.

## Главные архитектурные правила
1. **Single Source of Truth:**
   * Пути очередей, отчетов, архива, роли и статусы описываются **только** в `plugins/core-workflow/skills/workspace-paths/SKILL.md`.
   * Разметка файлов задач, отчетов, ADR и сводок спринта хранится **только** в `plugins/core-workflow/templates/*.md`.
   * Запрещено дублировать конкретные пути или шаблоны разметки внутри промптов агентов и скиллов.
2. **Никакого хардкода проектов и языков в `core-workflow`:**
   * В базовом плагине запрещено упоминать конкретные модули (`app_id` задается опционально), пути к Docker-окружениям или конструкции конкретных языков программирования.
3. **Кросс-совместимость (Claude Code + Cursor):**
   * Не фиксировать жесткие имена моделей в YAML-шапке `agents/*.md` (использовать наследование модели сессии).
   * Для относительных путей внутри `SKILL.md` использовать `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}`.
   * Имена всех файлов и директорий в репозитории — строго в `kebab-case` (без пробелов).
4. **Бампинг версий (SemVer) и валидация:**
   * При любом изменении файлов внутри `plugins/<plugin-name>/` обязательно синхронно увеличивай поле `version` в `plugins/<plugin-name>/.claude-plugin/plugin.json` и `plugins/<plugin-name>/.cursor-plugin/plugin.json`.
   * Перед коммитом обязательно запускай `./bin/sync-plugins.sh` — скрипт валидирует маркетплейс и плагины: проверяет манифесты, равенство версий в `.claude-plugin/plugin.json` и `.cursor-plugin/plugin.json`, права `+x` у скриптов хуков. Копирование общих правил (`shared-rules/`) скрипт не выполняет.
5. **Ручные Git-операции:**
   * Коммиты и пуши выполняет только разработчик вручную; агентам запрещено выполнять `git commit` и `git push`.
   * Исключение — детерминированный оркестратор `ai-runner`: он вправе выполнять локальные `git commit` в собственных worktree задач и `git merge --ff-only` в локальную ветку спринта согласно ADR `docs/adr/0002-orchestrator-merge-authority.md`. `git push` из оркестратора по-прежнему запрещён.

## Внешние оркестраторы и dogfooding
* `ai-hub` использует собственные плагины из `./plugins/` через локальный marketplace в `.claude/settings.json`; плагинные роли не дублируются в `.claude/agents/` — там живут только мета-агенты маркетплейса.
* Артефакты `.ai-workspace/` изолированы; при работе в `git worktree` корень задаётся через `AI_WORKSPACE_ROOT`, а исходный код правится в текущем worktree.
* Атомарный шаг для внешних детерминированных оркестраторов — `/core-workflow:exec-step <sprint-id>/<NNNN> --role=<coder|tester|reviewer|security-reviewer>`: ровно один субагент, обновление `active_agent`, проверка вердикта.
* Стандарты Go-кода оркестратора — в `.claude/rules/orchestrator.md` (path-scoped правило).
