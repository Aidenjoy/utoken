package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// point 表示采样或阶梯中的一个观测，负值表示缺测，绘制时中断连线。
type point struct{ X, Y float64 }

// series 保存图例和由受控数字生成的 SVG 路径。
type series struct {
	Label, Path, Peak string
	Values            []point
}

// chart 对同单位数据使用相同的数值坐标轴，图例同时提供文字峰值。
type chart struct {
	Title, Axis, End, Max, Half string
	Series                      []series
}

// plot 生成无需脚本的离线图表。长时监测按水平像素列保留峰值，原始数据另存。
func plot(title, axis string, seriesList ...series) chart {
	c := chart{Title: title, Axis: axis}
	var maxX, maxY float64
	for _, line := range seriesList {
		for _, v := range line.Values {
			maxX = max(maxX, v.X)
			maxY = max(maxY, v.Y)
		}
	}
	if maxY == 0 {
		maxY = 1
	}
	c.Max = metric(maxY)
	c.Half = metric(maxY / 2)
	c.End = metric(maxX)
	for _, line := range seriesList {
		var path strings.Builder
		peak := -1.0
		start := true
		for i := 0; i < len(line.Values); i++ {
			v := line.Values[i]
			if v.Y < 0 {
				start = true
				continue
			}
			x := v.X * 402 / max(1, maxX)
			if len(line.Values) > 500 {
				for i+1 < len(line.Values) {
					next := line.Values[i+1]
					if next.Y < 0 || math.Floor(next.X*402/max(1, maxX)) != math.Floor(x) {
						break
					}
					v.Y = max(v.Y, next.Y)
					i++
				}
			}
			peak = max(peak, v.Y)
			y := 146 - 128*v.Y/maxY
			if start {
				path.WriteByte('M')
				start = false
			} else {
				path.WriteByte('L')
			}
			fmt.Fprintf(&path, "%.2f %.2f", x+60, y)
			if len(line.Values) <= 64 {
				line.Values[i] = point{x + 60, y}
			}
		}
		if peak < 0 {
			continue
		}
		if len(line.Values) > 64 {
			line.Values = nil
		}
		line.Path = path.String()
		line.Peak = metric(peak)
		c.Series = append(c.Series, line)
	}
	return c
}

// stageCharts 仅连接同拓扑、同业务组成的阶梯，横轴按目标并发上限标定。
func (s Summary) stageCharts() []chart {
	var qps, latency []series
	stages := s.Stages
	if s.Search != nil {
		// 二分探测会回到更低的并发，按横轴顺序连线，保留请求表中的实际执行顺序。
		stages = slices.Clone(stages)
		slices.SortStableFunc(stages, func(a, b Stage) int { return a.Concurrency - b.Concurrency })
	}
	for _, name := range []string{"single", "cluster"} {
		q, l := series{Label: topologyName(name)}, series{Label: topologyName(name)}
		if s.Search != nil && s.Search.Cluster == nil {
			q.Label, l.Label = "短测（含未达标档）", "短测（含未达标档）"
		}
		for _, st := range stages {
			if st.Topology != name || st.Name != "step" || st.Total == 0 {
				continue
			}
			q.Values = append(q.Values, point{float64(st.Concurrency), st.QPS})
			l.Values = append(l.Values, point{float64(st.Concurrency), st.P95})
		}
		qps = append(qps, q)
		latency = append(latency, l)
	}
	return []chart{plot("成功吞吐量 · QPS", "并发上限", qps...), plot("P95 延迟 · ms", "并发上限", latency...)}
}

// resourceCharts 按实际运行秒数绘制主机、共享连接池、缓存和积压曲线。
func (s Summary) resourceCharts() []chart {
	cpu, mem := series{Label: "CPU"}, series{Label: "内存"}
	net, remote := series{Label: "发起机"}, series{Label: "远端最大值"}
	pool, redis, queue := series{Label: "使用率"}, series{Label: "PING"}, series{Label: "待处理"}
	for _, m := range s.Samples {
		net.Values = append(net.Values, point{m.Seconds, m.NetMB})
		remote.Values = append(remote.Values, point{m.Seconds, m.PeerNetMB})
		cpu.Values = append(cpu.Values, point{m.Seconds, max(m.CPU, m.PeerCPU)})
		mem.Values = append(mem.Values, point{m.Seconds, max(m.Memory, m.PeerMemory)})
		usage := -1.0
		if m.DBMax > 0 {
			usage = max(m.PeakPool, 100*float64(m.DBInUse)/float64(m.DBMax))
		}
		pool.Values = append(pool.Values, point{m.Seconds, usage})
		redis.Values = append(redis.Values, point{m.Seconds, m.RedisMS})
		queue.Values = append(queue.Values, point{m.Seconds, float64(m.Pending)})
	}
	return []chart{plot("主机资源最大值 · %", "秒", cpu, mem), plot("网络收发 · MiB/s", "秒", net, remote), plot("数据库连接池 · %", "秒", pool), plot("Redis 响应 · ms", "秒", redis), plot("异步任务积压 · 个", "秒", queue)}
}
