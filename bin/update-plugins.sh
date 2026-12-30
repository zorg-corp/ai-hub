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

PREFLIGHT_KNOWN="false"
INSTALLED_IDS=""
if LIST_OUTPUT="$(claude plugin list --json 2>/dev/null)"; then
  if INSTALLED_IDS="$(python3 - "$LIST_OUTPUT" <<'PY'
import json
import sys

try:
    data = json.loads(sys.argv[1])
except ValueError:
    sys.exit(1)

if not isinstance(data, list):
    sys.exit(1)

for entry in data:
    if not isinstance(entry, dict):
        continue
    if entry.get("scope") != "project":
        continue
    plugin_id = entry.get("id")
    if isinstance(plugin_id, str) and plugin_id:
        print(plugin_id)
PY
)"; then
    PREFLIGHT_KNOWN="true"
    INSTALLED_IDS="${INSTALLED_IDS//$'\n'/ }"
  fi
fi

FAILED=0
SNAPSHOT_DIR=""

take_snapshot() {
  if [[ -n "$SNAPSHOT_DIR" ]]; then
    return 0
  fi
  local dir=""
  if ! dir="$(python3 - "$PROJECT_DIR" <<'PY'
import os
import shutil
import sys
import tempfile

project = sys.argv[1]
target = tempfile.mkdtemp(prefix="update-plugins-")
for name in ("settings.json", "settings.local.json"):
    source = os.path.join(project, ".claude", name)
    if os.path.isfile(source):
        shutil.copyfile(source, os.path.join(target, name))
print(target)
PY
)"; then
    SNAPSHOT_DIR=""
    return 0
  fi
  SNAPSHOT_DIR="$dir"
}

restore_settings() {
  if [[ -z "$SNAPSHOT_DIR" ]]; then
    return 0
  fi
  if ! python3 - "$SNAPSHOT_DIR" "$PROJECT_DIR" <<'PY'
import json
import os
import shutil
import sys

snapshot, project = sys.argv[1], sys.argv[2]


def load(path):
    with open(path, "r", encoding="utf-8") as handle:
        return json.load(handle)


def same_semantics(original, current):
    try:
        return load(original) == load(current)
    except (OSError, ValueError):
        return False


try:
    for name in ("settings.json", "settings.local.json"):
        original = os.path.join(snapshot, name)
        current = os.path.join(project, ".claude", name)
        if not os.path.isfile(original) or not os.path.isfile(current):
            continue
        with open(original, "rb") as handle:
            original_bytes = handle.read()
        with open(current, "rb") as handle:
            current_bytes = handle.read()
        if original_bytes == current_bytes:
            continue
        if not same_semantics(original, current):
            continue
        with open(current, "wb") as handle:
            handle.write(original_bytes)
finally:
    shutil.rmtree(snapshot, ignore_errors=True)
PY
  then
    SNAPSHOT_DIR=""
  fi
}

report_result() {
  local plugin_id="$1"
  local kind="$2"
  local status="$3"
  local payload="$4"
  python3 - "$plugin_id" "$kind" "$status" "$payload" <<'PY'
import json
import sys

plugin_id = sys.argv[1]
kind = sys.argv[2]
status = int(sys.argv[3])
payload = sys.argv[4]

try:
    data = json.loads(payload)
except ValueError:
    data = None

name = plugin_id
if isinstance(data, dict):
    name = data.get("pluginId") or plugin_id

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


def failure_message(command):
    if isinstance(data, dict):
        message = data.get("message") or data.get("failureCode")
        if message:
            return message
    if status != 0:
        return f"{command} command failed with exit code {status}"
    return "unreadable JSON response"


if kind == "install_error":
    fail(failure_message("install"))

if kind == "probe" and isinstance(data, dict) and data.get("failureCode") == "not_installed":
    sys.exit(3)

if status != 0:
    fail(failure_message("update"))

if not isinstance(data, dict):
    fail("unreadable JSON response")

if data.get("outcome") == "failed":
    fail(data.get("message") or data.get("failureCode") or "plugin update failed")

old_version = data.get("oldVersion")
new_version = data.get("newVersion")

if kind == "new":
    version = new_version or old_version
    if version:
        print(f"{paint(sys.stdout, GREEN, '[NEW]')} {name} {version}")
        sys.exit(0)
    fail(data.get("message") or "unexpected update response")

outcome = data.get("updateOutcome")
if outcome == "updated" and old_version and new_version:
    print(f"{paint(sys.stdout, GREEN, '[OK]')} {name} {old_version} -> {new_version}")
elif outcome == "up_to_date" and (new_version or old_version):
    print(f"[  ] {name} {new_version or old_version}")
else:
    fail(data.get("message") or "unexpected update response")
PY
}

bootstrap_plugin() {
  local plugin_id="$1"
  local status=0
  local output=""

  take_snapshot

  status=0
  output="$(claude plugin install "$plugin_id" --scope project --json 2>/dev/null)" || status=$?
  if [[ "$status" -ne 0 ]]; then
    report_result "$plugin_id" install_error "$status" "$output" || true
    return 1
  fi

  status=0
  output=""
  if output="$(claude plugin update "$plugin_id" --scope project --json 2>/dev/null)"; then
    status=0
  else
    status=$?
  fi

  report_result "$plugin_id" new "$status" "$output"
}

for plugin_id in "${PLUGIN_IDS[@]}"; do
  if [[ "$PREFLIGHT_KNOWN" == "true" && " ${INSTALLED_IDS} " != *" ${plugin_id} "* ]]; then
    if ! bootstrap_plugin "$plugin_id"; then
      FAILED=1
    fi
    continue
  fi

  status=0
  output=""
  if output="$(claude plugin update "$plugin_id" --scope project --json 2>/dev/null)"; then
    status=0
  else
    status=$?
  fi

  if [[ "$PREFLIGHT_KNOWN" == "true" ]]; then
    if ! report_result "$plugin_id" update "$status" "$output"; then
      FAILED=1
    fi
    continue
  fi

  probe_rc=0
  report_result "$plugin_id" probe "$status" "$output" || probe_rc=$?
  if [[ "$probe_rc" -eq 3 ]]; then
    if ! bootstrap_plugin "$plugin_id"; then
      FAILED=1
    fi
  elif [[ "$probe_rc" -ne 0 ]]; then
    FAILED=1
  fi
done

restore_settings

exit "$FAILED"
