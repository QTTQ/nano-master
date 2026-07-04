package runtime

import (
	"errors"
	"time"

	"github.com/QTTQ/nano-masterai/matchmaking"
	"github.com/QTTQ/nano-masterai/player"
)

const (
	// MatchmakingUpdateRoute 表示统一匹配生命周期广播路由。
	MatchmakingUpdateRoute = "matchmaking.updated"
	// MatchmakingUpdateActionQueued 表示一张新票据已经进入排队。
	MatchmakingUpdateActionQueued = "queued"
	// MatchmakingUpdateActionCancelled 表示一张排队票据已被主动取消。
	MatchmakingUpdateActionCancelled = "cancelled"
	// MatchmakingUpdateActionMatched 表示排队玩家已经命中并分配到实例。
	MatchmakingUpdateActionMatched = "matched"
	// MatchmakingUpdateActionTimedOut 表示排队票据因等待超时被系统移出队列。
	MatchmakingUpdateActionTimedOut = "timed_out"
	// MatchmakingUpdateActionConfirmationRequested 表示命中后的入场确认已经发起。
	MatchmakingUpdateActionConfirmationRequested = "confirmation_requested"
	// MatchmakingUpdateActionConfirmationProgress 表示已有玩家确认了当前入场结果。
	MatchmakingUpdateActionConfirmationProgress = "confirmation_progress"
	// MatchmakingUpdateActionConfirmationTimedOut 表示命中的入场确认因等待过久而失效。
	MatchmakingUpdateActionConfirmationTimedOut = "confirmation_timed_out"
	// MatchmakingUpdateActionConfirmationRejected 表示有玩家主动拒绝了当前入场确认。
	MatchmakingUpdateActionConfirmationRejected = "confirmation_rejected"
	// MatchmakingUpdateActionRequeued 表示原整票成员已被重新排回原队列。
	MatchmakingUpdateActionRequeued = "requeued"
)

// MatchmakingUpdatePayload 表示统一匹配生命周期广播载荷。
// 它把队列、票据和实例结果收敛到同一个模型里，方便客户端只订阅一条路由就处理排队状态变化。
type MatchmakingUpdatePayload struct {
	Action             string                `json:"action"`
	QueueID            string                `json:"queueId,omitempty"`
	Ticket             *matchmaking.Ticket   `json:"ticket,omitempty"`
	Instance           *matchmaking.Instance `json:"instance,omitempty"`
	ActorPlayerID      string                `json:"actorPlayerId,omitempty"`
	ConfirmedPlayerIDs []string              `json:"confirmedPlayerIds,omitempty"`
	DeadlineAt         time.Time             `json:"deadlineAt,omitempty"`
}

// QueueMatch 把单人或队伍加入指定匹配队列，并向在线成员广播统一匹配更新。
func (r *Runtime) QueueMatch(queueID string, playerIDs ...string) (matchmaking.Ticket, error) {
	ticket, err := r.matchmaking.Enqueue(queueID, playerIDs)
	if err != nil {
		return matchmaking.Ticket{}, err
	}
	_, err = r.broadcastMatchmakingUpdate(ticket.PlayerIDs, MatchmakingUpdatePayload{
		Action:        MatchmakingUpdateActionQueued,
		QueueID:       ticket.QueueID,
		Ticket:        &ticket,
		ActorPlayerID: firstPlayerID(ticket.PlayerIDs),
	})
	if err != nil {
		return matchmaking.Ticket{}, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Ticket{}, err
	}
	return ticket, nil
}

// QueuedMatch 返回指定玩家当前所在的排队票据。
func (r *Runtime) QueuedMatch(playerID string) (matchmaking.Ticket, bool) {
	return r.matchmaking.TicketOfPlayer(playerID)
}

// CancelMatch 取消指定玩家当前所在的排队票据，并向在线成员广播统一匹配更新。
func (r *Runtime) CancelMatch(playerID string) (matchmaking.Ticket, bool, error) {
	ticket, ok := r.matchmaking.CancelByPlayer(playerID)
	if !ok {
		return matchmaking.Ticket{}, false, nil
	}
	_, err := r.broadcastMatchmakingUpdate(ticket.PlayerIDs, MatchmakingUpdatePayload{
		Action:        MatchmakingUpdateActionCancelled,
		QueueID:       ticket.QueueID,
		Ticket:        &ticket,
		ActorPlayerID: playerID,
	})
	if err != nil {
		return matchmaking.Ticket{}, false, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Ticket{}, false, err
	}
	return ticket, true, nil
}

// ExpireQueuedMatches 清理等待超时的排队票据，并向在线成员广播统一匹配更新。
// 该方法适合由外部定时器、主循环或测试显式调用，不把清理节奏硬编码进框架内核。
func (r *Runtime) ExpireQueuedMatches(now time.Time, timeout time.Duration) ([]matchmaking.Ticket, error) {
	expired := r.matchmaking.ExpireTickets(now, timeout)
	for _, ticket := range expired {
		if _, err := r.broadcastMatchmakingUpdate(ticket.PlayerIDs, MatchmakingUpdatePayload{
			Action:  MatchmakingUpdateActionTimedOut,
			QueueID: ticket.QueueID,
			Ticket:  &ticket,
		}); err != nil {
			return nil, err
		}
	}
	if len(expired) > 0 {
		if err := r.saveMatchmakingState(); err != nil {
			return nil, err
		}
	}
	return expired, nil
}

func (r *Runtime) broadcastMatchedInstance(instance matchmaking.Instance) error {
	if len(instance.PlayerIDs) == 0 {
		return nil
	}
	_, err := r.broadcastMatchmakingUpdate(instance.PlayerIDs, MatchmakingUpdatePayload{
		Action:   MatchmakingUpdateActionMatched,
		QueueID:  instance.QueueID,
		Instance: &instance,
	})
	return err
}

func (r *Runtime) broadcastMatchmakingUpdate(playerIDs []string, payload MatchmakingUpdatePayload) (int, error) {
	if r == nil || r.broadcast == nil {
		return 0, errors.New("broadcast service is not available")
	}
	recipients := make([]*player.Context, 0, len(playerIDs))
	seen := make(map[string]struct{}, len(playerIDs))
	for _, playerID := range playerIDs {
		if playerID == "" {
			continue
		}
		if _, ok := seen[playerID]; ok {
			continue
		}
		seen[playerID] = struct{}{}
		if ctx := r.gateway.Player(playerID); ctx != nil {
			recipients = append(recipients, ctx)
		}
	}
	if len(recipients) == 0 {
		return 0, nil
	}
	return r.sendToPlayers(recipients, "broadcast", MatchmakingUpdateRoute, payload)
}

func firstPlayerID(playerIDs []string) string {
	for _, playerID := range playerIDs {
		if playerID != "" {
			return playerID
		}
	}
	return ""
}
