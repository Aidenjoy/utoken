package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	_ "github.com/go-sql-driver/mysql"
)

// 本轮独立 Redis 实例内再划出专用逻辑库，默认 DB 0 不接收模拟账目或缓存。
const loadtestRedisDB = 1

// storage 只在空私有目录启动本次数据库。没有外部 DSN、清库或复用已有数据的路径。
func (r *run) storage(c *ChildConfig) error {
	c.DBPath = filepath.Join(r.temp, "relay.db")
	if r.cfg.MySQL {
		exe, e := exec.LookPath("mysqld")
		if e != nil || os.Geteuid() == 0 {
			return errors.New("独立 MySQL 需非 root 用户和可用的 mysqld 8")
		}
		c.MySQLSocket = filepath.Join(r.temp, "mysql.sock")
		args := []string{"--no-defaults", "--datadir=" + filepath.Join(r.temp, "mysql"), "--socket=" + c.MySQLSocket, "--skip-networking", "--mysqlx=OFF", "--skip-log-bin", "--secure-file-priv=NULL", "--pid-file=" + filepath.Join(r.temp, "mysql.pid"), "--innodb-buffer-pool-size=64M"}
		cmd := exec.CommandContext(r.ctx, exe, append(args, "--initialize-insecure")...)
		cmd.Dir = r.temp
		cmd.Env = childEnv(*c, r.temp)
		if e = cmd.Run(); e != nil {
			return errors.New("独立 MySQL 空目录初始化失败")
		}
		cmd = exec.Command(exe, args...)
		cmd.Dir = r.temp
		cmd.Env = childEnv(*c, r.temp)
		p, e := r.spawn(cmd, "mysql")
		if e != nil {
			return e
		}
		r.observed = append(r.observed, newProcess("mysql", p.cmd.Process.Pid))
		r.mysql, e = sql.Open("mysql", "root@unix("+c.MySQLSocket+")/?timeout=1s&readTimeout=2s&writeTimeout=2s")
		if e != nil {
			return e
		}
		r.mysql.SetMaxOpenConns(1)
		for deadline := time.Now().Add(30 * time.Second); r.mysql.PingContext(r.ctx) != nil; {
			if time.Now().After(deadline) {
				return errors.New("独立 MySQL 启动超时")
			}
			select {
			case <-r.ctx.Done():
				return context.Cause(r.ctx)
			case <-p.done:
				return errors.New("独立 MySQL 退出")
			case <-time.After(150 * time.Millisecond):
			}
		}
		// 在第一次写入前核对服务端实际数据目录，不能只信套接字文件名。
		var dir string
		var noNetwork int
		if e = r.mysql.QueryRowContext(r.ctx, "SELECT @@global.datadir, @@global.skip_networking").Scan(&dir, &noNetwork); e != nil || noNetwork != 1 {
			return errors.New("无法核实 MySQL 的网络隔离")
		}
		expected, e1 := os.Stat(filepath.Join(r.temp, "mysql"))
		actual, e2 := os.Stat(dir)
		if e1 != nil || e2 != nil || !os.SameFile(expected, actual) {
			return errors.New("拒绝连接其他 MySQL 数据目录")
		}
		if _, e = r.mysql.ExecContext(r.ctx, "CREATE DATABASE loadtest CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); e != nil {
			return errors.New("拒绝复用已有 MySQL 库或建库失败")
		}
		r.s.Environment = append(r.s.Environment, "MySQL 独立进程，仅本次私有 Unix 套接字")
	} else {
		r.s.Environment = append(r.s.Environment, "SQLite 独立临时库，节点共享")
		r.s.Limits = append(r.s.Limits, "未连接 MySQL，QPS、事务、连接、慢查询、锁等待与死锁未验证。SQLite 的写锁和连接池不能代表线上 MySQL。")
	}
	exe, e := exec.LookPath("redis-server")
	if r.cfg.Redis == "off" || e != nil && r.cfg.Redis == "auto" {
		r.s.Limits = append(r.s.Limits, "未启用独立 Redis，缓存、命中率、阻塞和跨进程缓存一致性未验证。")
		return nil
	}
	if e != nil {
		return errors.New("未发现 redis-server")
	}
	c.RedisSocket = filepath.Join(r.temp, "redis.sock")
	cmd := exec.Command(exe, "--port", "0", "--unixsocket", c.RedisSocket, "--unixsocketperm", "700", "--dir", r.temp, "--save", "", "--appendonly", "no", "--daemonize", "no", "--maxmemory", "256mb", "--maxmemory-policy", "noeviction")
	cmd.Dir = r.temp
	cmd.Env = childEnv(*c, r.temp)
	p, e := r.spawn(cmd, "redis")
	if e != nil {
		return e
	}
	r.observed = append(r.observed, newProcess("redis", p.cmd.Process.Pid))
	r.redis = redis.NewClient(&redis.Options{Network: "unix", Addr: c.RedisSocket, DB: loadtestRedisDB, MaxRetries: -1, DialTimeout: time.Second, ReadTimeout: time.Second})
	for deadline := time.Now().Add(6 * time.Second); r.redis.Ping(r.ctx).Err() != nil; {
		if time.Now().After(deadline) {
			return errors.New("隔离 Redis 启动超时")
		}
		select {
		case <-r.ctx.Done():
			return context.Cause(r.ctx)
		case <-p.done:
			return errors.New("隔离 Redis 启动失败")
		case <-time.After(80 * time.Millisecond):
		}
	}
	// 监控端只读核对实际目录和初始键数，节点连接还会按运行 ID 独立复核。
	cfg, err := r.redis.ConfigGet(r.ctx, "dir").Result()
	if err != nil || len(cfg) != 2 {
		return errors.New("独立 Redis 目录不可核验")
	}
	expected, e1 := os.Stat(r.temp)
	actual, e2 := os.Stat(fmt.Sprint(cfg[1]))
	if e1 != nil || e2 != nil || !os.SameFile(expected, actual) {
		return errors.New("拒绝连接其他 Redis 数据目录")
	}
	if count, err := r.redis.DBSize(r.ctx).Result(); err != nil || count != 0 {
		return errors.New("拒绝复用已有 Redis 逻辑库或无法核验初始状态")
	}
	r.s.Environment = append(r.s.Environment, "Redis 独立进程，专用 DB 1，禁用 TCP 与持久化，临时内存上限 256 MiB")
	return nil
}

