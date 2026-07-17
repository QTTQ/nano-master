package main

import (
	"context"
	"fmt"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	nano "github.com/QTTQ/nano-master"
	"github.com/QTTQ/nano-master/app"
	"github.com/QTTQ/nano-master/buffs"
	"github.com/QTTQ/nano-master/economy"
	"github.com/QTTQ/nano-master/instances"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/mail"
	"github.com/QTTQ/nano-master/matchmaking"
	"github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/stats"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
)

const (
	demoZoneID          = "starter-zone"
	demoSceneID         = "starter-field"
	demoInstanceSceneID = "ruins-template"
	demoTickInterval    = 20 * time.Millisecond
	demoInstanceBossID  = "ruins-warden"
	demoStarterQuestID  = "field-training"
	demoWelcomeAchID    = "welcome-demo"
	demoSupplyBuffID    = "supply-aura"
)

var demoInstanceVictoryReward = economy.Reward{
	Currencies: []economy.Currency{
		{CurrencyID: "gold", Amount: 300},
	},
	Items: []inventory.ItemStack{
		{ItemID: "gem", Quantity: 1},
	},
}

// demoServer 负责装配浏览器 Demo 需要的最小运行时环境。
// 它把世界、会话和后续 HTTP 入口收拢在一个对象里，避免示例代码散落成多处全局状态。
type demoServer struct {
	app      *app.App
	runtime  *runtime.Runtime
	ctx      context.Context
	cancel   context.CancelFunc
	sessions *sessionHub

	nextSessionID atomic.Uint64
	nextPlayerID  atomic.Uint64
}

func mustNewDemoServer(t *testing.T) *demoServer {
	t.Helper()

	demo, err := newDemoServer()
	if err != nil {
		t.Fatalf("new demo server: %v", err)
	}
	t.Cleanup(func() {
		_ = demo.close()
	})
	return demo
}

func newTestDemo(t *testing.T) *demoServer {
	t.Helper()
	return mustNewDemoServer(t)
}

func newDemoServer() (*demoServer, error) {
	ctx, cancel := context.WithCancel(context.Background())
	app := app.New(app.Config{})
	if err := app.Start(ctx); err != nil {
		cancel()
		return nil, err
	}

	demo := &demoServer{
		app:      app,
		runtime:  app.Runtime(),
		ctx:      ctx,
		cancel:   cancel,
		sessions: newSessionHub(),
	}
	if err := demo.bootstrapWorld(ctx); err != nil {
		_ = app.Stop(context.Background())
		cancel()
		return nil, err
	}
	return demo, nil
}

func (d *demoServer) close() error {
	if d == nil {
		return nil
	}
	if d.cancel != nil {
		d.cancel()
	}
	if d.app != nil {
		return d.app.Stop(context.Background())
	}
	return nil
}

func (d *demoServer) bootstrapWorld(ctx context.Context) error {
	field := nano.NewScene(demoSceneID, demoTickInterval)
	fieldDriver := newDemoMonsterDriver(true)
	seedDemoMonsters(field, fieldDriver.spawns)
	field.AddDriver(fieldDriver)
	field.AddDriver(world.NewNavigationChaseDriver(world.NavigationChaseDriverConfig{
		OwnerKind:              world.ActorKindMonster,
		TargetKind:             world.ActorKindPlayer,
		MaxDistance:            14,
		LeashDistance:          6,
		ReturnToSpawn:          true,
		ClearThreatOnDisengage: true,
	}))
	field.SetAOIRadius(12)
	field.SetNavigationGrid(demoNavigationGridForScene(demoSceneID))
	if err := field.Start(ctx); err != nil {
		return err
	}

	template := nano.NewScene(demoInstanceSceneID, demoTickInterval)
	templateDriver := newDemoMonsterDriver(false)
	seedDemoMonsters(template, templateDriver.spawns)
	template.AddDriver(templateDriver)
	template.AddDriver(world.NewNavigationChaseDriver(world.NavigationChaseDriverConfig{
		OwnerKind:              world.ActorKindMonster,
		TargetKind:             world.ActorKindPlayer,
		MaxDistance:            14,
		LeashDistance:          6,
		ReturnToSpawn:          true,
		ClearThreatOnDisengage: true,
	}))
	template.SetAOIRadius(12)
	template.SetNavigationGrid(demoNavigationGridForScene(demoInstanceSceneID))
	if err := template.Start(ctx); err != nil {
		return err
	}

	zone := nano.NewZone(demoZoneID)
	zone.AddScene(field)
	zone.AddScene(template)
	d.runtime.World().AddZone(zone)
	return nil
}

