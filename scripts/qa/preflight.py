"""Validate all offline prerequisites without changing user configuration or opening an existing database."""
import json
import os
from pathlib import Path
import platform
import shutil
import socket
import sqlite3
import subprocess
import sys
import tempfile

from isolated import ROOT, QA, tool_env


def dependencies(tmp):
    """Find locally installed browser dependencies. Do not fetch packages as part of acceptance."""
    if sys.version_info < (3, 9) or platform.system() not in ("Darwin", "Linux"):
        raise RuntimeError("requires Python 3.9+ and macOS or Linux")
    for name in ("go", "git", "bun", "node","ps"):
        if not shutil.which(name):
            raise RuntimeError(f"missing {name}")
    env = tool_env(tmp)
    for name in ("rsbuild", "tsgo", "oxlint"):
        if not (ROOT / "web/node_modules/.bin" / name).exists():
            raise RuntimeError("install locked web dependencies before QA")
    roots = [QA / "node_modules", ROOT / "web/node_modules", Path.home() / ".cache/codex-runtimes/codex-primary-runtime/dependencies/node/node_modules"]
    module = next((p / "playwright" for p in roots if (p / "playwright/package.json").is_file()), None)
    if not module:
        raise RuntimeError("install Playwright under scripts/qa before running")
    check = ["node", "-e", "console.log(require(process.argv[1]).chromium.executablePath())", str(module)]
    browser = subprocess.check_output(check, env={**env, "HOME":str(Path.home())}, text=True).strip()
    choices = [browser, shutil.which("chromium"), shutil.which("google-chrome"), shutil.which("chromium-browser"),
               "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"]
    executable = next((path for path in choices if path and os.access(path, os.X_OK)), None)
    if not executable:
        raise RuntimeError("install Chromium or Chrome before QA")
    with socket.socket() as app, socket.socket() as peer, socket.socket() as model, socket.socket() as mail:
        for sock in (app, peer, model, mail):
            sock.bind(("127.0.0.1", 0))
            sock.listen(1)
    db = sqlite3.connect(tmp / "check.db")
    try:
        if db.execute("PRAGMA integrity_check").fetchone() != ("ok",):
            raise RuntimeError("SQLite integrity check failed")
    finally:
        db.close()
    if shutil.disk_usage(tmp).free < 1024**3:
        raise RuntimeError("temporary disk has less than 1 GiB free")
    subprocess.run(["go", "list", "-deps", "-test", "-tags=canvasqa", "./model", "./controller", "./router", "./service", "./service/director", "./tests", "./scripts/qa/mock"],
                   cwd=ROOT, env=env, stdout=subprocess.DEVNULL, check=True, timeout=150)
    return {"playwright": str(module), "chrome": executable, "sqlite": sqlite3.sqlite_version,
            "go": subprocess.check_output(["go", "version"], env=env, text=True).strip(),
            "node": subprocess.check_output(["node", "--version"], env=env, text=True).strip(),
            "bun": subprocess.check_output(["bun", "--version"], env=env, text=True).strip()}


def revision():
    """Report current code identity without fetching or switching branches."""
    def git(*args):
        return subprocess.check_output(["git", *args], text=True, cwd=ROOT).strip()
    return {"server": platform.node(), "platform": platform.platform(), "branch": git("branch", "--show-current"),
            "commit": git("rev-parse", "HEAD"), "dirty": bool(git("status", "--porcelain"))}


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="canvas-qa-") as home:
        print(json.dumps({**revision(), **dependencies(Path(home))}, indent=2))
