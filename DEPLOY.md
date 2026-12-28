# macOS release deployment

GitHub Actions builds the release artifacts; the Mac deployment script downloads
and installs them. This keeps the Android/Linux build host separate from the
macOS runtime without requiring Go on the Mac.

## What CI builds

Pull requests run `go test -race ./...` and `go vet ./...`, then cross-compile a
macOS/arm64 binary and upload it as a temporary Actions artifact.

Pushing a `v*` tag also:

- publishes `perchline-darwin-arm64` and its SHA-256 checksum as a GitHub Release;
- builds and pushes a `linux/arm64` image to GHCR;
- tags that image with the release tag, the short commit SHA, and `latest`.

The GHCR image is `ghcr.io/<repository-owner>/perchline-base`.

## Cut a release

From a clean checkout with permission to push tags:

```bash
git tag v1.2.3
git push origin v1.2.3
```

The tag must already exist when the release job creates the GitHub Release.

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

`PERCHLINE_APP_DIR` overrides the default `~/apps/perchline` directory.

## Manual rollback

The previous binary path is recorded in `~/apps/perchline/perchline.previous`.
To restore it:

```bash
cd ~/apps/perchline
ln -sfn "$(cat perchline.previous)" perchline
sudo launchctl kickstart -k system/dev.schoollabs.perchline.daemon
```
