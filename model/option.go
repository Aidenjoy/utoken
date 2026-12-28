package model

import (
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

// 防止定时同步读取的旧快照覆盖刚提交的站点名称。读取站点信息不等待数据库。
var optionSyncMu sync.Mutex

// Option 保存创作平台的站点级配置。
// 支付、邮件及上游渠道凭据单独读取，不参与通用站点配置的加载。
type Option struct {
	Key   string `json:"key" gorm:"primaryKey"`
	Value string `json:"value"`
}

func InitOptionMap() {
	common.OptionMapRWMutex.Lock()
	common.OptionMap = map[string]string{
		siteNameOption:            common.SystemName,
		"Logo":                    common.Logo,
		"Footer":                  common.Footer,
		"PasswordLoginEnabled":    strconv.FormatBool(common.PasswordLoginEnabled),
		"PasswordRegisterEnabled": strconv.FormatBool(common.PasswordRegisterEnabled),
		"RegisterEnabled":         strconv.FormatBool(common.RegisterEnabled),
		"TurnstileCheckEnabled":   strconv.FormatBool(common.TurnstileCheckEnabled),
	}
	common.OptionMapRWMutex.Unlock()
	loadOptionsFromDatabase()
}

func loadOptionsFromDatabase() {
	optionSyncMu.Lock()
	defer optionSyncMu.Unlock()
	var options []Option
	if err := DB.Not(&Option{Key: epayOption}).Not(&Option{Key: channelOption}).
		Not(&Option{Key: smtpOption}).Not(&Option{Key: "SMTPToken"}).Find(&options).Error; err != nil {
		common.SysError("failed to load options: " + err.Error())
		return
	}
	common.OptionMapRWMutex.Lock()
	for _, option := range options {
		common.OptionMap[option.Key] = option.Value
	}
	common.OptionMapRWMutex.Unlock()
	applyOptions()
}

// applyOptions 把数据库配置写回运行时变量。
func applyOptions() {
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	apply := func(key string, setter func(string)) {
		if value, ok := common.OptionMap[key]; ok {
			setter(value)
		}
	}
	applyBool := func(key string, setter func(bool)) {
		if value, ok := common.OptionMap[key]; ok {
			if parsed, err := strconv.ParseBool(value); err == nil {
				setter(parsed)
			}
		}
	}
	apply(siteNameOption, func(v string) { common.SystemName = v })
	apply("Logo", func(v string) { common.Logo = v })
	apply("Footer", func(v string) { common.Footer = v })
	applyBool("PasswordLoginEnabled", func(v bool) { common.PasswordLoginEnabled = v })
	applyBool("PasswordRegisterEnabled", func(v bool) { common.PasswordRegisterEnabled = v })
	applyBool("RegisterEnabled", func(v bool) { common.RegisterEnabled = v })
	apply("TurnstileSiteKey", func(v string) { common.TurnstileSiteKey = v })
	apply("TurnstileSecretKey", func(v string) { common.TurnstileSecretKey = v })
	applyBool("TurnstileCheckEnabled", func(v bool) { common.TurnstileCheckEnabled = v })
	if err := config.GlobalConfig.LoadFromDB(common.OptionMap); err != nil {
		common.SysError("failed to apply config modules: " + err.Error())
	}
}

// SyncOptions 周期性从数据库重载配置，支持多实例配置同步。
func SyncOptions(frequency int) {
	if frequency <= 0 {
		frequency = 10
	}
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		loadOptionsFromDatabase()
	}
}
