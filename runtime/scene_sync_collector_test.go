package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/swarm"
)

func TestSceneSyncCollectorBuildsEnterAndUpdateFrames(t *testing.T) {
	scene := world.NewScene("collector-scene", time.Second)
	scene.Enter(world.PlayerEntity("observer"))
	target := scene.Enter(world.NewMonster("slime", 4, 6, 80))

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})

	first, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected first frame to be emitted")
	}
	if len(first.Enter) != 1 {
		t.Fatalf("expected first frame to contain one enter object, got %+v", first)
	}
	if first.Enter[0].ObjectID != "slime" {
		t.Fatalf("expected slime to enter on first frame, got %+v", first.Enter)
	}
	if len(first.Leave) != 0 || len(first.Updates) != 0 {
		t.Fatalf("expected first frame to only contain enter payload, got %+v", first)
	}

	if empty, ok := collector.BuildFrame(scene, scene.SyncView()); ok {
		t.Fatalf("expected unchanged scene to skip empty frame, got %+v", empty)
	}

	target.Move(1, 0)

	second, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected changed actor to produce update frame")
	}
	if len(second.Enter) != 0 || len(second.Leave) != 0 {
		t.Fatalf("expected movement frame to avoid enter/leave payload, got %+v", second)
	}
	if len(second.Updates) != 1 {
		t.Fatalf("expected movement frame to contain one update, got %+v", second)
	}
	if second.Updates[0].ObjectID != "slime" {
		t.Fatalf("expected slime update, got %+v", second.Updates)
	}
	if second.Updates[0].X != 5 || second.Updates[0].Y != 6 {
		t.Fatalf("expected updated position (5,6), got %+v", second.Updates[0])
	}
	if second.Updates[0].Revisions.Transform == 0 {
		t.Fatalf("expected movement to advance transform revision, got %+v", second.Updates[0])
	}
}

func TestSceneSyncCollectorKeepsProtectionPayloadInUpdates(t *testing.T) {
	scene := world.NewScene("collector-protection-scene", time.Second)
	scene.Enter(world.PlayerEntity("observer"))
	target := scene.Enter(world.NewMonster("slime", 4, 6, 80))

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	if _, ok := collector.BuildFrame(scene, scene.SyncView()); !ok {
		t.Fatal("expected bootstrap frame to be emitted")
	}

	target.SetBarrier(15)
	target.SetShield(9)

	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected protection change to emit update frame")
	}
	if len(frame.Updates) != 1 {
		t.Fatalf("expected one protection update, got %+v", frame)
	}
	updateValue := reflect.ValueOf(frame.Updates[0])
	barrierField := updateValue.FieldByName("Barrier")
	shieldField := updateValue.FieldByName("Shield")
	if !barrierField.IsValid() || !shieldField.IsValid() {
		t.Fatalf("expected update payload to expose barrier and shield fields, got %+v", frame.Updates[0])
	}
	if int(barrierField.Int()) != 15 || int(shieldField.Int()) != 9 {
		t.Fatalf("expected protection payload to carry barrier=15 shield=9, got %+v", frame.Updates[0])
	}
	if frame.Updates[0].Revisions.Vital == 0 {
		t.Fatalf("expected protection change to advance vital revision, got %+v", frame.Updates[0])
	}
}

func TestSceneVisibilityRejectsMissingObserverEvenWithoutAOI(t *testing.T) {
	scene := world.NewScene("collector-visibility-scene", time.Second)
	scene.Enter(world.NewMonster("slime", 4, 6, 80))

	if scene.CanObserveActor("missing-observer", "slime") {
		t.Fatal("expected missing observer to be unable to see actor when AOI is disabled")
	}
	if scene.CanObserve("missing-observer", world.ActorMovedEvent{
		ActorID: "slime",
		Kind:    world.ActorKindMonster,
		X:       5,
		Y:       6,
	}) {
		t.Fatal("expected missing observer to be unable to see scene event when AOI is disabled")
	}
}

