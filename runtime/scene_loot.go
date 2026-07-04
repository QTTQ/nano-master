package runtime

import (
	"errors"
	"fmt"
	"time"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/loot"
	"github.com/QTTQ/nano-masterai/mail"
)

var (
	// ErrSceneLootDropNotFound 表示指定掉落不存在。
	ErrSceneLootDropNotFound = errors.New("scene loot drop not found")
	// ErrSceneLootPickupNotAllowed 表示当前玩家不满足该掉落的拾取条件。
	ErrSceneLootPickupNotAllowed = errors.New("scene loot pickup is not allowed")
	// ErrSceneLootDropUnavailable 表示该掉落已被拾取或已回收。
	ErrSceneLootDropUnavailable = errors.New("scene loot drop is not available")
	// ErrSceneLootSceneMismatch 表示玩家不在该掉落所在场景，不能直接拾取。
	ErrSceneLootSceneMismatch = errors.New("scene loot drop is in another scene")
)

const defaultSceneLootTTL = 2 * time.Minute

// SceneLootRecoveryHandler 表示场景掉落过期后的补发挂点。
// 运行时本身不把补发规则写死，业务可以在这里接邮件、离线补偿或其他恢复策略。
type SceneLootRecoveryHandler interface {
	// RecoverSceneLoot 在场景掉落过期且未被拾取时执行统一补发或回收逻辑。
	// 这里故意只交付一份稳定的掉落快照，让邮件补发、离线补偿或审计都能复用同一条入口。
	RecoverSceneLoot(drop loot.SceneDrop) error
}

type mailSceneLootRecoveryHandler struct {
	runtime *Runtime
}

// SetSceneLootRecoveryHandler 设置场景掉落过期后的补发处理器。
func (r *Runtime) SetSceneLootRecoveryHandler(handler SceneLootRecoveryHandler) {
	r.sceneLootMu.Lock()
	defer r.sceneLootMu.Unlock()
	r.sceneLootRecovery = handler
}

// SceneLootRecoveryHandler 返回当前运行时持有的掉落补发处理器。
func (r *Runtime) SceneLootRecoveryHandler() SceneLootRecoveryHandler {
	r.sceneLootMu.RLock()
	defer r.sceneLootMu.RUnlock()
	return r.sceneLootRecovery
}

// UseMailSceneLootRecovery 启用默认的邮件补发策略。
// 当前默认行为是：货币直接补发到经济钱包，物品通过邮件附件投递给归属玩家。
func (r *Runtime) UseMailSceneLootRecovery() {
	r.SetSceneLootRecoveryHandler(mailSceneLootRecoveryHandler{runtime: r})
}

// SpawnSceneLoot 把一组掉落分配结果转成场景中的掉落实体，并广播给场景在线玩家。
// 这个入口让副本、野外和团战都能复用同一套掉落生命周期，而不必每次都直接发包。
func (r *Runtime) SpawnSceneLoot(zoneID, sceneID string, allocations []loot.Allocation, ttl time.Duration) ([]loot.SceneDrop, error) {
	if r.world.Scene(zoneID, sceneID) == nil {
		return nil, errors.New("scene not found")
	}
	if ttl <= 0 {
		ttl = defaultSceneLootTTL
	}

	now := time.Now()
	spawned := make([]loot.SceneDrop, 0, len(allocations))
	r.sceneLootMu.Lock()
	for _, allocation := range allocations {
		r.sceneLootSeq++
		drop := loot.SceneDrop{
			DropID:            fmt.Sprintf("drop-%d", r.sceneLootSeq),
			ZoneID:            zoneID,
			SceneID:           sceneID,
			OwnerPlayerID:     allocation.PlayerID,
			EligiblePlayerIDs: append([]string(nil), allocation.EligiblePlayerIDs...),
			Reward:            cloneRuntimeReward(allocation.Reward),
			Mode:              allocation.Mode,
			PickupRule:        allocation.PickupRule,
			Status:            loot.SceneDropStatusAvailable,
			SpawnedAt:         now,
			ExpiresAt:         now.Add(ttl),
		}
		r.sceneLootDrops[drop.DropID] = cloneSceneDrop(drop)
		spawned = append(spawned, cloneSceneDrop(drop))
	}
	r.sceneLootMu.Unlock()

	for _, drop := range spawned {
		if _, err := r.broadcast.Scene(zoneID, sceneID, "loot.spawned", drop); err != nil {
			return nil, err
		}
	}
	return cloneSceneDrops(spawned), nil
}

// SpawnInstanceSceneLoot 按实例当前结果直接生成场景掉落。
// 这个入口把“实例掉落表解析 + 场景掉落生成”收敛成一步，适合副本和团战结算直接复用。
func (r *Runtime) SpawnInstanceSceneLoot(instanceID, tableID string, override loot.Context, ttl time.Duration) ([]loot.SceneDrop, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return nil, errors.New("instance not found")
	}
	allocations, err := r.ResolveInstanceLootAllocations(instanceID, tableID, override)
	if err != nil {
		return nil, err
	}
	return r.SpawnSceneLoot(instance.ZoneID, instance.SceneID, allocations, ttl)
}

