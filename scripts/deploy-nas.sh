#!/bin/sh
set -eu

SERVER_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ENV_FILE=${1:-/volume1/docker/mirrora/production.env}
case "$ENV_FILE" in
  /*) ;;
  *) ENV_FILE="$(pwd)/$ENV_FILE" ;;
esac
if [ ! -f "$ENV_FILE" ]; then
  echo "Missing production configuration: $ENV_FILE" >&2
  exit 1
fi
export MIRRORA_ENV_FILE="$ENV_FILE"
export PATH="/usr/local/bin:$PATH"
compose() {
  docker-compose --env-file "$ENV_FILE" -f "$SERVER_DIR/compose.nas.yaml" "$@"
}

# Validate without printing secrets or making Docker changes.
compose config --quiet
if [ "${2:-}" = "--check" ]; then
  echo "Compose configuration is valid. External credentials have not been tested."
  exit 0
fi
if ! docker info >/dev/null 2>&1; then
  echo "Docker is unavailable to this user. Run this script with sudo on the NAS." >&2
  exit 1
fi
# Build first, preserving the running service until both images are ready.
compose build --pull cutout server
ASSET_ORIGIN=$(compose run --rm --no-deps --entrypoint sh server -c 'printf "%s" "${VITE_ASSET_BASE_URL:-}"')
UPLOAD_DIR=
ASSET_CONTAINER=
cleanup() {
  if [ -n "$ASSET_CONTAINER" ]; then docker rm -f "$ASSET_CONTAINER" >/dev/null 2>&1 || true; fi
  if [ -n "$UPLOAD_DIR" ]; then rm -rf -- "$UPLOAD_DIR"; fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP
if [ -n "$ASSET_ORIGIN" ]; then
  RELEASE_ID=$(date -u +%Y%m%dT%H%M%SZ)-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
  export VITE_ASSET_BASE_URL="${ASSET_ORIGIN%/}/releases/$RELEASE_ID"
  export BOS_STATIC_PREFIX="releases/$RELEASE_ID"
fi
compose build --pull web
if [ -n "$ASSET_ORIGIN" ]; then
  UPLOAD_DIR=$(mktemp -d)
  ASSET_CONTAINER=$(docker create mirrora-web:nas)
  docker cp "$ASSET_CONTAINER:/opt/bos-upload/." "$UPLOAD_DIR"
  # This directory contains only public build assets. Let the non-root uploader
  # traverse and read them while keeping the container mount read-only.
  chmod -R a+rX "$UPLOAD_DIR"
  compose run --rm --no-deps -v "$UPLOAD_DIR:/assets:ro" -e BOS_STATIC_PREFIX --entrypoint mirror-sync-static server /assets
fi
# Privacy cutover requires a brief maintenance window. A failed check leaves
# the old API stopped, so it cannot expose permanent links again.
echo "Entering maintenance: securing legacy user images before starting the new API."
compose stop server
compose run --rm --no-deps --entrypoint mirror-private-assets server
compose up -d --wait --wait-timeout 300
compose ps
