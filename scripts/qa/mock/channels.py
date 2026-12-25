"""In-memory QA channel fixtures. Only the temporary QA server and its QA clients can share these."""
import collections
import contextlib
from email import policy
from email.parser import BytesParser
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import queue
import socketserver
import threading
from urllib.parse import urlsplit


def sign(fields):
    """Match the existing epay form contract with a test-only secret."""
    plain = "&".join(f"{key}={value}" for key, value in sorted(fields.items())
                     if key not in ("sign", "sign_type") and value)
    return hashlib.md5((plain + "isolated-signing-fixture").encode()).hexdigest()


def notice(form, transaction):
    """Validate the actual order fields before creating an isolated, signed callback."""
    if form["url"] != "https://pay.example.invalid/submit.php" or sign(form["data"]) != form["data"]["sign"]:
        raise AssertionError("cashier signature or endpoint was not the local fixture")
    data = {k: form["data"][k] for k in ("money", "out_trade_no", "type", "pid")}
    data.update(trade_no=transaction, trade_status="TRADE_SUCCESS", sign_type="MD5")
    data["sign"] = sign(data)
    return data


class Mailbox(socketserver.StreamRequestHandler):
    """Receive loopback-only SMTP. Never relay mail or accept real destinations."""
    def handle(self):
        self.request.settimeout(8)
        self.wfile.write(b"220 qa.invalid ready\r\n")
        while command := self.rfile.readline(8192):
            cmd = command.split(b" ", 1)[0].strip().upper()
            if cmd == b"QUIT":
                self.wfile.write(b"221 bye\r\n")
                return
            if cmd == b"RCPT" and not command.strip().endswith(b".invalid>"):
                self.wfile.write(b"550 test recipients only\r\n")
                continue
            if cmd == b"DATA":
                self.wfile.write(b"354 send data\r\n")
                lines = []
                for _ in range(256):
                    line = self.rfile.readline(8192)
                    if line == b".\r\n":
                        msg = BytesParser(policy=policy.default).parsebytes(b"".join(lines))
                        body = msg.get_body().get_content()
                        self.server.inbox.put(body)
                        sink = getattr(self.server, "browser_mail", None)
                        if sink is not None and "qa_web@example.invalid" in str(msg.get("To", "")):
                            # Only the disposable browser mailbox, never the report directory.
                            sink.write_text(body, encoding="utf-8")
                        break
                    if not line:
                        return
                    lines.append(line)
                else:
                    return
            self.wfile.write(b"250 qa.invalid\r\n")


class Upstream(BaseHTTPRequestHandler):
    """Handle model discovery, generation and polling using only exact fixture paths."""
    def log_message(self, *_):
        # Do not write bearer headers, callback parameters or email codes in logs.
        pass

    def reply(self, obj, cost=None):
        """记录模拟渠道实际收到的本站请求号和回传实收，不保存凭据或请求正文。"""
        raw = json.dumps(obj).encode()
        self.send_response(200)
        if cost is not None:
            with self.server.lock:
                self.server.receipts.append((self.headers.get("Idempotency-Key"), cost))
            self.send_header("X-Canvas-Channel-Paid", cost)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        path = urlsplit(self.path).path
        if path == "/v1/models":
            return self.reply({"data": [{"id": "doubao-seedream-5-5", "type": "image"},
                {"id": "doubao-seedance-2.0", "type": "video"}, {"id": "glm-5.4", "type": "text"}]})
        if path == "/api/video/channel":
            return self.reply({"success": True, "message":"", "data": {"model": "doubao-seedance-2.0",
                "channel_id": 1, "channel_name": "test", "channel_type": 63, "source": "preview",
                "binding_required": True, "asset_upload_enabled": True}})
        if path.startswith("/api/v3/contents/generations/tasks/"):
            uid = path.rsplit("/", 1)[1]
            if uid == self.server.disconnect:
                # Intentionally close the TCP connection before sending a response.
                self.close_connection = True
                return
            if uid in self.server.tasks:
                return self.reply({"id": uid, **self.server.tasks[uid]})
        self.send_error(404)

    def do_POST(self):
        """只处理固定的回环生成路径，图片响应可在同一验收进程中切换以复核计量异常。"""
        size = int(self.headers.get("Content-Length", "0"))
        if not 0 < size < 100000:
            self.send_error(400)
            return
        data = json.loads(self.rfile.read(size))
        with self.server.lock:
            self.server.calls[self.path] += 1
            count = self.server.calls[self.path]
        if self.path == "/v1/images/generations" and data["model"] == "doubao-seedream-5-5":
            return self.reply(self.server.image_result, "0.01000000")
        if self.path == "/v1/chat/completions":
            return self.reply({"choices": [{"message": {"content": "qa"}}], "usage": {
                "prompt_tokens": 800, "completion_tokens": 200, "total_tokens": 1000}})
        if self.path == "/api/v3/contents/generations/tasks":
            uid = "video" + str(count)
            self.server.tasks[uid] = {"status": "running"}
            return self.reply({"id": uid})
        self.send_error(404)


@contextlib.contextmanager
def channels():
    """Bind dynamic IPv4 ports before handing them to either server instance."""
    with ThreadingHTTPServer(("127.0.0.1", 0), Upstream) as http, \
            socketserver.ThreadingTCPServer(("127.0.0.1", 0), Mailbox) as mail:
        mail.inbox = queue.Queue()
        mail.daemon_threads = True
        http.disconnect = None
        http.lock, http.calls, http.tasks = threading.Lock(), collections.Counter(), {}
        http.receipts = []
        http.image_result = {"data": [{"url": "https://qa.invalid/test.png"}]}
        for server in (http, mail):
            server.address = "127.0.0.1:%d" % server.server_port if server is http else "127.0.0.1:%d" % server.server_address[1]
            threading.Thread(target=server.serve_forever, daemon=True).start()
        http.mail = mail
        try:
            yield http
        finally:
            http.shutdown()
            mail.shutdown()
