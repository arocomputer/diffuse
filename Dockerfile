# Native builds retain a C toolchain for race tests and future tree-sitter use.
# Multi-architecture CI builds on native runners; no static-binary promise yet.
FROM golang:1.27.3-trixie@sha256:c65ecfe613b539ac74c62a4c3b2c27e8f8a6076384c8f27e8a3c0f3be17cc385 AS build
WORKDIR /build
ENV GOTOOLCHAIN=local GOFLAGS=-mod=readonly CGO_ENABLED=1
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY src/ ./src/
RUN --network=none --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... \
    && go test -race -count=1 ./... \
    && go build -trimpath -o /out/diffuse ./src/cli

# Disposable database integration target, not a deployable application service.
FROM build AS integration
RUN apt-get update \
    && apt-get install --no-install-recommends --yes postgresql-17 \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 diffuse \
    && useradd --uid 10001 --gid diffuse --no-create-home --home-dir /tmp --shell /usr/sbin/nologin diffuse
RUN --network=none --mount=type=cache,target=/root/.cache/go-build \
    go test -c -race -tags=integration -o /out/store.test ./src/store
COPY scripts/integration.sh ./scripts/integration.sh
ENV DIFFUSE_TEST_BINARY=/out/store.test DIFFUSE_TEST_CLI=/out/diffuse HOME=/tmp
USER 10001:10001
CMD ["/bin/sh", "scripts/integration.sh"]

# Git and CA roots are deliberate runtime dependencies of repository handling.
# This is NOT an agent sandbox; do not add vendor credentials or a Docker socket.
FROM debian:trixie-slim@sha256:f6b08b09a05725f9431502d3b5714f5c4576e82c1a84fa1debe0c24a7e0c3ec4
RUN apt-get update \
    && apt-get install --no-install-recommends --yes ca-certificates git \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 diffuse \
    && useradd --uid 10001 --gid diffuse --no-create-home --home-dir /var/lib/diffuse --shell /usr/sbin/nologin diffuse \
    && install -d --owner=diffuse --group=diffuse --mode=0700 /var/lib/diffuse
COPY --from=build /out/diffuse /usr/local/bin/diffuse
ENV HOME=/var/lib/diffuse
WORKDIR /var/lib/diffuse
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/diffuse"]
CMD ["help"]
