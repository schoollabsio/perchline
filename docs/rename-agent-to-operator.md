# Rename "agent" → "operator" — status

Branch: `rename/agent-to-operator` (off `main`)

Plain-language summary of what is done, what is left, and the rules that keep
the rename safe.

---

## The rule we are following

The rename is a **semantic split**, not a blind find-and-replace. There are two
different things that are both currently called "agent":

- **The configured entity** — identity, prompt, model, permissions, schedule.
  This is what the glossary calls an **Operator**. → becomes "operator".
- **The pi instance** — the ephemeral runtime that actually does the work.
  This stays **agent**.

On top of that, four kinds of text are treated differently:

| Layer | What it is | When it changes |
|---|---|---|
| Human-readable copy | headings, labels, buttons, messages, prompts, log lines | **Stage 1** (done) |
| Machine-readable contract | error `type` values, JSON field names, route paths, tool names, query params | **Stage 2** (now) |
| Identifiers | Go/TS type names, file names, comments, test fixtures | **Stage 3** |
| Storage / config / on-disk | DB tables, YAML keys, data-dir paths | **Stage 4** |

A copy string that **names a JSON field must track the real field name**. If we
write "operator_id" in a tool description while the API still returns
`agent_id`, we mislead the model. So field-name references inside copy move
*with* the field in Stage 2, not before.

---

## Done

### Branch + docs (committed)

- `b5e9b94` — "Add domain glossary and cross-reference it from the agent docs"
  - `docs/glossary.md` (new, ~126 lines)
  - `AGENTS.md` (+10) — cross-reference to the glossary
  - `docs/architecture.md` (+3)

### Stage 1 — backend copy (applied, tree green)

| File | Edits | What changed |
|---|---|---|
| `errors.go` | 4 | message text only: "operator '…' does not exist", "…is disabled", "…already exists", "provider '…' is referenced by one or more operators" |
| `chat.go` | 16 | system prompt, tool descriptions, tool-result text, compaction prompt |
| `chat_mutate.go` | 11 | "operator id is required", "operator %q has been deleted", create/update/delete prompts |
| `mutations.go` | 2 | "operator id is required", "provider %q is referenced by %d operator(s)" |
| `scheduler.go` | 3 | log lines: "…missed: operator soft-deleted", "…missed: operator disabled", "list operators" |
| `snapshot.go` | 1 | "operator %q carries %d resolved import(s)…" |
| `config.go` | 1 | "operator(s) %s carry inline providers…" |
| `worker.go` | 1 | run error "operator disabled" |
| `http.go` | 1 | "operator %q cannot delegate to itself" |

**Self-inflicted bug caught and fixed:** the `list_runs` description in
`chat.go` had been changed to enumerate an `operator_id` field, but the real
field is still `agent_id`. Reverted to "List recent runs (id, agent_id,
trigger, status, started_at)."

**Verification:** `go build ./...` → exit 0, `go vet ./...` → exit 0.

### Stage 1 — frontend copy (applied, tree green)

Human-readable text only. Type names (`AgentView`), API methods (`api.agents()`),
CSS classes (`agents-head`), and route paths (`/agents`) stay for Stages 2–3.

**Pages**

- `Agents.tsx` — heading "Operators", "{n} operator(s) · effective config",
  "+ Add operator", "loading operators…", "no operators configured"
- `AgentDetail.tsx` — "← Back to operators", "loading operator…", kicker
  "Operator", switch label "Enable operator", delete confirm "Delete operator
  …? The operator stays in the store…", fallback name 'Operator'
- `RunDetail.tsx` — fact-strip label "Operator"
- `Providers.tsx` — "No custom providers — operators reference built-ins…"
- `ProviderDetail.tsx` — confirm "Operators referencing it will fail to launch.",
  "In use by operators"
- `Secrets.tsx` — "…used by operators by default…"
- `SecretDetail.tsx` — "…Operators see this secret only if they declare it…",
  referenced-by count "{n} operator(s)"
- `Components.tsx` — demo copy ("+ Invoke operator", "3 operators delegated",
  "Operator name", "the operator's posture", "passed to the operator"). The
  typography specimens are left as-is — they demo font metrics and include the
  pi event name "agent settled".
