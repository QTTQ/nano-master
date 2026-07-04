package runtime

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/trade"
)

const (
	// CompensationTaskKindPlayerSnapshotSave 表示“玩家快照保存失败后的回放/补偿任务”。
	CompensationTaskKindPlayerSnapshotSave = "player_snapshot_save"
	// CompensationTaskKindTradeArchiveSave 表示“交易关闭归档保存失败后的回放/补偿任务”。
	CompensationTaskKindTradeArchiveSave = "trade_archive_save"
	// CompensationTaskKindClosedAuctionListingSave 表示“拍卖关闭结果保存失败后的回放/补偿任务”。
	CompensationTaskKindClosedAuctionListingSave = "closed_auction_listing_save"
	// CompensationTaskStatusPending 表示任务当前仍待回放。
	CompensationTaskStatusPending CompensationTaskStatus = "pending"
	// CompensationTaskStatusCompleted 表示任务已经成功完成。
	CompensationTaskStatusCompleted CompensationTaskStatus = "completed"
	// CompensationTargetKindPlayerSnapshot 表示补偿目标是玩家快照聚合。
	CompensationTargetKindPlayerSnapshot = "player_snapshot"
	// CompensationTargetKindTradeArchive 表示补偿目标是交易关闭归档。
	CompensationTargetKindTradeArchive = "trade_archive"
	// CompensationTargetKindClosedAuctionListing 表示补偿目标是拍卖关闭结果。
	CompensationTargetKindClosedAuctionListing = "closed_auction_listing"
)

var (
	// ErrCompensationTaskNotFound 表示补偿任务仓中不存在指定任务。
	ErrCompensationTaskNotFound = errors.New("compensation task not found")
)

// CompensationTaskStatus 表示补偿任务的当前状态。
type CompensationTaskStatus string

// CompensationTarget 描述一次补偿任务涉及的聚合目标。
// 这个结构用于表达“补偿的是哪个聚合、位于哪个分片”，方便后续扩展到交易、拍卖和奖励等模型。
type CompensationTarget struct {
	Kind    string
	ID      string
	ShardID string
}

// CompensationTask 表示一次待回放的补偿任务。
// 当前先让它承载玩家快照保存请求，后续其他系统也可以复用同一模型挂自己的请求体。
type CompensationTask struct {
	ID            string
	Kind          string
	PlayerID      string
	Targets       []CompensationTarget
	SnapshotSave  *PlayerSnapshotSaveRequest
	TradeArchive  *trade.ArchiveRecord
	ClosedListing *auction.Listing
	Attempt       int
	Status        CompensationTaskStatus
	LastError     string
	NextAttemptAt time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Metadata      map[string]string
}

// CompensationReplayResult 汇总一次批量回放的执行结果。
type CompensationReplayResult struct {
	Attempted int
	Succeeded int
	Failed    int
}

// CompensationTaskQuery 描述一次补偿任务筛选与批量治理请求。
// 它让外部系统可以按 shard、kind、status 聚焦任务，并通过 offset/limit 做最小窗口化查询。
type CompensationTaskQuery struct {
	ShardID string
	Kind    string
	Status  CompensationTaskStatus
	Offset  int
	Limit   int
}

// CompensationTaskStore 定义补偿任务仓储的最小接口。
// 运行时只依赖这个接口，从而允许业务接入数据库、消息队列或工作流系统。
type CompensationTaskStore interface {
	CreateCompensationTask(task CompensationTask) (CompensationTask, error)
	LoadCompensationTask(taskID string) (CompensationTask, bool)
	ListDueCompensationTasks(limit int, now time.Time) []CompensationTask
	QueryCompensationTasks(query CompensationTaskQuery) []CompensationTask
	MarkCompensationTaskCompleted(taskID string) error
	MarkCompensationTaskFailed(taskID string, lastError string, nextAttemptAt time.Time) error
}

// MemoryCompensationTaskStore 提供一个默认的内存补偿任务仓。
// 它适合单机调试、测试和本地样板，生产环境可以替换成真实持久化实现。
type MemoryCompensationTaskStore struct {
	mu     sync.Mutex
	nextID uint64
	order  []string
	tasks  map[string]CompensationTask
}

