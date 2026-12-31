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
| 1 | **Line** *(recursive)* | An organizational group of **operators** and/or **child lines**. In the current MVP it is metadata only; a future behavioral Line may produce one **specific output** (including an intermediate output). | Production line / cell (the line-vs-cell blur is a feature, not a bug) |
| 2 | **Operator** | The persistent entity: identity, prompt, model, permissions, schedule. The durable "role". Outlives its agents; delegates to other operators. Currently the `agents` table. | The operator (the durable worker/role) |
| 3 | **Run** | The work order — the contract under which labor is hired for one task. Trigger: `http` / `schedule` / `webhook` / `delegate`. Currently the `runs` table. | Work order |
| 4 | **Agent** | The primitive: the ephemeral `pi` instance spawned to execute a run (in-process sidecar or container). Spawns per run; never crosses the operator boundary. | Contract labor / the machine doing the job |

Reading an invocation through the metaphor: an **operator** is hired via a **run**
(a work order); the run spawns an **agent** (the ephemeral labor unit) to do the work;
the agent goes away when the run settles; the operator persists.

## 2. Line properties

The current organizational MVP stores these properties, but does not give Lines
runtime behavior:

- **Output** *(optional)* — a human-readable descriptive string/contract (e.g.
  "refined issue" or "test report"). It is not a structured artifact schema and no
  output artifact is stored by the Line itself. Intermediate outputs are normal in
  the future behavioral model (a brake-subassembly line builds brakes, not cars).
- **Lead** *(optional)* — an operator id stored as metadata. Lead routing, load
  balancing, blocker resolution, and takt/bottleneck ownership are **not implemented**
  in this MVP.
- **Members** — direct operators and/or child lines (`parent_line_id` carries the
  hierarchy). Membership is optional; an empty Line is valid. Each operator belongs
  to at most one Line.
- **Quality gates** *(future, optional)* — inspection rules at a Line boundary. No
  quality-gate schema or execution behavior is implemented yet.

Metrics and behavioral coordination are likewise future work, not part of the Line
MVP. The intended rules for that later model are:


| Metric | Rule | Manufacturing source |
|---|---|---|
| Throughput | Parent = min of children (bottleneck semantics) | Bottleneck / takt |
| Yield | Parent = product of children's yields | Rolled throughput yield |
| First-pass yield | Outputs passing the line's quality gate | FPY |

## 3. Emergent and collapsed concepts

| Term | Status | Explanation |
|---|---|---|
| **Value stream** | Emergent, not an entity | A chain of sibling lines where one line's output feeds the next. Handoffs between them are the natural quality-gate points. No separate entity is needed — the value stream *is* the chain. |
| **Team** | Collapsed into Line in the future behavioral model | A leaf Line (operators + Lead, no child lines) *is* a team. The current MVP still permits empty/unled Lines as organizational metadata and does not orchestrate them. |
| **Subline** | Dropped | Redundant under recursion — a child line is just a line with a `parent_line_id`. |

There is exactly **one** organizational entity: the line. The **Lead** role applies at
every depth in the future behavioral model — no separate "Team Lead" vs "Line Lead".
The current MVP stores optional Lead references only; it does not coordinate work.

## 4. Design principle: levels must earn their existence

> **A behavioral level must earn its existence.** When Lines acquire runtime
> behavior, a prospective grouping with no output, no Lead, and no rules of its own
> is a tag or membership list rather than a behavioral level. The current MVP is an
> exception to that *behavioral* rule only: it deliberately permits empty
> organizational Lines so teams can model and migrate their structure before adding
> execution behavior.

Consequences:

- **Nesting a line inside a line must also earn its place.** For a future behavioral
  Line, a child is justified by its own output contract and/or Lead/behavior.
  Empty organizational nesting is allowed in the MVP, but does not imply runtime
  behavior or delegation policy.
- **Cross-cutting grouping → tags, not nesting.** "Everything touching billing" may
  be represented as a label in the MVP; a future behavioral Line needs its own output
  contract and/or Lead/behavior to justify nesting.
- **If a rule ever needs its own level**, that is the signal the level should become a
  line (with the rule attached to it) — not a new abstract tier.
- This keeps the future behavioral model honest at scale: hundreds of operators sit
  under a handful of real lines, each of which justifies itself by carrying behavior,
  and the tree stays shallow. The MVP's empty-Line allowance is only a temporary
  organizational/migration affordance.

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
| **Delegate** | Operator-to-operator handoff (whitelisted via `delegate_targets`; future cross-line Lead coordination is not implemented in the Line MVP) | Inter-station handoff |
| **Andon** | Future escalation / stop signal from an operator or Line; not a Line MVP behavior | Andon cord |
| **Line balancing** | Future Lead redistribution when an operator becomes the bottleneck; not implemented in the Line MVP | Line balancing |
| **Quality gate** | Future inspection at a Line boundary / handoff; not implemented in the Line MVP | Inspection between stages |
| **Buffer** | Future queue of outputs awaiting the next Line/stage; not implemented in the Line MVP | Buffer / stock bank |
| **Worker** *(code-only)* | Bounded goroutine execution slot (`perchline/worker.go`, `maxConc`) — **not** a domain term | — |

## 7. Conventions & rules

- **Cycles:** a line can never contain itself, transitively — a validation rule.
- **"Agent" is a bridge term:** external/API docs say *operator*; *agent* refers to the
  pi-process layer only. Mixed usage invites confusion about whether an agent is
  configured or spawned.
- **Operator/agent distinction:** the original `agents` table is conceptually the
  operator, and the per-run pi sidecar/container is the agent. The Lines MVP adds a
  `lines` table and nullable `agents.line_id`; runs still reference operators, and
  agents remain purely runtime objects. No operator entity split is required.
- **Line deletion:** Lines are soft-deleted. Deletion detaches direct operators and
  promotes direct children to the deleted Line's parent; it does not backfill runs or
  change scheduling/execution.
- **Worker collision:** keep `worker` in code as an implementation detail; if it
  confuses, rename internally later (e.g., "slot"/"lane").
