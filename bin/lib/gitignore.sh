#!/usr/bin/env bash
set -euo pipefail

append_gitignore() {
  local gitignore_file="$1"
  local entry="$2"
  touch "$gitignore_file"
  if ! grep -qxF "$entry" "$gitignore_file"; then
    printf '%s\n' "$entry" >> "$gitignore_file"
  fi
}

add_worktrees_ignore() {
  local target_dir="$1"
  append_gitignore "${target_dir}/.gitignore" ".worktrees/"
}
