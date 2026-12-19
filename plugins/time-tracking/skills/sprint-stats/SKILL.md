---
name: sprint-stats
description: Рассчитывает и выводит статистику чистого рабочего времени по задачам и ролям для активного или архивного спринта.
argument-hint: "[sprint-id]"
disable-model-invocation: true
---

Перед началом работы обязательно прочитай и строго соблюдай общие стандарты из файла `${CLAUDE_PLUGIN_ROOT}/rules/shared-standards.md`.

# Аналитика времени спринта (Sprint Stats)

Запусти скрипт подсчета статистики по задачам указанного спринта (`$ARGUMENTS`):

```bash
PLUGIN_DIR="\({CLAUDE_PLUGIN_ROOT:-\)CURSOR_PLUGIN_ROOT}"
python3 "\(PLUGIN_DIR/skills/sprint-stats/scripts/calc_stats.py" \)ARGUMENTS
```

Выведи полученную Markdown-таблицу пользователю без искажения цифр.
