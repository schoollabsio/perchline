# syntax=docker/dockerfile:1
#
# ATC sandbox base image.
#
# Builds the container runner (cmd/sandbox) and layers in the agent toolchain:
# pi (LLM sidecar), deno (sandboxed code execution), bash, git, and common
# compilers. The image runs as a non-root user and is executed by ATC with
# hardened Docker flags (--cap-drop=ALL --read-only
# --security-opt=no-new-privileges) set in atc/dockerRunArgs. See
# execution-environment-design.md.
#
# The pi install below is provider-specific; see the design note for the
# concrete command for your pi build.

# ---- stage 1: build the container runner ----
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The runner is the ATC executor reused as the container entrypoint: it reads a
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

# pi (LLM sidecar). Installed from npm; the ATC sandbox drives this binary as an
# rpc sidecar. Pin to the version ATC was validated against (Node >= 22.19).
RUN npm install -g @earendil-works/pi-coding-agent@0.84.2

# Non-root, unprivileged user for least privilege. The uid/gid (10001) must
# match the --tmpfs ownership ATC sets for /atc (see atc/container.go).
RUN groupadd -g 10001 sandbox \
    && useradd -u 10001 -g 10001 -m -s /bin/bash sandbox \
    && mkdir -p /atc/agents \
    && chown -R sandbox:sandbox /atc

ENV HOME=/atc \
    PATH=$PATH:/usr/local/bin \
    ATC_SANDBOX_PI=pi \
    ATC_SANDBOX_DENO=deno \
    ATC_SANDBOX_DATA_DIR=/atc

COPY --from=build /out/sandbox /usr/local/bin/sandbox

USER sandbox
WORKDIR /atc

ENTRYPOINT ["/usr/local/bin/sandbox"]
