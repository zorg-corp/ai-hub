#!/usr/bin/env bash
set -euo pipefail

REPO_SLUG="zorg-corp/ai-hub"
REPO_REF="${AI_HUB_REF:-main}"
WORKSPACE_DIR=".ai-workspace"

TARGET_DIR=""
STACKS=""
MODULES=""
CLIENTS=""
TIME_TRACKING="false"
LOCAL_MODE="false"
WITH_CONTEXT7="false"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --ref=*)
      REPO_REF="${1#*=}"
      shift
      ;;
    --ref)
      if [[ $# -lt 2 || "$2" == -* ]]; then
        echo "Error: --ref requires a value" >&2
        exit 1
      fi
      REPO_REF="$2"
      shift 2
      ;;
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
    --modules=*)
      MODULES="${1#*=}"
      shift
      ;;
    --modules)
      if [[ $# -lt 2 || "$2" == -* ]]; then
        echo "Error: --modules requires a value" >&2
        exit 1
      fi
      MODULES="$2"
      shift 2
      ;;
    --client=*|--clients=*)
      CLIENTS="${1#*=}"
      shift
      ;;
    --client|--clients)
      if [[ $# -lt 2 || "$2" == -* ]]; then
        echo "Error: --client requires a value" >&2
        exit 1
      fi
      CLIENTS="$2"
      shift 2
      ;;
    --time-tracking)
      TIME_TRACKING="true"
      shift
      ;;
    --context7)
      WITH_CONTEXT7="true"
      shift
      ;;
    --local)
      LOCAL_MODE="true"
      shift
      ;;
    -h|--help)
      echo "Usage: init-project.sh [target_dir] [--stack=go,frontend] [--modules=mod1,mod2] [--client=app] [--time-tracking] [--context7] [--local] [--ref=branch]"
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

RAW_BASE_URL="https://raw.githubusercontent.com/${REPO_SLUG}/${REPO_REF}"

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

if [[ -n "$TARGET_DIR" ]]; then
  if [[ -e "$TARGET_DIR" && ! -d "$TARGET_DIR" ]]; then
    echo "Error: target path '${TARGET_DIR}' exists and is not a directory." >&2
    exit 1
  fi
  if [[ -d "$TARGET_DIR" && -n "$(ls -A "$TARGET_DIR" 2>/dev/null)" ]]; then
    echo "Error: target directory '${TARGET_DIR}' already exists and is not empty." >&2
    exit 1
  fi
  mkdir -p "$TARGET_DIR"
else
  TARGET_DIR="."
  if [[ -n "$(ls -A "$TARGET_DIR" 2>/dev/null)" ]]; then
    echo "Error: current directory is not empty. Specify a new directory path or run in an empty directory." >&2
    exit 1
  fi
fi

TARGET_DIR="$(cd "$TARGET_DIR" && pwd)"
PROJECT_NAME="$(basename "$TARGET_DIR")"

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

append_gitignore() {
  local entry="$1"
  local gitignore_file="${TARGET_DIR}/.gitignore"
  touch "$gitignore_file"
  if ! grep -qxF "$entry" "$gitignore_file"; then
    echo "$entry" >> "$gitignore_file"
  fi
}

SKELETON_FILES=(
  "AGENTS.md"
  "CLAUDE.md"
  ".claude/settings.json"
  ".claude/rules/workspace-paths.md"
  "docs/index.md"
)

for file in "${SKELETON_FILES[@]}"; do
  fetch_file "$file"
done

PLUGINS="core-workflow"
STACK_LABELS=()
LINT_COMMANDS=()
TEST_COMMANDS=()