func demoNavigationGridForScene(sceneID string) navigation.GridMap {
	switch sceneID {
	case demoInstanceSceneID:
		return navigation.NewGridMap(16, 10, []navigation.Coord{
			{X: 9, Y: 2},
			{X: 9, Y: 3},
			{X: 9, Y: 4},
			{X: 10, Y: 4},
			{X: 11, Y: 4},
		})
	default:
		return navigation.NewGridMap(16, 10, []navigation.Coord{
			{X: 10, Y: 2},
			{X: 10, Y: 3},
			{X: 10, Y: 4},
			{X: 11, Y: 4},
			{X: 12, Y: 4},
		})
	}
}

func (d *demoServer) connectDemoPlayer() (browserSessionView, demoState, error) {
	playerID := fmt.Sprintf("hero-%d", d.nextPlayerID.Add(1))
	session := d.newSession(playerID)
	if _, err := d.runtime.ConnectPlayer(session.connection(), playerID, demoZoneID, demoSceneID); err != nil {
		return browserSessionView{}, demoState{}, err
	}
	d.setupDemoPlayer(playerID)
	time.Sleep(40 * time.Millisecond)

	state, err := d.buildState(session.SessionID)
	if err != nil {
		return browserSessionView{}, demoState{}, err
	}
	return session.view(), state, nil
}

func (d *demoServer) reconnectDemoPlayer(sessionID string) (browserSessionView, demoState, error) {
	session, err := d.sessions.session(sessionID)
	if err != nil {
		return browserSessionView{}, demoState{}, err
	}
	if _, err := d.runtime.ReconnectPlayer(session.connection(), session.PlayerID); err != nil {
		return browserSessionView{}, demoState{}, err
	}
	time.Sleep(30 * time.Millisecond)

	state, err := d.buildState(sessionID)
	if err != nil {
		return browserSessionView{}, demoState{}, err
	}
	return session.view(), state, nil
}

func (d *demoServer) resumeDemoSession(sessionID string) (browserSessionView, demoState, error) {
	session, err := d.sessions.session(sessionID)
	if err != nil {
		return browserSessionView{}, demoState{}, err
	}

	playerCtx := d.runtime.Player(session.PlayerID)
	if playerCtx == nil {
		return browserSessionView{}, demoState{}, errSessionNotFound
	}
	if playerCtx.ConnectionID() == "" {
		return d.reconnectDemoPlayer(sessionID)
	}

	state, err := d.buildState(sessionID)
	if err != nil {
		return browserSessionView{}, demoState{}, err
	}
	return session.view(), state, nil
}

func (d *demoServer) newSession(playerID string) *browserSession {
	sessionID := fmt.Sprintf("session-%d", d.nextSessionID.Add(1))
	return d.sessions.create(sessionID, playerID)
}

func (d *demoServer) sessionEvents(sessionID string) [][]byte {
	session, err := d.sessions.session(sessionID)
	if err != nil {
		return nil
	}
	return session.events()
}

