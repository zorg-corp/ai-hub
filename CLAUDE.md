@AGENTS.md

## Валидация и локальная проверка (Claude Code)
* После любых изменений в манифестах, агентах, скиллах, общих правилах или хуках обязательно запускай единый локальный гейт из корня репозитория:
  `./bin/check.sh`
* Внутри гейта CLI-шаг `./bin/sync-plugins.sh` выполняет `claude plugin validate` при наличии `claude` в `PATH` (без CLI печатается явный пропуск), а обязательные шаги `go test -count=1 ./...` и проверка пустого `gofmt -l .` выполняются в каталоге `orchestrator/`. Флаг `./bin/check.sh --require-cli` превращает пропуск CLI в ошибку. Чистые проверки (версии пары манифестов, права `+x` у хуков, валидность `.mcp.json`) выполняют Go-тесты.
* Для локального тестирования изменений в плагине без установки из кэша:
  `claude --plugin-dir ./plugins/core-workflow`
* Для проверки атомарного шага в headless-режиме из worktree:
  ```bash
  export AI_WORKSPACE_ROOT=/path/to/main
  claude -p --add-dir "$AI_WORKSPACE_ROOT" "/core-workflow:exec-step sprint-01/0001 --role=coder"
  ```
* Если project settings ещё не применены (свежий клон или `claude -p` без trust), используйте `claude --plugin-dir ./plugins` или `CLAUDE_CODE_PLUGIN_DIRS`; при необходимости — `CLAUDE_CODE_SYNC_PLUGIN_INSTALL=1`.

