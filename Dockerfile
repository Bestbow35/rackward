# syntax=docker/dockerfile:1

# Build the web UI and static Rackward binary inside Docker. BuildKit supplies TARGETARCH
# so one Dockerfile works for both linux/amd64 and linux/arm64.
FROM golang:1.27.5-bookworm AS builder
ARG TARGETARCH
ARG VERSION
ARG COMMIT=unknown
ARG DATE

WORKDIR /src

# Node 22 is required by the web build. npm is included in the Node image.
COPY --from=node:22-bookworm-slim /usr/local/ /usr/local/

COPY go.mod go.sum ./
RUN go mod download

COPY web/package.json web/package-lock.json ./web/
RUN cd web && npm ci --no-audit --no-fund

COPY . .
RUN cd web && npm run build

RUN test -n "$DATE" || DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ); \
    VERSION="${VERSION:-v$(cat VERSION)}"; \
    CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" go build -trimpath \
      -ldflags "-s -w -X main.version=$VERSION -X main.commit=$COMMIT -X main.date=$DATE" \
      -o /out/rackward ./cmd/rackward

# The final image has no shell or build toolchain.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="Rackward" \
      org.opencontainers.image.description="Keeps watch over your rack, and charts every port in it" \
      org.opencontainers.image.source="https://github.com/Bestbow35/rackward" \
      org.opencontainers.image.licenses="AGPL-3.0"

COPY --from=builder --chmod=0755 /out/rackward /usr/local/bin/rackward

# An empty config is all defaults; mount your own over it.
COPY <<EOT /etc/rackward/config.yaml
# All defaults. Reference: config.example.yaml in the repository.
EOT

# The folder has to exist with the right owner, or a new volume on it belongs to root.
COPY --chown=65532:65532 --chmod=0750 <<EOT /var/lib/rackward/.keep
EOT

# The database's place is fixed here, so a config without storage.path (or with another one) can't put it
# outside the volume.
ENV RACKWARD_CONFIG=/etc/rackward/config.yaml \
    RACKWARD_STORAGE_PATH=/var/lib/rackward/rackward.db

WORKDIR /var/lib/rackward
VOLUME /var/lib/rackward
EXPOSE 8080 5514/tcp 5514/udp
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/rackward"]
# Runs `serve` and puts the version before it back when an update doesn't start (decision 0150).
CMD ["container"]
