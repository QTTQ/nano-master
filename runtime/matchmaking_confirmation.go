package runtime

import (
	"errors"
	"slices"
	"time"

	"github.com/QTTQ/nano-masterai/matchmaking"
)

type pendingMatchConfirmation struct {
	instance           matchmaking.Instance
	deadlineAt         time.Time
	confirmedPlayerIDs []string
}

// MatchmakeWithConfirmation 从匹配队列中挑出一组玩家，但不会立刻迁图。
// 它先进入“等待玩家确认”的轻量状态，适合竞技场或副本入场前的 ready-check 流程。
func (r *Runtime) MatchmakeWithConfirmation(queueID string, profile matchmaking.MatchProfile) (matchmaking.Instance, bool, error) {
	instance, matched, err := r.matchmaking.Match(queueID, profile)
	if err != nil || !matched {
		return instance, matched, err
	}

	timeout := r.matchConfirmationTimeoutValue()
	if timeout <= 0 {
		provisioned, err := r.provisionInstance(instance)
		if err != nil {
			r.cleanupProvisioningFailure(instance)
			return matchmaking.Instance{}, false, err
		}
		if err := r.broadcastMatchedInstance(provisioned); err != nil {
			return matchmaking.Instance{}, false, err
		}
		if err := r.saveMatchmakingState(); err != nil {
			return matchmaking.Instance{}, false, err
		}
		return provisioned, true, nil
	}

	pending := &pendingMatchConfirmation{
		instance:   instance,
		deadlineAt: time.Now().Add(timeout),
	}
	r.pendingMatchConfirmMu.Lock()
	r.pendingMatchConfirmations[instance.ID] = pending
	r.pendingMatchConfirmMu.Unlock()

	if _, err := r.broadcastMatchmakingUpdate(instance.PlayerIDs, MatchmakingUpdatePayload{
		Action:     MatchmakingUpdateActionConfirmationRequested,
		QueueID:    instance.QueueID,
		Instance:   &instance,
		DeadlineAt: pending.deadlineAt,
	}); err != nil {
		return matchmaking.Instance{}, false, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Instance{}, false, err
	}
	return instance, true, nil
}

// ConfirmMatchEntry 确认一个玩家接受本次匹配结果。
// 当实例内所有玩家都确认后，运行时才真正创建场景并迁入玩家。
func (r *Runtime) ConfirmMatchEntry(playerID, instanceID string) (matchmaking.Instance, bool, error) {
	if playerID == "" || instanceID == "" {
		return matchmaking.Instance{}, false, matchmaking.ErrInstanceNotFound
	}

	r.pendingMatchConfirmMu.Lock()
	pending := r.pendingMatchConfirmations[instanceID]
	if pending == nil {
		r.pendingMatchConfirmMu.Unlock()
		return matchmaking.Instance{}, false, matchmaking.ErrInstanceNotFound
	}
	if !slices.Contains(pending.instance.PlayerIDs, playerID) {
		r.pendingMatchConfirmMu.Unlock()
		return matchmaking.Instance{}, false, errors.New("player is not part of pending match confirmation")
	}
	if !slices.Contains(pending.confirmedPlayerIDs, playerID) {
		pending.confirmedPlayerIDs = append(pending.confirmedPlayerIDs, playerID)
	}
	instance := pending.instance
	confirmedPlayerIDs := append([]string(nil), pending.confirmedPlayerIDs...)
	ready := len(confirmedPlayerIDs) == len(instance.PlayerIDs)
	if ready {
		delete(r.pendingMatchConfirmations, instanceID)
	}
	r.pendingMatchConfirmMu.Unlock()

	if _, err := r.broadcastMatchmakingUpdate(instance.PlayerIDs, MatchmakingUpdatePayload{
		Action:             MatchmakingUpdateActionConfirmationProgress,
		QueueID:            instance.QueueID,
		Instance:           &instance,
		ActorPlayerID:      playerID,
		ConfirmedPlayerIDs: confirmedPlayerIDs,
	}); err != nil {
		return matchmaking.Instance{}, false, err
	}

	if !ready {
		if err := r.saveMatchmakingState(); err != nil {
			return matchmaking.Instance{}, false, err
		}
		return instance, false, nil
	}

	provisioned, err := r.provisionInstance(instance)
	if err != nil {
		r.cleanupProvisioningFailure(instance)
		return matchmaking.Instance{}, false, err
	}
	if err := r.broadcastMatchedInstance(provisioned); err != nil {
		return matchmaking.Instance{}, false, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Instance{}, false, err
	}
	return provisioned, true, nil
}

