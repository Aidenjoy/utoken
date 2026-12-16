package model

import (
	"runtime"
	"strconv"
	"time"
)

func (r *insightReader) sales() {
	r.read("Orders placed", []string{"Channel", "Currency", "Kind", "Product ID", "Orders", "Ordered cents", "Pending cents"}, r.period("payment_order_info").Where("channel<>'admin'").Select("channel,currency,kind,product_id,COUNT(*),SUM(amount),SUM(CASE WHEN status IN ('pending','processing','review') AND COALESCE(paid_at,0)=0 THEN amount ELSE 0 END)").Group("channel,currency,kind,product_id").Order("channel,currency,kind,product_id"))
	r.read("Confirmed receipts", []string{"Channel", "Currency", "Kind", "Product ID", "Users", "Orders", "Paid cents"}, r.db.Model(&PaymentOrder{}).Where("paid_at>=? AND paid_at<? AND channel<>'admin'", r.start.Unix(), r.end.Unix()).Select("channel,currency,kind,product_id,COUNT(DISTINCT user_id),COUNT(*),SUM(amount)").Group("channel,currency,kind,product_id").Order("channel,currency,kind,product_id"))
	r.read("Completed refunds", []string{"Channel", "Currency", "Kind", "Product ID", "Orders", "Refund cents"}, r.db.Table("payment_refund_record f").Joins("JOIN payment_order_info o ON o.id=f.payment_order_id").Where("f.status='refunded' AND f.update_time>=? AND f.update_time<? AND o.channel<>'admin'", r.start.Local(), r.end.Local()).Select("o.channel,o.currency,o.kind,o.product_id,COUNT(*),SUM(f.amount)").Group("o.channel,o.currency,o.kind,o.product_id").Order("o.channel,o.currency,o.kind,o.product_id"))
	r.read("Expiring memberships", []string{"Expired periods", "Renewed periods"}, r.db.Table("user_membership_info m").Where("m.ends_at>=? AND m.ends_at<? AND m.status='active' AND m.is_admin=?", r.start.Unix(), min(r.end.Unix(), r.now.Unix()+1), false).Select("COUNT(*),COUNT(CASE WHEN EXISTS (SELECT 1 FROM user_membership_info n WHERE n.user_id=m.user_id AND n.origin='renewal' AND n.starts_at=m.ends_at AND n.status='active' AND n.is_admin=?) THEN 1 END)", false))
	r.read("Membership sales", []string{"Membership orders", "Renewals"}, r.period("user_membership_info").Where("is_admin=?", false).Select("COUNT(*),COUNT(CASE WHEN origin='renewal' THEN 1 END)"))
}

func (r *insightReader) points() {
	now := r.now.Unix()
	grants := r.db.Table("point_record p").Joins("JOIN point_batch_info b ON b.point_record_id=p.id").Where("p.action='grant' AND p.create_time>=? AND p.create_time<?", r.start.Local(), r.end.Local())
	if r.f.User > 0 {
		grants = grants.Where("p.user_id=?", r.f.User)
	}
	if r.f.Activity != 0 {
		grants = grants.Joins("JOIN activity_reward_record w ON w.point_record_id=p.id").Where("w.activity_id=? AND w.status='paid'", r.f.Activity)
	}
	r.read("Grants by source", []string{"Source", "Grants", "Points"}, grants.Select("b.source,COUNT(*),SUM(p.delta)").Group("b.source").Order("b.source"))
	if r.f.Activity != 0 {
		return
	}
	ledger := r.period("point_record")
	batches := r.db.Model(&PointBatch{})
	pending := r.db.Model(&ConsumeOrder{}).Where("status NOT IN ('settled','refunded') AND freeze_id>0")
	if r.f.User > 0 {
		ledger = ledger.Where("user_id=?", r.f.User)
		batches = batches.Where("user_id=?", r.f.User)
		pending = pending.Where("user_id=?", r.f.User)
	}
	r.read("Ledger movements", []string{"Action", "Records", "Face amount", "Balance change"}, ledger.Select("action,COUNT(*),SUM(amount),SUM(delta)").Group("action").Order("action"))
	r.read("Current balances", []string{"Source", "Available points", "Expires within seven days", "Expired pending debit"}, batches.Where("remaining>0").Select("source,SUM(CASE WHEN expires_at=0 OR expires_at>? THEN remaining ELSE 0 END),SUM(CASE WHEN expires_at>? AND expires_at<=? THEN remaining ELSE 0 END),SUM(CASE WHEN expires_at>0 AND expires_at<=? THEN remaining ELSE 0 END)", now, now, now+604800, now).Group("source").Order("source"))
	r.read("Current holds", []string{"Business", "Orders", "Frozen points"}, pending.Select("business,COUNT(*),SUM(points)").Group("business").Order("business"))
	r.read("Consumption", []string{"Business", "Settled points", "Returned points"}, r.orders().Select("business,SUM(settled),SUM(returned)").Group("business").Order("business"))
}

