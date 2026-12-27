#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR=""

for arg in "$@"; do
  case "$arg" in
    -h|--help)
      echo "Usage: update-plugins.sh [project-dir]"
      exit 0
      ;;
    -*)
      echo "Error: unknown option '$arg'" >&2
      exit 2
      ;;
    *)
      if [[ -n "$PROJECT_DIR" ]]; then
        echo "Error: unknown argument '$arg'" >&2
        exit 2
      fi
      PROJECT_DIR="$arg"
      ;;
  esac
done

if [[ -z "$PROJECT_DIR" ]]; then
  PROJECT_DIR="$(pwd)"
fi

if [[ ! -d "$PROJECT_DIR" ]]; then
  echo "Error: project directory '$PROJECT_DIR' does not exist" >&2
  exit 2
fi

PROJECT_DIR="$(cd "$PROJECT_DIR" && pwd)"
cd "$PROJECT_DIR"

if [[ ! -f "${PROJECT_DIR}/.claude/settings.json" ]]; then
  echo "Error: required settings file not found: ${PROJECT_DIR}/.claude/settings.json" >&2
  exit 1
fi

if ! command -v claude >/dev/null 2>&1; then
  echo "Error: 'claude' CLI was not found in PATH" >&2
  exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
  echo "Error: 'python3' is required but was not found in PATH" >&2
  exit 1
fi

if ! PLUGIN_LINES="$(python3 - "${PROJECT_DIR}/.claude/settings.json" "${PROJECT_DIR}/.claude/settings.local.json" <<'PY'
import json
import os
import sys

project_path, local_path = sys.argv[1], sys.argv[2]


def fail(message):
    print(f"Error: {message}", file=sys.stderr)
    sys.exit(1)


def load_enabled(path):
    if not os.path.isfile(path):
        return {}
    try:
        with open(path, "r", encoding="utf-8") as handle:
            data = json.load(handle)
    except (OSError, ValueError) as exc:
        fail(f"cannot parse {path}: {exc}")
    if not isinstance(data, dict):
        fail(f"cannot parse {path}: top-level value is not an object")
    enabled = data.get("enabledPlugins", {})
    if not isinstance(enabled, dict):
        fail(f"cannot parse {path}: enabledPlugins is not an object")
    return enabled


project = load_enabled(project_path)
local = load_enabled(local_path)

ordered = list(project.keys())
for key in local:
    if key not in ordered:
        ordered.append(key)

for key in ordered:
    value = local[key] if key in local else project.get(key)
    if value is True:
        print(key)
PY
)"; then
  exit 1
fi

PLUGIN_IDS=()
if [[ -n "$PLUGIN_LINES" ]]; then
  while IFS= read -r plugin_id; do
    PLUGIN_IDS+=("$plugin_id")
  done <<< "$PLUGIN_LINES"
fi

if [[ ${#PLUGIN_IDS[@]} -eq 0 ]]; then
  exit 0
fi

FAILED=0

for plugin_id in "${PLUGIN_IDS[@]}"; do
  status=0
  output=""
  if output="$(claude plugin update "$plugin_id" --scope project --json 2>/dev/null)"; then
    status=0
  else
    status=$?
  fi

  if ! python3 - "$plugin_id" "$status" "$output" <<'PY'
import json
import sys

fallback_id = sys.argv[1]
status = int(sys.argv[2])
payload = sys.argv[3]

try:
    data = json.loads(payload)
except ValueError:
    data = None

name = fallback_id
if isinstance(data, dict):
    name = data.get("pluginId") or fallback_id

GREEN = "\033[0;32m"
RED = "\033[0;31m"
NC = "\033[0m"


def paint(stream, code, token):
    if stream.isatty():
        return f"{code}{token}{NC}"
    return token


def fail(message):
    print(f"{paint(sys.stderr, RED, '[ERROR]')} {name}: {message}", file=sys.stderr)
    sys.exit(1)


if status != 0:
    message = None
    if isinstance(data, dict):
        message = data.get("message") or data.get("failureCode")
    fail(message or f"update command failed with exit code {status}")

if not isinstance(data, dict):
    fail("unreadable JSON response")

if data.get("outcome") == "failed":
    fail(data.get("message") or data.get("failureCode") or "plugin update failed")

outcome = data.get("updateOutcome")
old_version = data.get("oldVersion")
new_version = data.get("newVersion")

if outcome == "updated" and old_version and new_version:
    print(f"{paint(sys.stdout, GREEN, '[OK]')} {name} {old_version} -> {new_version}")
elif outcome == "up_to_date" and (new_version or old_version):
    print(f"[  ] {name} {new_version or old_version}")
else:
    fail(data.get("message") or "unexpected update response")
PY
  then
    FAILED=1
  fi
done

exit "$FAILED"
