package model

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 回归：定价写入必须广播多节点缓存失效。
//
// 定价键在 UpdateOption 中被提前分流到 mutateModelPricingOptions，走不到它末尾的
// publishOptionInvalidation；若这里不自行广播，改价只刷新写入节点的 OptionMap /
// pricingMap，集群里其余节点要等 SyncOptions 轮询（默认 60s）才生效，表现为
// “前端保存成功，但落到其它节点的请求仍按旧价计费”。

const pricingBroadcastModel = "broadcast-pricing-model"

// usePricingBroadcastListener 把包级 Redis 客户端指向 miniredis，并返回一个专用订阅连接。
// go-redis 的 pubsub 连接不能与普通命令复用，因此订阅用独立 client。
func usePricingBroadcastListener(t *testing.T) (context.Context, *redis.PubSub) {
	t.Helper()
	server := miniredis.RunT(t)
	oldEnabled, oldRDB, oldNodeName := common.RedisEnabled, common.RDB, common.NodeName
	oldOptionMap := common.OptionMap
	common.RedisEnabled = true
	common.NodeName = "pricing-writer-node"
	// updateOptionMap 直接写 map，nil 会 panic；测试内隔离一份。
	common.OptionMap = map[string]string{}
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	subscriber := redis.NewClient(&redis.Options{Addr: server.Addr()})
	pubsub := subscriber.Subscribe(ctx, cacheInvalidateChannel)
	// 必须等订阅握手完成再触发写入，否则发布早于订阅生效会让断言随机失败。
	_, err := pubsub.Receive(ctx)
	require.NoError(t, err, "subscription must be acknowledged before the write")
	t.Cleanup(func() {
		require.NoError(t, pubsub.Close())
		require.NoError(t, subscriber.Close())
		require.NoError(t, common.RDB.Close())
		cancel()
		common.RedisEnabled = oldEnabled
		common.RDB = oldRDB
		common.NodeName = oldNodeName
		common.OptionMap = oldOptionMap
	})
	return ctx, pubsub
}

// awaitPricingInvalidation 取出下一条广播并解码。
func awaitPricingInvalidation(t *testing.T, ctx context.Context, pubsub *redis.PubSub) cacheInvalidateMsg {
	t.Helper()
	msg, err := pubsub.ReceiveMessage(ctx)
	require.NoError(t, err, "expected a cache invalidation broadcast")
	var payload cacheInvalidateMsg
	require.NoError(t, common.UnmarshalJsonStr(msg.Payload, &payload))
	return payload
}

// assertNoPricingInvalidation 断言观察窗口内没有任何广播。
// 先发布并消费一条哨兵消息，证明“没收到”不是订阅本身失效造成的假绿。
func assertNoPricingInvalidation(t *testing.T, ctx context.Context, pubsub *redis.PubSub) {
	t.Helper()
	require.NoError(t, common.RDB.Publish(ctx, cacheInvalidateChannel, "sentinel").Err())
	for {
		msg, err := pubsub.ReceiveMessage(ctx)
		require.NoError(t, err, "the sentinel broadcast must be observable, otherwise the listener is dead")
		if msg.Payload == "sentinel" {
			break
		}
	}
	watch, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := pubsub.ReceiveMessage(watch)
	require.Error(t, err, "no invalidation may be broadcast for a rejected write")
}

func pricingOptionValue(t *testing.T, key string) map[string]any {
	t.Helper()
	var row Option
	require.NoError(t, DB.Where(commonKeyCol+" = ?", key).First(&row).Error)
	var entries map[string]any
	require.NoError(t, common.UnmarshalJsonStr(row.Value, &entries))
	return entries
}

// restorePricingOptions 让共享的测试库回到用例开始前的状态。
func restorePricingOptions(t *testing.T) {
	t.Helper()
	type optionRow struct {
		Key   string
		Value string
	}
	var before []optionRow
	require.NoError(t, DB.Model(&Option{}).Where(commonKeyCol+" IN ?", modelPricingOptionKeys).Find(&before).Error)
	t.Cleanup(func() {
		require.NoError(t, DB.Where(commonKeyCol+" IN ?", modelPricingOptionKeys).Delete(&Option{}).Error)
		for _, row := range before {
			require.NoError(t, DB.Create(&Option{Key: row.Key, Value: row.Value}).Error)
		}
	})
}

