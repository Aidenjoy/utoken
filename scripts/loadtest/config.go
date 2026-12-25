package main

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config 只描述压测资源及上限，不接受任意数据库地址或模型 BaseURL。
type Config struct {
	Dedicated bool           `yaml:"dedicated_hosts"`
	Pricing   PricingConfig  `yaml:"pricing"`
	Planning  PlanningConfig `yaml:"planning"`
	Steps     []int          `yaml:"steps"`
	Duration  time.Duration  `yaml:"duration"`
	Stability time.Duration  `yaml:"stability"`
	Timeout   time.Duration  `yaml:"timeout"`
	Rate      int            `yaml:"rate"`
	Users     int            `yaml:"users"`
	Mix       map[string]int `yaml:"mix"`
	MixSource string         `yaml:"mix_source"`
	Safety    float64        `yaml:"safety"`
	Redis     string         `yaml:"redis"`
	MySQL     bool           `yaml:"mysql"`
	NodePort  int            `yaml:"node_port"`
	Target    string         `yaml:"target"`
	Primary   string         `yaml:"ssh_primary"`
	Peer      string         `yaml:"ssh_peer"`
	Project   string         `yaml:"peer_project"`
	Limits    Limits         `yaml:"limits"`
	Mock      MockConfig     `yaml:"mock"`
	Costs     CostConfig     `yaml:"costs"`
}

// Limits 控制每次采样的安全停止阈值，百分数范围 0~100。
type Limits struct {
	CPU        float64 `yaml:"cpu"`
	Memory     float64 `yaml:"memory"`
	DiskFreeMB int     `yaml:"disk_free_mb"`
	Pool       float64 `yaml:"pool"`
	RedisMS    float64 `yaml:"redis_ms"`
	Errors     float64 `yaml:"errors"`
	P95MS      float64 `yaml:"p95_ms"`
	Pending    int     `yaml:"pending"`
	ToolCPU    float64 `yaml:"tool_cpu"`
	ToolRSS    float64 `yaml:"tool_rss_mb"`
	Network    float64 `yaml:"network_mb_s"`
	BusinessMS float64 `yaml:"business_ms"`
	Max        int     `yaml:"max_concurrency"`
}

// Options 为本次运行选择拓扑和时长，不能用参数覆盖白名单。
type Options struct {
	Plan                                                                bool
	Quick, Full, Single, Cluster, Stability, ReportOnly, Peer, Capacity bool
	Config, Target, Report                                              string
}

// parseOptions 校验互斥开关，避免脚本误入高负载模式。
func parseOptions() (Options, error) {
	var o Options
	f := flag.NewFlagSet("bash scripts/loadtest/run.sh", flag.ExitOnError)
	f.BoolVar(&o.Plan, "plan", false, "仅从本地价格和配置离线测算，不启动任何压测进程")
	f.BoolVar(&o.Quick, "quick", false, "快速验证全部业务，低并发短阶梯")
	f.BoolVar(&o.Full, "full", false, "仅对通过隔离校验的专用实例运行配置阶梯")
	f.BoolVar(&o.Capacity, "capacity", false, "专用单机或 --cluster 双机容量探测，自动升压并复测")
	f.BoolVar(&o.Single, "single", false, "仅运行单节点")
	f.BoolVar(&o.Cluster, "cluster", false, "单节点、双节点对照与摘除节点验证")
	f.BoolVar(&o.Stability, "stability", false, "按配置持续测试 30m / 1h / 2h / 4h")
	f.StringVar(&o.Target, "target", "", "已在配置中登记的专用 HTTPS 入口")
	f.StringVar(&o.Config, "config", "scripts/loadtest/config.yaml", "可选本地配置")
	f.BoolVar(&o.ReportOnly, "report-only", false, "从最近或 --report 指定的记录重新生成报告")
	f.StringVar(&o.Report, "report", "", "报告目录名")
	f.BoolVar(&o.Peer, "peer", false, "内部 SSH 隔离节点入口")
	f.Parse(os.Args[1:])
	if o.Plan && (o.Quick || o.Full || o.ReportOnly || o.Cluster || o.Single || o.Peer || o.Capacity || o.Stability || o.Target != "") {
		return o, errors.New("--plan 只允许 --config")
	}
	if o.Capacity {
		if o.Quick || o.Full || o.ReportOnly || o.Peer || !o.Cluster && o.Target != "" {
			return o, errors.New("--capacity 只可组合 --single 或 --cluster、--config 和 --stability，双机可指定已登记的 --target")
		}
		if !o.Cluster {
			o.Single = true
		}
	}
	if f.NArg() != 0 || o.Single && o.Cluster || o.Quick && (o.Full || o.Stability) || o.Full && o.Stability || o.Report != "" && !o.ReportOnly {
		return o, errors.New("参数冲突，请查看 --help")
	}
	return o, nil
}

