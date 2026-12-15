#!/bin/bash
# ------------------------------------------------------------------
# New API 生产环境停止脚本
# 用法: ./deploy/stop.sh
# ------------------------------------------------------------------
set -e

APP_NAME="new-api"
APP_DIR="$(cd "$(dirname "$0")/.." && pwd)"
PID_FILE="$APP_DIR/$APP_NAME.pid"

# ---- 优雅退出窗口 ------------------------------------------------
# 进程收到 SIGTERM 后 main.go 会 srv.Shutdown 等在途请求/SSE 收尾，
# 窗口为 SHUTDOWN_TIMEOUT_SECONDS（默认 120s，可被 .env 覆盖）。
# 本脚本等待预算必须覆盖该窗口并留余量：否则会在流式请求中途 kill -9，
# 上游已生成扣费而本地落不了消费日志（对账"仅上游有"行）。
# 取值优先级与 godotenv 一致：shell 环境变量 > .env > 默认 120。
DRAIN_SECONDS="${SHUTDOWN_TIMEOUT_SECONDS:-}"
if [ -z "$DRAIN_SECONDS" ] && [ -f "$APP_DIR/.env" ]; then
  DRAIN_SECONDS=$(sed -n 's/^[[:space:]]*SHUTDOWN_TIMEOUT_SECONDS[[:space:]]*=[[:space:]]*//p' "$APP_DIR/.env" | tail -n 1 | tr -d "[:space:]\"'")
fi
case "$DRAIN_SECONDS" in
  ''|*[!0-9]*) DRAIN_SECONDS=120 ;;
esac
WAIT_SECONDS=$((DRAIN_SECONDS + 15))

# ---- 定位进程 ----------------------------------------------------
PID=""
if [ -f "$PID_FILE" ]; then
  PID=$(cat "$PID_FILE")
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "[WARN] PID 文件残留（进程 $PID 不存在），清理"
    rm -f "$PID_FILE"
    PID=""
  fi
fi
if [ -z "$PID" ]; then
  # PID 文件丢失但进程仍在（如手工启动）：按进程名精确匹配兜底，
  # 保证 auto.sh 升级总能停掉旧进程，而不是再起一个撞端口的新进程。
  CANDIDATES=$(pgrep -x "$APP_NAME" || true)
  if [ -n "$CANDIDATES" ]; then
    COUNT=$(printf '%s\n' "$CANDIDATES" | wc -l | tr -d ' ')
    if [ "$COUNT" -ne 1 ]; then
      echo "[ERROR] 发现 $COUNT 个 $APP_NAME 进程，无法确定停止目标: $CANDIDATES"
      exit 1
    fi
    PID="$CANDIDATES"
    echo "[WARN] 无有效 PID 文件，按进程名定位到 PID $PID"
  else
    echo "[WARN] $APP_NAME 未在运行"
    exit 0
  fi
fi

# ---- 优雅停止 (SIGTERM) ------------------------------------------
echo "[INFO] 停止 $APP_NAME (PID: $PID)，等待预算 ${WAIT_SECONDS}s（进程排水 ${DRAIN_SECONDS}s + 余量 15s）..."
kill "$PID"

for i in $(seq 1 "$WAIT_SECONDS"); do
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "[OK] $APP_NAME 已优雅停止（等待 ${i}s）"
    rm -f "$PID_FILE"
    exit 0
  fi
  if [ $((i % 15)) -eq 0 ]; then
    echo "[INFO] 在途请求收尾中... ${i}/${WAIT_SECONDS}s"
  fi
  sleep 1
done

# ---- 强制停止 (SIGKILL)：仅当超出排水窗口仍未退出（真卡死）---------
echo "[WARN] 超过 ${WAIT_SECONDS}s 仍未退出，强制终止（在途请求将中断）..."
kill -9 "$PID" 2>/dev/null || true
sleep 1
rm -f "$PID_FILE"
echo "[OK] $APP_NAME 已强制停止"