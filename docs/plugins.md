# Плагины ai-hub

Указатель страниц плагинов репозитория. Детали каждого плагина — назначение, состав агентов и скиллов, контракты и ограничения — ведутся на отдельной странице `docs/plugins/<name>.md`. Корневой `README.md` остаётся лендингом, а каждая карточка `plugins/<name>/README.md` ссылается на страницу этого плагина.

## Синтаксис вызова субагентов и скиллов

| Сущность | Claude Code | Cursor |
| :--- | :--- | :--- |
| **Субагент напрямую** | `@agent-<plugin>:<role>` (напр. `@agent-core-workflow:architect`) | `/<role>` (напр. `/architect`) |
| **Скилл / команда** | `/<plugin>:<skill>` (напр. `/core-workflow:create-task`) | `/<skill>` |

* **Claude Code:** напрямую через `/` запускаются только скиллы. Для прямого `@`-вызова плагинного субагента из чата обязателен префикс `agent-` (`@agent-core-workflow:architect`), при этом в параметре `subagent_type` инструмента `Agent` префикс не используется (`core-workflow:architect`). Для запуска архитектора через слэш-команду с гарантированным уходом в фон используй скилл-обёртку `/core-workflow:create-task`.
* **Cursor:** префикс `agent-` не используется — субагенты и скиллы вызываются через `/` по своему имени (`name`).

## Плагины

* [core-workflow](plugins/core-workflow.md)
* [time-tracking](plugins/time-tracking.md)
* [symfony-ddd](plugins/symfony-ddd.md)
* [go-stack](plugins/go-stack.md)
* [frontend-ts](plugins/frontend-ts.md)
* [ml-engineering](plugins/ml-engineering.md)
* [memory](plugins/memory.md)
* [sequential-thinking](plugins/sequential-thinking.md)
* [fetch](plugins/fetch.md)
* [analyst](plugins/analyst.md)
* [context7](plugins/context7.md)
* [devops](plugins/devops.md)
* [ai-platform-stack](plugins/ai-platform-stack.md)
