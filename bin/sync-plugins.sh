#!/usr/bin/env bash
set -euo pipefail

if [ -t 1 ]; then
  GREEN='\033[0;32m'
  RED='\033[0;31m'
  NC='\033[0m'
else
  GREEN=''
  RED=''
  NC=''
fi

has_errors=0

echo "Проверка маркетплейса:"
if output=$(claude plugin validate . 2>&1); then
  echo -e "  ${GREEN}[OK]${NC} marketplace"
else
  echo -e "  ${RED}[ERROR]${NC} marketplace"
  echo "$output" | sed 's/^/    /'
  has_errors=1
fi

echo "Проверка плагинов:"
for plugin_dir in plugins/*/; do
  plugin_name=$(basename "$plugin_dir")
  plugin_errors=""

  if ! output=$(claude plugin validate "$plugin_dir" 2>&1); then
    plugin_errors+="$output"$'\n'
  fi

  claude_manifest="${plugin_dir}.claude-plugin/plugin.json"
  cursor_manifest="${plugin_dir}.cursor-plugin/plugin.json"
  if [[ -f "$claude_manifest" && -f "$cursor_manifest" ]]; then
    version_check=$(python3 - "$claude_manifest" "$cursor_manifest" <<'EOF'
import json, sys
with open(sys.argv[1], encoding="utf-8") as f1, open(sys.argv[2], encoding="utf-8") as f2:
    v1 = json.load(f1).get("version")
    v2 = json.load(f2).get("version")
if v1 != v2:
    print(f"version mismatch: .claude-plugin={v1} vs .cursor-plugin={v2}")
EOF
)
    if [[ -n "$version_check" ]]; then
      plugin_errors+="$version_check"$'\n'
    fi
  fi

  if [[ -d "${plugin_dir}hooks" ]]; then
    while IFS= read -r hook_file; do
      if [[ ! -x "$hook_file" ]]; then
        plugin_errors+="missing +x permission: $hook_file"$'\n'
      fi
    done < <(find "${plugin_dir}hooks" -maxdepth 1 -type f \( -name "*.sh" -o -name "*.py" \))
  fi

  mcp_config="${plugin_dir}.mcp.json"
  if [[ -f "$mcp_config" ]]; then
    if ! mcp_error=$(python3 - "$mcp_config" <<'EOF'
import json, sys
path = sys.argv[1]
try:
    with open(path, encoding="utf-8") as f:
        json.load(f)
except (OSError, json.JSONDecodeError) as exc:
    print(f"invalid .mcp.json: {path}: {exc}")
    sys.exit(1)
EOF
); then
      plugin_errors+="$mcp_error"$'\n'
    fi
  fi

  if [[ -z "$plugin_errors" ]]; then
    echo -e "  ${GREEN}[OK]${NC} $plugin_name"
  else
    echo -e "  ${RED}[ERROR]${NC} $plugin_name"
    printf "%s" "$plugin_errors" | sed 's/^/    /'
    has_errors=1
  fi
done

if [ "$has_errors" -ne 0 ]; then
  exit 1
fi