func TestMutateModelPricingOptionsBroadcastsCacheInvalidation(t *testing.T) {
	t.Run("batch save broadcasts every pricing key and commits the version bump", func(t *testing.T) {
		restorePricingOptions(t)
		ctx, pubsub := usePricingBroadcastListener(t)

		before, err := GetModelPricingSnapshot([]string{pricingBroadcastModel})
		require.NoError(t, err)
		require.Len(t, before.Entries, 1)

		pricing := PricingValues{"ModelPrice": float64(0.5), "billing_setting.billing_mode": "ratio"}
		require.NoError(t, UpdateModelPricing([]ModelPricingChange{{
			ModelName:       pricingBroadcastModel,
			ExpectedVersion: before.Entries[0].Version,
			Pricing:         pricing,
		}}))

		payload := awaitPricingInvalidation(t, ctx, pubsub)
		assert.Equal(t, cacheScopeOptions, payload.Scope)
		// 广播必须标注来源节点，让本节点跳过重复重载（本地已完成重建），
		// 同时其余节点据此把消息当作外部变更处理。
		assert.Equal(t, common.NodeName, payload.Node)
		assert.ElementsMatch(t, modelPricingOptionKeys, payload.Keys)

		// 广播的是真实落库结果，而不是请求回显。
		assert.Equal(t, float64(0.5), pricingOptionValue(t, "ModelPrice")[pricingBroadcastModel])
		assert.Equal(t, "ratio", pricingOptionValue(t, "billing_setting.billing_mode")[pricingBroadcastModel])

		after, err := GetModelPricingSnapshot([]string{pricingBroadcastModel})
		require.NoError(t, err)
		assert.Equal(t, pricing, after.Entries[0].Configured)
		assert.NotEqual(t, before.Entries[0].Version, after.Entries[0].Version)
	})

	t.Run("optimistic conflict rolls back and stays silent", func(t *testing.T) {
		restorePricingOptions(t)
		ctx, pubsub := usePricingBroadcastListener(t)

		snapshot, err := GetModelPricingSnapshot([]string{pricingBroadcastModel})
		require.NoError(t, err)
		payload := PricingValues{"ModelPrice": float64(1)}
		require.NoError(t, UpdateModelPricing([]ModelPricingChange{{
			ModelName:       pricingBroadcastModel,
			ExpectedVersion: snapshot.Entries[0].Version,
			Pricing:         payload,
		}}))
		await := awaitPricingInvalidation(t, ctx, pubsub)
		require.Equal(t, cacheScopeOptions, await.Scope)
		committed, err := GetModelPricingSnapshot([]string{pricingBroadcastModel})
		require.NoError(t, err)

		err = UpdateModelPricing([]ModelPricingChange{{
			ModelName:       pricingBroadcastModel,
			ExpectedVersion: "stale-version",
			Pricing:         PricingValues{"ModelPrice": float64(99), "CompletionRatio": float64(3)},
		}})
		require.ErrorIs(t, err, ErrModelPricingConflict)

		// 被拒绝的写入既不得外泄广播，也不得留下任何部分提交。
		assertNoPricingInvalidation(t, ctx, pubsub)
		assert.Equal(t, float64(1), pricingOptionValue(t, "ModelPrice")[pricingBroadcastModel])
		assert.NotContains(t, pricingOptionValue(t, "CompletionRatio"), pricingBroadcastModel)
		after, err := GetModelPricingSnapshot([]string{pricingBroadcastModel})
		require.NoError(t, err)
		assert.Equal(t, committed.Entries[0].Version, after.Entries[0].Version)
	})

	t.Run("legacy single-option write shares the same broadcast path", func(t *testing.T) {
		// 系统设置页仍按单个 option 整表编辑定价，PUT /api/option/ 的定价键会被
		// UpdateOption 分流到这里；两条入口必须共用同一收口，否则前端换路径就漏广播。
		restorePricingOptions(t)
		ctx, pubsub := usePricingBroadcastListener(t)

		payloadJSON, err := common.Marshal(map[string]any{pricingBroadcastModel: float64(2.5)})
		require.NoError(t, err)
		require.NoError(t, UpdateOption("ModelRatio", string(payloadJSON)))

		payload := awaitPricingInvalidation(t, ctx, pubsub)
		assert.Equal(t, cacheScopeOptions, payload.Scope)
		assert.Contains(t, payload.Keys, "ModelRatio")
		assert.Equal(t, float64(2.5), pricingOptionValue(t, "ModelRatio")[pricingBroadcastModel])
	})
}
