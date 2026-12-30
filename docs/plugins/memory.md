# memory

Автономный плагин долговременной памяти: MCP Knowledge Graph и правила ведения графа знаний проекта. Не зависит от других плагинов и не требует их установки.

* **MCP-сервер `memory` (stdio):** `npx -y @modelcontextprotocol/server-memory`; инструменты `mcp__plugin_memory_memory__*` (при проектном подключении — `mcp__memory__*`).
* **Рантайм и проверка:** Node.js 24+ с доступным `npx` (проверка: `node --version && npx --version`). Пакет `@modelcontextprotocol/server-memory` объявляет `engines.node: ">=24"`; версия не закреплена (`npx -y` скачивает latest), поэтому актуальное требование проверяйте в `package.json` установленного пакета. Проверено 2026-12-30: latest `2.2.4`, `engines.node: ">=24"`; локально node v24.16.0, npx 11.13.0.
* **Первый запуск:** нужен сетевой доступ — `npx` скачивает пакет; каталог `.ai-workspace/memory/` должен существовать заранее: сервер создаёт файл графа, но не создаёт каталоги выше него.
* **Путь графа:** `MEMORY_FILE_PATH = ${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}/.ai-workspace/memory/knowledge-graph.jsonl`; при заданной `AI_WORKSPACE_ROOT` граф живёт в основном checkout, а не в worktree задачи.
* **Operational caveat проектного подключения:** в проектном `.mcp.json` и файле `--mcp-config` вложенная подстановка `${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}` не раскрывается — `${CLAUDE_PROJECT_DIR}` внутри значения по умолчанию остаётся литералом (Claude Code 2.1.330). Относительный `MEMORY_FILE_PATH` резолвится от каталога пакета в кэше `npx`, а не от корня проекта, и вызовы инструментов падают с ошибкой. Для проектного подключения используйте одноуровневый `${CLAUDE_PROJECT_DIR}` или полный абсолютный путь.
* **Версионирование:** `knowledge-graph.jsonl` — единственный отслеживаемый Git-файл внутри `.ai-workspace/`; остальное содержимое рабочего пространства остаётся в `.gitignore` (см. [ADR 0006](../adr/0006-knowledge-graph-memory-contract.md)).
* **Владение записью:** `architect` — read-only (`read_graph`, `search_nodes`, `open_nodes`); куратор графа — скилл `memory-sync`; `coder`, `tester` и `reviewer` инструменты памяти не получают.
* **Экономия контекста:** по умолчанию `search_nodes` + `open_nodes`; полный `read_graph` — только при полной ревизии графа.
* **Graceful degradation:** при отсутствии MCP-рантайма или отключённом плагине агенты продолжают работу без графа и без ошибок, фиксируя знания в markdown-артефактах.

[← Назад к индексу плагинов](../plugins.md)
