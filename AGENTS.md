# AGENTS.md

Starting point for agents working on **Perchline** — a single
Go binary that manages, schedules, and executes AI operators by driving `pi` (which
runs sandboxed Deno code). Read this before editing.

## One-line model

`perchline serve` is a control tower: it loads operators from YAML, exposes a `/v2` HTTP
API, schedules recurring runs, and dispatches each run to a bounded worker pool.
Each worker drives one `pi` sidecar (in-process) **or** one ephemeral Docker
container (container mode). `pi` talks to the LLM provider and to Deno for tools.

## Full architecture diagram

**`docs/architecture.md` is the canonical diagram.** It covers the system layout,
invoke flow, container contract, scheduler, package layout, and data model.

> **RULE: keep `docs/architecture.md` up to date.** Every change that adds/moves a
> package, alters the execution path, or changes the transport contract (RunSpec /
> StreamRecord / pi protocol) must update the matching diagram in that file and
> say so in the commit message. Stale diagrams are a bug here.

## API spec

**`docs/api.md` is the HTTP API reference.** It documents every `/v2` route, request/response shape, the data models (Operator / Run / RunEvent), event types, run-status lifecycle, and `perchline serve` flags.

> **RULE: keep `docs/api.md` up to date.** Every change to a route, field, status code, event type, or response shape must update the matching section and be noted in the commit message. Stale API docs are a bug here.

## Domain glossary

**`docs/glossary.md` is the domain vocabulary reference.** It pins down the
Perchline → Line → Operator → Run → Agent ladder, the manufacturing metaphor behind
the terms, and the rule for when a grouping earns its own level.

> **RULE: keep `docs/glossary.md` in sync.** Domain terms change as the product grows —
> update the glossary and note it in the commit message.

## Quickstart

```bash
export PATH="$PATH:/usr/local/bin:/opt/homebrew/bin"  # docker, go, pi, deno

# provider keys live in Perchline's own environment (NOT parsed from .env):
set -a && . ./.env && set +a

perchline validate --config perchline.yaml   # sanity-check the config
perchline serve --config perchline.yaml      # in-process mode, :8080 — serves the UI at /

# frontend (required only when editing the UI):
cd frontend && npm install && npm run build && cd ..
# -> rebuilds frontend/dist, then run the full rebuild (native binaries + container image):
# make rebuild

# full rebuild (native binaries + the container sandbox image):
make rebuild

# container mode (builds perchline-base:latest, then runs each run in Docker):
BUILD_IMAGE=1 MODE=container ./scripts/run.sh
```

Test + vet:

```bash
make rebuild   # native binaries + the container image (use this, not `go build`)
go vet ./...
go test -race ./...
```

## Non-negotiables (learn these now)

- **pi protocol is authoritative.** `piwire` (the vocabulary) and `piadapter` (the
  process) must match `pi` 0.84.2's rpc wire format exactly (`prompt` command;
  `message_update` / `tool_execution_*` / `agent_settled` events). Terminal signal is
  `agent_settled`. Do not "simplify" it.
- **Cost comes from pi, not a table.** `pi` reports cumulative
  `message_update.usage.cost.total`; that becomes `Run.CostUSD`. There is deliberately
  no price lookup.
- **Least privilege.** The container sees only what Perchline passes: the operator's provider
  key (`leastPrivilegeEnv`) plus declared `Permissions.Env`. The `RunSpec` carries no
  secrets. Never mount host paths into the sandbox.
- **Secret values are one-way.** Every managed secret resolves through the shared
  store (`secrets` table, AES-256-GCM at rest with the key in `<db>.key`, manual
  values override environment-seeded values). No API route returns a secret value —
  only presence metadata (`SecretMeta`). Never log, print, or commit secret values.
- **docker argv must be split.** In `dockerRunArgs` (`perchline/container.go`), each flag and
  its value are **separate** slice entries (`"--tmpfs", "/perchline:mode=1777,exec"`, `"-e", "K=V"`).
  Joining them into one space-containing string makes `exec` pass a single argv token
  that docker rejects — `--tmpfs` and `-e` are then silently dropped. (This bit us.)
- **Missed runs are not backfilled.** Disabled / unknown operator or a full queue at fire
  time records the run as `missed` and does not retry.
- **Status is set once.** `settle` / `ensureTerminal` never overwrite an already
  terminal run (`ok` | `error` | `timeout` | `max_rounds`).
- **Container IDs are tracked and reaped.** Container mode stores the container
  ID on the run right after launch (`runs.container_id`, `SetContainerID`). The
  reaper (`perchline/reaper.go`) kills any container of a terminal-run every
  `ReaperInterval` (default 3s) and clears the stored ID. The finish-record
  write explicitly preserves the stored ID — never wipe it from the upsert.

## Where to look

- Control tower wiring: `perchline/perchline.go` · API: `perchline/http.go` · scheduler: `perchline/scheduler.go`
- Execution: `perchline/executor.go` (drive) · container: `perchline/container.go`, `perchline/sandbox.go`
  · container reaper: `perchline/reaper.go` · worker: `perchline/worker.go` · SSE hub: `perchline/hub.go`
- pi wrapper: `piadapter/` (process + framing) · pi rpc vocabulary: `piwire/` (types +
  event constants, a dependency-free leaf both packages import) · config:
  `perchline/config.go`, `perchline/agent.go`
- Frontend: `frontend/` (React + Vite + Tailwind 4; `frontend/README.md`) · UI serving: `perchline/ui.go`
- Persistence: `store/` (SQLite `modernc`, WAL) · Deno extension: `tools/deno_run.ts`
- Domain vocabulary: `docs/glossary.md`
- Container image: `Dockerfile` (`node:22` base, pi via npm, non-root `sandbox`)

## Test seams (use these; don't shell out in tests)

- **`fakepi`** (`cmd/fakepi`) + `testdata/scenarios/*.json` — a deterministic pi double;
  the executor integration test drives it.
- **`store.NewMemory()`** — inject instead of SQLite to avoid a real DB / import cycle
  (tests that need a store live in package `perchline_test`).
- **`ContainerLauncher` interface** — `dockerLauncher` is the prod impl; tests inject a
  fake (see `perchline/container_test.go`).
- **`PiLauncher` interface** — the domain declares the seam; the prod impl lives in the
  wiring layer (`cmd/perchline/pilaunch.go`, over `piadapter`) and the domain never
  imports the adapter. The launcher is injected (`Options.PiLauncher`) or installed as
  the default (`SetPiLauncher`); tests inject a fake (see
  `perchline/pisession_test.go`).
- **`FireForTest`** — deterministically exercise the scheduler's missed-run policy.

## Conventions

- `gofmt`/`goimports` clean before commit; the suite must pass under `-race`.
- New public behavior gets a test in the matching `*_test.go`.
- Keep `piadapter` domain-agnostic; put domain logic in `perchline`.
- Keep the pi protocol vocabulary in `piwire` (types and constants only, no behavior):
  the adapter and the domain both import it, and neither imports the other.
