package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/transport"
	"github.com/QTTQ/nano-master/world"
)

func TestGodotSessionLoginMoveAndSnapshot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.NewMonster("slime", 2, 0, 3))
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	party, err := game.NewParty("party", "leader", 8)
	if err != nil {
		t.Fatal(err)
	}
	content, err := loadDemoContent()
	if err != nil {
		t.Fatal(err)
	}
	sessions := newSessionStore()
	instanceManager := world.NewInstanceManager(content, 50*time.Millisecond)
	server := httptest.NewServer(transport.NewManagedWebSocketHandler(transport.WebSocketConfig{
		MaxConnections:           8,
		MaxConnectionsPerIP:      4,
		MessagesPerSecond:        120,
		MessageBurst:             32,
		AccountMessagesPerSecond: 120,
		AccountMessageBurst:      32,
		OutboundQueueSize:        16,
		WriteTimeout:             time.Second,
		SlowClientTimeout:        100 * time.Millisecond,
	}, func(sessionCtx context.Context, conn *transport.ManagedWebSocketConn) {
		handleSession(sessionCtx, ctx, conn, scene, content, party, sessions, instanceManager)
	}))
	defer server.Close()
	conn, _, err := transport.Dial(ctx, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	login, _ := godot.Encode(godot.MessageLogin, godot.LoginCommand{PlayerID: "hero"})
	if err := conn.Write(ctx, transport.MessageText, login); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	input, _ := godot.Encode(godot.MessageInput, godot.InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1})
	if err := conn.Write(ctx, transport.MessageText, input); err != nil {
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
	if err := conn.Write(ctx, transport.MessageText, skill); err != nil {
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
		if actor.ID == "slime" && actor.Health == 0 {
			foundDamaged = true
		}
	}
	if !foundDamaged {
		t.Fatalf("skill result missing from snapshot: %#v", snapshot.Actors)
	}
	if snapshot.Resource != 19 {
		t.Fatalf("skill resource = %d, want 19", snapshot.Resource)
	}
	if len(snapshot.Drops) != 1 || snapshot.Drops[0].ItemID != "slime-gel" {
		t.Fatalf("drops = %#v", snapshot.Drops)
	}
	pickup, _ := godot.Encode(godot.MessagePickup, godot.PickupCommand{PlayerID: "hero", Sequence: 3, DropID: snapshot.Drops[0].ID})
	if err := conn.Write(ctx, transport.MessageText, pickup); err != nil {
		t.Fatal(err)
	}
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Drops) != 0 || snapshot.Inventory["slime-gel"] != 1 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	repeatedSkill, _ := godot.Encode(godot.MessageSkill, godot.SkillCommand{PlayerID: "hero", Sequence: 4, TargetID: "slime", SkillID: "slash"})
	if err := conn.Write(ctx, transport.MessageText, repeatedSkill); err != nil {
		t.Fatal(err)
	}
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Drops) != 0 || snapshot.Inventory["slime-gel"] != 1 {
		t.Fatalf("dead monster emitted another drop: %#v", snapshot)
	}
	if actor := scene.Actor("hero"); actor == nil {
		t.Fatal("hero missing before instance transfer")
	} else {
		actor.SetHealth(55)
	}
	partyCommand, _ := godot.Encode(godot.MessageParty, godot.PartyCommand{PlayerID: "hero", Action: godot.PartyActionJoin})
	if err := conn.Write(ctx, transport.MessageText, partyCommand); err != nil {
		t.Fatal(err)
	}
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var partyState godot.PartyState
	if err := godot.Decode(data, godot.MessageParty, &partyState); err != nil {
		t.Fatal(err)
	}
	if len(partyState.Members) != 2 {
		t.Fatalf("party = %#v", partyState)
	}
	instanceCommand, _ := godot.Encode(godot.MessageInstance, godot.InstanceCommand{PlayerID: "hero", Sequence: 5, InstanceID: "cave-run"})
	if err := conn.Write(ctx, transport.MessageText, instanceCommand); err != nil {
		t.Fatal(err)
	}
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.SceneID != "cave-run:party" || len(snapshot.Actors) != 3 || snapshot.Instance == nil || snapshot.Instance.Wave != 1 {
		t.Fatalf("instance snapshot = %#v", snapshot)
	}
	if snapshot.Health != 55 || snapshot.Resource != 19 || snapshot.Player != (godot.Position{X: 1, Y: 1}) {
		t.Fatalf("instance transfer reset player state: %#v", snapshot)
	}
	if err := conn.Close(transport.StatusNormalClosure, "reconnect"); err != nil {
		t.Fatal(err)
	}
	conn2, _, err := transport.Dial(ctx, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.CloseNow()
	if err := conn2.Write(ctx, transport.MessageText, login); err != nil {
		t.Fatal(err)
	}
	_, data, err = conn2.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.SceneID != "cave-run:party" || snapshot.Inventory["slime-gel"] != 1 {
		t.Fatalf("reconnect snapshot = %#v", snapshot)
	}
}

