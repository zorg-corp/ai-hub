#!/usr/bin/env bash
set -euo pipefail

source_file="shared-rules/agent-standards.md"
check_only=0

for arg in "$@"; do
  case "$arg" in
    --check)
      check_only=1
      ;;
    *)
      echo "неизвестный аргумент: $arg" >&2
      exit 2
      ;;
  esac
done

if [ ! -f "$source_file" ]; then
  echo "источник не найден: $source_file" >&2
  exit 1
fi

target_count=0
for target in plugins/*/rules/shared-standards.md; do
  if [ -f "$target" ]; then
    target_count=$((target_count + 1))
  fi
done

if [ "$target_count" -eq 0 ]; then
  echo "приёмники не найдены: plugins/*/rules/shared-standards.md" >&2
  exit 1
fi

status=0

for target in plugins/*/rules/shared-standards.md; do
  if [ ! -f "$target" ]; then
    continue
  fi

  if [ "$check_only" -ne 0 ]; then
    if ! cmp -s "$source_file" "$target"; then
      echo "расхождение: $target" >&2
      status=1
    fi
  else
    cp "$source_file" "$target"
  fi
done

exit "$status"
