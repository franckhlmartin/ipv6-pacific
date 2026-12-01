#!/usr/bin/env bash
# Start the collector for a region.
# Usage:
#   ./scripts/start_collector.sh -run-once
#   ./scripts/start_collector.sh pacific -run-once
#   ./scripts/start_collector.sh caribbean -run-once -country=JM
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ! -f go.mod ]] || [[ ! -d cmd/collector ]]; then
  echo "Run from project root (go.mod and cmd/collector required)."
  exit 1
fi

# shellcheck source=region_env.sh
source "$(dirname "$0")/region_env.sh"
region_env_setup "collector" "$@"
set -- "${REGION_ENV_REMAINING_ARGS[@]+"${REGION_ENV_REMAINING_ARGS[@]}"}"

# Local/dev only: shorter measurement timeouts when unset. Production systemd leaves
# these unset so internal/checks DefaultConfig applies (5s / 15s / 10s / 120s).
: "${DNS_TIMEOUT:=3s}"
: "${HTTP_CLIENT_TIMEOUT:=5s}"
: "${SMTP_TIMEOUT:=3s}"
: "${CHECK_DOMAIN_DEADLINE:=45s}"
export DNS_TIMEOUT HTTP_CLIENT_TIMEOUT SMTP_TIMEOUT CHECK_DOMAIN_DEADLINE

echo "Starting collector REGION=${REGION} DATA_DIR=${DATA_DIR} DNS_TIMEOUT=${DNS_TIMEOUT} HTTP_CLIENT_TIMEOUT=${HTTP_CLIENT_TIMEOUT} SMTP_TIMEOUT=${SMTP_TIMEOUT} CHECK_DOMAIN_DEADLINE=${CHECK_DOMAIN_DEADLINE} $*"
exec go run ./cmd/collector/ "$@"
