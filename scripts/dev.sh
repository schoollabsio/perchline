#!/usr/bin/env bash
# Start the Perchline backend and Vite frontend for local development.
#
# Usage:
#   ./scripts/dev.sh
#
# The backend listens on 127.0.0.1:8080 and Vite on 127.0.0.1:5173.
# Both processes are stopped when this script exits. Runtime data defaults to
# ~/.perchline-dev/data; set PERCHLINE_DATA_DIR to override it.
#
# Environment:
#   PERCHLINE_DEV_HOME       Local dev directory (default: ~/.perchline-dev)
#   PERCHLINE_DATA_DIR       Backend data directory
#   PERCHLINE_PI_BINARY      pi binary (default: local dev pi, then PATH)
#   PERCHLINE_DENO_BINARY    Deno binary (default: deno)
#   PERCHLINE_CONFIG         Optional YAML config; perchline.yaml is also used
#   PERCHLINE_DEV_HOST       Loopback bind address (default: 127.0.0.1)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Match scripts/run.sh: provider keys and other local settings can live in .env.
if [[ -f "$ROOT/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  . "$ROOT/.env"
  set +a
fi

fail() {
  printf 'dev: %s\n' "$*" >&2
  exit 1
}

version_ge() {
  local -a current required_parts
  local IFS=.
  read -r -a current <<< "$1"
  read -r -a required_parts <<< "$2"
  local i current_part required_part
  for i in 0 1 2; do
    current_part="${current[i]:-0}"
    required_part="${required_parts[i]:-0}"
    if ((10#$current_part > 10#$required_part)); then
      return 0
    fi
    if ((10#$current_part < 10#$required_part)); then
      return 1
    fi
  done
  return 0
}

major_minor() {
  local -a parts
  local IFS=.
  read -r -a parts <<< "$1"
  printf '%s.%s' "${parts[0]}" "${parts[1]}"
}

DEV_HOME="${PERCHLINE_DEV_HOME:-$HOME/.perchline-dev}"
DATA_DIR="${PERCHLINE_DATA_DIR:-$DEV_HOME/data}"
HOST="${PERCHLINE_DEV_HOST:-127.0.0.1}"
BACKEND_PORT=8080
FRONTEND_PORT=5173
LOCAL_PI="$DEV_HOME/pi/node_modules/.bin/pi"
PI_BIN="${PERCHLINE_PI_BINARY:-}"
if [[ -z "$PI_BIN" ]]; then
  if [[ -x "$LOCAL_PI" ]]; then
    PI_BIN="$LOCAL_PI"
  else
    PI_BIN="pi"
  fi
fi
DENO_BIN="${PERCHLINE_DENO_BINARY:-deno}"

for command_name in go node deno; do
  command -v "$command_name" >/dev/null 2>&1 || fail "$command_name is required"
done

if [[ "$PI_BIN" == */* ]]; then
  [[ -x "$PI_BIN" ]] || fail "pi binary is not executable: $PI_BIN"
else
  PI_BIN="$(command -v "$PI_BIN" 2>/dev/null)" || fail "pi is required; set PERCHLINE_PI_BINARY"
fi
if [[ "$DENO_BIN" == */* ]]; then
  [[ -x "$DENO_BIN" ]] || fail "Deno binary is not executable: $DENO_BIN"
else
  DENO_BIN="$(command -v "$DENO_BIN" 2>/dev/null)" || fail "deno is required"
fi

PI_VERSION="$("$PI_BIN" --version 2>/dev/null | head -n 1 || true)"
[[ "$PI_VERSION" == "0.84.2" ]] || \
  fail "expected pi 0.84.2 (found '${PI_VERSION:-unknown}'); set PERCHLINE_PI_BINARY to the required binary"
[[ -x "$ROOT/frontend/node_modules/.bin/vite" ]] || \
  fail "frontend dependencies are missing; run '(cd frontend && npm ci)'"

mkdir -p "$DEV_HOME/tmp" "$DATA_DIR"
WORK_DIR="$(mktemp -d "$DEV_HOME/tmp/dev.XXXXXX")"
BACKEND_PID=""
FRONTEND_PID=""

cleanup() {
  status=$?
  trap - EXIT INT TERM
  if [[ -n "$FRONTEND_PID" ]]; then
    kill "$FRONTEND_PID" 2>/dev/null || true
  fi
  if [[ -n "$BACKEND_PID" ]]; then
    kill "$BACKEND_PID" 2>/dev/null || true
  fi
  if [[ -n "$FRONTEND_PID" ]]; then
    wait "$FRONTEND_PID" 2>/dev/null || true
  fi
  if [[ -n "$BACKEND_PID" ]]; then
    wait "$BACKEND_PID" 2>/dev/null || true
  fi
  if [[ -n "$WORK_DIR" && -d "$WORK_DIR" ]]; then
    rm -rf -- "$WORK_DIR"
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

installed_go="$(GOTOOLCHAIN=local go version | awk '{print $3}')"
installed_go="${installed_go#go}"
required_go="$(awk '$1 == "go" { print $2; exit }' "$ROOT/go.mod")"
[[ -n "$required_go" ]] || fail "could not read the Go version from go.mod"

GO=()
GO_MODFILE=()
if ! version_ge "$installed_go" "$required_go"; then
  if go version >/dev/null 2>&1; then
    # The normal Go command can download the requested toolchain.
    GO=(go)
  elif [[ "$(GOTOOLCHAIN=local go env GOOS 2>/dev/null)" == "android" ]] && \
       [[ "$(major_minor "$installed_go")" == "$(major_minor "$required_go")" ]]; then
    # Termux can provide an older patch release without an Android toolchain
    # download. Use a temporary modfile rather than changing the repository.
    cp "$ROOT/go.mod" "$WORK_DIR/perchline.mod"
    cp "$ROOT/go.sum" "$WORK_DIR/perchline.sum"
    GOTOOLCHAIN=local go mod edit -modfile="$WORK_DIR/perchline.mod" -go="$installed_go"
    GO=(env GOTOOLCHAIN=local go)
    GO_MODFILE=("-modfile=$WORK_DIR/perchline.mod")
    printf 'dev: using Go %s with a temporary modfile (go.mod requires %s)\n' \
      "$installed_go" "$required_go"
  else
    fail "Go $required_go is required (installed: $installed_go); install the requested toolchain"
  fi
else
  GO=(go)
fi

"${GO[@]}" build "${GO_MODFILE[@]}" -o "$WORK_DIR/perchline" ./cmd/perchline

CONFIG_ARGS=()
if [[ -n "${PERCHLINE_CONFIG:-}" ]]; then
  CONFIG_ARGS=(--config "$PERCHLINE_CONFIG")
elif [[ -f "$ROOT/perchline.yaml" ]]; then
  CONFIG_ARGS=(--config "$ROOT/perchline.yaml")
fi

if [[ "$PI_BIN" == */* ]]; then
  export PATH="$(dirname "$PI_BIN"):$PATH"
fi

"$WORK_DIR/perchline" serve \
  --data-dir "$DATA_DIR" \
  --bind "$HOST" \
  --port "$BACKEND_PORT" \
  --execution in-process \
  --pi "$PI_BIN" \
  --deno "$DENO_BIN" \
  "${CONFIG_ARGS[@]}" &
BACKEND_PID=$!

(
  cd "$ROOT/frontend"
  exec ./node_modules/.bin/vite --host "$HOST" --port "$FRONTEND_PORT" --strictPort
) &
FRONTEND_PID=$!

printf 'dev: backend http://%s:%s/v2/health (pid %s)\n' "$HOST" "$BACKEND_PORT" "$BACKEND_PID"
printf 'dev: UI      http://%s:%s/ (pid %s)\n' "$HOST" "$FRONTEND_PORT" "$FRONTEND_PID"
printf 'dev: data    %s\n' "$DATA_DIR"
printf 'dev: Ctrl-C stops both servers\n'

while kill -0 "$BACKEND_PID" 2>/dev/null && kill -0 "$FRONTEND_PID" 2>/dev/null; do
  sleep 1
done

printf 'dev: a server exited; stopping the other server\n' >&2
exit 1