type playerSnapshotShardLocator interface {
	LocatePlayerSnapshotShard(playerID string) (string, error)
}

// NewMemoryCompensationTaskStore 创建一个内存补偿任务仓。
func NewMemoryCompensationTaskStore() *MemoryCompensationTaskStore {
	return &MemoryCompensationTaskStore{
		tasks: map[string]CompensationTask{},
	}
}

// CreateCompensationTask 创建一条新的补偿任务。
func (s *MemoryCompensationTaskStore) CreateCompensationTask(task CompensationTask) (CompensationTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if task.ID == "" {
		s.nextID++
		task.ID = fmt.Sprintf("comp-%d", s.nextID)
	}
	if task.Status == "" {
		task.Status = CompensationTaskStatusPending
	}
	if task.Attempt <= 0 {
		task.Attempt = 1
	}
	if task.NextAttemptAt.IsZero() {
		task.NextAttemptAt = now
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now

	if _, exists := s.tasks[task.ID]; !exists {
		s.order = append(s.order, task.ID)
	}
	stored := cloneCompensationTask(task)
	s.tasks[task.ID] = stored
	return cloneCompensationTask(stored), nil
}

// LoadCompensationTask 按任务 ID 读取一条补偿任务。
func (s *MemoryCompensationTaskStore) LoadCompensationTask(taskID string) (CompensationTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return CompensationTask{}, false
	}
	return cloneCompensationTask(task), true
}

// ListDueCompensationTasks 列出当前到期可重放的补偿任务。
func (s *MemoryCompensationTaskStore) ListDueCompensationTasks(limit int, now time.Time) []CompensationTask {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]CompensationTask, 0, len(s.order))
	for _, taskID := range s.order {
		task, ok := s.tasks[taskID]
		if !ok || task.Status == CompensationTaskStatusCompleted {
			continue
		}
		if !task.NextAttemptAt.IsZero() && task.NextAttemptAt.After(now) {
			continue
		}
		result = append(result, cloneCompensationTask(task))
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	return result
}

// QueryCompensationTasks 按条件筛选补偿任务。
// 这个入口用于后台治理、分片排查和批量回放前的任务聚焦，不会修改任务状态。
func (s *MemoryCompensationTaskStore) QueryCompensationTasks(query CompensationTaskQuery) []CompensationTask {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]CompensationTask, 0, len(s.order))
	skipped := 0
	for _, taskID := range s.order {
		task, ok := s.tasks[taskID]
		if !ok || !compensationTaskMatchesQuery(task, query) {
			continue
		}
		if skipped < normalizedCompensationTaskOffset(query.Offset) {
			skipped++
			continue
		}
		result = append(result, cloneCompensationTask(task))
		if query.Limit > 0 && len(result) >= query.Limit {
			break
		}
	}
	return result
}

// MarkCompensationTaskCompleted 把一条补偿任务标记为成功完成。
func (s *MemoryCompensationTaskStore) MarkCompensationTaskCompleted(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return ErrCompensationTaskNotFound
	}
	task.Status = CompensationTaskStatusCompleted
	task.UpdatedAt = time.Now()
	task.NextAttemptAt = time.Time{}
	s.tasks[taskID] = cloneCompensationTask(task)
	return nil
}

// MarkCompensationTaskFailed 记录一次补偿任务失败，并把任务重新留在待回放状态。
func (s *MemoryCompensationTaskStore) MarkCompensationTaskFailed(taskID string, lastError string, nextAttemptAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return ErrCompensationTaskNotFound
	}
	task.Status = CompensationTaskStatusPending
	task.Attempt++
	task.LastError = lastError
	task.UpdatedAt = time.Now()
	if nextAttemptAt.IsZero() {
		nextAttemptAt = task.UpdatedAt
	}
	task.NextAttemptAt = nextAttemptAt
	s.tasks[taskID] = cloneCompensationTask(task)
	return nil
}

