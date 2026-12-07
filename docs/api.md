# ATC HTTP API Specification

> **Keep this in sync.** This document is generated from `atc/http.go`, `atc/agent.go`, `atc/store.go`, and `atc/atc.go`. When a route, field, status code, or response shape changes in code, update the matching section here. If unsure whether a change is API-relevant, ask: *would a client's request or response change?* If yes, document it.

- **Base URL:** `http://<host>:<port>` — default `:8080` (`--port`, env `ATC_PORT`).
- **Content type:** all bodies are JSON (`Content-Type: application/json`).
- **IDs:** run ids are UUIDs; agent ids are free-form strings you choose.
- **Timezone:** timestamps are RFC 3339 in UTC.
- **Errors:** every failure uses the error envelope below.

## Error envelope

```json
{
  "error": {
    "type":    "agent_not_found",
    "message": "agent 'x' does not exist",
    "agent_id": "x"
  }
}
```

`agent_id` is omitted when the error is not tied to an agent. Error `type` values are stable (see the status table). A malformed JSON body always yields `400` with a generic message.

| HTTP | type               | when |
|------|--------------------|------|
| 400  | *(raw error string)* | bad/invalid JSON body |
| 401  | `invalid_signature`  | webhook: missing secret, or absent/failed HMAC |
| 404  | `agent_not_found`    | agent id does not exist |
| 404  | `run_not_found`      | run id does not exist |
| 409  | `agent_conflict`     | create an agent whose id already exists |
| 409  | `agent_disabled`     | invoke a disabled agent |
| 429  | `queue_full`         | all workers busy (see concurrency) |
| 500  | *(raw error string)* | internal/store error |

## Concurrency & backpressure

- The worker pool size is `max-conc` (default **4**, env `ATC_MAX_CONC`).
- The in-process job queue is buffered at **1024**.
- Invoking past that limit returns **429 `queue_full`** ("all workers busy"). Runs are **not** backfilled — a missed run is never retried.
- `StatusRunning` (`"running"`) is a **live-count** filter only; it is not persisted as a final state. A run's terminal status is set exactly once.

---

## Endpoints

### `GET /v1/health`

Liveness + lightweight readiness. Always `200`.

```json
{
  "status":  "ok",
  "agents":  3,
  "running": 1
}
```

### `GET /v1/stats`

Operational counters. `completed_today` and `cost_today_usd` aggregate runs since UTC midnight.

```json
{
  "running":           1,
  "queued":            2,
  "completed_today":   42,
  "cost_today_usd":    0.137
}
```

### `POST /v1/reload`

Re-reads the YAML config (if one was supplied at startup) and reconciles agents. No body required.

```json
{ "loaded": 2, "upserted": 2, "disabled": 0, "strict": true }
```

- `loaded` — agents declared in YAML.
- `upserted` — agents created or updated from YAML.
- `disabled` — in **strict** mode, YAML agents absent from the DB are disabled; `0` when not strict.
- `strict` — whether the running config is strict.

### `POST /v1/agents` — create or update

Create-or-update (upsert by `id`). Mirrors the YAML reconcile.

- **201 Created** when the id is new.
- **200 OK** when the id already exists.

