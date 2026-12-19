# syntax=docker/dockerfile:1

# The Lumilio Photos image: the nsh web client, embedded into the Go server
# (server/internal/webui), on a Debian runtime with the media tools the
# server runs. The build context is the repository root.
#
#   docker buildx build --target runtime -t lumilio-photos .
#   docker buildx build --target e2e -t lumilio-photos:e2e .
#
# The client stage runs on the build platform only: its output is
# platform-independent web assets, so a multi-platform build compiles the
# nsh web runtime once.

ARG GO_VERSION=1.25.12
ARG NODE_VERSION=24.16.0

############################################
# Client: nsh package --target web
############################################
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-trixie-slim AS client

ARG BUILDARCH
ARG NSH_VERSION=v0.10.1
ARG NSH_SHA256_AMD64=2db39dbf996459f477d34d7ab95e730ec4af1902965fd0b6cb9ea34bc1a18ed6
ARG NSH_SHA256_ARM64=5930aa77a4ad1d809f06dabf4dafd65f474e6ac0e751d51923c14e68a4e3acbf
ARG PNPM_VERSION=12.30.1
ARG RUST_TOOLCHAIN=stable

# clang and llvm compile the C in the client's Rust crates for wasm32.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl build-essential clang llvm pkg-config \
    && rm -rf /var/lib/apt/lists/*

ENV RUSTUP_HOME=/opt/rustup \
    CARGO_HOME=/opt/cargo \
    PATH=/opt/cargo/bin:/opt/nsh/nsh/bin:$PATH

RUN curl -fsSL https://sh.rustup.rs \
    | sh -s -- -y --no-modify-path --profile minimal --default-toolchain "${RUST_TOOLCHAIN}" --target wasm32-unknown-unknown

RUN set -eux; \
    case "${BUILDARCH}" in \
        amd64) arch=x86_64; sum="${NSH_SHA256_AMD64}" ;; \
        arm64) arch=arm64; sum="${NSH_SHA256_ARM64}" ;; \
        *) echo "no nsh CLI for ${BUILDARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/nsh.tar.gz "https://github.com/longbridge/nsh/releases/download/${NSH_VERSION}/nsh-linux-${arch}.tar.gz"; \
    echo "${sum}  /tmp/nsh.tar.gz" | sha256sum -c -; \
    mkdir -p /opt/nsh; \
    tar -xzf /tmp/nsh.tar.gz -C /opt/nsh; \
    rm /tmp/nsh.tar.gz; \
    nsh component add web

RUN npm install -g "pnpm@${PNPM_VERSION}"

WORKDIR /src/client

COPY client/package.json client/pnpm-lock.yaml client/pnpm-workspace.yaml ./
COPY client/packages/api/package.json packages/api/
RUN pnpm install --frozen-lockfile

COPY client/ ./
RUN --mount=type=cache,target=/opt/cargo/registry \
    --mount=type=cache,target=/src/client/target \
    nsh package --target web \
    && cp -R ".nsh/out/Lumilio Photos" /out

############################################
# Server: the Go binary with the client embedded
############################################
FROM golang:${GO_VERSION}-trixie AS server

RUN apt-get update \
    && apt-get install -y --no-install-recommends build-essential pkg-config libsqlite3-dev libvips-dev libraw-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src/server

COPY server/go.mod server/go.sum ./
RUN go mod download

COPY server/ ./
COPY --from=client /out/ internal/webui/dist/

# The product version, reported by /api/v1/health.
ARG VERSION=dev
RUN CGO_ENABLED=1 go build -trimpath -tags "sqlite_fts5 release" \
        -ldflags "-X lumilio.dev/server/internal/app.Version=${VERSION}" \
        -o /out/lumilio-server ./cmd/lumilio-server

############################################
# Runtime
############################################
FROM debian:trixie-slim AS runtime-base

ARG TARGETARCH

# ffmpeg, exiftool and the libvips and libraw runtimes are what the server
# runs; gosu drops to the app user after the entrypoint has made the bind
# mounts writable. On trixie each libheif codec is its own plugin package:
# aomenc encodes AVIF exports, aomdec and libde265 read AVIF and HEIC.
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        ffmpeg \
        exiftool \
        tzdata \
        libvips-tools \
        libheif1 \
        libheif-plugin-aomenc \
        libheif-plugin-aomdec \
        libheif-plugin-libde265 \
        libraw23 \
        libsqlite3-0 \
        gosu; \
    if [ "${TARGETARCH}" = "amd64" ]; then \
        apt-get install -y --no-install-recommends intel-media-va-driver libva-drm2 libva2; \
    fi; \
    rm -rf /var/lib/apt/lists/*

# Fail the build if AVIF encode is unavailable, instead of an export failing
# at run time.
RUN set -eux; \
    vips black /tmp/avif-probe.v 16 16; \
    vips heifsave /tmp/avif-probe.v /tmp/avif-probe.avif; \
    test -s /tmp/avif-probe.avif; \
    rm -f /tmp/avif-probe.v /tmp/avif-probe.avif

ARG APP_UID=10001
ARG APP_GID=10001
RUN groupadd --gid "${APP_GID}" app \
    && useradd --uid "${APP_UID}" --gid "${APP_GID}" --create-home --shell /usr/sbin/nologin app

WORKDIR /app

COPY --from=server /out/lumilio-server /usr/local/bin/lumilio-server
COPY deploy/docker/entrypoint.sh /usr/local/bin/lumilio-entrypoint

# The two built-in manifests: docker-http (LAN HTTP on :6680) and
# docker-caddy (loopback :6680 behind Caddy). Both keep state in
# /data/app-state and media in /data/storage.
RUN set -eux; \
    mkdir -p /app/config /data/storage /data/app-state; \
    lumilio-server config init --profile docker-http --output /app/config/docker-http.toml; \
    lumilio-server config init --profile docker-caddy --output /app/config/docker-caddy.toml; \
    chmod 0755 /usr/local/bin/lumilio-entrypoint; \
    chown -R app:app /app /data

EXPOSE 6680

ENTRYPOINT ["lumilio-entrypoint"]
CMD ["lumilio-server", "--config", "/app/config/docker-http.toml"]

############################################
# E2E runtime: the runtime plus the test manifest
############################################
FROM runtime-base AS e2e

COPY --chown=app:app e2e/support/server.e2e.toml /app/config/server.e2e.toml

############################################
# Production runtime
############################################
FROM runtime-base AS runtime
