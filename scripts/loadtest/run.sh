#!/usr/bin/env bash
# 从任意目录运行。绝不 source 项目的 .env，也不启动线上二进制。
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
test -f go.mod && test -f router/relay-router.go || { echo '缺少项目源码' >&2; exit 1; }
command -v go >/dev/null || { echo '需要 go.mod 要求的 Go 工具链' >&2; exit 1; }
if [[ -r /proc/meminfo && "$*" != *--report-only* && "$*" != *--help* ]]; then
  awk '/^MemAvailable:/ && $2 < 524288 { exit 1 }' /proc/meminfo || { echo '可用内存不足 512 MiB，取消编译' >&2; exit 1; }
fi
dir=scripts/loadtest/.cache
mkdir -p "$dir"
# 只用预置工具链和依赖，不在压测窗口拉取模块或使用私有 VCS。
export GOPROXY=off GONOPROXY=none GOVCS='*:off' GOTOOLCHAIN=local
# 限制首次构建的并发度，避免在业务机上抢占所有核心。
GOMAXPROCS=2 nice -n 10 go build -p 2 -mod=readonly -o "$dir/loadtest" ./scripts/loadtest
exec "$dir/loadtest" "$@"