func (d *demoServer) buildState(sessionID string) (demoState, error) {
	session, err := d.sessions.session(sessionID)
	if err != nil {
		return demoState{}, err
	}
	playerCtx := d.runtime.Player(session.PlayerID)
	if playerCtx == nil {
		return demoState{}, fmt.Errorf("player %s not found", session.PlayerID)
	}
	if err := d.syncDemoInstanceProgress(session.PlayerID); err != nil {
		return demoState{}, err
	}
	zoneID, sceneID := playerCtx.Location()
	snapshot, err := d.runtime.SceneSnapshot(zoneID, sceneID)
	if err != nil {
		return demoState{}, err
	}
	scene := d.runtime.World().Scene(zoneID, sceneID)
	sort.Slice(snapshot.Actors, func(i, j int) bool {
		return snapshot.Actors[i].ActorID < snapshot.Actors[j].ActorID
	})
	return demoState{
		Session:      session.view(),
		Player:       demoPlayerView{PlayerID: session.PlayerID, ZoneID: zoneID, SceneID: sceneID},
		Scene:        snapshot,
		Map:          buildDemoMapView(scene),
		Combat:       d.runtime.BuildCombatStateSnapshot(session.PlayerID),
		Instance:     d.buildInstanceView(session.PlayerID),
		Inventory:    d.runtime.Inventory().Snapshot(session.PlayerID),
		Mailbox:      d.runtime.Mail().List(session.PlayerID, mail.InboxQuery{}),
		Stats:        d.runtime.Stats().Snapshot(session.PlayerID),
		Skills:       d.runtime.Skills().Snapshot(session.PlayerID),
		Buffs:        d.runtime.Buffs().Snapshot(session.PlayerID),
		Economy:      d.runtime.Economy().Snapshot(session.PlayerID),
		Quests:       d.runtime.Quests().Snapshot(session.PlayerID),
		Achievements: d.runtime.Achievements().Snapshot(session.PlayerID),
		Diagnostics:  d.runtime.Diagnostics(),
		Events:       session.eventsJSON(),
	}, nil
}

func buildDemoMapView(scene *world.Scene) *demoMapView {
	if scene == nil {
		return nil
	}
	grid := scene.NavigationGrid()
	if grid.Width <= 0 || grid.Height <= 0 {
		return nil
	}
	blocked := make([]navigation.Coord, 0, len(grid.BlockedSet))
	for cell := range grid.BlockedSet {
		blocked = append(blocked, cell)
	}
	sort.Slice(blocked, func(i, j int) bool {
		if blocked[i].Y != blocked[j].Y {
			return blocked[i].Y < blocked[j].Y
		}
		return blocked[i].X < blocked[j].X
	})
	return &demoMapView{
		Width:   grid.Width,
		Height:  grid.Height,
		Blocked: blocked,
	}
}

func (d *demoServer) nearestMonster(playerID string) *world.SceneActor {
	playerCtx := d.runtime.Player(playerID)
	if playerCtx == nil {
		return nil
	}
	zoneID, sceneID := playerCtx.Location()
	scene := d.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return nil
	}
	return scene.FindNearestActor(playerID, nano.ActorKindMonster, 20)
}

func (d *demoServer) sceneActor(playerID, actorID string) *world.SceneActor {
	if actorID == "" {
		return nil
	}
	playerCtx := d.runtime.Player(playerID)
	if playerCtx == nil {
		return nil
	}
	zoneID, sceneID := playerCtx.Location()
	scene := d.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return nil
	}
	return scene.Actor(actorID)
}

func (d *demoServer) buildInstanceView(playerID string) *demoInstanceView {
	instance, progress, ok := d.instanceForPlayer(playerID)
	if !ok {
		return nil
	}
	return &demoInstanceView{
		InstanceID:      instance.ID,
		SceneTemplateID: instance.SceneTemplateID,
		SceneID:         instance.SceneID,
		Status:          progress.Status,
		CurrentWave:     progress.CurrentWave,
		TotalWaves:      progress.TotalWaves,
		BossID:          progress.BossID,
		Objective:       demoInstanceObjective(progress),
		RewardPreview:   demoInstanceRewardPreview(progress),
		CanReset:        progress.Status == instances.StatusDefeat,
		CanLeave:        true,
	}
}

func (d *demoServer) instanceForPlayer(playerID string) (matchmaking.Instance, instances.Progress, bool) {
	playerCtx := d.runtime.Player(playerID)
	if playerCtx == nil {
		return matchmaking.Instance{}, instances.Progress{}, false
	}
	zoneID, sceneID := playerCtx.Location()
	return d.instanceByScene(zoneID, sceneID)
}

func (d *demoServer) instanceByScene(zoneID, sceneID string) (matchmaking.Instance, instances.Progress, bool) {
	for _, instance := range d.runtime.Matchmaking().ExportSnapshot().Instances {
		if instance.ZoneID != zoneID || instance.SceneID != sceneID || instance.SceneTemplateID != demoInstanceSceneID {
			continue
		}
		progress, ok := d.runtime.Instances().Snapshot(instance.ID)
		if !ok {
			continue
		}
		return instance, progress, true
	}
	return matchmaking.Instance{}, instances.Progress{}, false
}

