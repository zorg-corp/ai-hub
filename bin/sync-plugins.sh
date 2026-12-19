#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SHARED_RULE="$ROOT_DIR/shared-rules/agent-standards.md"
SHARED_ICON="$ROOT_DIR/shared-rules/icon.png"

if [ ! -f "$SHARED_RULE" ]; then
  echo "Error: $SHARED_RULE not found" >&2
  exit 1
fi

for plugin_dir in "$ROOT_DIR"/plugins/*; do
  if [ -d "$plugin_dir" ]; then
    mkdir -p "$plugin_dir/rules"
    cp "$SHARED_RULE" "$plugin_dir/rules/shared-standards.md"

    if [ -f "$SHARED_ICON" ] && [ -d "$plugin_dir/.claude-plugin" ]; then
      cp "$SHARED_ICON" "$plugin_dir/.claude-plugin/icon.png"
    fi

    python3 -c '
import pathlib, sys

plugin_path = pathlib.Path(sys.argv[1])
directive = "Перед началом работы обязательно прочитай и строго соблюдай общие стандарты из файла `${CLAUDE_PLUGIN_ROOT}/rules/shared-standards.md`."

targets = list(plugin_path.glob("agents/*.md")) + list(plugin_path.glob("skills/*/SKILL.md"))

for path in targets:
    text = path.read_text(encoding="utf-8")
    text = text.replace("../../rules/shared-standards.md", "${CLAUDE_PLUGIN_ROOT}/rules/shared-standards.md")
    text = text.replace("../rules/shared-standards.md", "${CLAUDE_PLUGIN_ROOT}/rules/shared-standards.md")
    if "${CLAUDE_PLUGIN_ROOT}/rules/shared-standards.md" not in text and text.startswith("---"):
        parts = text.split("---", 2)
        if len(parts) == 3:
            text = f"---{parts[1]}---\n\n{directive}\n\n{parts[2].lstrip()}"
    path.write_text(text, encoding="utf-8")
' "$plugin_dir"

    echo "Validating $(basename "$plugin_dir")..."
    claude plugin validate "$plugin_dir"
  fi
done
