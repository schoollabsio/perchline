# Perchline Architecture

This document is the single source of truth for how **Perchline**
is built. It shows the runtime components, the request-execution flow, the
container execution contract, the package layout, and the data model.

> **Maintainers:** this diagram must stay in sync with the code. When you add or
> move a package, change the execution path, or alter the transport contract, update
> the relevant diagram here (and flag it in your commit). See `AGENTS.md`.

All code is Go (`module github.com/schoollabsio/perchline`, go 1.26). Perchline is a **single
binary** that manages, schedules, and executes AI operators by orchestrating `pi`
(a CLI coding agent) as a sidecar, which in turn runs sandboxed **Deno** code.

---

## 1. System layout

The control plane is one process (`perchline serve`). Each operator run spins up a `pi`
sidecar (in-process) **or** an ephemeral Docker container (container mode). `pi`
talks to the LLM provider and to Deno (for `run_code`-style tools, or the `delegate` tool for operators that may call other operators).

```mermaid
flowchart LR
    subgraph clients["Clients"]
        HTTP["HTTP / SSE client"]
        WEB["webhook caller"]
        SCHED["scheduler (cron / interval)"]
    end

    subgraph perchline["Perchline process — cmd/perchline serve"]
        API["HTTP API (chi router, /v2 paths)"]
        Q["Job queue (chan Job, cap 1024)"]
        WP["Worker pool (maxConc goroutines)"]
        SCHEDULER["scheduler (robfig/cron/v3)"]
        EXEC["executor.drive"]
        HUB["event hub (SSE fan-out)"]
        STORE["SQLite store (modernc, WAL)"]
    end

    subgraph plane["Execution plane (per run)"]
        PI["pi 0.84.2 --mode rpc"]
        DENO["deno (sandboxed code)"]
    end

    LLM["LLM provider (e.g. OpenRouter)"]

    clients --> API
    SCHED --> Q
    API --> Q
    Q --> WP
    WP --> EXEC
    EXEC --> PI
    PI --> LLM
    PI --> DENO
    EXEC --> HUB
    EXEC --> STORE
    HUB --> HTTP
```

**Key properties**

- **Bounded concurrency = natural backpressure.** The queue is a buffered channel
  (cap 1024); the worker pool is fixed at `maxConc`. When the queue is full, new
  invokes get `ErrQueueFull` and scheduled runs are recorded as *missed* (see §4).
- **Missed runs are never backfilled.** If an operator is disabled, unknown, or the
  queue was full at fire time, the run is recorded `missed` and no retry happens.
- **Cost comes from pi.** `pi` reports cumulative `usage.cost.total`; Perchline records
  it as `cost_usd`. Perchline keeps no price table.

---

## 2. Invoke execution flow

A run is reserved immediately (so the id is stable), then executed asynchronously.

```mermaid
sequenceDiagram
    participant C as Client (HTTP)
    participant API as handleInvokeOperator
    participant S as Server.Invoke
    participant W as Worker
    participant E as executor.drive
    participant PI as pi sidecar
    participant H as eventHub
    participant DB as SQLite

    C->>API: POST /v2/operators/:id/invoke {input}
    API->>S: Invoke(id, input, "http")
    S->>DB: GetOperator + InsertRun(status=pending)
    S-->>C: 202 {"run_id": "..."}
    S->>W: enqueue Job
    Note over W: bounded by maxConc, queue caps at 1024
    W->>E: executeOperatorRun(ctx, r, a)   [in-process mode]
    W->>S: runInContainer(ctx, r, a)    [container mode]
    E->>PI: prepareOperator, spawn pi --mode rpc, SendPrompt
    loop until pi emits agent_settled (or ctx timeout)
        PI-->>E: message_update / tool_execution_* / auto_retry_end
        E->>H: emit RunEvent (text | tool_call | tool_result | complete)
        H->>C: SSE fan-out (deduped by seq)
        E->>DB: AppendEvent
    end
    E->>DB: UpdateRun(status, cost_usd, tokens_in/out, duration_ms)
```

