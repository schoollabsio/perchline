#!/usr/bin/env bash
# Deploy a GitHub Actions release to the local macOS host.
#
# Run directly on enceladus from a Perchline checkout:
#
#   gh auth login
#   ./scripts/deploy-mac.sh v1.2.3
#
# Environment:
#   RELEASE_TAG            Release tag if no argument is supplied.
#   GITHUB_REPOSITORY      owner/repo; defaults to the origin GitHub remote.
#   PERCHLINE_APP_DIR      Defaults to ~/apps/perchline.
#   GHCR_LOGIN=0           Skip the automatic GHCR docker login.
#   INSTALL_LAUNCHDAEMON=0 Install artifacts without installing/restarting launchd.
#
# The script preserves data/, secrets/, and an existing production config.
# It verifies the release checksum, pulls the matching container image, and
# rolls back the binary if launchd or the health check fails.

set -euo pipefail

if [ -d /opt/homebrew/bin ]; then
    PATH="/opt/homebrew/bin:$PATH"
    export PATH
fi

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
app_dir="${PERCHLINE_APP_DIR:-$HOME/apps/perchline}"
label="dev.schoollabs.perchline.daemon"
plist_name="$label.plist"
release_tag="${1:-${RELEASE_TAG:-}}"

die() {
    printf 'deploy-mac: %s\n' "$*" >&2
    exit 1
}

usage() {
    printf 'Usage: %s vX.Y.Z\n' "${0##*/}" >&2
}

[ "$#" -le 1 ] || { usage; exit 2; }
if [ -z "$release_tag" ]; then
    usage
    exit 2
fi
printf '%s' "$release_tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z-]+)*$' || \
    die "release tag must look like v1.2.3 (x.y.z, optional .rc1 or -rc1 suffix)"

repo="${GITHUB_REPOSITORY:-}"
if [ -z "$repo" ]; then
    remote="$(git -C "$repo_dir" config --get remote.origin.url 2>/dev/null || true)"
    case "$remote" in
        git@github.com:*) repo="${remote#git@github.com:}" ;;
        https://github.com/*) repo="${remote#https://github.com/}" ;;
        ssh://git@github.com/*) repo="${remote#ssh://git@github.com/}" ;;
    esac
    repo="${repo%.git}"
fi
repo="${repo:-schoollabsio/perchline}"
owner="${repo%%/*}"
owner="$(printf '%s' "$owner" | tr '[:upper:]' '[:lower:]')"
image="ghcr.io/$owner/perchline-base"

for cmd in gh docker shasum curl; do
    command -v "$cmd" >/dev/null 2>&1 || die "missing required command: $cmd"
done
install_launchdaemon="${INSTALL_LAUNCHDAEMON:-1}"
if [ "$install_launchdaemon" = "1" ]; then
    command -v sudo >/dev/null 2>&1 || die "missing required command: sudo"
fi

colima_socket="$HOME/.colima/default/docker.sock"
if [ -S "$colima_socket" ]; then
    DOCKER_HOST="unix://$colima_socket"
    export DOCKER_HOST
fi
docker info >/dev/null 2>&1 || \
    die "Docker daemon is unavailable; start Colima and check DOCKER_HOST"

if [ "${GHCR_LOGIN:-1}" = "1" ]; then
    gh_user="$(gh api user --jq .login)"
    gh auth token | docker login ghcr.io \
        --username "$gh_user" --password-stdin >/dev/null
fi

tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/perchline-deploy.XXXXXX")"
trap 'rm -rf "$tmp_dir"' EXIT

printf 'Downloading release %s from %s\n' "$release_tag" "$repo"
gh release download "$release_tag" \
    --repo "$repo" \
    --pattern 'perchline-darwin-arm64*' \
    --dir "$tmp_dir"

binary="$tmp_dir/perchline-darwin-arm64"
checksum="$tmp_dir/perchline-darwin-arm64.sha256"
[ -f "$binary" ] || die "release is missing perchline-darwin-arm64"
[ -f "$checksum" ] || die "release is missing perchline-darwin-arm64.sha256"

expected="$(awk 'NR == 1 { print $1 }' "$checksum")"
actual="$(shasum -a 256 "$binary" | awk '{ print $1 }')"
case "$expected" in
    ''|*[!0-9a-f]*) die "invalid checksum file" ;;
