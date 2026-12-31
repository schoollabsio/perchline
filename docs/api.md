# Perchline HTTP API Specification

> **Keep this in sync.** This document is generated from `perchline/http.go`, `perchline/agent.go`, `perchline/store.go`, and `perchline/perchline.go`. When a route, field, status code, or response shape changes in code, update the matching section here. If unsure whether a change is API-relevant, ask: *would a client's request or response change?* If yes, document it.

- **Base URL:** `http://<host>:<port>` — default `:8080` (`--port`, env `PERCHLINE_PORT`).
- **Content type:** all bodies are JSON (`Content-Type: application/json`).
- **IDs:** run ids are UUIDs; operator ids are free-form strings you choose.
- **Timezone:** timestamps are RFC 3339 in UTC.
- **Errors:** every failure uses the error envelope below.

## Error envelope

```json
{
  "error": {
    "type":    "operator_not_found",
    "message": "operator 'x' does not exist",
    "operator_id": "x"
  }
}
```

`operator_id` is omitted when the error is not tied to an operator; `line_id`
is used instead for Line errors. Error `type` values are stable (see the status table). A malformed JSON body always yields `400` with a generic message.

| HTTP | type               | when |
|------|--------------------|------|
| 400  | *(raw error string)* | bad/invalid JSON body |
| 401  | `invalid_signature`  | webhook: missing secret, or absent/failed HMAC |
| 404  | `operator_not_found`    | operator id does not exist |
| 404  | `line_not_found`       | Line id does not exist or is soft-deleted |
| 404  | `run_not_found`      | run id does not exist |
| 409  | `operator_conflict`     | create an operator whose id already exists |
| 409  | `line_conflict`        | create a Line whose id already exists |
| 409  | `operator_disabled`     | invoke a disabled operator |
| 409  | `run_conflict`       | insert a run whose id is already in use (run ids are server-generated UUIDs, so this never happens through the API) |
| 409  | `run_terminal`       | stop a run that is already terminal |
| 429  | `queue_full`         | all workers busy (see concurrency) |
| 500  | *(raw error string)* | internal/store error |

## Identifiers

Operators and Lines are the two resources addressed by id, and they are held to one
rule: an id must be non-empty, must not contain a path separator (`/`), and must not
be a URL dot segment (`.` or `..`).

Every id is routed back on its own item route (`/v2/operators/{id}`,
`/v2/lines/{id}`). A slash id cannot be addressed because the server decodes `%2F`
before matching the route; a dot-segment id is normalized away by URL parsing
before the request is sent (`/lines/.` becomes `/lines/`, `/lines/..` becomes `/`),
so neither id could ever be reopened on its own item route. A write that breaks the
rule returns **400**, and the YAML config path enforces the same rule before it
writes a single row, so an id the API accepts is always an id the item routes can
address.

`deleted_at` is a server-managed marker: only the delete path sets it. A request body
that carries it is ignored, so a created row is always active and visible on the next
`GET` and on the listing.

## Concurrency & backpressure

- The worker pool size is `max-conc` (default **4**, env `PERCHLINE_MAX_CONC`).
- The in-process job queue is buffered at **1024**.
- Invoking past that limit returns **429 `queue_full`** ("all workers busy"). Runs are **not** backfilled — a missed run is never retried.
- `StatusRunning` (`"running"`) is a **live-count** filter only; it is not persisted as a final state. A run's terminal status is set exactly once.

---

## Endpoints

### `GET /v2/health`

Liveness + lightweight readiness. Always `200`.

```json
{
  "status":    "ok",
  "api_version": "v2",
  "operators":   3,
  "running":   1,
  "execution": "in-process"
}
```

`execution` is the effective execution mode (`in-process` or `container`), echoed back by the server (normalized from the configured value) so the UI can show the execution environment honestly.

### `GET /v2/stats`

Operational counters. `completed_today` and `cost_today_usd` aggregate runs since UTC midnight.

```json
{
  "running":           1,
  "queued":            2,
  "completed_today":   42,
  "cost_today_usd":    0.137
}
```

### `POST /v2/reload`

Rewrites the YAML snapshot from the store and re-arms schedules. The YAML file is
**not** reconciled back into the store — the store is the authoritative source and the
file is derived from it. No body required.

```json
{ "loaded": 2, "synced": true, "skipped": false }
```

- `loaded` — operators written to the snapshot (`<data-dir>/agents.yaml`).
- `synced` — whether the snapshot file was written.
- `skipped` — `true` when the write was refused (e.g. an operator carries resolved
  imports, which cannot be faithfully written back as keys). The reload still succeeds.

Soft-deleted operators are never resurrected by reload: they are excluded from the
snapshot and stay hidden.

### `POST /v2/operators` — create or update

Create-or-update (upsert by `id`). Mirrors the YAML reconcile.

- **201 Created** when the id is new.
- **200 OK** when the id already exists.