// 按账户分页，子查询共用同一语句快照。不能按 release 是否存在推断冻结，足额结算没有 release。
func (r *insightReader) audit() {
	q := r.db.Table("point_account_info a")
	if r.f.User > 0 {
		q = q.Where("a.user_id=?", r.f.User)
	}
	q = q.Select(`a.user_id,a.balance,
 COALESCE((SELECT SUM(remaining) FROM point_batch_info b WHERE b.user_id=a.user_id),0),
 COALESCE((SELECT SUM(delta) FROM point_record p WHERE p.user_id=a.user_id),0),
 COALESCE((SELECT SUM(f.delta) FROM point_record p JOIN point_flow f ON p.id=f.point_record_id WHERE p.user_id=a.user_id),0),
 (SELECT COUNT(*) FROM point_record p WHERE p.user_id=a.user_id AND p.delta<>COALESCE((SELECT SUM(f.delta) FROM point_flow f WHERE f.point_record_id=p.id),0)),
 (SELECT COUNT(*) FROM point_batch_info b WHERE b.user_id=a.user_id AND b.remaining<>COALESCE((SELECT SUM(f.delta) FROM point_flow f WHERE f.point_batch_id=b.id),0)),
 (SELECT COUNT(*) FROM consume_order_info o LEFT JOIN point_record p ON p.id=o.freeze_id WHERE o.user_id=a.user_id AND o.points>0 AND (p.id IS NULL OR p.user_id<>o.user_id OR p.action<>'freeze' OR p.delta<>-o.points OR (o.status NOT IN ('settled','refunded') AND EXISTS (SELECT 1 FROM point_record x WHERE x.debit_record_id=p.id)) OR (o.status='settled' AND (o.settled+o.returned>o.points OR NOT EXISTS (SELECT 1 FROM point_record s WHERE s.id=o.record_id AND s.user_id=o.user_id AND s.action='settle' AND s.amount=o.settled) OR (o.points>o.settled AND NOT EXISTS (SELECT 1 FROM point_record x WHERE x.id=o.release_id AND x.debit_record_id=p.id AND x.delta=o.returned AND x.amount=o.points-o.settled)))) OR (o.status='refunded' AND (o.returned>o.points OR NOT EXISTS (SELECT 1 FROM point_record x WHERE x.debit_record_id=p.id AND x.id=o.record_id AND x.delta=o.returned AND x.action='release'))))),
 (SELECT COUNT(*) FROM point_record p WHERE p.user_id=a.user_id AND p.action='freeze' AND (SELECT COUNT(*) FROM consume_order_info o WHERE o.freeze_id=p.id AND o.user_id=a.user_id)<>1)`).Order("a.user_id").Offset((max(1, r.f.Page) - 1) * 100)
	r.read("Account reconciliation", []string{"User ID", "Balance", "Batches", "Ledger", "Flows", "Record mismatches", "Batch mismatches", "Invalid holds", "Unmatched holds"}, q)
	if r.err != nil {
		return
	}
	t := &r.tables[0]
	t.Columns = append(t.Columns, "Discrepancy")
	for i, v := range t.Rows {
		differs := v[1] != v[2] || v[2] != v[3] || v[3] != v[4] || v[5] != "0" || v[6] != "0" || v[7] != "0" || v[8] != "0"
		t.Rows[i] = append(v, strconv.FormatBool(differs))
	}
}

