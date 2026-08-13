package main

import (
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
)

// GameServer 是游戏服务器，封装框架 Scene 和游戏特有数据
type GameServer struct {
	scene *world.Scene

	// 游戏特有数据
	players      map[string]*PlayerData
	monsters     map[string]*MonsterState
	monsterExtra map[string]*MonsterExtra // 扩展怪物数据（种类、出生点等）
	drops        map[string]*DropItem
	itemDefs     map[string]*ItemDef
	monsterDefs  map[MonsterKind]*MonsterDef
	skills       []*SkillDef
	levelTable   []LevelEntry
	broadcast    chan *ServerEvent
	eventSubs    map[string]chan *ServerEvent
	subMu        sync.Mutex
	curMonsterID int
	curDropID    int
	sess         *SessionManager
	nextID       int
	mu           sync.Mutex
}

// MonsterExtra 存放框架 SceneActor 未覆盖的怪物特有数据
type MonsterExtra struct {
	Kind      MonsterKind
	SpawnX    float64
	SpawnY    float64
	RespawnAt int64
}

// NewGameServer 创建游戏服务器实例
func NewGameServer(scene *world.Scene) *GameServer {
	gs := &GameServer{
		scene:        scene,
		players:      make(map[string]*PlayerData),
		monsters:     make(map[string]*MonsterState),
		monsterExtra: make(map[string]*MonsterExtra),
		drops:        make(map[string]*DropItem),
		itemDefs:     itemDefs,
		monsterDefs:  monsterDefs,
		skills:       skills,
		levelTable:   levelTable,
		broadcast:    make(chan *ServerEvent, 256),
		eventSubs:    make(map[string]chan *ServerEvent),
		sess:         NewSessionManager(),
		nextID:       1,
	}
	gs.initMonsters()
	gs.initScene()
	return gs
}

func (gs *GameServer) initScene() {
	// 设置导航网格（从地图数据构建）
	grid := buildNavigationGrid()
	gs.scene.SetNavigationGrid(grid)
	gs.scene.SetCleanupInterval(10 * time.Second)

	// 注册怪物 AI Driver（每个 tick 驱动怪物行为）
	gs.scene.AddDriver(&monsterAIDriver{gs: gs})

	// 启动场景事件转发到游戏广播通道
	go gs.forwardSceneEvents()
}

// buildNavigationGrid 从地图数据构建框架导航网格
func buildNavigationGrid() navigation.GridMap {
	width := len(mapData[0])
	height := len(mapData)
	var blocked []navigation.Coord
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if mapData[y][x] == TileWater || mapData[y][x] == TileWall {
				blocked = append(blocked, navigation.Coord{X: x, Y: y})
			}
		}
	}
	return navigation.NewGridMap(width, height, blocked)
}

// initMonsters 初始化场景中的怪物
func (gs *GameServer) initMonsters() {
	for _, spawn := range monsterSpawns {
		for i := 0; i < spawn.Count; i++ {
			gs.curMonsterID++
			id := spawnMonsterID(gs.curMonsterID)
			def := monsterDefs[spawn.Kind]
			x := spawn.X + float64(i)*0.5
			y := spawn.Y + float64(i)*0.5

			// 创建框架 Actor（用于战斗结算和导航）
			gs.scene.Enter(world.NewMonster(id, int(x), int(y), def.MaxHP))

			// 保存怪物状态
			gs.monsters[id] = &MonsterState{
				ID: id, Kind: spawn.Kind,
				X: x, Y: y,
				HP: def.MaxHP, MaxHP: def.MaxHP,
				Alive: true, SpawnX: spawn.X, SpawnY: spawn.Y,
			}
			gs.monsterExtra[id] = &MonsterExtra{
				Kind: spawn.Kind, SpawnX: spawn.X, SpawnY: spawn.Y,
			}
		}
	}
}

func spawnMonsterID(n int) string {
	return "m_" + itoa(n)
}

// forwardSceneEvents 将框架 Scene 事件转发到游戏广播通道
func (gs *GameServer) forwardSceneEvents() {
	for event := range gs.scene.Events() {
		switch e := event.Event.(type) {
		case world.ActorAttackedEvent:
			gs.onActorAttacked(e)
		case world.ActorDiedEvent:
			gs.onActorDied(e)
		}
	}
}