if [[ -n "$STACKS" ]]; then
  IFS=',' read -ra STACK_ARR <<< "$STACKS"
  for s in "${STACK_ARR[@]}"; do
    case "$(echo "$s" | xargs)" in
      symfony)
        PLUGINS="${PLUGINS},symfony-ddd"
        STACK_LABELS+=("PHP / Symfony")
        LINT_COMMANDS+=("\`vendor/bin/phpstan analyse\`")
        TEST_COMMANDS+=("\`php bin/phpunit\`")
        append_gitignore "vendor/"
        ;;
      go)
        PLUGINS="${PLUGINS},go-stack"
        STACK_LABELS+=("Go")
        if command -v golangci-lint >/dev/null 2>&1; then
          LINT_COMMANDS+=("\`golangci-lint run ./...\` (\`make lint\`)")
        else
          LINT_COMMANDS+=("\`go vet ./...\` (\`make lint\`)")
        fi
        TEST_COMMANDS+=("\`go test -race -v ./...\` (\`make test\`)")
        append_gitignore "bin/"
        append_gitignore "*.exe"
        append_gitignore "coverage.out"
        ;;
      frontend)
        PLUGINS="${PLUGINS},frontend-ts"
        STACK_LABELS+=("TypeScript / Frontend")
        LINT_COMMANDS+=("\`npm run lint\`")
        TEST_COMMANDS+=("\`npm test\`")
        append_gitignore "node_modules/"
        append_gitignore "dist/"
        ;;
      ml)
        PLUGINS="${PLUGINS},ml-engineering"
        STACK_LABELS+=("Python / ML Engineering")
        LINT_COMMANDS+=("\`ruff check .\`")
        TEST_COMMANDS+=("\`pytest\`")
        append_gitignore ".venv/"
        append_gitignore "__pycache__/"
        ;;
      "") ;;
      *) echo "Warning: unknown stack '$s'" >&2 ;;
    esac
  done
fi

if [[ "$TIME_TRACKING" == "true" ]]; then
  PLUGINS="${PLUGINS},time-tracking"
fi

if [[ "$WITH_CONTEXT7" == "true" ]]; then
  PLUGINS="${PLUGINS},context7"
fi

