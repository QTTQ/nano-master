package runtime

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/world"
)

// playerRuntimeStateCounts 汇总运行时内所有以玩家 ID 为键的缓存条目数量。
// 断线清理的目标是让这些计数在玩家离场后回到 0，避免会话级状态随重连次数持续累积。
type playerRuntimeStateCounts struct {
	moveTasks          int
	stateSyncCursors   int
	lastDecisions      int
	decisionHistories  int
	activeSkillCasts   int
	combatTransitions  int
	reviveCooldowns    int
	reviveProtections  int
	reviveTimers       int
	safeReviveLocks    int
	safeReviveTimers   int
	pendingReviveKinds int
	sceneCollectors    int
}

// countPlayerRuntimeState 采集当前运行时的玩家态缓存计数，供断线清理回归测试断言使用。
// 这里刻意直接读内部字段而不是走公开查询接口，避免接口自身带回“读取时顺手清理”的副作用。
func countPlayerRuntimeState(r *Runtime, zoneID, sceneID string) playerRuntimeStateCounts {
	counts := playerRuntimeStateCounts{}

	r.moveTaskMu.Lock()
	counts.moveTasks = len(r.moveTasks)
	r.moveTaskMu.Unlock()

	r.syncCursorMu.Lock()
	counts.stateSyncCursors = len(r.stateSyncCursors)
	r.syncCursorMu.Unlock()

	r.stateSyncDecisionMu.Lock()
	counts.lastDecisions = len(r.lastStateSyncDecisions)
	counts.decisionHistories = len(r.stateSyncDecisionHistories)
	r.stateSyncDecisionMu.Unlock()

	r.castMu.Lock()
	counts.activeSkillCasts = len(r.activeSkillCasts)
	r.castMu.Unlock()

	r.combatStateMu.Lock()
	counts.combatTransitions = len(r.lastCombatTransitions)
	r.combatStateMu.Unlock()

	r.reviveCooldownMu.Lock()
	counts.reviveCooldowns = len(r.reviveCooldownUntil)
	r.reviveCooldownMu.Unlock()

	r.reviveProtectionMu.Lock()
	counts.reviveProtections = len(r.reviveProtectionUntil)
	counts.reviveTimers = len(r.reviveProtectionTimers)
	r.reviveProtectionMu.Unlock()

	r.safeReviveActionLockMu.Lock()
	counts.safeReviveLocks = len(r.safeReviveActionLockUntil)
	counts.safeReviveTimers = len(r.safeReviveActionLockTimers)
	counts.pendingReviveKinds = len(r.pendingReviveKinds)
	r.safeReviveActionLockMu.Unlock()

	counts.sceneCollectors = countSceneSyncCollectors(r, zoneID, sceneID)
	return counts
}

// TestDisconnectPlayerClearsPlayerScopedRuntimeState 验证断线时所有按玩家存储的运行态都会被清理。
// 导航任务、同步游标、决策历史、施法、战斗迁移、复活冷却与保护期都属于单次会话状态，
// 留到下一次会话会让重连拿到已经失效的历史数据，也会让长跑进程按会话数量线性增长。
func TestDisconnectPlayerClearsPlayerScopedRuntimeState(t *testing.T) {
	r := New()
	zoneID := "cleanup-state-zone"
	scene := world.NewScene("cleanup-state-scene", time.Second)
	zone := world.NewZone(zoneID)
	zone.AddScene(scene)
	r.World().AddZone(zone)
	scene.Enter(world.NewMonster("cleanup-state-slime", 4, 6, 80))

	playerID := "cleanup-state-player"
	playerCtx := r.gateway.BindPlayer(connection.NewMemory("cleanup-state-conn"), playerID)
	playerCtx.SetLocation(zoneID, scene.ID())
	scene.EnterPlayer(playerCtx)

	now := time.Now()
	r.setMoveTask(moveTask{PlayerID: playerID, ZoneID: zoneID, SceneID: scene.ID()})
	r.setStateSyncCursor(playerID, StateSyncCursor{AckedVersion: 1})
	r.setLastStateSyncDecision(StateSyncDecisionSnapshot{PlayerID: playerID})
	r.castMu.Lock()
	r.activeSkillCasts[playerID] = &activeSkillCast{playerID: playerID}
	r.castMu.Unlock()
	r.setLastCombatStateTransition(playerID, &CombatStateTransition{PlayerID: playerID})
	r.setReviveCooldown(playerID, now.Add(time.Minute))
	r.setReviveProtection(playerID, now.Add(time.Minute))
	r.setSafeReviveActionLock(playerID, now.Add(time.Minute))
	r.setPendingReviveDestinationKind(playerID, ReviveDestinationKindGraveyard)
	if collector := r.ensureSceneSyncCollector(zoneID, scene.ID(), playerID); collector == nil {
		t.Fatal("expected collector to be created")
	}

	// 业务层显式设置的复活落点属于玩家偏好配置，不属于单次会话状态。
	r.SetPlayerReviveDestination(playerID, ReviveDestination{ZoneID: zoneID, SceneID: scene.ID()})

	if err := r.DisconnectPlayer(playerID); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	counts := countPlayerRuntimeState(r, zoneID, scene.ID())
	if counts.moveTasks != 0 ||
		counts.stateSyncCursors != 0 ||
		counts.lastDecisions != 0 ||
		counts.decisionHistories != 0 ||
		counts.activeSkillCasts != 0 ||
		counts.combatTransitions != 0 ||
		counts.reviveCooldowns != 0 ||
		counts.reviveProtections != 0 ||
		counts.reviveTimers != 0 ||
		counts.safeReviveLocks != 0 ||
		counts.safeReviveTimers != 0 ||
		counts.pendingReviveKinds != 0 ||
		counts.sceneCollectors != 0 {
		t.Fatalf("expected all player scoped runtime state to be released, got %+v", counts)
	}

	// 复活落点是业务配置，断线后应保留，不能随会话清理一起丢失。
	if _, ok := r.PlayerReviveDestination(playerID); !ok {
		t.Fatal("expected revive destination to survive disconnect")
	}
}

