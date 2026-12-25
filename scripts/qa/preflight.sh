#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
for command in go git bun node python3; do
  command -v "$command" >/dev/null || { echo "缺少 $command" >&2; exit 1; }
done
exec python3 -E -B scripts/qa/preflight.py