func TestGodotSessionReturnsHeartbeatAck(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scene := world.NewScene("field", time.Millisecond)
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	content, err := loadDemoContent()
	if err != nil {
		t.Fatal(err)
	}
	party, err := game.NewParty("party", "leader", 8)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(transport.NewManagedWebSocketHandler(transport.WebSocketConfig{}, func(sessionContext context.Context, conn *transport.ManagedWebSocketConn) {
		handleSession(sessionContext, ctx, conn, scene, content, party, newSessionStore(), world.NewInstanceManager(content, 50*time.Millisecond))
	}))
	defer server.Close()
	conn, _, err := transport.Dial(ctx, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	heartbeat, _ := godot.Encode(godot.MessageHeartbeat, godot.HeartbeatCommand{ClientTime: 42})
	if err := conn.Write(ctx, transport.MessageText, heartbeat); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ack godot.HeartbeatAck
	if err := godot.Decode(data, godot.MessageHeartbeatAck, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.ClientTime != 42 || ack.ServerTime <= 0 {
		t.Fatalf("heartbeat ack = %#v", ack)
	}
}

func TestGodotSessionPushesSnapshotsWhileClientIsIdle(t *testing.T) {
	lifecycleContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	scene := world.NewScene("field", 5*time.Millisecond)
	if err := scene.Start(lifecycleContext); err != nil {
		t.Fatal(err)
	}
	content, err := loadDemoContent()
	if err != nil {
		t.Fatal(err)
	}
	party, err := game.NewParty("party", "leader", 8)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(transport.NewManagedWebSocketHandler(transport.WebSocketConfig{}, func(sessionContext context.Context, conn *transport.ManagedWebSocketConn) {
		handleSession(sessionContext, lifecycleContext, conn, scene, content, party, newSessionStore(), world.NewInstanceManager(content, 50*time.Millisecond))
	}))
	defer server.Close()

	clientContext, clientCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer clientCancel()
	conn, _, err := transport.Dial(clientContext, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	login, _ := godot.Encode(godot.MessageLogin, godot.LoginCommand{PlayerID: "idle-hero"})
	if err := conn.Write(clientContext, transport.MessageText, login); err != nil {
		t.Fatal(err)
	}
	first := readSnapshot(t, clientContext, conn)
	second := readSnapshot(t, clientContext, conn)
	if second.Tick <= first.Tick {
		t.Fatalf("idle snapshot tick did not advance: first=%d second=%d", first.Tick, second.Tick)
	}
}

func TestGodotSessionDoesNotApplyDuplicateInputTwice(t *testing.T) {
	lifecycleContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	scene := world.NewScene("field", 5*time.Millisecond)
	if err := scene.Start(lifecycleContext); err != nil {
		t.Fatal(err)
	}
	content, err := loadDemoContent()
	if err != nil {
		t.Fatal(err)
	}
	party, err := game.NewParty("party", "leader", 8)
	if err != nil {
		t.Fatal(err)
	}
	sessions := newSessionStore()
	instanceManager := world.NewInstanceManager(content, 50*time.Millisecond)
	server := httptest.NewServer(transport.NewManagedWebSocketHandler(transport.WebSocketConfig{}, func(sessionContext context.Context, conn *transport.ManagedWebSocketConn) {
		handleSession(sessionContext, lifecycleContext, conn, scene, content, party, sessions, instanceManager)
	}))
	defer server.Close()

	clientContext, clientCancel := context.WithTimeout(context.Background(), time.Second)
	defer clientCancel()
	conn, _, err := transport.Dial(clientContext, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	login, _ := godot.Encode(godot.MessageLogin, godot.LoginCommand{PlayerID: "hero"})
	if err := conn.Write(clientContext, transport.MessageText, login); err != nil {
		t.Fatal(err)
	}
	readSnapshot(t, clientContext, conn)
	input, _ := godot.Encode(godot.MessageInput, godot.InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1})
	if err := conn.Write(clientContext, transport.MessageText, input); err != nil {
		t.Fatal(err)
	}
	first := readSnapshotWithSequence(t, clientContext, conn, 1)
	if err := conn.Write(clientContext, transport.MessageText, input); err != nil {
		t.Fatal(err)
	}
	second := readSnapshotWithSequence(t, clientContext, conn, 1)
	if first.Player.X != 1 || second.Player.X != 1 {
		t.Fatalf("duplicate input positions: first=%d second=%d", first.Player.X, second.Player.X)
	}
}

func TestGodotPartyMembersEnterSameInstanceScene(t *testing.T) {
	lifecycleContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	field := world.NewScene("field", 5*time.Millisecond)
	if err := field.Start(lifecycleContext); err != nil {
		t.Fatal(err)
	}
	content, err := loadDemoContent()
	if err != nil {
		t.Fatal(err)
	}
	party, err := game.NewParty("party-shared", "player-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	sessions := newSessionStore()
	instances := world.NewInstanceManager(content, 5*time.Millisecond)
	server := httptest.NewServer(transport.NewManagedWebSocketHandler(transport.WebSocketConfig{}, func(sessionContext context.Context, conn *transport.ManagedWebSocketConn) {
		handleSession(sessionContext, lifecycleContext, conn, field, content, party, sessions, instances)
	}))
	defer server.Close()
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	first := dialAndLogin(t, ctx, server.URL, "player-1")
	defer first.CloseNow()
	second := dialAndLogin(t, ctx, server.URL, "player-2")
	defer second.CloseNow()

	join, _ := godot.Encode(godot.MessageParty, godot.PartyCommand{PlayerID: "player-2", Action: godot.PartyActionJoin})
	if err := second.Write(ctx, transport.MessageText, join); err != nil {
		t.Fatal(err)
	}
	readPartyState(t, ctx, second)
	enterFirst, _ := godot.Encode(godot.MessageInstance, godot.InstanceCommand{PlayerID: "player-1", Sequence: 1, InstanceID: "cave-run"})
	if err := first.Write(ctx, transport.MessageText, enterFirst); err != nil {
		t.Fatal(err)
	}
	firstSnapshot := readSnapshotWithSequence(t, ctx, first, 1)
	enterSecond, _ := godot.Encode(godot.MessageInstance, godot.InstanceCommand{PlayerID: "player-2", Sequence: 1, InstanceID: "cave-run"})
	if err := second.Write(ctx, transport.MessageText, enterSecond); err != nil {
		t.Fatal(err)
	}
	secondSnapshot := readSnapshotWithSequence(t, ctx, second, 1)
	if firstSnapshot.SceneID != secondSnapshot.SceneID || firstSnapshot.SceneID != "cave-run:party-shared" {
		t.Fatalf("party scenes differ: first=%q second=%q", firstSnapshot.SceneID, secondSnapshot.SceneID)
	}
	shared := readSnapshotMatching(t, ctx, first, func(snapshot godot.StateSnapshot) bool {
		for _, actor := range snapshot.Actors {
			if actor.ID == "player-2" {
				return true
			}
		}
		return false
	})
	if shared.SceneID != secondSnapshot.SceneID {
		t.Fatalf("shared AOI snapshot scene = %q", shared.SceneID)
	}
}

func dialAndLogin(t *testing.T, ctx context.Context, serverURL, playerID string) *transport.ClientConn {
	t.Helper()
	conn, _, err := transport.Dial(ctx, "ws"+serverURL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	login, _ := godot.Encode(godot.MessageLogin, godot.LoginCommand{PlayerID: playerID})
	if err := conn.Write(ctx, transport.MessageText, login); err != nil {
		t.Fatal(err)
	}
	readSnapshot(t, ctx, conn)
	return conn
}

func readPartyState(t *testing.T, ctx context.Context, conn *transport.ClientConn) godot.PartyState {
	t.Helper()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var state godot.PartyState
		if godot.Decode(data, godot.MessageParty, &state) == nil {
			return state
		}
	}
}

func readSnapshotMatching(t *testing.T, ctx context.Context, conn *transport.ClientConn, matches func(godot.StateSnapshot) bool) godot.StateSnapshot {
	t.Helper()
	for {
		snapshot := readSnapshot(t, ctx, conn)
		if matches(snapshot) {
			return snapshot
		}
	}
}

func readSnapshot(t *testing.T, ctx context.Context, conn *transport.ClientConn) godot.StateSnapshot {
	t.Helper()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot godot.StateSnapshot
	if err := godot.Decode(data, godot.MessageSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func readSnapshotWithSequence(t *testing.T, ctx context.Context, conn *transport.ClientConn, sequence uint64) godot.StateSnapshot {
	t.Helper()
	for {
		snapshot := readSnapshot(t, ctx, conn)
		if snapshot.AcknowledgedSequence >= sequence {
			return snapshot
		}
	}
}
