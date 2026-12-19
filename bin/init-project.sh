#!/usr/bin/env bash
set -euo pipefail

REPO_SLUG="zorg-corp/ai-hub"
REPO_REF="${AI_HUB_REF:-main}"
RAW_BASE_URL="https://raw.githubusercontent.com/${REPO_SLUG}/${REPO_REF}"

TARGET_DIR=""
STACKS=""
TIME_TRACKING="false"
LOCAL_MODE="false"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --stack=*)
      STACKS="${1#*=}"
      shift
      ;;
    --stack)
      if [[ $# -lt 2 || "$2" == -* ]]; then
        echo "Error: --stack requires a value" >&2
        exit 1
      fi
      STACKS="$2"
      shift 2
      ;;
    --time-tracking)
      TIME_TRACKING="true"
      shift
      ;;
    --local)
      LOCAL_MODE="true"
      shift
      ;;
    -h|--help)
      echo "Usage: init-project.sh [target_dir] [--stack=go,frontend] [--time-tracking] [--local]"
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

SCRIPT_PATH="${BASH_SOURCE[0]:-}"
HUB_ROOT=""
if [[ -n "$SCRIPT_PATH" && -f "$SCRIPT_PATH" ]]; then
  CANDIDATE_ROOT="$(cd "$(dirname "$SCRIPT_PATH")/.." && pwd)"
  if [[ -d "${CANDIDATE_ROOT}/project-skeleton" ]]; then
    HUB_ROOT="$CANDIDATE_ROOT"
  fi
fi

if [[ "$LOCAL_MODE" == "true" && -z "$HUB_ROOT" ]]; then
  echo "Error: --local requires running init-project.sh from a local ai-hub clone." >&2
  exit 1
fi

if [[ -z "$TARGET_DIR" ]]; then
  TARGET_DIR="."
fi

mkdir -p "$TARGET_DIR"
TARGET_DIR="$(cd "$TARGET_DIR" && pwd)"

fetch_file() {
  local rel_path="$1"
  local dest_path="${TARGET_DIR}/${rel_path}"
  mkdir -p "$(dirname "$dest_path")"

  if [[ -n "$HUB_ROOT" ]]; then
    cp "${HUB_ROOT}/project-skeleton/${rel_path}" "$dest_path"
  else
    curl -fsSL "${RAW_BASE_URL}/project-skeleton/${rel_path}" -o "$dest_path"
  fi
}

SKELETON_FILES=(
  "AGENTS.md"
  "CLAUDE.md"
  ".claude/settings.json"
  ".claude/rules/workspace-paths.md"
)

for file in "${SKELETON_FILES[@]}"; do
  fetch_file "$file"
done

PLUGINS="core-workflow"
if [[ -n "$STACKS" ]]; then
  IFS=',' read -ra STACK_ARR <<< "$STACKS"
  for s in "${STACK_ARR[@]}"; do
    case "$(echo "$s" | xargs)" in
      symfony)  PLUGINS="${PLUGINS},symfony-ddd" ;;
      go)       PLUGINS="${PLUGINS},go-stack" ;;
      frontend) PLUGINS="${PLUGINS},frontend-ts" ;;
      ml)       PLUGINS="${PLUGINS},ml-engineering" ;;
      "")       ;;
      *)        echo "Warning: unknown stack '$s'" >&2 ;;
    esac
  done
fi

if [[ "$TIME_TRACKING" == "true" ]]; then
  PLUGINS="${PLUGINS},time-tracking"
fi

python3 - <<'EOF' "${TARGET_DIR}/.claude/settings.json" "$LOCAL_MODE" "$HUB_ROOT" "$REPO_SLUG" "$PLUGINS"
import json, sys

settings_path, local_mode, hub_root, repo_slug, plugins_csv = sys.argv[1:]

with open(settings_path, "r", encoding="utf-8") as f:
    data = json.load(f)

if local_mode == "true":
    data["extraKnownMarketplaces"]["ai-hub"]["source"] = {
        "source": "directory",
        "path": hub_root,
    }
else:
    data["extraKnownMarketplaces"]["ai-hub"]["source"] = {
        "source": "github",
        "repo": repo_slug,
    }

plugins = [p.strip() for p in plugins_csv.split(",") if p.strip()]
data["enabledPlugins"] = {f"{p}@ai-hub": True for p in plugins}

with open(settings_path, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
EOF

mkdir -p "${TARGET_DIR}/docs/adr" "${TARGET_DIR}/docs/audits"

GITIGNORE_FILE="${TARGET_DIR}/.gitignore"
touch "$GITIGNORE_FILE"
for entry in ".claude/workspace/" ".claude/settings.local.json"; do
  if ! grep -qxF "$entry" "$GITIGNORE_FILE"; then
    echo "$entry" >> "$GITIGNORE_FILE"
  fi
done

if [[ -d "${TARGET_DIR}/.git" ]]; then
  HOOK_FILE="${TARGET_DIR}/.git/hooks/pre-commit"
  cat <<'HOOK' > "$HOOK_FILE"
#!/usr/bin/env bash
if git diff --cached --name-only | grep -q ' '; then
  echo "Error: staged file paths contain spaces." >&2
  exit 1
fi
HOOK
  chmod +x "$HOOK_FILE"
fi

echo "Initialized ai-hub project in ${TARGET_DIR} (plugins: ${PLUGINS}, local_source: ${LOCAL_MODE})"
