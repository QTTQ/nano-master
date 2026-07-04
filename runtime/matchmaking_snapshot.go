package runtime

import (
	"time"

	"github.com/QTTQ/nano-masterai/matchmaking"
)

// MatchmakingRepository 定义匹配运行时快照的仓储替换点。
// 它负责保存排队票据、实例元数据以及待确认匹配这类尚未完全落地的运行时状态。
type MatchmakingRepository interface {
	LoadMatchmakingSnapshot() (MatchmakingRuntimeSnapshot, error)
	SaveMatchmakingSnapshot(snapshot MatchmakingRuntimeSnapshot) error
}

// PendingMatchConfirmationSnapshot 表示一条待确认匹配的可恢复快照。
type PendingMatchConfirmationSnapshot struct {
	Instance           matchmaking.Instance `json:"instance"`
	ConfirmedPlayerIDs []string             `json:"confirmedPlayerIds,omitempty"`
	DeadlineAt         time.Time            `json:"deadlineAt"`
}

// MatchmakingRuntimeSnapshot 表示匹配运行时当前的完整快照。
// 它由服务层元数据快照和运行时确认态快照两部分组成。
type MatchmakingRuntimeSnapshot struct {
	Service              matchmaking.RepositorySnapshot     `json:"service"`
	PendingConfirmations []PendingMatchConfirmationSnapshot `json:"pendingConfirmations,omitempty"`
}

// ExportMatchmakingRuntimeSnapshot 导出当前匹配运行时快照。
func (r *Runtime) ExportMatchmakingRuntimeSnapshot() MatchmakingRuntimeSnapshot {
	serviceSnapshot := r.matchmaking.ExportSnapshot()

	r.pendingMatchConfirmMu.Lock()
	defer r.pendingMatchConfirmMu.Unlock()

	pending := make([]PendingMatchConfirmationSnapshot, 0, len(r.pendingMatchConfirmations))
	for _, entry := range r.pendingMatchConfirmations {
		if entry == nil {
			continue
		}
		pending = append(pending, PendingMatchConfirmationSnapshot{
			Instance:           entry.instance,
			ConfirmedPlayerIDs: append([]string(nil), entry.confirmedPlayerIDs...),
			DeadlineAt:         entry.deadlineAt,
		})
	}
	return MatchmakingRuntimeSnapshot{
		Service:              serviceSnapshot,
		PendingConfirmations: pending,
	}
}

// ImportMatchmakingRuntimeSnapshot 用已保存的匹配运行时快照覆盖当前内存状态。
func (r *Runtime) ImportMatchmakingRuntimeSnapshot(snapshot MatchmakingRuntimeSnapshot) error {
	if err := r.matchmaking.ImportSnapshot(snapshot.Service); err != nil {
		return err
	}

	r.pendingMatchConfirmMu.Lock()
	defer r.pendingMatchConfirmMu.Unlock()

	r.pendingMatchConfirmations = map[string]*pendingMatchConfirmation{}
	for _, item := range snapshot.PendingConfirmations {
		instance := item.Instance
		r.pendingMatchConfirmations[instance.ID] = &pendingMatchConfirmation{
			instance:           instance,
			deadlineAt:         item.DeadlineAt,
			confirmedPlayerIDs: append([]string(nil), item.ConfirmedPlayerIDs...),
		}
	}
	return nil
}

// SetMatchmakingRepository 设置匹配运行时快照仓储。
func (r *Runtime) SetMatchmakingRepository(repo MatchmakingRepository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.matchmakingRepository = repo
}

// MatchmakingRepository 返回当前运行时使用的匹配快照仓储。
func (r *Runtime) MatchmakingRepository() MatchmakingRepository {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchmakingRepository
}

func (r *Runtime) restoreMatchmakingState() error {
	repo := r.MatchmakingRepository()
	if repo == nil {
		return nil
	}
	snapshot, err := repo.LoadMatchmakingSnapshot()
	if err != nil {
		return err
	}
	if len(snapshot.Service.Queues) == 0 && len(snapshot.Service.Instances) == 0 && len(snapshot.PendingConfirmations) == 0 {
		return nil
	}
	return r.ImportMatchmakingRuntimeSnapshot(snapshot)
}

func (r *Runtime) saveMatchmakingState() error {
	repo := r.MatchmakingRepository()
	if repo == nil {
		return nil
	}
	return repo.SaveMatchmakingSnapshot(r.ExportMatchmakingRuntimeSnapshot())
}
