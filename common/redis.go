package common

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/go-redis/redis/v8"
)

var RDB *redis.Client
var RedisEnabled = true

// InitRedisClient This function is called after init()
func InitRedisClient() (err error) {
	if os.Getenv("REDIS_CONN_STRING") == "" {
		RedisEnabled = false
		SysLog("REDIS_CONN_STRING not set, Redis is not enabled")
		return nil
	}
	if os.Getenv("SYNC_FREQUENCY") == "" {
		SysLog("SYNC_FREQUENCY not set, use default value 60")
		SyncFrequency = 60
	}
	SysLog("Redis is enabled")
	opt, err := redis.ParseURL(os.Getenv("REDIS_CONN_STRING"))
	if err != nil {
		FatalLog("failed to parse Redis connection string: " + err.Error())
	}
	opt.PoolSize = GetEnvOrDefault("REDIS_POOL_SIZE", 10)
	RDB = redis.NewClient(opt)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err = RDB.Ping(ctx).Result()
	if err != nil {
		FatalLog("Redis ping test failed: " + err.Error())
	}
	if DebugEnabled {
		SysLog(fmt.Sprintf("Redis connected to %s", opt.Addr))
		SysLog(fmt.Sprintf("Redis database: %d", opt.DB))
	}
	return err
}

func RedisSet(key string, value string, expiration time.Duration) error {
	if DebugEnabled {
		SysLog(fmt.Sprintf("Redis SET: key=%s, value=%s, expiration=%v", key, value, expiration))
	}
	ctx := context.Background()
	return RDB.Set(ctx, key, value, expiration).Err()
}

func RedisGet(key string) (string, error) {
	if DebugEnabled {
		SysLog(fmt.Sprintf("Redis GET: key=%s", key))
	}
	ctx := context.Background()
	val, err := RDB.Get(ctx, key).Result()
	return val, err
}

//func RedisExpire(key string, expiration time.Duration) error {
//	ctx := context.Background()
//	return RDB.Expire(ctx, key, expiration).Err()
//}
//
//func RedisGetEx(key string, expiration time.Duration) (string, error) {
//	ctx := context.Background()
//	return RDB.GetSet(ctx, key, expiration).Result()
//}

func RedisDel(key string) error {
	if DebugEnabled {
		SysLog(fmt.Sprintf("Redis DEL: key=%s", key))
	}
	ctx := context.Background()
	return RDB.Del(ctx, key).Err()
}

// RedisSetNX 原子设置键值，仅当键不存在时设置成功。
// 返回 true = 设置成功（首次写入），false = 键已存在。
// 用于分布式幂等锁、熔断器标记等场景。
func RedisSetNX(key string, value string, expiration time.Duration) bool {
	if !RedisEnabled {
		return true // Redis 未启用时放行（降级模式）
	}
	ctx := context.Background()
	ok, err := RDB.SetNX(ctx, key, value, expiration).Result()
	if err != nil {
		SysLog(fmt.Sprintf("Redis SETNX failed (key=%s): %v", key, err))
		return false // 出错时不放行，避免漏掉重复请求
	}
	return ok
}

// RedisExpire 设置键过期时间。
func RedisExpire(key string, expiration time.Duration) error {
	ctx := context.Background()
	return RDB.Expire(ctx, key, expiration).Err()
}

// RedisIncr 原子递增指定 key 的值。
// 如果 key 不存在，Redis 会自动创建并设值为 delta（不保留 TTL）。
// 如果 key 已存在且有 TTL，递增后重新设置相同的 TTL。
func RedisIncr(key string, delta int64) error {
	if DebugEnabled {
		SysLog(fmt.Sprintf("Redis INCR: key=%s, delta=%d", key, delta))
	}
	ctx := context.Background()

	// 查询当前 TTL
	ttlCmd := RDB.TTL(ctx, key)
	ttl, _ := ttlCmd.Result()

	// 执行递增
	val, err := RDB.IncrBy(ctx, key, delta).Result()
	if err != nil {
		return fmt.Errorf("failed to incr key %s: %w", key, err)
	}
	_ = val

	// 已有 TTL：保持原有过期策略
	if ttl > 0 {
		_ = RDB.Expire(ctx, key, ttl).Err()
	}

	return nil
}

// redisIncrWithExpireScript 原子完成「递增 + 首次设窗口过期」。
// 单键 Lua，兼容 Redis Cluster；避免 INCR 与 EXPIRE 两条命令之间进程崩溃/出错
// 导致键无 TTL（窗口永不过期、跨窗口错误被错误累计）的问题。
var redisIncrWithExpireScript = redis.NewScript(`
local v = redis.call("INCRBY", KEYS[1], ARGV[1])
if v == tonumber(ARGV[1]) then
  redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return v
`)

// RedisIncrWithExpire 原子递增指定 key，并返回递增后的值。
// 仅当 key 首次创建（递增结果等于 delta）时设置过期时间，从而形成
// “从首次命中起倒计时、到期自动清零重计”的固定窗口计数器。
func RedisIncrWithExpire(key string, delta int64, expiration time.Duration) (int64, error) {
	if DebugEnabled {
		SysLog(fmt.Sprintf("Redis INCR EXPIRE: key=%s, delta=%d, expiration=%s", key, delta, expiration))
	}
	ctx := context.Background()
	val, err := redisIncrWithExpireScript.Run(ctx, RDB, []string{key}, delta, expiration.Milliseconds()).Int64()
	if err != nil {
		return 0, fmt.Errorf("failed to incr key %s with expire: %w", key, err)
	}
	return val, nil
}
