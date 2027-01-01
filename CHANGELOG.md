# Changelog

## Unreleased

### Security

- **The `/v2` API now requires authentication.** Every route except two carries a
  shared API token, sent as `Authorization: Bearer <token>`. The check is one
  middleware installed on the router, so a route added later inherits it. A
  missing or wrong credential is a `401` with a generic message that never names
  an operator, provider, or secret.
  - The token comes from `--api-token` / `PERCHLINE_API_TOKEN`, or from
    `<data-dir>/api.token`, which the server creates with mode `0600` on first
    start. It is never read from the config file — a config that sets it is
    rejected — and never written to the store, the `agents.yaml` snapshot, the
    log output, or a response body.
  - Two routes stay exempt, and only those: `GET /v2/health` (the deploy scripts
    and the rollback gate poll it with no credential) and
    `POST /v2/webhooks/{id}` (authenticated by its per-operator HMAC instead).
  - Rotating the token means replacing the configured value and restarting. There
    is no in-band rotation route.
- **`perchline serve` now binds to loopback by default.** `--bind` and
  `PERCHLINE_BIND` default to `127.0.0.1` instead of every interface. An
  explicit non-loopback value still works, and the server prints a warning on
  stderr at startup when the resolved address is not loopback.
- **Both API clients carry the credential.** The SPA reads the token from an
  in-memory holder (`frontend/src/lib/apitoken.ts`) and attaches it in the one
  request core, so it never reaches on-disk state; a new token dialog in the top
  bar supplies it. The pi sidecar gets `PERCHLINE_API_TOKEN` the same way it gets
  `PERCHLINE_BASE_URL`, so operator-to-operator delegation keeps working.

### Added

- `Authorization: Bearer` authentication for the `/v2` API, with a shared token
  resolved from `--api-token` / `PERCHLINE_API_TOKEN` or the data dir's
  `api.token` file.
- An "API token" dialog in the top bar, and a token-status button that is marked
  when no credential is configured.
- `ErrUnauthorized` (`401 unauthorized`) in the API error envelope.

### Changed

- **Breaking:** requests without a token are rejected with `401` on every route
  except `GET /v2/health` and `POST /v2/webhooks/{id}`.
- **Breaking:** the default bind is `127.0.0.1`, not every interface. Set
  `--bind 0.0.0.0` (and terminate TLS in a reverse proxy) to expose the API.
- `Options.Listen` defaults to `127.0.0.1:8080` for library callers, so an empty
  value no longer means "every interface".
- A config file that sets `api_token` / `apiToken` is rejected on load, rather
  than silently ignored.

### Known limits

- A shared static token is a single credential with no identity, no scopes, and no
  audit trail. It does not support multi-tenant deployments.
- The API serves plain HTTP, with no TLS and no origin check. A non-loopback bind
  hands every caller who can reach the port full control of the instance.
- **Container mode and a loopback-only listener.** The sidecar reaches the server
  at `host.docker.internal:<port>`. On macOS with Colima that resolves to the
  host, so a loopback-only listener still answers the callback. On Linux the name
  resolves to the host's bridge address, which is not loopback: a loopback-only
  listener will refuse the callback. Container-mode deployments on Linux should
  keep the listener on an address the containers can route to, and terminate TLS
  in front of it. This was not re-tested here, because the change was verified
  without a Docker daemon.

### Documentation

- New "Authentication" section in `docs/api.md`: the header, the token source,
  the `401` shape, the two exempt routes, and what a shared token is not.
- New "API authentication" section in `docs/architecture.md`.
- Updated the server configuration table in `docs/api.md` with the new `--bind`
  default and the `--api-token` / `PERCHLINE_API_TOKEN` rows.
- New "Exposing the API" section in `DEPLOY.md`, and a security note in
  `docs/api.md`: a non-loopback bind should sit behind a TLS-terminating reverse
  proxy, since the API itself serves plain HTTP.

## 0.2.0

### Added

- Responsive operators, providers, secrets, run details, session traces, and inspector timeline views.
- Automated responsive-layout checks with Playwright.

### Changed

- Updated the frontend shell and overlays with Tailwind utilities and rebuilt the committed frontend assets.
- Updated frontend and Go dependencies, including `marked` 18.4.4.
- Parallelized test and release-artifact builds in CI.

### Fixed

- Improved chat drawer and overlay keyboard/focus behavior.
- Improved topbar responsiveness and operators list control styling.
