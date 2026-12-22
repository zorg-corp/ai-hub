#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/lib/gitignore.sh"

TARGET_DIR="${1:-.}"

if [[ "$TARGET_DIR" == "-h" || "$TARGET_DIR" == "--help" ]]; then
  echo "Usage: init-worktree.sh [target_dir]"
  exit 0
fi

if [[ ! -d "$TARGET_DIR" ]]; then
  echo "Error: target directory '$TARGET_DIR' does not exist." >&2
  exit 1
fi

TARGET_DIR="$(cd "$TARGET_DIR" && pwd)"

if ! git -C "$TARGET_DIR" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "Error: target directory '${TARGET_DIR}' is not a git repository." >&2
  exit 1
fi

add_worktrees_ignore "$TARGET_DIR"

echo "Added .worktrees/ to ${TARGET_DIR}/.gitignore"
