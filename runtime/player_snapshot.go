package runtime

import (
	"context"
	"errors"

	"github.com/QTTQ/nano-master/equipment"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/stats"
)

var (
	// ErrPlayerSnapshotVersionConflict 表示快照保存时发生版本冲突。
	ErrPlayerSnapshotVersionConflict = errors.New("player snapshot version conflict")
	// ErrPlayerSnapshotShardNotFound 表示当前分片路由没有对应的底层仓储。
	ErrPlayerSnapshotShardNotFound = errors.New("player snapshot shard not found")
)

// PlayerSnapshotRepository 定义玩家聚合快照的最小仓储接口。
// 运行时通过它接入登录恢复、断线落盘和停服保存等生命周期能力。
type PlayerSnapshotRepository interface {
	Load(playerID string) (PlayerSnapshot, error)
	Save(playerID string, snapshot PlayerSnapshot) error
}

// VersionedPlayerSnapshotRepository 定义带版本控制的玩家聚合快照仓储。
// 真实数据库或外部存储接入时，可以通过它实现乐观锁式的并发写入保护。
type VersionedPlayerSnapshotRepository interface {
	PlayerSnapshotRepository
	SaveVersioned(playerID string, snapshot PlayerSnapshot, expectedVersion uint64) (PlayerSnapshot, error)
}

// TransactionalPlayerSnapshotRepository 定义支持事务化保存的玩家快照仓储。
// 保存编排层可以优先复用它，把权威快照保存放进同一个仓储事务入口中执行。
type TransactionalPlayerSnapshotRepository interface {
	PlayerSnapshotRepository
	WithinPlayerSnapshotTx(fn func(txRepo PlayerSnapshotRepository) error) error
}

// PlayerSnapshotShardRouter 定义玩家快照的分片路由接口。
// 业务可以按玩家 ID、账号范围或自定义规则，把同一个运行时的快照流量路由到不同仓储。
type PlayerSnapshotShardRouter interface {
	RoutePlayerSnapshotShard(playerID string) (string, error)
}

// PlayerSnapshotShardRouterFunc 让普通函数也能直接作为分片路由器使用。
type PlayerSnapshotShardRouterFunc func(playerID string) (string, error)

// RoutePlayerSnapshotShard 执行函数式分片路由。
func (f PlayerSnapshotShardRouterFunc) RoutePlayerSnapshotShard(playerID string) (string, error) {
	return f(playerID)
}

// PlayerSnapshotSaveRequest 表示一次玩家快照保存请求。
// 这个结构把“权威快照内容”和“保存期望版本”打包给编排层，方便外部阶段参与方共享上下文。
type PlayerSnapshotSaveRequest struct {
	PlayerID             string
	Snapshot             PlayerSnapshot
	ExpectedVersion      uint64
	TriggeredByAsync     bool
	CompensationTargets  []CompensationTarget
	CompensationMetadata map[string]string
}

// PlayerSnapshotSaveResult 表示一次玩家快照保存的最终结果。
// 分阶段提交方可以从这里读取最终版本号，用于同步自己的外部状态或任务记录。
type PlayerSnapshotSaveResult struct {
	Request       PlayerSnapshotSaveRequest
	SavedSnapshot PlayerSnapshot
}

// PlayerSnapshotSaveStage 定义一次保存编排中的单个参与阶段。
// 它不是分布式强事务，而是给缓存、任务日志、外部索引等系统提供 prepare/commit/rollback 补偿挂点。
type PlayerSnapshotSaveStage interface {
	Name() string
	PreparePlayerSnapshotSave(ctx context.Context, request PlayerSnapshotSaveRequest) error
	CommitPlayerSnapshotSave(ctx context.Context, result PlayerSnapshotSaveResult) error
	RollbackPlayerSnapshotSave(ctx context.Context, request PlayerSnapshotSaveRequest) error
}

// PlayerSnapshotSaveCoordinator 定义玩家快照保存的编排接口。
// 运行时只依赖该接口，从而允许业务按单机、分片、多节点等不同部署方式替换落盘策略。
type PlayerSnapshotSaveCoordinator interface {
	SavePlayerSnapshot(ctx context.Context, repo PlayerSnapshotRepository, request PlayerSnapshotSaveRequest) (PlayerSnapshot, error)
}

// PlayerSnapshot 表示一个玩家最小可恢复快照。
// 这里同时覆盖位置、血量、背包、装备栏与个人仓库等高频玩家数据，
// 使登录恢复只需要读取一份聚合快照，不必再和服务级仓储各走一条路径。
type PlayerSnapshot struct {
	PlayerID   string                 `json:"playerId"`
	Version    uint64                 `json:"version,omitempty"`
	ZoneID     string                 `json:"zoneId"`
	SceneID    string                 `json:"sceneId"`
	X          int                    `json:"x"`
	Y          int                    `json:"y"`
	Health     int                    `json:"health"`
	Barrier    int                    `json:"barrier,omitempty"`
	Shield     int                    `json:"shield,omitempty"`
	Inventory  []inventory.ItemStack  `json:"inventory,omitempty"`
	Equipment  []equipment.Entry      `json:"equipment,omitempty"`
	Warehouse  []inventory.ItemStack  `json:"warehouse,omitempty"`
	Stats      map[string]stats.Value `json:"stats,omitempty"`
	Currencies map[string]int         `json:"currencies,omitempty"`
	Combat     CombatStateSnapshot    `json:"combat,omitempty"`
}

