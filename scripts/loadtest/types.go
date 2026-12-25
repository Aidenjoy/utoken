package main

import "time"

// ChildConfig 只通过私有管道传入本次实例，禁止写入报告。
type ChildConfig struct {
	Capacity                                                       bool
	Limits                                                         Limits
	Remote                                                         bool
	RunID, Secret, MockURL, DBPath, RedisSocket, MySQLSocket, Name string
	Tokens                                                         []string
	Port                                                           int
	Commit                                                         string
	Mock                                                           MockConfig
}

// Result 记录一次完整业务操作，视频轮询和下载归入同一操作。
type Result struct {
	Kind, Node, Error                              string
	Status, Polls, Tokens                          int
	Bytes                                          int64
	Duration, FirstToken, StreamDuration, Upstream time.Duration
	Interrupted, Timeout                           bool
}

// Summary 为可离线重放的脱敏报告输入，速率按秒，延迟按毫秒，比例按百分数。
type Summary struct {
	Pricing                                                                   PricingConfig
	Planning                                                                  PlanningConfig
	MixSource                                                                 string
	Completed                                                                 bool
	DualHost                                                                  bool
	Search                                                                    *CapacitySearch `json:",omitempty"`
	SharedHost                                                                bool
	Thresholds                                                                Limits
	RunID, Started, Finished, Branch, Commit, Mode, Topology, Stop, Directory string
	Environment, Limits, Evidence                                             []string
	Isolated, Cleaned                                                         bool
	Safety                                                                    float64 // 0~1
	Mix                                                                       map[string]int
	Costs                                                                     CostConfig
	MockConfig                                                                MockConfig
	Rate                                                                      int
	Stages                                                                    []Stage
	Samples                                                                   []Sample
	Audit                                                                     Audit
	Mock                                                                      MockStats
}

// Stage 聚合相同业务组合的一段独立负载。Topology 为 single / cluster / failover。
type Stage struct {
	HTTPNodes                                                                              map[string]int
	Videos, VideoSuccess                                                                   int
	VideoMS                                                                                float64
	Name, Topology                                                                         string
	Concurrency, Peak, Rate, Total, Success, Errors, Timeouts, Streams, Interrupted, Polls int
	Seconds, QPS, RPS, RPM, ErrorPct, P50, P95, P99, TTFT, TokensPerSec, Overhead          float64
	Bytes, Retries                                                                         int64
	Stable                                                                                 bool
	Reason                                                                                 string
	Statuses, Nodes, Kinds                                                                 map[string]int
	HTTPPeak                                                                               int
	MeanHTTP, MeanActive                                                                   float64
}

// Sample 同步采集系统、独立进程和共享存储。资源用量负数表示缺测。
type Sample struct {
	PeerNetMB                                                                                                       float64
	PeakPool                                                                                                        float64
	At, Stage                                                                                                       string
	Seconds, CPU, Memory, Load, NetMB, DiskMB, RedisMS, RedisOPS, RedisHit                                          float64
	PeerCPU, PeerMemory                                                                                             float64
	TCP, Active, Connections, DBOpen, DBInUse, DBMax, Pending, Tasks, Completed, Failed, RedisClients, RedisBlocked int
	DBWait, RedisMB, MockRequests, Outbound, Blocked                                                                int64
	Processes                                                                                                       []Process
	MySQLQPS, MySQLTPS                                                                                              float64
	MySQLConnections, MySQLWaiting, MySQLLong, MySQLLockWait, MySQLSlow, MySQLDeadlocks                             int64
	HTTPPeak                                                                                                        int
	HTTPBusyNS                                                                                                      int64
}

// Process 按实例分开统计，CPU 单核为 100%。
type Process struct {
	Name               string
	CPU, RSS, Heap     float64
	FD, Goroutines, GC int
	InBytes, OutBytes  int64
}
