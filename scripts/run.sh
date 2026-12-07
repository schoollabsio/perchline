#!/usr/bin/env bash
# Test runner for ATC.
#
# Sources .env (provider keys) into the shell, then starts `atc serve`.
#
# Usage:
#   ./scripts/run.sh                  # in-process mode, atc.yaml, :8080
#   MODE=container ./scripts/run.sh   # container mode (needs a built image)
#
# Overridable env:
#   MODE        in-process (default) | container
#   IMAGE       base container image, container mode (default atc-base:latest)
#   BUILD_IMAGE=1  (container mode) build the image before running
#   CONFIG      atc config path (default atc.yaml)
#   PORT        listen port (default 8080)
#   DATA_DIR    atc data dir (default ~/.atc)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# 1) Load provider keys from .env (if present) into this shell's environment.
if [ -f "$ROOT/.env" ]; then
  # shellcheck disable=SC1091
  set -a && . "$ROOT/.env" && set +a
  echo "atc-run: loaded $ROOT/.env"
else
  echo "atc-run: no .env at $ROOT/.env (provider keys must already be in the environment)" >&2
fi

MODE="${MODE:-in-process}"
CONFIG="${CONFIG:-atc.yaml}"
PORT="${PORT:-8080}"
IMAGE="${IMAGE:-atc-base:latest}"

args=(serve --config "$CONFIG" --port "$PORT" --execution "$MODE")

if [ "$MODE" = "container" ]; then
  args+=(--image "$IMAGE")
  if [ "${BUILD_IMAGE:-0}" = "1" ]; then
    echo "atc-run: building container image $IMAGE ..."
    docker build -t "$IMAGE" .
  fi
fi

echo "atc-run: starting ($MODE)"
exec go run ./cmd/atc "${args[@]}"
