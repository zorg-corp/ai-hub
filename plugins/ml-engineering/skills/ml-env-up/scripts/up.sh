#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="${1:-$(pwd)}"
cd "$PROJECT_DIR"

get_ps_bin() {
  command -v powershell.exe 2>/dev/null || echo "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
}

ensure_docker_running() {
  if docker info >/dev/null 2>&1; then
    return 0
  fi

  if ! grep -qiE "microsoft|wsl" /proc/version 2>/dev/null; then
    echo "Error: Docker daemon is not running." >&2
    exit 1
  fi

  PS_BIN=$(get_ps_bin)
  if [ ! -x "$PS_BIN" ]; then
    echo "Error: powershell.exe not found. Start Docker Desktop manually." >&2
    exit 1
  fi

  echo "Starting Docker Desktop on Windows..."
  "$PS_BIN" -NoProfile -Command '
    $paths = @(
      "$env:ProgramFiles\Docker\Docker\Docker Desktop.exe",
      "$env:LocalAppData\Docker\Docker Desktop.exe"
    )
    $exe = $paths | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $exe) { exit 1 }
    Start-Process -FilePath $exe
  ' || {
    echo "Error: Failed to start Docker Desktop." >&2
    exit 1
  }

  for _ in {1..45}; do
    if docker info >/dev/null 2>&1; then
      echo "Docker Desktop is ready."
      return 0
    fi
    sleep 2
  done

  echo "Error: Timed out waiting for Docker Desktop." >&2
  exit 1
}

ensure_docker_running

if [ ! -f .env ] && [ -f .env.example ]; then
  cp .env.example .env
fi

docker compose up -d --build

echo "Waiting for healthy services..."
for service in postgres clickhouse elasticsearch redis minio mlflow; do
  if docker compose ps --services | grep -q "^${service}$"; then
    timeout 90 bash -c "until [ \"\$(docker inspect -f '{{.State.Health.Status}}' \$(docker compose ps -q $service) 2>/dev/null)\" == \"healthy\" ]; do sleep 2; done"
    echo "Service $service is healthy"
  fi
done

if [ -f scripts/init_schemas.sh ]; then
  bash scripts/init_schemas.sh
fi
