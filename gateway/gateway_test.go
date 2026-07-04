package gateway_test

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/connection"
	"github.com/QTTQ/nano-masterai/gateway"
	"github.com/QTTQ/nano-masterai/world"
)

func TestGatewayBindsConnectionAndCreatesSceneActor(t *testing.T) {
	gw := gateway.New()
	scene := world.NewScene("field-1", 20*time.Millisecond)

	conn := connection.NewMemory("conn-1")
	player := gw.BindPlayer(conn, "player-1")
	actor := gw.EnterScene(player, scene)

	if player.ConnectionID() != "conn-1" {
		t.Fatalf("expected player context to bind connection")
	}
	if actor.PlayerID() != "player-1" {
		t.Fatalf("expected scene actor to bind player context")
	}
	if scene.ActorCount() != 1 {
		t.Fatalf("expected one actor in scene")
	}
}

func TestGatewayDisconnectClearsBoundConnection(t *testing.T) {
	gw := gateway.New()
	conn := connection.NewMemory("conn-2")
	player := gw.BindPlayer(conn, "player-2")

	if err := gw.Disconnect(conn.ID()); err != nil {
		t.Fatalf("disconnect: %v", err)
	}

	if player.ConnectionID() != "" {
		t.Fatalf("expected disconnect to clear player connection binding")
	}
	if gw.ConnectionCount() != 0 {
		t.Fatalf("expected no live gateway connections after disconnect")
	}
	if !conn.Closed() {
		t.Fatalf("expected disconnect to close the underlying connection")
	}
}
