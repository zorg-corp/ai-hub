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
   * Если агент не должен править код (`architect`, `reviewer`, `security-reviewer`), указывать `disallowedTools: Write, Edit`.

4. **Скиллы (`skills/<name>/SKILL.md`):**
   * Имя папки `<name>` должно точно совпадать с полем `name` в YAML-шапке.
   * Для относительных путей к скриптам и шаблонам внутри плагина используй `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}`.
   * Фоновые справочники помечать флагом `user-invocable: false`.
   * Тяжелые оркестраторы и команды с побочными эффектами (`run-task`, `archive-sprint`, `sprint-stats`) помечать флагом `disable-model-invocation: true`.

5. **Скрипты хуков (`hooks/*.sh`, `hooks/*.py`):**
   * Все исполняемые скрипты должны иметь права на запуск (`chmod +x`) и возвращать валидный JSON с `hookSpecificOutput`.

6. **Актуализация `README.md` и `bin/init-project.sh`:**
   * При добавлении или удалении плагина, субагента, публичной команды (`/plugin:skill`) или изменении флагов `bin/init-project.sh` обязательно обнови соответствующие разделы в корневом `README.md`.
   * При добавлении нового стекового плагина с агентом `security-reviewer` не забудь добавить его в `subagentModels` файла `project-skeleton/.claude/settings.json` и в словарь `stack_map` скрипта `bin/init-project.sh`.
