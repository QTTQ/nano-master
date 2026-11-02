package runtime

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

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
