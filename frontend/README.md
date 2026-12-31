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
| `/lines` | **Lines** — organizational roster cards with operator previews; desktop also shows the selected Line detail beside the list | always |
| `/lines/{id}` | **Line detail** — the selected Line in the responsive workspace; mobile shows detail instead of the list, with a back link | always |
| `/components` | **Component library** — tokens, typography, live components (MVP·01) | `perchline serve --dev` / `PERCHLINE_DEV=1` (dev only) |

Any other path serves the SPA (fallback), which renders a small 404 screen.

## Develop

From the repository root, `scripts/dev.sh` builds the backend and starts both
the API on `:8080` and Vite on `:5173`. It uses `~/.perchline-dev/data` by
default and stops both processes on Ctrl-C:

```bash
./scripts/dev.sh
```

Requirements: Go matching `go.mod`, Deno, pi `0.84.2`, and frontend dependencies
(`cd frontend && npm ci`). The script uses `PERCHLINE_PI_BINARY` when set, or a
pi installed at `~/.perchline-dev/pi/node_modules/.bin/pi`; otherwise it uses
`pi` on `PATH`. Set `PERCHLINE_DEV_HOME` or `PERCHLINE_DATA_DIR` to override the
local directories, and `PERCHLINE_CONFIG` to load a config. A root
`perchline.yaml` is used automatically when present. A local `.env` is sourced
for provider keys and other settings.

To run the processes individually instead:

```bash
npm run dev        # Vite dev server on :5173, proxies /v2 to the Go backend on :8080
npm test           # vitest run — the lib regression tests (e.g. the polling race)

# In another terminal, from the repository root:
perchline serve --config perchline.yaml          # or: go run ./cmd/perchline serve --config perchline.yaml
```

### Termux note

Termux may provide a patch release older than `go.mod` (currently Go `1.26.4`
versus the required `1.26.6`). On Android, when the installed and required Go
versions share a major/minor version, `scripts/dev.sh` uses a temporary modfile
with the installed patch version; it does not modify `go.mod`. A different
major/minor mismatch still requires installing the requested toolchain.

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
- `src/lib/format.ts` — durations, costs, ids, and the absolute/relative timestamp labels
- `src/lib/envVarName.ts` — the one client-side rule for "what is a valid env var
  name" (pattern + 127-character cap) and its message; every form that asks for a
  name imports it instead of carrying its own copy
- `src/lib/useFormSubmit.ts` — the saving/error state and the request wrapper the forms share
- `src/lib/secrets.ts` — the secret status-to-badge mapping and the canonical stat labels
- `src/components/FormFooter.tsx` — the Cancel/Save button pair every form ends with
- `src/pages/Operators.tsx` — the operators configuration screen (inline edit → `PUT /v2/operators/{id}` hot-patch); schedule is editable right on the card (None / Cron / Interval + run input); **Add** a new operator via a create card (`POST /v2/operators`) and **Delete** one per card (`DELETE /v2/operators/{id}` — soft delete, confirmation dialog; the record and its runs survive but are hidden)
- `src/components/` — Topbar, Panel, Badge, StatusDot, GhostButton, Toggle,
  TriggerPill, SendMessageDialog, ChatDrawer, SessionCard, FormFooter,
  CardGrid (the shared `ag-grid` / `ag-card-head` / `ag-stats` markup and the
  stat rows each entity screen fills in), LineCard, LineRoster, LineDetailPanel
  (the responsive Lines workspace pieces), and SecretsList (the secrets rows with
  inline value editing)
- `src/pages/` — Inspector, Operators, Lines (responsive roster + detail workspace), Components
- `src/styles/index.css` — design tokens + component classes (the storyboard's
  palette is the source of truth: `docs/ui-mockups/03-storyboard.html`)

The design system (tokens, typography, badges, dots, shell) is exactly the
standards sheet in the MVP section of the storyboard.
