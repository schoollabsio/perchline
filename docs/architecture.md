# ATC Architecture

This document is the single source of truth for how **Agent Traffic Control (ATC)**
is built. It shows the runtime components, the request-execution flow, the
container execution contract, the package layout, and the data model.

> **Maintainers:** this diagram must stay in sync with the code. When you add or
> move a package, change the execution path, or alter the transport contract, update
> the relevant diagram here (and flag it in your commit). See `AGENTS.md`.

All code is Go (`module github.com/schoollabsio/atc`, go 1.26). ATC is a **single
binary** that manages, schedules, and executes AI agents by orchestrating `pi`
(a CLI coding agent) as a sidecar, which in turn runs sandboxed **Deno** code.

---

## 1. System layout

The control plane is one process (`atc serve`). Each agent run spins up a `pi`
sidecar (in-process) **or** an ephemeral Docker container (container mode). `pi`
talks to the LLM provider and to Deno (for `run_code`-style tools).

```mermaid
flowchart LR
    subgraph clients["Clients"]
        HTTP["HTTP / SSE client"]
        WEB["webhook caller"]
        SCHED["scheduler (cron / interval)"]
    end

    subgraph atc["ATC process — cmd/atc serve"]
        API["HTTP API (chi router, /v1 paths)"]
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
- **Missed runs are never backfilled.** If an agent is disabled, unknown, or the
  queue was full at fire time, the run is recorded `missed` and no retry happens.
- **Cost comes from pi.** `pi` reports cumulative `usage.cost.total`; ATC records
  it as `cost_usd`. ATC keeps no price table.

---

## 2. Invoke execution flow

A run is reserved immediately (so the id is stable), then executed asynchronously.

```mermaid
sequenceDiagram
    participant C as Client (HTTP)
    participant API as handleInvokeAgent
    participant S as Server.Invoke
    participant W as Worker
    participant E as executor.drive
    participant PI as pi sidecar
    participant H as eventHub
    participant DB as SQLite

    C->>API: POST /v1/agents/:id/invoke {input}
    API->>S: Invoke(id, input, "http")
    S->>DB: GetAgent + InsertRun(status=pending)
    S-->>C: 202 {"run_id": "..."}
    S->>W: enqueue Job
    Note over W: bounded by maxConc, queue caps at 1024
    W->>E: executeAgentRun(ctx, r, a)   [in-process mode]
    W->>S: runInContainer(ctx, r, a)    [container mode]
    E->>PI: prepareAgent, spawn pi --mode rpc, SendPrompt
    loop until pi emits agent_settled (or ctx timeout)
        PI-->>E: message_update / tool_execution_* / auto_retry_end
        E->>H: emit RunEvent (text | tool_call | tool_result | complete)
        H->>C: SSE fan-out (deduped by seq)
        E->>DB: AppendEvent
    end
    E->>DB: UpdateRun(status, cost_usd, tokens_in/out, duration_ms)
```

**Event mapping.** `piadapter` passes pi's raw events through; `executor.drive`
maps them onto ATC's `RunEvent` taxonomy:

| pi event (wire)          | ATC RunEvent.type |
|--------------------------|-------------------|
| `message_update` (text)  | `text`            |
| `message_update` (tool)  | `tool_call`       |
| `tool_execution_end`     | `tool_result`     |
| `agent_settled`          | `complete`        |
| retry with `success:false` | `error`         |

Terminal signal is `agent_settled` (the agent will not continue through
retry/compaction). `settle` runs exactly once.

---

## 3. Container execution (Docker runtime)

In container mode the **same** `executor.drive` runs inside an ephemeral container.
The control plane and the execution plane are separated by a transport contract:

- **stdin:** one JSON blob — the `RunSpec` (`{agent, run}`). Holds **no secrets**.
- **stdout:** a JSONL stream of `StreamRecord`s (`kind: "event"` | `"finish"`).

Provider keys are passed to the container as environment variables by ATC; nothing
else from the host leaks in (least privilege).

```mermaid
flowchart TB
    subgraph control["ATC control plane (host)"]
        RC["Server.runInContainer"]
        LC["dockerLauncher.Launch"]
    end
    subgraph cfg["ContainerConfig"]
        IMG["image: atc-base:latest"]
        HF["hardened: --cap-drop=ALL --read-only --tmpfs /atc,/tmp --security-opt=no-new-privileges --network=bridge"]
        LE["leastPrivilegeEnv: provider key + declared env only"]
    end
    subgraph container["docker run --rm -i atc-base:latest (ephemeral)"]
        EP["ENTRYPOINT /usr/local/bin/sandbox"]
        RS["atc.RunStream"]
        DR["atc.executor.drive  (reused)"]
        PI2["pi 0.84.2"]
        DENO2["deno"]
    end
    subgraph consume["ATC control plane"]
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
ties the container lifetime to the per-job context). If the container exits without
a `finish` record, the run is marked `timeout`.

