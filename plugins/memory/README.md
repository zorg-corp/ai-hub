# memory

Плагин `memory` подключает официальный MCP-сервер Knowledge Graph `@modelcontextprotocol/server-memory` и задаёт единые правила работы с графом знаний проекта. Плагин автономен: он не требует других плагинов, а при отсутствии MCP-рантайма агенты продолжают работу без графа.

## Состав
- **MCP-сервер `memory` (stdio):** запускается командой `npx -y @modelcontextprotocol/server-memory`.
- **Фоновый скилл `memory-usage`:** типы сущностей, атомарные наблюдения, связи, дедупликация, search-first и graceful degradation.

## Предусловия
- Node.js 24+ с доступным `npx` (проверка: `node --version && npx --version`). Пакет `@modelcontextprotocol/server-memory` 2.2.4 объявляет `engines.node: ">=24"`; версия не закреплена (`npx -y` скачивает latest), поэтому актуальное требование проверяйте в `package.json` установленного пакета.
- Версия проверена на момент 2026-12-22: latest `@modelcontextprotocol/server-memory` 2.2.4, `engines.node: ">=24"`.
- Сетевой доступ при первом запуске: `npx` скачивает пакет `@modelcontextprotocol/server-memory`.
- Существующий каталог `.ai-workspace/memory/` в корне рабочего пространства: сервер создаёт файл графа, но не создаёт каталоги выше него.

## Путь графа знаний
```text
MEMORY_FILE_PATH = ${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}/.ai-workspace/memory/knowledge-graph.jsonl
```

Фактически проверенное поведение на момент 2026-12-22 (Claude Code 2.1.330, запуск плагина через `--plugin-dir`):
- В `env` плагинного `.mcp.json` поддерживается вложенная подстановка: `${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}` раскрывается рекурсивно.
- `CLAUDE_PROJECT_DIR` — абсолютный корень проекта; переменная экспортируется в процесс MCP-сервера.
- При заданном `AI_WORKSPACE_ROOT` используется он, при незаданном — `${CLAUDE_PROJECT_DIR}`. В обоих случаях `MEMORY_FILE_PATH` абсолютный.
- `AI_WORKSPACE_ROOT` нельзя задавать пустой строкой: пустая строка считается заданной и даёт путь `/.ai-workspace/memory/knowledge-graph.jsonl`.
- В проектном `.mcp.json` и в файле `--mcp-config` вложенная подстановка не раскрывается (проверено на 2.1.330): `${CLAUDE_PROJECT_DIR}` внутри значения по умолчанию остаётся литералом. Для проектного подключения используйте одноуровневый `${CLAUDE_PROJECT_DIR}` или полный абсолютный путь.
- Относительный `MEMORY_FILE_PATH` (например, `${AI_WORKSPACE_ROOT:-.}`) использовать нельзя: `@modelcontextprotocol/server-memory` 2.2.4 резолвит относительный путь от каталога собственного пакета в кэше `npx`, а не от корня проекта, и вызовы инструментов падают с ошибкой.

Итог: при незаданной `AI_WORKSPACE_ROOT` граф пишется в `<корень проекта>/.ai-workspace/memory/knowledge-graph.jsonl`, при заданной — в `$AI_WORKSPACE_ROOT/.ai-workspace/memory/knowledge-graph.jsonl`. Это позволяет вести один граф в основном checkout при работе в `git worktree`. Каталог `.claude/` для графа не используется.

Приоритет способов резолва пути:
1. **Вложенное раскрытие `${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}` в плагинном `.mcp.json`** — текущая реализация плагина.
2. **Явное указание `MEMORY_FILE_PATH`** в проектном подключении: одноуровневый `${CLAUDE_PROJECT_DIR}` или полный абсолютный путь.
3. **Крайний вариант — лаунчер плагина**, если окружение не поддерживает вложенную подстановку: лаунчер вычисляет `${AI_WORKSPACE_ROOT:-$CLAUDE_PROJECT_DIR}` и запускает `npx`.

