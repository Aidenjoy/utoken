"""离线验收现有 Go 命令和报告，可附加一次真实隔离运行的目录，不发压。"""
import csv
import json
import math
import os
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
BINARY = HERE / ".cache/loadtest"


def check(condition, message):
    """验收失败返回非零，即使 Python 禁用了 assert 也有效。"""
    if not condition:
        raise SystemExit("验收失败 · " + message)


def report(folder):
    """核验各格式来自同一快照，缺测值不能在 CSV 中变成零。"""
    data = json.loads((folder / "summary.json").read_text(encoding="utf8"))
    plan = data["Plan"]
    for filename, key in [("decisions.csv", "Decisions"), ("cost-analysis.csv", "Servers")]:
        with (folder / filename).open(encoding="utf8", newline="") as stream:
            rows = list(csv.DictReader(stream))
        check(len(rows) == len(plan[key]), filename + " 行数与快照不一致")
        for record, row in zip(plan[key], rows):
            for field, value in record.items():
                if isinstance(value, (float, int)):
                    check(math.isclose(float(row[field]), value), filename + " " + field)
                else:
                    check(row[field] == (value or ""), filename + " " + field)
    check(len(plan["Servers"]) == 20, "服务器表应包含 1–20 台")
    for i, point in enumerate(plan["Servers"], 1):
        c = data["Costs"]
        expected = c["Database"] + c["Redis"] + i * c["Server"]
        check(i == point["Servers"] and math.isclose(point["Monthly"], expected), "月成本不一致")
        check(i <= 2 or point["Confidence"] != "实测", "未测规模被标为实测")
    with zipfile.ZipFile(folder / "report.docx") as doc:
        check(doc.testzip() is None, "Word 包损坏")
        for name in doc.namelist():
            ET.fromstring(doc.read(name))
        check("接单与扩容" in doc.read("word/document.xml").decode(), "Word 缺少决策")
    for name in ("report.html", "executive-summary.md", "report.md"):
        check("接单与扩容决策" in (folder / name).read_text(encoding="utf8"), name)
    return data


def offline(work, config, reject=False):
    """仅允许 --plan 入口，临时文件与现场报告分离。"""
    path = work / "case.json"
    path.write_text(json.dumps(config), encoding="utf8")
    result = subprocess.run([BINARY, "--plan", "--config", path], cwd=work,
                            capture_output=True, text=True, timeout=30,
                            env={"PATH": os.environ["PATH"], "HOME": str(work)})
    if reject:
        check(result.returncode != 0 and "报告 " not in result.stdout, "非法配置被接受")
        return
    check(result.returncode == 0, result.stderr)
    data = report(Path(result.stdout.strip().splitlines()[-1].split("报告 ", 1)[-1]).parent)
    check(not data["Stages"] and not data["Mock"]["Requests"], "离线测算触发发压")
    return data["Plan"]


def scenarios(work):
    """输入均为临时公式校验值，不发布、不作为实测样本。"""
    (work / "scripts/loadtest/.cache").mkdir(parents=True)
    plan = offline(work, {})
    check(plan["Baseline"] == 1210 and len(plan["Decisions"]) == 10, "默认费用或档位错误")
    check(all(x["Requests"] is None and x["Accept"] == "待验证" for x in plan["Decisions"]), "缺价未阻止决策")
    cfg = {"mix": {"image": 100}, "planning": {"existing_daily_cny": 100, "new_daily_cny": 150,
           "peak_factor": 1, "reference": {"source": "仅校验公式，非实测",
           "single": {"qps": 1, "concurrency": 10, "http_rps": 1},
           "dual": {"qps": 1.5, "concurrency": 15, "http_rps": 1.5}}},
           "pricing": {"models": [{"kind": "image", "name": "fixture", "weight": 100,
                                  "unit": "quantity", "unit_cny": 0.005, "quantity": 2}]}}
    plan = offline(work, cfg)
    check(plan["Servers"][1]["SafeQPS"] < 1.4, "双机不能按单机乘二")
    by_amount = {x["NewCNY"]: x for x in plan["Decisions"]}
    check(by_amount[150]["Requests"] == 25000 and by_amount[150]["Extra"] == 0, "存量合并错误")
    check(by_amount[1000]["Additional"] == 2 and by_amount[1000]["Monthly"] == 1380, "预测扩容错误")
    check(all(x["Accept"] == "待验证" for x in by_amount.values()), "参考值不能冒充已验证")
    cfg["costs"] = {"shared_qps": {"mysql": 1, "redis": 1}}
    stopped = next(x for x in offline(work, cfg)["Decisions"] if x["NewCNY"] == 1000)
    check(stopped["Monthly"] is None and "费用待确认" in stopped["Upgrade"], "共享上限失效")
    cfg["mix"] = {"video": 100}
    cfg["pricing"]["models"] = [{"name": "fixture", "kind": "video", "weight": 100,
                               "unit": "second", "quantity": 8, "unit_cny": 0.25,
                               "http_per_request": 6, "latency_ms": 4000}]
    plan = offline(work, cfg)
    check(plan["Price"] == 2 and plan["HTTP"] == 6 and plan["Seconds"] == 4, "异步负载错误")
    snap = {"success": True, "group_ratio": {"default": 0.5},
            "data": [{"model_name": "gpt-4o-mini", "enable_groups": ["default"],
                      "quota_type": 0, "model_ratio": 1, "completion_ratio": 3}]}
    (work / "pricing.json").write_text(json.dumps(snap), encoding="utf8")
    cfg["mix"] = {"text": 50, "sse": 50}
    cfg["pricing"] = {"snapshot": "pricing.json", "cny_per_unit": 1, "quota_per_unit": 500000}
    check(math.isclose(offline(work, cfg)["Price"], 34 / 500000), "分组及输出倍率错误")
    offline(work, {"mix": {"text": 99}}, reject=True)
    offline(work, {"pricing": {"snapshot": "https://example.invalid/"}}, reject=True)
    offline(work, {"mock": {"video_seconds": 3601}}, reject=True)


def verify_run(folder):
    """只读验收用户选择的实际隔离报告，拒绝把快速双进程当作双机复测。"""
    data = report(folder)
    check(data["Completed"] and data["Isolated"] and data["Cleaned"] and data["Audit"]["Passed"], "隔离、对账或清理不完整")
    check(data["Mock"]["Requests"] > 0 and data["Mock"]["Rejected"] == 0, "缺少 Mock 证据")
    if any(st["Topology"] == "cluster" for st in data["Stages"]):
        for topology in ("failover", "recovery"):
            check(any(st["Stable"] and st["Topology"] == topology for st in data["Stages"]), "故障恢复未通过")
    if data["Mode"] == "双机容量":
        check(data["DualHost"] and data["Search"]["Cluster"], "缺少双机独立复测证据")
        for name in ("Single", "Cluster", "Failover", "Recovery"):
            check(data["Capacity"][name]["QPS"] > 0, "缺少 " + name + " 观测")
    elif not data["DualHost"]:
        check(data["Plan"]["Servers"][1]["DailyCNY"] is None, "同机进程不可推断双机")


if __name__ == "__main__":
    check(BINARY.is_file(), "请先通过 run.sh 生成本版本工具")
    with tempfile.TemporaryDirectory(prefix="loadtest-check-") as directory:
        scenarios(Path(directory))
    for argument in sys.argv[1:]:
        verify_run(Path(argument))
    print("离线公式、隔离边界及所选报告验收通过")
