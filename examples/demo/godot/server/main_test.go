package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/transport"
	"github.com/QTTQ/nano-master/world"
	"github.com/coder/websocket"
)

func TestGodotSessionLoginMoveAndSnapshot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.NewMonster("slime", 2, 0, 5))
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(transport.NewWebSocketHandler(func(sessionCtx context.Context, conn *websocket.Conn) { handleSession(sessionCtx, conn, scene) }))
	defer server.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	login, _ := godot.Encode(godot.MessageLogin, godot.LoginCommand{PlayerID: "hero"})
	if err := conn.Write(ctx, websocket.MessageText, login); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	input, _ := godot.Encode(godot.MessageInput, godot.InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1})
	if err := conn.Write(ctx, websocket.MessageText, input); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot godot.StateSnapshot
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.AcknowledgedSequence != 1 || snapshot.Player.X != 1 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	skill, _ := godot.Encode(godot.MessageSkill, godot.SkillCommand{PlayerID: "hero", Sequence: 2, TargetID: "slime", SkillID: "slash"})
	if err := conn.Write(ctx, websocket.MessageText, skill); err != nil {
		t.Fatal(err)
	}
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	foundDamaged := false
	for _, actor := range snapshot.Actors {
		if actor.ID == "slime" && actor.Health == 2 {
			foundDamaged = true
		}
	}
	if !foundDamaged {
		t.Fatalf("skill result missing from snapshot: %#v", snapshot.Actors)
	}
}
