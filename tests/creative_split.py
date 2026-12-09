"""Local two-site acceptance test. Pass the built gateway binary and optionally --sqlite.
Starts private MySQL (Unix socket), Redis, origin, creative, and a local image provider.
Never accepts a database DSN, payment credential or provider URL from the environment.
"""
import argparse
import contextlib
import concurrent.futures
import sqlite3
import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


class Client:
    def __init__(self, origin):
        self.origin = origin
        self.uid = 0
        self.jar = http.cookiejar.CookieJar()
        self.http = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(),
                                                urllib.request.HTTPCookieProcessor(self.jar))

    def request(self, method, path, body=None, **headers):
        if self.uid:
            headers.setdefault("New-Api-User", str(self.uid))
        headers["Content-Type"] = "application/json"
        req = urllib.request.Request(self.origin + path, method=method, headers=headers,
                                     data=None if body is None else json.dumps(body).encode())
        try:
            resp = self.http.open(req, timeout=15)
        except urllib.error.HTTPError as error:
            resp = error
        with resp:
            return resp.status, resp.read(), resp.headers

    def api(self, method, path, body=None):
        code, raw, _ = self.request(method, path, body)
        assert code == 200, (path, code, raw[:500])
        result = json.loads(raw)
        assert result["success"], (path, result.get("message"))
        return result.get("data")


class MockImage(BaseHTTPRequestHandler):
    calls = 0
    video_submits = 0
    video_polls = 0
    accept_without_reply = False
    release_response = threading.Event()

    def do_POST(self):
        if self.path == "/oauth/token":
            body = urllib.parse.parse_qs(self.rfile.read(int(self.headers["Content-Length"])).decode())
            assert body["code"] == ["fixture-code"], body
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b'{"access_token":"fixture-token","token_type":"Bearer"}')
            return
        if self.path == "/v1/videos":
            self.rfile.read(int(self.headers["Content-Length"]))
            MockImage.video_submits += 1
            if MockImage.accept_without_reply:
                MockImage.release_response.wait(timeout=20)
                return
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b'{"id":"mock-video","status":"queued"}')
            return
        assert self.path == "/v1/images/generations"
        data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert data["model"] == "dall-e-3"
        MockImage.calls += 1
        if data.get("prompt") == "fixture-failure":
            self.send_error(503)
            return
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"created":1,"data":[{"b64_json":"AQID"}]}')

    def do_GET(self):
        if self.path == "/oauth/userinfo":
            assert self.headers["Authorization"] == "Bearer fixture-token"
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b'{"sub":"fixture-identity","preferred_username":"fixtureoauth","email":"fixture@example.invalid"}')
            return
        assert self.path == "/v1/videos/mock-video"
        MockImage.video_polls += 1
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'{"id":"mock-video","status":"failed","error":{"message":"fixture failure"}}')

    def log_message(self, *args):
        pass


def oauth_check(origin, mock_port):
    issuer = f"http://127.0.0.1:{mock_port}/oauth"
    origin.api("POST", "/api/custom-oauth-provider/", {
        "name": "Fixture OAuth", "slug": "fixture-oauth", "enabled": True,
        "client_id": "fixture", "client_secret": "fixture", "authorization_endpoint": issuer + "/authorize",
        "token_endpoint": issuer + "/token", "user_info_endpoint": issuer + "/userinfo",
        "user_id_field": "sub", "username_field": "preferred_username", "email_field": "email",
    })
    oauth = Client(origin.origin)
    state = oauth.api("GET", "/api/oauth/state")
    assert oauth.request("GET", "/api/oauth/fixture-oauth?state=wrong&code=fixture-code")[0] == 403
    callback = oauth.api("GET", f"/api/oauth/fixture-oauth?state={state}&code=fixture-code")
    oauth.uid = callback["id"]
    assert oauth.api("GET", "/api/user/self")["id"] == oauth.uid
    assert oauth.uid != origin.uid


def eventually(check, process):
    for _ in range(360):
        assert process.poll() is None, f"process exited ({process.returncode})"
        try:
            if check():
                return
        except OSError:
            pass
        time.sleep(.2)
    raise AssertionError("local fixture startup timed out")