// ReplayPendingCompensationTasks 让运行时批量回放当前到期的补偿任务。
// 当前默认支持玩家快照保存补偿，后续其他聚合可以继续复用这条统一入口。
func (r *Runtime) ReplayPendingCompensationTasks(ctx context.Context, limit int) (CompensationReplayResult, error) {
	store := r.CompensationTaskStore()
	repo := r.PlayerSnapshotRepository()
	if store == nil {
		return CompensationReplayResult{}, nil
	}

	tasks := store.ListDueCompensationTasks(limit, time.Now())
	var (
		result   CompensationReplayResult
		firstErr error
	)
	for _, task := range tasks {
		result.Attempted++

		err := r.replayCompensationTask(ctx, repo, task)
		if err != nil {
			result.Failed++
			firstErr = joinErrors(firstErr, err)
			firstErr = joinErrors(firstErr, store.MarkCompensationTaskFailed(task.ID, err.Error(), time.Now()))
			continue
		}

		result.Succeeded++
		firstErr = joinErrors(firstErr, store.MarkCompensationTaskCompleted(task.ID))
	}
	return result, firstErr
}

// QueryCompensationTasks 返回当前补偿任务仓中符合条件的任务窗口。
// 业务层可以直接用它按 shard、kind 和 status 查看待治理任务，而不必自己拿底层仓储做二次筛选。
func (r *Runtime) QueryCompensationTasks(query CompensationTaskQuery) []CompensationTask {
	store := r.CompensationTaskStore()
	if store == nil {
		return nil
	}
	return store.QueryCompensationTasks(query)
}

func (r *Runtime) replayCompensationTask(ctx context.Context, repo PlayerSnapshotRepository, task CompensationTask) error {
	switch task.Kind {
	case CompensationTaskKindPlayerSnapshotSave:
		if task.SnapshotSave == nil {
			return errors.New("compensation task snapshot save request is required")
		}
		saved, err := r.savePlayerSnapshotWithCoordinator(ctx, repo, *task.SnapshotSave)
		if err != nil {
			return err
		}
		if saved.PlayerID != "" && saved.Version > 0 {
			r.setPlayerSnapshotVersion(saved.PlayerID, saved.Version)
		}
		return nil
	case CompensationTaskKindTradeArchiveSave:
		if task.TradeArchive == nil {
			return errors.New("compensation task trade archive payload is required")
		}
		repo := r.TradeArchiveRepository()
		if repo == nil {
			return errors.New("trade archive repository is required")
		}
		return repo.SaveTradeArchive(*cloneTradeArchiveRecord(task.TradeArchive))
	case CompensationTaskKindClosedAuctionListingSave:
		if task.ClosedListing == nil {
			return errors.New("compensation task closed auction listing payload is required")
		}
		repo := r.ClosedAuctionListingRepository()
		if repo == nil {
			return errors.New("closed auction listing repository is required")
		}
		return repo.SaveClosedListing(*cloneClosedAuctionListing(task.ClosedListing))
	default:
		return fmt.Errorf("unsupported compensation task kind: %s", task.Kind)
	}
}

func (r *Runtime) recordPlayerSnapshotCompensationTask(request PlayerSnapshotSaveRequest, cause error) error {
	store := r.CompensationTaskStore()
	if store == nil {
		return nil
	}

	task := CompensationTask{
		Kind:         CompensationTaskKindPlayerSnapshotSave,
		PlayerID:     request.PlayerID,
		Targets:      buildPlayerSnapshotCompensationTargets(r.PlayerSnapshotRepository(), request),
		SnapshotSave: clonePlayerSnapshotSaveRequestPointer(request),
		Attempt:      1,
		Status:       CompensationTaskStatusPending,
		CreatedAt:    time.Now(),
		Metadata:     maps.Clone(request.CompensationMetadata),
	}
	if cause != nil {
		task.LastError = cause.Error()
	}
	_, err := store.CreateCompensationTask(task)
	return err
}

func (r *Runtime) recordTradeArchiveCompensationTask(record trade.ArchiveRecord, cause error) error {
	store := r.CompensationTaskStore()
	if store == nil {
		return nil
	}

	task := CompensationTask{
		Kind:         CompensationTaskKindTradeArchiveSave,
		Targets:      []CompensationTarget{{Kind: CompensationTargetKindTradeArchive, ID: record.SessionID}},
		TradeArchive: cloneTradeArchiveRecord(&record),
		Attempt:      1,
		Status:       CompensationTaskStatusPending,
		CreatedAt:    time.Now(),
	}
	if cause != nil {
		task.LastError = cause.Error()
	}
	_, err := store.CreateCompensationTask(task)
	return err
}