**Event mapping.** `piadapter` passes pi's raw events through; `executor.drive`
maps them onto Perchline's `RunEvent` taxonomy:

| pi event (wire)          | RunEvent.type |
|--------------------------|-------------------|
| `message_update` (text)  | `text`            |
| `message_update` (toolcall_end) | `tool_call` |
| `tool_execution_end`     | `tool_result`     |
| `agent_settled`          | `complete`        |
| retry with `success:false` | `error`         |


`tool_call` events carry the complete call (`{"toolCall":{"id","name","arguments"}}`) as
`data`, emitted once at `toolcall_end` — not the first partial `toolcall_delta`.

Terminal signal is `agent_settled` (the agent will not continue through
retry/compaction). `settle` runs exactly once.

---

## 3. Container execution (Docker runtime)

In container mode the **same** `executor.drive` runs inside an ephemeral container.
The control plane and the execution plane are separated by a transport contract:

- **stdin:** one JSON blob — the `RunSpec` (`{operator, run}`). `operator` is the configured entity; the ephemeral pi runtime remains an agent. Holds **no secrets**.
- **stdout:** a JSONL stream of `StreamRecord`s (`kind: "event"` | `"finish"`).
- **stderr:** not part of the JSONL stream — `dockerLauncher` drains it line-by-line (prefixed with the run ID) to the serve log, so failures are diagnosable in the serve log instead of opaque "sidecar exited" errors.

Provider keys are passed to the container as environment variables by Perchline, resolved from
the shared secret store (the environment-seeded value, or a manual override — see §9);
nothing else from the host leaks in (least privilege).

```mermaid
flowchart TB
    subgraph control["Perchline control plane (host)"]
        RC["Server.runInContainer"]
        LC["dockerLauncher.Launch"]
    end
    subgraph cfg["ContainerConfig"]
        IMG["image: perchline-base:latest"]
        HF["hardened: --cap-drop=ALL --read-only --tmpfs /perchline (mode=1777,exec),/tmp (mode=1777,exec) --security-opt=no-new-privileges --network=bridge"]
        LE["leastPrivilegeEnv: provider key + declared env only"]
    end
    subgraph container["docker create → docker start (ephemeral)"]
        EP["ENTRYPOINT /usr/local/bin/sandbox"]
        RS["perchline.RunStream"]
        DR["perchline.executor.drive  (reused)"]
        PI2["pi 0.84.2"]
        DENO2["deno"]
    end
    subgraph consume["Perchline control plane"]
        CF["consumeStreamFinal"]
        PE["persistEvent / persistFinish"]
    end

    RC-->LC
    LC -."RunSpec JSON (stdin)".-> EP
    LC -."JSONL stream (stdout)".-> CF
    EP-->RS
    RS-->DR
    DR-->PI2
    PI2-->DENO2
    DR-->CF
    CF-->PE
```

The container is reaped when the run's `max_runtime` fires (`exec.CommandContext`
ties the container lifetime to the per-job context) or when the run is stopped
via `POST /v2/runs/{id}/stop` (same context cancel → `docker kill`). If the container exits without
a `finish` record, the run is marked `timeout` (or `cancelled` if the stop context cancelled first).

The launch lands as two `docker` calls: `docker create` (prints the container ID,
`--rm` kept so nothing is left behind) followed by `docker start -a -i <id>`
(attaches stdout/stderr/stdin). The container ID is stored on the run
(`runs.container_id`) right after launch so Perchline can kill the container even after
the host process has been killed — the reaper (`perchline/reaper.go`, started in
`Start()` when in container mode) scans every `ReaperInterval` (default 3s)
for runs carrying a container ID whose status is already terminal, kills the
container, and clears the stored ID. `Stop()` cancels the reaper's context.