func (gs *GameServer) onActorAttacked(e world.ActorAttackedEvent) {
	actor := gs.scene.Actor(e.TargetID)
	maxHP := 0
	if actor != nil {
		maxHP = actor.MaxHealth()
	}
	gs.broadcastEvent(&ServerEvent{
		Type: "entity_damage",
		Data: map[string]interface{}{
			"targetId": e.TargetID,
			"damage":   e.Damage,
			"hp":       e.RemainingHealth,
			"maxHp":    maxHP,
			"sourceId": e.AttackerID,
			"skillId":  e.SkillID,
		},
	})

	// 同步玩家 HP
	if e.TargetKind == world.ActorKindPlayer {
		if p, ok := gs.players[e.TargetID]; ok {
			p.HP = e.RemainingHealth
			if p.HP < 0 {
				p.HP = 0
			}
		}
	}

	// 怪物死亡时，由攻击者获得经验/金币/掉落
	if e.TargetKind == world.ActorKindMonster && e.RemainingHealth <= 0 {
		gs.monsterDeathBy(e.TargetID, e.AttackerID)
	}

	// 玩家死亡时处理复活
	if e.TargetKind == world.ActorKindPlayer && e.RemainingHealth <= 0 {
		gs.playerDeath(gs.players[e.TargetID])
	}
}

func (gs *GameServer) onActorDied(e world.ActorDiedEvent) {
	// 更新怪物状态为死亡，设置重生时间
	if m, ok := gs.monsters[e.ActorID]; ok {
		m.Alive = false
		if extra, ok := gs.monsterExtra[e.ActorID]; ok {
			extra.RespawnAt = gs.scene.TickCount() + monsterRespawnTicks
			gs.broadcastEvent(&ServerEvent{Type: "entity_death", Data: map[string]interface{}{
				"id": e.ActorID,
			}})
		}
	}
}

// monsterDeathBy 处理怪物被击杀后的奖励和掉落
func (gs *GameServer) monsterDeathBy(monsterID, attackerID string) {
	m, ok := gs.monsters[monsterID]
	if !ok {
		return
	}
	p, ok := gs.players[attackerID]
	if !ok {
		return
	}

	extra := gs.monsterExtra[m.ID]
	if extra == nil {
		return
	}
	def := gs.monsterDefs[extra.Kind]

	// 经验
	gs.addExp(p, def.ExpReward)

	// 金币
	p.Gold += def.GoldReward
	gs.broadcastEvent(&ServerEvent{Type: "gold_gain", Data: map[string]interface{}{
		"playerId": p.ID, "gold": def.GoldReward, "total": p.Gold,
	}})

	// 掉落物
	for _, entry := range def.DropTable {
		if rand.Float64() < entry.Probability {
			gs.curDropID++
			dropID := "d_" + itoa(gs.curDropID)
			gs.drops[dropID] = &DropItem{
				ID: dropID, ItemID: entry.ItemID,
				X: m.X, Y: m.Y,
				PickupAt: gs.scene.TickCount() + 5,
			}
			gs.broadcastEvent(&ServerEvent{Type: "drop_appear", Data: map[string]interface{}{
				"id": dropID, "itemId": entry.ItemID,
				"x": m.X, "y": m.Y,
				"itemName": gs.itemDefs[entry.ItemID].Name,
				"color":    gs.itemDefs[entry.ItemID].Color,
			}})
		}
	}
}

// canWalk 检查格子是否可通行
func (gs *GameServer) canWalk(x, y int) bool {
	if x < 0 || x >= len(mapData[0]) || y < 0 || y >= len(mapData) {
		return false
	}
	t := mapData[y][x]
	return t != TileWater && t != TileWall
}

// canWalkFloat 检查浮点坐标是否可通行
func (gs *GameServer) canWalkFloat(x, y float64) bool {
	return gs.canWalk(int(x), int(y))
}

// createPlayer 创建新玩家
func (gs *GameServer) createPlayer(id, name string) *PlayerData {
	// 创建框架 Actor
	spawnX, spawnY := 1.0, 10.0
	actor := gs.scene.Enter(world.PlayerEntity(id))
	if actor != nil {
		actor.SetPosition(int(spawnX), int(spawnY))
	}

	p := &PlayerData{
		ID: id, Name: name,
		X: spawnX, Y: spawnY,
		HP: 100, MaxHP: 100,
		MP: 50, MaxMP: 50,
		Level: 1, Exp: 0, ExpNext: levelTable[1].ExpNeeded,
		Gold: 0, Attack: 5, Defense: 2, Speed: 0.08,
		Online:              true,
		SpawnProtectionTicks: 120, // 6秒出生保护
	}
	gs.players[id] = p
	gs.broadcastEvent(&ServerEvent{Type: "player_enter", Data: p})
	return p
}

