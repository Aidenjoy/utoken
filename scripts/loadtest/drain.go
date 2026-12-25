package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// drainGuard 仅监测摘流机器上原业务端口，监听身份和本轮健康探测均不写入报告。
type drainGuard struct {
	port     int
	listener string
	mu       sync.Mutex
	probes   map[string]time.Time
}

// verifyDrain 在启动隔离实例前观察原业务端口。配置文件仍可保留，原进程不由工具启停。
func (r *run) verifyDrain() error {
	if r.port == 0 && r.s.SharedHost {
		return errors.New("发现部署标志但无法核验原服务监听，拒绝在未知状态下升压")
	}
	if err := r.checkDrained(); err != nil {
		return err
	}
	if r.port != 0 {
		fmt.Printf("正在核验原业务端口 %d 的连接，保持摘流直至报告生成。\n", r.port)
		for range 5 {
			select {
			case <-r.ctx.Done():
				return context.Cause(r.ctx)
			case <-time.After(time.Second):
			}
			if err := r.checkDrained(); err != nil {
				return err
			}
		}
		if err := r.health(); err != nil {
			return err
		}
		r.lastHealth = time.Now()
		r.s.Limits = append(r.s.Limits, "原业务仍在运行。摘流由操作者确认，工具只能抽查本机 TCP 连接和健康状态，无法读取负载均衡配置。")
	}
	r.s.Search.DrainVerified = true
	r.s.Environment = append(r.s.Environment, "单机容量模式通过本机端口预检。发压仅使用本次回环实例，无固定 QPS 限速。")
	return nil
}

// dialProbe 为原业务的只读探测使用独立回环源地址，记录源端口以区分同机反向代理。
func (d *drainGuard) dialProbe(ctx context.Context, _ string, addr string) (net.Conn, error) {
	if addr != fmt.Sprintf("127.0.0.1:%d", d.port) {
		return nil, errors.New("业务探测地址不匹配")
	}
	dialer := net.Dialer{Timeout: 300 * time.Millisecond, LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2)}}
	c, err := dialer.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, err
	}
	local := c.LocalAddr().(*net.TCPAddr)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.probes == nil {
		d.probes = make(map[string]time.Time)
	}
	// 内核关闭连接后仍会短暂保留 TIME_WAIT，不给整个回环网段放行。
	key := fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32(local.IP.To4()), local.Port)
	d.probes[key] = time.Now().Add(2 * time.Minute)
	return c, nil
}

// checkDrained 预检及采样时核对原监听和收发双方连接。快照只能发现本机可见流量，不能核实 ALB 配置。
func (r *run) checkDrained() error {
	d := &r.drain
	if runtime.GOOS != "linux" {
		if r.port != 0 || r.s.SharedHost {
			return errors.New("已有业务的机器仅支持 Linux 摘流核验")
		}
		return nil
	}
	if d.port <= 0 || d.port > 65535 || r.port != 0 && r.port != d.port {
		return errors.New("原业务端口不明确，无法核验摘流")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for key, expires := range d.probes {
		if now.After(expires) {
			delete(d.probes, key)
		}
	}

	// 步骤1、兼容双栈监听。Linux 按本机字节序逐个输出 32 位地址字，统一 IPv4 映射格式。
	suffix := fmt.Sprintf(":%04X", d.port)
	portTag := []byte(suffix)
	server := fmt.Sprintf("%08X", binary.NativeEndian.Uint32([]byte{127, 0, 0, 1})) + suffix
	mapped := fmt.Sprintf("0000000000000000%08X", binary.NativeEndian.Uint32([]byte{0, 0, 255, 255}))
	var listener string
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(path)
		if path == "/proc/net/tcp6" && os.IsNotExist(err) {
			continue // 内核未启用 IPv6。
		}
		if err != nil {
			return errors.New("无法读取业务端口连接表，停止容量测试")
		}
		defer f.Close()
		s := bufio.NewScanner(f)
		if !s.Scan() || !strings.Contains(s.Text(), "local_address") {
			return errors.New("业务端口连接表不可用，停止容量测试")
		}
		for s.Scan() {
			// 大并发下只拆分匹配端口的行，避免逐条分配压测连接的字段。
			if !bytes.Contains(s.Bytes(), portTag) {
				continue
			}
			fields := strings.Fields(s.Text())
			if len(fields) < 10 {
				return errors.New("业务端口连接记录不完整，停止容量测试")
			}
			local, remote := strings.TrimPrefix(fields[1], mapped), strings.TrimPrefix(fields[2], mapped)
			if !strings.HasSuffix(local, suffix) && !strings.HasSuffix(remote, suffix) {
				continue
			}
			if fields[3] == "0A" {
				if listener != "" || fields[9] == "0" || !strings.HasSuffix(fields[4], ":00000000") {
					return errors.New("原业务端口存在多个监听、监听身份不明或有待接入连接")
				}
				listener = fields[9]
				continue
			}
			// 步骤2、客户端主动关闭时 TIME_WAIT 可能只出现在连接的发起端。
			if local == server && d.probes[remote].After(now) || remote == server && d.probes[local].After(now) {
				continue
			}
			return fmt.Errorf("端口 %d 仍有非本次探测的连接记录，请确认摘流并等待连接释放后再试", d.port)
		}
		if s.Err() != nil {
			return errors.New("业务端口连接表读取不完整，停止容量测试")
		}
	}
	if (r.port != 0) != (listener != "") || d.listener != "" && d.listener != listener {
		return errors.New("原业务监听状态或进程发生变化，停止容量测试")
	}
	d.listener = listener
	return nil
}