// databases 从本次私有连接采集指标，未启用的数据库保留缺测标志。
func (r *run) databases(s *Sample) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.RedisMS, s.RedisOPS, s.RedisHit, s.RedisMB, s.RedisClients, s.RedisBlocked = -1, -1, -1, -1, -1, -1
	if r.redis != nil {
		start := time.Now()
		if e := r.redis.Ping(ctx).Err(); e != nil {
			return errors.New("隔离 Redis 响应中断")
		}
		s.RedisMS = float64(time.Since(start)) / 1e6
		raw, e := r.redis.Info(ctx).Result()
		if e != nil {
			return errors.New("隔离 Redis 监控失败")
		}
		values := map[string]int64{}
		for _, line := range strings.Split(raw, "\r\n") {
			k, v, _ := strings.Cut(line, ":")
			if n, e := strconv.ParseInt(v, 10, 64); e == nil {
				values[k] = n
			}
		}
		for _, key := range []string{"used_memory", "connected_clients", "blocked_clients", "instantaneous_ops_per_sec", "keyspace_hits", "keyspace_misses"} {
			if _, ok := values[key]; !ok {
				return errors.New("独立 Redis 状态不全")
			}
		}
		s.RedisMB = values["used_memory"] >> 20
		s.RedisClients = int(values["connected_clients"])
		s.RedisBlocked = int(values["blocked_clients"])
		s.RedisOPS = float64(values["instantaneous_ops_per_sec"])
		if all := values["keyspace_hits"] + values["keyspace_misses"]; all > 0 {
			s.RedisHit = 100 * float64(values["keyspace_hits"]) / float64(all)
		}
		if s.RedisMS > r.cfg.Limits.RedisMS || s.RedisBlocked > 0 || s.RedisMB >= 240 {
			return fmt.Errorf("Redis 异常，PING %.2f ms，阻塞 %d，内存 %d MiB", s.RedisMS, s.RedisBlocked, s.RedisMB)
		}
	}
	s.MySQLQPS, s.MySQLTPS, s.MySQLConnections, s.MySQLWaiting, s.MySQLLong, s.MySQLLockWait, s.MySQLSlow, s.MySQLDeadlocks = -1, -1, -1, -1, -1, -1, -1, -1
	if r.mysql == nil {
		return nil
	}
	rows, e := r.mysql.QueryContext(ctx, "SHOW GLOBAL STATUS WHERE Variable_name IN ('Questions','Com_commit','Com_rollback','Threads_connected','Threads_running','Innodb_row_lock_current_waits','Slow_queries','Innodb_deadlocks')")
	if e != nil {
		return errors.New("独立 MySQL 状态读取失败")
	}
	defer rows.Close()
	v := map[string]int64{}
	for rows.Next() {
		var k string
		var n int64
		if e = rows.Scan(&k, &n); e != nil {
			return e
		}
		v[k] = n
	}
	if rows.Err() != nil {
		return errors.New("独立 MySQL 状态不全")
	}
	// 部分 MySQL 8 实例只在 InnoDB 指标表中提供死锁累计值，不用缺省零值冒充实测。
	if _, ok := v["Innodb_deadlocks"]; !ok {
		var count int64
		err := r.mysql.QueryRowContext(ctx, "SELECT `COUNT` FROM information_schema.INNODB_METRICS WHERE NAME = 'lock_deadlocks' AND STATUS = 'enabled'").Scan(&count)
		if err != nil {
			return errors.New("独立 MySQL 死锁监控不可用")
		}
		v["Innodb_deadlocks"] = count
	}
	if len(v) != 8 {
		return errors.New("独立 MySQL 状态不全")
	}
	now := time.Now()
	q, t := v["Questions"], v["Com_commit"]+v["Com_rollback"]
	if !r.mysqlTime.IsZero() {
		dt := now.Sub(r.mysqlTime).Seconds()
		s.MySQLQPS = float64(q-r.mysqlQ) / dt
		s.MySQLTPS = float64(t-r.mysqlT) / dt
	}
	r.mysqlTime, r.mysqlQ, r.mysqlT = now, q, t
	s.MySQLConnections, s.MySQLLockWait, s.MySQLSlow, s.MySQLDeadlocks = v["Threads_connected"], v["Innodb_row_lock_current_waits"], v["Slow_queries"], v["Innodb_deadlocks"]
	return r.mysql.QueryRowContext(ctx, "SELECT COUNT(CASE WHEN trx_started < NOW() - INTERVAL 5 SECOND THEN 1 END), COUNT(CASE WHEN trx_state = 'LOCK WAIT' THEN 1 END) FROM information_schema.innodb_trx").Scan(&s.MySQLLong, &s.MySQLWaiting)
}
