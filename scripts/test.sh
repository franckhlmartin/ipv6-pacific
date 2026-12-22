#!/usr/bin/env bash
# Run the Pacific / Caribbean monitor test suite with a final pass/skip/fail summary.
# Usage (from repo root or anywhere):
#   ./scripts/test.sh            # quiet: FAIL/SKIP lines + summary
#   ./scripts/test.sh -v         # compact: internal/httpserver  ....S
#   ./scripts/test.sh -vv        # full: go test -v (every RUN/PASS + logs)
#   ./scripts/test.sh ./internal/httpserver/... -run SecurityHeaders
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
if [[ -f .env.local ]]; then
  set -a
  # shellcheck disable=SC1091
  . ./.env.local
  set +a
fi
exec go run ./scripts/gotest "$@"
