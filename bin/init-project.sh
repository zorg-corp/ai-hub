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
WORKTREES="false"
WITH_ANALYST="false"
WITH_MEMORY="false"
WITH_SEQUENTIAL_THINKING="false"
WITH_FETCH="false"
WITH_DEVOPS="false"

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
    --analyst)
      WITH_ANALYST="true"
      shift
      ;;
    --memory)
      WITH_MEMORY="true"
      shift
      ;;
    --sequential-thinking)
      WITH_SEQUENTIAL_THINKING="true"
      shift
      ;;
    --fetch)
      WITH_FETCH="true"
      shift
      ;;
    --devops)
      WITH_DEVOPS="true"
      shift
      ;;
    --local)
      LOCAL_MODE="true"
      shift
      ;;
    --worktrees)
      WORKTREES="true"
      shift
      ;;
    -h|--help)
      echo "Usage: init-project.sh [target_dir] [--stack=go,frontend] [--stack=ai-platform] [--modules=mod1,mod2] [--client=app] [--devops] [--time-tracking] [--context7] [--analyst] [--memory] [--sequential-thinking] [--fetch] [--local] [--worktrees] [--ref=branch]"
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

TMP_PATHS=()
cleanup() {
  local path
  if [[ ${#TMP_PATHS[@]} -gt 0 ]]; then
    for path in "${TMP_PATHS[@]}"; do
      if [[ -n "$path" ]]; then
        rm -rf -- "$path"
      fi
    done
  fi
}
trap cleanup EXIT

SCRIPT_PATH="${BASH_SOURCE[0]:-}"
SCRIPT_DIR=""
if [[ -n "$SCRIPT_PATH" && -f "$SCRIPT_PATH" ]]; then
  SCRIPT_DIR="$(cd "$(dirname "$SCRIPT_PATH")" && pwd)"
fi

HUB_ROOT=""
if [[ -n "$SCRIPT_DIR" && -d "${SCRIPT_DIR}/../project-skeleton" ]]; then
  HUB_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
fi

if [[ "$LOCAL_MODE" == "true" && -z "$HUB_ROOT" ]]; then
  echo "Error: --local requires running init-project.sh from a local ai-hub clone." >&2
  exit 1
fi

LIB_DIR=""
if [[ -n "$SCRIPT_DIR" && -d "${SCRIPT_DIR}/lib" ]]; then
  LIB_DIR="${SCRIPT_DIR}/lib"
else
  LIB_DIR="$(mktemp -d "${TMPDIR:-/tmp}/ai-hub-lib.XXXXXX")"
  TMP_PATHS+=("$LIB_DIR")
  for lib in common gitignore hooks; do
    curl -fsSL "${RAW_BASE_URL}/bin/lib/${lib}.sh" -o "${LIB_DIR}/${lib}.sh"
  done
fi

source "${LIB_DIR}/common.sh"
source "${LIB_DIR}/gitignore.sh"
source "${LIB_DIR}/hooks.sh"

if [[ -z "$TARGET_DIR" ]]; then
  TARGET_DIR="."
fi

if [[ -e "$TARGET_DIR" && ! -d "$TARGET_DIR" ]]; then
  echo "Error: target path '${TARGET_DIR}' exists and is not a directory." >&2
  exit 1
fi

if [[ -d "$TARGET_DIR" ]]; then
  for marker in ".claude" ".cursor" "CLAUDE.md" "AGENTS.md"; do
    if [[ -e "${TARGET_DIR}/${marker}" ]]; then
      echo "Error: target directory '${TARGET_DIR}' already contains '${marker}' (existing Claude Code / Cursor configuration)." >&2
      exit 1
    fi
  done
fi

mkdir -p "$TARGET_DIR"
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

SETTINGS_TEMPLATE="$(mktemp "${TMPDIR:-/tmp}/ai-hub-settings.XXXXXX")"
cp "${TARGET_DIR}/.claude/settings.json" "$SETTINGS_TEMPLATE"
TMP_PATHS+=("$SETTINGS_TEMPLATE")

PLUGINS="core-workflow"
STACK_LABELS=()
LINT_COMMANDS=()
TEST_COMMANDS=()

if [[ -n "$STACKS" ]]; then
  IFS=',' read -ra STACK_ARR <<< "$STACKS"
  for s in "${STACK_ARR[@]}"; do
    case "$(trim "$s")" in
      symfony)
        PLUGINS="${PLUGINS},symfony-ddd"
        STACK_LABELS+=("PHP / Symfony")
        LINT_COMMANDS+=("\`vendor/bin/phpstan analyse\`")
        TEST_COMMANDS+=("\`php bin/phpunit\`")
        append_gitignore "${TARGET_DIR}/.gitignore" "vendor/"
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
        append_gitignore "${TARGET_DIR}/.gitignore" "bin/"
        append_gitignore "${TARGET_DIR}/.gitignore" "*.exe"
        append_gitignore "${TARGET_DIR}/.gitignore" "coverage.out"
        ;;
      frontend)
        PLUGINS="${PLUGINS},frontend-ts"
        STACK_LABELS+=("TypeScript / Frontend")
        LINT_COMMANDS+=("\`npm run lint\`")
        TEST_COMMANDS+=("\`npm test\`")
        append_gitignore "${TARGET_DIR}/.gitignore" "node_modules/"
        append_gitignore "${TARGET_DIR}/.gitignore" "dist/"
        ;;
      ml)
        PLUGINS="${PLUGINS},ml-engineering"
        STACK_LABELS+=("Python / ML Engineering")
        LINT_COMMANDS+=("\`ruff check .\`")
        TEST_COMMANDS+=("\`pytest\`")
        append_gitignore "${TARGET_DIR}/.gitignore" ".venv/"
        append_gitignore "${TARGET_DIR}/.gitignore" "__pycache__/"
        ;;
      ai-platform)
        PLUGINS="${PLUGINS},ai-platform-stack"
        WITH_DEVOPS="true"
        STACK_LABELS+=("Python / AI Platform")
        LINT_COMMANDS+=("\`ruff check .\`")
        TEST_COMMANDS+=("\`pytest\`")
        append_gitignore "${TARGET_DIR}/.gitignore" ".venv/"
        append_gitignore "${TARGET_DIR}/.gitignore" "__pycache__/"
        ;;
      "") ;;
      *) echo "Warning: unknown stack '$s'" >&2 ;;
    esac
  done
