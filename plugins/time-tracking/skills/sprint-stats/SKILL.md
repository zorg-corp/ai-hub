---
name: sprint-stats
description: Рассчитывает и выводит статистику чистого рабочего времени по агентам и задачам для активного или архивного спринта.
argument-hint: "[sprint-id]"
disable-model-invocation: true
---

Перед началом работы обязательно прочитай и строго соблюдай общие стандарты из файла `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}/rules/shared-standards.md`.

# Аналитика времени спринта (Sprint Stats)

Скрипт строит сводную таблицу по агентам (`by_agent`) и детализацию по задачам с разбивкой времени по агентам. Legacy-задачи без `agent`/`by_agent` учитываются по полю `role`. Если задана переменная окружения `AI_WORKSPACE_ROOT`, задачи ищутся в `$AI_WORKSPACE_ROOT/.ai-workspace/`.

Запусти скрипт подсчета статистики по задачам указанного спринта (`$ARGUMENTS`):

```bash
PLUGIN_DIR="${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}"
python3 "$PLUGIN_DIR/skills/sprint-stats/scripts/calc_stats.py" $ARGUMENTS
```

Выведи полученную Markdown-таблицу пользователю без искажения цифр.
