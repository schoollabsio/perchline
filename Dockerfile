# syntax=docker/dockerfile:1
#
# Perchline sandbox base image.
#
# Builds the container runner (cmd/sandbox) and layers in the agent toolchain:
# pi (LLM sidecar), deno (sandboxed code execution), bash, git, gh, and common
# compilers. The image runs as a non-root user and is executed by Perchline with
# hardened Docker flags (--cap-drop=ALL --read-only
# --security-opt=no-new-privileges) set in perchline/dockerRunArgs. See
# execution-environment-design.md.
#
# The pi install below is provider-specific; see the design note for the
# concrete command for your pi build.

# ---- stage 1: build the container runner ----
# Pin the exact patch, not the floating minor tag, so the build is reproducible
# and the runner is always built with a fully patched toolchain.
FROM golang:1.26.12 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The runner is the Perchline executor reused as the container entrypoint: it reads a
# RunSpec on stdin and streams JSONL events to stdout.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/sandbox ./cmd/sandbox

# ---- stage 2: runtime ----
FROM node:22-bookworm-slim AS runtime

# Base tooling agents commonly need.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        bash \
        git \
        curl \
        tar \
        tzdata \
        gcc g++ make \
        python3 python3-pip unzip \
    && rm -rf /var/lib/apt/lists/*

# Deno (official installer). Install under /usr/local so it lands on PATH.
ENV DENO_INSTALL=/usr/local
RUN curl -fsSL https://deno.land/install.sh | sh -s -- --yes

# pi (LLM sidecar). Installed from npm; the Perchline sandbox drives this binary as an
# rpc sidecar. Pin to the version Perchline was validated against (Node >= 22.19).
RUN npm install -g @earendil-works/pi-coding-agent@0.84.2

# GitHub CLI (gh). Pinned; the agent uses it to open PRs / read issues.
# Static binary, no apt repo needed. Resolve the arch so the image builds on
# both amd64 and arm64.
RUN set -eux; \
    arch="$(uname -m)"; \
    case "$arch" in \
      x86_64) gh_arch="amd64" ;; \
      aarch64|arm64) gh_arch="arm64" ;; \
      *) echo "unsupported arch: $arch" >&2; exit 1 ;; \
    esac; \
    curl -fsSL "https://github.com/cli/cli/releases/download/v2.106.1/gh_2.106.1_linux_${gh_arch}.tar.gz" -o /tmp/gh.tar.gz; \
    tar -xzf /tmp/gh.tar.gz -C /usr/local/bin --strip-components=2 "gh_2.106.1_linux_${gh_arch}/bin/gh"; \
    rm -f /tmp/gh.tar.gz

# Go toolchain. Pinned to the exact patch used by the build stage (golang:1.26.12),
# so an in-image `go build` uses the same language version the runner was built with.
# Resolve the arch so the image builds on both amd64 and arm64.
RUN set -eux; \
    arch="$(uname -m)"; \
    case "$arch" in \
      x86_64) go_arch="amd64" ;; \
      aarch64|arm64) go_arch="arm64" ;; \
      *) echo "unsupported arch: $arch" >&2; exit 1 ;; \
    esac; \
    curl -fsSL "https://go.dev/dl/go1.26.12.linux-${go_arch}.tar.gz" -o /tmp/go.tar.gz; \
    tar -C /usr/local -xzf /tmp/go.tar.gz; \
    rm -f /tmp/go.tar.gz; \
    /usr/local/go/bin/go version

# Non-root, unprivileged user for least privilege. The uid/gid (10001) must
# match the --tmpfs ownership Perchline sets for /perchline (see perchline/container.go).
RUN groupadd -g 10001 sandbox \
    && useradd -u 10001 -g 10001 -m -s /bin/bash sandbox \
    && mkdir -p /perchline/agents \
    && chown -R sandbox:sandbox /perchline

ENV HOME=/perchline \
    PATH=$PATH:/usr/local/bin:/usr/local/go/bin \
    PERCHLINE_SANDBOX_PI=pi \
    PERCHLINE_SANDBOX_DENO=deno \
    PERCHLINE_SANDBOX_DATA_DIR=/perchline

COPY --from=build /out/sandbox /usr/local/bin/sandbox

USER sandbox
WORKDIR /perchline

ENTRYPOINT ["/usr/local/bin/sandbox"]
