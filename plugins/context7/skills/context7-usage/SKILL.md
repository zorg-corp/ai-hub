---
name: context7-usage
description: Обязательный поиск актуальной документации библиотек, SDK и фреймворков через MCP-инструменты mcp__plugin_context7_context7__resolve-library-id и mcp__plugin_context7_context7__query-docs.
---

# Протокол работы с документацией (Context7 MCP)

При необходимости узнать API, версии, сигнатуры методов или примеры использования внешних библиотек и фреймворков **всегда используй MCP-инструменты Context7 вместо `WebFetch` и `WebSearch`**.

## Доступные MCP-инструменты
1. `mcp__plugin_context7_context7__resolve-library-id` — поиск идентификатора библиотеки (`libraryName`, `query`).
2. `mcp__plugin_context7_context7__query-docs` — запрос фрагментов документации по `libraryId` и вопросу (`query`).

## Правила вызова
- Не используй `WebFetch` для чтения `pkg.go.dev`, `docs.rs`, `npmjs.com`, `packagist.org` и официальных сайтов документаций, пока не проверил библиотеку через Context7.
- Если в проекте зафиксирована версия (в `go.mod`, `composer.json`, `package.json`, `pyproject.toml`), укажи её в параметре `query`.
- Если сервер Context7 недоступен или библиотека в нём отсутствует — зафиксируй это в отчёте и только тогда используй резервные способы.
