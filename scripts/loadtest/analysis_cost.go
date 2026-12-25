package main

import (
	"errors"
	"math"
	"strings"
)

// CostConfig 的四项基础设施参数用于接单决策。旧收益分析仅在显式填写时单独输出。
type CostConfig struct {
	CurrentServers int         `yaml:"current_servers"`
	Server         float64     `yaml:"server"`
	Database       float64     `yaml:"database"`
	Redis          float64     `yaml:"redis"`
	ALB            float64     `yaml:"alb"`
	Network        float64     `yaml:"network"`
	Storage        float64     `yaml:"storage"`
	Other          float64     `yaml:"other"`
	TrafficPerGB   float64     `yaml:"traffic_per_gb"`
	MBPerRequest   float64     `yaml:"mb_per_request"`
	PaymentRate    float64     `yaml:"payment_rate"`
	DailyRequests  int         `yaml:"daily_requests"`
	InputTokens    int         `yaml:"input_tokens"`
	OutputTokens   int         `yaml:"output_tokens"`
	VideoSeconds   float64     `yaml:"video_seconds"`
	AudioSeconds   float64     `yaml:"audio_seconds"`
	TextModels     []textPrice `yaml:"text_models"`
	Image          unitPrice   `yaml:"image"`
	Video          unitPrice   `yaml:"video"`
	Audio          unitPrice   `yaml:"audio"`
	SharedQPS      sharedCaps  `yaml:"shared_qps"`
}

// textPrice 按流量权重描述文本模型每百万 Token 的输入和输出价格。
type textPrice struct {
	Name   string    `yaml:"name"`
	Weight int       `yaml:"weight"`
	Input  unitPrice `yaml:"input"`
	Output unitPrice `yaml:"output"`
}

// unitPrice 同时记录一个计价单位的采购成本和销售价格。
type unitPrice struct {
	Cost float64 `yaml:"cost"`
	Sale float64 `yaml:"sale"`
}

// sharedCaps 是各公共资源折算为当前混合业务的总请求吞吐上限，零表示未知。
type sharedCaps struct {
	MySQL   float64 `yaml:"mysql"`
	Redis   float64 `yaml:"redis"`
	ALB     float64 `yaml:"alb"`
	Network float64 `yaml:"network"`
	Async   float64 `yaml:"async"`
}

// defaultCosts 采用当前阿里云每月实际费用，基础设施基线由同一公式计算。
func defaultCosts() CostConfig {
	return CostConfig{Server: 85, Database: 860, Redis: 180, CurrentServers: 2}
}

// monthly 只计未升级的共享资源及指定台数的应用服务器，避免重复叠加旧版示例费用。
func (c CostConfig) monthly(n int) float64 {
	return c.Database + c.Redis + float64(n)*c.Server
}

// validate 拦截计价口径不合理或可能让报告溢出的配置。
func (c CostConfig) validate() error {
	if c.CurrentServers < 1 || c.CurrentServers > 20 {
		return errors.New("costs.current_servers 必须在 1 至 20 之间")
	}
	if c.DailyRequests < 0 || c.DailyRequests > 1e9 || c.PaymentRate >= 1 || c.InputTokens < 0 || c.OutputTokens < 0 ||
		c.InputTokens > 1e9 || c.OutputTokens > 1e9 || c.DailyRequests > 0 && (c.VideoSeconds <= 0 || c.AudioSeconds <= 0) {
		return errors.New("请检查 costs 的日单量、手续费、Token 或时长")
	}
	caps := c.SharedQPS
	values := []float64{c.Server, c.Database, c.Redis, c.ALB, c.Network, c.Storage, c.Other, c.TrafficPerGB, c.MBPerRequest,
		c.PaymentRate, c.VideoSeconds, c.AudioSeconds, c.Image.Cost, c.Image.Sale, c.Video.Cost, c.Video.Sale, c.Audio.Cost, c.Audio.Sale,
		caps.MySQL, caps.Redis, caps.ALB, caps.Network, caps.Async}
	weight := 0
	for _, p := range c.TextModels {
		if strings.TrimSpace(p.Name) == "" || p.Weight < 1 || p.Weight > 100 {
			return errors.New("请设置文本模型名称和正整数权重")
		}
		weight += p.Weight
		values = append(values, p.Input.Cost, p.Input.Sale, p.Output.Cost, p.Output.Sale)
	}
	if c.DailyRequests > 0 && weight != 100 {
		return errors.New("costs.text_models 权重合计应为 100")
	}
	for _, x := range values {
		if x < 0 || x > 1e12 || math.IsNaN(x) {
			return errors.New("costs 费用和共享上限需为有限非负数且不超过 1e12")
		}
	}
	return nil
}

