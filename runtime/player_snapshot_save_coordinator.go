package runtime

import (
	"context"
	"errors"
)

// StagedPlayerSnapshotSaveCoordinator 提供一个最小可替换的分阶段保存编排器。
// 它通过 prepare -> 权威快照保存 -> commit 的顺序，把外部系统接到玩家落盘流程上；
// 一旦 prepare 或权威保存失败，会按逆序回滚已准备好的阶段。
type StagedPlayerSnapshotSaveCoordinator struct {
	stages []PlayerSnapshotSaveStage
}

// NewStagedPlayerSnapshotSaveCoordinator 创建一个分阶段玩家快照保存编排器。
func NewStagedPlayerSnapshotSaveCoordinator(stages ...PlayerSnapshotSaveStage) *StagedPlayerSnapshotSaveCoordinator {
	copied := make([]PlayerSnapshotSaveStage, 0, len(stages))
	for _, stage := range stages {
		if stage == nil {
			continue
		}
		copied = append(copied, stage)
	}
	return &StagedPlayerSnapshotSaveCoordinator{stages: copied}
}

// SavePlayerSnapshot 按既定阶段执行一次玩家快照保存。
func (c *StagedPlayerSnapshotSaveCoordinator) SavePlayerSnapshot(ctx context.Context, repo PlayerSnapshotRepository, request PlayerSnapshotSaveRequest) (PlayerSnapshot, error) {
	if c == nil || len(c.stages) == 0 {
		return savePlayerSnapshotToRepository(repo, request)
	}

	prepared := make([]PlayerSnapshotSaveStage, 0, len(c.stages))
	for _, stage := range c.stages {
		if err := stage.PreparePlayerSnapshotSave(ctx, request); err != nil {
			return PlayerSnapshot{}, joinErrors(err, c.rollbackPrepared(ctx, prepared, request))
		}
		prepared = append(prepared, stage)
	}

	saved, err := savePlayerSnapshotToRepositoryWithTransaction(repo, request)
	if err != nil {
		return PlayerSnapshot{}, joinErrors(err, c.rollbackPrepared(ctx, prepared, request))
	}

	result := PlayerSnapshotSaveResult{
		Request:       request,
		SavedSnapshot: saved,
	}
	for _, stage := range prepared {
		if err := stage.CommitPlayerSnapshotSave(ctx, result); err != nil {
			return PlayerSnapshot{}, err
		}
	}
	return saved, nil
}

func (c *StagedPlayerSnapshotSaveCoordinator) rollbackPrepared(ctx context.Context, prepared []PlayerSnapshotSaveStage, request PlayerSnapshotSaveRequest) error {
	var firstErr error
	for i := len(prepared) - 1; i >= 0; i-- {
		if err := prepared[i].RollbackPlayerSnapshotSave(ctx, request); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func joinErrors(current error, next error) error {
	if current == nil {
		return next
	}
	if next == nil {
		return current
	}
	return errors.Join(current, next)
}
