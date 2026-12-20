# context7

Плагин интеграции удалённого MCP-сервера [Context7](https://context7.com) (`https://mcp.context7.com/mcp`) для получения актуальной документации библиотек и фреймворков агентами `ai-hub`.

## Состав
- **MCP-сервер (`context7`):** подключается по HTTP к `https://mcp.context7.com/mcp`.
- **Фоновый скилл (`context7-usage`):** задаёт протокол вызова `resolve-library-id` и `query-docs` для ролей `architect`, `coder`, `tester` и `reviewer`.

## Переменные окружения (опционально)
Для повышенных лимитов запросов задайте ключ в окружении или `.env`:
```bash
export CONTEXT7_API_KEY="ctx7sk-..."
```
Без ключа сервер работает с публичными лимитами.
