#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/lib/gitignore.sh"

OLD_DIR=".claude/workspace"
NEW_DIR=".ai-workspace"
WITH_MEMORY="false"
TARGET_DIR=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --memory)
      WITH_MEMORY="true"
      shift
      ;;
    -h|--help)
      echo "Usage: migrate-workspace.sh [target_dir] [--memory]"
      exit 0
      ;;
    -*)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
    *)
      TARGET_DIR="$1"
      shift
      ;;
  esac
done

if [[ -z "$TARGET_DIR" ]]; then
  TARGET_DIR="."
fi

if [[ ! -d "$TARGET_DIR" ]]; then
  echo "Error: target directory '$TARGET_DIR' does not exist." >&2
  exit 1
fi

TARGET_DIR="$(cd "$TARGET_DIR" && pwd)"
OLD_PATH="${TARGET_DIR}/${OLD_DIR}"
NEW_PATH="${TARGET_DIR}/${NEW_DIR}"

if [[ -d "$OLD_PATH" ]]; then
  if [[ -d "$NEW_PATH" ]]; then
    echo "Error: both '${OLD_DIR}' and '${NEW_DIR}' exist in '${TARGET_DIR}'. Merge manually before running." >&2
    exit 1
  fi
  mv "$OLD_PATH" "$NEW_PATH"
  echo "Moved: ${OLD_DIR} -> ${NEW_DIR}"
elif [[ -d "$NEW_PATH" ]]; then
  echo "Skip move: '${NEW_DIR}' already exists."
else
  echo "Note: neither '${OLD_DIR}' nor '${NEW_DIR}' found; updating project config files only."
fi

GITIGNORE_FILE="${TARGET_DIR}/.gitignore"
if [[ -f "$GITIGNORE_FILE" ]]; then
  python3 - "$GITIGNORE_FILE" "$OLD_DIR" "$NEW_DIR" <<'EOF'
import sys

path, old_dir, new_dir = sys.argv[1:]
with open(path, "r", encoding="utf-8") as f:
    lines = f.read().splitlines()

updated = []
has_new = False
for line in lines:
    if line.strip() in (old_dir, f"{old_dir}/"):
        if not has_new:
            updated.append(f"{new_dir}/")
            has_new = True
        continue
    if line.strip() in (new_dir, f"{new_dir}/"):
        has_new = True
    updated.append(line)

if not has_new:
    updated.append(f"{new_dir}/")

with open(path, "w", encoding="utf-8") as f:
    f.write("\n".join(updated) + "\n")
EOF
  echo "Updated: .gitignore"
fi

if [[ "$WITH_MEMORY" == "true" ]]; then
  normalize_workspace_ignore "$GITIGNORE_FILE"
  mkdir -p "${NEW_PATH}/memory"
  if [[ ! -e "${NEW_PATH}/memory/knowledge-graph.jsonl" ]]; then
    : > "${NEW_PATH}/memory/knowledge-graph.jsonl"
  fi
  echo "Updated: .gitignore (memory rules)"
fi

for settings_rel in ".claude/settings.json" ".claude/settings.local.json"; do
  SETTINGS_FILE="${TARGET_DIR}/${settings_rel}"
  if [[ -f "$SETTINGS_FILE" ]]; then
    python3 - "$SETTINGS_FILE" "$OLD_DIR" "$NEW_DIR" <<'EOF'
import json, sys

path, old_dir, new_dir = sys.argv[1:]
with open(path, "r", encoding="utf-8") as f:
    data = json.load(f)

perms = data.get("permissions", {})
allow = perms.get("allow")
if isinstance(allow, list):
    new_allow = []
    for item in allow:
        replaced = item.replace(f"**/{old_dir}/**", f"{new_dir}/**").replace(f"{old_dir}/**", f"{new_dir}/**")
        if replaced not in new_allow:
            new_allow.append(replaced)
    for required in (f"Read({new_dir}/**)", f"Write({new_dir}/**)", f"Edit({new_dir}/**)"):
        if required not in new_allow:
            new_allow.append(required)
    perms["allow"] = new_allow

with open(path, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
EOF
    echo "Updated: ${settings_rel}"
  fi
done

PATHS_RULE="${TARGET_DIR}/.claude/rules/workspace-paths.md"
if [[ -f "$PATHS_RULE" ]]; then
  python3 - "$PATHS_RULE" "$OLD_DIR" "$NEW_DIR" <<'EOF'
import sys

path, old_dir, new_dir = sys.argv[1:]
with open(path, "r", encoding="utf-8") as f:
    content = f.read()

new_content = content.replace(old_dir, new_dir)
if new_content != content:
    with open(path, "w", encoding="utf-8") as f:
        f.write(new_content)
    print("Updated: .claude/rules/workspace-paths.md")
EOF
fi

remove_legacy_lock() {
  local file="$1" fd
  [[ -f "$file" ]] || return 0
  if ! { exec {fd}<"$file"; } 2>/dev/null; then
    echo "Warning: cannot open legacy lock '${file}'; skipping." >&2
    return 0
  fi
  if flock -n "$fd" 2>/dev/null; then
    rm -f -- "$file"
    echo "Removed legacy lock: ${file}"
  else
    echo "Warning: legacy lock '${file}' is held by another process; skipping." >&2
  fi
  exec {fd}>&-
  return 0
}

cleanup_legacy_locks() {
  local tasks_dir="${NEW_PATH}/tasks"
  local state_lock="${NEW_PATH}/time-tracking/state.json.lock"

  if ! command -v find >/dev/null 2>&1; then
    echo "Warning: 'find' is unavailable; skipping legacy lock cleanup." >&2
    return 0
  fi
  if ! command -v flock >/dev/null 2>&1; then
    echo "Warning: 'flock' is unavailable; skipping legacy lock cleanup." >&2
    return 0
  fi

  if [[ -d "$tasks_dir" ]]; then
    while IFS= read -r -d '' file; do
      remove_legacy_lock "$file"
    done < <(find "$tasks_dir" -type f -name '*.md.lock' -print0 2>/dev/null)
  fi

  remove_legacy_lock "$state_lock"

  if [[ -d "$tasks_dir" ]]; then
    local nested
    for nested in "$tasks_dir"/*/.ai-workspace; do
      [[ -d "$nested" ]] || continue
      while IFS= read -r -d '' file; do
        remove_legacy_lock "$file"
      done < <(find "$nested" -type f -name '*.md.lock' -print0 2>/dev/null)
      while IFS= read -r -d '' file; do
        remove_legacy_lock "$file"
      done < <(find "$nested" -type f -path '*/time-tracking/state.json.lock' -print0 2>/dev/null)
      find "$nested" -depth -type d -empty -delete 2>/dev/null || true
    done
  fi
}

cleanup_legacy_locks || true

echo "Workspace migration completed for ${TARGET_DIR}."
