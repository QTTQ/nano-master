package main

import (
	"context"
	"encoding/json"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/transport"
	"github.com/QTTQ/nano-master/world"
	"github.com/coder/websocket"
)

var demoContent = game.Content{Skills: []game.Skill{{ID: "slash", Damage: 3}}}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	scene := world.NewScene("field", 50*time.Millisecond)
	scene.Enter(world.NewMonster("slime", 4, 0, 12))
	if err := scene.Start(ctx); err != nil {
		log.Fatal(err)
	}
	handler := transport.NewWebSocketHandler(func(sessionCtx context.Context, conn *websocket.Conn) {
		handleSession(sessionCtx, conn, scene)
	})
	server := transport.NewWSServer(":8080", "/game", handler)
	if err := server.Start(ctx); err != nil {
		log.Fatal(err)
	}
	log.Print("Godot demo server listening on ws://127.0.0.1:8080/game")
	<-ctx.Done()
}

func handleSession(ctx context.Context, conn *websocket.Conn, scene *world.Scene) {
	playerID := ""
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var envelope godot.Envelope
		if json.Unmarshal(data, &envelope) != nil {
			continue
		}
		switch envelope.Type {
		case godot.MessageLogin:
			var login godot.LoginCommand
			if json.Unmarshal(envelope.Payload, &login) != nil || login.Validate() != nil {
				continue
			}
			playerID = login.PlayerID
			if scene.Actor(playerID) == nil {
				scene.Enter(world.PlayerEntity(playerID))
			}
			sendSnapshot(ctx, conn, scene, playerID, 0)
		case godot.MessageInput:
			var command godot.InputCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplyInput(scene, command) != nil {
				continue
			}
			waitForInput(ctx, scene)
			sendSnapshot(ctx, conn, scene, playerID, command.Sequence)
		case godot.MessageSkill:
			var command godot.SkillCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplySkill(scene, demoContent, command) != nil {
				continue
			}
			waitForInput(ctx, scene)
			sendSnapshot(ctx, conn, scene, playerID, command.Sequence)
		}
	}
}

func waitForInput(ctx context.Context, scene *world.Scene) {
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for scene.PendingCommandCount() > 0 {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sendSnapshot(ctx context.Context, conn *websocket.Conn, scene *world.Scene, playerID string, sequence uint64) {
	snapshot, err := godot.BuildStateSnapshot(scene, playerID, sequence)
	if err != nil {
		return
	}
	data, err := godot.Encode(godot.MessageSnapshot, snapshot)
	if err == nil {
		_ = conn.Write(ctx, websocket.MessageText, data)
	}
}
