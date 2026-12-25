"""End-to-end entry point. No command accepts a site URL, SQL DSN, account or API key."""
from collections import defaultdict
import json
import re
from pathlib import Path
import shutil
import signal
import subprocess
import tempfile

from isolated import ROOT, QA, build_server, instance, stop, tool_env
from mock.channels import channels
from preflight import dependencies, revision
from report import Report
from suite import Integration
import trace_field


def command(argv, env, work=ROOT, timeout=480):
    """Execute an isolated local command, with bounded runtime and captured failure details."""
    proc = subprocess.run(argv, cwd=work, env=env, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, text=True, timeout=timeout)
    if proc.returncode:
        raise RuntimeError(f"{argv[0]} failed ({proc.returncode})\n" + proc.stdout[-2100:])
    return proc.stdout


def coverage(report, profile):
    """Merge raw Go basic blocks across packages and include uncovered blocks in the denominator."""
    blocks = {}
    for line in profile.read_text().splitlines()[1:]:
        key, weight, count = line.split()
        blocks[key] = (int(weight), int(count) > 0 or blocks.get(key, (0, False))[1])
    scope = {k: v for k, v in blocks.items() if k.split(":")[0].split("/")[-1].startswith(("canvas", "point", "local_account", "local_login", "compat_request"))}
    for name, data in (("all_instrumented", blocks), ("canvas_and_points", scope)):
        total = sum(v[0] for v in data.values())
        covered = sum(v[0] for v in data.values() if v[1])
        if total == 0:
            raise RuntimeError("no coverage data for " + name)
        report.meta[name] = {"covered": covered, "statements": total, "percent": round(100 * covered / total, 2)}
    files=defaultdict(lambda:[0,0])
    for key,(count,hit) in scope.items():
        path=key.split(":")[0].split("new-api/")[-1]
        files[path][0]+=count*int(hit)
        files[path][1]+=count
    (report.output/"coverage.json").write_text(json.dumps({k:{"covered":v[0],"statements":v[1],"percent":round(v[0]*100/v[1],2)} for k,v in sorted(files.items()) if v[1]},indent=2)+"\n")
    print("Coverage", report.meta["canvas_and_points"], report.meta["all_instrumented"], flush=True)
    if covered * 100 < total * 70:
        raise AssertionError("画布、积分和本地账号相关 Go 文件语句覆盖率低于 70%")


def unit(report, tmp, env):
    """Only run offline tests for this feature and local account, billing and activity regressions."""
    profile = tmp / "coverage.out"
    packages = ["./model", "./controller", "./router", "./service"]
    match = (
        "^Test(Canvas|Point|Local|Operation|Billing|Activity|Growth|LockForUpdate|"
        "SourceAssetsAreOwnedAndBothReferenceFormatsResolve|CreativeAssetEndpointsAreRegistered|"
        "CreativeVideoAssetResolutionUsesOwnedServiceCopy|DirectorCompletion|PendingVideoRecoveryIsPrefixAgnostic|"
        "ListDirectorAssetsSceneFilterIncludesLegacyNullRows|PrivateReferenceOwnership|"
        "VideoPromptAssetReferencesBecomeMediaInputs|QueryVideoTaskSupportsExternalProtocols|"
        "ValidateRenderTimeline|ClipDuration|TimelineTotalDuration|CountPendingVideoGenerationsByService|"
        "ClearDirectorModelServiceBinding|ResolveCreativeModel|UpsertCreativeModelCategoryOverride|CreativeModelServiceLifecycle)"
    )
    run = ["go", "test", "-count=1", "-json", "-timeout=5m", "-covermode=atomic",
           "-coverpkg=" + ",".join(packages), "-coverprofile=" + str(profile),
           "-tags=canvasqa", "-run", match, *packages, "./service/director", "./tests", "./scripts/qa/mock"]
    out = subprocess.run(run, env={**env, "CANVAS_EMAIL_VERIFICATION":"false"}, cwd=ROOT,
                         capture_output=True, text=True, timeout=600)
    details = defaultdict(str)
    tests = 0
    build = out.stderr
    for raw in out.stdout.splitlines():
        try:
            ev = json.loads(raw)
        except ValueError:
            build += raw
            continue
        name = ev.get("Test", "")
        if not name:
            if ev["Action"] == "build-output":
                build += ev.get("Output", "")
            continue
        key = ev["Package"].rsplit("/", 1)[-1] + "." + name.split("/")[0]
        if ev["Action"] == "output":
            details[key] += ev.get("Output", "")
        if "/" not in name and ev["Action"] in ("pass", "skip", "fail"):
            tests += 1
            cause = "" if ev["Action"] == "pass" else details[key]
            report.record(key, ev["Action"], cause, ev.get("Elapsed", 0))
    if profile.exists() and profile.stat().st_size > 10:
        report.check("Go 画布与积分覆盖率门槛", lambda: coverage(report, profile))
    else:
        report.record("Go 画布与积分覆盖率门槛", "fail", "未生成 coverage profile")
    if not tests or out.returncode:
        raise RuntimeError(build[-1800:] or "Go 用例失败，见逐项记录")


