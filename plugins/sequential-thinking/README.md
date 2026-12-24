# sequential-thinking

Плагин `sequential-thinking` подключает официальный MCP-сервер `@modelcontextprotocol/server-sequential-thinking` и задаёт правила его применения для глубокой проработки гипотез, ветвления сценариев, поиска противоречий и сложных архитектурных аудитов. Плагин автономен: он не зависит от других плагинов, а при отсутствии MCP-рантайма работа продолжается штатным рассуждением.

## Состав
- **MCP-сервер `sequential-thinking` (stdio):** запускается командой `npx -y @modelcontextprotocol/server-sequential-thinking`.
- **Фоновый скилл `sequential-thinking-usage`:** рекомендованные сценарии, границы применения и fallback без инструмента.

## Предусловия
- Node.js 24+ с доступным `npx` (проверка: `node --version && npx --version`). Пакет `@modelcontextprotocol/server-sequential-thinking` 2.2.2 объявляет `engines.node: ">=24"`; версия не закреплена (`npx -y` скачивает latest), поэтому актуальное требование проверяйте в `package.json` установленного пакета.
- Сетевой доступ при первом запуске: `npx` скачивает пакет из npm registry.
- Версия проверена на момент 2026-12-22: latest `2.2.2`, `engines.node: ">=24"`.

## Имена инструментов
При подключении через плагин сервер называется `sequential-thinking`, поэтому инструмент доступен как `mcp__plugin_sequential-thinking_sequential-thinking__sequentialthinking`.

При проектном подключении (сервер с ключом `sequential-thinking`) имя инструмента — `mcp__sequential-thinking__sequentialthinking`.

| Инструмент | Назначение |
| :--- | :--- |
| `sequentialthinking` | Пошаговое рассуждение: `thought`, `thoughtNumber`, `totalThoughts`, `nextThoughtNeeded`, `isRevision`, `revisesThought`, `branchFromThought`, `branchId`, `needsMoreThoughts` |

Инструмент хранит историю шагов в памяти процесса и не является идемпотентным: повторный вызов с тем же `thought` добавляет новый шаг.

## Границы применения
- Рекомендован для гипотез, ветвления сценариев, выявления противоречий и сложных архитектурных аудитов, где важна проверяемая цепочка рассуждений.
- Запрещён для ролей `coder`, `tester` и `reviewer`: реализация, тесты и ревью выполняются без загрузки схемы инструмента в контекст.
- Не подключайте плагин к агентам конвейера разработки; инструмент предназначен для аналитических и архитектурных этапов.

## Проектное подключение
Если плагин недоступен, сервер подключается в проектном `.mcp.json`:
```json
{
  "mcpServers": {
    "sequential-thinking": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-sequential-thinking"]
    }
  }
}
```
В этом варианте инструмент называется `mcp__sequential-thinking__sequentialthinking`.

## Graceful degradation
При отсутствии Node.js/`npx`, сетевого доступа или при отключённом плагине сервер не стартует, и инструмент `mcp__plugin_sequential-thinking_sequential-thinking__sequentialthinking` / `mcp__sequential-thinking__sequentialthinking` не появляется. Скилл `sequential-thinking-usage` в этом случае предписывает выполнять шаги штатным рассуждением, не вызывать MCP-инструменты и не выводить ошибок или шумных предупреждений.