// RejectMatchEntry 拒绝当前匹配结果，并按需把原整票重新排回原队列。
// 这里采用“整票回队列”而不是拆人重组，目的是保持默认语义简单稳定，适合 MMO 队伍匹配主线。
func (r *Runtime) RejectMatchEntry(playerID, instanceID string, requeue bool) (matchmaking.Ticket, bool, error) {
	if playerID == "" || instanceID == "" {
		return matchmaking.Ticket{}, false, matchmaking.ErrInstanceNotFound
	}

	r.pendingMatchConfirmMu.Lock()
	pending := r.pendingMatchConfirmations[instanceID]
	if pending == nil {
		r.pendingMatchConfirmMu.Unlock()
		return matchmaking.Ticket{}, false, matchmaking.ErrInstanceNotFound
	}
	if !slices.Contains(pending.instance.PlayerIDs, playerID) {
		r.pendingMatchConfirmMu.Unlock()
		return matchmaking.Ticket{}, false, errors.New("player is not part of pending match confirmation")
	}
	instance := pending.instance
	confirmedPlayerIDs := append([]string(nil), pending.confirmedPlayerIDs...)
	delete(r.pendingMatchConfirmations, instanceID)
	r.pendingMatchConfirmMu.Unlock()

	_ = r.matchmaking.RemoveInstance(instance.ID)
	if _, err := r.broadcastMatchmakingUpdate(instance.PlayerIDs, MatchmakingUpdatePayload{
		Action:             MatchmakingUpdateActionConfirmationRejected,
		QueueID:            instance.QueueID,
		Instance:           &instance,
		ActorPlayerID:      playerID,
		ConfirmedPlayerIDs: confirmedPlayerIDs,
	}); err != nil {
		return matchmaking.Ticket{}, false, err
	}
	if !requeue {
		if err := r.saveMatchmakingState(); err != nil {
			return matchmaking.Ticket{}, false, err
		}
		return matchmaking.Ticket{}, false, nil
	}

	queueID := instance.QueueID
	if enabled, fallbackQueueID := r.matchConfirmationRejectRequeuePolicy(); enabled && fallbackQueueID != "" {
		queueID = fallbackQueueID
	}
	ticket, err := r.QueueMatch(queueID, instance.PlayerIDs...)
	if err != nil {
		return matchmaking.Ticket{}, false, err
	}
	if _, err := r.broadcastMatchmakingUpdate(ticket.PlayerIDs, MatchmakingUpdatePayload{
		Action:        MatchmakingUpdateActionRequeued,
		QueueID:       ticket.QueueID,
		Ticket:        &ticket,
		ActorPlayerID: playerID,
	}); err != nil {
		return matchmaking.Ticket{}, false, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Ticket{}, false, err
	}
	return ticket, true, nil
}

func (r *Runtime) expirePendingMatchConfirmations(now time.Time) ([]matchmaking.Instance, error) {
	expired := make([]pendingMatchConfirmation, 0)
	requeueOnTimeout, fallbackQueueID := r.matchConfirmationTimeoutRequeuePolicy()

	r.pendingMatchConfirmMu.Lock()
	for instanceID, pending := range r.pendingMatchConfirmations {
		if pending == nil || now.Before(pending.deadlineAt) {
			continue
		}
		expired = append(expired, *pending)
		delete(r.pendingMatchConfirmations, instanceID)
	}
	r.pendingMatchConfirmMu.Unlock()

	if len(expired) == 0 {
		return nil, nil
	}

	out := make([]matchmaking.Instance, 0, len(expired))
	for _, pending := range expired {
		_ = r.matchmaking.RemoveInstance(pending.instance.ID)
		instance := pending.instance
		out = append(out, instance)
		if _, err := r.broadcastMatchmakingUpdate(instance.PlayerIDs, MatchmakingUpdatePayload{
			Action:             MatchmakingUpdateActionConfirmationTimedOut,
			QueueID:            instance.QueueID,
			Instance:           &instance,
			ConfirmedPlayerIDs: append([]string(nil), pending.confirmedPlayerIDs...),
		}); err != nil {
			return nil, err
		}
		if requeueOnTimeout {
			queueID := instance.QueueID
			if fallbackQueueID != "" {
				queueID = fallbackQueueID
			}
			if queueID != "" {
				ticket, err := r.matchmaking.Enqueue(queueID, instance.PlayerIDs)
				if err != nil {
					return nil, err
				}
				if _, err := r.broadcastMatchmakingUpdate(ticket.PlayerIDs, MatchmakingUpdatePayload{
					Action:  MatchmakingUpdateActionRequeued,
					QueueID: ticket.QueueID,
					Ticket:  &ticket,
				}); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(expired) > 0 {
		if err := r.saveMatchmakingState(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Runtime) matchConfirmationTimeoutValue() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchConfirmationTimeout
}
