# Perchline frontend

The inspectability SPA for the Perchline control tower — React 19 + Vite + Tailwind 4,
built into `frontend/dist` and embedded in the `perchline` binary (`//go:embed`, see
`perchline/ui.go`). Static output, no framework bloat (no react-router — hand-rolled
pathname router).

## Routes

| Route | Screen | Gated |
| --- | --- | --- |
| `/` | **Inspector** — combined operators list + runs list + session trace (MVP·02) | always |
| `/operators` | **Operators** — every operator on one page, effective config + inline edit — including a schedule editor (None / Cron / Interval + run input) via `PUT /v2/operators/{id}`. **Add** a new operator via the header button (`POST /v2/operators`) and **Delete** one per card (`DELETE /v2/operators/{id}` — soft delete; the record and its runs survive but are hidden) | always |
| `/components` | **Component library** — tokens, typography, live components (MVP·01) | `perchline serve --dev` / `PERCHLINE_DEV=1` (dev only) |

Any other path serves the SPA (fallback), which renders a small 404 screen.

## Develop

```bash
npm install
npm run dev        # Vite dev server on :5173, proxies /v2 to the Go backend on :8080
npm test           # vitest run — the lib regression tests (e.g. the polling race)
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

- `src/lib/api.ts` — typed `/v2` fetch wrapper
- `src/lib/router.ts` — tiny pathname router (`navigate` / `usePathname`)
- `src/lib/polling.ts` — `usePollingResource`: the load/poll/error scaffold every
  screen shares, plus `POLL_INTERVALS` (the 2000 / 4000 / 5000 ms tiers, defined once)
- `src/lib/errors.ts` — `errMessage`, the one place a thrown value becomes text
- `src/lib/format.ts` — durations, costs, ids, the absolute/relative timestamp labels, and
  `countLabel` (the one pluralization rule: "3 operators", with an optional detail a
  screen appends after a middot)
- `src/lib/envVarName.ts` — the one client-side rule for "what is a valid env var
  name" (pattern + 127-character cap) and its message; every form that asks for a
  name imports it instead of carrying its own copy
- `src/lib/useFormSubmit.ts` — the saving/error state and the request wrapper the forms share
- `src/lib/secrets.ts` — the secret status-to-badge mapping and the canonical stat labels
- `src/components/FormFooter.tsx` — the Cancel/Save button pair every form ends with
- `src/components/RegistryPage.tsx` — the page shell the registry list screens share:
  the head (title, count line and the add button), the screen's note, the error banner,
  the create card and its state, the loading/empty line, and the wrapper. A screen supplies
  only its noun, its count, its note, its empty label and its list content
- `src/components/registryClasses.ts` — the class strings the page shell renders, defined
  once, so the three screens cannot drift apart again
- `src/pages/Operators.tsx` — the operators configuration screen (inline edit → `PUT /v2/operators/{id}` hot-patch); schedule is editable right on the card (None / Cron / Interval + run input); **Add** a new operator via a create card (`POST /v2/operators`) and **Delete** one per card (`DELETE /v2/operators/{id}` — soft delete, confirmation dialog; the record and its runs survive but are hidden)
- `src/components/` — Topbar, Panel, Badge, StatusDot, GhostButton, Toggle,
  TriggerPill, SendMessageDialog, ChatDrawer, SessionCard, FormFooter,
  CardGrid (the shared `ag-grid` / `ag-card-head` / `ag-stats` markup and the
  stat rows each entity screen fills in) and SecretsList (the secrets rows with
  inline value editing)
- `src/pages/` — Inspector, Operators, Components
- `src/styles/index.css` — design tokens + component classes (the storyboard's
  palette is the source of truth: `docs/ui-mockups/03-storyboard.html`)

The design system (tokens, typography, badges, dots, shell) is exactly the
standards sheet in the MVP section of the storyboard.
