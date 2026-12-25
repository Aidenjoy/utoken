#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
umask 077
exec python3 -E -B scripts/qa/run.py