def run(binary, sqlite, origin_binary=None):
    with tempfile.TemporaryDirectory(prefix="creative-it-", dir="/tmp") as work, contextlib.ExitStack() as stack:
        work = Path(work)
        env = {"PATH": os.environ["PATH"], "HOME": str(work), "TMPDIR": str(work)}
        processes = []

        def start(name, args, extra=None):
            log = stack.enter_context((work / (name + ".log")).open("w+"))
            process = subprocess.Popen(args, env={**env, **(extra or {})}, cwd=work, stdout=log, stderr=log)
            def stop():
                if process.poll() is None:
                    process.terminate()
                    try:
                        process.wait(timeout=12)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait()
            stack.callback(stop)
            processes.append((name, process, log))
            return process

        def dbtool(name):
            return shutil.which(name) or str(Path("/usr/local/mysql/bin") / name)

        db = {"SQLITE_PATH": str(work / "test.db")}
        if not sqlite:
            datadir = str(work / "mysql")
            mysqld = [dbtool("mysqld"), "--no-defaults", "--datadir=" + datadir]
            subprocess.run(mysqld + ["--initialize-insecure"], cwd=work, env=env, check=True,
                           stdout=subprocess.DEVNULL)
            sock = str(work / "db.sock")
            mysql = start("mysql", mysqld + ["--socket=" + sock, "--skip-networking", "--mysqlx=OFF",
                                              "--pid-file=" + str(work / "db.pid")])
            cli = [dbtool("mysql"), "--no-defaults", "--protocol=SOCKET", "--socket=" + sock, "-uroot"]
            eventually(lambda: subprocess.run(cli + ["-e", "SELECT 1"], env=env, capture_output=True).returncode == 0, mysql)
            subprocess.run(cli + ["-e", "CREATE DATABASE creative_it CHARACTER SET utf8mb4"], env=env, check=True)
            db = {"SQL_DSN": f"root@unix({sock})/creative_it?charset=utf8mb4&parseTime=True"}
        def sql(statement):
            if sqlite:
                with sqlite3.connect(db["SQLITE_PATH"]) as con:
                    rows = con.execute(statement).fetchall()
                    return str(rows[0][0]) if rows else ""
            return subprocess.check_output(cli + ["-N", "creative_it", "-e", statement], env=env, text=True).strip()

        redis_port = port()
        redis = start("redis", ["redis-server", "--bind", "127.0.0.1", "--port", str(redis_port),
                                "--save", "", "--appendonly", "no"])
        eventually(lambda: subprocess.run(["redis-cli", "-p", str(redis_port), "ping"], capture_output=True).stdout.strip() == b"PONG", redis)
        mock = ThreadingHTTPServer(("127.0.0.1", 0), MockImage)
        threading.Thread(target=mock.serve_forever, daemon=True).start()
        stack.callback(mock.server_close)
        stack.callback(mock.shutdown)
        origin_port, creative_port = port(), port()
        origin = Client(f"http://127.0.0.1:{origin_port}")
        creative = Client(f"http://localhost:{creative_port}")
        shared = {**db, "SESSION_SECRET": secrets.token_hex(32), "LISTEN_HOST": "127.0.0.1",
                  "REDIS_CONN_STRING": f"redis://127.0.0.1:{redis_port}/0", "UPDATE_TASK": "false",
                  "CRITICAL_RATE_LIMIT_ENABLE": "false", "GLOBAL_API_RATE_LIMIT_ENABLE": "false",
                  "GLOBAL_WEB_RATE_LIMIT_ENABLE": "false", "SYNC_FREQUENCY": "1", "BATCH_UPDATE_ENABLED": "false"}
        password = secrets.token_hex(8)
        login = {"username": "fixtureadmin", "password": password}
        try:
            full = start("origin", [origin_binary or binary], {**shared, "APP_MODE": "full", "PORT": str(origin_port)})
            eventually(lambda: origin.request("GET", "/healthz")[0] == 200, full)
            origin.api("POST", "/api/setup", {**login, "confirmPassword": password})
            origin.uid = origin.api("POST", "/api/user/login", login)["id"]
            sql("INSERT INTO options (`key`,value) VALUES ('performance_setting.monitor_disk_threshold','100')")
            config = {**shared, "APP_MODE": "creative", "PORT": str(creative_port),
                      "CREATIVE_BASE_URL": creative.origin, "UTOKEN_BASE_URL": origin.origin}
            runtime = start("creative", [binary], config)
            eventually(lambda: creative.request("GET", "/healthz")[0] == 200, runtime)
            assert creative.api("GET", "/api/status")["app_mode"] == "creative"
            assert creative.request("GET", "/api/director/settings")[0] == 401
            creative.uid = creative.api("POST", "/api/user/login", login)["id"]
            assert next(c for c in origin.jar if c.name == "session").domain != next(c for c in creative.jar if c.name == "creative_session").domain
            assert not any(c.name == "session" for c in creative.jar)
            assert creative.request("GET", "/api/oauth/state")[0] == 404
            assert creative.request("GET", "/api/oauth/github?state=invalid")[0] == 404
            assert origin.request("GET", "/api/oauth/github?state=invalid")[0] == 403
            oauth_check(origin, mock.server_port)
            print("PASS: loopback OAuth exchange and userinfo callback on origin, invalid state, separate site cookies")
            assert creative.api("GET", "/api/user/self")["id"] == origin.uid
            creative.api("GET", "/api/user/self/wallet_summary")
            creative.api("POST", "/api/user/register", {"username": "creativeuser", "password": password})
            other = Client(creative.origin)
            other.uid = other.api("POST", "/api/user/login", {"username": "creativeuser", "password": password})["id"]
            project = creative.api("POST", "/api/canvas/project", {"title": "Fixture"})["id"]
            assert not json.loads(other.request("GET", f"/api/canvas/project?id={project}")[1])["success"]
            assert other.request("GET", "/api/director/settings", **{"New-Api-User": str(origin.uid)})[0] == 401
            assert creative.request("POST", "/api/canvas/project", {}, Origin="https://cross.invalid")[0] == 403
            assert creative.request("GET", "/account/wallet")[2]["Location"] == origin.origin + "/wallet"
            for method, path in [("POST", "/api/setup"), ("GET", "/api/option/"), ("POST", "/v1/images/generations"),
                                 ("POST", "/pg/chat/completions"), ("GET", "/pg/assets"), ("GET", "/api/setup"), ("POST", "/api/user/pay"), ("POST", "/api/stripe/webhook")]:
                assert creative.request(method, path)[0] == 404, path
            workbenches = {
                "try-on": ("model-studio", "free", "multi", "duo"),
                "viral-hero": ("hero-design", "hero-set", "detail-page", "detail-images"),
                "viral-design": ("fashion", "merchandise", "food", "packaging"),
            }
            for group, pages in workbenches.items():
                for page in pages:
                    assert creative.request("GET", f"/{group}/{page}")[0] == 200, (group, page)
            for page in ("/canvas", "/director/drama", "/director/assets", "/director/settings"):
                assert creative.request("GET", page)[0] == 200, page
            origin.api("POST", "/api/channel/", {"mode": "single", "channel": {"name": "fixture", "key": "fixture",
                       "type": 1, "status": 1, "group": "default", "models": "dall-e-3",
                       "base_url": f"http://127.0.0.1:{mock.server_port}"}})
            origin.api("POST","/api/channel/",{"mode":"single","channel":{"name":"invalid account upstream","type":1,
                       "status":1,"group":"default","models":"gpt-image-1","key":"fixture","base_url":origin.origin}})
            origin.api("POST", "/api/token/", {"name":"image", "key_type":"image","unlimited_quota":True})
            token = creative.api("GET", "/api/token/?p=1&size=20")["items"][0]["id"]
            origin.api("POST", "/api/channel/", {"mode":"single","channel":{"name":"mock-video","key":"fixture",
                       "settings":json.dumps({"asset_upload_protocol":"relay"}),"type":55,"status":1,"group":"default","models":"sora-2",
                       "model_mapping":json.dumps({"sora-2":"sora-2"}),
                       "setting":json.dumps({"model_route_configs":{"sora-2":{"priority":1}}}),
                       "base_url":f"http://127.0.0.1:{mock.server_port}"}})
            origin.api("POST", "/api/token/", {"name":"video","channel_id":int(sql("SELECT id FROM channels WHERE name='mock-video'")),"unlimited_quota":True})
            video_token = next(t["id"] for t in creative.api("GET","/api/token/?p=1&size=20")["items"] if t["name"]=="video")
            creative.api("PUT", "/api/director/settings", {"imageModel":"dall-e-3","imageTokenId":token,
                         "videoModel":"sora-2","videoTokenId":video_token})
            creative.api("GET", "/api/director/settings")
            quota_sql = f"SELECT quota FROM users WHERE id={creative.uid}"
            starting_quota = int(sql(quota_sql))
            # Grant the second user fixture-only subscription points without an order.
            now = int(time.time())
            sql("INSERT INTO subscription_plans (id,title,total_amount) VALUES (1,'Fixture',10000000)")
            sql("INSERT INTO user_subscriptions (user_id,plan_id,points_ratio,gross_profit_percent,amount_total,amount_used,start_time,end_time,status,source,allow_wallet_overflow) "
                f"VALUES ({other.uid},1,1,0,10000000,0,{now-60},{now+86400},'active','admin',0)")
            origin.api("PUT", "/api/option/", {"key": "SystemName", "value": "Fixture updated"})
            eventually(lambda: creative.api("GET", "/api/status")["system_name"] == "Fixture updated", runtime)
            # Both services consume the fixture user's shared wallet, before taking the origin offline.
            fixture_image = {"model":"dall-e-3","prompt":"fixture","size":"1024x1024","n":1}
            origin_code, origin_raw, _ = origin.request("POST", "/pg/images/generations", fixture_image)
            assert origin_code == 200, (origin_code, origin_raw[:400])
            origin_cost = starting_quota - int(sql(quota_sql))
            assert origin_cost > 0
            starting_quota -= origin_cost
            MockImage.calls = 0
            # The account site is now offline. A successful model call proves local execution.
            full.terminate()
            full.wait(timeout=15)
            time.sleep(2)
            code, raw, _ = creative.request("POST","/pg/images/generations",{"model":"gpt-image-1","prompt":"fixture","n":1})
            assert code == 503 and b"account origin" in raw
            code, raw, _ = creative.request("POST", "/pg/images/generations",
                                            {"model":"dall-e-3","prompt":"fixture","size":"1024x1024","n":1})
            assert code == 200 and json.loads(raw)["data"][0]["b64_json"] == "AQID", (code,raw[:500])
            assert MockImage.calls == 1
            cost = starting_quota - int(sql(quota_sql))
            assert cost == origin_cost, "the two sites charged different wallet prices"
            image_body = {"model":"dall-e-3","prompt":"fixture","size":"1024x1024","n":1}
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                responses = list(pool.map(lambda _: creative.request("POST", "/pg/images/generations", image_body), range(2)))
            assert all(resp[0] == 200 for resp in responses), responses
            assert starting_quota - int(sql(quota_sql)) == cost * 3
            code, raw, _ = other.request("POST", "/pg/images/generations", image_body)
            assert code == 200, (code,raw[:500])
            points_sql = f"SELECT amount_used FROM user_subscriptions WHERE user_id={other.uid}"
            used = int(sql(points_sql))
            assert used > 0, "subscription was not billed"
            for client in [creative,other]:
                assert client.request("POST", "/pg/images/generations", {**image_body,"prompt":"fixture-failure"})[0] != 200
            eventually(lambda: int(sql(points_sql)) == used and int(sql(quota_sql)) == starting_quota-cost*3, runtime)
            image_submit = {"kind":"image","projectId":project,"nodeId":"local","prompt":"fixture","size":"1024x1024"}
            headers = {"Idempotency-Key": str(uuid.uuid4())}
            first = creative.request("POST","/api/canvas/generate",image_submit,**headers)
            generation = json.loads(first[1])["data"]["generationId"]
            replay = creative.request("POST","/api/canvas/generate",image_submit,**headers)
            assert first[:2] == replay[:2], "repeated submission must return the same generation"
            assert creative.request("POST","/api/canvas/generate",{**image_submit,"prompt":"different"},**headers)[0] == 409
            def canvas_done():
                result = creative.api("GET",f"/api/canvas/generation?id={generation}")
                assert result["status"] != "failed", result.get("errorMsg")
                return result["status"] == "success"
            eventually(canvas_done, runtime)
            before_video = int(sql(quota_sql))
            video = creative.api("POST","/api/canvas/generate",{"kind":"video","projectId":project,"nodeId":"video","prompt":"fixture","duration":4})["generationId"]
            # Preserve an accepted, billed task across an abrupt process loss. The
            # successor waits for the real lease to expire rather than deleting it.
            eventually(lambda: bool(creative.api("GET",f"/api/canvas/generation?id={video}")["taskId"]),runtime)
            assert int(sql(quota_sql)) < before_video
            # A second fixture request is accepted but the response is held while the process dies.
            MockImage.accept_without_reply = True
            uncertain = creative.api("POST","/api/canvas/generate",{"kind":"video","projectId":project,"nodeId":"uncertain","prompt":"fixture","duration":4})["generationId"]
            eventually(lambda: MockImage.video_submits == 2, runtime)
            redis_cli = ["redis-cli","-p",str(redis_port)]
            rows = subprocess.check_output(redis_cli + ["HGETALL", "creative:video-submissions:v1"], text=True).splitlines()
            pending = next((task, json.loads(raw)) for task, raw in zip(rows[::2], rows[1::2])
                           if json.loads(raw)["reference"] == f"canvas:{uncertain}:0")
            assert pending[1]["status"] == "dispatching" and pending[1]["pre_consumed"] > 0
            assert sql(f"SELECT COUNT(*) FROM tasks WHERE task_id='{pending[0]}'") == "0"
            runtime.kill()
            runtime.wait(timeout=10)
            MockImage.release_response.set()
            standby = start("standby",[binary],config)
            assert standby.wait(timeout=10) != 0
            assert "holds the Redis lease" in (work/"standby.log").read_text()
            eventually(lambda: subprocess.check_output(redis_cli+["EXISTS","creative:executor:v1"]).strip()==b"0",redis)
            if not sqlite:
                # Inject a failed wallet credit after the task has reached its terminal status.
                sql("CREATE TRIGGER hold_refund BEFORE UPDATE ON users FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture rollback'")
            runtime = start("recovered",[binary],config)
            eventually(lambda: creative.request("GET","/healthz")[0]==200,runtime)
            def video_done():
                generation = creative.api("GET",f"/api/canvas/generation?id={video}")
                if generation["status"] == "failed":
                    assert MockImage.video_submits == 2 and MockImage.video_polls == 1, generation
                    assert generation["taskId"].startswith("task_creative-")
                    return True
                return False
            eventually(video_done,runtime)
            if not sqlite:
                owed = "SELECT quota FROM tasks WHERE task_id LIKE 'task_creative-%' AND status='FAILURE'"
                assert int(sql(owed)) > 0, "failed credit must roll back the quota claim"
                assert int(sql(quota_sql)) < before_video
                sql("DROP TRIGGER hold_refund")
            # The interrupted submission's precharge remains for manual reconciliation.
            eventually(lambda: int(sql(quota_sql)) == before_video - pending[1]["pre_consumed"],runtime)
            stopped = creative.api("GET", f"/api/canvas/generation?id={uncertain}")
            assert stopped["status"] == "failed" and pending[0] in stopped["errorMsg"]
            assert "creative video reconciliation required task=" + pending[0] in (work / "recovered.log").read_text()
            assert subprocess.check_output(redis_cli + ["HEXISTS", "creative:video-submissions:v1", pending[0]]).strip() == b"1"
            print("PASS: upstream accepted without a persisted ID, journal and warning survived takeover, no resubmission")
            assert int(sql("SELECT COUNT(*) FROM subscription_orders")) == 0
            assert int(sql("SELECT COUNT(*) FROM top_ups")) == 0
            # Logout must revoke the old browser ticket even when the account site is offline.
            saved = next(c.value for c in creative.jar if c.name == "creative_session")
            creative.request("GET", "/api/user/logout")
            assert creative.request("GET", "/api/director/settings", Cookie="creative_session="+saved)[0] == 401
            print("PASS: two sites, isolated database/Redis, account proxy, authorization, workbench, route gates, mock upstream and ticket revocation")
        except Exception:
            for name, process, log in processes:
                print(name, "exit", process.poll())
                log.flush()
                print(Path(log.name).read_text(errors="replace")[-2000:])
            raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=lambda path: str(Path(path).resolve()))
    parser.add_argument("--sqlite", action="store_true")
    parser.add_argument("--origin-binary", type=lambda path: str(Path(path).resolve()))
    args = parser.parse_args()
    run(args.binary, args.sqlite, args.origin_binary)