> **Gotcha (easy to regress):** `dockerRunArgs` must emit each flag and its value
> as **separate** slice entries (`"--tmpfs", "/perchline:mode=1777,exec"`, `"-e", "K=V"`).
> Joining them into one space-containing string makes `exec` pass a single argv
> token that docker rejects, so `--tmpfs` mounts and `-e` env vars are silently
> dropped. See `perchline/container.go`.

### Custom providers (shared registry → per-agent `models.json`)

Custom providers live in a **shared registry** (`custom_providers` in SQLite, top-level `providers:` in the YAML), keyed by name — never inline on operators. Operators reference a registry entry by name in their `provider` field (or infer it from the model's first path segment: `acme/big-model` → provider `acme`). Perchline does **not** write pi's global config; it generates a per-agent `models.json` for pi inside the operator's own pi directory:

- `<agent-dir>/.pi/agent/models.json` — rendered from the operator's referenced entry (`base_url`/`api`/`auth_header`/`api_key_env`/`models` → camelCase `baseUrl`/`api`/`authHeader`/`apiKey`/`models`), with `apiKey` written as a `$ENV_VAR` reference, never the literal value.
- `PI_CODING_AGENT_DIR=<agent-dir>/.pi/agent` is set on every spawn (both in-process and container mode) so pi reads **that** `models.json` instead of the shared `~/.pi/agent` one. Session dir stays `<agent-dir>/.pi`.
- The key named by `api_key_env` flows to the runner as its own environment variable (`leastPrivilegeEnv` in container mode, `CustomProviderEnv` in in-process mode), resolved from the shared secret store (`perchline/secrets.go`, `store/secrets.go`) — never from the config, the API, or a file.
- `resolveProviderForOperator` decides the provider to pass to pi: an explicit `provider` wins, otherwise the first path segment of the `model` (e.g. `acme/x` → `acme`), otherwise the whole string. `providersForOperator` builds a snapshot containing exactly the referenced entry so the launcher only reads the entry that applies.
- The registry is seeded from the YAML init source when the store is empty, migrated once at store open (operators carrying inline `providers:` blocks are migrated into `custom_providers`, then the column is dropped), and re-synced into the YAML snapshot on every API mutation. Deleting a referenced provider is refused (`409 provider_in_use`).
- Validation of custom providers (unknown provider, missing `base_url`/`api`/`api_key_env`, an `api_key_env` that is not a valid env var name, bad scheme, unknown `api`, empty/invalid `models`, model not in `models`) is a soft check — `perchline validate` reports problems and `POST/PUT` return 400 rather than storing an unlaunchable operator. Built-in providers are not validated.
- The rule for "what is a valid env var name" — letters, digits and underscores, at most 127 characters — is defined once per language and enforced on every write path that accepts a name: the secrets routes, the provider registry (`api_key_env`), and an operator's `permissions.env`. The client-side copy lives in `frontend/src/lib/envVarName.ts`.

---

## 4. Scheduling

`scheduler` wraps `robfig/cron/v3`. On startup and after every successful operator mutation (create/update/delete and a manual `/v2/reload`) it
re-arms one arm per scheduled operator (cron expression or interval ticker). `fire`
enqueues a scheduled `Job`; the missed-run policy applies here (see §1).
Schedules are validated at write time (`perchline.ValidateSchedule` — parsed cron,
parsed interval, the two mutually exclusive), so only armable schedules reach the
scheduler: a bad PUT is rejected with 400 and never armed.

```mermaid
flowchart TB
    RELOAD[(reload / startup)]
    RELOAD --> REGISTER["register(operator)"]
    REGISTER --> CRON["cron schedule → robfig/cron"]
    REGISTER --> TICK["interval schedule → ticker goroutine"]
    CRON --> FIRE["fire(operatorID, input)"]
    TICK --> FIRE
    FIRE --> CHECK{"operator enabled & known & queue not full?"}
    CHECK -- no --> MISS["record run = missed; no execution"]
    CHECK -- yes --> ENQ["InsertRun(pending) + enqueue Job"]
```

---

## 5. Package layout

```mermaid
flowchart TB
    subgraph cmd["cmd/*"]
        Perchline["cmd/perchline — CLI (serve/run/validate/list/version)"]
        SANDBOX["cmd/sandbox — container ENTRYPOINT"]
        FAKEPI["cmd/fakepi — test double for pi"]
    end
    subgraph core["perchline — core domain"]
        C["Server, executor, scheduler, worker, container, http, hub, sandbox"]
    end
    PIAD["piadapter — pi sidecar lifecycle + JSONL rpc protocol"]
    TOOLS["tools — embedded extension (deno_run.ts | delegate.ts)"]
    subgraph uiPkg["frontend — React SPA (embedded)"]
        UI["frontend/dist — static build, //go:embed in perchline/ui.go"]
    end
    subgraph storeP["store — persistence"]
        SQL["SQLite (modernc.org, pure-Go, WAL)"]
        MEM["memory (injected for tests)"]
    end

    Perchline --> C
    SANDBOX --> C
    C --> PIAD
    C --> TOOLS
    C -."serves (at /)".-> UI
    C -."uses Store interface (injected)".-> storeP
    storeP --> C
    FAKEPI --> PIAD
```

Notes:

- `perchline` defines the `Store` interface; `store` implements it (so `store` imports
  `perchline`). Tests inject `store.NewMemory()` to avoid the cycle and a real DB.
- `piadapter` deliberately knows nothing about Perchline's domain — it only manages the
  pi process and its raw event stream. The `executor` does the domain work.
- Both execution modes are reached through an injectable seam, so neither the process nor
  the wire protocol leaks into the orchestration code: `PiLauncher`/`PiSession`
  (`perchline/pisession.go`) starts the in-process sidecar, and `ContainerLauncher`
  (`perchline/container.go`) starts the container. Tests inject a fake instead of
  spawning a process.
- The Deno extension (`deno_run.ts` or `delegate.ts`) is embedded via `tools` and copied into each
  operator's `.pi/extensions/` at execution time — no runtime filesystem dependency. An operator with
  `delegate_targets` gets `delegate.ts` instead of `deno_run.ts`; it enforces the whitelist
  and POSTs `/v2/operators/{target}/delegate` (trigger `"delegate"`), so the caller operator never
  reaches a target outside its whitelist. The callback carries the shared API token
  (`PERCHLINE_API_TOKEN`, passed the same way as `PERCHLINE_BASE_URL`), because the
  delegate route requires it — see §8a.
- `frontend/` builds a static React SPA (`npm run build`) into `frontend/dist/`,
  which is committed and embedded via `//go:embed` in `perchline/ui.go`. The Go binary
  serves it at `/` (SPA fallback, no-cache `index.html`), serves hashed assets
  from `/assets/*`, gates the dev-only component library at `/components` behind
  `--dev` / `PERCHLINE_DEV`, and 404s unknown `/v2/*` and retired `/v1/*` paths. There is no react-router —
  the SPA uses a tiny hand-rolled pathname router.

---

## 6. Data model

Three persisted entities: `agents`, `runs`, `run_events`, `custom_providers`. Runs carry a monotonic
`seq` per event so the SSE stream can catch up without duplicating or losing events.

> The domain vocabulary for these entities — and why the configured entity is called
> **operator** in the domain language — lives in `docs/glossary.md`.

Custom providers live in the registry (`custom_providers`): keyed by name, shared across
operators, seeded at boot from the YAML's top-level `providers:` section (on an empty store),
migrated from legacy inline `providers:` blocks at store open, and re-synced into the YAML
snapshot on every API mutation.

Operators support a **soft delete**: `deleted_at` is set (never cleared) when the operator is
deleted via the API. The record and its runs survive in the store, but the operator and its
runs are excluded from the HTTP layer (`GET /v2/operators`, `GET /v2/runs`, and the
per-operator/per-run endpoints), the scheduler, and the UI. The YAML snapshot excludes
deleted operators as well, and reload never resurrects one (see §7). There is no
restore path.

### YAML lifecycle

The YAML file is the **init source**, never a live reconcile source. At boot, if the
store holds no operators, Perchline seeds the store from the file — `--config`/`PERCHLINE_CONFIG`
wins, otherwise the data dir's canonical `agents.yaml` is used when one is present.
The file carries a top-level `providers:` section holding the shared custom-provider
registry; operators reference entries by name. On a non-empty store the file is not
applied. After every successful mutation
(POST/PUT/DELETE `/v2/operators`, and `POST /v2/reload`) Perchline rewrites
`<data-dir>/agents.yaml` from the store and re-arms the scheduler in one
choreography, owned by the `ConfigSync` collaborator (`perchline/config_sync.go`,
`AfterMutation`). Provider mutations (`/v2/providers`) rewrite the same file
without re-arming — a provider entry cannot change which operators exist or how
they are scheduled, so the scheduler is left alone (`ConfigSync.SyncSnapshot`).
The file is written atomically (`.tmp` + rename, `0600`),
with fully-resolved values (no `defaults`/`libraries` sections needed) — including
the registry. The file
carries webhook secrets in plaintext and is intentionally not committed. Operators
carrying resolved `imports` cannot be faithfully written back and abort the
snapshot write (a warning is logged; the mutation still succeeds). The passed
YAML itself is never modified.

```mermaid
erDiagram
    AGENT ||--o{ RUN : "many runs"
    RUN ||--o{ EVENT : "event stream"
    AGENT {
        string id PK
        string name
        string model
        string provider "explicit; else inferred from model"
        string prompt
        string source "yaml | api"
        bool enabled
        string schedule "cron | interval"
        string deleted_at "soft delete marker (null when live)"
    }
    RUN {
        string id PK
        string agent_id FK "SQLite; API JSON uses operator_id"
        string trigger "http | schedule | webhook"
        string input
        string status "pending -> ok|error|timeout|max_rounds|cancelled"
        float cost_usd
        int tokens_in
        int tokens_out
        int duration_ms
    }
    EVENT {
        int id PK
        string run_id FK
        int seq
        string type "text|tool_call|tool_result|complete|error|missed"
        string data
        string created_at "RFC 3339 UTC; null for events recorded before this field existed"
    }
```

Run status is set exactly once at the end (`settle` / `ensureTerminal` never
overwrites an already-terminal status). A run can be stopped explicitly via
`POST /v2/runs/{id}/stop`, which cancels the run's context; the in-process path
kills pi, the container path calls `docker kill`, and the run is marked
`cancelled`.

---

## 7. Where things live

| Concern                    | File(s)                                             |
|----------------------------|-----------------------------------------------------|
| CLI entry + `serve`        | `cmd/perchline/{main,serve,flags}.go`                     |
| Core `Server` (wiring)     | `perchline/perchline.go`                                        |
| HTTP API (chi, `/v2`)      | `perchline/http.go`                                       |
| Execution: drive pi        | `perchline/executor.go`                                   |
| Pi sidecar launch seam     | `perchline/pisession.go` (`PiLauncher`, `PiSession`)          |
| pi sidecar wrapper + rpc   | `piadapter/{adapter,lifecycle,protocol}.go`         |
| Container launch + contract| `perchline/container.go`, `perchline/sandbox.go`                |
| Container ID tracking + reaper | `perchline/reaper.go`, `perchline/container.go`, `store/sqlite.go` |
| Container entrypoint       | `cmd/sandbox/main.go` (`perchline.RunStream`)             |
| Worker pool                | `perchline/worker.go`                                     |
| Scheduler                  | `perchline/scheduler.go`                                  |
| YAML snapshot + re-arm     | `perchline/config_sync.go` (`ConfigSync`)                |
| SSE hub                    | `perchline/hub.go`                                        |
| YAML config model          | `perchline/config.go`, `perchline/agent.go`                     |
| Custom providers (registry)| `perchline/custom_provider.go`, `perchline/snapshot.go`        |
| AI chat (HTTP, session, tools, provider client, history) | `perchline/chat*.go` |
| Secrets                    | `perchline/secrets.go`, `perchline/secrets_manager.go`, `perchline/secrets_http.go`, `store/secrets.go` |
| Persistence                | `store/{sqlite,memory}.go`, `store/{secrets}.go`, `store/schema.sql` |
| Deno extension (embedded)  | `tools/deno_run.ts`, `tools/delegate.ts`, `perchline/extension_embed.go` |
| Container image            | `Dockerfile` (`perchline-base:latest`)                    |
| YAML snapshot (store)      | `<data-dir>/agents.yaml` (generated)               |
| YAML init source (passed)  | `--config` / `PERCHLINE_CONFIG` / data-dir `agents.yaml` |
| Test runner                | `scripts/run.sh` (`MODE=container BUILD_IMAGE=1`)   |
| Execution-environment design | `execution-environment-design.md` (when present)  |

---

## 8. Authoritative references

- **pi rpc protocol** — `piadapter/protocol.go` (match `pi` 0.84.2 exactly; see the
  pi repo `docs/rpc.md`).
- **Spec** — the project specification transcript (see session history).
- **Isolation design** — `Dockerfile` + `perchline/container.go` hardened flags.

---

## 8a. API authentication

The `/v2` API is authenticated by a **single shared token**, carried in
`Authorization: Bearer <token>` on every request. The check is one middleware
(`requireAPIToken`, `perchline/auth.go`) installed on the router ahead of every
route, so a route added later inherits it instead of silently opting out. The
value is compared with `crypto/subtle.ConstantTimeCompare`, the same rule
`validWebhookSig` follows.

The token resolves in this order:

1. `--api-token` / `PERCHLINE_API_TOKEN`.
2. `<data-dir>/api.token`, created with mode `0600` on first start.

It is never read from the YAML config file (a config that sets it is rejected),
never written to the SQLite store, the `agents.yaml` snapshot, the log output, or
a response body. Rotating it means replacing the configured value and restarting;
there is no in-band rotation route.

**Two routes are exempt**, and only those:

| Route | Why |
|---|---|
| `GET /v2/health` | The deploy scripts and the rollback gate poll it with no credential (`scripts/deploy-mac.sh`, `deploy/enceladus/run.sh`). |
| `POST /v2/webhooks/{id}` | Authenticated by its per-operator HMAC-SHA256 signature instead, since an external system never holds the token. |

Everything else — including `POST /v2/reload` — requires the token.

**The server binds to loopback by default** (`--bind`, `PERCHLINE_BIND`). The API
serves plain HTTP with no TLS and no origin check, so a non-loopback bind hands
every caller who can reach the port full control of the instance; `perchline serve`
prints a warning on stderr when that happens.

A shared static token is a single credential with no identity, no scopes, and no
audit trail. That is the right shape for a single-user local tool, and it matches
how the webhook secrets already work, but it does not support multi-tenant
deployments.

---

## 9. Secrets management (env-seeded, store-managed)

Perchline manages a small set of environment secrets **globally by name** — the key
env vars of every shared provider, the `Permissions.Env` vars of every operator, and
the standard built-in key env vars. The built-in provider list and the env vars it reads
are single-sourced in `perchline/providers.go`: four distinct keys
(`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `OPENROUTER_API_KEY`),
with `google` an alias of `gemini` (both read `GEMINI_API_KEY`). The policy lives on
the `SecretsManager` collaborator
(`perchline/secrets_manager.go`), which owns the known names, boot seeding,
and presence metadata. The environment is read **once at boot** (`SecretsManager.Seed`):
names with no stored row are seeded, names with a stored row are left alone —
stored values always win. Operators receive a secret only when they declare it
(provider key + `Permissions.Env`); nothing else leaks in (least privilege,
§3).

- **Storage (SQLite).** `secrets` table — `name TEXT PRIMARY KEY` (unique), `env_cipher`, `manual_cipher`, `updated_at`. Values are AES-256-GCM ciphertext (base64); the key lives in a sibling file `<perchline.db>.key` (created 0600 on first run). Anyone with both files can read the secrets — this is protection against accidental exposure, not an isolation boundary. The in-memory store (CLI / tests) holds plaintext in a map.
- **Resolution.** One helper reads a secret by name: the store when present (in-process executor and the container-launcher env builder), the process environment otherwise (the in-container runner, which receives secrets via `docker -e`). The manual value overrides the environment; DELETE clears the manual value, falling back to the seeded env value (or to unset).
- **One-way API.** `GET /v2/secrets` returns metadata only (`SecretMeta`: name, has_env, has_manual, updated_at) — never a value. `PUT /v2/secrets/{name}` sets the manual override; `DELETE /v2/secrets/{name}` clears it. The YAML snapshot and the API never carry secret values.
- **UI.** The Secrets tab (`/secrets`) lists every managed secret with its state (from env / manual override / not set) and which operators declare it — editing is one-click; values are never displayed or echoed.


## AI chat panel

Perchline ships a global AI chat drawer (`frontend/src/components/ChatDrawer.tsx`) triggered from the top bar (far right). It slides in and pushes the page aside. The panel:

- keeps a single persisted conversation in `<DataDir>/chat.json` (messages + staged proposals), independent of SQLite
- drives a tool-calling loop against the configured provider (OpenAI-compatible `/chat/completions` for now): `perchline/chat.go` (`handleSendChat`) parses the request and sets up the SSE stream, then hands the turn to `perchline/chat_session.go` (`chatSession.run` → `runChatTurn`)
- exposes 14 tools: `list_operators`, `get_operator`, `list_providers`, `get_provider`, `list_secrets`, `get_health`, `list_runs`, `get_run` (read-only) plus `propose_operator_create` / `propose_operator_update` / `propose_operator_delete` / `propose_provider_create` / `propose_provider_update` / `propose_provider_delete` (stage a mutation — **never applied** without an explicit user click)
- renders streamed replies via `POST /v2/chat/message` (SSE), tool calls as one-line descriptions (expandable for full JSON), assistant messages as markdown via the shared `renderMarkdown` (`frontend/src/lib/markdown.ts`: marked + DOMPurify, GFM tables included)
- renders staged proposals as cards (description, full body on expand, Apply/Reject) that execute via `POST /v2/chat/approve` → the same validation/side-effects as the corresponding `/v2` HTTP route (`perchline/mutations.go`)
- page context (`route`, `path`, `entity`) is injected into the system prompt; the panel is not available on `/components` (library route)
- **compaction**: when the estimated prompt exceeds 80% of the model's context window, the older turns are summarized into `history.summary` and only the verbatim tail (~30% of the window) is kept; the summary is re-emitted as a system message on the next turn (`event: compacted`)

The mutation path (`perchline/mutations.go`) is shared between the HTTP routes and the chat proposal executor — both call the same `createOperator` / `updateOperator` / `deleteOperator` / `createProvider` / `updateProvider` / `deleteProvider` helpers, so a proposal is validated and applied identically to a direct `PUT`/`POST`.

Known limits: the chat loop only wires OpenAI-compatible providers today (Anthropic/Google are not wired yet); compaction estimates tokens (~4 chars/token) — the actual provider count may vary.