def web_copy(tmp):
    """Compile in a disposable copy of frontend sources with no dotenv files or old dist."""
    source, work = ROOT / "web/default", tmp / "web/default"
    shutil.copytree(source, work, ignore=shutil.ignore_patterns(".env*", ".npmrc", "dist", "node_modules", ".tanstack", "*.tsbuildinfo"))
    for name in ("LICENSE", "NOTICE", "THIRD-PARTY-LICENSES.md"):
        shutil.copy(ROOT / name, tmp / name)
    shutil.copy(ROOT / "web/package.json", tmp / "web/package.json")
    (tmp / "web/node_modules").symlink_to(ROOT / "web/node_modules", target_is_directory=True)
    fixtures = tmp / "scripts/qa/fixtures"
    fixtures.mkdir(parents=True)
    shutil.copy(QA / "fixtures/frontend.test.ts", fixtures)
    return work


def build_release(tmp, dist, env):
    """Supply embedded assets via Go overlay without modifying or deleting local dist files."""
    original = ROOT / "web/default/dist"
    files = {str(p): "" for p in original.rglob("*") if p.is_file()}
    files.update({str(original / p.relative_to(dist)): str(p) for p in dist.rglob("*") if p.is_file()})
    overlay = tmp / "embed.json"
    overlay.write_text(json.dumps({"Replace": files}))
    command(["go", "build", "-overlay=" + str(overlay), "-o", str(tmp / "release"), "."], env)


def suite(report, tmp, env, installed, dist):
    """Two OS processes share only the fixture database, channel and session secret."""
    with channels() as upstream:
        with instance(tmp, 11, dist, upstream) as (one, app), instance(tmp, 12, dist, upstream) as (two, peer):
            test = Integration(tmp, one, two, upstream, (app.pid, peer.pid))
            test.exercise(report)
            upstream.mail.browser_mail = tmp / "browser-mail.txt"
            browser_env = dict(env, QA_MAIL_FILE=str(upstream.mail.browser_mail), QA_PLAYWRIGHT=installed["playwright"], QA_CHROME=installed["chrome"],
                               QA_URL=one, QA_SCREENSHOTS=str(report.output))
            def browser():
                output = command(["node","fixtures/browser.cjs"], browser_env, QA, timeout=240)
                measurements = [json.loads(row) for row in output.splitlines() if row.startswith("{")]
                report.meta["browser"] = measurements
                assert len(measurements) >= 3 and all(item["renderMs"] <= 2000 for item in measurements)
            complete = report.check("浏览器登录、调序、下载、商品、会员、权限、使用日志", browser)
            report.check("浏览器变更与后台成功审计逐项核对", test.browser_audit, complete)
            report.check("视频时长与零价校验、异常图片待核和重放", test.meter_evidence)
        report.check("进程重启、迁移重入与跨期清零", lambda: test.recovery(dist), hasattr(test, "interrupted"))
        report.check("账本、流水、批次及订单一致性", test.consistency)


def main():
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    report = Report()
    try:
        report.meta.update(revision())
        with tempfile.TemporaryDirectory(prefix="canvas-qa-") as folder:
            tmp = Path(folder)
            installed = {}
            if not report.check("隔离环境预检", lambda: installed.update(dependencies(tmp))):
                for name in ("Go 测试与覆盖率", "前端构建与测试", "双实例 API 和浏览器验收"):
                    report.record(name, "skip", "预检失败")
                return report.finish()
            report.meta["versions"] = {k: installed[k] for k in ("go","bun","node","sqlite")}
            env = tool_env(tmp)
            report.check("跨库离线字段变动核对", lambda: trace_field.check(tmp))
            report.check("Go 单元与回归测试命令", lambda: unit(report, tmp, env))
            work = web_copy(tmp)
            report.check("前端金额、模型权限与支付表单", lambda: command(["bun", "test", "scripts/qa/fixtures/frontend.test.ts"], env, tmp))
            def frontend():
                output = command(["bun","test","--coverage","tests/canvas.test.ts"], env, work)
                match = re.search(r"All files\s*\|\s*([.0-9]+)\s*\|\s*([.0-9]+)",output)
                if not match:
                    raise RuntimeError("Bun 未输出覆盖数据")
                report.meta["frontend_imported"] = {"functions":float(match[1]),"lines":float(match[2])}
                (report.output/"frontend-coverage.txt").write_text(output)
                assert float(match[2]) >= 70, "Bun 画布回归导入模块行覆盖率低于 70%"
            report.check("前端画布回归", frontend)
            report.check("前端类型", lambda: command(["bun", "run", "typecheck"], env, work))
            web = report.check("前端生产构建", lambda: command(["bun", "run", "build"], env, work))
            dist = work / "dist"
            report.check("Go 生产编译（只编译，不启动）", lambda: build_release(tmp, dist, env), web)
            server = report.check("QA 实例编译", lambda: build_server(tmp, env))
            report.check("双实例验收环境与清理", lambda: suite(report, tmp, env, installed, dist), web and server)
    except BaseException as exc:
        report.record("验收中断", "fail", str(exc) or type(exc).__name__)
    return report.finish()


if __name__ == "__main__":
    raise SystemExit(main())