// handleMove 处理玩家移动
func (gs *GameServer) handleMove(p *PlayerData, dx, dy float64) {
	nx := p.X + dx
	ny := p.Y + dy
	if !gs.canWalkFloat(nx, ny) {
		return
	}
	p.X = nx
	p.Y = ny

	// 同步框架 Actor 位置（用于 AOI 和导航）
	if actor := gs.scene.Actor(p.ID); actor != nil {
		actor.SetPosition(int(nx), int(ny))
	}

	gs.broadcastEvent(&ServerEvent{Type: "entity_move", Data: map[string]interface{}{
		"id": p.ID, "x": p.X, "y": p.Y,
	}})
}

// handleAttack 处理玩家攻击
func (gs *GameServer) handleAttack(p *PlayerData, targetID string) {
	m, ok := gs.monsters[targetID]
	if !ok || !m.Alive {
		return
	}
	dx := m.X - p.X
	dy := m.Y - p.Y
	dist := dx*dx + dy*dy
	if dist > 4.0 { // 攻击距离 2.0
		return
	}

	atk := p.EffectiveAttack(gs.itemDefs)
	def := monsterDefs[m.Kind].Defense
	damage := atk - def
	if damage < 1 {
		damage = 1
	}

	// 通过框架 Scene 执行战斗结算
	actor := gs.scene.Actor(targetID)
	if actor == nil || !actor.Alive() {
		return
	}

	// 使用框架的 EnqueueAttack 提交攻击命令
	gs.scene.EnqueueAttack(p.ID, world.AttackCommand{
		TargetID: targetID,
		Damage:   damage,
	})
}

// handleSkill 处理玩家技能
func (gs *GameServer) handleSkill(p *PlayerData, skillID, targetID string) {
	skill := findSkill(skillID)
	if skill == nil {
		return
	}
	if p.MP < skill.MPCost {
		gs.broadcastEvent(&ServerEvent{Type: "notification", Data: map[string]string{
			"text": "魔力不足！",
		}})
		return
	}

	target, ok := gs.monsters[targetID]
	if !ok || !target.Alive {
		return
	}
	dx := target.X - p.X
	dy := target.Y - p.Y
	dist := dx*dx + dy*dy
	if dist > skill.Range*skill.Range {
		return
	}

	p.MP -= skill.MPCost
	gs.broadcastEvent(&ServerEvent{Type: "mp_update", Data: map[string]interface{}{
		"playerId": p.ID, "mp": p.MP, "maxMP": p.MaxMP,
	}})
	atk := p.EffectiveAttack(gs.itemDefs)
	damage := skill.Damage + atk/2 - monsterDefs[target.Kind].Defense
	if damage < 1 {
		damage = 1
	}

	gs.scene.EnqueueAttack(p.ID, world.AttackCommand{
		TargetID: targetID,
		SkillID:  skillID,
		Damage:   damage,
	})
}

// addExp 增加玩家经验并检查升级
func (gs *GameServer) addExp(p *PlayerData, amount int) {
	p.Exp += amount
	gs.broadcastEvent(&ServerEvent{Type: "exp_gain", Data: map[string]interface{}{
		"playerId": p.ID, "exp": amount, "total": p.Exp, "expNext": p.ExpNext,
	}})

	for p.Level < len(gs.levelTable)-1 && p.Exp >= p.ExpNext {
		p.Level++
		entry := gs.levelTable[p.Level]
		p.MaxHP += entry.HPGain
		p.HP = p.MaxHP
		p.MaxMP += entry.MPGain
		p.MP = p.MaxMP
		p.Attack += entry.AtkGain
		p.Defense += entry.DefGain
		if p.Level < len(gs.levelTable)-1 {
			p.ExpNext = gs.levelTable[p.Level+1].ExpNeeded
		} else {
			p.ExpNext = 999999
		}
		gs.broadcastEvent(&ServerEvent{Type: "level_up", Data: map[string]interface{}{
			"playerId": p.ID, "level": p.Level,
			"maxHP": p.MaxHP, "maxMP": p.MaxMP,
			"attack": p.Attack, "defense": p.Defense,
		}})
		gs.broadcastEvent(&ServerEvent{Type: "notification", Data: map[string]string{
			"text": "升级！你已达到 " + itoa(p.Level) + " 级！",
		}})
	}
}

