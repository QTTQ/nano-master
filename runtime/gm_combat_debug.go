package runtime

import (
	"context"
	"errors"
	"strconv"

	"github.com/QTTQ/nano-masterai/gm"
)

const (
	// CombatDebugGMCommandPlayerState 表示读取单个玩家当前战斗快照的 GM 指令名。
	CombatDebugGMCommandPlayerState = "combat.player_state"
	// CombatDebugGMCommandSceneSummary 表示读取单个场景最近战斗摘要的 GM 指令名。
	CombatDebugGMCommandSceneSummary = "combat.scene_summary"
)

// RegisterCombatDebugGMCommands 注册最小可用的战斗调试 GM 指令集。
// 这组命令只暴露“看玩家当前战斗态”和“看场景最近战斗摘要”两个高频入口，避免 GM 能力继续膨胀成平台。
func (r *Runtime) RegisterCombatDebugGMCommands() error {
	if r == nil || r.gm == nil {
		return errors.New("gm service is not available")
	}
	if err := r.gm.Register(CombatDebugGMCommandPlayerState, func(_ context.Context, req gm.Request) (gm.Result, error) {
		playerID := req.Args["playerId"]
		if playerID == "" {
			return gm.Result{}, errors.New("playerId is required")
		}
		snapshot := r.BuildCombatStateSnapshot(playerID)
		return gm.Result{
			Message: "ok",
			Payload: snapshot,
		}, nil
	}); err != nil {
		return err
	}
	if err := r.gm.Register(CombatDebugGMCommandSceneSummary, func(_ context.Context, req gm.Request) (gm.Result, error) {
		zoneID := req.Args["zoneId"]
		sceneID := req.Args["sceneId"]
		if zoneID == "" || sceneID == "" {
			return gm.Result{}, errors.New("zoneId and sceneId are required")
		}
		limit := 0
		if raw := req.Args["limit"]; raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				return gm.Result{}, err
			}
			limit = parsed
		}
		summary, err := r.SceneCombatSummary(zoneID, sceneID, limit)
		if err != nil {
			return gm.Result{}, err
		}
		return gm.Result{
			Message: "ok",
			Payload: summary,
		}, nil
	}); err != nil {
		return err
	}
	return nil
}
