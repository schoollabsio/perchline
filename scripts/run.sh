#!/usr/bin/env bash
# Test runner for Perchline.
#
# Sources .env (provider keys) into the shell, then starts `perchline serve`.
#
# Usage:
#   ./scripts/run.sh                  # in-process mode, perchline.yaml, :8080
#   MODE=container ./scripts/run.sh   # container mode (needs a built image)
#
# Overridable env:
#   MODE        in-process (default) | container
#   IMAGE       base container image, container mode (default perchline-base:latest)
#   BUILD_IMAGE=1  (container mode) build the image before running
#   CONFIG      perchline config path (default perchline.yaml)
#   PORT        listen port (default 8080)
#   DATA_DIR    perchline data dir (default ~/.perchline)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# 1) Load provider keys from .env (if present) into this shell's environment.
if [ -f "$ROOT/.env" ]; then
  # shellcheck disable=SC1091
  set -a && . "$ROOT/.env" && set +a
  echo "perchline-run: loaded $ROOT/.env"
else
  echo "perchline-run: no .env at $ROOT/.env (provider keys must already be in the environment)" >&2
fi

MODE="${MODE:-in-process}"
CONFIG="${CONFIG:-perchline.yaml}"
PORT="${PORT:-8080}"
IMAGE="${IMAGE:-perchline-base:latest}"

args=(serve --config "$CONFIG" --port "$PORT" --execution "$MODE")

if [ "$MODE" = "container" ]; then
  args+=(--image "$IMAGE")
  if [ "${BUILD_IMAGE:-0}" = "1" ]; then
    echo "perchline-run: building container image $IMAGE ..."
    docker build -t "$IMAGE" .
  fi
fi

echo "perchline-run: starting ($MODE)"
exec go run ./cmd/perchline "${args[@]}"
