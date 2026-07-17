package world

import (
	"sync"

	"github.com/QTTQ/nano-master/player"
)

const defaultActorHealth = 100

// ActorSyncRevisions 描述 Actor 各同步字段组的修订号。
// 客户端或上层同步器可以按字段组比较修订号，只拉取真正变化过的部分。
type ActorSyncRevisions struct {
	Position   uint64
	Health     uint64
	Spawn      uint64
	Protection uint64
	Lifecycle  uint64
}

// SceneActor 是玩家或实体进入场景后的运行时投影。
// 它只保存场景内需要高频更新的数据，例如位置和临时战斗状态。
type SceneActor struct {
	id         string
	templateID string
	kind       ActorKind
	player     *player.Context
	mu         sync.RWMutex
	x          int
	y          int
	spawnX     int
	spawnY     int
	hp         int
	barrier    int
	shield     int
	maxHP      int
	alive      bool
	revs       ActorSyncRevisions
}

type sceneActorConfig struct {
	id         string
	templateID string
	kind       ActorKind
	player     *player.Context
	x          int
	y          int
	spawnX     int
	spawnY     int
	maxHP      int
	hp         int
	barrier    int
	shield     int
	alive      bool
}

func newSceneActor(cfg sceneActorConfig) *SceneActor {
	maxHP := cfg.maxHP
	if maxHP <= 0 {
		maxHP = defaultActorHealth
	}
	hp := cfg.hp
	if hp <= 0 && cfg.alive {
		hp = maxHP
	}
	if cfg.hp > maxHP {
		maxHP = cfg.hp
	}
	alive := cfg.alive
	if !alive || hp <= 0 {
		hp = 0
		alive = false
	}
	return &SceneActor{
		id:         cfg.id,
		templateID: cfg.templateID,
		kind:       cfg.kind,
		player:     cfg.player,
		x:          cfg.x,
		y:          cfg.y,
		spawnX:     cfg.spawnX,
		spawnY:     cfg.spawnY,
		hp:         hp,
		barrier:    cfg.barrier,
		shield:     cfg.shield,
		maxHP:      maxHP,
		alive:      alive,
	}
}

func newSceneActorFromEntity(entity Entity) *SceneActor {
	cfg := sceneActorConfig{
		id:     entity.ID(),
		kind:   entity.Kind(),
		alive:  true,
		spawnX: 0,
		spawnY: 0,
	}
	if positioned, ok := entity.(PositionedEntity); ok {
		cfg.x, cfg.y = positioned.SpawnPosition()
		cfg.spawnX, cfg.spawnY = cfg.x, cfg.y
	}
	if durable, ok := entity.(DurableEntity); ok {
		cfg.maxHP = durable.MaxHealth()
	}
	if templated, ok := entity.(TemplatedEntity); ok {
		cfg.templateID = templated.TemplateID()
	}
	return newSceneActor(cfg)
}

func newPlayerSceneActor(ctx *player.Context) *SceneActor {
	return newSceneActor(sceneActorConfig{
		id:     ctx.ID(),
		kind:   ActorKindPlayer,
		player: ctx,
		spawnX: 0,
		spawnY: 0,
		alive:  true,
	})
}

func newTransferredPlayerSceneActor(ctx *player.Context, from *SceneActor) *SceneActor {
	if from == nil {
		return newPlayerSceneActor(ctx)
	}
	x, y := from.Position()
	return newSceneActor(sceneActorConfig{
		id:      ctx.ID(),
		kind:    from.Kind(),
		player:  ctx,
		x:       x,
		y:       y,
		spawnX:  x,
		spawnY:  y,
		maxHP:   from.MaxHealth(),
		hp:      from.Health(),
		barrier: from.Barrier(),
		shield:  from.Shield(),
		alive:   from.Alive(),
	})
}

// ID 返回 Actor 的稳定 ID。
func (a *SceneActor) ID() string {
	return a.id
}

// TemplateID 返回 Actor 对应的稳定内容模板 ID。
// 玩家等非模板实体返回空字符串。
func (a *SceneActor) TemplateID() string {
	return a.templateID
}

// Kind 返回 Actor 的逻辑类别。
func (a *SceneActor) Kind() ActorKind {
	return a.kind
}

