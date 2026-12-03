#!/usr/bin/env bash
set -euo pipefail

harness=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
exec bash "$harness/internal/node/host/deployment/archive.sh" "$@"