// TestDisconnectCleanupKeepsCollectorFromReconnectedSession 验证旧会话的断线清理不会误删重连后的新收敛器。
// 断线清理与重连可能并发：重连已经按新连接重建收敛器，旧会话仍按玩家 ID 直接删除就会把新实例一起干掉。
// 这里让两者并发多轮执行，最终必须只剩新会话的收敛器。
func TestDisconnectCleanupKeepsCollectorFromReconnectedSession(t *testing.T) {
	r := New()
	zoneID := "precise-claim-zone"
	scene := world.NewScene("precise-claim-scene", time.Second)
	zone := world.NewZone(zoneID)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	playerID := "precise-claim-player"
	oldConn := connection.NewMemory("precise-claim-old-conn")
	playerCtx := r.gateway.BindPlayer(oldConn, playerID)
	playerCtx.SetLocation(zoneID, scene.ID())
	scene.EnterPlayer(playerCtx)
	if collector := r.ensureSceneSyncCollector(zoneID, scene.ID(), playerID); collector == nil {
		t.Fatal("expected old session collector to be created")
	}

	// 模拟重连：新连接绑定到同一玩家，后续重建的收敛器属于新会话。
	newConn := connection.NewMemory("precise-claim-new-conn")
	r.gateway.BindPlayer(newConn, playerID)

	const rounds = 100
	for round := 0; round < rounds; round++ {
		var wg sync.WaitGroup
		var newCollector *sceneSyncCollector

		wg.Add(2)
		go func() {
			defer wg.Done()
			r.clearPlayerRuntimeState(playerID, oldConn.ID())
		}()
		go func() {
			defer wg.Done()
			newCollector = r.resetSceneSyncCollector(zoneID, scene.ID(), playerID, scene)
		}()
		wg.Wait()

		if newCollector == nil {
			t.Fatalf("round %d expected reconnected collector to be created", round)
		}
		value, ok := r.sceneSyncCollectors.Load(playerID)
		entry, entryOK := value.(*playerSceneSyncCollector)
		if !ok || !entryOK || entry == nil || entry.collector != newCollector {
			t.Fatalf("round %d expected reconnected collector to survive old session cleanup", round)
		}
	}
}

// TestConcurrentSceneDispatchAndDisconnectLeavesNoOrphanCollector 验证并发场景派发与断线交错时不会留下孤儿收敛器。
// 派发会先看到玩家仍在线，再创建收敛器；断线可能恰好在这个间隙完成删除。
// 这里通过多轮并发复现该窗口，断言最终不会残留任何按玩家存储的收敛器。
func TestConcurrentSceneDispatchAndDisconnectLeavesNoOrphanCollector(t *testing.T) {
	r := New()
	zoneID := "orphan-zone"
	scene := world.NewScene("orphan-scene", time.Second)
	zone := world.NewZone(zoneID)
	zone.AddScene(scene)
	r.World().AddZone(zone)
	scene.Enter(world.NewMonster("orphan-slime", 4, 6, 80))

	playerID := "orphan-player"
	const rounds = 200
	for round := 0; round < rounds; round++ {
		conn := connection.NewMemory(fmt.Sprintf("orphan-conn-%d", round))
		playerCtx := r.gateway.BindPlayer(conn, playerID)
		playerCtx.SetLocation(zoneID, scene.ID())
		if scene.Actor(playerID) == nil {
			scene.EnterPlayer(playerCtx)
		}

		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				r.dispatchSceneEvent(zoneID, scene.ID(), scene, world.SceneEvent{
					Version: scene.SyncVersion(),
					Event: world.ActorMovedEvent{
						ActorID: "orphan-slime",
						Kind:    world.ActorKindMonster,
						X:       5,
						Y:       6,
					},
				})
			}
		}()

		if err := r.DisconnectPlayer(playerID); err != nil {
			t.Fatalf("round %d disconnect player: %v", round, err)
		}
		close(stop)
		wg.Wait()

		if got := countSceneSyncCollectors(r, zoneID, scene.ID()); got != 0 {
			t.Fatalf("round %d expected no orphan collector after disconnect, got %d", round, got)
		}
	}
}