Request body = an [`Operator`](#operator) object. `id` is required (see
[Identifiers](#identifiers)). A body that carries `deleted_at` is ignored: the
stored row is always active.

`schedule` is validated up front when present: an invalid cron expression, an invalid or
zero/negative interval, or both set returns **400** and the operator is not created or
updated. An empty `schedule` object is normalized to no schedule.

`permissions.env` is validated the same way: every entry must be a valid env var name
(letters, digits and underscores, at most 127 characters — the rule the secrets routes
enforce), otherwise the write returns **400**.

**404** if the id already exists but is soft-deleted (see [`DELETE`](#delete-v2operatorsid)) —
create does not resurrect a deleted operator.

```bash
curl -X POST http://localhost:8080/v2/operators \
  -H 'content-type: application/json' \
  -d '{"id":"digest","name":"Digest","model":"anthropic/claude-sonnet-4-6",
       "max_runtime":"30s","max_rounds":5,"enabled":true,
       "permissions":{"net":[],"read":[],"write":[],"env":[]}}'
# -> 201 { ...operator fields... }
```

### `GET /v2/operators` — list (with live status)

Returns every operator, each **enriched** with live run status (see `OperatorView`).
Soft-deleted operators are excluded (the delete is a soft delete — see [`DELETE`](#delete-v2operatorsid)).
Query filters:

| param | values | effect |
|-------|--------|--------|
| `enabled` | `true`/`1` | only enabled operators |
| `scheduled` | `true`/`1` | only operators with a `schedule` |

```json
[
  {
    "id": "digest",
    "name": "Digest",
    "...": "...",              // all Operator fields (see below)
    "running": 1,               // runs active right now
    "last_run": {"id":"<uuid>","status":"ok","started_at":"2026-...Z"}
  }
]
```

`last_run` is omitted when the operator has never run. See [`OperatorView`](#operatorview).

### `GET /v2/operators/{id}` — get one

Returns the [`Operator`](#operator). **404** if it does not exist or is soft-deleted.

### `PUT /v2/operators/{id}` — hot-patch

Updates an existing operator in place (id taken from the URL). **404** if missing.

The body is a **partial** patch: any field present in the JSON body overwrites the
stored value (`enabled`, `prompt`, `model`, `name`, `description`, `provider`,
`max_runtime`, `max_rounds`, `model_opts`, `permissions`, `imports`, `schedule`,
`webhook_secret`); any field absent from the body is preserved unchanged.
`line_id` selects the operator's single optional organizational Line; an absent
`line_id` preserves membership, while explicit `null` or `""` clears it. A
Line id must reference an active Line.
`id`, `source`, `created_at` and `updated_at` are server-owned (`source` is always
`"api"` after a PUT, `updated_at` is re-stamped, `created_at` is preserved,
`id` comes from the URL). `webhook_secret` is accepted but never echoed in responses.

**`schedule` is special-cased:** an object sets the schedule (`{"cron": "..."}` or
`{"interval": "30s"}`; `input` is optional). An explicit `null` or an empty object
(`{}`) clears the schedule. Setting a schedule validates it — an invalid cron
expression, an invalid or zero/negative interval, or both cron and interval set
returns **400** and leaves the stored schedule untouched. An absent `schedule`
key preserves the stored value. A `permissions.env` entry that is not a valid env var
name (letters, digits and underscores, at most 127 characters) returns **400**.

```bash
curl -X PUT http://localhost:8080/v2/operators/digest \
  -H 'content-type: application/json' \
  -d '{"enabled": false}'
# -> 200 { ...updated operator... }

curl -X PUT http://localhost:8080/v2/operators/digest \
  -H 'content-type: application/json' \
  -d '{"schedule": {"interval": "1h", "input": "digest"}}'
# -> 200 { ...schedule set... }

curl -X PUT http://localhost:8080/v2/operators/digest \
  -H 'content-type: application/json' \
  -d '{"schedule": null}'
# -> 200 { ...schedule cleared... }
```

### `DELETE /v2/operators/{id}`

Soft-deletes an operator: the record (and its run history) survives in the store, but the
operator is **no longer visible via the API** — it is excluded from `GET /v2/operators` and
`GET /v2/runs`, and `GET`/`invoke`/`runs` for its id return **404** (runs of the deleted
operator are hidden too). The YAML snapshot excludes it as well, and reload never resurrects
it. Re-deleting returns **404**. **204 No Content** on success. Deleting an
operator also clears any Line that names it as `lead_operator_id`.

### `GET /v2/lines` — list organizational Lines

Returns active Lines as [`LineView`](#lineview) objects, sorted by id. Soft-deleted
Lines are omitted. The response is an empty array when none exist. Each view
includes the sorted `operator_ids` of direct members and `child_line_ids` of direct
children. Lines are metadata-only: this endpoint does not invoke, schedule, or
execute anything.

### `POST /v2/lines` — create a Line

Body is a [`Line`](#line) object; `id` is required (see
[Identifiers](#identifiers)). A body that carries `deleted_at` is ignored: the
stored row is always active. `output`, `lead_operator_id`,
and `parent_line_id` are optional. Direct members and children are derived from
operator `line_id` and Line parent references, so no members are required and an
empty Line is valid.
The parent and lead operator must reference active records. Parent cycles return
**400**. A duplicate id returns **409 `line_conflict`**. Success returns **201**
with the enriched Line view.

```bash
curl -X POST http://localhost:8080/v2/lines \
  -H 'content-type: application/json' \
  -d '{"id":"assembly","name":"Assembly","output":"assembled part"}'
# -> 201 { "id": "assembly", "operator_ids": [], "child_line_ids": [], ... }
```

### `GET /v2/lines/{id}` — get one Line

Returns the enriched [`LineView`](#lineview). Missing and soft-deleted ids return
**404 `line_not_found`**.

### `PUT /v2/lines/{id}` — hot-patch a Line

Updates `name`, `description`, `output`, `lead_operator_id`, and/or
`parent_line_id`; omitted fields are preserved. Explicit `null` clears `output`
or either optional reference; empty strings clear `output`, `lead_operator_id`,
and `parent_line_id`. `id`, timestamps, and membership are server-owned. Validation
failures return **400**, missing or deleted ids return **404**, and success returns
**200** with the enriched view. Re-parenting cannot create a cycle.

### `DELETE /v2/lines/{id}` — soft-delete a Line

Returns **204 No Content**. The row remains stored with `deleted_at`, but is hidden
from list/get and excluded from YAML snapshots. Direct operators become
unassigned, and direct child Lines are promoted to the deleted Line's parent.
Deleting an already deleted or unknown Line returns **404**. This changes only
organizational metadata; runs, schedules, and execution behavior are unchanged.

### `GET /v2/providers` — list the registry

Returns every custom provider in the shared registry, sorted by name, inside a `{"providers": [...]}` wrapper, as an array of [`Provider`](#provider-registry-view) views. Each view includes `in_use_by` — the ids of every operator whose `provider` (or inferred provider) names it (omitted when no operator references the provider).

### `POST /v2/providers` — create

Body: `{"name": "...", "base_url": "...", "api": "...", "auth_header": bool?, "api_key_env": "...", "models": [...]}`.

- **201 Created** → the [`Provider`](#provider-registry-view) view.
- **400** — validation failed (see [`Provider`](#provider-registry-view) for the rules): empty/unknown name, built-in name (`anthropic`/`openai`/`gemini`/`google`/`openrouter`), missing `base_url`, non-HTTP(S) `base_url`, unknown `api`, missing or invalid `api_key_env` (an env var name: letters, digits and underscores, at most 127 characters), empty `models`, model `id` missing, duplicate model id.
- **409** — the name already exists. The name is the identity of the entry — change a provider by patching it (`PUT`), never by re-creating it under the same name.

Names are lowercase `[a-z0-9._-]{1,64}`. A registry entry is indexed by name globally — any operator that names it in its `provider` field (or infers it from a model whose first path segment is the name) references it.

### `GET /v2/providers/{name}` — get one

**404** if missing → [`Provider`](#provider-registry-view) view.

### `PUT /v2/providers/{name}` — hot-patch

Body is a partial patch: any of `base_url`, `api`, `auth_header`, `api_key_env`, `models` may be present; absent keys preserve the stored value. `models` replaces the list wholesale when present.

- **200 OK** → the [`Provider`](#provider-registry-view) view.
- **400** — a patch leaves the entry invalid (e.g. an empty `models` list, or an `api_key_env` that is not a valid env var name).
- **404** — the provider does not exist.

### `DELETE /v2/providers/{name}` — delete

Deletes the entry. **404** if missing. **409 `provider_in_use`** while any operator still references it — the `message` lists the referencing operator ids, and per the [error envelope](#error-envelope) rule `operator_id` is omitted (the error is tied to a provider, not to an operator). Reassign or delete the operators first. **204 No Content** on success.

### `GET /v2/secrets` — list managed secrets

Returns the effective metadata for every secret Perchline manages: every provider's `api_key_env`, every operator's declared `Permissions.Env`, the built-in key env var for operators whose provider is a built-in, the four standard built-in provider keys (always listed), and any stored-but-unreferenced name. Sorted by name, wrapped in `{"secrets": [...]}`.

Each entry is a [`SecretMeta`](#secretmeta) — **never the value**. The environment value is present (`has_env`) only when Perchline's environment carried a value for the name at boot time; the manual override is present (`has_manual`) when a manual value is set.

### `PUT /v2/secrets/{name}` — set the manual override

Body: `{"value": "<secret>"}`. Sets (or overwrites) the manual override for the name. The manual value wins at resolution time — it overrides the environment-seeded value for operators.

- **200 OK** → the [`SecretMeta`](#secretmeta) for the name. **The value is never written back.**
- **400** — invalid name, or missing/empty `value`. A name is valid when it uses letters, digits and underscores, does not start with a digit, and is at most 127 characters. This is the one rule every write path that accepts an env var name enforces — the same rule `api_key_env` and `permissions.env` are held to.
- **500** — store error.

### `DELETE /v2/secrets/{name}` — clear the manual override

Clears the manual override. The environment-seeded value (if any) stays in place and takes back over. The row is deleted only when nothing else remains (no environment value). It is always idempotent — deleting an unset name still returns **200 OK** with the metadata view.

- **200 OK** → the [`SecretMeta`](#secretmeta) for the name.
- **400** — invalid name.
- **500** — store error.

### `POST /v2/operators/{id}/invoke`

Enqueues a run and returns the reserved run id. **Asynchronous** — the run executes in the background.

- Request body: `{ "input": "<string>" }` (`input` optional; empty means the operator's own prompt/system prompt is used).
- **202 Accepted** → `{ "run_id": "<uuid>" }`.
- **409 `operator_disabled`** if the operator is disabled.
- **429 `queue_full`** if the queue is saturated.

```bash
curl -X POST http://localhost:8080/v2/operators/digest/invoke \
  -H 'content-type: application/json' -d '{"input":"summarize the inbox"}'
# -> 202 { "run_id": "44d79d2f-..." }
```

Follow up with `GET /v2/runs/{id}` (poll) or `GET /v2/runs/{id}/stream` (SSE).

### `POST /v2/operators/{id}/delegate` — operator→operator trigger

Enqueues a run of the target operator **by another operator**. A delegating operator's `delegate` tool calls this route; the run is recorded with trigger `"delegate"`.

- Request body: `{ "input": "<string>" }` (`input` optional).
- **202 Accepted** → `{ "run_id": "<uuid>" }`.
- **400** if the operator is self-targeting, the target id is unknown, or the target is soft-deleted (the tool whitelist is enforced here as the authoritative check).
- **409 `operator_disabled`** if the operator is disabled.
- **429 `queue_full`** if the queue is saturated.

```bash
curl -X POST http://localhost:8080/v2/operators/digest/delegate \
  -H 'content-type: application/json' -d '{"input":"summarize the inbox"}'
# -> 202 { "run_id": "44d79d2f-..." }
```

The target operator must be listed in the caller's `delegate_targets` — that whitelist is passed to the caller's sandbox as `PERCHLINE_DELEGATE_TARGETS` and is enforced by the `delegate` tool in-process.

### `POST /v2/webhooks/{id}` — external trigger

Triggers an operator from an external system. The body is authenticated with an **HMAC-SHA256** signature.

- **Auth:** header `X-ATC-Signature: <hex>`, computed over the **raw request bytes** keyed on the operator's `webhook_secret`.
- If the operator has **no** `webhook_secret`, or the signature is absent/invalid → **401 `invalid_signature`** (generic, so clients can't tell which operators accept webhooks).
- `input` is parsed from the JSON body and is optional.
- **202 Accepted** → `{ "run_id": "<uuid>" }`.

```bash
body=$(cat payload.json)
sig=$(printf '%s' "$body" | openssl dgst -sha256 -hmac "$SECRET" | awk '{print $2}')
curl -X POST http://localhost:8080/v2/webhooks/digest \
  -H 'content-type: application/json' \
  -H "X-ATC-Signature: $sig" \
  --data-binary "$body"
```

### `GET /v2/operators/{id}/runs` — list runs

Returns an operator's runs (newest first). **404** if the operator is soft-deleted;
missing operators return an empty list.

| param | type | effect |
|-------|------|--------|
| `status` | string | filter by run status |
| `since`  | date   | RFC 3339 or date-only cutoff — keep runs started at or after this |
| `before` | date   | RFC 3339 or date-only cutoff — keep runs started strictly before this (use for lazy paging) |
| `limit`  | int    | max rows (default 100) |

```json
[ {"id":"<uuid>","operator_id":"digest","trigger":"http","status":"ok","cost_usd":0.002,"tokens_in":240,"tokens_out":95}, ... ]
```

### `GET /v2/runs` — list runs (all operators)

Returns the newest runs across all operators. Runs belonging to soft-deleted (or
missing) operators are excluded. Same filters as `GET /v2/operators/{id}/runs`, plus `operator`
(narrows to one operator's runs).

| param | type | effect |
|-------|------|--------|
| `operator` | string | filter by operator id |
| `status` | string | filter by run status |
| `since`  | date   | RFC 3339 or date-only cutoff — keep runs started at or after this |
| `before` | date   | RFC 3339 or date-only cutoff — keep runs started strictly before this (use for lazy paging) |
| `limit`  | int    | max rows (default 100) |

```json
[ {"id":"<uuid>","operator_id":"digest","trigger":"http","status":"ok","cost_usd":0.002,"tokens_in":240,"tokens_out":95}, ... ]
```

### `GET /v2/runs/{id}` — get one run

Returns the [`Run`](#run). **404 `run_not_found`** if it does not exist or its operator is
soft-deleted or missing.

### `POST /v2/runs/{id}/stop` — stop an in-flight run

Stops a pending or running run. **200** with the updated run (status `cancelled`); **404 `run_not_found`** if the run is unknown/hidden; **409 `run_terminal`** if the run is already terminal. While a run is in-flight, in-process execution kills pi; container mode kills the container (`docker kill`).

### `GET /v2/runs/{id}/events` — list events

Returns the recorded event stream for a run. Requires the run to exist.

| param | type | effect |
|-------|------|--------|
| `after_seq` | int | return events with `seq` greater than this (for incremental pull) |

```json
[
  {"id":1,"run_id":"<uuid>","seq":1,"type":"text","data":"{...pi raw event...}","created_at":"2026-01-01T00:00:00Z"},
  {"id":2,"run_id":"<uuid>","seq":2,"type":"tool_call","data":"{...}","created_at":"2026-01-01T00:00:01Z"}
]
```

### `GET /v2/runs/{id}/session.jsonl` — full session export

Downloads the run's full pi session as newline-delimited JSON (`application/x-ndjson`),
served with `Content-Disposition: attachment; filename="<id>.session.jsonl"`.

The first line is a run summary (`{"type":"run","data":{...Run...}}`); every subsequent
line is one recorded event (`{"seq":N,"type":"...","data":<parsed object>}`). **404
`run_not_found`** if the run is unknown/hidden.

### `GET /v2/runs/{id}/stream` — SSE

Server-Sent Events. Catches up on recorded events, then streams new ones until the run ends or the client disconnects. Events are **deduped by `seq`** so nothing is lost or duplicated across the catch-up/subscribe boundary.

| param | type | effect |
|-------|------|--------|
| `after_seq` | int | resume after a given seq |

Headers set by the server: `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `Connection: keep-alive`, `X-Accel-Buffering: no`. A `: heartbeat` comment is emitted every 15s.

Wire format (one event per record):

```
event: text
data: {"id":1,"run_id":"...","seq":1,"type":"text","data":"...","created_at":"2026-01-01T00:00:00Z"}

```

Clients listen on the **`event:` name** (the `RunEvent.type`). The stream closes cleanly when the run reaches a terminal status or on `complete`/`error`.

### `GET /v2/chat` — read the chat history

Returns the persisted single chat history: `{messages, summary, provider, model, proposals}`.
`summary` holds the compacted summary of older turns once compaction kicks in (see below). `proposals` lists the staged mutation proposals (see below); absent/empty array is normal.

### `POST /v2/chat/message` — send a message (SSE)

Body: `{provider, model, content, page}`. Streams Server-Sent Events over `text/event-stream`:

- `event: start` — `{provider, model}`
- `event: tool` — `{id, name, description, result?}` — a read-only or propose-* tool executed
- `event: proposal` — `{id, kind, target, description, body, created_at, status, error?}` — a mutation was staged, not applied
- `event: compacted` — `{summary, messages_before, messages_after}` — older turns were folded into `history.summary`; the verbatim tail is kept
- `event: message` — `{content, tool_calls, tool_results}` — the assistant's final reply for the turn
- `event: done` — `{provider, model}`
- `event: error` — `{message}`

`content` is required. `page` is optional `{route, path, entity}` page context injected into the system prompt. Only **openai-compatible** `/chat/completions` providers are wired for the chat loop today (see §Known limits). Secret values are never read by the assistant — only presence metadata.

### `POST /v2/chat/reset` — clear the history

Wipes `chat.json` (messages and proposals) and returns the empty history.

### `POST /v2/chat/approve` — apply or reject a staged proposal

Body: `{proposal_id, action: "apply" | "reject"}`. The proposal must be `pending` — re-approving an already-terminal proposal is idempotent (returns the current state without re-applying). Apply executes the mutation through the same validation and side-effects as the equivalent `/v2` HTTP route (operator create/update/delete, provider create/update/delete); a failure leaves the proposal in `failed` status with the error message. Reject marks the proposal `rejected`. Returns the proposal (plus `result` on a successful apply). Unknown proposals return 404.

### Proposal (staged mutation)

| field | type | notes |
|-------|------|-------|
| `id` | string | `prop_` + 8 hex chars |
| `kind` | string | `operator_create` / `operator_update` / `operator_delete` / `provider_create` / `provider_update` / `provider_delete`. Proposals saved by an older version may carry the legacy `agent_create` / `agent_update` / `agent_delete` kinds; these are mapped to the `operator_*` equivalents when the history is loaded, so pre-upgrade pending proposals can still be approved. |
| `target` | string | operator/provider id the proposal targets |
| `description` | string | short human summary |
| `body` | object | the full change payload (never a secret value) |
| `created_at` | string | RFC 3339 |
| `status` | string | `pending` / `applied` / `rejected` / `failed` |
| `error` | string | set on `failed` apply |

---

## Data models

### Operator

The full operator definition. `provider` is optional (inferred from `model` when empty); `model_opts`, `permissions`, and `imports` are always present (possibly empty). `webhook_secret` is **never returned** — it is server-only state. `provider` names a built-in (`anthropic`/`openai`/`gemini`/`google`/`openrouter`) or a custom provider in the shared registry (see below).

| field | type | notes |
|-------|------|-------|
| `id` | string | **(required)** unique operator id |
| `name` | string | human name |
| `description` | string | |
| `prompt` | string | operator instruction (becomes pi's system prompt) |
| `model` | string | e.g. `anthropic/claude-sonnet-4-6` |
| `provider` | string | explicit provider (`anthropic`/`openai`/`gemini`/`google`/`openrouter` or a custom provider name from the registry); inferred from `model` when omitted |
| `model_opts` | object | `temperature`, `max_tokens`, `system` (see below) |
| `permissions` | object | `net`/`read`/`write`/`env` path lists (see below) |
| `imports` | map\<string,string> | resolved imports `{"mail": "file:///..."}` |
| `delegate_targets` | string[] | ids of operators this operator may call via the `delegate` tool (empty or absent = no delegation) |
| `line_id` | string | single optional organizational Line membership; `""` means unassigned. Membership does not affect invocation, scheduling, or execution |
| `schedule` | object\|null | `cron` \| `interval` (+ optional scheduled `input`) |
| `webhook_secret` | string | secret for `POST /v2/webhooks/{id}` HMAC — **never returned** (redacted from all operator responses) |
| `max_runtime` | string | duration (`30s`); container lifetime / kill timeout |
| `max_rounds` | int | max pi agent rounds |
| `enabled` | bool | |
| `source` | string | `"yaml"` \| `"api"` |
| `created_at` | string | RFC 3339 UTC |
| `updated_at` | string | RFC 3339 UTC |
| `deleted_at` | string\|null | set when the operator has been soft-deleted (see `DELETE`); absent otherwise |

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
| `env` | string[] | `--allow-env=<csv>`; each entry must be a valid env var name (letters, digits and underscores, at most 127 characters) |

An empty list means **no** permission in that category (deny-by-default).

#### Schedule

| field | type | notes |
|-------|------|-------|
| `cron` | string | cron expression |
| `interval` | string | interval ticker |
| `input` | string | input injected on each scheduled fire |

#### Built-ins vs custom providers

The built-in providers (`anthropic`, `openai`, `gemini`, `google`, `openrouter`) are resolved by Perchline from its own environment (`ANTHROPIC_API_KEY` / `OPENAI_API_KEY` / `GEMINI_API_KEY` / `OPENROUTER_API_KEY`; `google` is an alias of `gemini`, so both read `GEMINI_API_KEY`). The catalog is single-sourced in `perchline/providers.go` (mirrored for the UI in `frontend/src/lib/providers.ts`). Any other name must be a **custom provider defined in the shared registry** (see the `/v2/providers` endpoints above). Perchline renders the entry into pi's per-agent `models.json` (at `<agent-dir>/.pi/agent/models.json`), with the file-based `apiKey` written as a `$ENV_VAR` reference — never the literal value.

| field | type | notes |
|-------|------|-------|
| `base_url` | string | **(required)** HTTP/HTTPS base URL, e.g. `http://titan/radiance/v1` |
| `api` | string | **(required)** pi API kind: `openai-completions` (most compatible), `openai-responses`, `anthropic-messages`, `google-generative-ai` |
| `auth_header` | bool | `true` sends `Authorization: Bearer <key>` (the common case for OpenAI-compatible endpoints); default false |
| `api_key_env` | string | **(required)** environment-variable **name** whose value Perchline passes to the runner as `Authorization: Bearer`. The **value is never stored in the config, the API, or the generated `models.json`** — pi resolves `$NAME` at launch time from the Perchline process environment (e.g. `RADIANCE_API_KEY` in `.env`). An empty/missing `api_key_env` fails validation |
| `models` | array | **(required)** non-empty; each entry is `{id, name?, reasoning?, context_window?, max_tokens?}`; the operator's `model` must be one of the entries |

Provider keys are passed to the execution plane as their own environment variables (the key named by `api_key_env` is injected alongside the built-in provider key for the `provider` field). They do **not** flow through `permissions.env` — that flag is for the sandboxed Deno `run_code` tool only.

Custom providers never appear in `permissions`/`imports`/`webhook_secret` — there is deliberately no secret in the config. `webhook_secret` is the only value that is never echoed.

### Provider (registry view)

Returned by the `/v2/providers` endpoints. The `models` array is the full catalog; `in_use_by` lists the ids of every operator whose provider (explicit or inferred) is this provider — operators are listed even when the provider is referenced by inference (e.g. `provider: ""` + model `acme/big-model`).

| field | type | notes |
|-------|------|-------|
| `name` | string | the registry key (lowercase `[a-z0-9._-]{1,64}`) |
| `base_url` | string | |
| `api` | string | |
| `auth_header` | bool | |
| `api_key_env` | string | the env var **name** (never the value) |
| `models` | array | as above |
| `in_use_by` | string[] | operator ids referencing this provider (omitted when none) |

Provider keys are read from Perchline's **own process environment** at launch; the registry itself is never required to carry the key value.

### SecretMeta

One managed secret, WITHOUT the value. Values are never returned by any route — once set, a manual override can only be replaced or cleared (reset).

```json
{
  "name": "RADIANCE_API_KEY",
  "has_env": true,
  "has_manual": false,
  "updated_at": "2026-12-12T01:06:17.218741Z"
}
```

- `has_env` — Perchline's environment carried a value for this name at boot; it is the default for operators.
- `has_manual` — a manually-entered value is set (overrides the environment).
- `updated_at` — last time the row was touched. Absent values are shown as the zero time.

### Line

An organizational grouping of operators and/or child Lines. This MVP is metadata-only:
Lines do not own invocation, schedules, runs, agents, quality gates, buffers, Andon,
or metrics. `output` is a human-readable description/contract, not a structured artifact
schema. Empty Lines are valid; `output` and `lead_operator_id` are optional.

| field | type | notes |
|-------|------|-------|
| `id` | string | **(required)** unique Line id |
| `name` | string | human name |
| `description` | string | organizational description |
| `output` | string | optional descriptive output contract |
| `lead_operator_id` | string | optional active operator id; no orchestration is performed |
| `parent_line_id` | string\|null | optional active parent Line; cycles are rejected |
| `created_at` | string | RFC 3339 UTC |
| `updated_at` | string | RFC 3339 UTC |
| `deleted_at` | string\|null | soft-deletion marker; omitted while active |

### LineView

Returned by Line list/get/create/update. It contains all [`Line`](#line) fields plus:

| field | type | notes |
|-------|------|-------|
| `operator_ids` | string[] | sorted ids of direct operator members (empty array when none) |
| `child_line_ids` | string[] | sorted ids of direct child Lines (empty array when none) |

Deleting a Line soft-deletes its row, detaches its direct operators, and promotes
its direct children to the deleted Line's parent. Line membership is not a runtime
dependency: existing runs and schedules continue normally.

### OperatorView

Returned by `GET /v2/operators`. It is the full [`Operator`](#operator) plus:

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

One execution of an operator.

| field | type | notes |
|-------|------|-------|
| `id` | string | UUID |
| `operator_id` | string | |
| `trigger` | string | `"http"` \| `"webhook"` \| `"schedule"` \| `"delegate"` |
| `input` | string | user/scheduled input (omitted if empty) |
| `status` | string | `pending` → `running` → one of `ok`\|`error`\|`timeout`\|`max_rounds`\|`cancelled` |
| `output` | string | final operator output (omitted if none) |
| `error` | string | error detail (omitted unless failed) |
| `tokens_in` | int | input tokens reported by the provider |
| `tokens_out` | int | output tokens reported by the provider |
| `cost_usd` | number | cumulative cost from the provider (0 if unreported) |
| `started_at` | string | RFC 3339 UTC (omitted if not started) |
| `ended_at` | string | RFC 3339 UTC (omitted if not ended) |
| `duration_ms` | int | wall-clock ms (omitted if not ended) |
| `container_id` | string | docker container id this run drove (container mode; omitted while unset). Set right after the container is created and cleared by the reaper once the run is terminal |

### RunEvent

One entry in a run's event stream. `data` is a **JSON string** holding pi's raw event for that step.

| field | type | notes |
|-------|------|-------|
| `id` | int | row id |
| `run_id` | string | |
| `seq` | int | monotonic **per run**; used for SSE catch-up / dedup |
| `type` | string | one of the event types below |
| `data` | string | raw pi event JSON |
| `created_at` | string | RFC 3339 UTC, stamped when the event was recorded; **omitted for events recorded before this field existed** (older rows stay NULL) |

---

## Event types

`RunEvent.type` values (also the SSE `event:` name):

| type | meaning |
|------|---------|
| `text` | assistant text delta from pi (`message_update`) |
| `tool_call` | a tool invocation (e.g. the sandboxed Deno `run_code`); `data` carries the complete `{"toolCall":{"id","name","arguments"}}` emitted once at `toolcall_end` |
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
            │            └─▶ max_rounds
            └─▶ cancelled  (explicit stop, pending or running)
```

`running*` = zero or more live transitions while a worker executes the run. The **terminal** status is set exactly once by `settle`/`ensureTerminal` and is never overwritten. `pending` is the initial persisted state; `running` is only a live-count marker. `cancelled` is set explicitly via `POST /v2/runs/{id}/stop` (or, later, `ensureTerminal` for an interrupted container).

---

## Server configuration

`perchline serve` wires the store, worker pool, scheduler, and HTTP API. All flags have env fallbacks.

| flag | env | default | meaning |
|------|-----|---------|---------|
| `--port` | `PERCHLINE_PORT` | `8080` | listen port |
| `--bind` | `PERCHLINE_BIND` | `:` | interface to bind to. `:` / empty = all interfaces (default); e.g. `127.0.0.1` = loopback only |
| `--data-dir` | `PERCHLINE_DATA_DIR` | `~/.perchline` | SQLite DB + operator workspaces + logs |
| `--config` | `PERCHLINE_CONFIG` | `<data-dir>/agents.yaml` | YAML config: init source only (see below). When the flag is unset, Perchline defaults to the data dir's canonical `agents.yaml` when one is present |
| `--max-conc` | `PERCHLINE_MAX_CONC` | `4` | worker pool size |
| `--log-level` | `PERCHLINE_LOG_LEVEL` | `info` | |
| `--pi` | `PERCHLINE_PI_BINARY` | `pi` | pi executable path |
| `--deno` | `PERCHLINE_DENO_BINARY` | `deno` | Deno executable path |
| `--execution` | `PERCHLINE_EXECUTION` | `in-process` | `in-process` \| `container` |
| `--image` | `PERCHLINE_IMAGE` | — | base container image (container mode) |
| `--memory` | `PERCHLINE_MEMORY` | — | container memory limit |
| `--cpus` | `PERCHLINE_CPU` | — | container CPU limit |
| `--network` | `PERCHLINE_NETWORK` | `bridge` | container network mode |
| `--docker-binary` | `PERCHLINE_DOCKER_BINARY` | `docker` | docker executable path |
| `--dev` | `PERCHLINE_DEV` | `false` | serve the dev-only component library at `/components` |

- **Provider keys** are read from Perchline's **own process environment** (`os.Getenv`), never from the config file. Source them first: `set -a && . ./.env && set +a`. At boot, named env values are seeded into the shared secret store (`SeedSecrets` — [`Secrets`](#secretmeta), one-way); a manual override set through the Secrets tab wins over the seeded value.
- The DB lives at `<data-dir>/perchline.db` (modernc SQLite, WAL).
- **YAML lifecycle.** The YAML file is the **init source**, never a live reconcile source:
  - At boot, if the store holds no operators or Lines, Perchline seeds the store from the file
    (`--config`/`PERCHLINE_CONFIG` wins; otherwise the data dir's canonical `agents.yaml`
    when one exists). On a non-empty store the file is ignored entirely. The file
    may contain a top-level `lines:` array and a top-level `providers:` section holding
    the shared custom-provider registry. Operators reference registry entries by name;
    their optional `line_id` and each Line's optional `parent_line_id`/`lead_operator_id`
    form the organizational graph. Unknown references, duplicate Line ids, and parent
    cycles are rejected before seeding; forward references within the YAML are allowed.
    Inline `providers:` blocks on operators are rejected on load (migrate them to the
    top-level section).
  - After every create/update/delete through the API, including Line mutations, Perchline rewrites
    `<data-dir>/agents.yaml` from the store (atomically, `0600` — the file carries
    webhook secrets). It is a snapshot of the store, never the other way around,
    and it includes the registry and active Lines (with operators' `line_id`).
  - The file is a fully-resolved document: every field is explicit, so no
    `defaults`/`libraries` section is needed. Operators carrying resolved `imports`
    cannot be faithfully written back and abort the snapshot write (a warning is
    logged; the mutation still succeeds).
- Structured logs (if `<data-dir>/logs` is writable) go to `<data-dir>/logs/*.jsonl`.
- Graceful shutdown drains the queue and waits for in-flight runs on SIGINT/SIGTERM (up to 30s).

---

## Frontend (embedded SPA)

The Go binary serves the static React SPA built under `frontend/` and embedded via `//go:embed` (`perchline/ui.go`).

| path | behavior |
|------|----------|
| `/` | SPA `index.html` (`no-cache`) |
| `/components`, `/components/*` | dev-only component library — served only with `perchline serve --dev` / `PERCHLINE_DEV=1`, else `404` |
| `/assets/*` | immutable hashed build assets (long-cache `immutable` header) |
| anything else | SPA fallback — `index.html` (the client-side router handles the route) |
| `/v2/*` and retired `/v1/*` unknown paths | plain `404` (never the SPA) |

`frontend/dist` is committed, so a fresh checkout builds and serves the UI with a plain `go build`. Re-run `npm run build` after changing the UI.

Development: `npm run dev` in `frontend/` starts the Vite dev server on `:5173` with `/v2` proxied to the Go backend on `:8080`; it inherently serves `/components` (the dev gate is a Go-side control, not a Vite one).

---

## References

- **Architecture (control/execution planes, container runtime):** [`docs/architecture.md`](architecture.md)
- **pi 0.84.2 rpc protocol** that drives the event stream: `piadapter/protocol.go`
- **Route wiring:** `perchline/http.go` (`Handler`) · UI serving: `perchline/ui.go`
- **Frontend build:** `frontend/` (React + Vite + Tailwind 4, see `frontend/README.md`)
- **Domain models:** `perchline/agent.go`, `perchline/store.go`, `perchline/perchline.go`
- **Error mapping:** `perchline/errors.go`

---

> **Maintenance rule (same as the architecture diagram):** this spec is derived from the code above. When a route, field, status code, event type, or response shape changes, update the matching section. Prefer a concrete before/after (request or response example) over prose.
