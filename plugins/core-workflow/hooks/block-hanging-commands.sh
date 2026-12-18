#!/usr/bin/env bash
set -euo pipefail

INPUT=$(cat)

COMMAND=$(python3 -c '
import sys, json
try:
    data = json.load(sys.stdin)
    print(data.get("tool_input", {}).get("command", ""))
except Exception:
    print("")
' <<< "$INPUT")

if [[ -z "$COMMAND" ]]; then
  exit 0
fi

deny() {
  local reason="$1"
  python3 -c '
import sys, json
print(json.dumps({
    "hookSpecificOutput": {
        "hookEventName": "PreToolUse",
        "permissionDecision": "deny",
        "permissionDecisionReason": sys.argv[1]
    }
}, ensure_ascii=False))
' "$reason"
  exit 0
}

if echo "$COMMAND" | grep -Eq '(^|[;&|]\s*)(vim|vi|nano|emacs|less|more|top|htop|man)(\s|$)'; then
  deny "Команда использует интерактивный TUI-редактор или пейджер. Используй неинтерактивные команды (cat, head, tail -n, sed) или флаг --no-pager."
fi

if echo "$COMMAND" | grep -Eq 'git\s+(rebase|add|checkout|reset)\s+.*(-i|--interactive|-p|--patch)'; then
  deny "Интерактивный режим git (-i / -p) заблокирован, так как он подвешивает сессию."
fi

if echo "$COMMAND" | grep -Eq '(^|[;&|]\s*)tail\s+.*(-f|--follow)'; then
  deny "Команда tail -f работает бесконечно и подвешивает терминал. Используй tail -n 100."
fi

if echo "$COMMAND" | grep -Eq '(npm|pnpm|yarn)\s+(run\s+)?(dev|start|watch)(\s|$)' || echo "$COMMAND" | grep -Eq '(^|[;&|]\s*)(vite|webpack\s+--watch|phpunit-watcher)(\s|$)'; then
  deny "Запуск dev-сервера или watch-режима в блокирующем режиме запрещен. Используй разовый запуск сборки/тестов."
fi

if echo "$COMMAND" | grep -Eq 'docker(\s+compose|-compose)\s+up(\s|$)' && ! echo "$COMMAND" | grep -Eq '(\s-d(\s|$)|\s--detach(\s|$))'; then
  deny "Запуск docker compose up без флага -d (--detach) заблокирован, чтобы не блокировать вывод терминала."
fi

if echo "$COMMAND" | grep -Eq 'bin/console\s+doctrine:migrations:migrate' && ! echo "$COMMAND" | grep -Eq '(\s-n(\s|$)|\s--no-interaction(\s|$))'; then
  deny "Выполнение миграций Symfony без флага --no-interaction (-n) может зависнуть на вопросе подтверждения."
fi

exit 0
