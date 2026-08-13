package main

import (
	"math"
	"math/rand"

	"github.com/QTTQ/nano-master/world"
)

const (
	wanderRange         = 5.0
	aggroRange          = 6.0
	attackRange         = 1.5
	monsterSpeed        = 0.05
	monsterRespawnTicks = 60 // 6秒
)

// monsterAIDriver 实现 world.Driver，每个 tick 驱动怪物行为
type monsterAIDriver struct {
	gs *GameServer
}

// Tick 由框架 Scene 每个 tick 调用
func (d *monsterAIDriver) Tick(scene *world.Scene) {
	gs := d.gs
	now := scene.TickCount()

	// 玩家 MP 自动回复 & 出生保护递减
	for _, p := range gs.players {
		if !p.Online {
			continue
		}
		// MP 自动回复（每 5 tick 回 1 MP = 4 MP/s）
		if now%5 == 0 && p.MP < p.MaxMP {
			p.MP++
			if p.MP >= p.MaxMP {
				p.MP = p.MaxMP
			}
		}
		// 出生保护递减
		if p.SpawnProtectionTicks > 0 {
			p.SpawnProtectionTicks--
		}
	}

	for _, m := range gs.monsters {
		if !m.Alive {
			// 检查重生
			extra := gs.monsterExtra[m.ID]
			if extra != nil && extra.RespawnAt > 0 && now >= extra.RespawnAt {
				d.respawnMonster(scene, m, extra)
			}
			continue
		}

		def := gs.monsterDefs[m.Kind]

		// 查找最近的在线玩家（跳过出生保护期内的玩家）
		nearestPlayer := ""
		nearestDist := aggroRange + 1
		for _, p := range gs.players {
			if !p.Online || p.SpawnProtectionTicks > 0 {
				continue
			}
			dx := p.X - m.X
			dy := p.Y - m.Y
			dist := math.Sqrt(dx*dx + dy*dy)
			if dist < nearestDist {
				nearestDist = dist
				nearestPlayer = p.ID
			}
		}

		if nearestPlayer != "" && nearestDist <= aggroRange {
			// 追击或攻击玩家
			m.TargetID = nearestPlayer
			p := gs.players[nearestPlayer]
			dx := p.X - m.X
			dy := p.Y - m.Y
			dist := math.Sqrt(dx*dx + dy*dy)

			if dist <= attackRange {
				// 攻击玩家
				d.monsterAttackPlayer(scene, m, p, def)
			} else {
				// 移动向玩家
				speed := def.Speed * monsterSpeed
				nx := m.X + (dx/dist)*speed
				ny := m.Y + (dy/dist)*speed
				if gs.canWalkFloat(nx, ny) {
					m.X = nx
					m.Y = ny
				}
				gs.broadcastEvent(&ServerEvent{Type: "monster_move", Data: map[string]interface{}{
					"id": m.ID, "x": m.X, "y": m.Y,
				}})
			}
		} else {
			// 巡逻
			m.TargetID = ""
			m.WanderTicks++
			if m.WanderTicks >= 20 {
				m.WanderTicks = 0
				m.WanderDir = rand.Intn(4)
			}
			speed := def.Speed * monsterSpeed * 0.5
			nx, ny := m.X, m.Y
			switch m.WanderDir {
			case 0:
				ny -= speed
			case 1:
				ny += speed
			case 2:
				nx -= speed
			case 3:
				nx += speed
			}
			if gs.canWalkFloat(nx, ny) {
				m.X = nx
				m.Y = ny
				gs.broadcastEvent(&ServerEvent{Type: "monster_move", Data: map[string]interface{}{
					"id": m.ID, "x": m.X, "y": m.Y,
				}})
			}
		}
	}
}

func (d *monsterAIDriver) respawnMonster(scene *world.Scene, m *MonsterState, extra *MonsterExtra) {
	m.Alive = true
	m.HP = m.MaxHP
	m.X = extra.SpawnX
	m.Y = extra.SpawnY
	m.TargetID = ""
	extra.RespawnAt = 0

	// 在框架 Scene 中复活怪物 Actor（actor 死亡后仍存在，需 revive）
	if actor := scene.Actor(m.ID); actor != nil {
		actor.Revive()
		actor.SetPosition(int(m.X), int(m.Y))
	}

	d.gs.broadcastEvent(&ServerEvent{Type: "monster_spawn", Data: m})
}

func (d *monsterAIDriver) monsterAttackPlayer(scene *world.Scene, m *MonsterState, p *PlayerData, def *MonsterDef) {
	damage := def.Attack - p.EffectiveDefense(itemDefs)
	if damage < 1 {
		damage = 1
	}

	// 通过框架 Scene 执行战斗结算
	actor := scene.Actor(m.ID)
	if actor == nil || !actor.Alive() {
		return
	}

	scene.EnqueueAttack(m.ID, world.AttackCommand{
		TargetID: p.ID,
		Damage:   damage,
	})
}