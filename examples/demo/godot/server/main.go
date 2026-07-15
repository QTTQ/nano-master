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
	sessions := newSessionStore()
	handler := transport.NewWebSocketHandler(func(sessionCtx context.Context, conn *websocket.Conn) {
		handleSession(sessionCtx, ctx, conn, field, party, sessions)
	})
	server := transport.NewWSServer(":8080", "/game", handler)
	if err := server.Start(ctx); err != nil {
		log.Fatal(err)
	}
	log.Print("Godot demo server listening on ws://127.0.0.1:8080/game")
	<-ctx.Done()
}

func handleSession(ctx, lifecycleCtx context.Context, conn *websocket.Conn, field *world.Scene, party *game.Party, sessions *sessionStore) {
	playerID := ""
	var state *playerSession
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
			state = sessions.loadOrCreate(playerID, field)
			if state.scene.Actor(playerID) == nil {
				state.scene.Enter(world.PlayerEntity(playerID))
			}
			sendSnapshot(ctx, conn, state.scene, playerID, 0, state.drops, state.inventory)
		case godot.MessageInput:
			if state == nil {
				continue
			}
			var command godot.InputCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplyInput(state.scene, command) != nil {
				continue
			}
			waitForInput(ctx, state.scene)
			sendSnapshot(ctx, conn, state.scene, playerID, command.Sequence, state.drops, state.inventory)
		case godot.MessageSkill:
			if state == nil {
				continue
			}
			var command godot.SkillCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplySkill(state.scene, demoContent, command) != nil {
				continue
			}
			waitForInput(ctx, state.scene)
			if len(state.drops) == 0 {
				if target := state.scene.Actor(command.TargetID); target != nil && !target.Alive() {
					if drop, ok, err := resolveDemoDrop(command.TargetID); err == nil && ok {
						x, y := target.Position()
						state.drops = append(state.drops, godot.DropState{ID: "drop-1", ItemID: drop.ItemID, Quantity: 1, Position: godot.Position{X: x, Y: y}})
					}
				}
			}
			sendSnapshot(ctx, conn, state.scene, playerID, command.Sequence, state.drops, state.inventory)
		case godot.MessagePickup:
			if state == nil {
				continue
			}
			var command godot.PickupCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			state.drops = pickupDrop(state.scene, playerID, command.DropID, state.drops, state.inventory)
			sendSnapshot(ctx, conn, state.scene, playerID, command.Sequence, state.drops, state.inventory)
		case godot.MessageParty:
			if state == nil {
				continue
			}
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
			if state == nil {
				continue
			}
			var command godot.InstanceCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			run, err := world.NewInstanceRunFromContent(demoContent, command.InstanceID, 50*time.Millisecond)
			if err != nil || run.Scene().Start(lifecycleCtx) != nil {
				continue
			}
			state.scene.LeaveActor(playerID)
			state.scene = run.Scene()
			state.scene.Enter(world.PlayerEntity(playerID))
			state.drops = state.drops[:0]
			sendSnapshot(ctx, conn, state.scene, playerID, command.Sequence, state.drops, state.inventory)
		}
	}
}

func resolveDemoDrop(actorID string) (game.DropEntry, bool, error) {
	if _, ok := demoContent.Monster(actorID); ok {
		return world.ResolveMonsterDrop(demoContent, actorID, 0)
	}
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
