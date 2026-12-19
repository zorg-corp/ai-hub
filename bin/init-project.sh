#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<EOF
Использование:
  $0 <путь-к-проекту> [имя-проекта] [опции]

Опции:
  --stack=<список>    Стековые плагины через запятую: symfony, go, frontend, ml
                      (например: --stack=symfony или --stack=ml)
  --time-tracking     Включить плагин учета времени (time-tracking@ai-hub)
  -h, --help          Показать эту справку

Примеры:
  $0 ../configurator --stack=symfony --time-tracking
  $0 ../auth-worker --stack=go
  $0 ../admin-spa --stack=frontend
EOF
}

if [[ $# -lt 1 ]]; then
  usage
  exit 1
fi

TARGET_ARG=""
PROJECT_NAME=""
STACKS=""
ENABLE_TIME_TRACKING="false"

for arg in "$@"; do
  case "$arg" in
    -h|--help)
      usage
      exit 0
      ;;
    --stack=*)
      STACKS="${arg#*=}"
      ;;
    --time-tracking)
      ENABLE_TIME_TRACKING="true"
      ;;
    -*)
      echo "Ошибка: неизвестный флаг '$arg'"
      usage
      exit 1
      ;;
    *)
      if [[ -z "$TARGET_ARG" ]]; then
        TARGET_ARG="$arg"
      elif [[ -z "$PROJECT_NAME" ]]; then
        PROJECT_NAME="$arg"
      else
        echo "Ошибка: лишний позиционный аргумент '$arg'"
        usage
        exit 1
      fi
      ;;
  esac
done

if [[ -z "$TARGET_ARG" ]]; then
  usage
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HUB_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
SKELETON_DIR="$HUB_DIR/project-skeleton"

if [[ ! -d "$TARGET_ARG" ]]; then
  echo "Ошибка: целевая директория не существует: $TARGET_ARG"
  exit 1
fi

TARGET_DIR="$(cd "$TARGET_ARG" && pwd)"
PROJECT_NAME="${PROJECT_NAME:-$(basename "$TARGET_DIR")}"

if [[ ! -d "$SKELETON_DIR" ]]; then
  echo "Ошибка: не найдена директория шаблона $SKELETON_DIR"
  exit 1
fi

echo "Инициализация проекта '$PROJECT_NAME' в $TARGET_DIR..."

mkdir -p "$TARGET_DIR/.claude/rules"
mkdir -p "$TARGET_DIR/docs/adr"
mkdir -p "$TARGET_DIR/docs/audits"

copy_with_replace() {
  local src="$1"
  local dst="$2"

  if [[ -e "$dst" ]]; then
    echo "  [SKIP] Файл уже существует: $dst"
    return
  fi

  python3 -c '
import sys
src, dst, proj, hub = sys.argv[1:5]
with open(src, "r", encoding="utf-8") as f:
    content = f.read()
content = content.replace("<PROJECT_NAME>", proj).replace("<HUB_PATH>", hub)
with open(dst, "w", encoding="utf-8") as f:
    f.write(content)
' "$src" "$dst" "$PROJECT_NAME" "$HUB_DIR"

  echo "  [OK]   Создан: $dst"
}

copy_with_replace "$SKELETON_DIR/AGENTS.md" "$TARGET_DIR/AGENTS.md"
copy_with_replace "$SKELETON_DIR/CLAUDE.md" "$TARGET_DIR/CLAUDE.md"
copy_with_replace "$SKELETON_DIR/.claude/rules/workspace-paths.md" "$TARGET_DIR/.claude/rules/workspace-paths.md"

SETTINGS_DST="$TARGET_DIR/.claude/settings.json"
if [[ -e "$SETTINGS_DST" ]]; then
  echo "  [SKIP] Файл уже существует: $SETTINGS_DST"
else
  python3 -c '
import sys, json

src, dst, hub, stacks_raw, time_tracking = sys.argv[1:6]
with open(src, "r", encoding="utf-8") as f:
    raw = f.read().replace("<HUB_PATH>", hub)

data = json.loads(raw)
enabled = data.setdefault("enabledPlugins", {})

stack_map = {
    "symfony": "symfony-ddd@ai-hub",
    "php": "symfony-ddd@ai-hub",
    "go": "go-stack@ai-hub",
    "golang": "go-stack@ai-hub",
    "frontend": "frontend-ts@ai-hub",
    "ts": "frontend-ts@ai-hub",
    "angular": "frontend-ts@ai-hub",
    "vue": "frontend-ts@ai-hub",
    "react": "frontend-ts@ai-hub",
    "ml": "ml-engineering@ai-hub",
    "ml-engineering": "ml-engineering@ai-hub",
    "python": "ml-engineering@ai-hub",
}

if stacks_raw:
    for item in stacks_raw.split(","):
        key = item.strip().lower()
        if not key:
            continue
        plugin_key = stack_map.get(key)
        if not plugin_key:
            print(f"  [WARN] Неизвестный стек \"{key}\" (допустимы: symfony, go, frontend, ml)")
            continue
        enabled[plugin_key] = True

if time_tracking == "true":
    enabled["time-tracking@ai-hub"] = True

with open(dst, "w", encoding="utf-8") as f:
    json.dump(data, f, ensure_ascii=False, indent=2)
    f.write("\n")
' "$SKELETON_DIR/.claude/settings.json" "$SETTINGS_DST" "$HUB_DIR" "$STACKS" "$ENABLE_TIME_TRACKING"
  echo "  [OK]   Создан: $SETTINGS_DST (stacks: ${STACKS:-none}, time-tracking: $ENABLE_TIME_TRACKING)"
fi

GITIGNORE_FILE="$TARGET_DIR/.gitignore"
touch "$GITIGNORE_FILE"
if ! grep -Fq ".claude/workspace/" "$GITIGNORE_FILE"; then
  echo "" >> "$GITIGNORE_FILE"
  cat "$SKELETON_DIR/.gitignore.append" >> "$GITIGNORE_FILE"
  echo "  [OK]   Обновлен: $GITIGNORE_FILE"
else
  echo "  [SKIP] Записи уже есть в: $GITIGNORE_FILE"
fi

if [[ -d "$TARGET_DIR/.git" ]]; then
  PRE_COMMIT="$TARGET_DIR/.git/hooks/pre-commit"
  if [[ ! -e "$PRE_COMMIT" ]]; then
    cat <<'HOOK' > "$PRE_COMMIT"
#!/usr/bin/env bash
set -euo pipefail

FILES_WITH_SPACES=$(git diff --cached --name-only --diff-filter=ACMR | grep ' ' || true)
if [[ -n "$FILES_WITH_SPACES" ]]; then
  echo "Ошибка: обнаружены пробелы в именах файлов, подготовленных к коммиту:" >&2
  echo "$FILES_WITH_SPACES" | sed 's/^/  - /' >&2
  exit 1
fi
HOOK
    chmod +x "$PRE_COMMIT"
    echo "  [OK]   Установлен git pre-commit хук (защита от пробелов в именах файлов)"
  else
    echo "  [SKIP] Git pre-commit хук уже существует: $PRE_COMMIT"
  fi
fi

echo ""
echo "Готово! Следующие шаги в $TARGET_DIR:"
echo "  1. Заполните стек, команды и модули в AGENTS.md и .claude/rules/workspace-paths.md"
echo "  2. Запустите 'claude' в папке проекта и подтвердите доверие к папке (Trust folder)"