fi

if [[ "$WITH_DEVOPS" == "true" ]]; then
  PLUGINS="${PLUGINS},devops"
fi

if [[ "$TIME_TRACKING" == "true" ]]; then
  PLUGINS="${PLUGINS},time-tracking"
fi

if [[ "$WITH_CONTEXT7" == "true" ]]; then
  PLUGINS="${PLUGINS},context7"
fi

if [[ "$WITH_ANALYST" == "true" ]]; then
  PLUGINS="${PLUGINS},analyst"
fi

if [[ "$WITH_MEMORY" == "true" ]]; then
  PLUGINS="${PLUGINS},memory"
fi

if [[ "$WITH_SEQUENTIAL_THINKING" == "true" ]]; then
  PLUGINS="${PLUGINS},sequential-thinking"
fi

if [[ "$WITH_FETCH" == "true" ]]; then
  PLUGINS="${PLUGINS},fetch"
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

MODULE_LIST=("shared")
if [[ -n "$MODULES" ]]; then
  IFS=',' read -ra MODULE_INPUT <<< "$MODULES"
  for raw in "${MODULE_INPUT[@]}"; do
    module="$(trim "$raw")"
    [[ -z "$module" ]] && continue
    duplicate="false"
    for existing in "${MODULE_LIST[@]}"; do
      if [[ "$existing" == "$module" ]]; then
        duplicate="true"
        break
      fi
    done
    if [[ "$duplicate" == "false" ]]; then
      MODULE_LIST+=("$module")
    fi
  done
fi

MODULES_LIST_MD=""
WORKSPACE_MODULES_MD=""
for module in "${MODULE_LIST[@]}"; do
  if [[ "$module" == "shared" ]]; then
    modules_line='* `shared` — базовые абстракции и общие компоненты'
  else
    modules_line="* \`${module}\` — назначение модуля"
  fi
  if [[ -n "$MODULES_LIST_MD" ]]; then
    MODULES_LIST_MD+=$'\n'
    WORKSPACE_MODULES_MD+=$'\n'
  fi
  MODULES_LIST_MD+="$modules_line"
  WORKSPACE_MODULES_MD+="* \`${module}\`"
done