func TestSceneSyncCollectorFlagsEventWindowMissWithoutAdvancingCursor(t *testing.T) {
	scene := world.NewScene("collector-miss-scene", time.Second)
	scene.Enter(world.PlayerEntity("observer"))
	scene.Enter(world.NewMonster("slime", 4, 6, 80))

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	if _, ok := collector.BuildFrame(scene, scene.SyncView()); !ok {
		t.Fatal("expected bootstrap frame to be emitted")
	}
	before := collector.lastSceneVersion
	beforeFrameVersion := collector.frameVersion

	for i := 0; i < 80; i++ {
		scene.EmitCastStarted("slime", "", "bite", time.Second, time.UnixMilli(int64(i+1)))
	}

	if frame, ok := collector.BuildFrame(scene, scene.SyncView()); ok {
		t.Fatalf("expected event window miss to avoid emitting ordinary frame, got %+v", frame)
	}
	method := reflect.ValueOf(collector).MethodByName("NeedsSnapshotCorrection")
	if !method.IsValid() {
		t.Fatal("expected collector to expose explicit snapshot correction signal")
	}
	results := method.Call(nil)
	if len(results) != 1 || !results[0].Bool() {
		t.Fatal("expected collector to retain explicit snapshot correction signal after event window miss")
	}
	if collector.lastSceneVersion != before {
		t.Fatalf("expected event cursor to stay at %d after miss, got %d", before, collector.lastSceneVersion)
	}
	if collector.frameVersion != beforeFrameVersion {
		t.Fatalf("expected frame version to stay at %d after miss, got %d", beforeFrameVersion, collector.frameVersion)
	}
}

func TestSceneSyncCollectorFiltersMovementEventFromEvents(t *testing.T) {
	scene := world.NewScene("collector-events-scene", 2*time.Millisecond)
	scene.Enter(world.PlayerEntity("observer"))
	scene.Enter(world.NewMonster("slime", 4, 6, 80))

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	if _, ok := collector.BuildFrame(scene, scene.SyncView()); !ok {
		t.Fatal("expected bootstrap frame to be emitted")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("expected scene to start: %v", err)
	}

	scene.EnqueueCommand("slime", world.MoveCommand{DX: 1, DY: 0})
	waitForSceneVersionAtLeast(t, scene, 3)
	scene.EmitCastStarted("slime", "", "bite", time.Second, time.UnixMilli(123))

	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected move and cast to emit frame")
	}
	if len(frame.Updates) != 1 {
		t.Fatalf("expected one structured movement update, got %+v", frame)
	}
	if len(frame.Events) != 1 {
		t.Fatalf("expected only non-duplicated event payload to remain, got %+v", frame)
	}
	if frame.Events[0].Type != "actor_cast_started" {
		t.Fatalf("expected movement event to be filtered and cast event retained, got %+v", frame.Events)
	}
}

func TestSceneSyncCollectorExposesPressureHintOnObserverFrame(t *testing.T) {
	scene := world.NewScene("collector-pressure-scene", time.Second)
	scene.SetAOIRadius(64)
	scene.Enter(world.PlayerEntity("observer"))
	far := scene.Enter(world.PlayerEntity("far-player"))
	far.SetPosition(20, 0)

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected first frame to be emitted")
	}

	hintsField, ok := reflect.TypeOf(frame).FieldByName("Hints")
	if !ok {
		t.Fatalf("expected observer sync frame to expose pressure hints, got %+v", frame)
	}
	if _, ok := hintsField.Type.FieldByName("Pressure"); !ok {
		t.Fatalf("expected observer sync frame hints to expose pressure field, got %s", hintsField.Type)
	}
}

func TestSceneSyncCollectorMarksFarVisibleObjectsWithLayerMetadata(t *testing.T) {
	scene := world.NewScene("collector-layer-scene", time.Second)
	scene.SetAOIRadius(64)
	scene.Enter(world.PlayerEntity("observer"))
	far := scene.Enter(world.PlayerEntity("far-player"))
	far.SetPosition(20, 0)

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected first frame to be emitted")
	}
	if len(frame.Enter) != 1 {
		t.Fatalf("expected exactly one visible object, got %+v", frame.Enter)
	}

	layerField := reflect.ValueOf(frame.Enter[0]).FieldByName("Layer")
	if !layerField.IsValid() {
		t.Fatalf("expected observer object view to expose layer metadata, got %+v", frame.Enter[0])
	}
	if got := layerField.String(); got != string(InterestLayerFar) {
		t.Fatalf("expected far visible object to be tagged as far layer, got %q", got)
	}
}

