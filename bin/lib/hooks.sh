#!/usr/bin/env bash
set -euo pipefail

install_pre_commit_hook() {
  local target_dir="$1"
  if [[ ! -d "${target_dir}/.git" ]]; then
    return 0
  fi

  local hook_file="${target_dir}/.git/hooks/pre-commit"
  cat <<'HOOK' > "$hook_file"
#!/usr/bin/env bash
if git diff --cached --name-only | grep -q ' '; then
  echo "Error: staged file paths contain spaces." >&2
  exit 1
fi
HOOK
  chmod +x "$hook_file"
}
