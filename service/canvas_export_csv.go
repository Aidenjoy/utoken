package service

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var canvasCSVHeaders = map[string][]string{
	"accounts": {
		"用户ID", "用户名", "积分扣减顺序", "免费积分", "会员订购积分", "通用充值积分", "人工发放积分", "积分总额",
		"测试额度-免费积分", "测试额度-会员订购", "测试额度-通用充值", "测试额度-人工发放", "测试额度合计",
		"用户充值-免费积分", "用户充值-会员订购", "用户充值-通用充值", "用户充值-人工发放", "用户充值合计",
		"系统赠送-免费积分", "系统赠送-会员订购", "系统赠送-通用充值", "系统赠送-人工发放", "系统赠送合计",
	},
	"batches": {
		"用户名", "批次ID", "积分来源", "积分类别", "到账来源", "状态", "到账积分", "剩余积分",
		"批次金额（元）", "剩余金额（元）", "积分单价（元）", "生效时间", "到期时间",
	},
	"flows": {
		"流水ID", "时间", "用户名", "操作", "批次ID", "积分来源", "积分类别", "来源", "模型", "积分变动",
		"剩余积分", "类别余额", "积分单价（元）", "批次应付（元）", "批次实付（元）", "到期时间", "上游请求ID", "任务ID",
	},
	"usage": {
		"日志ID", "时间", "用户名", "模型", "规格", "倍率", "类型", "状态", "积分来源", "预扣金额（元）", "尾差（元）",
		"实付金额（元）", "实付积分", "未扣尾差（元）", "渠道实收（元）", "利润（元）", "上游请求ID", "任务ID", "实际用量", "锁定基准价", "批次明细",
	},
}

var canvasCSVLabels = map[string]string{
	"test": "测试额度", "user": "用户充值", "gift": "系统赠送", "mixed": "混合来源",
	"register": "注册礼", "login": "每日登录礼", "member": "会员发放", "recharge": "积分超市", "admin": "人工发放",
	"upgrade_grant": "升档补发", "refund": "积分退回", "debit": "生成消耗", "adjustment": "积分调账", "upgrade": "升档清零", "expire": "到期清零",
	"available": "可用", "used": "已用完", "expired": "已过期", "cleared": "已清零",
	"consume": "消费", "success": "成功", "failed": "失败", "returned": "已退回",
}

// debit 作为操作表示人工扣减，作为来源表示生成消耗。
var canvasCSVFlowActions = map[string]string{"earned": "到账", "spent": "消耗", "expired": "已过期", "grant": "发放", "debit": "扣减"}
var canvasCSVCategory = map[string]string{"free": "免费积分", "member": "会员订购积分", "recharge": "通用充值积分", "admin": "人工发放积分"}
var canvasCSVNumber = regexp.MustCompile(`^-[0-9]+([.][0-9]+)?$`)
var canvasCSVLongID = regexp.MustCompile(`^[0-9]{16,}$`)
var canvasCSVZone = time.FixedZone("UTC+8", 8*3600)

// csvTime 与运营列表一致，所有时间按北京时间展示，未提供的时间留空。
func csvTime(seconds int64) string {
	if seconds == 0 {
		return ""
	}
	return time.Unix(seconds, 0).In(canvasCSVZone).Format(time.DateTime)
}

// csvValue 保留历史空值与真实零值的差异。
func csvValue[T int64 | string](v *T) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(*v)
}

// csvID 超过电子表格 15 位有效数字的编号以文本导入，避免雪花 ID 尾数丢失。
func csvID(id string) string {
	if canvasCSVLongID.MatchString(id) {
		return "'" + id
	}
	return id
}

