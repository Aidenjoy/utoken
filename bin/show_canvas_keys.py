#!/usr/bin/env python3
"""通过画布桌面授权查看本次返回的模型 Key，仅在本机终端显示。"""

import base64
import hashlib
import http.client
import json
import re
import secrets
import shutil
import sys
import time
import webbrowser
from contextlib import closing
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qs, urlencode, urlsplit


HOST = "canvas.uyaogui.com"
AUTH = "/api/desktop-auth"
CALLBACK = "/desktop-auth/callback"
CLIENT = "yun-token-desktop"


class Callback(BaseHTTPRequestHandler):
    timeout = 3  # 浏览器预连接不能一直占住本地回调端口。

    def log_message(self, *args):
        """回调 URL 包含一次性授权码，禁用默认访问日志。"""

    def do_GET(self):
        """只接受本次授权的回调，浏览器不接收任何模型 Key。"""
        url = urlsplit(self.path)
        query = parse_qs(url.query)
        if url.path != CALLBACK or query.get("state") != [self.server.state]:
            self.send_error(400)
            return
        self.server.code = query.get("code", [""])[0]
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Referrer-Policy", "no-referrer")
        self.end_headers()
        self.wfile.write("请关闭此页，返回终端查看结果。".encode())


def exchange():
    """在浏览器完成 PKCE 授权，再向画布换取本次登录响应。"""
    verifier = secrets.token_urlsafe(32)
    digest = hashlib.sha256(verifier.encode()).digest()
    challenge = base64.urlsafe_b64encode(digest).decode().rstrip("=")
    with HTTPServer(("127.0.0.1", 0), Callback) as server:
        server.state = secrets.token_urlsafe(32)
        server.code = None
        redirect = f"http://127.0.0.1:{server.server_port}{CALLBACK}"
        query = urlencode(dict(response_type="code", client_id=CLIENT, redirect_uri=redirect,
                               state=server.state, code_challenge=challenge, code_challenge_method="S256"))
        print("请在浏览器确认画布账号后授权。登录会复用已有 Key，并可能补建缺少的 Key。")
        if not webbrowser.open(f"https://{HOST}{AUTH}/authorize?{query}"):
            sys.exit("无法打开浏览器，请在本机桌面终端运行。")
        server.timeout = 1
        deadline = time.monotonic() + 300
        while server.code is None and time.monotonic() < deadline:
            server.handle_request()
        if not re.fullmatch(r"[A-Za-z0-9_-]{43}", server.code or ""):
            sys.exit("授权已取消、超时或未收到有效授权码。")

    body = urlencode(dict(grant_type="authorization_code", client_id=CLIENT, redirect_uri=redirect,
                          code=server.code, code_verifier=verifier))
    with closing(http.client.HTTPSConnection(HOST, timeout=30)) as conn:
        conn.request("POST", AUTH + "/token", body, {"Content-Type": "application/x-www-form-urlencoded"})
        response = conn.getresponse()
        if response.status != 200:
            sys.exit(f"换码失败，HTTP {response.status}。")
        data = json.load(response)

    # 只撤销本次脚本创建的临时桌面会话，保留模型 Key 和客户端原有会话。
    token = data.pop("access_token", None)
    if token:
        try:
            with closing(http.client.HTTPSConnection(HOST, timeout=10)) as conn:
                conn.request("POST", AUTH + "/revoke", headers={"Authorization": "Bearer " + token})
                if conn.getresponse().status != 204:
                    raise OSError
        except (OSError, http.client.HTTPException):
            print("未确认本次临时会话已撤销。", file=sys.stderr)
    return data


def show(data):
    """显示完整模型 Key，旧版单视频字段仅在缺少列表时使用。"""
    rows = [("语言", data.get("language_api_key")), ("图片", data.get("image_api_key"))]
    videos = data.get("video_api_keys") or ([data] if data.get("video_api_key") else [])
    for item in videos:
        tier = "4K" if item.get("video_4k") else "普通"
        rows.append((f"视频 {item.get('video_model', '未知模型')} [{tier}]", item.get("video_api_key")))
    rows = [(label, key) for label, key in rows if key]
    if not rows:
        sys.exit("本次登录未返回模型 Key。")
    # 使用终端的备用屏幕，分屏显示以免较早的 Key 滚出可见区域。
    page_size = max(1, (shutil.get_terminal_size().lines - 4) // 3)
    try:
        print("\033[?1049h", end="")
        for start in range(0, len(rows), page_size):
            print("\033[H\033[2J", end="")
            print(f"用户 ID {(data.get('user') or {}).get('id', '未知')}  共 {len(rows)} 个模型 Key")
            for label, key in rows[start:start + page_size]:
                print("".join(c for c in label if c.isprintable()))
                print("".join(c for c in key if c.isprintable()))
            more = start + page_size < len(rows)
            if input("\n回车下一页，q 退出。" if more else "\n按回车关闭。").lower() == "q":
                break
    finally:
        print("\033[?1049l", end="", flush=True)


if __name__ == "__main__":
    if not sys.stdin.isatty() or not sys.stdout.isatty():
        sys.exit("请在本机交互终端运行，不要重定向密钥输出。")
    try:
        show(exchange())
    except (KeyboardInterrupt, EOFError):
        sys.exit("已退出。")
    except (OSError, http.client.HTTPException, ValueError) as error:
        sys.exit(f"登录请求或响应解析失败（{type(error).__name__}）。")
