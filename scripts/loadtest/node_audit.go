package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Audit 保留核对证据，所有金额使用模拟额度单位。请求侧计数在汇总时按节点相加。
type Audit struct {
	Passed                                                                         bool
	Issues                                                                         []string
	Successful, Consumed, RetryChecks, RefundChecks, TaskRefunds, Users, Incorrect int
	UniqueUpstreamTasks, MatchedTasks                                              int
	Charged, Logged, Tokens, Expected                                              int64
}

// nodeLedger 只保留在途请求的回执，长稳测试不把全部请求 ID 保存在内存。
type nodeLedger struct {
	mock                                 *mockOnly
	config                               ChildConfig
	receipts                             sync.Map
	success, incorrect, retries, refunds atomic.Int64
}

// receipt 由 GORM 的成功写入回调填充，在当前请求返回前核对。
type receipt struct {
	count, user, token, quota int
	model                     string
}

// onLog 观察真实消费落库，按请求 ID 关联重试前后的同一计费会话。
func (l *nodeLedger) onLog(tx *gorm.DB) {
	row, ok := tx.Statement.Dest.(*model.Log)
	if !ok || row.Type != model.LogTypeConsume || tx.Error != nil {
		return
	}
	v, found := l.receipts.Load(row.RequestId)
	if !found {
		l.incorrect.Add(1)
		return
	}
	r := v.(*receipt)
	r.count++
	r.user, r.token, r.quota, r.model = row.UserId, row.TokenId, row.Quota, row.ModelName
}

// billingProbe 仅在串行退款和重试冒烟中观测预扣，不向并发压测路径加入额外余额查询。
type billingProbe struct {
	userID, wallet, token, pre int
	channels                   string
}

// balances 绕过缓存读取用户及令牌的真实存储值，任何读取失败均不能判为一致。
func (p *billingProbe) balances() (int, int, bool) {
	var user model.User
	var token model.Token
	if model.DB.Select("quota", "test_quota").First(&user, p.userID).Error != nil ||
		model.DB.Select("remain_quota").Where("user_id = ?", p.userID).First(&token).Error != nil || user.Quota != user.TestQuota {
		return 0, 0, false
	}
	return user.Quota, token.RemainQuota, true
}

// recordPrecharge 在请求真正抵达 Mock 前确认预扣存在，重试不得产生第二笔预扣。
func (p *billingProbe) recordPrecharge(channel string) {
	w, t, ok := p.balances()
	debit := p.wallet - w
	if !ok || debit <= 0 || debit != p.token-t || p.channels != "" && p.pre != debit {
		p.pre = -1
	} else {
		p.pre = debit
	}
	p.channels += channel
}

