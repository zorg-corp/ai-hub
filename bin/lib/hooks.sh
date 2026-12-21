#!/usr/bin/env bash
set -euo pipefail

install_pre_commit_hook() {
  local target_dir="$1"
  if [[ ! -e "${target_dir}/.git" ]]; then
    return 0
  fi

  local hooks_dir
  hooks_dir="$(git -C "$target_dir" rev-parse --git-path hooks)"
  if [[ "$hooks_dir" != /* ]]; then
    hooks_dir="${target_dir}/${hooks_dir}"
  fi
  mkdir -p "$hooks_dir"

  local hook_file="${hooks_dir}/pre-commit"
  cat <<'HOOK' > "$hook_file"
#!/usr/bin/env bash
if git diff --cached --name-only | grep -q ' '; then
  echo "Error: staged file paths contain spaces." >&2
  exit 1
fi
HOOK
  chmod +x "$hook_file"
}
