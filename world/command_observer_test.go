package world

import (
	"context"
	"sync"
	"testing"
	"time"
)

// recordingObserver 用于验证命令观察扩展点。
// 它记录收到的全部命令消费通知，供测试断言顺序与内容。
type recordingObserver struct {
	mu       sync.Mutex
	records  []commandRecord
	sequence []uint64
}

type commandRecord struct {
	actorID string
	kind    CommandKind
	applied bool
}

func (o *recordingObserver) OnCommandConsumed(actorID string, kind CommandKind, sequence uint64, applied bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.records = append(o.records, commandRecord{actorID: actorID, kind: kind, applied: applied})
	o.sequence = append(o.sequence, sequence)
}

func (o *recordingObserver) snapshot() ([]commandRecord, []uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	records := make([]commandRecord, len(o.records))
	copy(records, o.records)
	sequence := make([]uint64, len(o.sequence))
	copy(sequence, o.sequence)
	return records, sequence
}

// TestSceneNotifiesCommandObserverOnAttack 验证攻击命令被消费后会通知观察者。
// 这是回合制 Driver 感知"玩家已行动"的唯一依据。
func TestSceneNotifiesCommandObserverOnAttack(t *testing.T) {
	scene := NewScene("observer-attack", 10*time.Millisecond)
	observer := &recordingObserver{}
	scene.SetCommandObserver(observer)

	scene.Enter(PlayerEntity("hero"))
	scene.Enter(NewMonster("slime", 1, 1, 50))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if err := scene.EnqueueSequencedAttack("hero", 1, AttackCommand{TargetID: "slime", Damage: 5}); err != nil {
		t.Fatalf("enqueue attack: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		records, _ := observer.snapshot()
		return len(records) == 1
	})

	records, sequence := observer.snapshot()
	if records[0].actorID != "hero" {
		t.Fatalf("actor id = %q, want hero", records[0].actorID)
	}
	if records[0].kind != CommandKindAttack {
		t.Fatalf("command kind = %q, want %q", records[0].kind, CommandKindAttack)
	}
	if !records[0].applied {
		t.Fatal("attack should be reported as applied")
	}
	if sequence[0] != 1 {
		t.Fatalf("sequence = %d, want 1", sequence[0])
	}
}

// TestSceneNotifiesCommandObserverOnEveryKind 验证各类命令都会通知观察者。
// 回合制需要区分移动、攻击、治疗、护盾、复活和技能，不能只识别攻击。
func TestSceneNotifiesCommandObserverOnEveryKind(t *testing.T) {
	scene := NewScene("observer-kinds", 10*time.Millisecond)
	observer := &recordingObserver{}
	scene.SetCommandObserver(observer)

	scene.Enter(PlayerEntity("hero"))
	scene.Enter(NewMonster("slime", 1, 1, 50))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	sequence := uint64(0)
	next := func() uint64 {
		sequence++
		return sequence
	}

	if err := scene.EnqueueSequencedMove("hero", next(), MoveCommand{DX: 1, DY: 0}); err != nil {
		t.Fatalf("enqueue move: %v", err)
	}
	if err := scene.EnqueueSequencedAttack("hero", next(), AttackCommand{TargetID: "slime", Damage: 3}); err != nil {
		t.Fatalf("enqueue attack: %v", err)
	}
	if err := scene.EnqueueHeal("hero", HealCommand{TargetID: "hero", Amount: 2}); err != nil {
		t.Fatalf("enqueue heal: %v", err)
	}
	if err := scene.EnqueueShield("hero", ShieldCommand{TargetID: "hero", Amount: 4}); err != nil {
		t.Fatalf("enqueue shield: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		records, _ := observer.snapshot()
		return len(records) >= 4
	})

	records, _ := observer.snapshot()
	kinds := make(map[CommandKind]bool, len(records))
	for _, record := range records {
		kinds[record.kind] = true
	}
	for _, want := range []CommandKind{CommandKindMove, CommandKindAttack, CommandKindHeal, CommandKindShield} {
		if !kinds[want] {
			t.Fatalf("missing command kind %q, got %v", want, kinds)
		}
	}
}