func (r *insightReader) costs() {
	for _, item := range []struct{ field, label string }{{"model", "Model"}, {"business", "Business"}, {"user_id", "User ID"}, {"day", "Day"}} {
		r.read("Cost by "+item.field, []string{item.label, "Orders", "Estimated cents", "Confirmed cents", "Unconfirmed orders", "Free estimated cents", "Settled points"}, r.orders().Select(item.field+",COUNT(*),SUM(estimated),SUM(actual),COUNT(CASE WHEN actual IS NULL THEN 1 END),SUM(CASE WHEN is_free=? THEN estimated ELSE 0 END),SUM(settled)", true).Group(item.field).Order("SUM(estimated) DESC,"+item.field))
	}
	// 历史会员快照为文本，跨库不依赖 JSON 运算符；只展示最近 100 笔。
	var rows []ConsumeOrder
	if r.err != nil {
		return
	}
	r.err = r.orders().Select("id,model,member,is_free,is_promotion,terms,quantity,points,settled,actual,estimated").Where("status='settled'").Order("id DESC").Limit(100).Find(&rows).Error
	t := InsightTable{Title: "Recent settled orders", Columns: []string{"Order ID", "Model", "Estimated cents", "Confirmed cents", "Member quote reduction", "Settled points"}, Rows: [][]string{}}
	for _, o := range rows {
		actual := "—"
		if o.Actual != nil {
			actual = strconv.FormatInt(*o.Actual, 10)
		}
		m := o.Member.Data
		reduction := "0"
		if m.UserMembershipID > 0 && m.Rate > 0 && m.Rate < 10000 && !o.Free {
			// 排除先于会员折扣生效的促销差价，仅使用冻结的价目。
			base := m.Original
			if o.Promotion {
				var err error
				base, _, err = o.Terms.Data.priced(true).Calculate(o.Quantity)
				if err != nil {
					base = 0
				}
			}
			if base < o.Points {
				reduction = "—"
			} else {
				reduction = strconv.FormatInt(base-o.Points, 10)
			}
		}
		t.Rows = append(t.Rows, []string{strconv.FormatInt(o.ID, 10), o.Model, strconv.FormatInt(o.Estimated, 10), actual, reduction, strconv.FormatInt(o.Settled, 10)})
	}
	r.tables = append(r.tables, t)
}

