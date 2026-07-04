package shardrepo

import (
	"errors"
	"hash/fnv"
	"maps"
	"slices"

	rt "github.com/QTTQ/nano-masterai/runtime"
)

// PlayerSnapshotRepository 提供一个可组合的玩家快照分片仓储。
// 它只解决“该把请求路由到哪个底层仓储”，不约束具体数据库、表结构或网络拓扑。
type PlayerSnapshotRepository struct {
	router rt.PlayerSnapshotShardRouter
	shards map[string]rt.VersionedPlayerSnapshotRepository
}

// ModuloPlayerSnapshotShardRouter 提供一个简单的取模分片路由器。
// 它适合本地样板、测试和轻量部署；业务后续可以替换成一致性哈希或目录服务路由。
type ModuloPlayerSnapshotShardRouter struct {
	shardIDs []string
}

// NewPlayerSnapshotRepository 创建一个分片玩家快照仓储。
func NewPlayerSnapshotRepository(router rt.PlayerSnapshotShardRouter, shards map[string]rt.VersionedPlayerSnapshotRepository) (*PlayerSnapshotRepository, error) {
	if router == nil {
		return nil, errors.New("player snapshot shard router is required")
	}
	if len(shards) == 0 {
		return &PlayerSnapshotRepository{
			router: router,
			shards: map[string]rt.VersionedPlayerSnapshotRepository{},
		}, nil
	}
	return &PlayerSnapshotRepository{
		router: router,
		shards: maps.Clone(shards),
	}, nil
}

// NewModuloPlayerSnapshotShardRouter 创建一个按玩家 ID 哈希取模的路由器。
func NewModuloPlayerSnapshotShardRouter(shardIDs ...string) (*ModuloPlayerSnapshotShardRouter, error) {
	if len(shardIDs) == 0 {
		return nil, errors.New("at least one shard id is required")
	}
	copied := append([]string(nil), shardIDs...)
	slices.Sort(copied)
	return &ModuloPlayerSnapshotShardRouter{shardIDs: copied}, nil
}

// RoutePlayerSnapshotShard 根据玩家 ID 选择目标分片。
func (r *ModuloPlayerSnapshotShardRouter) RoutePlayerSnapshotShard(playerID string) (string, error) {
	if playerID == "" {
		return "", errors.New("player id is required")
	}
	if len(r.shardIDs) == 0 {
		return "", rt.ErrPlayerSnapshotShardNotFound
	}
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(playerID))
	index := int(hasher.Sum32() % uint32(len(r.shardIDs)))
	return r.shardIDs[index], nil
}

// Load 从路由后的底层分片仓储读取玩家快照。
func (r *PlayerSnapshotRepository) Load(playerID string) (rt.PlayerSnapshot, error) {
	repo, err := r.repoFor(playerID)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}
	return repo.Load(playerID)
}

// Save 把玩家快照写入路由后的底层分片仓储。
func (r *PlayerSnapshotRepository) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	repo, err := r.repoFor(playerID)
	if err != nil {
		return err
	}
	return repo.Save(playerID, snapshot)
}

// SaveVersioned 把版本化玩家快照写入路由后的底层分片仓储。
func (r *PlayerSnapshotRepository) SaveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64) (rt.PlayerSnapshot, error) {
	repo, err := r.repoFor(playerID)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}
	return repo.SaveVersioned(playerID, snapshot, expectedVersion)
}

// LocatePlayerSnapshotShard 返回玩家当前会落到哪个快照分片。
// 这个入口主要给补偿任务、审计和外部编排层记录目标分片使用。
func (r *PlayerSnapshotRepository) LocatePlayerSnapshotShard(playerID string) (string, error) {
	if r == nil || r.router == nil {
		return "", errors.New("player snapshot shard router is required")
	}
	return r.router.RoutePlayerSnapshotShard(playerID)
}

func (r *PlayerSnapshotRepository) repoFor(playerID string) (rt.VersionedPlayerSnapshotRepository, error) {
	if r == nil || r.router == nil {
		return nil, errors.New("player snapshot shard router is required")
	}
	shardID, err := r.router.RoutePlayerSnapshotShard(playerID)
	if err != nil {
		return nil, err
	}
	repo, ok := r.shards[shardID]
	if !ok || repo == nil {
		return nil, rt.ErrPlayerSnapshotShardNotFound
	}
	return repo, nil
}
