"""Exercise real FFmpeg through the export HTTP API on Linux. TOS is a loopback fixture."""
import argparse
import concurrent.futures
import contextlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import secrets
import sqlite3
import subprocess
import tempfile
import threading
import time
from urllib.parse import urlsplit
import uuid

from creative_split import Client, MockImage, eventually, port


class ObjectFixture(BaseHTTPRequestHandler):
    objects = {}
    puts = 0

    def do_PUT(self):
        if not self.headers.get("Authorization"):
            self.send_error(403)
            return
        path = urlsplit(self.path).path
        self.objects[path] = self.rfile.read(int(self.headers["Content-Length"]))
        if path.startswith("/fixture/creative/edits/"):
            assert self.headers["X-Tos-Acl"] == "private"
        ObjectFixture.puts += 1
        self.send_response(200)
        self.send_header("ETag", '"fixture"')
        self.end_headers()

    def do_HEAD(self):
        data = self.objects.get(urlsplit(self.path).path)
        if data is None:
            self.send_error(404)
            return
        if not self.headers.get("Authorization"):
            self.send_error(403)
            return
        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Content-Type", "video/mp4")
        self.send_header("ETag", '"fixture"')
        self.end_headers()

    def do_GET(self):
        url = urlsplit(self.path)
        if "X-Tos-Signature=" not in url.query:
            self.send_error(403)
            return
        data = self.objects[url.path]
        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


def sample_process_tree(pid):
    """Sample CPU ticks and resident pages for the Go process and its descendants."""
    pending = [pid]
    samples = {}
    for proc in pending:
        root = Path(f"/proc/{proc}")
        try:
            stat = (root / "stat").read_text().rsplit(")", 1)[1].split()
            samples[proc] = (int(stat[11]) + int(stat[12]), int(stat[21]))
            for task in (root / "task").iterdir():
                pending.extend(int(child) for child in (task / "children").read_text().split())
        except (FileNotFoundError, ProcessLookupError):
            continue
    return samples


def measure_export(client, process, episode, repeat=False, while_encoding=None):
    result_path = f"/api/director/edit/project?episodeId={episode}"
    started = time.monotonic()
    previous_time = started
    previous = sample_process_tree(process.pid)
    peak_cpu = 0.0
    peak_memory = 0.0
    client.api("POST", "/api/director/edit/render", {"episodeId": episode})
    while time.monotonic() - started < 60:
        current = sample_process_tree(process.pid)
        now = time.monotonic()
        ticks = sum(max(0, count - previous.get(pid, (0, 0))[0]) for pid, (count, _) in current.items())
        peak_cpu = max(peak_cpu, 100 * ticks / os.sysconf("SC_CLK_TCK") / (now - previous_time))
        peak_memory = max(peak_memory, sum(pages for _, pages in current.values()) * os.sysconf("SC_PAGE_SIZE") / (1024 * 1024))
        previous, previous_time = current, now
        result = client.api("GET", result_path)
        if while_encoding is not None and result["status"] == "rendering":
            progress = client.api("GET", f"/api/director/edit/renderProgress?projectId={result['id']}")
            if progress["stage"] == "encoding":
                while_encoding()
                while_encoding = None
        assert result["status"] != "failed", result
        if result["status"] == "done":
            assert while_encoding is None, "the concurrent feature check missed the encoder"
            stats = {"repeat": repeat, "seconds": round(now - started, 3),
                     "cpu_peak_percent": round(peak_cpu, 1), "rss_peak_mib": round(peak_memory, 1)}
            print(json.dumps(stats), flush=True)
            return result
        time.sleep(.05)
    raise AssertionError("export did not finish")


def ffmpeg(*args):
    subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", *args], check=True)


def inspect_video(file):
    info = json.loads(subprocess.check_output(["ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", file]))
    video, audio = info["streams"]
    assert (video["codec_name"], video["width"], video["height"], video["avg_frame_rate"]) == ("h264", 854, 480, "24/1"), video
    assert audio["codec_name"] == "aac"
    return float(info["format"]["duration"])


class MediaFixture(MockImage):
    source = None

    def do_GET(self):
        assert self.path == "/v1/videos/synthetic/content", self.path
        self.send_response(200)
        self.send_header("Content-Type", "video/mp4")
        self.send_header("Content-Length", str(self.source.stat().st_size))
        self.end_headers()
        with self.source.open("rb") as video:
            while data := video.read(65536):
                self.wfile.write(data)