// writeCanvasCSV 逐页读取原后台列表，按主键推进以免新增记录打乱分页；任何失败均丢弃整个文件。
func writeCanvasCSV(ctx context.Context, out io.Writer, task *model.CanvasExportTask) (int64, error) {
	// 步骤1：Excel 按 UTF-8 读取中文。自由文本禁止公式前缀，负积分和负利润仍保留数值。
	if _, err := io.WriteString(out, "\ufeff"); err != nil {
		return 0, err
	}
	w := csv.NewWriter(out)
	w.UseCRLF = true
	if err := w.Write(canvasCSVHeaders[task.Kind]); err != nil {
		return 0, err
	}
	var count, before int64
	write := func(id int64, row []string) error {
		if id <= 0 || (before > 0 && id >= before) || len(row) != len(canvasCSVHeaders[task.Kind]) {
			return model.ErrDatabase
		}
		for i, value := range row {
			s := strings.TrimLeftFunc(value, func(r rune) bool {
				return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
			})
			if s != "" && strings.ContainsAny(s[:1], "=+-@") && !canvasCSVNumber.MatchString(s) {
				row[i] = "'" + value
			}
		}
		before = id
		count++
		return w.Write(row)
	}
	// 步骤2：复用列表的分类、余额、渠道实收和利润，禁止按当前单价重新计算历史账目。
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		start := count
		q := task.PageBefore(before)
		switch task.Kind {
		case "accounts":
			page, err := model.CanvasAccounts(ctx, q)
			if err != nil {
				return 0, err
			}
			for _, a := range page.Items {
				var order []string
				for _, key := range a.Order {
					order = append(order, canvasCSVCategory[key])
				}
				row := []string{csvID(strconv.Itoa(a.ID)), a.Username, strings.Join(order, " → ")}
				for _, b := range []*model.CanvasBalance{&a.Balance, a.TestBalance, a.UserBalance, a.GiftBalance} {
					row = append(row, csvValue(&b.Free), csvValue(&b.Member), csvValue(&b.Recharge), csvValue(&b.Admin), csvValue(&b.Total))
				}
				if err := write(int64(a.ID), row); err != nil {
					return 0, err
				}
			}
		case "batches", "flows":
			flows := task.Kind == "flows"
			page, err := model.CanvasAccountEntries(ctx, task.AccountID, flows, q)
			if err != nil {
				return 0, err
			}
			for _, r := range page.Items {
				expiry := csvTime(r.ExpiresAt)
				if r.ExpiresAt == 0 && r.Category == "admin" {
					expiry = "永久"
				}
				batch, origin, category, source := csvID(csvValue(&r.BatchID)), canvasCSVLabels[r.PointSource], canvasCSVCategory[r.Category], canvasCSVLabels[r.Source]
				var row []string
				if flows {
					row = []string{csvID(csvValue(&r.ID)), csvTime(r.Time), r.Username, canvasCSVFlowActions[r.Action], batch, origin, category, source,
						r.Model, csvValue(&r.Points), csvValue(r.Remaining), csvValue(r.CategoryBalance), r.UnitPrice, r.Due, r.Paid, expiry, csvID(r.RequestID), csvID(r.TaskID)}
				} else {
					row = []string{r.Username, batch, origin, category, source, canvasCSVLabels[r.Status], csvValue(&r.Points), csvValue(r.Remaining),
						r.Amount, r.RemainingAmount, r.UnitPrice, csvTime(r.Time), expiry}
				}
				if err := write(r.ID, row); err != nil {
					return 0, err
				}
			}
		case "usage":
			page, err := model.ListCanvasUsageReport(ctx, q)
			if err != nil {
				return 0, err
			}
			for _, r := range page.Items {
				id, err := strconv.ParseInt(r.ID, 10, 64)
				if err != nil {
					return 0, err
				}
				kind := canvasCSVLabels[r.Type]
				if r.Type == "refund" {
					kind = "退款"
				}
				row := []string{csvID(r.ID), csvTime(r.Time), r.Username, r.Model, r.Spec, r.Multiplier, kind, canvasCSVLabels[r.Status],
					canvasCSVLabels[r.PointSource], r.Prepaid, r.Delta, r.Paid, csvValue(&r.Points), r.Unpaid, csvValue(r.ChannelPaid), csvValue(r.Profit), csvID(r.RequestID), csvID(r.TaskID)}
				for _, detail := range []any{r.Usage, r.Prices, r.Details} {
					raw, err := common.Marshal(detail)
					if err != nil {
						return 0, err
					}
					row = append(row, string(raw))
				}
				if err := write(id, row); err != nil {
					return 0, err
				}
			}
		default:
			return 0, model.ErrPointInput
		}
		if count-start < int64(q.PageSize) {
			break
		}
	}
	w.Flush()
	return count, w.Error()
}
