#!/bin/bash
# ------------------------------------------------------------------
# New API 生产环境启动脚本
# 用法: ./deploy/start.sh
# ------------------------------------------------------------------
set -e

# ---- 配置 --------------------------------------------------------
APP_NAME="new-api"
APP_BIN="./new-api"                  # 编译产物路径（项目根目录）
APP_DIR="$(cd "$(dirname "$0")/.." && pwd)"  # 项目根目录
PID_FILE="$APP_DIR/$APP_NAME.pid"
ERR_LOG_FILE="$APP_DIR/$APP_NAME.err.log"

cd "$APP_DIR"

# ---- 检查是否已运行 ------------------------------------------------
if [ -f "$PID_FILE" ]; then
  PID=$(cat "$PID_FILE")
  if kill -0 "$PID" 2>/dev/null; then
    echo "[ERROR] $APP_NAME 已在运行 (PID: $PID)"
    exit 1
  else
    echo "[WARN] 残留 PID 文件已清理"
    rm -f "$PID_FILE"
  fi
fi

# ---- 检查二进制文件 ------------------------------------------------
if [ ! -f "$APP_BIN" ]; then
  echo "[ERROR] 找不到 $APP_BIN，请先执行编译：go build -o new-api"
  exit 1
fi

# ---- 启动 --------------------------------------------------------
# stdout 丢弃：业务日志由应用写入 logs/ 下的 oneapi-*.log，不再重复落盘。
# stderr 保留：panic 堆栈与 SetupLogger 之前的标准库日志（正常为空）。
echo "[INFO] 启动 $APP_NAME ..."
nohup "$APP_BIN" > /dev/null 2>> "$ERR_LOG_FILE" &
PID=$!
echo $PID > "$PID_FILE"

sleep 1

if kill -0 "$PID" 2>/dev/null; then
  echo "[OK] $APP_NAME 启动成功 (PID: $PID)"
  echo "[INFO] 业务日志: $APP_DIR/logs/  错误输出: $ERR_LOG_FILE"
else
  echo "[ERROR] $APP_NAME 启动失败，请查看错误日志: $ERR_LOG_FILE"
  rm -f "$PID_FILE"
  exit 1
fi