func (r *Runtime) recordClosedAuctionListingCompensationTask(listing auction.Listing, cause error) error {
	store := r.CompensationTaskStore()
	if store == nil {
		return nil
	}

	task := CompensationTask{
		Kind:          CompensationTaskKindClosedAuctionListingSave,
		PlayerID:      listing.SellerID,
		Targets:       buildClosedAuctionListingCompensationTargets(r.PlayerSnapshotRepository(), listing),
		ClosedListing: cloneClosedAuctionListing(&listing),
		Attempt:       1,
		Status:        CompensationTaskStatusPending,
		CreatedAt:     time.Now(),
	}
	if cause != nil {
		task.LastError = cause.Error()
	}
	_, err := store.CreateCompensationTask(task)
	return err
}

func buildPlayerSnapshotCompensationTargets(repo PlayerSnapshotRepository, request PlayerSnapshotSaveRequest) []CompensationTarget {
	targets := cloneCompensationTargets(request.CompensationTargets)
	if request.PlayerID == "" {
		return targets
	}

	shardID := ""
	if locator, ok := repo.(playerSnapshotShardLocator); ok {
		if resolved, err := locator.LocatePlayerSnapshotShard(request.PlayerID); err == nil {
			shardID = resolved
		}
	}

	for _, target := range targets {
		if target.Kind == CompensationTargetKindPlayerSnapshot && target.ID == request.PlayerID {
			return targets
		}
	}
	return append(targets, CompensationTarget{
		Kind:    CompensationTargetKindPlayerSnapshot,
		ID:      request.PlayerID,
		ShardID: shardID,
	})
}

func buildClosedAuctionListingCompensationTargets(repo PlayerSnapshotRepository, listing auction.Listing) []CompensationTarget {
	targets := []CompensationTarget{{
		Kind: CompensationTargetKindClosedAuctionListing,
		ID:   listing.ID,
	}}
	if listing.SellerID == "" {
		return targets
	}
	shardID := ""
	if locator, ok := repo.(playerSnapshotShardLocator); ok {
		if resolved, err := locator.LocatePlayerSnapshotShard(listing.SellerID); err == nil {
			shardID = resolved
		}
	}
	targets[0].ShardID = shardID
	return targets
}

func cloneCompensationTask(task CompensationTask) CompensationTask {
	task.Targets = cloneCompensationTargets(task.Targets)
	task.Metadata = maps.Clone(task.Metadata)
	task.SnapshotSave = clonePlayerSnapshotSaveRequestPointerValue(task.SnapshotSave)
	task.TradeArchive = cloneTradeArchiveRecord(task.TradeArchive)
	task.ClosedListing = cloneClosedAuctionListing(task.ClosedListing)
	return task
}

func cloneCompensationTargets(targets []CompensationTarget) []CompensationTarget {
	if len(targets) == 0 {
		return nil
	}
	cloned := make([]CompensationTarget, len(targets))
	copy(cloned, targets)
	return cloned
}

func compensationTaskMatchesQuery(task CompensationTask, query CompensationTaskQuery) bool {
	if query.Kind != "" && task.Kind != query.Kind {
		return false
	}
	if query.Status != "" && task.Status != query.Status {
		return false
	}
	if query.ShardID != "" && !compensationTaskTargetsContainShard(task.Targets, query.ShardID) {
		return false
	}
	return true
}

func compensationTaskTargetsContainShard(targets []CompensationTarget, shardID string) bool {
	for _, target := range targets {
		if target.ShardID == shardID {
			return true
		}
	}
	return false
}

func normalizedCompensationTaskOffset(offset int) int {
	if offset <= 0 {
		return 0
	}
	return offset
}

func cloneTradeArchiveRecord(record *trade.ArchiveRecord) *trade.ArchiveRecord {
	if record == nil {
		return nil
	}
	cloned := *record
	cloned.Rejection = cloneTradeRejectionReason(record.Rejection)
	cloned.Closure = cloneTradeClosureSnapshot(record.Closure)
	cloned.Settlement = cloneTradeSettlement(record.Settlement)
	cloned.AuditTags = append([]string(nil), record.AuditTags...)
	return &cloned
}