> **Gotcha (easy to regress):** `dockerRunArgs` must emit each flag and its value
> as **separate** slice entries (`"--tmpfs", "/atc:mode=1777"`, `"-e", "K=V"`).
> Joining them into one space-containing string makes `exec` pass a single argv
> token that docker rejects, so `--tmpfs` mounts and `-e` env vars are silently
> dropped. See `atc/container.go`.

---

## 4. Scheduling

`scheduler` wraps `robfig/cron/v3`. On startup and after every YAML/API reload it
re-arms one arm per scheduled agent (cron expression or interval ticker). `fire`
enqueues a scheduled `Job`; the missed-run policy applies here (see §1).

```mermaid
flowchart TB
    RELOAD[(reload / startup)]
    RELOAD --> REGISTER["register(agent)"]
    REGISTER --> CRON["cron schedule → robfig/cron"]
    REGISTER --> TICK["interval schedule → ticker goroutine"]
    CRON --> FIRE["fire(agentID, input)"]
    TICK --> FIRE
    FIRE --> CHECK{"agent enabled & known & queue not full?"}
    CHECK -- no --> MISS["record run = missed; no execution"]
    CHECK -- yes --> ENQ["InsertRun(pending) + enqueue Job"]
```

---

## 5. Package layout

```mermaid
flowchart TB
    subgraph cmd["cmd/*"]
        ATC["cmd/atc — CLI (serve/run/validate/list/version)"]
        SANDBOX["cmd/sandbox — container ENTRYPOINT"]
        FAKEPI["cmd/fakepi — test double for pi"]
    end
    subgraph core["atc — core domain"]
        C["Server, executor, scheduler, worker, container, http, hub, sandbox"]
    end
    PIAD["piadapter — pi sidecar lifecycle + JSONL rpc protocol"]
    TOOLS["tools — embedded deno_run.ts extension"]
    subgraph storeP["store — persistence"]
        SQL["SQLite (modernc.org, pure-Go, WAL)"]
        MEM["memory (injected for tests)"]
    end

    ATC --> C
    SANDBOX --> C
    C --> PIAD
    C --> TOOLS
    C -."uses Store interface (injected)".-> storeP
    storeP --> C
    FAKEPI --> PIAD
```

Notes:

- `atc` defines the `Store` interface; `store` implements it (so `store` imports
  `atc`). Tests inject `store.NewMemory()` to avoid the cycle and a real DB.
- `piadapter` deliberately knows nothing about ATC's domain — it only manages the
  pi process and its raw event stream. The `executor` does the domain work.
- The Deno extension (`deno_run.ts`) is embedded via `tools` and copied into each
  agent's `.pi/extensions/` at execution time — no runtime filesystem dependency.

---

## 6. Data model

Three persisted entities: `agents`, `runs`, `run_events`. Runs carry a monotonic
`seq` per event so the SSE stream can catch up without duplicating or losing events.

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
    }
    RUN {
        string id PK
        string agent_id FK
        string trigger "http | schedule | webhook"
        string input
        string status "pending -> ok|error|timeout|max_rounds"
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
    }
```

Run status is set exactly once at the end (`settle` / `ensureTerminal` never
overwrites an already-terminal status).

---

## 7. Where things live

| Concern                    | File(s)                                             |
|----------------------------|-----------------------------------------------------|
| CLI entry + `serve`        | `cmd/atc/{main,serve,flags}.go`                     |
| Core `Server` (wiring)     | `atc/atc.go`                                        |
| HTTP API (chi, `/v1`)      | `atc/http.go`                                       |
| Execution: drive pi        | `atc/executor.go`                                   |
| pi sidecar wrapper + rpc   | `piadapter/{adapter,lifecycle,protocol}.go`         |
| Container launch + contract| `atc/container.go`, `atc/sandbox.go`                |
| Container entrypoint       | `cmd/sandbox/main.go` (`atc.RunStream`)             |
| Worker pool                | `atc/worker.go`                                     |
| Scheduler                  | `atc/scheduler.go`                                  |
| SSE hub                    | `atc/hub.go`                                        |
| YAML config model          | `atc/config.go`, `atc/agent.go`                     |
| Persistence                | `store/{sqlite,memory}.go`, `store/schema.sql`      |
| Deno extension (embedded)  | `tools/deno_run.ts`, `atc/extension_embed.go`       |
| Container image            | `Dockerfile` (`atc-base:latest`)                    |
| Sample config              | `atc.yaml`                                          |
| Test runner                | `scripts/run.sh` (`MODE=container BUILD_IMAGE=1`)   |
| Execution-environment design | `execution-environment-design.md` (when present)  |

---

## 8. Authoritative references

- **pi rpc protocol** — `piadapter/protocol.go` (match `pi` 0.84.2 exactly; see the
  pi repo `docs/rpc.md`).
- **Spec** — the project specification transcript (see session history).
- **Isolation design** — `Dockerfile` + `atc/container.go` hardened flags.
