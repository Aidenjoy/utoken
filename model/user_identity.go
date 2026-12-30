package model

// 身份标签把「测试额度」按持有人拆成三类成本口径：员工与测试人员是内部成本，
// 客户体验是营销成本；空串表示未分类。标签只影响统计口径，不参与扣费与授权判断。
const (
	IdentityTagEmployee      = "employee"
	IdentityTagTester        = "tester"
	IdentityTagCustomerTrial = "customer_trial"
)

// IsIdentityTag 校验身份标签取值（空串不合法：未分类由调用方显式处理）。
func IsIdentityTag(value string) bool {
	switch value {
	case IdentityTagEmployee, IdentityTagTester, IdentityTagCustomerTrial:
		return true
	}
	return false
}

// NormalizeIdentityTag 把库里的取值收敛到已登记标签，未知值归为未分类，
// 保证按身份拆分时不会因为脏值漏掉金额。
func NormalizeIdentityTag(value string) string {
	if IsIdentityTag(value) {
		return value
	}
	return ""
}

// IdentityTagOrder 身份标签的固定展示顺序，末尾的空串是「未分类」。
func IdentityTagOrder() []string {
	return []string{IdentityTagEmployee, IdentityTagTester, IdentityTagCustomerTrial, ""}
}

// SetUserIdentityTags 批量写入身份标签，空串表示取消分类。
// 软删除账号同样要能归类：资金看板按 Unscoped 统计全部用户的测试额度，
// 若这里被软删除作用域过滤，离职员工的额度会永远落在「未分类」。
func SetUserIdentityTags(userIds []int, tag string) error {
	if len(userIds) == 0 {
		return nil
	}
	return DB.Unscoped().Model(&User{}).Where("id IN ?", userIds).Update("identity_tag", tag).Error
}