// PickupSceneLoot 让指定玩家拾取一个场景掉落。
// 运行时会校验归属和当前位置，并在拾取成功后统一完成奖励发放与广播。
func (r *Runtime) PickupSceneLoot(playerID, dropID string) (loot.SceneDrop, error) {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return loot.SceneDrop{}, errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()

	r.sceneLootMu.Lock()
	drop, ok := r.sceneLootDrops[dropID]
	if !ok {
		r.sceneLootMu.Unlock()
		return loot.SceneDrop{}, ErrSceneLootDropNotFound
	}
	if drop.Status != loot.SceneDropStatusAvailable {
		r.sceneLootMu.Unlock()
		return loot.SceneDrop{}, ErrSceneLootDropUnavailable
	}
	if drop.ZoneID != zoneID || drop.SceneID != sceneID {
		r.sceneLootMu.Unlock()
		return loot.SceneDrop{}, ErrSceneLootSceneMismatch
	}
	if !drop.CanPickup(playerID) {
		r.sceneLootMu.Unlock()
		return loot.SceneDrop{}, ErrSceneLootPickupNotAllowed
	}
	drop.Status = loot.SceneDropStatusPicked
	drop.PickedByPlayerID = playerID
	drop.PickedAt = time.Now()
	r.sceneLootDrops[dropID] = cloneSceneDrop(drop)
	r.sceneLootMu.Unlock()

	if err := r.economy.ApplyReward(playerID, drop.Reward); err != nil {
		return loot.SceneDrop{}, err
	}
	if _, err := r.broadcast.Scene(drop.ZoneID, drop.SceneID, "loot.picked", drop); err != nil {
		return loot.SceneDrop{}, err
	}
	return cloneSceneDrop(drop), nil
}

// CollectExpiredSceneLoot 回收所有已经过期的场景掉落。
// 回收后会走统一补发挂点，并向原场景在线玩家广播掉落失效事件。
func (r *Runtime) CollectExpiredSceneLoot(now time.Time) ([]loot.SceneDrop, error) {
	if now.IsZero() {
		now = time.Now()
	}

	r.sceneLootMu.Lock()
	expired := make([]loot.SceneDrop, 0)
	for dropID, drop := range r.sceneLootDrops {
		if drop.Status != loot.SceneDropStatusAvailable {
			continue
		}
		if drop.ExpiresAt.IsZero() || drop.ExpiresAt.After(now) {
			continue
		}
		drop.Status = loot.SceneDropStatusExpired
		drop.ExpiredAt = now
		r.sceneLootDrops[dropID] = cloneSceneDrop(drop)
		expired = append(expired, cloneSceneDrop(drop))
	}
	handler := r.sceneLootRecovery
	r.sceneLootMu.Unlock()

	for _, drop := range expired {
		if handler != nil {
			if err := handler.RecoverSceneLoot(cloneSceneDrop(drop)); err != nil {
				return nil, err
			}
		}
		if _, err := r.broadcast.Scene(drop.ZoneID, drop.SceneID, "loot.expired", drop); err != nil {
			return nil, err
		}
	}
	return cloneSceneDrops(expired), nil
}

func cloneSceneDrops(drops []loot.SceneDrop) []loot.SceneDrop {
	if len(drops) == 0 {
		return nil
	}
	out := make([]loot.SceneDrop, 0, len(drops))
	for _, drop := range drops {
		out = append(out, cloneSceneDrop(drop))
	}
	return out
}

func cloneSceneDrop(drop loot.SceneDrop) loot.SceneDrop {
	drop.EligiblePlayerIDs = append([]string(nil), drop.EligiblePlayerIDs...)
	drop.Reward = cloneRuntimeReward(drop.Reward)
	return drop
}

func cloneRuntimeReward(reward economy.Reward) economy.Reward {
	out := economy.Reward{
		Currencies: make([]economy.Currency, 0, len(reward.Currencies)),
		Items:      make([]inventory.ItemStack, 0, len(reward.Items)),
	}
	for _, currency := range reward.Currencies {
		out.Currencies = append(out.Currencies, currency)
	}
	for _, item := range reward.Items {
		out.Items = append(out.Items, item)
	}
	return out
}

// RecoverSceneLoot 用默认邮件补发策略处理过期场景掉落。
// 货币直接入账，物品则作为邮件附件投递给掉落归属玩家，保证离线或漏拾场景下奖励不丢失。
func (h mailSceneLootRecoveryHandler) RecoverSceneLoot(drop loot.SceneDrop) error {
	if h.runtime == nil || drop.OwnerPlayerID == "" {
		return nil
	}
	if len(drop.Reward.Currencies) > 0 {
		if err := h.runtime.economy.ApplyReward(drop.OwnerPlayerID, economy.Reward{
			Currencies: append([]economy.Currency(nil), drop.Reward.Currencies...),
		}); err != nil {
			return err
		}
	}
	if len(drop.Reward.Items) == 0 {
		return nil
	}
	_, err := h.runtime.mail.SendToPlayer(drop.OwnerPlayerID, mail.Message{
		Subject:     "场景掉落补发",
		Body:        fmt.Sprintf("掉落 %s 已超时，未拾取奖励已通过邮件补发。", drop.DropID),
		Attachments: append([]inventory.ItemStack(nil), drop.Reward.Items...),
	})
	return err
}
