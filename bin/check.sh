#!/usr/bin/env bash
set -euo pipefail

require_cli=0

for arg in "$@"; do
  case "$arg" in
    --require-cli)
      require_cli=1
      ;;
    *)
      echo "неизвестный аргумент: $arg" >&2
      exit 2
      ;;
  esac
done

if command -v claude >/dev/null 2>&1; then
  ./bin/sync-plugins.sh
else
  echo "интеграционная CLI-валидация пропущена: claude не найден"
  echo "  не проверены: маркетплейс, плагины и их манифесты"
  if [ "$require_cli" -ne 0 ]; then
    echo "  флаг --require-cli: установите claude в PATH и повторите запуск" >&2
    exit 1
  fi
fi

./bin/generate-shared-rules.sh --check

(
  cd orchestrator
  go test -count=1 ./...
  unformatted=$(gofmt -l .)
  if [ -n "$unformatted" ]; then
    echo "gofmt обнаружил неотформатированные файлы:" >&2
    echo "$unformatted" >&2
    exit 1
  fi
)
