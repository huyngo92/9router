#!/usr/bin/env sh
set -eu

DATA_DIR="${ONEHUB_DATA_DIR:-/app/data}"
CONFIG_FILE="${ONEHUB_CONFIG_PATH:-${DATA_DIR}/config.yaml}"

mkdir -p "${DATA_DIR}" "${DATA_DIR}/auths" /app/plugins

# If custom CLI arguments are passed (e.g. "discover" or "--help"), forward directly.
if [ "$#" -gt 0 ]; then
    exec /app/onehub-proxy "$@"
fi

# Note: cmd/server automatically bootstraps ${CONFIG_FILE} on first boot when missing
# and applies HOST, PORT, MANAGEMENT_PASSWORD, and ONEHUB_API_KEY overrides.
exec /app/onehub-proxy --config "${CONFIG_FILE}"