func TestSceneSyncCollectorEmitsSwarmSummaryWithoutPerUnitExpansion(t *testing.T) {
	scene := world.NewScene("collector-swarm-summary-scene", time.Second)
	scene.Enter(world.PlayerEntity("observer"))

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-alpha",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 2,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 4, Y: 4},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected swarm summary to produce sync frame")
	}

	var swarmSummary reflect.Value
	for _, enter := range frame.Enter {
		field := reflect.ValueOf(enter).FieldByName("Swarm")
		if !field.IsValid() {
			t.Fatalf("expected observer object view to expose swarm summary field, got %+v", enter)
		}
		if field.IsNil() {
			continue
		}
		swarmSummary = field.Elem()
		break
	}
	if !swarmSummary.IsValid() {
		t.Fatalf("expected frame to include swarm summary payload, got %+v", frame.Enter)
	}

	for _, fieldName := range []string{"GroupID", "Anchor", "AliveCount"} {
		if !swarmSummary.FieldByName(fieldName).IsValid() {
			t.Fatalf("expected swarm summary to expose %s, got %+v", fieldName, swarmSummary.Interface())
		}
	}

	payload, err := jsonMarshalForCollectorAssertion(frame)
	if err != nil {
		t.Fatalf("marshal frame: %v", err)
	}
	if strings.Contains(payload, "\"units\":") {
		t.Fatalf("expected swarm summary payload to avoid per-unit expansion, got %s", payload)
	}
}

func TestSceneSyncCollectorAppliesConfiguredPressureHint(t *testing.T) {
	scene := world.NewScene("collector-pressure-hot-scene", time.Second)
	scene.SetAOIRadius(64)
	scene.Enter(world.PlayerEntity("observer"))
	far := scene.Enter(world.PlayerEntity("far-player"))
	far.SetPosition(20, 0)

	collector := newSceneSyncCollector("observer", SceneSyncConfig{
		Pressure: SceneSyncPressureConfig{
			HotDirtyObjectThreshold: 1,
		},
	})
	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected first frame to be emitted")
	}
	if got := reflect.ValueOf(frame).FieldByName("Hints").FieldByName("Pressure").String(); got != string(SceneSyncPressureHot) {
		t.Fatalf("expected hot pressure hint, got %q", got)
	}
}

func TestSceneSyncCollectorEmitsSwarmSummaryUpdateOnRevisionChange(t *testing.T) {
	scene := world.NewScene("collector-swarm-update-scene", time.Second)
	scene.Enter(world.PlayerEntity("observer"))

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-beta",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 2,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 4, Y: 4},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	if _, ok := collector.BuildFrame(scene, scene.SyncView()); !ok {
		t.Fatal("expected first swarm summary frame")
	}

	if _, err := scene.ApplySwarmDamage("swarm-beta", 10); err != nil {
		t.Fatalf("damage swarm: %v", err)
	}

	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatal("expected swarm summary update frame after damage")
	}
	if len(frame.Updates) == 0 {
		t.Fatalf("expected swarm summary update payload, got %+v", frame)
	}
	summary := reflect.ValueOf(frame.Updates[0]).FieldByName("Swarm")
	if !summary.IsValid() || summary.IsNil() {
		t.Fatalf("expected update payload to include swarm summary, got %+v", frame.Updates[0])
	}
	if alive := summary.Elem().FieldByName("AliveCount").Int(); alive >= 3 {
		t.Fatalf("expected damaged swarm alive count to drop, got %d", alive)
	}
}

