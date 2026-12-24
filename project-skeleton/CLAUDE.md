@AGENTS.md

## Специфика Claude Code
* Очереди задач и рабочие отчеты агентов изолированы в `.ai-workspace/` (в `.gitignore`); исключение — версионируемый граф знаний (точный путь — в `core-workflow:workspace-paths`, локальная точка входа — `.claude/rules/workspace-paths.md`).
* Аналитика выполняется скиллами `/analyst:*` и подключаемыми MCP `memory`, `sequential-thinking` и `fetch`; при отсутствии этих инструментов агенты работают без ошибок (graceful degradation).
* Read-only DB MCP подключайте только с учётными данными на чтение: разрешены `SELECT` и интроспекция схемы, изменяющие запросы запрещены.
* MCP `memory`, `sequential-thinking` и `fetch` не подключаются к `coder`, `tester` и `reviewer`.
* Архитектурные аудиты и ADR сохраняются в `docs/audits/` и `docs/adr/` (фиксируются в Git).
* В `git worktree` задавайте `AI_WORKSPACE_ROOT` на основной checkout и запускайте `claude` с доступом к этому каталогу (`--add-dir`); исходный код правится в текущем worktree.