// Player 返回 Actor 绑定的玩家上下文。
func (a *SceneActor) Player() *player.Context {
	return a.player
}

// PlayerID 返回 Actor 绑定的玩家 ID。
func (a *SceneActor) PlayerID() string {
	if a.player == nil {
		return ""
	}
	return a.player.ID()
}

// Move 更新 Actor 的坐标。
func (a *SceneActor) Move(dx, dy int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if dx == 0 && dy == 0 {
		return
	}
	a.x += dx
	a.y += dy
	a.revs.Position++
}

// SetPosition 直接设置 Actor 坐标，主要用于出生点和测试初始化。
func (a *SceneActor) SetPosition(x, y int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.x == x && a.y == y {
		return
	}
	a.x = x
	a.y = y
	a.revs.Position++
}

// Position 返回 Actor 当前坐标。
func (a *SceneActor) Position() (int, int) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.x, a.y
}

// SpawnPosition 返回 Actor 的出生点。
// 复活、传送回营或死亡回点等逻辑都基于这个锚点恢复位置。
func (a *SceneActor) SpawnPosition() (int, int) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.spawnX, a.spawnY
}

// SetSpawnPosition 直接更新 Actor 的复活锚点。
// 墓地复活、安全区复活或脚本强制改写复活点时，都通过这个入口统一修改。
func (a *SceneActor) SetSpawnPosition(x, y int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.spawnX == x && a.spawnY == y {
		return
	}
	a.spawnX = x
	a.spawnY = y
	a.revs.Spawn++
}

// SetHealth 直接设置当前生命值，主要用于测试和初始化。
func (a *SceneActor) SetHealth(hp int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if hp < 0 {
		hp = 0
	}
	maxHP := a.maxHP
	if hp > a.maxHP {
		maxHP = hp
	}
	alive := hp > 0
	if a.hp == hp && a.maxHP == maxHP && a.alive == alive {
		return
	}
	if a.alive != alive {
		a.revs.Lifecycle++
	}
	a.hp = hp
	a.maxHP = maxHP
	a.alive = alive
	a.revs.Health++
}

// Health 返回当前生命值。
func (a *SceneActor) Health() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.hp
}

// MaxHealth 返回 Actor 最大生命值。
func (a *SceneActor) MaxHealth() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.maxHP
}

// Shield 返回 Actor 当前护盾值。
func (a *SceneActor) Shield() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.shield
}

// Barrier 返回 Actor 当前优先屏障值。
// 屏障会先于普通护盾承接非穿透伤害，用于表达更高优先级的护盾层。
func (a *SceneActor) Barrier() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.barrier
}

// Alive 返回 Actor 是否存活。
func (a *SceneActor) Alive() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.alive
}

// ApplyShield 为 Actor 增加护盾，并返回当前护盾总量。
func (a *SceneActor) ApplyShield(amount int) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.alive || amount <= 0 {
		return a.shield
	}
	a.shield += amount
	a.revs.Protection++
	return a.shield
}

// SetShield 直接覆盖 Actor 当前护盾值。
// 这个入口主要给快照恢复与测试使用，确保运行时能按权威状态重建而不是只做增量叠加。
func (a *SceneActor) SetShield(amount int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if amount < 0 {
		amount = 0
	}
	if a.shield == amount {
		return
	}
	a.shield = amount
	a.revs.Protection++
}

// ApplyBarrier 为 Actor 增加一层优先屏障，并返回当前屏障总量。
func (a *SceneActor) ApplyBarrier(amount int) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.alive || amount <= 0 {
		return a.barrier
	}
	a.barrier += amount
	a.revs.Protection++
	return a.barrier
}

// SetBarrier 直接覆盖 Actor 当前优先屏障值。
// 这个入口主要给快照恢复与测试使用，避免重复恢复时把旧屏障错误保留下来。
func (a *SceneActor) SetBarrier(amount int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if amount < 0 {
		amount = 0
	}
	if a.barrier == amount {
		return
	}
	a.barrier = amount
	a.revs.Protection++
}

