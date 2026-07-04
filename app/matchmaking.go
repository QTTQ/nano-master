package app

import (
	"github.com/QTTQ/nano-masterai/matchmaking"
	rt "github.com/QTTQ/nano-masterai/runtime"
)

// SetMatchQueueGroup 为一个主匹配队列配置可共同撮合的兼容队列。
// 应用层保留这个薄封装，是为了让接入方只依赖 app/root API 就能完成常见匹配装配。
func (a *App) SetMatchQueueGroup(queueID string, compatibleQueueIDs ...string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetMatchQueueGroup(queueID, compatibleQueueIDs...)
}

// Matchmake 从指定匹配队列中拉起一个实例，并让命中的玩家进入新场景。
// 默认路径直接复用运行时的“匹配成功即落地”模型，适合大多数野队、副本和活动撮合流程。
func (a *App) Matchmake(queueID string, profile matchmaking.MatchProfile) (matchmaking.Instance, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Matchmake(queueID, profile)
}

// SetMatchConfirmationTimeoutRequeue 设置 ready-check 超时后的整票回流策略。
// 应用层直接暴露这个开关，方便游戏服用极少装配代码就接入“超时后回原队列/候补队列”的常见 MMO 体验。
func (a *App) SetMatchConfirmationTimeoutRequeue(enabled bool, fallbackQueueID string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetMatchConfirmationTimeoutRequeue(enabled, fallbackQueueID)
}

// SetMatchConfirmationRejectRequeue 设置玩家主动拒绝 ready-check 时的整票回流策略。
// 应用层暴露这个薄封装后，接入方无需理解运行时内部状态，也能直接配置“拒绝后回哪个队列”。
func (a *App) SetMatchConfirmationRejectRequeue(enabled bool, fallbackQueueID string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetMatchConfirmationRejectRequeue(enabled, fallbackQueueID)
}
