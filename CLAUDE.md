@AGENTS.md

## Валидация и локальная проверка (Claude Code)
* После любых изменений в манифестах, агентах, скиллах, общих правилах или хуках обязательно запускай единый скрипт валидации маркетплейса и плагинов из корня репозитория (проверка манифестов, версий и прав на хуки; копирование общих правил скрипт не выполняет):
  `./bin/sync-plugins.sh`
* Для локального тестирования изменений в плагине без установки из кэша:
  `claude --plugin-dir ./plugins/core-workflow`
* Для проверки атомарного шага в headless-режиме из worktree:
  ```bash
  export AI_WORKSPACE_ROOT=/path/to/main
  claude -p --add-dir "$AI_WORKSPACE_ROOT" "/core-workflow:exec-step sprint-01/0001 --role=coder"
  ```
* Если project settings ещё не применены (свежий клон или `claude -p` без trust), используйте `claude --plugin-dir ./plugins` или `CLAUDE_CODE_PLUGIN_DIRS`; при необходимости — `CLAUDE_CODE_SYNC_PLUGIN_INSTALL=1`.

