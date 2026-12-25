package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// PricingConfig 将本地售价转换为报告所需的人民币报价，不把路径或原始模型配置写入报告。
type PricingConfig struct {
	Snapshot        string         `yaml:"snapshot" json:"-"`
	ProjectDefaults bool           `yaml:"project_defaults"`
	CNYPerUnit      float64        `yaml:"cny_per_unit"`
	QuotaPerUnit    float64        `yaml:"quota_per_unit"`
	Group           string         `yaml:"group" json:"-"`
	Verified        bool           `yaml:"verified"`
	Models          []pricingModel `yaml:"models" json:"-"`
	Quotes          []ModelQuote   `yaml:"-"`
}

// pricingModel 表示一个模型的一类成功请求。指针区分未填写的用量与真实零用量。
type pricingModel struct {
	Kind           string   `yaml:"kind"`
	Name           string   `yaml:"name"`
	Weight         float64  `yaml:"weight"`
	Input          *int     `yaml:"input_tokens"`
	Output         *int     `yaml:"output_tokens"`
	Quantity       *float64 `yaml:"quantity"`
	InputQuantity  *float64 `yaml:"input_quantity"`
	TotalTokens    *int     `yaml:"total_tokens"`
	Resolution     string   `yaml:"resolution"`
	HasVideo       *bool    `yaml:"has_video"`
	UserDiscount   *float64 `yaml:"user_discount"`
	Unit           string   `yaml:"unit"`
	UnitCNY        *float64 `yaml:"unit_cny"`
	InputCNY       *float64 `yaml:"input_cny_per_million"`
	OutputCNY      *float64 `yaml:"output_cny_per_million"`
	LatencyMS      *float64 `yaml:"latency_ms"`
	HTTPPerRequest *float64 `yaml:"http_per_request"`
}

// ModelQuote 仅保存脱敏计算结果。Missing 非空时 CNY 无效，禁止按免费请求参与均价。
type ModelQuote struct {
	Kind, Name, Source, Rule, Missing string
	Share, CNY, Seconds, HTTP         float64
}

// pricingSnapshot 对应 controller.GetPricing 返回的客户分组视图，不接收账号和渠道信息。
type pricingSnapshot struct {
	Success   bool                `json:"success"`
	Data      []modelRate         `json:"data"`
	Groups    map[string]*float64 `json:"group_ratio"`
	Discounts map[string]float64  `json:"public_model_discounts"`
}

// modelRate 只解析 model.Pricing 的结算字段，缺价与真实零价分开处理。
type modelRate struct {
	Name            string   `json:"model_name"`
	Groups          []string `json:"enable_groups"`
	QuotaType       *int     `json:"quota_type"`
	Ratio           *float64 `json:"model_ratio"`
	Price           *float64 `json:"model_price"`
	Completion      *float64 `json:"completion_ratio"`
	AudioCompletion *float64 `json:"audio_completion_ratio"`
	Mode            string   `json:"billing_mode"`
	Expression      string   `json:"billing_expr"`
	Seedream        string   `json:"seedream_config"`
	Seedance        string   `json:"seedance_config"`
	Wan             string   `json:"wan_config"`
	HappyWan        string   `json:"happywan_config"`
}

// readPricingSnapshot 只读有界的本地普通文件，错误消息不带文件名、JSON 片段或路径。
func readPricingSnapshot(path string) (pricingSnapshot, error) {
	const limit = 16 << 20
	var snap pricingSnapshot
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return snap, errors.New("pricing.snapshot 需要不超过 16 MiB 的本地普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return snap, errors.New("无法读取本地价格快照")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || common.Unmarshal(data, &snap) != nil || !snap.Success || snap.Data == nil {
		return snap, errors.New("价格快照需要成功的 /api/pricing 响应结构")
	}
	return snap, nil
}

var publicModelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._@:/+-]{0,159}$`)
var mediaResolution = regexp.MustCompile(`^[0-9]+[pk](-hdr)?$`)

// validate 检查模型份额、计量边界和手工报价单位，拒绝被静默忽略的混合计价参数。
func (m pricingModel) validate() error {
	if _, ok := defaultMix[m.Kind]; !ok || !publicModelName.MatchString(m.Name) || strings.HasPrefix(strings.ToLower(m.Name), "sk-") || strings.Contains(m.Name, "://") || !(m.Weight > 0 && m.Weight <= 100) {
		return errors.New("pricing.models 需要已知业务、公开模型名和 0 到 100 之间的正权重")
	}
	for _, n := range []*int{m.Input, m.Output, m.TotalTokens} {
		if n != nil && (*n < 0 || *n > math.MaxInt32/2) {
			return errors.New("模型 Token 数超出请求上限")
		}
	}
	for _, v := range []*float64{m.UnitCNY, m.InputCNY, m.OutputCNY} {
		if v != nil && !(*v >= 0 && *v <= 1e9) {
			return errors.New("手工人民币单价超出范围")
		}
	}
	if m.LatencyMS != nil && !(*m.LatencyMS > 0 && *m.LatencyMS <= 1e9) ||
		m.HTTPPerRequest != nil && !(*m.HTTPPerRequest >= 1 && *m.HTTPPerRequest <= 1e9) ||
		m.UserDiscount != nil && !(*m.UserDiscount > 0 && *m.UserDiscount <= 1) {
		return errors.New("模型时延、HTTP 次数或用户折扣越界")
	}
	for _, n := range []*float64{m.Quantity, m.InputQuantity} {
		if n == nil {
			continue
		}
		if !(*n >= 0 && *n <= 1e9) || m.Kind == "image" && (*n > dto.MaxImageN || *n != math.Trunc(*n)) ||
			(m.Kind == "video" || m.Unit == "second") && *n > relaycommon.MaxTaskDurationSeconds {
			return errors.New("模型数量、图片张数或计费时长越界")
		}
	}
	if m.Quantity != nil && *m.Quantity == 0 {
		return errors.New("quantity 必须是正数")
	}
	if m.Resolution != "" && (len(m.Resolution) > 16 || !mediaResolution.MatchString(m.Resolution)) {
		return errors.New("视频分辨率须为 720p、1080p、4k、4k-hdr 等档位")
	}
	switch m.Unit {
	case "":
		if m.UnitCNY != nil || m.InputCNY != nil || m.OutputCNY != nil {
			return errors.New("手工报价必须指定 unit")
		}
		if (m.Quantity != nil || m.InputQuantity != nil) && m.Kind != "video" && m.Kind != "image" {
			return errors.New("自动报价的 quantity 只用于视频秒数和图片张数")
		}
		if (m.TotalTokens != nil || m.HasVideo != nil || m.Resolution != "") && m.Kind != "video" {
			return errors.New("total_tokens、has_video 和 resolution 只用于视频档位")
		}
		if m.Kind == "video" && m.Name == "sora-2" && m.Quantity != nil && *m.Quantity != math.Trunc(*m.Quantity) {
			return errors.New("sora-2 需要整数秒数")
		}
		return nil
	case "tokens":
		if m.UnitCNY != nil || m.Quantity != nil {
			return errors.New("tokens 仅接受输入、输出的每百万 Token 人民币单价和用量")
		}
	case "call", "quantity", "second":
		if m.InputCNY != nil || m.OutputCNY != nil || m.Unit == "call" && m.Quantity != nil && *m.Quantity != 1 {
			return errors.New("按次、按量、按秒报价请核对 unit_cny 和 quantity")
		}
	default:
		return errors.New("unit 仅支持 tokens、call、quantity、second")
	}
	if m.UserDiscount != nil || m.InputQuantity != nil || m.HasVideo != nil || m.TotalTokens != nil || m.Resolution != "" {
		return errors.New("手工报价须填写客户已含折扣和规格的人民币单价")
	}
	return nil
}

// prepare 按 mix 的业务份额拆分模型权重，只在本进程内读取快照，不写入网关配置。
func (p *PricingConfig) prepare(mix map[string]int, mock MockConfig) error {
	// 步骤1、选择唯一的自动价源，默认值始终只用于演示。
	if p.ProjectDefaults && p.Snapshot != "" {
		return errors.New("project_defaults 与 snapshot 不能同时配置")
	}
	if p.Group == "" {
		p.Group = "default"
	}
	if p.QuotaPerUnit == 0 {
		p.QuotaPerUnit = common.QuotaPerUnit
	}
	if !(p.QuotaPerUnit >= 1 && p.QuotaPerUnit <= common.MaxQuota && p.CNYPerUnit >= 0 && p.CNYPerUnit <= 1e6) {
		return errors.New("pricing 的额度和人民币换算系数越界")
	}
	var snap pricingSnapshot
	rates := make(map[string]modelRate)
	source := "未提供价格"
	if p.Snapshot != "" {
		var err error
		snap, err = readPricingSnapshot(p.Snapshot)
		if err != nil {
			return err
		}
		for _, rate := range snap.Data {
			if _, exists := rates[rate.Name]; exists || rate.Name == "" {
				return errors.New("价格快照的模型名为空或重复")
			}
			rates[rate.Name] = rate
		}
		source = "本地价格快照"
	} else if p.ProjectDefaults {
		p.Verified = false
		source = "项目默认价（演示）"
		ratio_setting.InitRatioSettings()
		snap.Groups = make(map[string]*float64)
		for name, ratio := range ratio_setting.GetGroupRatioCopy() {
			snap.Groups[name] = &ratio
		}
	}

	// 步骤2、校验同一业务内权重。只对未指定模型的业务补入场景原有模型。
	byKind := make(map[string][]pricingModel)
	for _, m := range p.Models {
		m.Resolution = strings.ToLower(strings.TrimSpace(m.Resolution))
		if err := m.validate(); err != nil {
			return err
		}
		byKind[m.Kind] = append(byKind[m.Kind], m)
	}
	p.Quotes = nil
	defaults := map[string]string{"text": "gpt-4o-mini", "sse": "gpt-4o-mini", "image": "dall-e-3", "audio": "tts-1", "video": "sora-2"}
	for _, kind := range []string{"text", "sse", "image", "audio", "video"} {
		models := byKind[kind]
		if len(models) == 0 {
			models = []pricingModel{{Kind: kind, Name: defaults[kind], Weight: 100}}
		}
		var weight float64
		for _, m := range models {
			weight += m.Weight
		}
		if math.Abs(weight-100) > 1e-9 {
			return fmt.Errorf("pricing.models 的 %s 权重之和必须为 100", kind)
		}
		if mix[kind] == 0 {
			continue
		}

		// 步骤3、逐个模型计算单笔价格和负载。未知价格不影响其他行展示，但阻止整体金额推算。
		for _, m := range models {
			if kind == "text" || kind == "sse" {
				if m.Input == nil {
					m.Input = &mock.InputTokens
				}
				if m.Output == nil {
					m.Output = &mock.OutputTokens
				}
			}
			if m.Unit == "" && m.Name == defaults[kind] {
				if kind == "audio" && m.Input == nil {
					m.Input = new(len("Load test sample"))
				}
				if kind == "video" && m.Quantity == nil {
					m.Quantity = new(float64(mock.VideoSeconds))
				}
			}
			q := ModelQuote{Kind: kind, Name: m.Name, Share: float64(mix[kind]) * m.Weight / 10000, Source: source}
			q.Seconds, q.HTTP = m.load(mock)
			rate, exists := rates[m.Name]
			if p.ProjectDefaults {
				rate = modelRate{Name: m.Name, Groups: []string{"all"}}
				if price, ok := ratio_setting.GetDefaultModelPriceMap()[m.Name]; ok {
					rate.Price, rate.QuotaType, exists = &price, new(1), true
				} else if ratio, ok := ratio_setting.GetDefaultModelRatioMap()[m.Name]; ok {
					rate.Ratio, rate.QuotaType, rate.Completion, exists = &ratio, new(0), new(ratio_setting.GetCompletionRatio(m.Name)), true
				}
			}
			group := snap.Groups[p.Group]
			discount, hasDiscount := snap.Discounts[m.Name]
			if !hasDiscount {
				discount = 1
			}
			if m.UserDiscount != nil && *m.UserDiscount < 1 {
				discount = *m.UserDiscount
			}
			switch {
			case m.Unit != "":
				q.Source = "手工客户价（人民币）"
				q.CNY, q.Rule, q.Missing = m.manualPrice()
			case !exists:
				q.Missing = "本地价源未提供该模型"
			case group == nil || !(*group >= 0 && *group <= 1e6) || !slices.Contains(rate.Groups, p.Group) && !slices.Contains(rate.Groups, "all"):
				q.Missing = "缺少有效分组倍率或模型未启用该分组"
			case !(discount > 0 && discount <= 1):
				q.Missing = "模型折扣无效"
			case p.CNYPerUnit == 0:
				q.Missing = "缺少 cny_per_unit 人民币换算系数"
			default:
				var quota int
				quota, q.Rule, q.Missing = rate.settle(m, p.QuotaPerUnit, *group, discount)
				if q.Missing == "" {
					q.CNY = float64(quota) / p.QuotaPerUnit * p.CNYPerUnit
					q.Rule += fmt.Sprintf("，分组 ×%g，折扣 ×%g，%d 额度 ÷ %g × %g 元", *group, discount, quota, p.QuotaPerUnit, p.CNYPerUnit)
				}
			}
			if !(q.CNY >= 0 && q.CNY <= 1e12) {
				q.CNY, q.Missing = 0, "单笔金额越界"
			}
			if q.Missing != "" {
				p.Verified = false
			}
			p.Quotes = append(p.Quotes, q)
		}
	}
	return nil
}

// load 估算从提交到业务完成的占用时间及入口请求次数。mixed 逐档计算轮询次数再取平均。
func (m pricingModel) load(mock MockConfig) (float64, float64) {
	factors := map[string][]float64{"fast": {1}, "normal": {4}, "slow": {12}, "mixed": {1, 4, 12}}[mock.Mode]
	var seconds, http float64
	for _, factor := range factors {
		delay := factor * float64(mock.DelayMS) / 1000
		elapsed, requests := delay, 1.0
		switch m.Kind {
		case "sse":
			elapsed = factor * (float64(mock.FirstTokenMS)/1000 + float64(max(0, *m.Output-1))/float64(mock.TokensPerSec))
		case "video":
			// 节点扫描和客户端查询各为 100ms，按平均半个扫描周期加上游查询时延估计可见时间。
			ready := factor*float64(mock.TaskMS)/1000 + 0.05 + delay
			polls := max(1.0, math.Ceil(ready/0.1))
			requests, elapsed = 2+polls, 2*delay+polls*0.1
		}
		seconds += elapsed / float64(len(factors))
		http += requests / float64(len(factors))
	}
	if m.LatencyMS != nil {
		seconds = *m.LatencyMS / 1000
	}
	if m.HTTPPerRequest != nil {
		http = *m.HTTPPerRequest
	}
	return seconds, http
}