## Проверка пути графа
1. Создать каталог: `mkdir -p "${AI_WORKSPACE_ROOT:-$PWD}/.ai-workspace/memory"` (в `.mcp.json` при незаданной переменной используется `${CLAUDE_PROJECT_DIR}`, в оболочке — текущий каталог проекта).
2. В Claude Code выполнить `/mcp` и убедиться, что подключён сервер `plugin:memory:memory`.
3. Вызвать `create_entities` с тестовой сущностью и проверить файл: `ls -l "${AI_WORKSPACE_ROOT:-$PWD}/.ai-workspace/memory/knowledge-graph.jsonl"`.
4. В сообщении об ошибке путь должен быть абсолютным. Относительный путь в ошибке означает устаревшую конфигурацию `MEMORY_FILE_PATH`.

## Имена инструментов
При подключении через плагин инструменты имеют префикс `mcp__plugin_memory_memory__*`; при проектном подключении сервера с ключом `memory` — `mcp__memory__*`.

| Инструмент | Назначение |
| :--- | :--- |
| `create_entities` | Создание сущностей с типом и начальными наблюдениями |
| `add_observations` | Добавление атомарных фактов к существующим сущностям |
| `create_relations` | Создание направленных связей между сущностями |
| `delete_entities` | Удаление сущности вместе с её наблюдениями и связями |
| `delete_observations` | Удаление устаревших наблюдений |
| `delete_relations` | Удаление устаревших связей |
| `search_nodes` | Точечный поиск сущностей по ключевым словам |
| `open_nodes` | Загрузка выбранных сущностей с наблюдениями и связями |
| `read_graph` | Полная загрузка графа (только для полной ревизии) |

Полные имена плагинных инструментов: `mcp__plugin_memory_memory__create_entities`, `mcp__plugin_memory_memory__add_observations`, `mcp__plugin_memory_memory__create_relations`, `mcp__plugin_memory_memory__delete_entities`, `mcp__plugin_memory_memory__delete_observations`, `mcp__plugin_memory_memory__delete_relations`, `mcp__plugin_memory_memory__search_nodes`, `mcp__plugin_memory_memory__open_nodes`, `mcp__plugin_memory_memory__read_graph`.

## Проектное подключение
Если плагин недоступен, сервер подключается в проектном `.mcp.json`:
```json
{
  "mcpServers": {
    "memory": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-memory"],
      "env": {
        "MEMORY_FILE_PATH": "${CLAUDE_PROJECT_DIR}/.ai-workspace/memory/knowledge-graph.jsonl"
      }
    }
  }
}
```
В проектном `.mcp.json` вложенная подстановка не работает, поэтому здесь используется одноуровневый `${CLAUDE_PROJECT_DIR}`. Если нужен общий граф из `AI_WORKSPACE_ROOT`, укажите полный абсолютный путь в `MEMORY_FILE_PATH`. В этом варианте инструменты называются `mcp__memory__*`.

## Graceful degradation
При отсутствии Node.js/`npx`, сетевого доступа или при отключённом плагине сервер не стартует, и инструменты `mcp__plugin_memory_memory__*` / `mcp__memory__*` не появляются. Скилл `memory-usage` в этом случае предписывает работать без графа: не вызывать MCP-инструменты, не выводить ошибок и предупреждений, а фиксировать знания в markdown-артефактах. Источником истины для решений остаются `docs/adr/`, для задач и отчётов — `.ai-workspace/`.

Отдельный случай — подключённый сервер при отсутствующем каталоге `.ai-workspace/memory/`: файл графа не создаётся, а `create_entities` и `read_graph` возвращают явную ошибку с абсолютным путём. Это ошибка настройки, а не graceful degradation: создайте каталог командой из раздела «Проверка пути графа».

## Версионирование
Единственный версионируемый файл памяти — `.ai-workspace/memory/knowledge-graph.jsonl`. Остальные файлы каталога `.ai-workspace/memory/` не версионируются. Запись выполняется только через MCP-инструменты, JSONL вручную не редактируется, коммит графа выполняет разработчик.
