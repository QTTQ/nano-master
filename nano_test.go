package nano_test

import (
	"context"
	"testing"
	"time"

	nano "github.com/QTTQ/nano-master"
)

func TestRootPackageExposesMinimalGamePath(t *testing.T) {
	content, err := nano.LoadContent([]byte(`{"maps":[{"id":"field","width":8,"height":8,"spawn":{"x":1,"y":1}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	engine, err := nano.NewGame(content, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	scene := engine.Scene("field")
	if scene == nil || engine.World().Scene("game", "field") != scene {
		t.Fatal("content map was not assembled into the game world")
	}
	if _, err := engine.EnterPlayer("field", "hero"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := engine.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := engine.ApplyInput("field", nano.InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(100 * time.Millisecond)
	for scene.AcknowledgedSequence("hero") < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	snapshot, err := engine.Snapshot("field", "hero")
	if err != nil || snapshot.Player.X != 2 || snapshot.AcknowledgedSequence != 1 {
		t.Fatalf("snapshot=%#v err=%v", snapshot, err)
	}
}

func TestLoadContentFromRoot(t *testing.T) {
	content, err := nano.LoadContent([]byte(`{"maps":[{"id":"field","width":8,"height":8,"spawn":{"x":1,"y":1}}]}`))
	if err != nil || len(content.Maps) != 1 {
		t.Fatalf("content=%#v err=%v", content, err)
	}
}
