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

printf 'Building release files (commit=%s, date=%s)\n' "$COMMIT" "$DATE"
make -C "$ROOT_DIR" dist

printf 'Building %s\n' "$IMAGE"
docker build \
  --tag "$IMAGE" \
  "$ROOT_DIR"

printf 'Built %s\n' "$IMAGE"