func jsonMarshalForCollectorAssertion(frame ObserverSyncFrame) (string, error) {
	data, err := json.Marshal(frame)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func waitForSceneVersionAtLeast(t *testing.T, scene *world.Scene, version uint64) {
	t.Helper()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if scene.SyncVersion() >= version {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("expected scene version to reach at least %d, got %d", version, scene.SyncVersion())
}

// TestSceneSyncCollectorsReleasedOnPlayerDisconnect 验证同一玩家反复连接断开后，
// 运行时不会持续保留上一轮会话的观察者收敛器。
// 收敛器持有对象可见集和回放窗口，如果断线不释放，长时间运行会按历史会话数量线性增长。
func TestSceneSyncCollectorsReleasedOnPlayerDisconnect(t *testing.T) {
	r := New()
	zone := world.NewZone("collector-cleanup-zone")
	scene := world.NewScene("collector-cleanup-scene", time.Second)
	zone.AddScene(scene)
	r.World().AddZone(zone)
	scene.Enter(world.NewMonster("collector-cleanup-slime", 4, 6, 80))

	const rounds = 5
	playerID := "collector-cleanup-player"
	var previous *sceneSyncCollector
	for round := 0; round < rounds; round++ {
		conn := connection.NewMemory(fmt.Sprintf("collector-cleanup-conn-%d", round))
		playerCtx := r.gateway.BindPlayer(conn, playerID)
		playerCtx.SetLocation(zone.ID(), scene.ID())
		// 直接进入场景而不启动运行时场景泵，避免后台派发在本测试里制造额外的收敛器。
		if round == 0 {
			scene.EnterPlayer(playerCtx)
		}
		collector := r.ensureSceneSyncCollector(zone.ID(), scene.ID(), playerID)
		if collector == nil {
			t.Fatalf("round %d expected collector to be created", round)
		}
		// 重连必须拿到全新的收敛器，不能复用上一轮会话残留的可见集与回放窗口。
		if previous != nil && collector == previous {
			t.Fatalf("round %d expected a fresh collector after reconnect", round)
		}
		previous = collector
		_, _ = collector.BuildFrame(scene, scene.SyncView())
		if err := r.DisconnectPlayer(playerID); err != nil {
			t.Fatalf("round %d disconnect player: %v", round, err)
		}
		if got := countSceneSyncCollectors(r, "", ""); got != 0 {
			t.Fatalf("round %d expected no collector left after disconnect, got %d", round, got)
		}
	}
}

// TestSceneSyncCollectorReleasedOnSceneTransfer 验证玩家换场景后旧场景的收敛器不会残留。
// 收敛器以玩家为键但保存的是单场景可见集，换场景后旧条目必须立即失效。
func TestSceneSyncCollectorReleasedOnSceneTransfer(t *testing.T) {
	r := New()
	zoneID := "collector-transfer-zone"
	from := world.NewScene("collector-transfer-from", time.Second)
	to := world.NewScene("collector-transfer-to", time.Second)
	zone := world.NewZone(zoneID)
	zone.AddScene(from)
	zone.AddScene(to)
	r.World().AddZone(zone)
	// 源场景需要有可见目标，首帧才会真正写入收敛器状态。
	from.Enter(world.NewMonster("collector-transfer-slime", 4, 6, 80))

	playerID := "collector-transfer-player"
	playerCtx := r.gateway.BindPlayer(connection.NewMemory("collector-transfer-conn"), playerID)
	playerCtx.SetLocation(zoneID, from.ID())
	from.EnterPlayer(playerCtx)
	collector := r.ensureSceneSyncCollector(zoneID, from.ID(), playerID)
	if collector == nil {
		t.Fatal("expected collector to be created")
	}
	_, _ = collector.BuildFrame(from, from.SyncView())

	if _, err := r.TransferPlayer(playerID, zoneID, to.ID()); err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	if got := countSceneSyncCollectors(r, zoneID, from.ID()); got != 0 {
		t.Fatalf("expected no collector left in source scene after transfer, got %d", got)
	}
}

// TestCleanupInstanceSceneArtifactsReleasesSceneCollectors 验证副本场景销毁时，
// 该场景内玩家的收敛器会一并清理，不会跟随场景生命周期继续留在运行时里。
func TestCleanupInstanceSceneArtifactsReleasesSceneCollectors(t *testing.T) {
	r := New()
	zoneID := "collector-scene-cleanup-zone"
	instanceScene := world.NewScene("collector-scene-cleanup-instance", time.Second)
	keepScene := world.NewScene("collector-scene-cleanup-keep", time.Second)
	zone := world.NewZone(zoneID)
	zone.AddScene(instanceScene)
	zone.AddScene(keepScene)
	r.World().AddZone(zone)

	if collector := r.ensureSceneSyncCollector(zoneID, instanceScene.ID(), "cleanup-instance-player"); collector == nil {
		t.Fatal("expected instance scene collector to be created")
	}
	if collector := r.ensureSceneSyncCollector(zoneID, keepScene.ID(), "cleanup-keep-player"); collector == nil {
		t.Fatal("expected kept scene collector to be created")
	}

	r.cleanupInstanceSceneArtifacts("collector-scene-cleanup-instance-id", zoneID, instanceScene.ID())

	if got := countSceneSyncCollectors(r, zoneID, instanceScene.ID()); got != 0 {
		t.Fatalf("expected instance scene collectors to be removed, got %d", got)
	}
	if got := countSceneSyncCollectors(r, zoneID, keepScene.ID()); got != 1 {
		t.Fatalf("expected unrelated scene collector to be kept, got %d", got)
	}
}

// countSceneSyncCollectors 统计运行时当前持有的观察者收敛器数量。
// zoneID 与 sceneID 都为空时统计全部，否则只统计指定场景，供泄漏回归测试断言使用。
func countSceneSyncCollectors(r *Runtime, zoneID, sceneID string) int {
	if r == nil {
		return 0
	}
	count := 0
	r.sceneSyncCollectors.Range(func(_, value interface{}) bool {
		entry, ok := value.(*playerSceneSyncCollector)
		if !ok || entry == nil {
			return true
		}
		if zoneID == "" && sceneID == "" {
			count++
			return true
		}
		if entry.zoneID == zoneID && entry.sceneID == sceneID {
			count++
		}
		return true
	})
	return count
}
