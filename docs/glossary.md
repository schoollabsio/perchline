# Perchline Domain Glossary

This document is the vocabulary reference for Perchline's domain concepts. It uses
manufacturing and assembly-line terminology as its organizing metaphor: Perchline is
the **plant**, and everything it manages is organized the way a factory organizes
production.

> **RULE: keep this document in sync with the code.** When a domain concept is added,
> renamed, or given behavior, update the matching entry here and say so in the commit
> message. See `AGENTS.md`.

---

## 1. The ladder

| Level | Term | What it is | Manufacturing analogue |
|---|---|---|---|
| 0 | **Perchline** | The whole system — the plant. Single binary; hosts all lines. | The factory / plant |
| 1 | **Line** *(recursive)* | A group producing one **specific output** (which may be intermediate — e.g. "refined issues", not necessarily the end product). Members are **operators** and/or **child lines**. | Production line / cell (the line-vs-cell blur is a feature, not a bug) |
| 2 | **Operator** | The persistent entity: identity, prompt, model, permissions, schedule. The durable "role". Outlives its agents; delegates to other operators. Currently the `agents` table. | The operator (the durable worker/role) |
| 3 | **Run** | The work order — the contract under which labor is hired for one task. Trigger: `http` / `schedule` / `webhook` / `delegate`. Currently the `runs` table. | Work order |
| 4 | **Agent** | The primitive: the ephemeral `pi` instance spawned to execute a run (in-process sidecar or container). Spawns per run; never crosses the operator boundary. | Contract labor / the machine doing the job |

Reading an invocation through the metaphor: an **operator** is hired via a **run**
(a work order); the run spawns an **agent** (the ephemeral labor unit) to do the work;
the agent goes away when the run settles; the operator persists.

## 2. Line properties

A line is defined by:

- **Output** — a declared artifact type/contract (e.g. "refined issue", "test report",
  "merged PR"). The output need not be the end product; intermediate-output lines are
  normal (a brake-subassembly line builds brakes, not cars).
- **Lead** — the manager operator that coordinates the line's members: routes work,
  balances load, resolves blockers, owns the line's takt and bottlenecks.
- **Members** — operators and/or child lines (`parent_line_id` carries the hierarchy).
- **Quality gates** *(optional)* — inspection rules at the line's boundary.

Metrics roll up with the same rules at every level:

| Metric | Rule | Manufacturing source |
|---|---|---|
| Throughput | Parent = min of children (bottleneck semantics) | Bottleneck / takt |
| Yield | Parent = product of children's yields | Rolled throughput yield |
| First-pass yield | Outputs passing the line's quality gate | FPY |

## 3. Emergent and collapsed concepts

| Term | Status | Explanation |
|---|---|---|
| **Value stream** | Emergent, not an entity | A chain of sibling lines where one line's output feeds the next. Handoffs between them are the natural quality-gate points. No separate entity is needed — the value stream *is* the chain. |
| **Team** | Collapsed into Line | A leaf line (operators + Lead, no child lines) *is* a team. There is no separate concept and no graduation rule. |
| **Subline** | Dropped | Redundant under recursion — a child line is just a line with a `parent_line_id`. |

There is exactly **one** organizational entity: the line. The **Lead** role applies at
every depth — no separate "Team Lead" vs "Line Lead".

## 4. Design principle: levels must earn their existence

> **A level exists only if it carries behavior.** If a prospective grouping declares no
> output, no Lead, and no rules of its own, it is not a level — it is a tag or a
> membership list.

Consequences:

- **Nesting a line inside a line must also earn its place.** A child line is justified
  only when it has its own output contract and/or Lead/behavior. "A grouping of
  operators" with no distinct output is a line's membership list (or tags), not a
  nested line.
- **Cross-cutting grouping → tags, not nesting.** "Everything touching billing" has no
  output contract and no Lead — it is a label, not a bucket with behavior. Tags solve
  what nesting cannot.
- **If a rule ever needs its own level**, that is the signal the level should become a
  line (with the rule attached to it) — not a new abstract tier.
- This keeps the model honest at scale: hundreds of operators sit under a handful of
  real lines, each of which justifies itself by carrying behavior, and the tree stays
  shallow because empty nesting is never created.

## 5. Scale & navigation

The recursive model scales as a data model (a line is just `parent_id`). The concern at
enterprise scale — hundreds of operators — is about **navigation**, not structure.
Manufacturing solved this long ago, and not with org charts:

- **Hierarchy is for organization and delegation, not navigation.** Default views are
  flat and work-centric.
- **Work orders and visual management first.** The primary surface is the queue of work
  and status (what's happening, what's blocked) — the andon board — not the roster of
  workers.
- **Search and filters.** Operators are found by name/tag/status, like
  `kubectl get pods -A`. Drill-down into the line tree is one optional view, not the
  default way to find anything.
- **Labels/tags alongside the tree.** A tree expresses only containment; real orgs need
  cross-cutting groupings.
- **The interesting graph at scale is delegation/dependency, not containment.** "Who
  depends on whom", "where's the bottleneck", "what's blocked" are graph/dashboard
  views that work regardless of tree depth.

In practice the tree stays shallow (2–3 levels): a handful of domain lines at the top,
a long tail of leaf operators beneath them.

## 6. Supporting terms

| Term | Meaning in Perchline | Manufacturing source |
|---|---|---|
| **Delegate** | Operator-to-operator handoff (whitelisted via `delegate_targets`; within-line freely, cross-line via leads or explicit whitelist) | Inter-station handoff |
| **Andon** | Escalation / stop signal from an operator or line | Andon cord |
| **Line balancing** | A Lead redistributes work when an operator becomes the bottleneck | Line balancing |
| **Quality gate** | Inspection at a line boundary / handoff | Inspection between stages |
| **Buffer** | Queue of outputs awaiting the next line/stage | Buffer / stock bank |
| **Worker** *(code-only)* | Bounded goroutine execution slot (`perchline/worker.go`, `maxConc`) — **not** a domain term | — |

## 7. Conventions & rules

- **Cycles:** a line can never contain itself, transitively — a validation rule.
- **"Agent" is a bridge term:** external/API docs say *operator*; *agent* refers to the
  pi-process layer only. Mixed usage invites confusion about whether an agent is
  configured or spawned.
- **No schema change is required to adopt this vocabulary:** the `agents` table is
  conceptually the operator; the per-run pi sidecar/container is the agent. If
  operators later become first-class (teams referencing operators, leads as operators),
  that is when a real entity split happens — runs would carry `operator_id` and agents
  become purely runtime objects.
- **Worker collision:** keep `worker` in code as an implementation detail; if it
  confuses, rename internally later (e.g., "slot"/"lane").
