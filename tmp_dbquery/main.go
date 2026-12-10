package main

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

func main() {
	ratio_setting.InitRatioSettings()
	if err := model.InitDB(); err != nil {
		panic(err)
	}
	model.InitOptionMap()
	_ = common.InitRedisClient()

	for _, uid := range []int{1} {
		for _, cat := range []string{"text", "image", "video", "audio"} {
			list, err := director.AvailableModels(uid, cat)
			fmt.Printf("[user %d / %s] err=%v count=%d\n", uid, cat, err, len(list))
			for _, m := range list {
				if strings.Contains(m, "image") || strings.Contains(m, "seedance") || strings.Contains(m, "deepseek") {
					fmt.Printf("    * %s\n", m)
				}
			}
			if len(list) <= 25 {
				fmt.Printf("    all=%v\n", list)
			}
		}
	}

	fmt.Println("\n=== 目标模型判定 ===")
	endpoints := model.GetSupportedEndpointMap()
	catalog := model.GetPricing()
	for _, name := range []string{"deepseek-v4.1-flash", "gpt-image-2.5-flare", "doubao-seedance-2.0"} {
		price, hasPrice := ratio_setting.GetModelPrice(name, false)
		ratio, hasRatio, key := ratio_setting.GetModelRatio(name)
		fmt.Printf("%-22s hasPrice=%v price=%v hasRatio=%v ratio=%v key=%s billing=%v\n",
			name, hasPrice, price, hasRatio, ratio, key, helper.HasModelBillingConfig(name))
		found := false
		for _, e := range catalog {
			if e.ModelName != name {
				continue
			}
			found = true
			fmt.Printf("    EnableGroup=%v Endpoints=%v\n", e.EnableGroup, e.SupportedEndpointTypes)
			for _, ep := range e.SupportedEndpointTypes {
				fmt.Printf("      ep=%q path=%q\n", string(ep), endpoints[string(ep)].Path)
			}
		}
		if !found {
			fmt.Println("    !! 不在 pricing 目录中")
		}
	}
}