- `Inspector.tsx` — verified: no hardcoded agent copy (it only renders the
  agent's name from data)

**Components**

- `AgentForm.tsx` — placeholders "my-operator", "other-operator, another-agent";
  help "Comma-separated operator ids this operator may call via the delegate tool…"
- `TriggerPill.tsx` — "operator → operator", "delegate — invoked by another operator"
- `SecretForm.tsx` — "Operators see it only if they declare it…"
- `ChatDrawer.tsx` — "Ask me anything about the app — operators, providers,
  secrets, runs…", placeholder "Ask about operators, config, runs…"
- `SessionCard.tsx` — "(operator prompt)"
- `Topbar.tsx` — tab "Operators"
- `SendMessageDialog.tsx` — "Invoke an operator", label "Operator",
  "loading operators…", placeholder "Message for the operator — it becomes the
  run's input."
- `ProviderForm.tsx` — "what operators pass as their model field"
- `AgentsGrid.tsx`, `ProvidersGrid.tsx`, `SecretsGrid.tsx`, `SecretsList.tsx`,
  `StatusDot.tsx`, `Badge.tsx`, `EventRow.tsx`, `Toggle.tsx`, `GhostButton.tsx`,
  `library/*` — verified: no user-facing agent copy (identifiers, comments, CSS
  classes only)

**lib + shell**

- `lib/events.ts`, `lib/session.ts` — trigger label "operator → operator",
  detail "(operator prompt)"
- `lib/agents.ts` — comments only (internal, Stage 3), unchanged
- `index.html` — title "Perchline — control surface for operators"

**Verification:** `go build ./...` → exit 0, `go vet ./...` → exit 0,
`go test -race ./...` → ok, `npm run build` (tsc --noEmit + vite build) → exit 0.

### Left untouched on purpose (Stage 1 rules)

- Error **type** strings `agent_not_found` / `agent_disabled` / `agent_conflict`
  and the `agent_id` JSON field (Stage 2).
- Go identifiers `agentID`, `AgentID`, `ListAgents`, etc. (Stage 3).
- On-disk paths `<dataDir>/agents/<id>/` and `agents.yaml` (Stage 4).
- pi protocol strings (`agent_settled`, `message_update`,
  `PI_CODING_AGENT_DIR`, `.pi/agent/`) — never change.

---

## Remaining work

### Stage 2 — machine-readable contract (completed)

- The public API is now **`v2`**: routes use `/v2`, and health reports
  `api_version: "v2"` plus `operators`. Old `/v1` routes and `/agents` aliases
  are not registered; retired API URLs return plain 404s.
- Error `type` values are `operator_not_found`, `operator_disabled`, and
  `operator_conflict`; run and error JSON use `operator_id` only.
- Operator resources are `/v2/operators` (+ `/{id}`, `/{id}/invoke`,
  `/{id}/delegate`), and run filtering uses `?operator=`.
- Chat tools and proposal kinds use `list_operators`, `get_operator`, and
  `propose_operator_*`; create proposals carry an `operator` object.
- The sandbox `RunSpec` JSON is `{operator, run}`, and `tools/delegate.ts`
  accepts `operator_id` / `input`.
- `docs/api.md`, `docs/architecture.md`, frontend consumers, and contract tests
  were updated together.

### Stage 3 — identifiers, comments, test fixtures

- Go: `Agent`→`Operator`, `AgentDef`→`OperatorDef`, `AgentDefaults`,
  `AgentDefFrom`, `ConfigFromAgents`, `GetAgent`/`ListAgents`/…,
  `AgentID`/`agentID`, `ErrAgent…`→`ErrOperator…`, `AgentDir`,
  `SyncAgentsFile`
- Frontend: type names (`AgentView`), file names (`agents.ts`, `Agents.tsx`,
  `AgentForm.tsx`, `AgentsGrid.tsx`, `AgentDetail.tsx`), API methods
  (`api.agents()`, `api.agent()`)
- Test fixtures: `chat_mutate_test.go`, `config_test.go`, `container_test.go`
  ("agent_create", "Create agent seeded", "agent_id", `t.Fatalf` messages)

### Stage 4 — storage, config, on-disk paths

- SQLite: `agents` table → `operators`, `agent_id` column → `operator_id`
  (with a migration)
- YAML: top-level `agents:` key → `operators:`
- On-disk: `<dataDir>/agents/<id>/` and `agents.yaml` (user-visible)

---

## Never change (pi's external contract)

- pi protocol event strings in `piadapter/protocol.go`: `message_update`,
  `tool_execution_start|update|end`, `agent_settled`, Go constant
  `EventAgentSettled`
- pi env var `PI_CODING_AGENT_DIR`
- pi config layout `.pi/agent/models.json`
- npm package `@earendil-works/pi-coding-agent`

---

## Verification checklist (per stage)

- [x] `go build ./...`
- [x] `go vet ./...`
- [x] `go test -race ./...`
- [x] frontend typecheck / build
- [ ] commit per stage, message notes the domain-term change
- [x] `docs/api.md` + `docs/glossary.md` kept in sync (repo rule)
- [x] Stage 2 verification: `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...`, and frontend `npm run build`
