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
compose build --pull
compose up -d --wait --wait-timeout 300
compose ps