WORKSPACE_CLIENTS_MD="* Не определены"
if [[ -n "$CLIENTS" ]]; then
  CLIENT_LINES=()
  IFS=',' read -ra CLIENT_INPUT <<< "$CLIENTS"
  for raw in "${CLIENT_INPUT[@]}"; do
    client="$(trim "$raw")"
    [[ -z "$client" ]] && continue
    CLIENT_LINES+=("* \`${client}\`")
  done
  if [[ ${#CLIENT_LINES[@]} -gt 0 ]]; then
    printf -v WORKSPACE_CLIENTS_MD '%s\n' "${CLIENT_LINES[@]}"
    WORKSPACE_CLIENTS_MD="${WORKSPACE_CLIENTS_MD%$'\n'}"
  fi
fi

replace_placeholders() {
  local file="$1"
  local tmp
  tmp="$(mktemp "${TMPDIR:-/tmp}/ai-hub-replace.XXXXXX")"

  REPL_PROJECT_NAME="$PROJECT_NAME" \
  REPL_STACK_LABEL="$STACK_LABEL_STR" \
  REPL_DEV_ENV="$DEV_ENV_STR" \
  REPL_INFRA_DESC="$INFRA_DESC_STR" \
  REPL_LINT_COMMAND="$LINT_COMMAND_STR" \
  REPL_TEST_COMMAND="$TEST_COMMAND_STR" \
  REPL_MODULES_LIST="$MODULES_LIST_MD" \
  REPL_WORKSPACE_MODULES="$WORKSPACE_MODULES_MD" \
  REPL_WORKSPACE_CLIENTS="$WORKSPACE_CLIENTS_MD" \
  awk '
    function replace_all(line, key, value,    result, pos) {
      result = ""
      while ((pos = index(line, key)) > 0) {
        result = result substr(line, 1, pos - 1) value
        line = substr(line, pos + length(key))
      }
      return result line
    }
    {
      line = $0
      line = replace_all(line, "<PROJECT_NAME>", ENVIRON["REPL_PROJECT_NAME"])
      line = replace_all(line, "<STACK_LABEL>", ENVIRON["REPL_STACK_LABEL"])
      line = replace_all(line, "<DEV_ENV>", ENVIRON["REPL_DEV_ENV"])
      line = replace_all(line, "<INFRA_DESCRIPTION>", ENVIRON["REPL_INFRA_DESC"])
      line = replace_all(line, "<LINT_COMMAND>", ENVIRON["REPL_LINT_COMMAND"])
      line = replace_all(line, "<TEST_COMMAND>", ENVIRON["REPL_TEST_COMMAND"])
      line = replace_all(line, "<MODULES_LIST>", ENVIRON["REPL_MODULES_LIST"])
      line = replace_all(line, "<WORKSPACE_MODULES>", ENVIRON["REPL_WORKSPACE_MODULES"])
      line = replace_all(line, "<WORKSPACE_CLIENTS>", ENVIRON["REPL_WORKSPACE_CLIENTS"])
      print line
    }
  ' "$file" > "$tmp"

  cat "$tmp" > "$file"
  rm -f "$tmp"
}

build_marketplace_source_block() {
  printf '      "source": {\n'
  if [[ "$LOCAL_MODE" == "true" ]]; then
    printf '        "source": "directory",\n'
    printf '        "path": "%s"\n' "$(json_escape "$HUB_ROOT")"
  else
    printf '        "source": "github",\n'
    printf '        "repo": "%s"' "$(json_escape "$REPO_SLUG")"
    if [[ "$REPO_REF" != "main" ]]; then
      printf ',\n        "ref": "%s"' "$(json_escape "$REPO_REF")"
    fi
    printf '\n'
  fi
  printf '      }'
}

build_enabled_plugins_block() {
  local plugins_csv="$1"
  local p first="true"

  if [[ -n "$plugins_csv" ]]; then
    IFS=',' read -ra PLUGIN_ARR <<< "$plugins_csv"
    for p in "${PLUGIN_ARR[@]}"; do
      p="$(trim "$p")"
      [[ -z "$p" ]] && continue
      if [[ "$first" == "true" ]]; then
        first="false"
      else
        printf ',\n'
      fi
      printf '    "%s@ai-hub": true' "$(json_escape "$p")"
    done
  fi
}

render_settings() {
  local source_block plugins_block

  if ! grep -qF '__MARKETPLACE_SOURCE__' "$SETTINGS_TEMPLATE"; then
    echo "Error: settings template is missing the __MARKETPLACE_SOURCE__ placeholder (project-skeleton/.claude/settings.json)." >&2
    return 1
  fi
  if ! grep -qF '__ENABLED_PLUGINS__' "$SETTINGS_TEMPLATE"; then
    echo "Error: settings template is missing the __ENABLED_PLUGINS__ placeholder (project-skeleton/.claude/settings.json)." >&2
    return 1
  fi

  source_block="$(build_marketplace_source_block)"
  plugins_block="$(build_enabled_plugins_block "$PLUGINS")"

  SETTINGS_SOURCE_BLOCK="$source_block" \
  SETTINGS_PLUGINS_BLOCK="$plugins_block" \
  awk '
    function emit(text,    lines, count, i) {
      count = split(text, lines, "\n")
      for (i = 1; i <= count; i++) {
        print lines[i]
      }
    }
    index($0, "__MARKETPLACE_SOURCE__") {
      emit(ENVIRON["SETTINGS_SOURCE_BLOCK"])
      next
    }
    index($0, "__ENABLED_PLUGINS__") {
      emit(ENVIRON["SETTINGS_PLUGINS_BLOCK"])
      next
    }
    { print }
  ' "$SETTINGS_TEMPLATE" > "${TARGET_DIR}/.claude/settings.json"
}

for rel in "AGENTS.md" "docs/index.md" ".claude/rules/workspace-paths.md"; do
  replace_placeholders "${TARGET_DIR}/${rel}"
done

render_settings

if [[ "$WITH_MEMORY" == "true" ]]; then
  normalize_workspace_ignore "${TARGET_DIR}/.gitignore"
  mkdir -p "${TARGET_DIR}/${WORKSPACE_DIR}/memory"
  if [[ ! -e "${TARGET_DIR}/${WORKSPACE_DIR}/memory/knowledge-graph.jsonl" ]]; then
    : > "${TARGET_DIR}/${WORKSPACE_DIR}/memory/knowledge-graph.jsonl"
  fi
else
  append_gitignore "${TARGET_DIR}/.gitignore" "/${WORKSPACE_DIR}/"
fi

for entry in ".claude/settings.local.json" ".env" ".env.*" "!.env.example"; do
  append_gitignore "${TARGET_DIR}/.gitignore" "$entry"
done

if [[ "$WORKTREES" == "true" ]]; then
  append_gitignore "${TARGET_DIR}/.gitignore" ".worktrees/"
fi

install_pre_commit_hook "$TARGET_DIR"

if command -v claude >/dev/null 2>&1; then
  (
    cd "$TARGET_DIR"

    TMP_HUB_DIR=""
    trap 'if [[ -n "${TMP_HUB_DIR:-}" ]]; then rm -rf -- "$TMP_HUB_DIR"; fi' EXIT

    claude plugin marketplace remove ai-hub >/dev/null 2>&1 || true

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
      p="$(trim "$p")"
      if [[ -n "$p" ]]; then
        claude plugin install "${p}@ai-hub" --scope project
      fi
    done

    if [[ -n "$TMP_HUB_DIR" ]]; then
      claude plugin marketplace remove ai-hub >/dev/null 2>&1 || true
      claude plugin marketplace add "$REPO_SLUG" >/dev/null 2>&1 || true
      rm -rf "$TMP_HUB_DIR"
      TMP_HUB_DIR=""
    fi

    if [[ "$WITH_CONTEXT7" == "true" && -n "${CONTEXT7_API_KEY:-}" ]]; then
      claude mcp add --transport http --scope project context7 https://mcp.context7.com/mcp \
        --header "CONTEXT7_API_KEY: \${CONTEXT7_API_KEY}" >/dev/null 2>&1 || true
    fi
  )
fi

render_settings

echo "Initialized ai-hub project in ${TARGET_DIR} (plugins: ${PLUGINS}, local_source: ${LOCAL_MODE}, worktrees: ${WORKTREES})"

if [[ "$WORKTREES" == "true" ]]; then
  if ! command -v ai-runner >/dev/null 2>&1 && [[ ! -x "${HOME}/.local/bin/ai-runner" ]]; then
    echo "Подсказка: флаг --worktrees рассчитан на детерминированный оркестратор ai-runner, но бинарник не найден в PATH и по пути ~/.local/bin/ai-runner."
    echo "Соберите его: ./bin/build-runner.sh (см. orchestrator/README.md)."
  fi
fi