// PreviewDamage 预估一次伤害会造成的护盾吸收和剩余生命。
// 它不修改 Actor 状态，主要用于战斗结算器提前构建结果。
func (a *SceneActor) PreviewDamage(damage int) (remaining int, died bool, absorbed int, remainingShield int) {
	remaining, died, _, absorbed, _, remainingShield, _ = a.PreviewDamageDetailedWithFloor(damage, 0, 0)
	return remaining, died, absorbed, remainingShield
}

// PreviewDamageLayered 预估一次带护盾穿透层的伤害结果。
func (a *SceneActor) PreviewDamageLayered(damage int, shieldPenetrated int) (remaining int, died bool, absorbed int, remainingShield int) {
	remaining, died, _, absorbed, _, remainingShield, _ = a.PreviewDamageDetailedWithFloor(damage, shieldPenetrated, 0)
	return remaining, died, absorbed, remainingShield
}

// PreviewDamageLayeredWithFloor 预估一次带护盾穿透层和保底留血层的伤害结果。
// minHealth 大于 0 时，目标最低会保留对应生命值，用于濒死保护等效果裁定。
func (a *SceneActor) PreviewDamageLayeredWithFloor(damage int, shieldPenetrated int, minHealth int) (remaining int, died bool, absorbed int, remainingShield int, preventedDamage int) {
	remaining, died, _, absorbed, _, remainingShield, preventedDamage = a.PreviewDamageDetailedWithFloor(damage, shieldPenetrated, minHealth)
	return remaining, died, absorbed, remainingShield, preventedDamage
}

// PreviewDamageDetailedWithFloor 预估一次带屏障层、护盾穿透层和保底留血层的伤害结果。
func (a *SceneActor) PreviewDamageDetailedWithFloor(damage int, shieldPenetrated int, minHealth int) (remaining int, died bool, barrierAbsorbed int, absorbed int, remainingBarrier int, remainingShield int, preventedDamage int) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if !a.alive || damage <= 0 {
		return a.hp, false, 0, 0, a.barrier, a.shield, 0
	}
	return resolveLayeredDamage(a.hp, a.barrier, a.shield, damage, shieldPenetrated, minHealth)
}

// ApplyDamage 扣减生命值，并返回剩余生命、是否死亡、吸收量和剩余护盾。
func (a *SceneActor) ApplyDamage(damage int) (remaining int, died bool, absorbed int, remainingShield int) {
	remaining, died, _, absorbed, _, remainingShield, _ = a.ApplyDamageDetailedWithFloor(damage, 0, 0)
	return remaining, died, absorbed, remainingShield
}

// ApplyDamageLayered 扣减一次带护盾穿透层的伤害。
func (a *SceneActor) ApplyDamageLayered(damage int, shieldPenetrated int) (remaining int, died bool, absorbed int, remainingShield int) {
	remaining, died, _, absorbed, _, remainingShield, _ = a.ApplyDamageDetailedWithFloor(damage, shieldPenetrated, 0)
	return remaining, died, absorbed, remainingShield
}

// ApplyDamageLayeredWithFloor 扣减一次带护盾穿透层和保底留血层的伤害。
// 这个入口用于把“本次伤害最多把目标打到多少血”收敛到 Actor 自身，避免状态机规则散落到 Scene。
func (a *SceneActor) ApplyDamageLayeredWithFloor(damage int, shieldPenetrated int, minHealth int) (remaining int, died bool, absorbed int, remainingShield int, preventedDamage int) {
	remaining, died, _, absorbed, _, remainingShield, preventedDamage = a.ApplyDamageDetailedWithFloor(damage, shieldPenetrated, minHealth)
	return remaining, died, absorbed, remainingShield, preventedDamage
}

// ApplyDamageDetailedWithFloor 扣减一次带屏障层、护盾穿透层和保底留血层的伤害。
func (a *SceneActor) ApplyDamageDetailedWithFloor(damage int, shieldPenetrated int, minHealth int) (remaining int, died bool, barrierAbsorbed int, absorbed int, remainingBarrier int, remainingShield int, preventedDamage int) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.alive || damage <= 0 {
		return a.hp, false, 0, 0, a.barrier, a.shield, 0
	}
	remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, preventedDamage = resolveLayeredDamage(a.hp, a.barrier, a.shield, damage, shieldPenetrated, minHealth)
	healthChanged := a.hp != remaining
	protectionChanged := a.barrier != remainingBarrier || a.shield != remainingShield
	lifecycleChanged := a.alive == died
	a.hp = remaining
	a.barrier = remainingBarrier
	a.shield = remainingShield
	a.alive = !died
	if healthChanged {
		a.revs.Health++
	}
	if protectionChanged {
		a.revs.Protection++
	}
	if lifecycleChanged {
		a.revs.Lifecycle++
	}
	return remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, preventedDamage
}

