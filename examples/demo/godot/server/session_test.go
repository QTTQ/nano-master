package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestPlayerSessionSerializesCommandWithConnectionTakeover(t *testing.T) {
	state := &playerSession{inventory: map[string]int{}}
	_, firstGeneration := state.claim(context.Background())
	commandStarted := make(chan struct{})
	releaseCommand := make(chan struct{})
	commandDone := make(chan bool, 1)
	go func() {
		commandDone <- state.applyCommand(firstGeneration, 1, false, func(*playerSession) bool {
			close(commandStarted)
			<-releaseCommand
			return true
		})
	}()
	<-commandStarted

	var takeover sync.WaitGroup
	takeover.Add(1)
	var secondGeneration uint64
	go func() {
		defer takeover.Done()
		_, secondGeneration = state.claim(context.Background())
	}()
	select {
	case <-time.After(20 * time.Millisecond):
	case <-commandDone:
		t.Fatal("command completed before it was released")
	}
	close(releaseCommand)
	if !<-commandDone {
		t.Fatal("active connection command was rejected")
	}
	takeover.Wait()
	if state.applyCommand(firstGeneration, 2, false, func(*playerSession) bool { return true }) {
		t.Fatal("replaced connection still modified the session")
	}
	if !state.active(secondGeneration) {
		t.Fatal("replacement connection is not active")
	}
}

func TestPlayerSessionClaimInvalidatesPreviousConnection(t *testing.T) {
	state := &playerSession{inventory: map[string]int{}}
	firstContext, firstGeneration := state.claim(context.Background())
	secondContext, secondGeneration := state.claim(context.Background())
	if firstGeneration == secondGeneration {
		t.Fatal("connection generation did not advance")
	}
	select {
	case <-firstContext.Done():
	default:
		t.Fatal("previous connection was not cancelled")
	}
	if !state.active(secondGeneration) {
		t.Fatal("new connection is not active")
	}
	select {
	case <-secondContext.Done():
		t.Fatal("new connection was cancelled")
	default:
	}
}

func TestPlayerSessionReleaseOnlyCancelsMatchingConnection(t *testing.T) {
	state := &playerSession{inventory: map[string]int{}}
	_, oldGeneration := state.claim(context.Background())
	currentContext, currentGeneration := state.claim(context.Background())
	state.release(oldGeneration)
	if !state.active(currentGeneration) {
		t.Fatal("old connection released the current connection")
	}
	state.release(currentGeneration)
	select {
	case <-currentContext.Done():
	default:
		t.Fatal("current connection was not cancelled on release")
	}
}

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
