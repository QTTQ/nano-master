package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"os/signal"
	"sync"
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
	instanceManager := world.NewInstanceManager(content, 50*time.Millisecond)
	metrics := transport.NewMetricsCollector()
	handler := transport.NewManagedWebSocketHandler(transport.WebSocketConfig{
		MaxConnections:           256,
		MaxConnectionsPerIP:      32,
		MessagesPerSecond:        60,
		MessageBurst:             30,
		IPMessagesPerSecond:      180,
		IPMessageBurst:           90,
		AccountMessagesPerSecond: 90,
		AccountMessageBurst:      45,
		OutboundQueueSize:        64,
		WriteTimeout:             2 * time.Second,
		SlowClientTimeout:        500 * time.Millisecond,
		IdleTimeout:              20 * time.Second,
		CircuitBreaker:           transport.NewCircuitBreaker(5, 5*time.Second),
		Metrics:                  metrics,
	}, func(sessionCtx context.Context, conn *transport.ManagedWebSocketConn) {
		handleSession(sessionCtx, ctx, conn, field, content, party, sessions, instanceManager)
	})
	server := transport.NewWSServer(":8080", "/game", handler)
	if err := server.Start(ctx); err != nil {
		log.Fatal(err)
	}
	log.Print("Godot demo server listening on ws://127.0.0.1:8080/game")
	<-ctx.Done()
}

func handleSession(ctx, lifecycleCtx context.Context, conn sessionTransport, field *world.Scene, content game.Content, party *game.Party, sessions *sessionStore, instances *world.InstanceManager) {
	playerID := ""
	var state *playerSession
	var generation uint64
	writer := &sessionWriter{conn: conn}
	defer func() {
		if state != nil {
			state.release(generation)
		}
	}()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			if errors.Is(err, transport.ErrMessageRateLimited) {
				continue
			}
			return
		}
		var envelope godot.Envelope
		if json.Unmarshal(data, &envelope) != nil {
			continue
		}
		switch envelope.Type {
		case godot.MessageLogin:
			if state != nil {
				continue
			}
			var command godot.LoginCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.Validate() != nil {
				continue
			}
			playerID = command.PlayerID
			if setter, ok := conn.(interface{ SetRateKey(string) }); ok {
				setter.SetRateKey(playerID)
			}
			state = sessions.loadOrCreate(playerID, field)
			ctx, generation = state.claim(ctx)
			state.mu.Lock()
			if state.scene.Actor(playerID) == nil {
				state.scene.Enter(world.PlayerEntity(playerID))
				if err := world.ConfigurePlayerSkillsFromContent(state.scene, playerID, content); err != nil {
					state.mu.Unlock()
					return
				}
			}
			state.ensureDropDriverLocked(state.scene, content)
			state.mu.Unlock()
			if sendSessionSnapshot(ctx, writer, state, playerID) {
				go pushSessionSnapshots(ctx, writer, state, playerID, generation)
			}
		case godot.MessageInput:
			if state == nil || !state.active(generation) {
				continue
			}
			var command godot.InputCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			var scene *world.Scene
			if !state.applyCommand(generation, command.Sequence, false, func(current *playerSession) bool {
				scene = current.scene
				return godot.ApplyInput(scene, command) == nil
			}) {
				sendSessionSnapshot(ctx, writer, state, playerID)
				continue
			}
			waitForSequence(ctx, scene, playerID, command.Sequence)
			state.acknowledgeSequence(generation, scene.AcknowledgedSequence(playerID))
			sendSessionSnapshot(ctx, writer, state, playerID)
		case godot.MessageSkill:
			if state == nil || !state.active(generation) {
				continue
			}
			var command godot.SkillCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID {
				continue
			}
			var scene *world.Scene
			if !state.applyCommand(generation, command.Sequence, false, func(current *playerSession) bool {
				scene = current.scene
				return godot.ApplySkill(scene, content, command) == nil
			}) {
				sendSessionSnapshot(ctx, writer, state, playerID)
				continue
			}
			waitForSequence(ctx, scene, playerID, command.Sequence)
			state.acknowledgeSequence(generation, scene.AcknowledgedSequence(playerID))
			sendSessionSnapshot(ctx, writer, state, playerID)
		case godot.MessagePickup:
			if state == nil || !state.active(generation) {
				continue
			}
			var command godot.PickupCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			if !state.applyCommand(generation, command.Sequence, true, func(current *playerSession) bool {
				current.drops = pickupDrop(current.scene, playerID, command.DropID, current.drops, current.inventory)
				return true
			}) {
				sendSessionSnapshot(ctx, writer, state, playerID)
				continue
			}
			sendSessionSnapshot(ctx, writer, state, playerID)
		case godot.MessageParty:
			if state == nil || !state.active(generation) {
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
				_ = writer.write(ctx, response)
			}
		case godot.MessageInstance:
			if state == nil || !state.active(generation) {
				continue
			}
			var command godot.InstanceCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			if party == nil || !party.Has(playerID) || instances == nil {
				continue
			}
			if !state.applyCommand(generation, command.Sequence, true, func(current *playerSession) bool {
				run, _, err := instances.Join(lifecycleCtx, party.ID(), command.InstanceID, playerID)
				if err != nil {
					return false
				}
				if current.run == run {
					return true
				}
				if _, err := current.scene.TransferActorTo(run.Scene(), playerID); err != nil {
					return false
				}
				current.scene = run.Scene()
				current.run = run
				current.instanceGroupID = party.ID()
				current.ensureDropDriverLocked(current.scene, content)
				current.drops = current.drops[:0]
				return true
			}) {
				continue
			}
			sendSessionSnapshot(ctx, writer, state, playerID)
		case godot.MessageReturn:
			if state == nil || !state.active(generation) {
				continue
			}
			var command godot.ReturnCommand
			if json.Unmarshal(envelope.Payload, &command) != nil || command.PlayerID != playerID || command.Validate() != nil {
				continue
			}
			groupID := ""
			if state.applyCommand(generation, command.Sequence, true, func(current *playerSession) bool {
				groupID = current.instanceGroupID
				return returnToFieldLocked(current, field, playerID)
			}) {
				if instances != nil && groupID != "" {
					instances.Leave(groupID, playerID)
				}
				sendSessionSnapshot(ctx, writer, state, playerID)
			}
		case godot.MessageHeartbeat:
			var command godot.HeartbeatCommand
			if json.Unmarshal(envelope.Payload, &command) != nil {
				continue
			}
			response, err := godot.Encode(godot.MessageHeartbeatAck, godot.HeartbeatAck{
				ClientTime: command.ClientTime,
				ServerTime: time.Now().UnixMilli(),
			})
			if err == nil {
				_ = writer.write(ctx, response)
			}
		}
	}
}