func cloneTradeSettlement(settlement *trade.Settlement) *trade.Settlement {
	if settlement == nil {
		return nil
	}
	cloned := *settlement
	cloned.LeftToRight = cloneTradeOffer(settlement.LeftToRight)
	cloned.RightToLeft = cloneTradeOffer(settlement.RightToLeft)
	return &cloned
}

func cloneTradeRejectionReason(reason *trade.RejectionReason) *trade.RejectionReason {
	if reason == nil {
		return nil
	}
	cloned := *reason
	return &cloned
}

func cloneTradeClosureSnapshot(snapshot *trade.ClosureSnapshot) *trade.ClosureSnapshot {
	if snapshot == nil {
		return nil
	}
	cloned := *snapshot
	cloned.LeftFrozen = cloneTradeOffer(snapshot.LeftFrozen)
	cloned.RightFrozen = cloneTradeOffer(snapshot.RightFrozen)
	return &cloned
}

func cloneTradeOffer(offer trade.Offer) trade.Offer {
	cloned := offer
	cloned.Items = append([]inventory.ItemStack(nil), offer.Items...)
	cloned.Currencies = append([]economy.Currency(nil), offer.Currencies...)
	return cloned
}

func cloneClosedAuctionListing(listing *auction.Listing) *auction.Listing {
	if listing == nil {
		return nil
	}
	cloned := *listing
	cloned.BidHistory = append([]auction.BidEntry(nil), listing.BidHistory...)
	cloned.SaleResult = cloneAuctionSaleResult(listing.SaleResult)
	cloned.AuditTags = append([]string(nil), listing.AuditTags...)
	return &cloned
}

func cloneAuctionSaleResult(result *auction.SaleResult) *auction.SaleResult {
	if result == nil {
		return nil
	}
	cloned := *result
	return &cloned
}

func clonePlayerSnapshotSaveRequestPointer(request PlayerSnapshotSaveRequest) *PlayerSnapshotSaveRequest {
	cloned := clonePlayerSnapshotSaveRequest(request)
	return &cloned
}

func clonePlayerSnapshotSaveRequestPointerValue(request *PlayerSnapshotSaveRequest) *PlayerSnapshotSaveRequest {
	if request == nil {
		return nil
	}
	cloned := clonePlayerSnapshotSaveRequest(*request)
	return &cloned
}

func clonePlayerSnapshotSaveRequest(request PlayerSnapshotSaveRequest) PlayerSnapshotSaveRequest {
	request.Snapshot = clonePlayerSnapshot(request.Snapshot)
	request.CompensationTargets = cloneCompensationTargets(request.CompensationTargets)
	request.CompensationMetadata = maps.Clone(request.CompensationMetadata)
	return request
}

func clonePlayerSnapshot(snapshot PlayerSnapshot) PlayerSnapshot {
	snapshot.Inventory = append([]inventory.ItemStack(nil), snapshot.Inventory...)
	snapshot.Stats = maps.Clone(snapshot.Stats)
	snapshot.Currencies = maps.Clone(snapshot.Currencies)
	snapshot.Combat = cloneCombatStateSnapshot(snapshot.Combat)
	return snapshot
}

func cloneCombatStateSnapshot(snapshot CombatStateSnapshot) CombatStateSnapshot {
	snapshot.Controls = append([]CombatControlSnapshot(nil), snapshot.Controls...)
	if snapshot.Casting != nil {
		snapshot.Casting = cloneSkillCastSnapshot(snapshot.Casting)
	}
	snapshot.SkillCooldownReadyAt = maps.Clone(snapshot.SkillCooldownReadyAt)
	if snapshot.LastTransition != nil {
		cloned := *snapshot.LastTransition
		snapshot.LastTransition = &cloned
	}
	return snapshot
}

func cloneSkillCastSnapshot(snapshot *SkillCastSnapshot) *SkillCastSnapshot {
	if snapshot == nil {
		return nil
	}
	cloned := *snapshot
	cloned.TargetIDs = append([]string(nil), snapshot.TargetIDs...)
	return &cloned
}
