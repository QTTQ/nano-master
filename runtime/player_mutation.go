package runtime

import "github.com/QTTQ/nano-masterai/economy"

// AchievementProgress 表示一次成就进度推进请求。
type AchievementProgress struct {
	// AchievementID 表示本次推进命中的成就 ID。
	AchievementID string
	// Delta 表示本次要增加的进度值。
	Delta int
	// Target 表示本次推进希望对齐的目标值，允许业务直接透传目标档位。
	Target int
}

// PlayerMutation 表示一次面向玩家聚合的跨服务写入请求。
// 业务层可以用它把奖励、属性、任务、成就等常见修改收口成一次运行时调用。
type PlayerMutation struct {
	// Reward 表示本次要直接发放给玩家的货币与物品奖励。
	Reward economy.Reward
	// StatDeltas 表示属性增量修改集合，键为属性 ID，值为本次增减量。
	StatDeltas map[string]int
	// QuestProgress 表示任务推进集合，键为任务 ID，值为推进量。
	QuestProgress map[string]int
	// AchievementProgress 表示本次要提交的成就推进列表。
	AchievementProgress []AchievementProgress
}

// ApplyPlayerMutation 统一执行一次玩家聚合写入。
// 当前版本先提供顺序化骨架，后续可以继续扩展回滚、事务和版本控制。
func (r *Runtime) ApplyPlayerMutation(playerID string, mutation PlayerMutation) error {
	if playerID == "" {
		return nil
	}

	if len(mutation.Reward.Currencies) > 0 || len(mutation.Reward.Items) > 0 {
		if err := r.economy.ApplyReward(playerID, mutation.Reward); err != nil {
			return err
		}
	}

	for statID, delta := range mutation.StatDeltas {
		if statID == "" || delta == 0 {
			continue
		}
		if _, err := r.stats.Adjust(playerID, statID, 0, delta); err != nil {
			return err
		}
	}

	for questID, delta := range mutation.QuestProgress {
		if questID == "" || delta == 0 {
			continue
		}
		if _, err := r.quests.Advance(playerID, questID, delta); err != nil {
			return err
		}
	}

	for _, progress := range mutation.AchievementProgress {
		if progress.AchievementID == "" || progress.Delta == 0 {
			continue
		}
		if _, err := r.achievements.Track(playerID, progress.AchievementID, progress.Delta, progress.Target); err != nil {
			return err
		}
	}

	return nil
}