type sessionWriter struct {
	mu   sync.Mutex
	conn sessionTransport
}

type sessionTransport interface {
	Read(context.Context) (websocket.MessageType, []byte, error)
	Send(context.Context, websocket.MessageType, []byte) error
}

func (w *sessionWriter) write(ctx context.Context, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conn.Send(ctx, websocket.MessageText, data)
}

func pushSessionSnapshots(ctx context.Context, writer *sessionWriter, state *playerSession, playerID string, generation uint64) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !state.active(generation) || !sendSessionSnapshot(ctx, writer, state, playerID) {
				return
			}
		}
	}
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

func waitForSequence(ctx context.Context, scene *world.Scene, playerID string, sequence uint64) {
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for scene.AcknowledgedSequence(playerID) < sequence {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sendSessionSnapshot(ctx context.Context, writer *sessionWriter, state *playerSession, playerID string) bool {
	state.mu.Lock()
	scene := state.scene
	sequence := state.acknowledgedSequence
	if sceneSequence := scene.AcknowledgedSequence(playerID); sceneSequence > sequence {
		sequence = sceneSequence
		state.acknowledgedSequence = sceneSequence
	}
	snapshot, err := godot.BuildStateSnapshot(scene, playerID, sequence)
	if err != nil {
		state.mu.Unlock()
		return false
	}
	snapshot.Drops = append([]godot.DropState(nil), state.drops...)
	snapshot.Inventory = make(map[string]int, len(state.inventory))
	for itemID, quantity := range state.inventory {
		snapshot.Inventory[itemID] = quantity
	}
	if state.run != nil {
		snapshot.Instance = &godot.InstanceState{ID: scene.ID(), Wave: state.run.Wave(), Completed: state.run.Completed()}
	}
	state.mu.Unlock()
	data, err := godot.Encode(godot.MessageSnapshot, snapshot)
	if err != nil {
		return false
	}
	return writer.write(ctx, data) == nil
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