func (d *demoServer) syncDemoInstanceProgress(playerID string) error {
	instance, progress, ok := d.instanceForPlayer(playerID)
	if !ok {
		return nil
	}
	if progress.Status != instances.StatusActive {
		return nil
	}
	scene := d.runtime.World().Scene(instance.ZoneID, instance.SceneID)
	if scene == nil {
		return nil
	}

	if !d.sceneHasAlivePlayer(instance.ZoneID, instance.SceneID) {
		progress, err := d.runtime.FailInstanceEncounter(instance.ID, "party_wipe")
		if err != nil {
			return err
		}
		if progress.Status == instances.StatusDefeat {
			_, err = d.runtime.BroadcastInstanceResult(instance.ID)
			return err
		}
		return nil
	}

	if progress.CurrentWave < progress.TotalWaves {
		if d.sceneHasAliveMonster(instance.ZoneID, instance.SceneID) {
			return nil
		}
		progress, err := d.runtime.AdvanceInstanceWave(instance.ID)
		if err != nil {
			return err
		}
		if progress.CurrentWave == progress.TotalWaves {
			d.spawnDemoInstanceBoss(instance.ZoneID, instance.SceneID)
		}
		return nil
	}

	if progress.BossID == "" {
		return nil
	}
	if boss := scene.Actor(progress.BossID); boss == nil {
		d.spawnDemoInstanceBoss(instance.ZoneID, instance.SceneID)
		return nil
	}
	if d.sceneActorAlive(instance.ZoneID, instance.SceneID, progress.BossID) {
		return nil
	}
	progress, err := d.runtime.CompleteInstanceBoss(instance.ID, progress.BossID, demoInstanceVictoryReward)
	if err != nil {
		return err
	}
	if progress.Status == instances.StatusVictory {
		if err := d.applyDemoInstanceVictoryProgress(playerID); err != nil {
			return err
		}
		_, err = d.runtime.BroadcastInstanceResult(instance.ID)
		return err
	}
	return nil
}

func (d *demoServer) sceneHasAliveMonster(zoneID, sceneID string) bool {
	scene := d.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return false
	}
	for _, actor := range scene.Snapshot().Actors {
		if actor.Kind == world.ActorKindMonster && actor.Alive {
			return true
		}
	}
	return false
}

func (d *demoServer) sceneHasAlivePlayer(zoneID, sceneID string) bool {
	scene := d.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return false
	}
	for _, actor := range scene.Snapshot().Actors {
		if actor.Kind == world.ActorKindPlayer && actor.Alive {
			return true
		}
	}
	return false
}

func (d *demoServer) sceneActorAlive(zoneID, sceneID, actorID string) bool {
	scene := d.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return false
	}
	actor := scene.Actor(actorID)
	return actor != nil && actor.Alive()
}

func (d *demoServer) spawnDemoInstanceBoss(zoneID, sceneID string) {
	scene := d.runtime.World().Scene(zoneID, sceneID)
	if scene == nil || scene.Actor(demoInstanceBossID) != nil {
		return
	}
	scene.Enter(nano.NewMonster(demoInstanceBossID, 11, 3, 90))
}