STACK_LABEL_STR="Не указан"
if [[ ${#STACK_LABELS[@]} -gt 0 ]]; then
  printf -v STACK_LABEL_STR '%s, ' "${STACK_LABELS[@]}"
  STACK_LABEL_STR="${STACK_LABEL_STR%, }"
fi

LINT_COMMAND_STR="Не настроен"
if [[ ${#LINT_COMMANDS[@]} -gt 0 ]]; then
  printf -v LINT_COMMAND_STR '%s; ' "${LINT_COMMANDS[@]}"
  LINT_COMMAND_STR="${LINT_COMMAND_STR%; }"
fi

TEST_COMMAND_STR="Не настроен"
if [[ ${#TEST_COMMANDS[@]} -gt 0 ]]; then
  printf -v TEST_COMMAND_STR '%s; ' "${TEST_COMMANDS[@]}"
  TEST_COMMAND_STR="${TEST_COMMAND_STR%; }"
fi

DEV_ENV_STR="Ubuntu WSL"
INFRA_DESC_STR="Не настроена (заполните при добавлении БД и брокеров)"
if [[ -f "${TARGET_DIR}/docker-compose.yml" ]]; then
  DEV_ENV_STR="Ubuntu WSL, Docker Compose (\`./docker-compose.yml\`)"
  INFRA_DESC_STR="Локальный стек разворачивается через \`docker-compose.yml\` (\`make up\` / \`make down\`)."
fi

python3 - <<'EOF' \
  "$TARGET_DIR" \
  "$PROJECT_NAME" \
  "$STACK_LABEL_STR" \
  "$DEV_ENV_STR" \
  "$INFRA_DESC_STR" \
  "$LINT_COMMAND_STR" \
  "$TEST_COMMAND_STR" \
  "$MODULES" \
  "$CLIENTS" \
  "$LOCAL_MODE" \
  "$HUB_ROOT" \
  "$REPO_SLUG" \
  "$PLUGINS"
import json, os, sys

(
    target_dir,
    project_name,
    stack_label,
    dev_env,
    infra_desc,
    lint_cmd,
    test_cmd,
    modules_csv,
    clients_csv,
    local_mode,
    hub_root,
    repo_slug,
    plugins_csv,
) = sys.argv[1:]

modules = ["shared"]
for raw in modules_csv.split(","):
    m = raw.strip()
    if m and m not in modules:
        modules.append(m)

modules_list_md = "\n".join(
    "* `shared` — базовые абстракции и общие компоненты" if m == "shared" else f"* `{m}` — назначение модуля"
    for m in modules
)
workspace_modules_md = "\n".join(f"* `{m}`" for m in modules)

clients = [c.strip() for c in clients_csv.split(",") if c.strip()]
workspace_clients_md = "\n".join(f"* `{c}`" for c in clients) if clients else "* Не определены"

replacements = {
    "<PROJECT_NAME>": project_name,
    "<STACK_LABEL>": stack_label,
    "<DEV_ENV>": dev_env,
    "<INFRA_DESCRIPTION>": infra_desc,
    "<LINT_COMMAND>": lint_cmd,
    "<TEST_COMMAND>": test_cmd,
    "<MODULES_LIST>": modules_list_md,
    "<WORKSPACE_MODULES>": workspace_modules_md,
    "<WORKSPACE_CLIENTS>": workspace_clients_md,
}

for rel in ["AGENTS.md", "docs/index.md", ".claude/rules/workspace-paths.md"]:
    file_path = os.path.join(target_dir, rel)
    with open(file_path, "r", encoding="utf-8") as f:
        content = f.read()
    for key, val in replacements.items():
        content = content.replace(key, val)
    with open(file_path, "w", encoding="utf-8") as f:
        f.write(content)

settings_path = os.path.join(target_dir, ".claude/settings.json")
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

for entry in "${WORKSPACE_DIR}/" ".claude/settings.local.json" ".env" ".env.*" "!.env.example"; do
  append_gitignore "$entry"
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

# Update plugins
if command -v claude >/dev/null 2>&1; then
  (
    cd "$TARGET_DIR"
    claude plugin marketplace remove ai-hub >/dev/null 2>&1 || true

    TMP_HUB_DIR=""
    if [[ "$LOCAL_MODE" == "true" ]]; then
      claude plugin marketplace add "$HUB_ROOT"
    elif [[ "$REPO_REF" != "main" ]]; then
      TMP_HUB_DIR="$(mktemp -d)"
      git clone --depth 1 --branch "$REPO_REF" "https://github.com/${REPO_SLUG}.git" "$TMP_HUB_DIR"
      claude plugin marketplace add "$TMP_HUB_DIR"
    else
      claude plugin marketplace add "$REPO_SLUG"
    fi

    IFS=',' read -ra PLUGIN_ARR <<< "$PLUGINS"
    for p in "${PLUGIN_ARR[@]}"; do
      p="$(echo "$p" | xargs)"
      if [[ -n "$p" ]]; then
        claude plugin install "${p}@ai-hub" --scope project
      fi
    done

    if [[ -n "$TMP_HUB_DIR" ]]; then
      claude plugin marketplace remove ai-hub >/dev/null 2>&1 || true
      claude plugin marketplace add "$REPO_SLUG" >/dev/null 2>&1 || true
      rm -rf "$TMP_HUB_DIR"
    fi

    if [[ "$WITH_CONTEXT7" == "true" && -n "${CONTEXT7_API_KEY:-}" ]]; then
      claude mcp add --transport http --scope project context7 https://mcp.context7.com/mcp \
        --header "CONTEXT7_API_KEY: \${CONTEXT7_API_KEY}" >/dev/null 2>&1 || true
    fi
  )
fi

# Restore extraKnownMarketplaces after claude plugin install (which resets it)
python3 - <<'EOF' "$TARGET_DIR" "$LOCAL_MODE" "$HUB_ROOT" "$REPO_SLUG" "$REPO_REF"
import json, os, sys

target_dir, local_mode, hub_root, repo_slug, repo_ref = sys.argv[1:]
settings_path = os.path.join(target_dir, ".claude/settings.json")

with open(settings_path, "r", encoding="utf-8") as f:
    data = json.load(f)

if local_mode == "true":
    source = {"source": "directory", "path": hub_root}
else:
    source = {"source": "github", "repo": repo_slug}
    if repo_ref != "main":
        source["ref"] = repo_ref

new_data = {"extraKnownMarketplaces": {"ai-hub": {"source": source}}}
for k, v in data.items():
    if k != "extraKnownMarketplaces":
        new_data[k] = v

with open(settings_path, "w", encoding="utf-8") as f:
    json.dump(new_data, f, indent=2, ensure_ascii=False)
    f.write("\n")
EOF

echo "Initialized ai-hub project in ${TARGET_DIR} (plugins: ${PLUGINS}, local_source: ${LOCAL_MODE})"