// ApplyHealing 恢复生命值，并返回恢复后的当前生命值。
func (a *SceneActor) ApplyHealing(amount int) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.alive || amount <= 0 {
		return a.hp
	}
	next := a.hp + amount
	if next > a.maxHP {
		next = a.maxHP
	}
	if next == a.hp {
		return a.hp
	}
	a.hp = next
	a.revs.Health++
	return a.hp
}

// Revive 把 Actor 恢复到出生点和满血状态。
// 当前实现不引入复活冷却和无敌期，只提供运行时基础恢复能力。
func (a *SceneActor) Revive() {
	a.mu.Lock()
	defer a.mu.Unlock()
	positionChanged := a.x != a.spawnX || a.y != a.spawnY
	healthChanged := a.hp != a.maxHP
	protectionChanged := a.barrier != 0 || a.shield != 0
	lifecycleChanged := !a.alive
	a.x = a.spawnX
	a.y = a.spawnY
	a.hp = a.maxHP
	a.barrier = 0
	a.shield = 0
	a.alive = true
	if positionChanged {
		a.revs.Position++
	}
	if healthChanged {
		a.revs.Health++
	}
	if protectionChanged {
		a.revs.Protection++
	}
	if lifecycleChanged {
		a.revs.Lifecycle++
	}
}

// SyncRevisions 返回 Actor 当前各字段组的修订号快照。
// 这个入口用于增量同步器快速判断位置、血量和护盾等子集是否发生变化。
func (a *SceneActor) SyncRevisions() ActorSyncRevisions {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.revs
}

// resetSyncRevisions 把 Actor 的修订号重置回零基线。
// 这个入口只给场景初始化和快照重建使用，避免把初始摆位误判成运行中增量变化。
func (a *SceneActor) resetSyncRevisions() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revs = ActorSyncRevisions{}
}

func resolveLayeredDamage(currentHP int, currentBarrier int, currentShield int, damage int, shieldPenetrated int, minHealth int) (remaining int, died bool, barrierAbsorbed int, absorbed int, remainingBarrier int, remainingShield int, preventedDamage int) {
	if shieldPenetrated < 0 {
		shieldPenetrated = 0
	}
	if shieldPenetrated > damage {
		shieldPenetrated = damage
	}
	if minHealth < 0 {
		minHealth = 0
	}
	if minHealth > currentHP {
		minHealth = currentHP
	}

	remainingDamage := damage - shieldPenetrated
	remainingBarrier = currentBarrier
	if remainingBarrier > 0 {
		if remainingDamage >= remainingBarrier {
			barrierAbsorbed = remainingBarrier
			remainingDamage -= remainingBarrier
			remainingBarrier = 0
		} else {
			barrierAbsorbed = remainingDamage
			remainingBarrier -= remainingDamage
			remainingDamage = 0
		}
	}
	remainingShield = currentShield
	if remainingShield > 0 {
		if remainingDamage >= remainingShield {
			absorbed = remainingShield
			remainingDamage -= remainingShield
			remainingShield = 0
		} else {
			absorbed = remainingDamage
			remainingShield -= remainingDamage
			remainingDamage = 0
		}
	}

	healthDamage := remainingDamage + shieldPenetrated
	maxHealthLoss := currentHP - minHealth
	if maxHealthLoss < 0 {
		maxHealthLoss = 0
	}
	if healthDamage > maxHealthLoss {
		preventedDamage = healthDamage - maxHealthLoss
		healthDamage = maxHealthLoss
	}

	remaining = currentHP - healthDamage
	if remaining <= 0 {
		return 0, true, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, preventedDamage
	}
	return remaining, false, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, preventedDamage
}