// settled 等待异步退款落库，校验余额、令牌对同一请求的净变化。
func (p *billingProbe) settled(quota int) bool {
	if p.pre <= 0 {
		return false
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		w, t, ok := p.balances()
		if ok && p.wallet-w == quota && p.token-t == quota {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

// observe 把网关生成的真实请求号传至 Mock，逐笔核对 HTTP 状态和消费日志的对应关系。
func (l *nodeLedger) observe(c *gin.Context) {
	if !scenarioRoute(c.Request) || l.mock.blocked.Load() != 0 {
		l.mock.blocked.Add(1)
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if c.Request.Method != http.MethodPost {
		c.Next()
		return
	}
	// 步骤1：仅记录当前请求。失败退款与渠道切换探针单独对照预扣前余额。
	id := c.GetString(common.RequestIdKey)
	c.Request.Header.Set("X-Loadtest-Request", id)
	r := &receipt{}
	l.receipts.Store(id, r)
	defer l.receipts.Delete(id)
	fault := c.GetHeader("X-Loadtest-Fault")
	var probe billingProbe
	if fault == "refund" || fault == "retry" {
		token := strings.TrimPrefix(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer "), "sk-")
		var t model.Token
		if model.DB.Select("user_id").Where(&model.Token{Key: token}).First(&t).Error == nil {
			probe.userID = t.UserId
			probe.wallet, probe.token, _ = probe.balances()
		}
		l.mock.probes.Store(id, &probe)
		defer l.mock.probes.Delete(id)
	}
	// 步骤2：真实调用完成后核对用户、Token、模型和落账次数。
	c.Next()
	status := c.Writer.Status()
	success := status >= 200 && status < 300
	valid := r.count == 0
	if success {
		l.success.Add(1)
		valid = r.count == 1 && r.user == c.GetInt("id") && r.token == c.GetInt("token_id") &&
			r.model == c.GetString("original_model") && r.quota > 0
	}
	switch fault {
	case "refund":
		valid = valid && status == 400 && probe.channels == "1" && probe.settled(0)
		if valid {
			l.refunds.Add(1)
		}
	case "retry":
		valid = valid && success && probe.channels == "12" && probe.settled(r.quota)
		if valid {
			l.retries.Add(1)
		}
	}
	if !valid {
		l.incorrect.Add(1)
	}
}

// checkChannels 任何渠道漂移都让节点拒绝继续出站，不调用可能回写异常配置的 GetSetting。
func (l *nodeLedger) checkChannels() error {
	var channels []model.Channel
	if err := model.DB.Find(&channels).Error; err != nil {
		return err
	}
	if len(channels) != 2 {
		l.mock.blocked.Add(1)
	}
	for _, ch := range channels {
		if ch.Type != constant.ChannelTypeOpenAI || ch.BaseURL == nil || *ch.BaseURL != l.config.MockURL || ch.Key != l.config.Secret || ch.Status != common.ChannelStatusEnabled ||
			!strings.HasPrefix(ch.Name, l.config.RunID+"-mock-") || (ch.Setting != nil && *ch.Setting != "") || ch.Models != nodeModels {
			l.mock.blocked.Add(1)
		}
	}
	if l.mock.blocked.Load() != 0 {
		return fmt.Errorf("本次 Mock 渠道完整性检查失败")
	}
	return nil
}

// snapshot 检查所有渠道归属、连接池和共享任务积压；停止发压后才做全量对账。
func (l *nodeLedger) snapshot(final bool) (NodeStats, error) {
	db, err := model.DB.DB()
	if err != nil {
		return NodeStats{}, err
	}
	pool := db.Stats()
	s := NodeStats{DBOpen: pool.OpenConnections, DBInUse: pool.InUse, DBMax: pool.MaxOpenConnections, DBWait: pool.WaitCount, Outbound: l.mock.outbound.Load()}
	if err := l.checkChannels(); err != nil && l.mock.blocked.Load() == 0 {
		return s, err
	}
	s.Blocked = l.mock.blocked.Load()
	var groups []struct {
		Status string
		N      int
	}
	if err := model.DB.Model(&model.Task{}).Select("status, COUNT(*) AS n").Group("status").Scan(&groups).Error; err != nil {
		return s, err
	}
	for _, g := range groups {
		s.Tasks += g.N
		switch g.Status {
		case model.TaskStatusSuccess:
			s.Completed = g.N
		case model.TaskStatusFailure:
			s.Failed = g.N
		default:
			s.Pending += g.N
		}
	}
	if final {
		if err := l.reconcile(&s); err != nil {
			return s, err
		}
	}
	return s, nil
}

// reconcile 按用户、模型和用量聚合重算模拟费用，再对照共享库的令牌、钱包、任务和退款。
func (l *nodeLedger) reconcile(s *NodeStats) error {
	a := &s.Audit
	a.Successful = int(l.success.Load())
	a.Incorrect = int(l.incorrect.Load())
	a.RetryChecks = int(l.retries.Load())
	a.RefundChecks = int(l.refunds.Load())
	if a.Incorrect != 0 {
		a.Issues = append(a.Issues, fmt.Sprintf("%s 有 %d 笔请求与预扣、重试或消费回执不符", l.config.Name, a.Incorrect))
	}
	if s.Pending != 0 || s.Blocked != 0 {
		a.Issues = append(a.Issues, "存在未完成任务或隔离检查异常")
	}
	if middleware.GetStats().ActiveConnections != 0 {
		a.Issues = append(a.Issues, "存在尚未结算的在途 Relay 请求")
	}
	// 步骤1：以每笔的模拟模型单价和固定用量复算。退款在日志中为正数，计算净额时反向冲销。
	var rows []struct {
		UserID, TokenID, Type, Quota, TestQuota, PromptTokens, CompletionTokens int
		ModelName                                                               string
		TaskSettle                                                              bool
		N                                                                       int
	}
	fields := "user_id, token_id, type, model_name, quota, test_quota, prompt_tokens, completion_tokens, task_settle"
	if err := model.LOG_DB.Model(&model.Log{}).Select(fields+", COUNT(*) AS n").Where("type IN ?", []int{model.LogTypeConsume, model.LogTypeRefund}).Group(fields).Scan(&rows).Error; err != nil {
		return err
	}
	net := make(map[int]int64)
	tokens := make(map[int]int64)
	video := 0
	unknown := 0
	for _, row := range rows {
		needed := 0
		valid := !row.TaskSettle && row.Quota == row.TestQuota
		switch row.ModelName {
		case "gpt-4o-mini":
			in, out := l.config.Mock.InputTokens, l.config.Mock.OutputTokens
			valid = valid && row.PromptTokens == in && row.CompletionTokens == out
			// 默认倍率 0.075，输出倍率 4；模拟输入上限已在配置校验。
			needed = max(1, common.QuotaRound(float64((in+4*out)*3)/40))
		case "dall-e-3":
			needed = 100
		case "tts-1":
			needed = 120 // 16 字符 × 7.5，PCM 输出倍率为零
		case "sora-2":
			needed = l.config.Mock.VideoSeconds * 100 // 本次隔离渠道固定每秒 100 模拟额度
			if row.Type == model.LogTypeConsume {
				video += row.N
			}
		default:
			valid = false
		}
		n := int64(row.N)
		if row.Type == model.LogTypeRefund {
			n = -n
			valid = valid && row.ModelName == "sora-2"
			a.TaskRefunds += row.N
		} else {
			a.Consumed += row.N
		}
		if !valid || needed != row.Quota {
			unknown += row.N
		}
		net[row.UserID] += n * int64(row.Quota)
		tokens[row.TokenID] += n * int64(row.Quota)
		a.Logged += n * int64(row.Quota)
		a.Expected += n * int64(needed)
	}
	if unknown > 0 {
		a.Issues = append(a.Issues, fmt.Sprintf("%d 行消费或退款与模拟用量、分池或价格不符", unknown))
	}
	var unique int64
	if err := model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Distinct("request_id").Count(&unique).Error; err != nil {
		return err
	}
	if int(unique) != a.Consumed || a.Consumed == 0 {
		a.Issues = append(a.Issues, "消费请求号重复或没有成功样本")
	}
	// 步骤2：逐户核对余额、测试子池、已用额度、令牌和消费净额，避免正负误差抵消。
	var users []model.User
	var keys []model.Token
	if err := model.DB.Find(&users).Error; err != nil {
		return err
	}
	if err := model.DB.Find(&keys).Error; err != nil {
		return err
	}
	a.Users = len(users)
	if a.Users != len(l.config.Tokens) || len(keys) != a.Users {
		a.Issues = append(a.Issues, "测试身份数不符")
	}
	for _, u := range users {
		debit := int64(initialQuota - u.Quota)
		a.Charged += debit
		if u.Quota != u.TestQuota || debit != net[u.Id] || debit != int64(u.UsedQuota) {
			a.Issues = append(a.Issues, fmt.Sprintf("用户 %d 钱包与日志不符", u.Id))
		}
	}
	for _, k := range keys {
		debit := int64(initialQuota - k.RemainQuota)
		a.Tokens += debit
		if debit != tokens[k.Id] || debit != net[k.UserId] || debit != int64(k.UsedQuota) {
			a.Issues = append(a.Issues, fmt.Sprintf("令牌 %d 额度与日志不符", k.Id))
		}
	}
	// 步骤3：核验异步终态，失败必须已全退，成功任务保留且只保留一笔模拟费用。
	if err := a.matchTasks(s.Tasks, l.config.Mock.VideoSeconds*100); err != nil {
		return err
	}
	if video != s.Tasks || a.TaskRefunds != s.Failed {
		a.Issues = append(a.Issues, "异步任务数量、任务唯一性、结算或退款不符")
	}
	if a.Charged != a.Logged || a.Tokens != a.Logged || a.Expected != a.Logged {
		a.Issues = append(a.Issues, "模拟计费净额不一致")
	}
	a.Passed = len(a.Issues) == 0
	return nil
}

// matchTasks 用公开任务号关联预扣和退款，用上游任务号识别重复提交。聚合在测试库内完成，
// 避免长稳测试结束时一次读入全部媒体任务或对每个任务扫描一遍日志。
func (a *Audit) matchTasks(total, videoQuota int) error {
	if total == 0 {
		return nil
	}
	publicID, upstreamID := "json_extract(other, '$.task_id')", "json_extract(t.private_data, '$.upstream_task_id')"
	switch {
	case common.UsingMainDatabase(common.DatabaseTypeMySQL):
		publicID = "JSON_UNQUOTE(" + publicID + ")"
		upstreamID = "JSON_UNQUOTE(" + upstreamID + ")"
	case common.UsingMainDatabase(common.DatabaseTypePostgreSQL):
		publicID = "CAST(other AS json) ->> 'task_id'"
		upstreamID = "CAST(t.private_data AS json) ->> 'upstream_task_id'"
	}
	rows := model.LOG_DB.Model(&model.Log{}).
		Select("user_id, "+publicID+" AS public_id, COUNT(*) AS entries, SUM(CASE WHEN type = ? THEN 1 ELSE 0 END) AS charges", model.LogTypeConsume).
		Where("model_name = ? AND type IN ?", "sora-2", []int{model.LogTypeConsume, model.LogTypeRefund}).
		Group("user_id, " + publicID)
	var counts struct{ Public, Upstream, Matched int }
	err := model.DB.Table("tasks AS t").
		Joins("LEFT JOIN (?) AS ledger ON ledger.user_id = t.user_id AND ledger.public_id = t.task_id", rows).
		Select("COUNT(DISTINCT t.task_id) AS public, COUNT(DISTINCT "+upstreamID+") AS upstream, "+
			"COUNT(CASE WHEN ledger.charges = 1 AND ((t.status = ? AND t.quota = ? AND ledger.entries = 1) OR "+
			"(t.status = ? AND t.quota = 0 AND ledger.entries = 2)) THEN 1 END) AS matched", model.TaskStatusSuccess, videoQuota, model.TaskStatusFailure).
		Scan(&counts).Error
	if err != nil {
		return err
	}
	a.UniqueUpstreamTasks, a.MatchedTasks = counts.Upstream, counts.Matched
	if counts.Public != total || counts.Upstream != total || counts.Matched != total {
		a.Issues = append(a.Issues, fmt.Sprintf("异步任务 %d 个，唯一公开任务 %d 个，唯一上游任务 %d 个，逐笔匹配 %d 个", total, counts.Public, counts.Upstream, counts.Matched))
	}
	return nil
}
