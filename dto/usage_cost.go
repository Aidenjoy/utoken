package dto

// UsageCostQuery 按创作站请求号或原消费时间（Unix 秒）筛选，不接收调用方指定的账号和令牌。
type UsageCostQuery struct {
	ClientRequestIDs []string `form:"client_request_id" binding:"max=100"`
	StartTimestamp   int64    `form:"start_timestamp" binding:"min=0,max=9999999999"`
	EndTimestamp     int64    `form:"end_timestamp" binding:"min=0,max=9999999999"`
	Page             int      `form:"p,default=1" binding:"min=1"`
	PageSize         int      `form:"page_size,default=20" binding:"min=1,max=100"`
}

// UsageCost 按原消费行返回渠道实收及整单冲销。金额单位为人民币元，空值表示无可信金额。
type UsageCost struct {
	ClientRequestID   string  `json:"client_request_id"`
	RequestID         string  `json:"request_id"`
	TaskID            string  `json:"task_id,omitempty"`
	ModelName         string  `json:"model_name"`
	CreatedAt         int64   `json:"created_at"`
	Status            string  `json:"status"`
	UpstreamPaidQuota *int64  `json:"upstream_paid_quota"`
	ChannelPaid       *string `json:"channel_paid"`
	RefundChannelPaid *string `json:"refund_channel_paid"`
	NetChannelPaid    *string `json:"net_channel_paid"`
}
