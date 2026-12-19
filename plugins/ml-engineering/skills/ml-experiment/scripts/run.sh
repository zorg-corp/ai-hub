#!/usr/bin/env bash
set -euo pipefail

EXPERIMENT_NAME="${1:-baseline}"

docker compose exec -T ml-worker python -m src.pipelines.build_features
docker compose exec -T ml-worker python -m src.training.train_ranker --experiment-name "$EXPERIMENT_NAME"
