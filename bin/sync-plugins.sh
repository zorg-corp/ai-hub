#!/usr/bin/env bash
set -euo pipefail

if [ -t 1 ]; then
  GREEN='\033[0;32m'
  RED='\033[0;31m'
  NC='\033[0m'
else
  GREEN=''
  RED=''
  NC=''
fi

if ! command -v claude >/dev/null 2>&1; then
  echo "CLI-валидация пропущена: claude не найден"
  exit 0
fi

has_errors=0

echo "Проверка маркетплейса:"
if output=$(claude plugin validate . 2>&1); then
  echo -e "  ${GREEN}[OK]${NC} marketplace"
else
  echo -e "  ${RED}[ERROR]${NC} marketplace"
  echo "$output" | sed 's/^/    /'
  has_errors=1
fi

echo "Проверка плагинов:"
for plugin_dir in plugins/*/; do
  plugin_name=$(basename "$plugin_dir")

  if output=$(claude plugin validate "$plugin_dir" 2>&1); then
    echo -e "  ${GREEN}[OK]${NC} $plugin_name"
  else
    echo -e "  ${RED}[ERROR]${NC} $plugin_name"
    echo "$output" | sed 's/^/    /'
    has_errors=1
  fi
done

if [ "$has_errors" -ne 0 ]; then
  exit 1
fi
