#!/usr/bin/env bash
set -euo pipefail

INPUT=$(cat)

FILE_PATH=$(python3 -c '
import sys, json
try:
    data = json.load(sys.stdin)
    print(data.get("tool_input", {}).get("file_path", ""))
except Exception:
    print("")
' <<< "$INPUT")

if [[ -z "$FILE_PATH" ]]; then
  exit 0
fi

if [[ "$FILE_PATH" == *" "* ]]; then
  python3 -c '
import sys, json
print(json.dumps({
    "hookSpecificOutput": {
        "hookEventName": "PreToolUse",
        "permissionDecision": "deny",
        "permissionDecisionReason": f"Путь \"{sys.argv[1]}\" содержит пробелы. Используй kebab-case (дефисы) или snake_case."
    }
}, ensure_ascii=False))
' "$FILE_PATH"
  exit 0
fi

exit 0
