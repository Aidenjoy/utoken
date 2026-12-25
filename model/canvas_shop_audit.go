package model

import (
	"fmt"
	"reflect"
	"slices"

	"gorm.io/gorm"
)

// canvasProductGroups 会员按内部档位合并三个周期，充值卡按名称核对；重新排序造成的派生序号变化不算改价。
func canvasProductGroups(items []CanvasProduct, published map[string]map[string]CanvasProduct) map[string]map[string]CanvasProduct {
	out := make(map[string]map[string]CanvasProduct)
	for _, p := range items {
		key := "member/" + p.ID
		if p.Kind == "pack" {
			key = "pack/" + p.Name
			// 旧卡可能重名。仍使用原名的卡优先按名称比对，改名的每张旧卡都须保留删除前快照。
			if old := out[key]; old != nil {
				if published[key]["once"].ID == p.ID {
					out["legacy/"+old["once"].ID] = old
					delete(out, key)
				} else {
					key = "legacy/" + p.ID
				}
			}
		}
		if out[key] == nil {
			out[key] = make(map[string]CanvasProduct)
		}
		p.Rank = 0
		out[key][p.Cycle] = p
	}
	return out
}

// auditCanvasProducts 与配置版本在同一事务提交。档位只允许上下架，不能通过整组替换删除仍可续费的会员方案。
func auditCanvasProducts(tx *gorm.DB, actor *User, request string, before, after []CanvasProduct) error {
	current := make(map[string]string)
	for _, p := range after {
		current[p.ID] = p.Kind
	}
	for _, p := range before {
		if current[p.ID] != p.Kind {
			return ErrPointInput
		}
	}
	next := canvasProductGroups(after, nil)
	old := canvasProductGroups(before, next)
	keys := make([]string, 0, len(old)+len(next))
	for key, value := range old {
		if !reflect.DeepEqual(value, next[key]) {
			keys = append(keys, key)
		}
	}
	for key := range next {
		if old[key] == nil {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return auditOperation(tx, actor, "canvas.products", "canvas/products", "", request, before, after)
	}
	slices.Sort(keys)
	for i, key := range keys {
		from, to := old[key], next[key]
		if to["year"].ID != "" {
			for cycle, p := range to {
				// 历史空名单继承站点范围。禁止通过新建或清空白名单意外放宽模型权限。
				if len(p.Models) == 0 && (from == nil || len(from[cycle].Models) > 0) {
					return ErrPointInput
				}
			}
		}
		cycle := "year"
		if from["once"].ID != "" || to["once"].ID != "" {
			cycle = "once"
		}
		p := to[cycle]
		action := "edit"
		switch {
		case from == nil:
			action = "add"
		case to == nil:
			action = "remove"
			p = from[cycle]
		case !from[cycle].OffSale && to[cycle].OffSale:
			action = "unlist"
		case from[cycle].OffSale && !to[cycle].OffSale:
			action = "list"
		}
		if err := auditOperation(tx, actor, "canvas.products."+action, "canvas/"+p.Kind+"/"+p.ID, "", fmt.Sprintf("%s:%d", request, i), from, to); err != nil {
			return err
		}
	}
	return nil
}