// budget 表示一个节点数、日请求量组合下的月预算。缺失的平衡点表示边际贡献不为正。
type budget struct {
	Servers, Daily                                                                  int
	Infrastructure, Per10K, DailyRevenue, Revenue, Upstream, Fees, Expenses, Profit float64
	Margin, BreakEvenDaily, ExtraDaily                                              *float64
}

// budgets 先按单请求求出混合收入和边际成本，再按月计算不同规模和节点数的收益。
func (s Summary) budgets() []budget {
	// 步骤1、文本和流式请求按相同模型组合，图片按单张，音视频按时长。
	c := s.Costs
	if c.DailyRequests == 0 {
		return nil
	}
	text := float64(s.Mix["text"]+s.Mix["sse"]) / 100
	image := float64(s.Mix["image"]) / 100
	video := float64(s.Mix["video"]) * c.VideoSeconds / 100
	audio := float64(s.Mix["audio"]) * c.AudioSeconds / 100
	sale := image*c.Image.Sale + video*c.Video.Sale + audio*c.Audio.Sale
	upstream := image*c.Image.Cost + video*c.Video.Cost + audio*c.Audio.Cost
	for _, p := range c.TextModels {
		factor := text * float64(p.Weight) / 100 / 1e6
		sale += factor * (float64(c.InputTokens)*p.Input.Sale + float64(c.OutputTokens)*p.Output.Sale)
		upstream += factor * (float64(c.InputTokens)*p.Input.Cost + float64(c.OutputTokens)*p.Output.Cost)
	}
	// 步骤2、边际贡献扣除支付手续费、模型费用和随请求量增加的出网开销。
	traffic := c.TrafficPerGB * c.MBPerRequest / 1000
	contribution := sale*(1-c.PaymentRate) - upstream - traffic
	var rows []budget
	for n := 1; n <= 10; n++ {
		fixed := float64(n)*c.Server + c.Database + c.Redis + c.ALB + c.Network + c.Storage
		for _, daily := range []int{max(1, c.DailyRequests/2), c.DailyRequests, c.DailyRequests * 2} {
			volume := float64(daily) * 30
			infra := fixed + volume*traffic
			revenue := volume * sale
			fees := revenue * c.PaymentRate
			expenses := infra + volume*upstream + fees + c.Other
			b := budget{Servers: n, Daily: daily, Infrastructure: infra, Per10K: infra * 1e4 / volume,
				DailyRevenue: revenue / 30, Revenue: revenue, Upstream: volume * upstream, Fees: fees, Expenses: expenses, Profit: revenue - expenses}
			if revenue > 0 {
				margin := b.Profit / revenue * 100
				b.Margin = &margin
			}
			if contribution > 0 {
				breakEven := math.Ceil((fixed + c.Other) / (30 * contribution))
				extra := math.Ceil(c.Server / (30 * contribution))
				if !math.IsInf(breakEven, 0) && !math.IsInf(extra, 0) {
					b.BreakEvenDaily = &breakEven
					b.ExtraDaily = &extra
				}
			}
			rows = append(rows, b)
		}
	}
	return rows
}
