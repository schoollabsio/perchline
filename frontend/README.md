# Perchline frontend

The inspectability SPA for the Perchline control tower — React 19 + Vite + Tailwind 4,
built into `frontend/dist` and embedded in the `perchline` binary (`//go:embed`, see
`perchline/ui.go`). Static output, no framework bloat (no react-router — hand-rolled
pathname router).

## Routes

| Route | Screen | Gated |
| --- | --- | --- |
| `/` | **Inspector** — combined agents list + runs list + session trace (MVP·02) | always |
| `/agents` | **Agents** — every agent on one page, effective config + inline edit — including a schedule editor (None / Cron / Interval + run input) via `PUT /v1/agents/{id}`. **Add** a new agent via the header button (`POST /v1/agents`) and **Delete** one per card (`DELETE /v1/agents/{id}` — soft delete; the record and its runs survive but are hidden) | always |
| `/components` | **Component library** — tokens, typography, live components (MVP·01) | `perchline serve --dev` / `PERCHLINE_DEV=1` (dev only) |

Any other path serves the SPA (fallback), which renders a small 404 screen.

## Develop

```bash
npm install
npm run dev        # Vite dev server on :5173, proxies /v1 to the Go backend on :8080
```

Run the backend alongside it:

```bash
perchline serve --config perchline.yaml          # or: go run ./cmd/perchline serve --config perchline.yaml
```

## Build & embed

```bash
npm run build      # tsc --noEmit && vite build → frontend/dist/
go build ./...     # re-embed the fresh dist
```

`frontend/dist` is committed: the Go binary ships as a single artifact.
Re-run `npm run build` after changing the UI, then `go build`.

## Dev-only routes

`/components` (the standards sheet) is served only with `perchline serve --dev` or
`PERCHLINE_DEV=1`. Otherwise the route 404s, and the API remains available. The Vite
dev server inherently serves it (it isn't gated by the Go gate).

## Layout

- `src/lib/api.ts` — typed `/v1` fetch wrapper
- `src/lib/router.ts` — tiny pathname router (`navigate` / `usePathname`)
- `src/lib/format.ts` — durations, costs, ids
- `src/lib/events.ts` — raw pi event → inspectable trace row
- `src/pages/Agents.tsx` — the agents configuration screen (inline edit → `PUT /v1/agents/{id}` hot-patch); schedule is editable right on the card (None / Cron / Interval + run input); **Add** a new agent via a create card (`POST /v1/agents`) and **Delete** one per card (`DELETE /v1/agents/{id}` — soft delete, confirmation dialog; the record and its runs survive but are hidden)
- `src/components/` — Topbar, Panel, Badge, StatusDot, GhostButton, Toggle, EventRow,
  TriggerPill, SendMessageDialog
- `src/pages/` — Inspector, Agents, Components
- `src/styles/index.css` — design tokens + component classes (the storyboard's
  palette is the source of truth: `docs/ui-mockups/03-storyboard.html`)

The design system (tokens, typography, badges, dots, shell) is exactly the
standards sheet in the MVP section of the storyboard.
