# ATC Makefile
#
# The single most important rule here: a rebuild must rebuild the base image.
# The sandbox binary inside the image drives pi at run time, and a stale image
# silently breaks custom providers (pi exits immediately; runs report
# "send prompt: piadapter: sidecar exited"). Rebuild the image after any change
# to atc/executor.go, atc/sandbox.go, piadapter/, tools/, or cmd/sandbox/.

IMAGE ?= atc-base:latest
DOCKERFILE ?= Dockerfile
DOCKER ?= docker
GO ?= go

.PHONY: all build image test vet rebuild check clean

all: build

build:
	$(GO) build ./...

image:
	$(DOCKER) build -t $(IMAGE) -f $(DOCKERFILE) .

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

# Full rebuild: native binaries + the container sandbox image. Use before
# `atc serve --execution container`.
rebuild: build image

check: test rebuild

clean:
	$(GO) clean ./...
