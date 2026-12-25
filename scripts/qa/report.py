"""Human and machine-readable reports share the same assertions and result counts."""
from collections import Counter
from datetime import datetime, timezone
import html
import json
import re
import time
import traceback
import uuid

from isolated import QA


class Report:
    """Record stage and test results, with diagnostic context on failure."""
    def __init__(self):
        started = datetime.now(timezone.utc)
        self.output = QA / "reports" / (started.strftime("%Y%m%dT%H%M%SZ-") + uuid.uuid4().hex[:8])
        self.output.mkdir(parents=True)
        self.rows = []
        self.meta = {"started": started.isoformat(), "reproduce": "bash scripts/qa/run-all.sh",
                     "scope": "本机双进程独立 SQLite WAL，仅回环模拟支付、模型、邮件与对象存储",
                     "coverage_scope": "Go 门槛为画布、积分、本地账号和兼容请求相关文件；四包其他文件另计。Bun 只统计画布测试实际导入的模块。",
                     "performance_scope": "双实例 24 次面板请求、4 路并发，CPU 和 RSS 只采两应用进程，浏览器从登录后路由切换至首条记录可见。",
                     "long_term": "长期故障率、全年停机时长、千小时故障次数与维护周期未验证"}
        self.start = time.monotonic()

    def record(self, name, status="pass", cause="", seconds=0):
        clean = re.sub(r"(?i)(password|authorization|cookie|token|sign)[\"' :=]+[^\s&,}]+", r"\1=[redacted]", cause)
        self.rows.append({"name": name, "status": status, "seconds": round(seconds, 3), "cause": clean[-2400:]})
        print(f"[{status}] {name}", clean[-700:] if status == "fail" else "", flush=True)

    def check(self, name, action, ready=True):
        if not ready:
            self.record(name, "skip", "前序步骤失败，缺少运行条件")
            return False
        start = time.monotonic()
        try:
            action()
        except Exception as error:
            details = "".join(traceback.format_exception(type(error), error, error.__traceback__, limit=-4))
            self.record(name, "fail", details, time.monotonic()-start)
            return False
        self.record(name, seconds=time.monotonic()-start)
        return True

    def finish(self):
        counts = Counter(row["status"] for row in self.rows)
        self.meta["counts"] = {key: counts[key] for key in ("pass", "fail", "skip")}
        self.meta["elapsed_seconds"] = round(time.monotonic()-self.start, 2)
        self.meta["finished"] = datetime.now(timezone.utc).isoformat()
        full = json.dumps({**self.meta, "checks": self.rows}, ensure_ascii=False, indent=2)
        (self.output / "report.json").write_text(full + "\n")
        lines = ["# 友画会员积分隔离验收", ""]
        summary = []
        for key, value in self.meta.items():
            if isinstance(value, (dict,list)):
                value = json.dumps(value, ensure_ascii=False)
            lines.append(f"- **{key}**　{value}")
            summary.append(f"<tr><th scope='row'>{html.escape(key)}</th><td>{html.escape(str(value))}</td></tr>")
        lines += ["", "## 执行记录", "", "|检查项|结果|秒|", "|---|---|---:|"]
        for row in self.rows:
            lines.append("|{name}|{status}|{seconds}|".format(**row))
        for row in self.rows:
            if row["cause"]:
                lines += ["", "### " + row["name"], "", "~~~text", row["cause"], "~~~"]
        md = "\n".join(lines) + "\n"
        (self.output / "report.md").write_text(md)
        checks = []
        for row in self.rows:
            name = html.escape(row["name"])
            if row["cause"]:
                name += "<pre>" + html.escape(row["cause"]) + "</pre>"
            checks.append(f"""<tr><td>{name}</td><td class="{row['status']}">{row['status']}</td><td>{row['seconds']}</td></tr>""")
        page = """<!doctype html><html lang="zh-CN"><meta charset="utf-8">
        <meta name="viewport" content="width=device-width,initial-scale=1">
        <title>友画隔离验收</title><style>
        body{font:15px/1.65 system-ui;margin:3% auto;max-width:1100px;padding:0 16px;color:#202d39}
        table{width:100%;border-collapse:collapse}th,td{padding:7px 12px;border-bottom:1px solid #ddd;
        text-align:left;vertical-align:top;overflow-wrap:anywhere}th{background:#f3f5fa}
        pre{white-space:pre-wrap}.pass{color:#087048}.fail{color:#b20b32}.skip{color:#955809}
        </style><body><h1>友画会员积分隔离验收</h1>"""
        page += f"<p>通过 {counts['pass']} 项　失败 {counts['fail']} 项　跳过 {counts['skip']} 项</p>"
        page += "<table>" + "".join(summary) + "</table>"
        page += "<h2>执行记录</h2><table><thead><tr><th>检查项</th><th>结果</th><th>秒</th></tr></thead>"
        page += "<tbody>" + "".join(checks) + "</tbody></table></body></html>"
        (self.output / "report.html").write_text(page)
        print(self.meta["counts"], self.output, flush=True)
        return int(counts["fail"] > 0)