// TestSceneReportsRejectedCommandAsNotApplied 验证被拒绝的命令也会通知，且 applied 为 false。
// 回合制必须知道"玩家尝试行动但被拒绝"，否则会一直等待一个永远不会到来的行动。
func TestSceneReportsRejectedCommandAsNotApplied(t *testing.T) {
	scene := NewScene("observer-rejected", 10*time.Millisecond)
	observer := &recordingObserver{}
	scene.SetCommandObserver(observer)

	scene.Enter(PlayerEntity("hero"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	// 目标不存在，攻击会被场景拒绝。
	if err := scene.EnqueueSequencedAttack("hero", 1, AttackCommand{TargetID: "ghost", Damage: 5}); err != nil {
		t.Fatalf("enqueue attack: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		records, _ := observer.snapshot()
		return len(records) == 1
	})

	records, _ := observer.snapshot()
	if records[0].applied {
		t.Fatal("attack against missing target should be reported as not applied")
	}
	if records[0].kind != CommandKindAttack {
		t.Fatalf("command kind = %q, want %q", records[0].kind, CommandKindAttack)
	}
}

// TestSceneWithoutCommandObserverKeepsBehavior 验证未设置观察者时行为完全不变。
// 这是"加扩展点不破坏原有功能"的核心保证。
func TestSceneWithoutCommandObserverKeepsBehavior(t *testing.T) {
	scene := NewScene("observer-absent", 10*time.Millisecond)
	scene.Enter(PlayerEntity("hero"))
	scene.Enter(NewMonster("slime", 1, 1, 50))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if err := scene.EnqueueSequencedAttack("hero", 1, AttackCommand{TargetID: "slime", Damage: 5}); err != nil {
		t.Fatalf("enqueue attack: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		actor := scene.Actor("slime")
		return actor != nil && actor.Health() == 45
	})

	if actor := scene.Actor("slime"); actor.Health() != 45 {
		t.Fatalf("slime health = %d, want 45", actor.Health())
	}
}

// TestSceneSetCommandObserverReplacesPrevious 验证重复设置观察者时后者生效。
// 这让运行时可以在不重建场景的情况下替换回合管理器。
func TestSceneSetCommandObserverReplacesPrevious(t *testing.T) {
	scene := NewScene("observer-replace", 10*time.Millisecond)
	first := &recordingObserver{}
	second := &recordingObserver{}
	scene.SetCommandObserver(first)
	scene.SetCommandObserver(second)

	scene.Enter(PlayerEntity("hero"))
	scene.Enter(NewMonster("slime", 1, 1, 50))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if err := scene.EnqueueSequencedAttack("hero", 1, AttackCommand{TargetID: "slime", Damage: 5}); err != nil {
		t.Fatalf("enqueue attack: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		records, _ := second.snapshot()
		return len(records) == 1
	})

	firstRecords, _ := first.snapshot()
	if len(firstRecords) != 0 {
		t.Fatalf("replaced observer should not receive commands, got %d", len(firstRecords))
	}
}

// TestSceneEmitPublishesCustomEvent 验证外部包可以通过 Emit 发布自定义事件。
// 回合制包在 world 之外，必须有公开出口发布回合事件。
func TestSceneEmitPublishesCustomEvent(t *testing.T) {
	scene := NewScene("emit-custom", 10*time.Millisecond)
	scene.Enter(PlayerEntity("hero"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	before := scene.SyncVersion()
	scene.Emit(probeEvent{Message: "turn-started"})

	// 场景事件通道里可能残留进入场景等既有事件，这里只取自定义事件。
	event := waitForEvent(t, scene, 2*time.Second, func(event SceneEvent) bool {
		_, ok := event.Event.(probeEvent)
		return ok
	})
	if event == nil {
		t.Fatal("expected probeEvent in scene event stream")
	}
	probe, ok := event.Event.(probeEvent)
	if !ok {
		t.Fatalf("event type = %T, want probeEvent", event.Event)
	}
	if probe.Message != "turn-started" {
		t.Fatalf("event message = %q, want turn-started", probe.Message)
	}
	if event.Version <= before {
		t.Fatalf("event version = %d, want greater than %d", event.Version, before)
	}
}

// TestSceneEmitNilEventIsIgnored 验证 Emit 传入 nil 时不会污染事件流。
func TestSceneEmitNilEventIsIgnored(t *testing.T) {
	scene := NewScene("emit-nil", 10*time.Millisecond)
	scene.Enter(PlayerEntity("hero"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	before := scene.SyncVersion()
	scene.Emit(nil)
	if scene.SyncVersion() != before {
		t.Fatalf("sync version = %d, want unchanged %d", scene.SyncVersion(), before)
	}
}

// TestSceneEmitNilSceneIsSafe 验证在 nil 场景上调用 Emit 不会 panic。
func TestSceneEmitNilSceneIsSafe(t *testing.T) {
	var scene *Scene
	scene.Emit(probeEvent{Message: "ignored"})
	scene.SetCommandObserver(&recordingObserver{})
}

// probeEvent 是测试用的自定义事件，用于验证 Emit 通道。
type probeEvent struct {
	Message string `json:"message"`
}

// EventType 返回事件类型。
func (probeEvent) EventType() string {
	return "probe_event"
}

// waitForCondition 轮询等待条件成立，超时则失败。
func waitForCondition(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// drainEvents 从场景事件通道读取指定数量的事件。
func drainEvents(t *testing.T, scene *Scene, want int, timeout time.Duration) []SceneEvent {
	t.Helper()
	collected := make([]SceneEvent, 0, want)
	deadline := time.Now().Add(timeout)
	for len(collected) < want && time.Now().Before(deadline) {
		select {
		case event := <-scene.Events():
			collected = append(collected, event)
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	return collected
}

// waitForEvent 从场景事件通道读取第一个满足条件的事件。
// 场景事件流里可能混有进入场景等既有事件，测试只关心目标事件。
func waitForEvent(t *testing.T, scene *Scene, timeout time.Duration, match func(SceneEvent) bool) *SceneEvent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case event := <-scene.Events():
			if match(event) {
				found := event
				return &found
			}
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	return nil
}
