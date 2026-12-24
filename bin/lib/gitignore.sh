#!/usr/bin/env bash
set -euo pipefail

WORKSPACE_IGNORE_BLOCK="/.ai-workspace/*
!/.ai-workspace/memory/
/.ai-workspace/memory/*
!/.ai-workspace/memory/knowledge-graph.jsonl"

append_gitignore() {
  local gitignore_file="$1"
  local entry="$2"
  touch "$gitignore_file"
  if ! grep -qxF "$entry" "$gitignore_file"; then
    printf '%s\n' "$entry" >> "$gitignore_file"
  fi
}

normalize_workspace_ignore() {
  local gitignore_file="$1"
  local tmp
  touch "$gitignore_file"
  tmp="$(mktemp "${TMPDIR:-/tmp}/ai-hub-gitignore.XXXXXX")"
  WORKSPACE_IGNORE_BLOCK="$WORKSPACE_IGNORE_BLOCK" awk '
    function trim(value) {
      sub(/^[ \t\r]+/, "", value)
      sub(/[ \t\r]+$/, "", value)
      return value
    }
    BEGIN {
      count = split(ENVIRON["WORKSPACE_IGNORE_BLOCK"], block, "\n")
      inserted = 0
    }
    {
      line = trim($0)
      if (line == "/.ai-workspace/" || line == ".ai-workspace/" || line == "/.ai-workspace/*" || line == "!/.ai-workspace/memory/" || line == "/.ai-workspace/memory/*" || line == "!/.ai-workspace/memory/knowledge-graph.jsonl") {
        if (!inserted) {
          for (i = 1; i <= count; i++) print block[i]
          inserted = 1
        }
        next
      }
      print
    }
    END {
      if (!inserted) {
        for (i = 1; i <= count; i++) print block[i]
      }
    }
  ' "$gitignore_file" > "$tmp"
  cat "$tmp" > "$gitignore_file"
  rm -f "$tmp"
}

add_worktrees_ignore() {
  local target_dir="$1"
  append_gitignore "${target_dir}/.gitignore" ".worktrees/"
}