Request body = an [`Agent`](#agent) object. `id` is required.

```bash
curl -X POST http://localhost:8080/v1/agents \
  -H 'content-type: application/json' \
  -d '{"id":"digest","name":"Digest","model":"anthropic/claude-sonnet-4-6",
       "max_runtime":"30s","max_rounds":5,"enabled":true,
       "permissions":{"net":[],"read":[],"write":[],"env":[]}}'
# -> 201 { ...agent fields... }
```

### `GET /v1/agents` — list (with live status)

Returns every agent, each **enriched** with live run status (see `AgentView`). Query filters:

| param | values | effect |
|-------|--------|--------|
| `enabled` | `true`/`1` | only enabled agents |
| `scheduled` | `true`/`1` | only agents with a `schedule` |

```json
[
  {
    "id": "digest",
    "name": "Digest",
    "...": "...",              // all Agent fields (see below)
    "running": 1,               // runs active right now
    "last_run": {"id":"<uuid>","status":"ok","started_at":"2026-...Z"}
  }
]
```

`last_run` is omitted when the agent has never run. See [`AgentView`](#agentview).

### `GET /v1/agents/{id}` — get one

Returns the [`Agent`](#agent). **404** if it does not exist.

### `PUT /v1/agents/{id}` — hot-patch

Updates an existing agent in place (id taken from the URL). **404** if missing.

```bash
curl -X PUT http://localhost:8080/v1/agents/digest \
  -H 'content-type: application/json' \
  -d '{"enabled": false}'
# -> 200 { ...updated agent... }
```

### `DELETE /v1/agents/{id}`

Deletes an agent and re-arms schedules. **204 No Content** on success; **404** if missing.

### `POST /v1/agents/{id}/invoke`

Enqueues a run and returns the reserved run id. **Asynchronous** — the run executes in the background.

- Request body: `{ "input": "<string>" }` (`input` optional; empty means the agent's own prompt/system prompt is used).
- **202 Accepted** → `{ "run_id": "<uuid>" }`.
- **409 `agent_disabled`** if the agent is disabled.
- **429 `queue_full`** if the queue is saturated.

```bash
curl -X POST http://localhost:8080/v1/agents/digest/invoke \
  -H 'content-type: application/json' -d '{"input":"summarize the inbox"}'
# -> 202 { "run_id": "44d79d2f-..." }
```

Follow up with `GET /v1/runs/{id}` (poll) or `GET /v1/runs/{id}/stream` (SSE).

### `POST /v1/webhooks/{id}` — external trigger

Triggers an agent from an external system. The body is authenticated with an **HMAC-SHA256** signature.

- **Auth:** header `X-ATC-Signature: <hex>`, computed over the **raw request bytes** keyed on the agent's `webhook_secret`.
- If the agent has **no** `webhook_secret`, or the signature is absent/invalid → **401 `invalid_signature`** (generic, so clients can't tell which agents accept webhooks).
- `input` is parsed from the JSON body and is optional.
- **202 Accepted** → `{ "run_id": "<uuid>" }`.

```bash
body=$(cat payload.json)
sig=$(printf '%s' "$body" | openssl dgst -sha256 -hmac "$SECRET" | awk '{print $2}')
curl -X POST http://localhost:8080/v1/webhooks/digest \
  -H 'content-type: application/json' \
  -H "X-ATC-Signature: $sig" \
  --data-binary "$body"
```

### `GET /v1/agents/{id}/runs` — list runs

Returns an agent's runs (newest first). Requires the agent to exist.

| param | type | effect |
|-------|------|--------|
| `status` | string | filter by run status |
| `since`  | date   | RFC 3339 or date-only cutoff |
| `limit`  | int    | max rows (default 100) |

```json
[ {"id":"<uuid>","agent_id":"digest","trigger":"http","status":"ok","cost_usd":0.002,"tokens_in":240,"tokens_out":95}, ... ]
```

### `GET /v1/runs/{id}` — get one run

Returns the [`Run`](#run). **404 `run_not_found`** if it does not exist.

### `GET /v1/runs/{id}/events` — list events

Returns the recorded event stream for a run. Requires the run to exist.

| param | type | effect |
|-------|------|--------|
| `after_seq` | int | return events with `seq` greater than this (for incremental pull) |

```json
[
  {"id":1,"run_id":"<uuid>","seq":1,"type":"text","data":"{...pi raw event...}"},
  {"id":2,"run_id":"<uuid>","seq":2,"type":"tool_call","data":"{...}"}
]
```

### `GET /v1/runs/{id}/stream` — SSE

Server-Sent Events. Catches up on recorded events, then streams new ones until the run ends or the client disconnects. Events are **deduped by `seq`** so nothing is lost or duplicated across the catch-up/subscribe boundary.

| param | type | effect |
|-------|------|--------|
| `after_seq` | int | resume after a given seq |

Headers set by the server: `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `Connection: keep-alive`, `X-Accel-Buffering: no`. A `: heartbeat` comment is emitted every 15s.

Wire format (one event per record):

```
event: text
data: {"id":1,"run_id":"...","seq":1,"type":"text","data":"..."}

```

Clients listen on the **`event:` name** (the `RunEvent.type`). The stream closes cleanly when the run reaches a terminal status or on `complete`/`error`.

---

## Data models

### Agent

The full agent definition. `provider` is optional (inferred from `model` when empty); `model_opts`, `permissions`, and `imports` are always present (possibly empty).

| field | type | notes |
|-------|------|-------|
| `id` | string | **(required)** unique agent id |
| `name` | string | human name |
| `description` | string | |
| `prompt` | string | agent instruction (becomes pi's system prompt) |
| `model` | string | e.g. `anthropic/claude-sonnet-4-6` |
| `provider` | string | explicit provider (`anthropic`/`openai`/`gemini`/`openrouter`); inferred from `model` when omitted |
| `model_opts` | object | `temperature`, `max_tokens`, `system` (see below) |
| `permissions` | object | `net`/`read`/`write`/`env` path lists (see below) |
| `imports` | map\<string,string> | resolved imports `{"mail": "file:///..."}` |
| `schedule` | object\|null | `cron` \| `interval` (+ optional scheduled `input`) |
| `webhook_secret` | string | secret for `POST /v1/webhooks/{id}` HMAC |
| `max_runtime` | string | duration (`30s`); container lifetime / kill timeout |
| `max_rounds` | int | max pi agent rounds |
| `enabled` | bool | |
| `source` | string | `"yaml"` \| `"api"` |
| `created_at` | string | RFC 3339 UTC |
| `updated_at` | string | RFC 3339 UTC |

#### ModelOpts

| field | type | notes |
|-------|------|-------|
| `temperature` | number\|null | |
| `max_tokens` | int\|null | |
| `system` | string\|null | explicit system prompt override |

#### Perms (Deno permission flags)

| field | type | maps to |
|-------|------|---------|
| `net` | string[] | `--allow-net=<csv>` |
| `read` | string[] | `--allow-read=<paths>` (relative to agent dir) |
| `write` | string[] | `--allow-write=<paths>` |
| `env` | string[] | `--allow-env=<csv>` |

An empty list means **no** permission in that category (deny-by-default).

#### Schedule

| field | type | notes |
|-------|------|-------|
| `cron` | string | cron expression |
| `interval` | string | interval ticker |
| `input` | string | input injected on each scheduled fire |

### AgentView

Returned by `GET /v1/agents`. It is the full [`Agent`](#agent) plus:

| field | type | notes |
|-------|------|-------|
| `running` | int | runs active right now |
| `last_run` | object\|absent | compact reference to the most recent run |

#### runRef

| field | type |
|-------|------|
| `id` | string |
| `status` | string |
| `started_at` | string\|absent |

### Run

One execution of an agent.

| field | type | notes |
|-------|------|-------|
| `id` | string | UUID |
| `agent_id` | string | |
| `trigger` | string | `"http"` \| `"webhook"` \| `"schedule"` |
| `input` | string | user/scheduled input (omitted if empty) |
| `status` | string | `pending` → `running` → one of `ok`\|`error`\|`timeout`\|`max_rounds` |
| `output` | string | final agent output (omitted if none) |
| `error` | string | error detail (omitted unless failed) |
| `tokens_in` | int | input tokens reported by the provider |
| `tokens_out` | int | output tokens reported by the provider |
| `cost_usd` | number | cumulative cost from the provider (0 if unreported) |
| `started_at` | string | RFC 3339 UTC (omitted if not started) |
| `ended_at` | string | RFC 3339 UTC (omitted if not ended) |
| `duration_ms` | int | wall-clock ms (omitted if not ended) |

### RunEvent

One entry in a run's event stream. `data` is a **JSON string** holding pi's raw event for that step.

| field | type | notes |
|-------|------|-------|
| `id` | int | row id |
| `run_id` | string | |
| `seq` | int | monotonic **per run**; used for SSE catch-up / dedup |
| `type` | string | one of the event types below |
| `data` | string | raw pi event JSON |

---

## Event types

`RunEvent.type` values (also the SSE `event:` name):

| type | meaning |
|------|---------|
| `text` | assistant text delta from pi (`message_update`) |
| `tool_call` | a tool invocation (e.g. the sandboxed Deno `run_code`) |
| `tool_result` | the tool's result |
| `complete` | the run finished successfully (`agent_settled`) |
| `error` | the run failed (pi `auto_retry_end` with `success:false`) |
| `missed` | a scheduled run was dropped (disabled, queue full, or server down) — never executed |

`text`, `tool_call`, `tool_result`, and `complete` are informational; `error` is terminal. `complete` and `error` both end the SSE stream.

## Run status lifecycle

```
pending ──▶ running* ──▶ ok
            │            └─▶ error
            │            └─▶ timeout
            └─▶ max_rounds
```

`running*` = zero or more live transitions while a worker executes the run. The **terminal** status is set exactly once by `settle`/`ensureTerminal` and is never overwritten. `pending` is the initial persisted state; `running` is only a live-count marker.

---

## Server configuration

`atc serve` wires the store, worker pool, scheduler, and HTTP API. All flags have env fallbacks.

| flag | env | default | meaning |
|------|-----|---------|---------|
| `--port` | `ATC_PORT` | `8080` | listen port |
| `--data-dir` | `ATC_DATA_DIR` | `~/.atc` | SQLite DB + agent workspaces + logs |
| `--config` | `ATC_CONFIG` | — | YAML config to load/reconcile |
| `--max-conc` | `ATC_MAX_CONC` | `4` | worker pool size |
| `--log-level` | `ATC_LOG_LEVEL` | `info` | |
| `--pi` | `ATC_PI_BINARY` | `pi` | pi executable path |
| `--deno` | `ATC_DENO_BINARY` | `deno` | Deno executable path |
| `--execution` | `ATC_EXECUTION` | `in-process` | `in-process` \| `container` |
| `--image` | `ATC_IMAGE` | — | base container image (container mode) |
| `--memory` | `ATC_MEMORY` | — | container memory limit |
| `--cpus` | `ATC_CPU` | — | container CPU limit |
| `--network` | `ATC_NETWORK` | `bridge` | container network mode |
| `--docker-binary` | `ATC_DOCKER_BINARY` | `docker` | docker executable path |

- **Provider keys** are read from ATC's **own process environment** (`os.Getenv`), never from the config file. Source them first: `set -a && . ./.env && set +a`.
- The DB lives at `<data-dir>/atc.db` (modernc SQLite, WAL).
- Structured logs (if `<data-dir>/logs` is writable) go to `<data-dir>/logs/*.jsonl`.
- Graceful shutdown drains the queue and waits for in-flight runs on SIGINT/SIGTERM (up to 30s).

---

## References

- **Architecture (control/execution planes, container runtime):** [`docs/architecture.md`](architecture.md)
- **pi 0.84.2 rpc protocol** that drives the event stream: `piadapter/protocol.go`
- **Route wiring:** `atc/http.go` (`Handler`)
- **Domain models:** `atc/agent.go`, `atc/store.go`, `atc/atc.go`
- **Error mapping:** `atc/errors.go`

---

> **Maintenance rule (same as the architecture diagram):** this spec is derived from the code above. When a route, field, status code, event type, or response shape changes, update the matching section. Prefer a concrete before/after (request or response example) over prose.