// BuildPlayerSnapshot 构建一个玩家快照。
func (r *Runtime) BuildPlayerSnapshot(playerID string) (PlayerSnapshot, error) {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return PlayerSnapshot{}, errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID == "" || sceneID == "" {
		return PlayerSnapshot{}, errors.New("player scene not found")
	}
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return PlayerSnapshot{}, errors.New("scene not found")
	}
	actor := scene.Actor(playerID)
	if actor == nil {
		return PlayerSnapshot{}, errors.New("player actor not found")
	}
	x, y := actor.Position()
	return PlayerSnapshot{
		PlayerID:   playerID,
		Version:    r.playerSnapshotVersion(playerID),
		ZoneID:     zoneID,
		SceneID:    sceneID,
		X:          x,
		Y:          y,
		Health:     actor.Health(),
		Barrier:    actor.Barrier(),
		Shield:     actor.Shield(),
		Inventory:  r.inventory.Snapshot(playerID),
		Equipment:  r.equipment.Snapshot(playerID),
		Warehouse:  r.warehouse.Snapshot(playerID),
		Stats:      r.stats.Snapshot(playerID),
		Currencies: r.economy.Snapshot(playerID),
		Combat:     r.BuildCombatStateSnapshot(playerID),
	}, nil
}

// RestorePlayerSnapshot 把一个玩家快照恢复到当前运行时。
func (r *Runtime) RestorePlayerSnapshot(snapshot PlayerSnapshot) error {
	if snapshot.PlayerID == "" {
		return errors.New("player snapshot player id is required")
	}
	scene := r.world.Scene(snapshot.ZoneID, snapshot.SceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	r.configureSceneCombat(scene)
	playerCtx := r.gateway.EnsurePlayer(snapshot.PlayerID)
	playerCtx.SetLocation(snapshot.ZoneID, snapshot.SceneID)

	actor := scene.Actor(snapshot.PlayerID)
	if actor == nil {
		actor = scene.EnterPlayer(playerCtx)
	}
	actor.SetPosition(snapshot.X, snapshot.Y)
	actor.SetHealth(snapshot.Health)
	// 护盾与屏障属于战斗中的权威瞬时态，恢复时必须做覆盖式重建，
	// 否则同一玩家反复恢复快照时会把旧值残留到新状态里。
	actor.SetBarrier(snapshot.Barrier)
	actor.SetShield(snapshot.Shield)

	if err := r.inventory.ApplyStacks(snapshot.PlayerID, snapshot.Inventory); err != nil {
		return err
	}
	// 装备栏与个人仓库同样以整体快照为权威来源，并同步写回各自的服务级仓储，
	// 避免重启后聚合快照与服务仓储出现两套不一致的数据。
	if err := r.equipment.RestoreSnapshot(snapshot.PlayerID, snapshot.Equipment); err != nil {
		return err
	}
	if err := r.warehouse.RestoreSnapshot(snapshot.PlayerID, snapshot.Warehouse); err != nil {
		return err
	}
	for statID, value := range snapshot.Stats {
		if err := r.stats.Set(snapshot.PlayerID, statID, value); err != nil {
			return err
		}
	}
	// 货币以快照为权威做覆盖式恢复：重复恢复同一份快照不能累加余额，
	// 快照里没有的币种也要清零，避免上一轮会话数据残留。
	if err := r.economy.RestoreSnapshot(snapshot.PlayerID, snapshot.Currencies); err != nil {
		return err
	}
	if err := r.restoreCombatStateSnapshot(snapshot.PlayerID, snapshot.Combat); err != nil {
		return err
	}
	r.setPlayerSnapshotVersion(snapshot.PlayerID, snapshot.Version)
	return nil
}

func (r *Runtime) tryLoadPlayerSnapshot(playerID string) (PlayerSnapshot, bool, error) {
	repo := r.PlayerSnapshotRepository()
	if repo == nil || playerID == "" {
		return PlayerSnapshot{}, false, nil
	}

	snapshot, err := repo.Load(playerID)
	if err != nil {
		return PlayerSnapshot{}, false, err
	}
	if snapshot.PlayerID == "" || snapshot.ZoneID == "" || snapshot.SceneID == "" {
		return PlayerSnapshot{}, false, nil
	}
	if r.world.Scene(snapshot.ZoneID, snapshot.SceneID) == nil {
		return PlayerSnapshot{}, false, nil
	}
	if err := r.RestorePlayerSnapshot(snapshot); err != nil {
		return PlayerSnapshot{}, false, err
	}
	return snapshot, true, nil
}

func (r *Runtime) savePlayerSnapshot(playerID string) error {
	request, ok, err := r.buildPlayerSnapshotSaveRequest(playerID, false)
	if err != nil || !ok {
		return err
	}
	asyncRequest := clonePlayerSnapshotSaveRequest(request)
	asyncRequest.TriggeredByAsync = true
	if r.enqueueAsyncPlayerSnapshotSave(asyncRequest) {
		return nil
	}
	if err := r.savePlayerSnapshotRequestNow(request); err != nil {
		return joinErrors(err, r.recordPlayerSnapshotCompensationTask(request, err))
	}
	return nil
}

func (r *Runtime) buildPlayerSnapshotSaveRequest(playerID string, triggeredByAsync bool) (PlayerSnapshotSaveRequest, bool, error) {
	repo := r.PlayerSnapshotRepository()
	if repo == nil || playerID == "" {
		return PlayerSnapshotSaveRequest{}, false, nil
	}

	snapshot, err := r.BuildPlayerSnapshot(playerID)
	if err != nil {
		return PlayerSnapshotSaveRequest{}, false, err
	}
	request := PlayerSnapshotSaveRequest{
		PlayerID:         playerID,
		Snapshot:         snapshot,
		ExpectedVersion:  r.playerSnapshotVersion(playerID),
		TriggeredByAsync: triggeredByAsync,
	}
	request.Snapshot.Version = request.ExpectedVersion
	return request, true, nil
}

func (r *Runtime) savePlayerSnapshotRequestNow(request PlayerSnapshotSaveRequest) error {
	repo := r.PlayerSnapshotRepository()
	if repo == nil || request.PlayerID == "" {
		return nil
	}
	saved, err := r.savePlayerSnapshotWithCoordinator(context.Background(), repo, request)
	if err != nil {
		return err
	}
	if saved.Version > 0 {
		r.setPlayerSnapshotVersion(request.PlayerID, saved.Version)
	}
	return nil
}

func (r *Runtime) saveAllPlayerSnapshots() error {
	var firstErr error
	for _, playerCtx := range r.gateway.Players() {
		if playerCtx == nil {
			continue
		}
		if r.asyncSnapshotSaveQueue != nil && playerCtx.Connection() == nil {
			continue
		}
		if err := r.savePlayerSnapshot(playerCtx.ID()); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (r *Runtime) playerSnapshotVersion(playerID string) uint64 {
	if playerID == "" {
		return 0
	}
	value, ok := r.playerSnapshotVersions.Load(playerID)
	if !ok {
		return 0
	}
	version, ok := value.(uint64)
	if !ok {
		return 0
	}
	return version
}

func (r *Runtime) setPlayerSnapshotVersion(playerID string, version uint64) {
	if playerID == "" {
		return
	}
	r.playerSnapshotVersions.Store(playerID, version)
}

func (r *Runtime) savePlayerSnapshotWithCoordinator(ctx context.Context, repo PlayerSnapshotRepository, request PlayerSnapshotSaveRequest) (PlayerSnapshot, error) {
	coordinator := r.PlayerSnapshotSaveCoordinator()
	if coordinator != nil {
		return coordinator.SavePlayerSnapshot(ctx, repo, request)
	}
	return savePlayerSnapshotToRepositoryWithTransaction(repo, request)
}

func savePlayerSnapshotToRepository(repo PlayerSnapshotRepository, request PlayerSnapshotSaveRequest) (PlayerSnapshot, error) {
	if repo == nil {
		return PlayerSnapshot{}, nil
	}
	if versionedRepo, ok := repo.(VersionedPlayerSnapshotRepository); ok {
		return versionedRepo.SaveVersioned(request.PlayerID, request.Snapshot, request.ExpectedVersion)
	}
	if err := repo.Save(request.PlayerID, request.Snapshot); err != nil {
		return PlayerSnapshot{}, err
	}
	return request.Snapshot, nil
}

func savePlayerSnapshotToRepositoryWithTransaction(repo PlayerSnapshotRepository, request PlayerSnapshotSaveRequest) (PlayerSnapshot, error) {
	if repo == nil {
		return PlayerSnapshot{}, nil
	}
	txRepo, ok := repo.(TransactionalPlayerSnapshotRepository)
	if !ok {
		return savePlayerSnapshotToRepository(repo, request)
	}

	var saved PlayerSnapshot
	err := txRepo.WithinPlayerSnapshotTx(func(inner PlayerSnapshotRepository) error {
		var err error
		saved, err = savePlayerSnapshotToRepository(inner, request)
		return err
	})
	if err != nil {
		return PlayerSnapshot{}, err
	}
	return saved, nil
}
