#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd -- "${script_dir}/.." && pwd)
module_dir="${repo_root}/orchestrator"
output=""

usage() {
  printf '%s\n' "usage: bin/build-runner.sh [--output <path>]"
  printf '%s\n' "  --output <path>   destination binary, default ~/.local/bin/ai-runner"
}

fail_usage() {
  printf 'build-runner: %s\n' "$1" >&2
  usage >&2
  exit 2
}

directory_in_path() {
  local target entry resolved
  target=$(cd -- "$1" && pwd -P) || return 1
  while IFS= read -r entry; do
    [ -n "$entry" ] || continue
    [ -d "$entry" ] || continue
    if resolved=$(cd -- "$entry" && pwd -P 2>/dev/null) && [ "$resolved" = "$target" ]; then
      return 0
    fi
  done < <(printf '%s\n' "${PATH:-}" | tr ':' '\n')
  return 1
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --output)
      if [ "$#" -lt 2 ] || [ -z "$2" ]; then
        fail_usage "--output requires a value"
      fi
      output=$2
      shift 2
      ;;
    --output=*)
      output=${1#*=}
      if [ -z "$output" ]; then
        fail_usage "--output requires a value"
      fi
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      fail_usage "unknown argument: $1"
      ;;
  esac
done

if [ -z "$output" ]; then
  if [ -z "${HOME:-}" ]; then
    fail_usage "HOME is not set; pass --output"
  fi
  output="${HOME}/.local/bin/ai-runner"
fi

if ! command -v go >/dev/null 2>&1; then
  printf '%s\n' "build-runner: go toolchain not found in PATH" >&2
  exit 1
fi

version="0.1.0"
if command -v git >/dev/null 2>&1; then
  if candidate=$(git -C "$repo_root" describe --tags --always --dirty 2>/dev/null); then
    if [ -n "$candidate" ]; then
      version=$candidate
    fi
  fi
fi

output_dir=$(dirname -- "$output")
mkdir -p -- "$output_dir"
output_dir=$(cd -- "$output_dir" && pwd)
output="${output_dir}/$(basename -- "$output")"

(
  cd -- "$module_dir"
  CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${version}" -o "$output" ./cmd/ai-runner </dev/null
)

chmod 0755 -- "$output"
printf '%s\n' "$output"

if ! directory_in_path "$output_dir"; then
  printf 'Подсказка: добавьте %s в PATH для вызова ai-runner без полного пути\n' "$output_dir" >&2
fi
