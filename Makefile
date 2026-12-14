# Perchline Makefile
#
# The single most important rule here: a rebuild of the app must rebuild the
# base image.
# The sandbox binary inside the image drives pi at run time, and a stale image
# silently breaks agent tooling (e.g. runs report missing tools — the model
# has no delegate tool and claims delegation is unavailable). Rebuild the image
# after any change to perchline/executor.go, perchline/sandbox.go, piadapter/, tools/, or
# cmd/sandbox/.

IMAGE ?= perchline-base:latest
DOCKERFILE ?= Dockerfile
DOCKER ?= docker
GO ?= go

.PHONY: all build image test vet rebuild check clean

all: rebuild

build:
	$(GO) build ./...

image:
	$(DOCKER) build -t $(IMAGE) -f $(DOCKERFILE) .

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

# Full rebuild: native binaries + the container sandbox image. The default
# (plain `make`) target is this — use it before `perchline serve --execution container`.
rebuild: build image

check: test rebuild

clean:
	$(GO) clean ./...
