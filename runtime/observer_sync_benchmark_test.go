package runtime

import (
	"fmt"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/world"
	"github.com/QTTQ/nano-masterai/world/swarm"
)

func BenchmarkSceneSyncCollector100Players1000Swarms(b *testing.B) {
	scene := world.NewScene("benchmark-scene", time.Second)
	scene.SetAOIRadius(512)

	observer := scene.Enter(world.PlayerEntity("observer"))
	observer.SetPosition(0, 0)

	for i := 1; i < 100; i++ {
		actor := scene.Enter(world.PlayerEntity(fmt.Sprintf("player-%03d", i)))
		actor.SetPosition((i%10)*6, (i/10)*6)
	}
	for i := 0; i < 1000; i++ {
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

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		collector := newSceneSyncCollector("observer", SceneSyncConfig{})
		if _, ok := collector.BuildFrame(scene); !ok {
			b.Fatal("expected bootstrap frame")
		}
	}
}
