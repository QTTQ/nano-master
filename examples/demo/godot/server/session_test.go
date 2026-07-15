package main

import (
	"testing"
	"time"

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