def run(binary, baseline):
    assert Path("/proc/self/stat").is_file(), "Run on Linux for process metrics"
    with tempfile.TemporaryDirectory(prefix="creative-render-", dir="/tmp") as tmp, contextlib.ExitStack() as stack:
        root = Path(tmp)
        processes = []
        def start(name, argv, env):
            log = stack.enter_context((root / f"{name}.log").open("w+"))
            proc = subprocess.Popen(argv, cwd=root, env=env, stdout=log, stderr=log)
            processes.append((proc, log))
            def stop():
                if proc.poll() is None:
                    proc.terminate()
                    try:
                        proc.wait(8)
                    except subprocess.TimeoutExpired:
                        proc.kill()
                        proc.wait()
            stack.callback(stop)
            return proc

        store = ThreadingHTTPServer(("127.0.0.1", 0), ObjectFixture)
        threading.Thread(target=store.serve_forever, daemon=True).start()
        stack.callback(store.server_close)
        stack.callback(store.shutdown)
        media = ThreadingHTTPServer(("127.0.0.1", 0), MediaFixture)
        threading.Thread(target=media.serve_forever, daemon=True).start()
        stack.callback(media.server_close)
        stack.callback(media.shutdown)
        redis_port = port()
        base = {"PATH": os.environ["PATH"], "HOME": tmp, "TMPDIR": tmp}
        redis = start("redis", ["redis-server", "--bind", "127.0.0.1", "--port", str(redis_port),
                                "--save", "", "--appendonly", "no"], base)
        redis_cli = ["redis-cli", "-p", str(redis_port)]
        eventually(lambda: subprocess.run(redis_cli + ["PING"], capture_output=True).stdout.strip() == b"PONG", redis)
        origin, creative = (Client(f"http://127.0.0.1:{port()}") for _ in range(2))
        shared = {**base, "SQLITE_PATH": str(root / "fixture.db"), "SESSION_SECRET": secrets.token_hex(32),
                  "LISTEN_HOST": "127.0.0.1", "REDIS_CONN_STRING": f"redis://127.0.0.1:{redis_port}/0",
                  "UPDATE_TASK": "false", "SYNC_FREQUENCY": "1"}
        origin_config = {**shared, "APP_MODE": "full", "PORT": origin.origin.rsplit(":", 1)[1]}
        config = {**shared, "APP_MODE": "creative", "PORT": creative.origin.rsplit(":", 1)[1],
                  "CREATIVE_BASE_URL": creative.origin, "UTOKEN_BASE_URL": origin.origin,
                  "CREATIVE_RENDER_CONCURRENCY": "2", "CREATIVE_RENDER_REQUIRE_TOS": "true", "TOS_ACCESS_KEY": "fixture",
                  "TOS_SECRET_KEY": "fixture", "TOS_BUCKET": "fixture",
                  "TOS_ENDPOINT": f"http://127.0.0.1:{store.server_port}", "TOS_REGION": "cn-beijing"}
        password = secrets.token_hex(8)
        login = {"username": "renderfix", "password": password}
        try:
            full = start("origin", [binary], origin_config)
            eventually(lambda: origin.request("GET", "/healthz")[0] == 200, full)
            origin.api("POST", "/api/setup", {**login, "confirmPassword": password})
            if not baseline:
                origin.uid = origin.api("POST", "/api/user/login", login)["id"]
                # Only the loopback fixture accepts private fetches. No production config is inherited.
                origin.api("PUT", "/api/option/", {"key": "fetch_setting.enable_ssrf_protection", "value": "false"})
                for kind, model in ((1, "dall-e-3"), (55, "sora-2")):
                    origin.api("POST", "/api/channel/", {"mode": "single", "channel": {
                        "type": kind, "name": model, "key": "fixture", "status": 1, "group": "default", "models": model,
                        "base_url": f"http://127.0.0.1:{media.server_port}",
                    }})
                with sqlite3.connect(root / "fixture.db") as db:
                    db.execute("INSERT INTO options (`key`,value) VALUES ('performance_setting.monitor_disk_threshold','100')")
            runtime = start("creative", [binary], config)
            eventually(lambda: creative.request("GET", "/healthz")[0] == 200, runtime)
            creative.uid = creative.api("POST", "/api/user/login", login)["id"]
            local = root / "upload" / "local"
            local.mkdir(parents=True)
            source, sticker, bgm = (local / f"{creative.uid}_{uuid.uuid4()}.{ext}" for ext in ("mp4", "png", "wav"))
            ffmpeg("-f", "lavfi", "-i", "testsrc2=s=854x480:r=24", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100",
                   "-t", "12", "-c:v", "libx264", "-threads", "2", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", source)
            ffmpeg("-f", "lavfi", "-i", "color=red:s=64x64", "-frames:v", "1", "-threads", "1", sticker)
            ffmpeg("-f", "lavfi", "-i", "sine=frequency=880:sample_rate=44100", "-t", "2", bgm)
            MediaFixture.source = source

            pid = creative.api("POST", "/api/director/project", {"title": "Export fixture", "category": "drama"})["id"]
            def draft(clips, **other):
                eid = creative.api("POST", "/api/director/episode", {"projectId": pid, "aspectRatio": "16:9", "resolution": "480p"})["id"]
                timeline = {"clips": clips, **other}
                creative.api("PUT", "/api/director/edit/project", {"episodeId": eid, "timeline": json.dumps(timeline)})
                return eid

            def path(file):
                return str(file) if baseline else "/api/local-file/" + file.name

            clip = {"srcUrl": path(source), "start": 0, "end": 12, "speed": 1, "volume": 1}
            print("baseline" if baseline else "optimized", "same H.264/AAC 12-second input", flush=True)
            simple = draft([clip])
            first = measure_export(creative, runtime, simple)
            repeated = measure_export(creative, runtime, simple, repeat=True)
            if baseline:
                assert first["outputUrl"] != repeated["outputUrl"] and ObjectFixture.puts == 2
                output = root / "baseline.mp4"
                output.write_bytes(next(iter(ObjectFixture.objects.values())))
                assert abs(inspect_video(output) - 12) < .1
                return

            assert first["outputUrl"] == repeated["outputUrl"] and ObjectFixture.puts == 1
            assert next(iter(ObjectFixture.objects.values())) == source.read_bytes(), "passthrough modified source"
            code, _, headers = creative.request("GET", first["outputUrl"] + "?download=1")
            assert code == 307 and "X-Tos-Signature=" in headers["Location"]
            target = urlsplit(headers["Location"])
            object_client = Client(f"{target.scheme}://{target.netloc}")
            assert object_client.request("GET", target.path)[0] == 403
            assert object_client.request("GET", target.path + "?" + target.query)[1] == source.read_bytes()
            assert Client(creative.origin).request("GET", first["outputUrl"])[0] == 401
            creative.api("POST", "/api/user/register", {"username": "otherfix", "password": password})
            stranger = Client(creative.origin)
            stranger.uid = stranger.api("POST", "/api/user/login", {"username": "otherfix", "password": password})["id"]
            assert stranger.request("GET", first["outputUrl"])[0] == 404

            print("optimized with subtitle, transition, crop, flip, filter, sticker, voice and music", flush=True)
            first_clip = {**clip, "end": 8, "transition": {"type": "fade", "duration": .5},
                          "crop": {"x": .1, "y": .1, "w": .8, "h": .8}, "flip": "h", "filter": {"preset": "vivid"}}
            second_clip = {**clip, "start": 2, "volume": .5}
            effects = draft([first_clip, second_clip],
                            subtitles=[{"text": "字幕 regression", "start": .2, "end": 3}],
                            stickers=[{"url": path(sticker), "x": 10, "y": 10, "width": 64, "start": 0, "end": 3}],
                            audio={"bgmUrl": path(bgm), "bgmVolume": .3, "voiceVolume": .7})
            concurrent_episode = draft([{**clip, "start": 1, "end": 11}])
            def concurrent_export():
                eid = concurrent_episode
                first = creative.api("POST", "/api/director/edit/render", {"episodeId": eid})
                second = creative.api("POST", "/api/director/edit/render", {"episodeId": eid})
                assert first == second
                eventually(lambda: creative.api("GET", f"/api/director/edit/project?episodeId={eid}")["status"] == "done", runtime)
            def check_other_features():
                creative.api("POST", "/api/canvas/project", {"title": "Canvas during export"})
                creative.api("GET", "/api/director/settings")
                code, raw, _ = creative.request("POST", "/pg/images/generations",
                                                {"model":"dall-e-3", "prompt":"fixture", "size":"1024x1024", "n":1})
                assert code == 200 and json.loads(raw)["data"][0]["b64_json"] == "AQID", (code, raw[:400])
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
                job = pool.submit(concurrent_export)
                complex_export = measure_export(creative, runtime, effects, while_encoding=check_other_features)
                job.result()
            assert ObjectFixture.puts == 3
            output = root / "result.mp4"
            output.write_bytes(next(data for key, data in ObjectFixture.objects.items() if key.endswith(complex_export["outputUrl"].split("/")[-1] + ".mp4")))
            assert abs(inspect_video(output) - 17.5) < .2
            again = measure_export(creative, runtime, effects, repeat=True)
            assert again["outputUrl"] == complex_export["outputUrl"] and ObjectFixture.puts == 3

            broken = draft([{**clip, "srcUrl": "/api/local-file/2_" + str(uuid.uuid4()) + ".mp4"}])
            creative.api("POST", "/api/director/edit/render", {"episodeId": broken})
            eventually(lambda: creative.api("GET", f"/api/director/edit/project?episodeId={broken}")["status"] == "failed", runtime)
            print("PASS: real FFmpeg passthrough/encoding, format and duration, storage fixture, access, duplicate and concurrent exports", flush=True)

            # A real encoder is running when the active instance is killed.
            recovery = draft([{**clip, "start": .1, "end": 11.9, "filter": {"sharpen": True}}])
            job = creative.api("POST", "/api/director/edit/render", {"episodeId": recovery})
            deadline = time.monotonic() + 15
            encoders = []
            while time.monotonic() < deadline:
                for child in sample_process_tree(runtime.pid):
                    try:
                        cmdline = Path(f"/proc/{child}/cmdline").read_bytes()
                    except FileNotFoundError:
                        continue
                    if b"ffmpeg" in cmdline and b"output.mp4" in cmdline:
                        encoders.append(child)
                if encoders:
                    break
                time.sleep(.025)
            assert encoders, "did not observe a running FFmpeg encoder"
            runtime.kill()
            runtime.wait(10)
            def encoder_stopped(child):
                try:
                    return Path(f"/proc/{child}/stat").read_text().rsplit(")", 1)[1].split()[0] == "Z"
                except FileNotFoundError:
                    return True
            eventually(lambda: all(encoder_stopped(child) for child in encoders), redis)
            standby = start("standby", [binary], config)
            assert standby.wait(10) != 0
            eventually(lambda: subprocess.check_output(redis_cli + ["EXISTS", "creative:executor:v1"]).strip() == b"0", redis)
            runtime = start("recovery", [binary], config)
            eventually(lambda: creative.request("GET", "/healthz")[0] == 200, runtime)
            def recovered():
                result = creative.api("GET", f"/api/director/edit/project?episodeId={recovery}")
                assert result["id"] == job["projectId"] and result["status"] != "failed", result
                return result["status"] == "done"
            eventually(recovered, runtime)
            assert ObjectFixture.puts == 4, "interrupted export was committed twice"
            print("PASS: live encoder stopped on crash, standby blocked until lease expiry, saved job recovered", flush=True)

            # A generated video that requires the application's content proxy remains editable.
            with sqlite3.connect(root / "fixture.db") as db:
                channel = db.execute("SELECT id FROM channels WHERE name='sora-2'").fetchone()[0]
                db.execute("INSERT INTO tasks (task_id,channel_id,user_id,status,progress,private_data) VALUES (?,?,?,?,?,?)",
                           ("task_creative-fixture", channel, creative.uid, "SUCCESS", "100%",
                            json.dumps({"upstream_task_id":"synthetic"})))
            proxy = draft([{**clip, "srcUrl": creative.origin + "/v1/videos/task_creative-fixture/content"}])
            result = measure_export(creative, runtime, proxy)
            assert result["outputUrl"].startswith("/api/director/edit/file/") and ObjectFixture.puts == 5
            assert creative.request("GET", "/v1/videos/task_creative-fixture/content")[1] == source.read_bytes()
            print("PASS: generated media read through the authenticated private content proxy", flush=True)

        except Exception:
            for process, log in processes:
                log.flush()
                print(process.args[0], Path(log.name).read_text(errors="replace")[-4500:])
            raise


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("binary", type=lambda value: str(Path(value).resolve()))
    p.add_argument("--baseline", action="store_true")
    args = p.parse_args()
    run(args.binary, args.baseline)
