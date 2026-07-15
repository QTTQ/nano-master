package main

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestSessionStoreReturnsExistingPlayerState(t *testing.T) {
	field := world.NewScene("field", time.Millisecond)
	store := newSessionStore()
	first := store.loadOrCreate("hero", field)
	first.inventory["slime-gel"] = 1
	second := store.loadOrCreate("hero", field)
	if first != second || second.inventory["slime-gel"] != 1 {
		t.Fatal("session state was not retained")
	}
}

func TestReturnToFieldRequiresCompletedInstance(t *testing.T) {
	content := game.Content{
		Maps:      []game.Map{{ID: "cave", Width: 4, Height: 4}},
		Monsters:  []game.Monster{{ID: "boss", MaxHP: 1}},
		Instances: []game.Instance{{ID: "run", MapID: "cave", MaxPlayers: 2, Waves: []game.Wave{{MonsterIDs: []string{"boss"}}}}},
	}
	run, err := world.NewInstanceRunFromContent(content, "run", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	run.Scene().Enter(world.PlayerEntity("hero"))
	run.Scene().Actor("run:wave-1:boss:1").SetHealth(0)
	if err := run.AdvanceWave(); err != nil {
		t.Fatal(err)
	}
	field := world.NewScene("field", time.Millisecond)
	state := &playerSession{scene: run.Scene(), run: run, inventory: map[string]int{}}
	if !returnToField(state, field, "hero") || state.scene != field || state.run != nil {
		t.Fatal("completed instance did not return")
	}
}
