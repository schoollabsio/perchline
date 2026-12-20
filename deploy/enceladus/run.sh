#!/bin/sh
# perchline LaunchDaemon shim.
#
# The plist runs this script as UserName=jschool; it sources the secrets file
# (chmod 600, never committed, never logged) and then execs the real binary.
# The exec matters: launchd must deliver SIGTERM to the Go process directly,
# so the shim is replaced rather than waiting on it.
#
# Every flag is explicit so the deploy is reviewable from this one file. The
# secrets file is allowed to be absent (the app boots, health passes, the
# chat reports "no API key") -- the gate never requires secrets to be present.
set -a
if [ -f /Users/jschool/apps/perchline/secrets/perchline.env ]; then
    . /Users/jschool/apps/perchline/secrets/perchline.env
fi
set +a

# Colima's docker daemon. The brew docker CLI defaults to /var/run/docker.sock,
# which does not exist on this host; the daemon listens on the colima socket.
export DOCKER_HOST=unix:///Users/jschool/.colima/default/docker.sock

exec /Users/jschool/apps/perchline/perchline serve \
    --bind 127.0.0.1 \
    --port 8794 \
    --max-conc 8 \
    --data-dir /Users/jschool/apps/perchline/data \
    --config /Users/jschool/apps/perchline/perchline.enceladus.yaml \
    --execution container \
    --image perchline-base:latest \
    --docker-binary /opt/homebrew/bin/docker