// readConfig 缺省使用保守配置，指定的文件、字段或目标不合法时拒绝发压。
func readConfig(o Options) (Config, error) {
	c := Config{
		Steps:    []int{10, 50, 100, 200, 500, 1000, 2000, 3000, 5000, 10000},
		Duration: 5 * time.Second, Stability: 30 * time.Minute, Timeout: 15 * time.Second, Users: 8,
		Safety: 0.7, Redis: "auto", Mock: defaultMock(), Costs: defaultCosts(), Planning: defaultPlanning(),
		Limits: Limits{CPU: 85, Memory: 94, DiskFreeMB: 1024, Pool: 95, RedisMS: 100, Errors: 5, P95MS: 5000, Pending: 100, ToolCPU: 180, ToolRSS: 768, Network: 100, BusinessMS: 1000, Max: 50},
	}
	if o.Capacity {
		// 摘流单机按实测余量逐步提高压力，配置中的上限仍有优先权。
		c.Duration = 15 * time.Second
		c.Limits.Max = 10000
		c.Limits.CPU = 95
		c.Limits.Errors = 1
		c.Users = 64
	}
	file, err := os.Open(o.Config)
	if err == nil {
		defer file.Close()
		d := yaml.NewDecoder(file)
		d.KnownFields(true)
		if err := d.Decode(&c); err != nil {
			return c, fmt.Errorf("配置无法解析，请检查字段与类型 %w", err)
		}
	} else if !os.IsNotExist(err) || o.Config != "scripts/loadtest/config.yaml" {
		return c, err
	}
	if err := c.Mock.validate(); err != nil {
		return c, err
	}
	if err := c.Costs.validate(); err != nil {
		return c, err
	}
	if o.Capacity && o.Cluster {
		if !c.Dedicated || c.Peer == "" || !c.MySQL || c.Redis != "required" || c.Rate != 0 || c.Mock.ErrorPct != 0 {
			return c, errors.New("双机容量要求 dedicated_hosts: true、ssh_peer、mysql: true、redis: required、固定并发和无随机故障")
		}
	} else if o.Capacity && (c.Rate != 0 || c.Primary != "" || c.Peer != "" || c.Target != "" || c.NodePort != 0 || c.Mock.ErrorPct != 0) {
		return c, errors.New("单机容量测试仅允许随机回环端口、固定并发和无故障模拟，请移除 SSH、target、node_port、rate 或故障配置")
	}
	c.MixSource = strings.TrimSpace(c.MixSource)
	if c.Planning.MixVerified && (c.Mix == nil || c.MixSource == "" || c.MixSource == "配置假设，未使用生产明细") {
		return c, errors.New("确认业务比例需显式填写 mix 和 mix_source")
	}
	if c.Mix == nil {
		c.Mix = defaultMix
	}
	total := 0
	for k, v := range c.Mix {
		if _, ok := defaultMix[k]; !ok || v < 0 || v > 100 {
			return c, errors.New("未知业务或比例不合法")
		}
		total += v
	}
	if total != 100 {
		return c, errors.New("mix 之和必须为 100")
	}
	if c.Planning.Reference != nil && !o.Plan {
		return c, errors.New("外部容量参考只用于 --plan，不与本轮压测合并")
	}
	if err := c.Planning.validate(); err != nil {
		return c, err
	}
	if err := c.Pricing.prepare(c.Mix, c.Mock); err != nil {
		return c, err
	}
	if c.MixSource == "" {
		c.MixSource = "配置假设，未使用生产明细"
	}
	l := c.Limits
	for _, v := range []float64{l.CPU, l.Memory, l.Pool, l.Errors, l.ToolCPU, l.ToolRSS, l.Network, l.RedisMS, l.P95MS, l.BusinessMS, c.Safety} {
		if !(v > 0) || math.IsInf(v, 0) {
			return c, errors.New("阈值须为有限正数")
		}
	}
	if l.CPU > 100 || l.Memory > 100 || l.Pool > 100 || l.Errors > 100 || c.Safety > 1 || l.Max < 1 || l.Max > 10000 || l.Pending < 1 || l.DiskFreeMB < 128 ||
		c.Duration < time.Second || c.Duration > 10*time.Minute || c.Timeout < time.Second || c.Timeout > 10*time.Minute ||
		c.Users < 2 || c.Users > 500 || c.Rate < 0 || c.Rate > 10000 || !slices.Contains([]time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour}, c.Stability) ||
		!slices.Contains([]string{"auto", "required", "off"}, c.Redis) {
		return c, errors.New("阈值、时长或资源配置越界")
	}
	if len(c.Steps) == 0 || len(c.Steps) > 32 || c.Steps[0] > 10 {
		return c, errors.New("阶梯须从 1~10 开始，至多 32 级")
	}
	last := 0
	for _, n := range c.Steps {
		if n <= last || n > 10000 || n > max(10, last*5) {
			return c, errors.New("阶梯须递增，每级至多增加至 5 倍，上限 10000")
		}
		last = n
	}
	if !o.Plan && o.Target != c.Target {
		return c, errors.New("专用入口必须通过 --target 与配置双重确认，未发出任何请求")
	}
	if c.Target != "" {
		u, e := url.Parse(c.Target)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || c.Target != "https://"+u.Host || c.NodePort == 0 {
			return c, errors.New("target 仅允许专用 HTTPS origin，且须指定 node_port")
		}
	}
	if c.NodePort != 0 && (c.NodePort < 1024 || c.NodePort > 65535) {
		return c, errors.New("node_port 越界")
	}
	if c.Primary != "" && c.Primary == c.Peer {
		return c, errors.New("两台 SSH 主机必须不同")
	}
	if o.Cluster && c.Target != "" && c.Peer == "" {
		return c, errors.New("双机 HTTPS 入口必须登记第二台隔离主机")
	}
	for _, host := range []string{c.Primary, c.Peer} {
		if host != "" && (!c.MySQL || c.NodePort == 0 || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]*$`).MatchString(host) || !regexp.MustCompile(`^/[a-zA-Z0-9_./-]+$`).MatchString(c.Project)) {
			return c, errors.New("SSH 双机需要既有主机别名、项目绝对路径、node_port 和本次新建的独立 MySQL")
		}
	}
	return c, nil
}
