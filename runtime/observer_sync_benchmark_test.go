package runtime

import (
	"fmt"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/swarm"
)

// newSyncBenchmarkScene 构造同步收敛基准用的固定场景。
// 场景只包含一个观察者和大量玩家、怪群，用来把“按观察者复制全场景”的成本放大到可观测。
func newSyncBenchmarkScene(b *testing.B, actorCount, swarmCount int) *world.Scene {
	b.Helper()

	scene := world.NewScene("benchmark-scene", time.Second)
	scene.SetAOIRadius(512)

	observer := scene.Enter(world.PlayerEntity("observer"))
	observer.SetPosition(0, 0)

	for i := 1; i < actorCount; i++ {
		actor := scene.Enter(world.PlayerEntity(fmt.Sprintf("player-%03d", i)))
		actor.SetPosition((i%10)*6, (i/10)*6)
	}
	for i := 0; i < swarmCount; i++ {
		group, err := swarm.NewGroup(swarm.Config{
			GroupID:      fmt.Sprintf("swarm-%04d", i),
			UnitCount:    1,
			UnitMaxHP:    10,
			AttackDamage: 2,
			TargetMode:   swarm.TargetModeNearestPlayer,
			SpawnPoints: []swarm.Point{
				{X: (i % 40) * 4, Y: (i / 40) * 4},
			},
		})
		if err != nil {
			b.Fatalf("new swarm group: %v", err)
		}
		if err := scene.RegisterSwarm(group); err != nil {
			b.Fatalf("register swarm: %v", err)
		}
	}
	return scene
}

func BenchmarkSceneSyncCollector100Players1000Swarms(b *testing.B) {
	scene := newSyncBenchmarkScene(b, 100, 1000)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		collector := newSceneSyncCollector("observer", SceneSyncConfig{})
		if _, ok := collector.BuildFrame(scene, scene.SyncView()); !ok {
			b.Fatal("expected bootstrap frame")
		}
	}
}

// BenchmarkSceneSyncCollectorSteadyState 测量稳态下单个观察者的出帧成本。
// 稳态下没有任何字段变化，增量协议不应该为“检查有没有变化”付出全场景复制的代价。
func BenchmarkSceneSyncCollectorSteadyState(b *testing.B) {
	scene := newSyncBenchmarkScene(b, 100, 1000)

	collector := newSceneSyncCollector("observer", SceneSyncConfig{})
	if _, ok := collector.BuildFrame(scene, scene.SyncView()); !ok {
		b.Fatal("expected bootstrap frame")
	}
	// 视图在这里复用，与运行时一次事件派发内的真实用法一致。
	view := scene.SyncView()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := collector.BuildFrame(scene, view); ok {
			b.Fatal("expected unchanged scene to skip frame")
		}
	}
}

// BenchmarkSceneSyncCollectorBuildView 单独测量场景同步视图的构建成本。
// 它对应“一次事件派发只构建一份视图”的那部分开销，用来对照它被复制到每个观察者时的放大倍数。
func BenchmarkSceneSyncCollectorBuildView(b *testing.B) {
	scene := newSyncBenchmarkScene(b, 100, 1000)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = scene.SyncView()
	}
}