// setupDemoPlayer 为浏览器 Demo 预装一套可直接游玩的角色状态。
// 这里故意把技能栏、任务、属性和欢迎成就一次性铺好，让前端能稳定展示服务层能力，而不是只看到空面板。
func (d *demoServer) setupDemoPlayer(playerID string) {
	d.runtime.Skills().SetDefinition("fireball", skills.Definition{
		SkillID:        "fireball",
		ManaCost:       10,
		Cooldown:       800 * time.Millisecond,
		SharedCooldown: 250 * time.Millisecond,
		TargetKind:     skills.TargetKindMonster,
		TargetRelation: skills.TargetRelationAny,
	})
	d.runtime.Skills().SetDefinition("ice-lance", skills.Definition{
		SkillID:        "ice-lance",
		ManaCost:       14,
		Cooldown:       1200 * time.Millisecond,
		SharedCooldown: 250 * time.Millisecond,
		TargetKind:     skills.TargetKindMonster,
		TargetRelation: skills.TargetRelationAny,
	})
	d.runtime.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:        "meteor",
		ManaCost:       20,
		CastTime:       550 * time.Millisecond,
		Cooldown:       2 * time.Second,
		SharedCooldown: 300 * time.Millisecond,
		TargetKind:     skills.TargetKindMonster,
		TargetRelation: skills.TargetRelationAny,
		AreaRadius:     2,
		MaxTargets:     3,
	})
	d.runtime.Skills().SetDefinition("arc-beam", skills.Definition{
		SkillID:         "arc-beam",
		ManaCost:        18,
		ChannelTicks:    3,
		ChannelInterval: 220 * time.Millisecond,
		Cooldown:        3 * time.Second,
		SharedCooldown:  300 * time.Millisecond,
		TargetKind:      skills.TargetKindMonster,
		TargetRelation:  skills.TargetRelationAny,
	})

	for slot, skillID := range map[int]string{
		1: "fireball",
		2: "ice-lance",
		3: "meteor",
		4: "arc-beam",
	} {
		_ = d.runtime.Skills().Learn(playerID, skillID, 1)
		_ = d.runtime.Skills().Equip(playerID, slot, skillID)
	}

	_ = d.runtime.Stats().Set(playerID, "mana", stats.Value{Base: 100, Current: 100})
	_ = d.runtime.Stats().Set(playerID, "attack", stats.Value{Base: 18, Current: 18})
	_ = d.runtime.Stats().Set(playerID, "defense", stats.Value{Base: 6, Current: 6})

	_ = d.runtime.Quests().Accept(playerID, demoStarterQuestID, 3)
	_, _ = d.runtime.Achievements().Track(playerID, demoWelcomeAchID, 1, 1)
}

// applyDemoActionProgress 用统一玩家变更入口推进演示任务。
// 这样页面上的移动、普攻和施法都会真实驱动任务面板，而不是静态占位。
func (d *demoServer) applyDemoActionProgress(playerID string) error {
	if playerID == "" {
		return nil
	}
	return d.runtime.ApplyPlayerMutation(playerID, runtime.PlayerMutation{
		QuestProgress: map[string]int{
			demoStarterQuestID: 1,
		},
	})
}

// applyDemoInstanceVictoryProgress 在首次通关时补齐副本任务和成就进度。
// 这样副本不仅有金币掉落，还能把服务层的“任务完成/成就达成”一起展示出来。
func (d *demoServer) applyDemoInstanceVictoryProgress(playerID string) error {
	if playerID == "" {
		return nil
	}
	return d.runtime.ApplyPlayerMutation(playerID, runtime.PlayerMutation{
		AchievementProgress: []runtime.AchievementProgress{
			{AchievementID: "ruins-clear", Delta: 1, Target: 1},
		},
	})
}

// grantDemoReward 把奖励按钮串成一个完整的服务演示动作。
// 一次操作同时覆盖背包、货币、邮件和临时 Buff，让右侧面板能明显看到多服务联动。
func (d *demoServer) grantDemoReward(playerID string) error {
	if err := d.runtime.Inventory().Grant(playerID, "potion", 2); err != nil {
		return err
	}
	if err := d.runtime.Economy().GrantCurrency(playerID, "gold", 100); err != nil {
		return err
	}
	if err := d.runtime.Buffs().Add(playerID, buffs.Entry{
		BuffID:       demoSupplyBuffID,
		SourceID:     "demo-reward",
		Category:     buffs.CategoryBuff,
		Stacks:       1,
		Dispellable:  true,
		Modifiers:    map[string]int{"attack": 4},
		PeriodicHeal: 2,
		TickInterval: 400 * time.Millisecond,
		ExpiresAt:    time.Now().Add(15 * time.Second),
	}); err != nil {
		return err
	}

	message := mail.Message{Subject: "补给已送达", Body: "已发放一份演示奖励，可在右侧面板查看。"}
	message.Attachments = []inventory.ItemStack{
		{ItemID: "gem", Quantity: 3},
	}
	_, err := d.runtime.SendMail(playerID, message)
	return err
}

