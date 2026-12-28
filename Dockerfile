# syntax=docker/dockerfile:1
# The release's own static binary in an image without a shell (decision 0149). It is copied in, not built here:
#   make dist && docker build -t rackward .
# No RUN lines, so the arm64 image needs no emulation.
#
# The tag isn't pinned to a digest: every release gets the current CA certificates and time zones.
FROM gcr.io/distroless/static-debian13:nonroot
ARG TARGETARCH

LABEL org.opencontainers.image.title="Rackward" \
      org.opencontainers.image.description="Keeps watch over your rack, and charts every port in it" \
      org.opencontainers.image.source="https://github.com/Bestbow35/rackward" \
      org.opencontainers.image.licenses="AGPL-3.0"

COPY --chmod=0755 dist/rackward-linux-${TARGETARCH} /usr/local/bin/rackward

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
