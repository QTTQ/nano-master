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

var demoContent = game.Content{
	Skills:     []game.Skill{{ID: "slash", Damage: 3}},
	Monsters:   []game.Monster{{ID: "slime", MaxHP: 12, DropTableID: "slime-drop"}},
	DropTables: []game.DropTable{{ID: "slime-drop", Entries: []game.DropEntry{{ItemID: "slime-gel", Weight: 1}}}},
	Maps:       []game.Map{{ID: "cave"}},
	Instances:  []game.Instance{{ID: "cave-run", MapID: "cave", MaxPlayers: 4, Waves: []game.Wave{{MonsterIDs: []string{"slime", "slime"}}}}},
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	field := world.NewScene("field", 50*time.Millisecond)
	field.Enter(world.NewMonster("slime", 4, 0, 12))
	if err := field.Start(ctx); err != nil {
		log.Fatal(err)
	}
	party, err := game.NewParty("demo-party", "demo-hero", 8)
	if err != nil {
		log.Fatal(err)
	}
	handler := transport.NewWebSocketHandler(func(sessionCtx context.Context, conn *websocket.Conn) {
		handleSession(sessionCtx, conn, field, party)
	})
	server := transport.NewWSServer(":8080", "/game", handler)
	if err := server.Start(ctx); err != nil {
		log.Fatal(err)
	}
	log.Print("Godot demo server listening on ws://127.0.0.1:8080/game")
	<-ctx.Done()
}

func handleSession(ctx context.Context, conn *websocket.Conn, field *world.Scene, party *game.Party) {
	playerID := ""
	currentScene := field
	drops := make([]godot.DropState, 0, 1)
	inventory := map[string]int{}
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
			var command godot.LoginCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.Validate() != nil {
				continue
			}
			playerID = command.PlayerID
			if currentScene.Actor(playerID) == nil {
				currentScene.Enter(world.PlayerEntity(playerID))
			}
			sendSnapshot(ctx, conn, currentScene, playerID, 0, drops, inventory)
		case godot.MessageInput:
			var command godot.InputCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplyInput(currentScene, command) != nil {
				continue
			}
			waitForInput(ctx, currentScene)
			sendSnapshot(ctx, conn, currentScene, playerID, command.Sequence, drops, inventory)
		case godot.MessageSkill:
			var command godot.SkillCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplySkill(currentScene, demoContent, command) != nil {
				continue
			}
			waitForInput(ctx, currentScene)
			if len(drops) == 0 {
				if target := currentScene.Actor(command.TargetID); target != nil && !target.Alive() {
					if drop, ok, err := resolveDemoDrop(command.TargetID); err == nil && ok {
						x, y := target.Position()
						drops = append(drops, godot.DropState{ID: "drop-1", ItemID: drop.ItemID, Quantity: 1, Position: godot.Position{X: x, Y: y}})
					}
				}
			}
			sendSnapshot(ctx, conn, currentScene, playerID, command.Sequence, drops, inventory)
		case godot.MessagePickup:
			var command godot.PickupCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			drops = pickupDrop(currentScene, playerID, command.DropID, drops, inventory)
			sendSnapshot(ctx, conn, currentScene, playerID, command.Sequence, drops, inventory)
		case godot.MessageParty:
			var command godot.PartyCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			if party == nil || party.Add(playerID) != nil {
				continue
			}
			response, err := godot.Encode(godot.MessageParty, godot.PartyState{LeaderID: party.LeaderID(), Members: party.Members()})
			if err == nil {
				_ = conn.Write(ctx, websocket.MessageText, response)
			}
		case godot.MessageInstance:
			var command godot.InstanceCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			run, err := world.NewInstanceRunFromContent(demoContent, command.InstanceID, 50*time.Millisecond)
			if err != nil || run.Scene().Start(ctx) != nil {
				continue
			}
			currentScene.LeaveActor(playerID)
			currentScene = run.Scene()
			currentScene.Enter(world.PlayerEntity(playerID))
			drops = drops[:0]
			sendSnapshot(ctx, conn, currentScene, playerID, command.Sequence, drops, inventory)
		}
	}
}

func resolveDemoDrop(actorID string) (game.DropEntry, bool, error) {
	if _, ok := demoContent.Monster(actorID); ok {
		return world.ResolveMonsterDrop(demoContent, actorID, 0)
	}
	// 副本运行时 ID 中保留模板 ID，演示中统一使用 slime 模板。
	return world.ResolveMonsterDrop(demoContent, "slime", 0)
}

func pickupDrop(scene *world.Scene, playerID, dropID string, drops []godot.DropState, inventory map[string]int) []godot.DropState {
	player := scene.Actor(playerID)
	if player == nil {
		return drops
	}
	px, py := player.Position()
	for index, drop := range drops {
		if drop.ID != dropID || abs(px-drop.Position.X)+abs(py-drop.Position.Y) > 1 {
			continue
		}
		inventory[drop.ItemID] += drop.Quantity
		return append(drops[:index], drops[index+1:]...)
	}
	return drops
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

func sendSnapshot(ctx context.Context, conn *websocket.Conn, scene *world.Scene, playerID string, sequence uint64, drops []godot.DropState, inventory map[string]int) {
	snapshot, err := godot.BuildStateSnapshot(scene, playerID, sequence)
	if err != nil {
		return
	}
	snapshot.Drops = append([]godot.DropState(nil), drops...)
	snapshot.Inventory = make(map[string]int, len(inventory))
	for itemID, quantity := range inventory {
		snapshot.Inventory[itemID] = quantity
	}
	data, err := godot.Encode(godot.MessageSnapshot, snapshot)
	if err == nil {
		_ = conn.Write(ctx, websocket.MessageText, data)
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
