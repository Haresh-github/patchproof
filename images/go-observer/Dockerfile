# syntax=docker/dockerfile:1
#
# PatchProof optional runtime observer image.
#
# This image extends the same golang base image version already used for
# PatchProof's Docker verification runs (see golang:1.26 references
# throughout this repository's README and CI workflows) with the `strace`
# package, so that `patchproof verify --observe-runtime` and
# `patchproof run --observe-runtime` can trace process, file, and network
# syscall activity inside the container.
#
# This image intentionally contains:
#   - no PatchProof private keys or Cosign key material
#   - no CI/CD credentials or tokens
#   - no copy of this (or any) source repository
#   - no secrets of any kind
#
# The repository under verification is always mounted at container run
# time (read-only, unless a dedicated read-write trace directory is
# additionally mounted for observation); it is never baked into this
# image.
#
# Build:
#   docker build \
#     -t patchproof/go-observer:local \
#     -f images/go-observer/Dockerfile \
#     .

FROM golang:1.26

LABEL org.opencontainers.image.title="patchproof/go-observer" \
      org.opencontainers.image.description="Go verification image with strace, for PatchProof's optional --observe-runtime container behavior observation." \
      org.opencontainers.image.source="https://github.com/patchproof/patchproof" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.vendor="PatchProof" \
      org.opencontainers.image.base.name="docker.io/library/golang:1.26" \
      patchproof.image.purpose="local-development-runtime-observation" \
      patchproof.image.contains-secrets="false" \
      patchproof.image.contains-source="false"

# Install strace only. No other packages, credentials, or repository
# content are added.
RUN apt-get update \
    && apt-get install -y --no-install-recommends strace \
    && rm -rf /var/lib/apt/lists/*
