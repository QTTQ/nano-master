// Package rediscache 提供基于 Redis 的缓存层实现。
//
// 它作为 PlayerSnapshotRepository 的装饰器，在底层仓储前添加缓存。
// 适合高频读取但低频写入的玩家数据场景。
//
// 使用方式：
//
//	import "github.com/redis/go-redis/v9"
//	rdb := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
//	cache := rediscache.NewPlayerSnapshotCache(rdb, underlyingRepo)
package rediscache

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	rt "github.com/QTTQ/nano-master/runtime"
)

// ContextKey 是 context value 的键类型。
type ContextKey string

// CtxNoCache 设置在 context 中时跳过缓存。
const CtxNoCache ContextKey = "no_cache"

// PlayerSnapshotCache 提供基于 Redis 的玩家快照缓存。
// 它实现 PlayerSnapshotRepository 接口，可以透明地包装在任何底层仓储前。
type PlayerSnapshotCache struct {
	client  Client
	repo    rt.PlayerSnapshotRepository
	ttl     time.Duration
	keyFunc func(playerID string) string
}

// Client 定义了 Redis 缓存需要的最小接口。
// 允许在测试中使用模拟实现，不需要引入完整的 go-redis。
type Client interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key string, value string, ttl time.Duration) error
	Del(ctx context.Context, keys ...string) error
}

// NewPlayerSnapshotCache 创建 Redis 快照缓存。
// ttl 控制缓存过期时间，默认 5 分钟。
// keyFunc 可选，自定义缓存键生成函数。
func NewPlayerSnapshotCache(client Client, repo rt.PlayerSnapshotRepository, ttl time.Duration, keyFunc func(string) string) *PlayerSnapshotCache {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if keyFunc == nil {
		keyFunc = func(playerID string) string {
			return "player_snapshot:" + playerID
		}
	}
	return &PlayerSnapshotCache{
		client:  client,
		repo:    repo,
		ttl:     ttl,
		keyFunc: keyFunc,
	}
}

// Load 从缓存读取，缓存未命中时回退到底层仓储。
func (c *PlayerSnapshotCache) Load(playerID string) (rt.PlayerSnapshot, error) {
	key := c.keyFunc(playerID)
	val, err := c.client.Get(context.Background(), key)
	if err == nil && val != "" {
		var snapshot rt.PlayerSnapshot
		if jsonErr := json.Unmarshal([]byte(val), &snapshot); jsonErr == nil {
			return snapshot, nil
		}
	}

	// 缓存未命中，回退到底层仓储
	snapshot, err := c.repo.Load(playerID)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}

	// 异步写入缓存（忽略错误）
	if snapshot.PlayerID != "" {
		if payload, jsonErr := json.Marshal(snapshot); jsonErr == nil {
			_ = c.client.Set(context.Background(), key, string(payload), c.ttl)
		}
	}
	return snapshot, nil
}

// Save 保存快照并更新缓存。
func (c *PlayerSnapshotCache) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	if err := c.repo.Save(playerID, snapshot); err != nil {
		return err
	}
	// 更新缓存
	key := c.keyFunc(playerID)
	if payload, err := json.Marshal(snapshot); err == nil {
		_ = c.client.Set(context.Background(), key, string(payload), c.ttl)
	}
	return nil
}

// Invalidate 主动失效玩家缓存。
func (c *PlayerSnapshotCache) Invalidate(playerID string) error {
	return c.client.Del(context.Background(), c.keyFunc(playerID))
}

// MemoryClient 是一个内存中的 Client 实现，用于测试和开发环境。
type MemoryClient struct {
	data map[string]string
}

// NewMemoryClient 创建一个内存缓存客户端。
func NewMemoryClient() *MemoryClient {
	return &MemoryClient{data: make(map[string]string)}
}

// Get 从内存中读取缓存。
func (m *MemoryClient) Get(_ context.Context, key string) (string, error) {
	val, ok := m.data[key]
	if !ok {
		return "", errors.New("redis: nil")
	}
	return val, nil
}

// Set 写入内存缓存。
func (m *MemoryClient) Set(_ context.Context, key string, value string, _ time.Duration) error {
	m.data[key] = value
	return nil
}

// Del 删除内存缓存。
func (m *MemoryClient) Del(_ context.Context, keys ...string) error {
	for _, key := range keys {
		delete(m.data, key)
	}
	return nil
}