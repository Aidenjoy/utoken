"""Application assertions. Every request is bound to an instance supplied by isolated.instance()."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from decimal import Decimal
import csv
import http.client
import json
import os
import re
import sqlite3
import subprocess
import time
from urllib.parse import parse_qs, urlencode, urlsplit

from isolated import instance
from mock.channels import notice, sign

POINTS, ADMIN = "/api/canvas/points", "/api/operation/canvas/"
IMAGE = {"model":"doubao-seedream-5-5", "size":"2K", "prompt":"test", "n":1}
VIDEO = {"model":"doubao-seedance-2.0", "duration":5, "prompt":"test", "resolution":"720p"}


def request(origin, path, *, body=None, cookie="", status=(200,), method="", key="", form=None, token=False, headers=None):
    """No redirect handling, proxy, credential lookup or ambient cookies."""
    if not re.fullmatch(r"http://127\.0\.0\.1:[0-9]+", origin):
        raise ValueError("refusing external origin")
    hdr = {"Content-Type": "application/json", "X-Operation":"1", "Cookie":cookie}
    if token:
        hdr["Authorization"] = "Bearer sk-qa-model"
    if key:
        hdr["Idempotency-Key"] = key
    payload = json.dumps(body).encode() if body is not None else None
    if form is not None:
        payload = urlencode(form).encode()
        hdr["Content-Type"] = "application/x-www-form-urlencoded"
    hdr.update(headers or {})
    with closing(http.client.HTTPConnection("127.0.0.1", urlsplit(origin).port, timeout=15)) as conn:
        conn.request(method or ("POST" if payload else "GET"), path, body=payload, headers=hdr)
        response = conn.getresponse()
        raw = response.read()
        if response.status not in status:
            raise AssertionError(f"{path} expected {status}, got {response.status}: {raw[:250].decode(errors='replace')}")
        return response, raw


def api(url, path, cookie="", **kwargs):
    """Assert both HTTP and application success, returning only business data."""
    _, raw = request(url, path, cookie=cookie, **kwargs)
    obj = json.loads(raw)
    if obj.get("success") is not True:
        raise AssertionError(f"{path} failed: " + obj.get("message", "unknown"))
    return obj.get("data")


def login(url, username, password="QA-pass-1234"):
    response, raw = request(url, "/api/user/login", body={"username":username, "password":password})
    assert json.loads(raw)["success"] is True, "fixture account login failed"
    return response.getheader("Set-Cookie").split(";")[0]


def parallel(fn, args):
    with ThreadPoolExecutor(max_workers=len(args)) as pool:
        return list(pool.map(fn, args))


class Integration:
    """Two separate operating-system processes share a disposable SQLite WAL file."""
    def __init__(self, tmp, one, two, mock, pids):
        self.pids = pids
        self.tmp, self.one, self.two, self.mock = tmp, one, two, mock
        self.member, self.admin = login(one,"qa_member"), login(two,"qa_admin")
        self.uid = api(one, "/api/user/self", self.member)["id"]

    def exercise(self, report):
        report.check("邮件验证码、跨实例注册、重置密码与防重放", self.email)
        report.check("本人、跨用户、跨站与管理员权限", self.access)
        report.check("初始赠礼、查询分页、CSV 与重复登录", self.gifts)
        report.check("管理定价与用户端 66 项公开倍率同版", self.defaults)
        report.check("五种计价模式、规格和预扣金额", self.prices)
        report.check("目录与周期默认值", self.catalog)
        image = report.check("双实例重复生成、免费批次与利润", self.image)
        report.check("渠道请求号、实收与积分流水对账，管理员日志筛选和只读限制", self.logs, image)
        pack = report.check("易支付错签、有效签名错金额、双实例并发通知与履约后重放", self.pack)
        report.check("并发消费、同键回放与余额同步", self.concurrent, pack)
        report.check("聊天实际用量与同键重放", self.chat, pack)
        report.check("回查断网、视频实际用量、逆序退差、终态重放", self.video, pack)
        plan = report.check("年付开通、升级期间退款与补发", self.upgrade, pack)
        report.check("后台账户、会员、超市、目录与历史筛选", self.history, plan)
        report.check("跨页独立购买、充值批次与余额增量", self.purchase_pages, plan)
        report.check("正常收款后模拟履约异常，等待重启补偿", self.interruption, plan)
        report.check("多实例同步延迟和资源采样", lambda: self.resources(report))
        report.check("验收数据一致性", self.consistency)

    def email(self):
        email = "qa@example.invalid"
        endpoint = "/api/user/verification"
        api(self.one, endpoint, body={"email":email,"purpose":"register"})
        message = self.mock.mail.inbox.get(timeout=3)
        code = re.search(r"\b[0-9]{6}\b", message).group(0)
        data = dict(email=email,username="qa_email",code=code,agreement=True,password="QA-pass-1234")
        api(self.two, "/api/user/register", body=data)
        assert not json.loads(request(self.one,"/api/user/register",body=data)[1])["success"]
        login(self.one,email)
        api(self.one,endpoint,body={"email":email,"purpose":"reset"})
        message = self.mock.mail.inbox.get(timeout=3)
        link = urlsplit(message.split()[-1])
        assert link.netloc == urlsplit(self.one).netloc and link.path == "/sign-in"
        data = {"email":email,"token":parse_qs(link.query)["token"][0]}
        new = api(self.two, "/api/user/reset", body=data)["password"]
        request(self.one, "/api/user/reset", body=data, status=(400,409))
        assert not json.loads(request(self.one,"/api/user/login",body={"username":email,"password":"QA-pass-1234"})[1])["success"]
        login(self.one,email,new)

    def access(self):
        request(self.one, POINTS, status=(401,))
        request(self.two, POINTS+"?user_id=1", cookie=self.member, status=(400,))
        # 普通用户直调后台入口必须先被权限拦截，不能依赖隐藏菜单、无效参数或查无订单。
        user = f"users/{self.uid}/"
        routes = {
            "GET": ("pricing", "usage", "benefits", "products", "members", "customers", "accounts", "access", "users",
                    f"accounts/{self.uid}/batches", f"accounts/{self.uid}/flows", f"members/{self.uid}/changes",
                    f"customers/{self.uid}/purchases", user + "shop", user + "orders/1"),
            "PUT": ("access", "benefits", "pricing", "products"),
            "POST": ("users", "pricing/reset", user + "shop/quote", user + "orders", user + "orders/1/cancel"),
        }
        for method, paths in routes.items():
            for path in paths:
                request(self.one, ADMIN + path, method=method, cookie=self.member,
                        body=None if method == "GET" else {}, status=(403,))
        request(self.one, ADMIN+"pricing", cookie=self.admin, method="PUT", body={}, status=(403,), headers={"Origin":"https://other.invalid"})
        request(self.one, POINTS+"/order", cookie=self.member, method="PUT", body={"order":["free","free","member"]}, status=(400,))
        api(self.two, ADMIN+"pricing", self.admin)

    def panel(self, origin=None):
        return api(origin or self.one, POINTS, self.member)

    def gifts(self):
        login(self.two, "qa_member")
        assert self.panel()["balance"]["free"] == "100"
        page = api(self.two,POINTS+"/details?tab=earned&page_size=1",self.member)
        assert page["total"]==2 and len(page["items"])==1
        resp, body = request(self.one,POINTS+"/export?tab=earned",cookie=self.member)
        assert resp.getheader("Content-Type").startswith("text/csv")
        rows = list(csv.reader(body.decode("utf-8-sig").splitlines()))
        assert len(rows)==3 and sorted(int(row[5]) for row in rows[1:])==[20,80]

    def defaults(self):
        prices = api(self.one, ADMIN + "pricing", self.admin)
        rates = api(self.two, POINTS+"/rates", self.member)
        assert rates["billing_enabled"] and rates["revision"] == prices["revision"]
        fields = {"model","spec","unit","multiplier"}
        assert len(prices["items"]) == len(rates["items"]) == 66
        assert all(set(p) == fields | {"priced"} and p["priced"] for p in rates["items"])
        def keys(rows):
            return {tuple(p[k] for k in sorted(fields)) for p in rows}
        assert keys(prices["items"]) == keys(rates["items"])
        extended = api(self.two, POINTS+"/rates?include_metadata=true", self.member)
        assert extended["revision"] == prices["revision"] and len(extended["items"]) == len(prices["items"])
        for source, public in zip(prices["items"], extended["items"]):
            assert set(public) == fields | {"priced", "mode", "tags", "billing_method"}
            assert all(public[k] == source[k] for k in public if k != "priced")

    def history(self):
        def query(path):
            return api(self.one, ADMIN + path, self.admin)
        account = query("accounts?username=qa_mem&page_size=1")
        assert account["total"] == 1 and account["items"][0]["balance"] == self.panel()["balance"]
        directory = query("users?username=qa_mem")
        person = directory["items"][0]
        assert directory["total"] == 1 and person["id"] == self.uid and "password" not in person
        members = query("members?status=active&cycle=year&username=qa_mem")
        assert members["total"] == 1 and members["items"][0]["membership"]["status"] == "active"
        changes = query(f"members/{self.uid}/changes?page_size=1")
        assert changes["total"] == 2 and len(changes["items"]) == 1
        customers = query("customers?status=available&username=qa_mem")
        purchases = query(f"customers/{self.uid}/purchases?status=available")
        assert customers["total"] == purchases["total"] == 1
        assert customers["items"][0]["balance"] == purchases["items"][0]["remaining"] == self.panel()["balance"]["recharge"]
        for kind in ("batches","flows"):
            base = f"accounts/{self.uid}/{kind}?page_size=1"
            a, b = query(base+"&page=1"), query(base+"&page=2")
            assert a["total"] == b["total"] and a["total"] > 1
            assert a["items"][0]["id"] != b["items"][0]["id"]
            request(self.two, ADMIN + base, cookie=self.member, status=(403,))
        request(self.one, ADMIN + f"accounts/{self.uid}/batches", method="PUT", cookie=self.admin, body={}, status=(404,405))

    def prices(self):
        for model, spec, n, expected in [
            ("gpt-6.1-sol","",20000,"0.29930000"),
            ("wan3.0-video","720p",5,"3.00000000"),
            ("happywan","720p",55,"27.00000000"),
            ("doubao-seedance-2.0","720p",5,"11.50000000"),
            ("doubao-seedream-5-5","",1,"0.23000000")]:
            usage = dict(input=0,output=n,cache_read=0,cache_write=0,video_with_input=0,video_without_input=0)
            quote = api(self.one,POINTS+"/quote",self.member,body=dict(usage=usage,model=model,spec=spec))
            assert quote["amount"]==expected,(model,quote["amount"],expected)
            if model == "gpt-6.1-sol":
                # 倍率只参与积分换算，预扣金额仍展示模型原价。
                assert quote["multiplier"] == "0.5" and quote["points"] == "2", quote
        assert self.panel()["balance"]["total"] == "100"

    def catalog(self):
        items = api(self.one,"/api/canvas/shop",self.member)["items"]
        assert len([p for p in items if p["kind"]=="pack"])==6
        for cycle, periods in [("month",1),("quarter",3),("year",12)]:
            plans = [p for p in items if p["cycle"]==cycle]
            assert len(plans)==5 and all(p["periods"]==periods and p["days"]==31*periods for p in plans)

    def image(self):
        path = "/v1/images/generations"
        def submit(host):
            return request(host,path,token=True,body=IMAGE,key="same_image",status=(200,409,202))
        results = parallel(submit, [self.one,self.two])
        done = next(row for row in results if row[0].status==200)
        task = done[0].getheader("X-Task-Id")
        assert task and submit(self.two)[0].getheader("X-Task-Id")==task and self.mock.calls[path]==1
        self.image_id = task
        assert self.panel()["balance"]["free"]=="97"
        request(self.one,POINTS+"/charges/"+task,cookie=self.admin,status=(404,))
        charge=api(self.two,POINTS+"/charges/"+task,self.member)
        assert charge["status"]=="settled" and charge["charged_points"]=="3"

    def logs(self):
        """核对 A273、A274。以模拟上游实收记录对照同步生成的本站请求号、日志和积分流水。"""
        logs = api(self.two,ADMIN+"usage?username=qa_mem&model=doubao-seedream&page_size=1",self.admin)
        assert logs["total"]==1
        row = logs["items"][0]
        assert re.fullmatch(r"yh_[0-9]+", self.image_id)
        assert row["request_id"] == self.image_id and not row["task_id"]
        assert self.mock.receipts == [(row["request_id"], row["channel_paid"])]
        flows = api(self.one, ADMIN + f"accounts/{self.uid}/flows?source=debit", self.admin)
        assert flows["total"] == 1
        debit = flows["items"][0]
        assert debit["request_id"] == self.image_id and not debit["task_id"]
        assert int(debit["points"]) == -int(row["points"])
        assert "due" not in row and all("due" not in part for part in row["details"]), row
        assert row["points"]=="3" and row["paid"]=="0.09600000",row
        assert row["delta"] == row["unpaid"] == "0.00000000", row
        assert row["channel_paid"]=="0.01000000" and row["profit"]=="-0.01000000",row
        request(self.one,ADMIN+"usage",method="DELETE",cookie=self.admin,status=(404,405))
        request(self.two,ADMIN+"usage?page_size=400",cookie=self.admin,status=(400,))

    def checkout(self, sku, cents, key, cycle="once"):
        selection = dict(id=sku,kind="pack" if cycle=="once" else "plan",cycle=cycle,revision=0)
        quote = api(self.one,"/api/canvas/shop/quote",self.member,body=selection)
        assert quote["payable_cents"]==cents, (sku,quote["payable_cents"])
        order = api(self.one,"/api/canvas/orders",self.member,body=dict(**selection,method="test_form",payable_cents=cents),key=key)
        assert order["status"]=="pending"
        return order["order_id"], notice(order["payment_form"], key)

    def notify(self, host, payment):
        return request(host,"/api/user/epay/notify", form=payment)[1]

    def pack(self):
        """分别验证签名和金额，确认并发通知及事后重放只给原订单入账一次。"""
        oid, payment = self.checkout("light",49900,"pack_first")
        assert self.notify(self.one, dict(payment, sign="0" * 32)) == b"fail"
        wrong_amount = dict(payment, money="499.01")
        wrong_amount["sign"] = sign(wrong_amount)
        assert self.notify(self.two, wrong_amount) == b"fail"
        assert api(self.one, "/api/canvas/orders/" + oid, self.member)["status"] == "pending"
        assert self.panel()["balance"]["recharge"]=="0"
        assert parallel(lambda h:self.notify(h,payment), [self.one,self.two])==[b"success"]*2
        assert self.panel(self.two)["balance"]["recharge"]=="11250"
        order=api(self.two,"/api/canvas/orders/"+oid,self.member)
        assert order["status"]=="fulfilled" and not order.get("payment_form")
        assert self.notify(self.one, payment) == b"success"
        assert self.panel(self.two)["balance"]["recharge"] == "11250"
        request(self.one,"/api/canvas/orders/"+oid,cookie=self.admin,status=(404,))

    def concurrent(self):
        before = int(self.panel()["balance"]["total"])
        def run(pair):
            key, host = pair
            return request(host,"/v1/images/generations",token=True,body=IMAGE,key=key)[0].getheader("X-Task-Id")
        keys = [("image_a",self.one),("image_b",self.two)]
        tasks = parallel(run,keys)
        assert len(set(tasks))==2 and tasks==parallel(run,keys)
        assert before-int(self.panel(self.two)["balance"]["total"])==6

    def chat(self):
        """核对小额文本预扣、补扣分别向上取整，以及同键重放后的实际用量。"""
        path = "/v1/chat/completions"
        body = {"model":"glm-5.4","messages":[{"role":"user","content":"local mock"}],"max_tokens":512}
        # 预扣 0.008096 元，实际 0.012 元，正尾差 0.003904 元单独扣一分。
        initial = int(self.panel()["balance"]["total"])
        response, _ = request(self.one,path,body=body,token=True,key="chat_minimum")
        assert self.mock.calls[path] == 1 and int(self.panel(self.two)["balance"]["total"]) == initial - 2
        task = response.getheader("X-Task-Id")
        row = api(self.two, ADMIN+"usage?request_id="+task, self.admin)["items"][0]
        assert row["delta"] == "0.00390400" and row["unpaid"] == "0.00000000" and row["points"] == "2", row
        body["max_tokens"] = 4096
        first, raw = request(self.one,path,body=body,token=True,key="chat")
        task = first.getheader("X-Task-Id")
        assert task and json.loads(raw)["choices"][0]["message"]["content"]=="qa"
        second,_ = request(self.two,path,body=body,token=True,key="chat",status=(200,410))
        assert second.getheader("X-Task-Id")==task and self.mock.calls[path]==2
        rows = api(self.two, ADMIN+"usage?request_id="+task, self.admin)
        assert rows["total"] == 1, rows
        log = rows["items"][0]
        assert not log["task_id"] and log["request_id"] == task, log
        assert "due" not in log and log["prepaid"] == "0.03676800" and log["points"] == "1", log
        assert log["delta"] == "-0.02476800" and log["unpaid"] == "0.00000000", log

    def start_video(self,key):
        res,_=request(self.one,"/v1/video/generations",token=True,body=VIDEO,key=key)
        return res.getheader("X-Task-Id"), list(self.mock.tasks)[-1]

    def video(self):
        task, upstream = self.start_video("async_success")
        charge=api(self.two,POINTS+"/charges/"+task,self.member)
        assert charge["estimate"]["amount"]=="11.50000000"
        before = self.panel()["balance"]
        self.mock.disconnect = upstream
        try:
            request(self.two, "/v1/tasks/"+task, token=True, status=(502,))
            assert self.panel(self.two)["balance"] == before
        finally:
            self.mock.disconnect = None
        self.mock.tasks[upstream] = dict(status="succeeded",resolution="720p",duration=5,
            content={"video_url":"https://qa.invalid/video.mp4"},usage={"completion_tokens":3000,"total_tokens":3000})
        for host in (self.two,self.one):
            request(host,"/v1/tasks/"+task,token=True)
        charge=api(self.two,POINTS+"/charges/"+task,self.member)
        assert charge["actual"]["amount"]=="0.13800000" and charge["status"]=="partial", charge
        logs=api(self.one,ADMIN+"usage?task_id="+task,self.admin)
        assert logs["total"]==1
        row=logs["items"][0]
        assert row["delta"] == "-11.36200000" and row["unpaid"] == "0.00000000", row
        assert row["channel_paid"] is None and row["profit"] is None
        assert Decimal(row["paid"])==sum(Decimal(part["paid"]) for part in row["details"])

    def upgrade(self):
        _,payment=self.checkout("standard",56900,"year_first","year")
        assert self.notify(self.two,payment)==b"success"
        before=self.panel()
        assert before["membership"]["status"]=="active" and before["balance"]["member"]=="1500"
        api(self.one,POINTS+"/order",self.member,body={"order":["member","recharge","free"]},method="PUT")
        task, upstream = self.start_video("async_upgrade")
        partial = self.panel()
        held = 1500-int(partial["balance"]["member"])
        assert held>0
        _,payment=self.checkout("advanced",63000,"year_upgrade","year")
        assert self.notify(self.two,payment)==b"success"
        active=self.panel()
        assert active["membership"]["expires_at"]==before["membership"]["expires_at"]
        assert int(active["balance"]["member"])==4600-held
        self.mock.tasks[upstream]={"status":"failed"}
        for host in (self.one,self.two):
            request(host,"/v1/tasks/"+task,token=True)
        assert self.panel()["balance"]["member"]=="4600"
        rows=api(self.one,ADMIN+"usage?task_id="+task,self.admin)
        assert rows["total"]==2 and sum(int(r["points"]) for r in rows["items"])==0
        with self.db() as db:
            assert db.execute("SELECT COUNT(*) FROM point_record WHERE user_id=? AND request_key LIKE 'canvas_reissue_%'",(self.uid,)).fetchone()[0]==1

    def db(self):
        return closing(sqlite3.connect(self.tmp/"acceptance.db", timeout=10, isolation_level=None))

    def purchase_pages(self):
        """在原首笔之外完成 20 笔模拟回调，用真实批次覆盖默认分页边界。"""
        before = int(self.panel()["balance"]["recharge"])
        orders = set()
        for i in range(20):
            oid, payment = self.checkout("light", 49900, f"qa_page_{i:02d}")
            assert self.notify(self.two, payment) == b"success"
            orders.add(oid)
        assert len(orders) == 20
        assert int(self.panel()["balance"]["recharge"]) == before + 20 * 11250
        path = ADMIN + f"accounts/{self.uid}/batches?source=recharge&page_size=20"
        first, last = (api(self.one, path + f"&page={n}", self.admin) for n in (1, 2))
        assert first["total"] == last["total"] == 21
        assert len(first["items"]) == 20 and len(last["items"]) == 1
        assert len({row["batch_id"] for row in first["items"] + last["items"]}) == 21

    def interruption(self):
        """在收款已落库后中断积分履约，记录补单前的实际充值余额。"""
        oid,payment=self.checkout("light",49900,"recovery_pack")
        self.before_recovery = int(self.panel()["balance"]["recharge"])
        with self.db() as db:
            db.execute("CREATE TRIGGER qa_failure BEFORE INSERT ON point_flow BEGIN SELECT RAISE(ABORT,'QA interrupted'); END")
            try:
                assert self.notify(self.one,payment)==b"fail"
                assert db.execute("SELECT status FROM canvas_order_record WHERE id=?",(oid,)).fetchone()==("paid",)
                assert not db.execute("SELECT id FROM point_record WHERE user_id=? AND request_key=?",
                                      (self.uid, "canvas_buy_" + oid)).fetchone()
            finally:
                db.execute("DROP TRIGGER qa_failure")
        self.interrupted = oid

    def resources(self, report):
        """Short fixed workload. ps and host RAM describe both Go processes, not the whole machine."""
        def sample():
            data = subprocess.check_output(["ps","-p",",".join(map(str,self.pids)),"-o","pcpu=","-o","rss="],
                                           env={"PATH":os.environ["PATH"],"LC_ALL":"C"}, text=True)
            rows = [row.split() for row in data.splitlines()]
            assert len(rows) == 2
            cpu = sum(float(row[0]) for row in rows)/(os.cpu_count() or 1)
            ram = 1024 * sum(int(row[1]) for row in rows)
            return cpu, ram
        try:
            memory = os.sysconf("SC_PHYS_PAGES") * os.sysconf("SC_PAGE_SIZE")
        except (ValueError,OSError):
            memory = int(subprocess.check_output(["/usr/sbin/sysctl","-n","hw.memsize"]))
        order = ["recharge","free","member"]
        start = time.monotonic()
        api(self.one, POINTS+"/order", self.member, method="PUT", body={"order":order})
        visible = api(self.two, ADMIN+"accounts?username=qa_mem", self.admin)
        assert visible["items"][0]["order"] == order
        report.meta["sync_ms"] = round((time.monotonic()-start)*1000,2)
        assert report.meta["sync_ms"] <= 3000
        def read(host):
            start = time.monotonic()
            assert self.panel(host)["balance"] == visible["items"][0]["balance"]
            return (time.monotonic()-start)*1000
        samples, timings = [sample()], []
        with ThreadPoolExecutor(max_workers=4) as pool:
            for _ in range(3):
                pending = [pool.submit(read,h) for h in (self.one,self.two)*4]
                samples.append(sample())
                timings.extend(p.result() for p in pending)
        cpu, ram = map(max,zip(*samples))
        report.meta["panel"] = {"requests":len(timings),"concurrency":4,"p95_ms":round(sorted(timings)[-2],2),
                                "max_ms":round(max(timings),2),"process_cpu_pct":round(cpu,3),
                                "process_rss_mib":round(ram/(1024**2),2), "process_memory_pct":round(ram*100/memory,3)}
        assert max(timings) <= 2000 and cpu <= 80 and ram * 100 / memory <= 80

    def recovery(self, dist):
        """验证重启按原订单补发一批，重复启动不重复入账，会员到期不影响该批充值。"""
        with instance(self.tmp,13,dist,self.mock,clock=32*86400) as (host,_):
            order=api(host,"/api/canvas/orders/"+self.interrupted,self.member)
            assert order["status"]=="fulfilled"
            panel=self.panel(host)
            assert panel["membership"]["period"]==2 and panel["balance"]["member"]=="4600",panel
            assert int(panel["balance"]["recharge"]) == self.before_recovery + 11250
        with instance(self.tmp,14,dist,self.mock,clock=32*86400) as (host,_):
            assert self.panel(host)["balance"]==panel["balance"]
            with self.db() as db:
                grants = db.execute(
                    "SELECT r.user_id,r.request_key,r.delta,b.user_id,b.source,b.remaining "
                    "FROM canvas_order_flow f LEFT JOIN point_record r ON r.id=f.point_record_id "
                    "LEFT JOIN point_batch_info b ON b.point_record_id=r.id "
                    "WHERE f.canvas_order_id=? AND f.status='fulfilled'", (self.interrupted,)
                ).fetchall()
                assert grants == [(self.uid, "canvas_buy_" + self.interrupted, 11250, self.uid, "recharge", 11250)]
        with instance(self.tmp,15,dist,self.mock,clock=373*86400) as (host,_):
            ended=self.panel(host)
            assert ended["membership"]["status"]=="expired" and ended["balance"]["member"]=="0"
            assert ended["balance"]["recharge"]==panel["balance"]["recharge"]

    def browser_audit(self):
        """核对隔离浏览器本次实际发布的变更，取消和校验失败不可产生成功日志。"""
        uid = api(self.one, "/api/user/self", self.admin)["id"]
        with self.db() as db:
            rows = db.execute(
                "SELECT action,object,create_time,request_id,previous,current FROM operation_audit_log "
                "WHERE actor_id=? AND result='success' ORDER BY id", (uid,)
            ).fetchall()
        actions = {row[0] for row in rows}
        required = {"user.create", "user.edit", "user.status", "user.roles", "canvas.access",
                    "canvas.products.add", "canvas.products.edit", "canvas.products.unlist", "canvas.products.list"}
        assert not required - actions, sorted(required - actions)
        assert "canvas.benefits" not in actions
        assert all(obj and stamp and key for _, obj, stamp, key, _, _ in rows)
        changes = [(action, json.loads(before), json.loads(after))
                   for action, obj, _, _, before, after in rows if obj == "canvas/model/qa-ui-model"]
        assert [x[0] for x in changes] == ["canvas.pricing.add", "canvas.pricing.edit", "canvas.pricing.remove"]
        assert changes[0][2] == changes[1][1] and changes[1][2] == changes[2][1]
        for snapshot, expected in zip(changes[1][1:], ("1.235", "1.245")):
            assert {r["spec"]: r["input"] for r in snapshot} == {"": expected, "16k": "1.9"}
        for obj in ("canvas/pack/qa_browser_pack", "canvas/plan/qa_browser_plan"):
            toggles = [a for a, key, *_ in rows if key == obj and a in ("canvas.products.unlist", "canvas.products.list")]
            assert toggles == ["canvas.products.unlist", "canvas.products.list", "canvas.products.unlist"], obj

    def meter_evidence(self):
        """浏览器完成后在临时库切换视频计价。仅消耗当期会员积分，不动重启补单的充值余额。"""
        api(self.one, POINTS + "/order", self.member, method="PUT", body={"order": ["member", "free", "recharge"]})
        # 步骤1：按秒双价不能启用零输出价，错误请求不得发布部分配置。
        path = ADMIN + "pricing"
        original = api(self.one, path, self.admin)
        prices = [r for r in original["items"] if r["model"] != VIDEO["model"]]
        tier = dict(model=VIDEO["model"], spec="720p", mode="second_io", unit="second", multiplier="1",
                    input="0.3", output="0.6", cache_read=None, cache_write=None, video_with_input=None,
                    video_without_input=None)
        update = dict(original, replace=True, items=prices + [tier, dict(tier, spec="480p", output="0.000")])
        request(self.one, path, method="PUT", cookie=self.admin, body=update, status=(400,))
        assert api(self.two, path, self.admin) == original
        update["items"].pop()
        api(self.one, path, self.admin, method="PUT", body=update)
        before = self.panel()["balance"]
        for key, body in (("duration_alias", dict(VIDEO, duration=0, seconds=6)),
                          ("size_alias", dict(VIDEO, size="480p"))):
            request(self.one, "/v1/video/generations", token=True, body=body, key=key, status=(400,))
        assert self.panel(self.two)["balance"] == before
        # 步骤2：纯文生视频不接受额外输入时长。等待同一任务可信终态，核对只结一次。
        task, upstream = self.start_video("seconds_evidence")
        result = dict(status="succeeded", resolution="720p", duration=5, content={"video_url":"https://qa.invalid/test.mp4"})
        self.mock.tasks[upstream] = dict(result, usage={"input_seconds":1, "output_seconds":5})
        request(self.two, "/v1/tasks/" + task, token=True, status=(503,))
        held = api(self.one, POINTS + "/charges/" + task, self.member)
        assert held["status"] == "review" and held["estimate"]["amount"] == "3.00000000"
        assert api(self.one, ADMIN + "usage?task_id=" + task, self.admin)["total"] == 0
        self.mock.tasks[upstream] = dict(result, usage={"input_seconds":0, "output_seconds":5})
        for host in (self.one, self.two):
            request(host, "/v1/tasks/" + task, token=True)
        logs = api(self.two, ADMIN + "usage?task_id=" + task, self.admin)
        assert logs["total"] == 1 and "due" not in logs["items"][0]
        assert logs["items"][0]["prepaid"] == "3.00000000"
        # 步骤3：逐张结果格式无效只保留预扣。同键重放不再派发，也不写成功或退款日志。
        image_path = "/v1/images/generations"
        default_result = self.mock.image_result
        try:
            for key, item in (("invalid_url", {"url":"not-a-url"}), ("invalid_data", {"b64_json":"!"})):
                self.mock.image_result = {"data":[item]}
                calls = self.mock.calls[image_path]
                first, _ = request(self.one, image_path, body=IMAGE, token=True, key=key, status=(502,))
                task = first.getheader("X-Task-Id")
                replay, _ = request(self.two, image_path, body=IMAGE, token=True, key=key, status=(202,))
                assert task and replay.getheader("X-Task-Id") == task and self.mock.calls[image_path] == calls + 1
                assert api(self.two, POINTS + "/charges/" + task, self.member)["status"] == "review"
                assert api(self.one, ADMIN + "usage?request_id=" + task, self.admin)["total"] == 0
        finally:
            self.mock.image_result = default_result
        assert self.panel()["balance"]["recharge"] == before["recharge"]

    def consistency(self):
        with self.db() as db:
            assert db.execute("PRAGMA integrity_check").fetchone()==("ok",)
            checks = [
                "SELECT id FROM point_batch_info WHERE remaining<0",
                "SELECT id FROM point_account_info WHERE balance<0 OR frozen<0",
                "SELECT a.id FROM point_account_info a WHERE a.balance != (SELECT COALESCE(sum(b.remaining),0) FROM point_batch_info b WHERE b.user_id=a.user_id)",
                "SELECT r.id FROM point_record r WHERE r.delta != (SELECT COALESCE(sum(f.delta),0) FROM point_flow f WHERE f.point_record_id=r.id)",
                "SELECT b.id FROM point_batch_info b WHERE b.remaining != (SELECT COALESCE(sum(f.delta),0) FROM point_flow f WHERE f.point_batch_id=b.id)",
                "SELECT f.id FROM point_flow f LEFT JOIN point_record r ON r.id=f.point_record_id LEFT JOIN point_batch_info b ON b.id=f.point_batch_id WHERE b.id IS NULL OR r.id IS NULL OR b.user_id!=r.user_id",
                "SELECT id FROM canvas_order_record o WHERE status='fulfilled' AND NOT EXISTS (SELECT 1 FROM canvas_order_flow f WHERE f.canvas_order_id=o.id AND f.status='fulfilled')",
                "SELECT request_id,kind FROM canvas_usage_log GROUP BY request_id,kind HAVING count(*)!=1",
            ]
            for query in checks:
                assert not db.execute(query).fetchall(),query