esac
[ "${#expected}" -eq 64 ] || die "invalid SHA-256 checksum length"
[ "$expected" = "$actual" ] || die "binary checksum mismatch"

printf 'Pulling container image %s:%s\n' "$image" "$release_tag"
docker pull "$image:$release_tag"
docker tag "$image:$release_tag" perchline-base:latest

mkdir -p "$app_dir/data" "$app_dir/secrets"
release_bin="$app_dir/perchline-$release_tag"
install -m 0755 "$binary" "$release_bin"

if [ ! -f "$app_dir/perchline.enceladus.yaml" ]; then
    install -m 0644 "$repo_dir/deploy/enceladus/perchline.enceladus.yaml" \
        "$app_dir/perchline.enceladus.yaml"
else
    printf 'Keeping existing %s/perchline.enceladus.yaml\n' "$app_dir"
fi
install -m 0755 "$repo_dir/deploy/enceladus/run.sh" "$app_dir/run.sh"
install -m 0644 "$repo_dir/deploy/enceladus/$plist_name" "$app_dir/$plist_name"

current="$app_dir/perchline"
previous=""
if [ -L "$current" ]; then
    previous="$(readlink "$current")"
    case "$previous" in
        /*) ;;
        *) previous="$app_dir/$previous" ;;
    esac
elif [ -f "$current" ]; then
    backup="$app_dir/perchline-backup-$(date +%Y%m%d%H%M%S)-$$"
    cp -p "$current" "$backup"
    previous="$backup"
fi

restart_service() {
    sudo launchctl bootout "system/$label" >/dev/null 2>&1 || true
    sudo launchctl bootstrap system "/Library/LaunchDaemons/$plist_name"
    sudo launchctl kickstart -k "system/$label" >/dev/null
}

restore_previous() {
    printf 'deploy-mac: rolling back to the previous binary.\n' >&2
    if [ -n "$previous" ] && [ -e "$previous" ]; then
        ln -sfn "$previous" "$current"
    else
        rm -f "$current"
    fi
    if [ "$install_launchdaemon" = "1" ]; then
        restart_service >/dev/null 2>&1 || true
    fi
}

# The rollback record and the symlink swap share one safety net. The
# perchline.previous record is only written after the new version passes the
# health check; until then, any failure or signal (set -e, a cancelled sudo
# prompt, disk full) restores the old symlink and restarts the old binary.
swap_done=0
committed=0

cleanup() {
    rc=$?
    if [ "$rc" -ne 0 ] && [ "$swap_done" = "1" ] && [ "$committed" = "0" ]; then
        restore_previous
    fi
    rm -rf "$tmp_dir"
}
trap cleanup EXIT

# The plist install is the one step that needs root, so it runs before the
# symlink swap: a failure here must not leave a half-swapped install behind.
if [ "$install_launchdaemon" = "1" ]; then
    sudo -v
    sudo install -o root -g wheel -m 0644 \
        "$app_dir/$plist_name" "/Library/LaunchDaemons/$plist_name"
fi

ln -sfn "perchline-$release_tag" "$current"
swap_done=1

if [ "$install_launchdaemon" != "1" ]; then
    if [ -n "$previous" ]; then
        printf '%s\n' "$previous" > "$app_dir/perchline.previous"
    fi
    printf 'Artifacts installed in %s; launchd changes skipped.\n' "$app_dir"
    exit 0
fi

if ! restart_service; then
    die "launchd could not start the new release"
fi

healthy=0
for ((attempt = 0; attempt < 30; attempt++)); do
    if curl -fsS --max-time 2 \
        http://127.0.0.1:8794/v2/health >/dev/null 2>&1; then
        healthy=1
        break
    fi
    sleep 1
done
if [ "$healthy" -ne 1 ]; then
    die "health check failed; previous version restored"
fi

# The new version is now known-good, so the rollback record may be written.
if [ -n "$previous" ]; then
    printf '%s\n' "$previous" > "$app_dir/perchline.previous"
fi
committed=1

printf 'Deployed %s successfully.\n' "$release_tag"
printf '  binary: %s -> perchline-%s\n' "$current" "$release_tag"
printf '  image:  perchline-base:latest\n'
printf '  health: http://127.0.0.1:8794/v2/health\n'
printf '  rollback target: %s\n' "${previous:-none}"