// claimDemoAchievementReward 负责领取一个已完成成就，并补一份演示奖励。
// 奖励只在第一次领取时发放，避免刷新页面后重复薅同一个成就。
func (d *demoServer) claimDemoAchievementReward(playerID, achievementID string) error {
	before := d.runtime.Achievements().Snapshot(playerID)[achievementID]
	entry, err := d.runtime.Achievements().Claim(playerID, achievementID)
	if err != nil {
		return err
	}
	if before.ClaimedAt.IsZero() && !entry.ClaimedAt.IsZero() {
		return d.runtime.Economy().GrantCurrency(playerID, "gold", 50)
	}
	return nil
}

type demoMonsterSpawn struct {
	ID    string
	X     int
	Y     int
	MaxHP int
}

type demoMonsterDriver struct {
	spawns       []demoMonsterSpawn
	respawnAt    map[string]time.Time
	nextAttackAt map[string]time.Time
	respawnWait  time.Duration
	respawn      bool
	attackRange  int
	attackPower  int
	attackEvery  time.Duration
}

func newDemoMonsterDriver(respawn bool) *demoMonsterDriver {
	return &demoMonsterDriver{
		spawns: []demoMonsterSpawn{
			{ID: "slime-1", X: 6, Y: 2, MaxHP: 40},
			{ID: "slime-2", X: 9, Y: 1, MaxHP: 34},
			{ID: "slime-3", X: 7, Y: 5, MaxHP: 28},
		},
		respawnAt:    map[string]time.Time{},
		nextAttackAt: map[string]time.Time{},
		respawnWait:  1200 * time.Millisecond,
		respawn:      respawn,
		attackRange:  1,
		attackPower:  8,
		attackEvery:  650 * time.Millisecond,
	}
}

func seedDemoMonsters(scene *nano.Scene, spawns []demoMonsterSpawn) {
	for _, spawn := range spawns {
		scene.Enter(nano.NewMonster(spawn.ID, spawn.X, spawn.Y, spawn.MaxHP))
	}
}

// Tick 让演示怪物自动出生并在近战范围内自动攻击。
// 追击移动本身交给通用导航驱动处理，这里只保留演示副本需要的 respawn 与攻击脚本。
func (d *demoMonsterDriver) Tick(scene *nano.Scene) {
	now := time.Now()
	for _, spawn := range d.spawns {
		monster := scene.Actor(spawn.ID)
		switch {
		case monster == nil:
			if d.respawn && (func() bool {
				due := d.respawnAt[spawn.ID]
				return due.IsZero() || !now.Before(due)
			})() {
				scene.Enter(nano.NewMonster(spawn.ID, spawn.X, spawn.Y, spawn.MaxHP))
				delete(d.respawnAt, spawn.ID)
			}
			delete(d.nextAttackAt, spawn.ID)
			continue
		case !monster.Alive():
			if d.respawn {
				if _, exists := d.respawnAt[spawn.ID]; !exists {
					d.respawnAt[spawn.ID] = now.Add(d.respawnWait)
				}
			}
			delete(d.nextAttackAt, spawn.ID)
			continue
		}

		target := scene.FindNearestActor(spawn.ID, nano.ActorKindPlayer, 14)
		if target == nil || !target.Alive() {
			continue
		}

		mx, my := monster.Position()
		tx, ty := target.Position()
		distance := abs(tx-mx) + abs(ty-my)
		if distance <= d.attackRange {
			if due := d.nextAttackAt[spawn.ID]; !due.IsZero() && now.Before(due) {
				continue
			}
			d.nextAttackAt[spawn.ID] = now.Add(d.attackEvery)
			_ = scene.EnqueueAttack(spawn.ID, world.AttackCommand{
				TargetID: target.ID(),
				Damage:   d.attackPower,
			})
			continue
		}
	}
}

func demoInstanceObjective(progress instances.Progress) string {
	switch progress.Status {
	case instances.StatusVictory:
		return "副本已通关，带着奖励返回野外。"
	case instances.StatusDefeat:
		return "挑战失败，重置后重新开打。"
	}
	if progress.CurrentWave >= progress.TotalWaves {
		return "击败守关 Boss，结束这次遗迹挑战。"
	}
	return "清空当前波次的怪物，推进到下一阶段。"
}

func demoInstanceRewardPreview(progress instances.Progress) []string {
	if progress.Status == instances.StatusVictory {
		return []string{"gold x300", "gem x1"}
	}
	return []string{"gold x300", "gem x1"}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
