package runtime

import (
	"context"
	"errors"

	"github.com/QTTQ/nano-masterai/connection"
)

var (
	// ErrConnectionConflictRejected 表示新的连接请求被顶号策略拒绝。
	ErrConnectionConflictRejected = errors.New("connection conflict rejected")
)

// ConflictDecision 表示顶号策略对同账号重复接入的处理结果。
type ConflictDecision string

const (
	// ConflictDecisionReplace 表示替换旧连接。
	ConflictDecisionReplace ConflictDecision = "replace"
	// ConflictDecisionReject 表示拒绝新连接。
	ConflictDecisionReject ConflictDecision = "reject"
)

// ConnectionConflict 描述一次同玩家重复接入的上下文。
type ConnectionConflict struct {
	PlayerID     string
	CurrentConn  connection.Connection
	IncomingConn connection.Connection
}

// ConflictPolicy 定义同玩家重复接入时的决策接口。
// 业务方可以用它实现替换旧连接、拒绝新连接或更复杂的风控策略。
type ConflictPolicy interface {
	Resolve(ctx context.Context, conflict ConnectionConflict) (ConflictDecision, error)
}

// ReplaceConnectionPolicy 表示默认的顶号策略。
// 新连接到达时会替换旧连接，让玩家始终保留最后一次接入。
type ReplaceConnectionPolicy struct{}

// Resolve 返回替换旧连接的决策。
func (ReplaceConnectionPolicy) Resolve(context.Context, ConnectionConflict) (ConflictDecision, error) {
	return ConflictDecisionReplace, nil
}

// RejectNewConnectionPolicy 表示拒绝新连接的策略。
// 当前在线连接会被保留，新的连接请求直接失败。
type RejectNewConnectionPolicy struct{}

// Resolve 返回拒绝新连接的决策。
func (RejectNewConnectionPolicy) Resolve(context.Context, ConnectionConflict) (ConflictDecision, error) {
	return ConflictDecisionReject, nil
}
