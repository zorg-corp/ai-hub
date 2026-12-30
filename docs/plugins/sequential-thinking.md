# sequential-thinking

Автономный плагин пошагового рассуждения для гипотез, ветвления сценариев, поиска противоречий и сложных архитектурных аудитов.

* **MCP-сервер `sequential-thinking` (stdio):** `npx -y @modelcontextprotocol/server-sequential-thinking`; инструмент `mcp__plugin_sequential-thinking_sequential-thinking__sequentialthinking`.
* **Рантайм и проверка:** Node.js 24+ с доступным `npx` (проверка: `node --version && npx --version`). Пакет `@modelcontextprotocol/server-sequential-thinking` объявляет `engines.node: ">=24"`; версия не закреплена (`npx -y` скачивает latest). Проверено 2026-12-30: latest `2.2.2`, `engines.node: ">=24"`; локально node v24.16.0, npx 11.13.0.
* **Первый запуск:** нужен сетевой доступ — `npx` скачивает пакет из npm registry.
* **Границы применения:** рекомендован аналитическим и архитектурным этапам; не подключается к `coder`, `tester` и `reviewer`, чтобы не загружать схему инструмента в контекст реализации, тестов и ревью.
* **Graceful degradation:** при отсутствии `node.js`/`npx` или плагина шаги выполняются штатным рассуждением без ошибок и шумных предупреждений.

[← Назад к индексу плагинов](../plugins.md)
