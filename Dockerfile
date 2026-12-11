# syntax=docker/dockerfile:1.7
# AIForge control-plane image.
#
# Multi-stage: build a static Go binary with a patched toolchain, then ship it
# on `scratch` with only ca-certificates and zoneinfo — no package manager, no
# shell, no OS-package vulnerabilities. Migrations are run by a dedicated
# golang-migrate container (see make migrate-*), so the app image is lean.
#
# Build: make image-build

ARG GO_VERSION=1.26

# --- build stage -------------------------------------------------------------
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src

# Cache module downloads by copying manifests first.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

# Static build: CGO disabled so the binary runs on scratch without libc.
# -trimpath keeps the image reproducible; -s -w strip debug info.
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build \
      -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/aiforge ./cmd/aiforge

# Prepare ca-certificates to copy into scratch (Go binary uses UTC, so
# zoneinfo is intentionally omitted to keep the image minimal).
RUN mkdir -p /out/etc/ssl/certs \
 && cp /etc/ssl/certs/ca-certificates.crt /out/etc/ssl/certs/

# --- runtime stage -----------------------------------------------------------
FROM scratch AS runtime
# /etc/passwd is absent on scratch; run as a fixed non-root UID:GID.
USER 65532:65532

WORKDIR /app
COPY --from=build /out/aiforge /usr/local/bin/aiforge
COPY --from=build /out/etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY migrations /app/migrations

EXPOSE 8080

# Lightweight defaults; override AIFORGE_* env at deploy time.
ENV AIFORGE_HTTP_ADDR=:8080 \
    AIFORGE_LOG_LEVEL=info \
    SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt

ENTRYPOINT ["aiforge"]
CMD ["serve"]
