#!/bin/sh
set -eu

IMAGE="registry.lab.kikoretrospace.com.br/krs-rackward:latest"
ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

if command -v git >/dev/null 2>&1 && git -C "$ROOT_DIR" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  COMMIT=$(git -C "$ROOT_DIR" rev-parse --short HEAD)
else
  COMMIT=unknown
fi
DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)

printf 'Building %s (commit=%s, date=%s)\n' "$IMAGE" "$COMMIT" "$DATE"
docker build \
  --build-arg "COMMIT=$COMMIT" \
  --build-arg "DATE=$DATE" \
  --build-arg "VERSION=v$(cat "$ROOT_DIR/VERSION")" \
  --tag "$IMAGE" \
  "$ROOT_DIR"

printf 'Built %s\n' "$IMAGE"
