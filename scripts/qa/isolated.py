"""Only start the build-tagged acceptance server with disposable data and no inherited app credentials."""
import contextlib
import os
from pathlib import Path
import secrets
import signal
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[2]
QA = ROOT / "scripts/qa"


def tool_env(tmp):
    """Whitelist build settings. A read-only Go cache breaks coverage, even with cached dependencies."""
    env = {"PATH": os.environ["PATH"], "HOME": str(tmp), "TMPDIR": str(tmp),
           "GOWORK": "off", "GOENV": "off", "GOFLAGS": "-mod=readonly -buildvcs=false", "GOTOOLCHAIN": "local",
           "GOPROXY": "off", "GOSUMDB": "off", "CI": "1", "LANG": "en_US.UTF-8", "TZ": "Asia/Shanghai"}
    # 查询本机缓存时也禁止自动下载工具链，只有这一步需要原用户的缓存位置。
    cache_env = dict(env, HOME=str(Path.home()))
    for name in ("GOCACHE", "GOMODCACHE", "GOPATH", "XDG_CACHE_HOME"):
        if name in os.environ:
            cache_env[name] = os.environ[name]
    cache, mods = subprocess.check_output(["go", "env", "GOCACHE", "GOMODCACHE"],
                                          env=cache_env, text=True).splitlines()
    env["GOMODCACHE"] = mods
    try:
        with tempfile.TemporaryFile(dir=cache):
            env["GOCACHE"] = cache
    except OSError:
        env["GOCACHE"] = str(tmp / "go-cache")
    return env


def build_server(tmp, env):
    """Build only the isolated harness in the temporary directory, never alter the normal server."""
    subprocess.run(["go", "build", "-tags=canvasqa", "-o", str(tmp / "server"), "./scripts/qa/mock"],
                   check=True, cwd=ROOT, env=env, timeout=600)
    (tmp / ".isolated").write_text(secrets.token_hex(32))


@contextlib.contextmanager
def instance(tmp, node, dist, upstream=None, clock=0):
    """Wait for a fresh loopback listener, stop exactly the child we started and reap it on exceptions."""
    env = {
        "CREATIVE_MODEL_ALLOW_LOOPBACK": "true", "CRYPTO_SECRET": (tmp / ".isolated").read_text(),
        "QA_SECRET": (tmp / ".isolated").read_text(), "QA_DIST": str(dist),
        "POINT_NODE_ID": str(node), "QA_UPSTREAM": upstream.address if upstream else "", "QA_CLOCK": str(clock),
        "POINTS_EPAY_ENABLED": "true", "POINTS_EPAY_COMPLIANCE": "v1",
        "POINTS_EPAY_PID": "fixture", "POINTS_EPAY_KEY": "isolated-signing-fixture",
        "POINTS_EPAY_ADDRESS": "https://pay.example.invalid", "POINTS_EPAY_PUBLIC_URL": "https://site.example.invalid",
        "POINTS_EPAY_METHODS": "test_form", "POINTS_EPAY_PRICES": '{"200":125}',
        "CANVAS_POINTS_BILLING": "true", "TZ": "Asia/Shanghai", "HOME": str(tmp), "TMPDIR": str(tmp),
    }
    if upstream:
        env.update(CANVAS_SMTP_ADDR=upstream.mail.address, CANVAS_SMTP_FROM="qa@example.invalid",
                   CANVAS_EMAIL_VERIFICATION="true", CANVAS_CHANNEL_PAID_HEADER="true")
    logfile = tmp / f"server-{node}.log"
    with logfile.open("w") as log:
        proc = subprocess.Popen([str(tmp / "server")], cwd=tmp, env=env, stdout=log, stderr=log)
        try:
            deadline = time.monotonic() + 40
            while time.monotonic() < deadline and proc.poll() is None:
                for line in logfile.read_text().splitlines():
                    if line.startswith("QA_READY http://127.0.0.1:"):
                        yield line.split()[1], proc
                        return
                time.sleep(.1)
            raise RuntimeError(logfile.read_text()[-2000:] or "test server did not report ready")
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()


def stop(*_):
    """Convert termination into normal context cleanup."""
    raise SystemExit(130)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    with tempfile.TemporaryDirectory(prefix="canvas-qa-") as folder:
        tmp = Path(folder)
        build_server(tmp, tool_env(tmp))
        with instance(tmp, 1, ROOT / "web/default/dist") as (url, server):
            print(url + "/sign-in", flush=True)
            print("qa_admin / qa_member    QA-pass-1234", flush=True)
            raise SystemExit(server.wait())