func (r *insightReader) health() {
	db, err := r.db.DB()
	if err != nil {
		r.err = err
		return
	}
	started := time.Now()
	if r.err = db.PingContext(r.db.Statement.Context); r.err != nil {
		return
	}
	stat := db.Stats()
	number := strconv.Itoa
	r.tables = append(r.tables, InsightTable{"Database pool", []string{"Ping microseconds", "Open connections", "In use", "Wait count", "Goroutines"}, [][]string{{strconv.FormatInt(time.Since(started).Microseconds(), 10), number(stat.OpenConnections), number(stat.InUse), strconv.FormatInt(stat.WaitCount, 10), number(runtime.NumGoroutine())}}})
	r.read("Order backlog", []string{"Status", "Orders", "Frozen points"}, r.db.Model(&ConsumeOrder{}).Where("status NOT IN ('settled','refunded')").Select("status,COUNT(*),SUM(points)").Group("status").Order("status"))
	r.read("Pending payments", []string{"Status", "Orders"}, r.db.Model(&PaymentOrder{}).Where("status IN ('pending','processing','review','paid','refunding')").Select("status,COUNT(*)").Group("status").Order("status"))
	r.read("Delivery queue", []string{"Failed rewards", "Due notifications", "Pending events"}, r.db.Model(&Reward{}).Where("status='failed'").Select("COUNT(*),(SELECT COUNT(*) FROM notification_task WHERE status='published' AND next_run<=?),(SELECT COUNT(*) FROM activity_event_record WHERE status IN ('pending','failed'))", r.now.Unix()))
	var cfg BillingConfig
	if r.err != nil {
		return
	}
	if r.err = r.db.First(&cfg).Error; r.err != nil {
		return
	}
	p := cfg.Policy.Data
	day := r.now.In(billingZone).Format(time.DateOnly)
	limits := InsightTable{Title: "Budget status", Columns: []string{"Scope", "Usage", "Limit", "Hard limit", "Alert"}, Rows: [][]string{}}
	add := func(scope string, used, limit int64, hard bool) {
		limits.Rows = append(limits.Rows, []string{scope, strconv.FormatInt(used, 10), strconv.FormatInt(limit, 10), strconv.FormatBool(hard && limit > 0), strconv.FormatBool(limit > 0 && used >= limit)})
	}
	for _, scope := range []string{"daily", "monthly", "director", "canvas", "workbench"} {
		q := r.db.Model(&ConsumeOrder{})
		cap := p.businessCap(scope)
		if scope == "monthly" {
			cap = p.MonthlyCost
			q = q.Where("day>=? AND day<=?", day[:7]+"-01", day)
		} else {
			q = q.Where("day=?", day)
			if scope == "daily" {
				cap = p.DailyCost
			} else {
				q = q.Where("business=?", scope)
			}
		}
		var usage int64
		if r.err = q.Select("COALESCE(SUM(" + reservedCost + "),0)").Scan(&usage).Error; r.err != nil {
			return
		}
		add(scope, usage, cap, scope == "daily" || !p.WarnOnly)
	}
	var calls struct{ Peak, Refunds, Finished int64 }
	if r.err = r.db.Model(&ConsumeOrder{}).Where("day=?", day).Select(`COALESCE((SELECT MAX(rate_count) FROM (SELECT COUNT(*) AS rate_count FROM consume_order_info WHERE create_time>=? GROUP BY user_id) minute_calls),0) AS peak, COUNT(CASE WHEN status='refunded' AND issue='upstream rejected or failed' THEN 1 END) AS refunds, COUNT(CASE WHEN status IN ('settled','refunded') THEN 1 END) AS finished`, r.now.Add(-time.Minute).Local()).Scan(&calls).Error; r.err != nil {
		return
	}
	add("peak/min", calls.Peak, p.CallsPerMinute, false)
	if calls.Finished > 0 {
		add("upstream failure %", calls.Refunds*100/calls.Finished, p.FailurePercent, false)
	}
	if p.NonMemberPoints > 0 {
		var peak int64
		sub := r.db.Model(&ConsumeOrder{}).Where("day=?", day).Select("user_id,SUM(" + reservedPoints + ") AS total_points").Group("user_id")
		if r.err = r.db.Table("(?) u", sub).Where("NOT EXISTS (SELECT 1 FROM user_membership_info m WHERE m.user_id=u.user_id AND m.status='active' AND m.starts_at<=? AND m.ends_at>?)", r.now.Unix(), r.now.Unix()).Select("COALESCE(MAX(total_points),0)").Scan(&peak).Error; r.err != nil {
			return
		}
		add("nonmember", peak, p.NonMemberPoints, !p.WarnOnly)
	}
	r.tables = append(r.tables, limits)
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	r.tables = append(r.tables, InsightTable{"Instance resources", []string{"Health queries ms", "Heap MiB", "Logical CPUs"}, [][]string{{strconv.FormatInt(time.Since(started).Milliseconds(), 10), strconv.FormatUint(memory.HeapAlloc>>20, 10), number(runtime.NumCPU())}}})
}
