package main

import (
	"context"
	_ "embed"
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

//go:embed content.json
var demoContentJSON []byte

func loadDemoContent() (game.Content, error) { return game.Load(demoContentJSON) }

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	content, err := loadDemoContent()
	if err != nil {
		log.Fatal(err)
	}
	fieldDefinition, ok := content.Map("field")
	if !ok {
		log.Fatal("field map content not found")
	}
	field, err := world.NewSceneFromMapContent(fieldDefinition, 50*time.Millisecond)
	if err != nil {
		log.Fatal(err)
	}
	monster, err := world.NewMonsterFromContent(content.Monsters[0])
	if err != nil {
		log.Fatal(err)
	}
	field.Enter(monster)
	if err := field.Start(ctx); err != nil {
		log.Fatal(err)
	}
	party, err := game.NewParty("demo-party", "demo-hero", 8)
	if err != nil {
		log.Fatal(err)
	}
	sessions := newSessionStore()
	handler := transport.NewWebSocketHandler(func(sessionCtx context.Context, conn *websocket.Conn) {
		handleSession(sessionCtx, ctx, conn, field, content, party, sessions)
	})
	server := transport.NewWSServer(":8080", "/game", handler)
	if err := server.Start(ctx); err != nil {
		log.Fatal(err)
	}
	log.Print("Godot demo server listening on ws://127.0.0.1:8080/game")
	<-ctx.Done()
}

func handleSession(ctx, lifecycleCtx context.Context, conn *websocket.Conn, field *world.Scene, content game.Content, party *game.Party, sessions *sessionStore) {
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
			sendSessionSnapshot(ctx, conn, state, playerID, 0)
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
			sendSessionSnapshot(ctx, conn, state, playerID, command.Sequence)
		case godot.MessageSkill:
			if state == nil {
				continue
			}
			var command godot.SkillCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			if godot.ApplySkill(state.scene, content, command) != nil {
				continue
			}
			waitForInput(ctx, state.scene)
			target := state.scene.Actor(command.TargetID)
			died := target != nil && !target.Alive()
			if len(state.drops) == 0 && died {
				if drop, ok, err := resolveDemoDrop(content, command.TargetID); err == nil && ok {
					x, y := target.Position()
					state.drops = append(state.drops, godot.DropState{ID: "drop-1", ItemID: drop.ItemID, Quantity: 1, Position: godot.Position{X: x, Y: y}})
				}
			}
			if died && state.run != nil {
				_ = state.run.AdvanceWave()
			}
			sendSessionSnapshot(ctx, conn, state, playerID, command.Sequence)
		case godot.MessagePickup:
			if state == nil {
				continue
			}
			var command godot.PickupCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			state.drops = pickupDrop(state.scene, playerID, command.DropID, state.drops, state.inventory)
			sendSessionSnapshot(ctx, conn, state, playerID, command.Sequence)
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
			run, err := world.NewInstanceRunFromContent(content, command.InstanceID, 50*time.Millisecond)
			if err != nil || run.Scene().Start(lifecycleCtx) != nil {
				continue
			}
			state.scene.LeaveActor(playerID)
			state.scene = run.Scene()
			state.run = run
			state.scene.Enter(world.PlayerEntity(playerID))
			state.drops = state.drops[:0]
			sendSessionSnapshot(ctx, conn, state, playerID, command.Sequence)
		case godot.MessageReturn:
			if state == nil {
				continue
			}
			var command godot.ReturnCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			if returnToField(state, field, playerID) {
				sendSessionSnapshot(ctx, conn, state, playerID, command.Sequence)
			}
		}
	}
}

func resolveDemoDrop(content game.Content, actorID string) (game.DropEntry, bool, error) {
	if _, ok := content.Monster(actorID); ok {
		return world.ResolveMonsterDrop(content, actorID, 0)
	}
	return world.ResolveMonsterDrop(content, "slime", 0)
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

func sendSessionSnapshot(ctx context.Context, conn *websocket.Conn, state *playerSession, playerID string, sequence uint64) {
	snapshot, err := godot.BuildStateSnapshot(state.scene, playerID, sequence)
	if err != nil {
		return
	}
	snapshot.Drops = append([]godot.DropState(nil), state.drops...)
	snapshot.Inventory = make(map[string]int, len(state.inventory))
	for itemID, quantity := range state.inventory {
		snapshot.Inventory[itemID] = quantity
	}
	if state.run != nil {
		snapshot.Instance = &godot.InstanceState{ID: state.scene.ID(), Wave: state.run.Wave(), Completed: state.run.Completed()}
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
