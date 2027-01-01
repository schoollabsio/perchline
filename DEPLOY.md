# macOS release deployment

GitHub Actions builds the release artifacts; the Mac deployment script downloads
and installs them. This keeps the Android/Linux build host separate from the
macOS runtime without requiring Go on the Mac.

## Version and CI builds

The root `VERSION` file is the default release version (currently `0.2.0`).
Pull requests and pushes to `main` run `go test -race ./...` and `go vet ./...`,
then cross-compile a macOS/arm64 binary and upload it as a temporary Actions
artifact.

## Publish a release

1. Bump `VERSION` on `main` and merge that change.
2. Open **GitHub Actions → Build and release → Run workflow**, select `main`,
   and click **Run workflow**. The release uses the version in `VERSION`.
3. To override it for one run, enter a version such as `1.2.4` or `v1.2.4` in
   the **Version** input before starting the workflow. An override does not
   modify the `VERSION` file.

The equivalent CLI commands are:

```bash
gh workflow run build-release.yml --repo schoollabsio/perchline --ref main
# Optional one-off override:
gh workflow run build-release.yml --repo schoollabsio/perchline --ref main -f version=1.2.4
```

The release job runs only for a manual dispatch on `main`. After the tests,
binary build, and container-image push succeed, it creates the `v<version>` tag
at that commit and publishes the GitHub Release. No separate tag push is needed.

The publish step is idempotent: if a release for the tag already exists, the
re-run replaces the release assets in place instead of failing. A failed run can
therefore be retried as-is, without bumping `VERSION` or deleting the tag
first.

The release includes:

- `perchline-darwin-arm64` and its SHA-256 checksum;
- a `linux/arm64` GHCR image tagged with the release, short commit SHA, and
  `latest`.

The GHCR image is `ghcr.io/<repository-owner>/perchline-base`.

## Deploy on enceladus

Run the script **directly on the Mac**, not through nested SSH, from a Perchline
checkout. It needs `gh`, Docker with Colima running, `curl`, and sudo for the
LaunchDaemon installation.

```bash
# One-time GitHub authentication; the account needs access to the
# repository and its container packages.
gh auth login

./scripts/deploy-mac.sh v1.2.3
```

The script adds `/opt/homebrew/bin` to `PATH` and uses Colima's Docker socket
when present. Unless `GHCR_LOGIN=0` is set, it uses the GitHub CLI token for the
initial GHCR login. Docker may then store those credentials in
`~/.docker/config.json`.

The deployment:

- verifies the release binary's SHA-256 checksum;
- pulls the image matching the release tag and tags it locally as
  `perchline-base:latest`;
- installs a versioned binary and updates the `perchline` symlink;
- preserves `data/`, `secrets/`, and an existing production config;
- installs/restarts the LaunchDaemon and checks
  `http://127.0.0.1:8794/v2/health`;
- restores the previous binary and restarts it if launchd or the health check
  fails.

To install only the artifacts without changing launchd:

```bash
INSTALL_LAUNCHDAEMON=0 ./scripts/deploy-mac.sh v1.2.3
```

`PERCHLINE_APP_DIR` overrides the default `~/apps/perchline` directory. Note that
the installed plist and `run.sh` hardcode `/Users/jschool/apps/perchline`, so the
override only yields a coherent install when `INSTALL_LAUNCHDAEMON=0` is also set:
with the LaunchDaemon enabled, launchd always runs the hardcoded path regardless
of the override.

The script only writes the `perchline.previous` rollback record after the new
version passes the health check. If any step fails before that, the symlink swap
is undone and the previous binary is left in place, so the rollback record is
never destroyed by a failed deploy.

## Exposing the API

The API serves plain HTTP, with no TLS and no origin check. `perchline serve`
binds to `127.0.0.1` by default, so only processes on the same machine can reach
it. When you change `--bind`, you are taking responsibility for that exposure:

- **Put the API behind a TLS-terminating reverse proxy.** The server itself does
  not speak TLS. Terminate it in nginx, caddy, or your platform's load
  balancer, and forward to the loopback port.
- **Do not expose the port beyond a trusted host.** On a shared machine, or on a
  container host with a routable bridge, every other process and tenant can reach
  the port. A caller holding the API token gets full control of the instance: it
  can create or replace operators and providers, overwrite stored secrets, and
  start runs.
- **Treat the API token as a secret.** It is a single static credential with no
  identity and no audit trail, so it cannot be scoped or revoked per caller.
  Rotate it by replacing the value and restarting.

The token is read from `--api-token` / `PERCHLINE_API_TOKEN`, or from
`<data-dir>/api.token`, which the server creates with mode `0600` on first start.
It is never read from the config file. See [`docs/api.md`](docs/api.md)
("Authentication") for the full contract, including the two routes that are
exempt: `GET /v2/health` and the HMAC-signed `POST /v2/webhooks/{id}`.

The bundled scripts are unaffected by all of this: they poll
`http://127.0.0.1:8794/v2/health` with no credential, and that route stays open
so a failing health check can trigger a rollback.

## Manual rollback

The previous binary path is recorded in `~/apps/perchline/perchline.previous`.
To restore it:

```bash
cd ~/apps/perchline
ln -sfn "$(cat perchline.previous)" perchline
sudo launchctl kickstart -k system/dev.schoollabs.perchline.daemon
```