// handlePickup 处理拾取掉落物
func (gs *GameServer) handlePickup(p *PlayerData, dropID string) {
	d, ok := gs.drops[dropID]
	if !ok {
		return
	}
	dx := d.X - p.X
	dy := d.Y - p.Y
	dist := dx*dx + dy*dy
	if dist > 4.0 {
		return
	}
	if gs.scene.TickCount() < d.PickupAt {
		return
	}

	delete(gs.drops, dropID)
	item := gs.itemDefs[d.ItemID]
	p.Gold += item.Price / 2

	gs.broadcastEvent(&ServerEvent{Type: "drop_pickup", Data: map[string]interface{}{
		"id": dropID, "playerId": p.ID,
		"itemName": item.Name, "gold": item.Price / 2,
	}})
	gs.broadcastEvent(&ServerEvent{Type: "notification", Data: map[string]string{
		"text": "拾取了 " + item.Name + "（出售 " + itoa(item.Price/2) + " 金币）",
	}})
}

// handleEquip 处理装备物品
func (gs *GameServer) handleEquip(p *PlayerData, itemID string) {
	item, ok := gs.itemDefs[itemID]
	if !ok {
		return
	}
	switch item.Category {
	case ItemWeapon:
		p.Weapon = itemID
	case ItemArmor:
		p.Armor = itemID
	case ItemAccessory:
		p.Accessory = itemID
	default:
		return
	}
	gs.broadcastEvent(&ServerEvent{Type: "equip_change", Data: map[string]interface{}{
		"playerId": p.ID, "slot": string(item.Category), "itemId": itemID,
	}})
	gs.broadcastEvent(&ServerEvent{Type: "notification", Data: map[string]string{
		"text": "装备了 " + item.Name,
	}})
}

// handleUnequip 处理卸下装备
func (gs *GameServer) handleUnequip(p *PlayerData, slot string) {
	switch EquipSlot(slot) {
	case SlotWeapon:
		p.Weapon = ""
	case SlotArmor:
		p.Armor = ""
	case SlotAccessory:
		p.Accessory = ""
	}
	gs.broadcastEvent(&ServerEvent{Type: "equip_change", Data: map[string]interface{}{
		"playerId": p.ID, "slot": slot, "itemId": "",
	}})
}

// playerDeath 处理玩家死亡
func (gs *GameServer) playerDeath(p *PlayerData) {
	p.HP = p.MaxHP / 2
	p.X = 1.0
	p.Y = 10.0
	p.SpawnProtectionTicks = 120 // 6秒复活保护

	// 同步框架 Actor 位置
	if actor := gs.scene.Actor(p.ID); actor != nil {
		actor.SetPosition(1, 10)
		actor.SetHealth(p.HP)
	}

	gs.broadcastEvent(&ServerEvent{Type: "player_death", Data: map[string]interface{}{
		"playerId": p.ID, "x": p.X, "y": p.Y,
		"hp": p.HP, "maxHp": p.MaxHP,
	}})
	gs.broadcastEvent(&ServerEvent{Type: "notification", Data: map[string]string{
		"text": "你已阵亡，在出生点复活！",
	}})
}

// subscribeEvents 为玩家创建事件订阅通道
func (gs *GameServer) subscribeEvents(playerID string) chan *ServerEvent {
	gs.subMu.Lock()
	defer gs.subMu.Unlock()
	ch := make(chan *ServerEvent, 128)
	gs.eventSubs[playerID] = ch
	return ch
}

// unsubscribeEvents 移除玩家的事件订阅
func (gs *GameServer) unsubscribeEvents(playerID string) {
	gs.subMu.Lock()
	defer gs.subMu.Unlock()
	if ch, ok := gs.eventSubs[playerID]; ok {
		close(ch)
		delete(gs.eventSubs, playerID)
	}
}

// broadcastEvent 非阻塞发送事件到广播通道
func (gs *GameServer) broadcastEvent(ev *ServerEvent) {
	select {
	case gs.broadcast <- ev:
	default:
	}
}

// dispatchEvents 将广播事件分发给所有在线玩家
func (gs *GameServer) dispatchEvents() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("[WARNING] dispatchEvents panic: %v\n", r)
		}
	}()

	gs.subMu.Lock()
	subs := make(map[string]chan *ServerEvent, len(gs.eventSubs))
	for k, v := range gs.eventSubs {
		subs[k] = v
	}
	gs.subMu.Unlock()

	events := make([]*ServerEvent, 0, 64)
	for {
		select {
		case ev := <-gs.broadcast:
			events = append(events, ev)
		default:
			goto dispatch
		}
	}
dispatch:
	for _, ev := range events {
		for _, ch := range subs {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// itoa 整数转字符串（避免引入 strconv）
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}