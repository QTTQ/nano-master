package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/auction"
	"github.com/QTTQ/nano-master/auth"
	"github.com/QTTQ/nano-master/buffs"
	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/economy"
	"github.com/QTTQ/nano-master/equipment"
	"github.com/QTTQ/nano-master/gm"
	"github.com/QTTQ/nano-master/instances"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/loot"
	"github.com/QTTQ/nano-master/mail"
	"github.com/QTTQ/nano-master/matchmaking"
	"github.com/QTTQ/nano-master/quests"
	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/social"
	"github.com/QTTQ/nano-master/stats"
	"github.com/QTTQ/nano-master/storage/jsonrepo"
	"github.com/QTTQ/nano-master/trade"
	"github.com/QTTQ/nano-master/warehouse"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
)

type runtimePlayerSnapshotRepositoryStub struct {
	mu                 sync.Mutex
	snapshots          map[string]rt.PlayerSnapshot
	loadCalls          []string
	saveCalls          []string
	versionedSaveCalls []uint64
	txCalls            []string
	failSaveTimes      int
	failWithinTx       bool
	shardID            string
}

type runtimeSnapshotSaveStageStub struct {
	name        string
	callLog     *[]string
	failPrepare bool
}

type runtimeSceneLootRecoveryStub struct {
	mu    sync.Mutex
	drops []loot.SceneDrop
}

type runtimeMatchmakingRepositoryStub struct {
	mu       sync.Mutex
	snapshot rt.MatchmakingRuntimeSnapshot
	loads    int
	saves    int
	loadErrs []error
}

type runtimeInstanceEncounterScriptSpy struct {
	mu       sync.Mutex
	calls    []string
	contexts []rt.InstanceEncounterContext
}

func (s *runtimeInstanceEncounterScriptSpy) script() rt.InstanceEncounterScript {
	return rt.InstanceEncounterScript{
		OnStarted: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("started", ctx)
			return nil
		},
		OnWaveAdvanced: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("wave_advanced", ctx)
			return nil
		},
		OnBossCompleted: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("boss_completed", ctx)
			return nil
		},
		OnFailed: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("failed", ctx)
			return nil
		},
		OnClosing: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("closing", ctx)
			return nil
		},
		OnClosed: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("closed", ctx)
			return nil
		},
		OnReset: func(_ *rt.Runtime, ctx rt.InstanceEncounterContext) error {
			s.record("reset", ctx)
			return nil
		},
	}
}

func (s *runtimeInstanceEncounterScriptSpy) record(call string, ctx rt.InstanceEncounterContext) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
}

func (s *runtimeInstanceEncounterScriptSpy) snapshot() ([]string, []rt.InstanceEncounterContext) {
	s.mu.Lock()
	defer s.mu.Unlock()

	calls := append([]string(nil), s.calls...)
	contexts := append([]rt.InstanceEncounterContext(nil), s.contexts...)
	return calls, contexts
}

func (r *runtimePlayerSnapshotRepositoryStub) Load(playerID string) (rt.PlayerSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.loadCalls = append(r.loadCalls, playerID)
	return r.snapshots[playerID], nil
}

func (r *runtimePlayerSnapshotRepositoryStub) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.failSaveTimes > 0 {
		r.failSaveTimes--
		return errors.New("temporary save failure")
	}
	if r.snapshots == nil {
		r.snapshots = map[string]rt.PlayerSnapshot{}
	}
	r.saveCalls = append(r.saveCalls, playerID)
	r.snapshots[playerID] = snapshot
	return nil
}

func (r *runtimePlayerSnapshotRepositoryStub) SaveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64) (rt.PlayerSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.failSaveTimes > 0 {
		r.failSaveTimes--
		return rt.PlayerSnapshot{}, errors.New("temporary save failure")
	}
	if r.snapshots == nil {
		r.snapshots = map[string]rt.PlayerSnapshot{}
	}
	current := r.snapshots[playerID]
	if current.Version != expectedVersion {
		return rt.PlayerSnapshot{}, rt.ErrPlayerSnapshotVersionConflict
	}
	r.versionedSaveCalls = append(r.versionedSaveCalls, expectedVersion)
	snapshot.Version = expectedVersion + 1
	r.snapshots[playerID] = snapshot
	return snapshot, nil
}

func (r *runtimePlayerSnapshotRepositoryStub) LocatePlayerSnapshotShard(playerID string) (string, error) {
	return r.shardID, nil
}

func (r *runtimePlayerSnapshotRepositoryStub) WithinPlayerSnapshotTx(fn func(rt.PlayerSnapshotRepository) error) error {
	r.mu.Lock()
	r.txCalls = append(r.txCalls, "begin")
	fail := r.failWithinTx
	r.mu.Unlock()

	if fail {
		r.mu.Lock()
		r.txCalls = append(r.txCalls, "rollback")
		r.mu.Unlock()
		return errors.New("transaction failed")
	}
	if err := fn(r); err != nil {
		r.mu.Lock()
		r.txCalls = append(r.txCalls, "rollback")
		r.mu.Unlock()
		return err
	}
	r.mu.Lock()
	r.txCalls = append(r.txCalls, "commit")
	r.mu.Unlock()
	return nil
}

func (s runtimeSnapshotSaveStageStub) Name() string {
	return s.name
}

func (s runtimeSnapshotSaveStageStub) PreparePlayerSnapshotSave(context.Context, rt.PlayerSnapshotSaveRequest) error {
	*s.callLog = append(*s.callLog, "prepare:"+s.name)
	if s.failPrepare {
		return errors.New("prepare failed")
	}
	return nil
}

func cloneRuntimeMatchmakingSnapshot(snapshot rt.MatchmakingRuntimeSnapshot) rt.MatchmakingRuntimeSnapshot {
	cloned := rt.MatchmakingRuntimeSnapshot{
		Service: matchmaking.RepositorySnapshot{
			Queues:    map[string][]matchmaking.Ticket{},
			Instances: make([]matchmaking.Instance, 0, len(snapshot.Service.Instances)),
		},
		PendingConfirmations: make([]rt.PendingMatchConfirmationSnapshot, 0, len(snapshot.PendingConfirmations)),
	}
	for queueID, tickets := range snapshot.Service.Queues {
		queueTickets := make([]matchmaking.Ticket, 0, len(tickets))
		for _, ticket := range tickets {
			queueTickets = append(queueTickets, matchmaking.Ticket{
				ID:        ticket.ID,
				QueueID:   ticket.QueueID,
				PlayerIDs: append([]string(nil), ticket.PlayerIDs...),
				QueuedAt:  ticket.QueuedAt,
			})
		}
		cloned.Service.Queues[queueID] = queueTickets
	}
	for _, instance := range snapshot.Service.Instances {
		cloned.Service.Instances = append(cloned.Service.Instances, matchmaking.Instance{
			ID:              instance.ID,
			QueueID:         instance.QueueID,
			ZoneID:          instance.ZoneID,
			SceneTemplateID: instance.SceneTemplateID,
			SceneID:         instance.SceneID,
			PlayerIDs:       append([]string(nil), instance.PlayerIDs...),
			Status:          instance.Status,
		})
	}
	for _, pending := range snapshot.PendingConfirmations {
		cloned.PendingConfirmations = append(cloned.PendingConfirmations, rt.PendingMatchConfirmationSnapshot{
			Instance: matchmaking.Instance{
				ID:              pending.Instance.ID,
				QueueID:         pending.Instance.QueueID,
				ZoneID:          pending.Instance.ZoneID,
				SceneTemplateID: pending.Instance.SceneTemplateID,
				SceneID:         pending.Instance.SceneID,
				PlayerIDs:       append([]string(nil), pending.Instance.PlayerIDs...),
				Status:          pending.Instance.Status,
			},
			ConfirmedPlayerIDs: append([]string(nil), pending.ConfirmedPlayerIDs...),
			DeadlineAt:         pending.DeadlineAt,
		})
	}
	return cloned
}

func (r *runtimeMatchmakingRepositoryStub) LoadMatchmakingSnapshot() (rt.MatchmakingRuntimeSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loads++
	if len(r.loadErrs) > 0 {
		err := r.loadErrs[0]
		r.loadErrs = r.loadErrs[1:]
		if err != nil {
			return rt.MatchmakingRuntimeSnapshot{}, err
		}
	}
	return cloneRuntimeMatchmakingSnapshot(r.snapshot), nil
}

func (r *runtimeMatchmakingRepositoryStub) SaveMatchmakingSnapshot(snapshot rt.MatchmakingRuntimeSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saves++
	r.snapshot = cloneRuntimeMatchmakingSnapshot(snapshot)
	return nil
}

func (s runtimeSnapshotSaveStageStub) CommitPlayerSnapshotSave(context.Context, rt.PlayerSnapshotSaveResult) error {
	*s.callLog = append(*s.callLog, "commit:"+s.name)
	return nil
}

func (s runtimeSnapshotSaveStageStub) RollbackPlayerSnapshotSave(context.Context, rt.PlayerSnapshotSaveRequest) error {
	*s.callLog = append(*s.callLog, "rollback:"+s.name)
	return nil
}

func (s *runtimeSceneLootRecoveryStub) RecoverSceneLoot(drop loot.SceneDrop) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drops = append(s.drops, drop)
	return nil
}

func (s *runtimeSceneLootRecoveryStub) Drops() []loot.SceneDrop {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]loot.SceneDrop, len(s.drops))
	copy(out, s.drops)
	return out
}

func TestRuntimeOwnsGatewayAndWorld(t *testing.T) {
	r := rt.New()
	if r.Gateway() == nil {
		t.Fatalf("expected runtime gateway")
	}
	if r.World() == nil {
		t.Fatalf("expected runtime world")
	}
	if r.Inventory() == nil {
		t.Fatalf("expected runtime inventory service")
	}
	if r.Mail() == nil {
		t.Fatalf("expected runtime mail service")
	}
	if r.Broadcast() == nil {
		t.Fatalf("expected runtime broadcast service")
	}
	if r.Social() == nil {
		t.Fatalf("expected runtime social service")
	}
	if r.Matchmaking() == nil {
		t.Fatalf("expected runtime matchmaking service")
	}
	if r.Equipment() == nil {
		t.Fatalf("expected runtime equipment service")
	}
	if r.Warehouse() == nil {
		t.Fatalf("expected runtime warehouse service")
	}
	if r.Chat() == nil {
		t.Fatalf("expected runtime chat service")
	}
	if r.Guild() == nil {
		t.Fatalf("expected runtime guild service")
	}
	if r.GM() == nil {
		t.Fatalf("expected runtime gm service")
	}
	if r.Stats() == nil {
		t.Fatalf("expected runtime stats service")
	}
	if r.Skills() == nil {
		t.Fatalf("expected runtime skills service")
	}
	if r.Buffs() == nil {
		t.Fatalf("expected runtime buffs service")
	}
	if r.Quests() == nil {
		t.Fatalf("expected runtime quests service")
	}
	if r.Achievements() == nil {
		t.Fatalf("expected runtime achievements service")
	}
	if r.Economy() == nil {
		t.Fatalf("expected runtime economy service")
	}
	if r.Loot() == nil {
		t.Fatalf("expected runtime loot service")
	}
	if r.Trade() == nil {
		t.Fatalf("expected runtime trade service")
	}
	if r.Auction() == nil {
		t.Fatalf("expected runtime auction service")
	}
}

func TestRuntimeConnectsPlayerAndMovesActor(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("scene-1", 10*time.Millisecond)
	zone := world.NewZone("zone-1")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("conn-1")
	actor, err := r.ConnectPlayer(conn, "player-1", "zone-1", "scene-1")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.MovePlayer("player-1", 5, 4); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	x, y := actor.Position()
	if x != 1 || y != 0 {
		t.Fatalf("expected one authoritative movement step (1,0), got (%d,%d)", x, y)
	}
	outbox := conn.Outbox()
	if len(outbox) == 0 {
		t.Fatalf("expected movement output to be delivered to connection")
	}
	if !strings.Contains(string(outbox[len(outbox)-1]), "player-1") {
		t.Fatalf("expected output payload to mention player id, got %s", string(outbox[len(outbox)-1]))
	}
}

func TestRuntimeCanAuthenticateCredentialAndConnectPlayer(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("auth-scene", 10*time.Millisecond)
	zone := world.NewZone("auth-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)
	r.SetAuthenticator(auth.NewStaticAuthenticator(map[string]auth.Identity{
		"token-hero": {PlayerID: "hero-auth"},
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("auth-conn")
	actor, err := r.ConnectAuthenticatedPlayer(context.Background(), conn, "token-hero", "auth-zone", "auth-scene")
	if err != nil {
		t.Fatalf("connect authenticated player: %v", err)
	}
	if actor == nil || actor.PlayerID() != "hero-auth" {
		t.Fatalf("expected authenticated actor for hero-auth, got %+v", actor)
	}
	if _, err := r.ConnectAuthenticatedPlayer(context.Background(), connection.NewMemory("bad-auth"), "bad-token", "auth-zone", "auth-scene"); err == nil {
		t.Fatalf("expected invalid credential to fail")
	}
}

func TestRuntimeDuplicateConnectReplacesOldConnectionByDefault(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("replace-scene", 10*time.Millisecond)
	zone := world.NewZone("replace-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("replace-old")
	if _, err := r.ConnectPlayer(oldConn, "replace-player", "replace-zone", "replace-scene"); err != nil {
		t.Fatalf("connect old player: %v", err)
	}

	newConn := connection.NewMemory("replace-new")
	if _, err := r.ConnectPlayer(newConn, "replace-player", "replace-zone", "replace-scene"); err != nil {
		t.Fatalf("connect replacement player: %v", err)
	}

	if !oldConn.Closed() {
		t.Fatalf("expected old connection to close on replacement")
	}
	if ctx := r.Player("replace-player"); ctx == nil || ctx.ConnectionID() != "replace-new" {
		t.Fatalf("expected player to bind replacement connection")
	}
}

func TestRuntimeDuplicateConnectCanRejectNewConnection(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("reject-scene", 10*time.Millisecond)
	zone := world.NewZone("reject-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)
	r.SetConflictPolicy(rt.RejectNewConnectionPolicy{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reject-old")
	if _, err := r.ConnectPlayer(oldConn, "reject-player", "reject-zone", "reject-scene"); err != nil {
		t.Fatalf("connect old player: %v", err)
	}

	newConn := connection.NewMemory("reject-new")
	if _, err := r.ConnectPlayer(newConn, "reject-player", "reject-zone", "reject-scene"); err == nil {
		t.Fatalf("expected duplicate connect to be rejected")
	}
	if oldConn.Closed() {
		t.Fatalf("expected old connection to stay online after rejection")
	}
	if newConn.Closed() {
		t.Fatalf("expected rejected connection not to be force-closed by runtime")
	}
	if ctx := r.Player("reject-player"); ctx == nil || ctx.ConnectionID() != "reject-old" {
		t.Fatalf("expected player to keep original connection after rejection")
	}
}

func TestRuntimeHeartbeatTimeoutDisconnectsIdlePlayer(t *testing.T) {
	r := rt.New()
	r.SetHeartbeatConfig(40*time.Millisecond, 10*time.Millisecond)

	scene := world.NewScene("heartbeat-scene", 10*time.Millisecond)
	zone := world.NewZone("heartbeat-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("heartbeat-idle")
	if _, err := r.ConnectPlayer(conn, "heartbeat-idle", "heartbeat-zone", "heartbeat-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	time.Sleep(120 * time.Millisecond)

	if !conn.Closed() {
		t.Fatalf("expected idle connection to be closed by heartbeat timeout")
	}
	if r.IsPlayerOnline("heartbeat-idle") {
		t.Fatalf("expected timed-out player to become offline")
	}
}

func TestRuntimeHeartbeatKeepsActivePlayerOnline(t *testing.T) {
	r := rt.New()
	r.SetHeartbeatConfig(50*time.Millisecond, 10*time.Millisecond)

	scene := world.NewScene("heartbeat-active-scene", 10*time.Millisecond)
	zone := world.NewZone("heartbeat-active-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("heartbeat-active")
	if _, err := r.ConnectPlayer(conn, "heartbeat-active", "heartbeat-active-zone", "heartbeat-active-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	time.Sleep(20 * time.Millisecond)
	r.RecordHeartbeat("heartbeat-active")
	time.Sleep(20 * time.Millisecond)
	r.RecordHeartbeat("heartbeat-active")
	time.Sleep(20 * time.Millisecond)

	if conn.Closed() {
		t.Fatalf("expected heartbeats to keep player online")
	}
	if !r.IsPlayerOnline("heartbeat-active") {
		t.Fatalf("expected active player to stay online")
	}
}

func TestRuntimeBroadcastsMovementToPlayersInSameScene(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("scene-1", 10*time.Millisecond)
	zone := world.NewZone("zone-1")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connA := connection.NewMemory("conn-a")
	if _, err := r.ConnectPlayer(connA, "player-a", "zone-1", "scene-1"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}

	connB := connection.NewMemory("conn-b")
	if _, err := r.ConnectPlayer(connB, "player-b", "zone-1", "scene-1"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	if err := r.MovePlayer("player-a", 1, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if len(connA.Outbox()) == 0 {
		t.Fatalf("expected mover to receive movement event")
	}
	if !strings.Contains(string(connA.Outbox()[len(connA.Outbox())-1]), "actor_moved") {
		t.Fatalf("expected mover payload to declare actor_moved event")
	}
	observerOutbox := connB.Outbox()
	if len(observerOutbox) == 0 {
		t.Fatalf("expected other players in the same scene to receive movement event")
	}
	if !strings.Contains(string(observerOutbox[len(observerOutbox)-1]), "player-a") {
		t.Fatalf("expected observer payload to mention moving player id, got %s", string(observerOutbox[len(observerOutbox)-1]))
	}
}

func TestRuntimeBroadcastsEnterAndLeaveEventsAcrossScenes(t *testing.T) {
	r := rt.New()
	sceneA := world.NewScene("scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("scene-b", 10*time.Millisecond)
	zoneA := world.NewZone("zone-a")
	zoneB := world.NewZone("zone-b")
	zoneA.AddScene(sceneA)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldObserver := connection.NewMemory("old-observer")
	if _, err := r.ConnectPlayer(oldObserver, "old-observer", "zone-a", "scene-a"); err != nil {
		t.Fatalf("connect old observer: %v", err)
	}
	newObserver := connection.NewMemory("new-observer")
	if _, err := r.ConnectPlayer(newObserver, "new-observer", "zone-b", "scene-b"); err != nil {
		t.Fatalf("connect new observer: %v", err)
	}
	mover := connection.NewMemory("mover")
	if _, err := r.ConnectPlayer(mover, "mover", "zone-a", "scene-a"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}

	if _, err := r.TransferPlayer("mover", "zone-b", "scene-b"); err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	oldPayloads := joinPayloads(oldObserver.Outbox())
	if !strings.Contains(oldPayloads, "actor_left") || !strings.Contains(oldPayloads, "mover") {
		t.Fatalf("expected old scene observer to receive leave event for mover, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newObserver.Outbox())
	if !strings.Contains(newPayloads, "actor_entered") || !strings.Contains(newPayloads, "mover") {
		t.Fatalf("expected new scene observer to receive enter event for mover, got %s", newPayloads)
	}
}

func TestRuntimeBroadcastsAttackEventsToScenePlayers(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("combat-scene", 10*time.Millisecond)
	zone := world.NewZone("combat-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("attacker")
	if _, err := r.ConnectPlayer(attackerConn, "attacker", "combat-zone", "combat-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("target")
	if _, err := r.ConnectPlayer(targetConn, "target", "combat-zone", "combat-scene"); err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("attacker", "target", social.RelationHostile)

	if err := r.AttackPlayer("attacker", "target", 17); err != nil {
		t.Fatalf("attack player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	attackerPayloads := joinPayloads(attackerConn.Outbox())
	if !strings.Contains(attackerPayloads, "actor_attacked") || !strings.Contains(attackerPayloads, "\"damage\":17") {
		t.Fatalf("expected attacker to receive attack event, got %s", attackerPayloads)
	}
	targetPayloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(targetPayloads, "actor_attacked") || !strings.Contains(targetPayloads, "attacker") || !strings.Contains(targetPayloads, "target") {
		t.Fatalf("expected target to receive attack event, got %s", targetPayloads)
	}
}

func TestRuntimeBroadcastsStableTeamFightAttackEventsToAllSceneObservers(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("teamfight-scene", 10*time.Millisecond)
	zone := world.NewZone("teamfight-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	red1Conn := connection.NewMemory("red-1")
	if _, err := r.ConnectPlayer(red1Conn, "red-1", "teamfight-zone", "teamfight-scene"); err != nil {
		t.Fatalf("connect red-1: %v", err)
	}
	red2Conn := connection.NewMemory("red-2")
	if _, err := r.ConnectPlayer(red2Conn, "red-2", "teamfight-zone", "teamfight-scene"); err != nil {
		t.Fatalf("connect red-2: %v", err)
	}
	blue1Conn := connection.NewMemory("blue-1")
	if _, err := r.ConnectPlayer(blue1Conn, "blue-1", "teamfight-zone", "teamfight-scene"); err != nil {
		t.Fatalf("connect blue-1: %v", err)
	}
	watcherConn := connection.NewMemory("watcher")
	if _, err := r.ConnectPlayer(watcherConn, "watcher", "teamfight-zone", "teamfight-scene"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}

	r.Social().SetRelation("red-1", "blue-1", social.RelationHostile)
	r.Social().SetRelation("red-2", "blue-1", social.RelationHostile)

	beforeRed1 := len(red1Conn.Outbox())
	beforeRed2 := len(red2Conn.Outbox())
	beforeBlue1 := len(blue1Conn.Outbox())
	beforeWatcher := len(watcherConn.Outbox())

	if err := r.AttackPlayer("red-1", "blue-1", 11); err != nil {
		t.Fatalf("red-1 attack player: %v", err)
	}
	if err := r.AttackPlayer("red-2", "blue-1", 7); err != nil {
		t.Fatalf("red-2 attack player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	for name, outbox := range map[string][][]byte{
		"red-1":   red1Conn.Outbox()[beforeRed1:],
		"red-2":   red2Conn.Outbox()[beforeRed2:],
		"blue-1":  blue1Conn.Outbox()[beforeBlue1:],
		"watcher": watcherConn.Outbox()[beforeWatcher:],
	} {
		payloads := joinPayloads(outbox)
		if count := strings.Count(payloads, "\"eventType\":\"actor_attacked\""); count != 2 {
			t.Fatalf("expected %s to receive 2 attack events, got %d payloads=%s", name, count, payloads)
		}
		if !strings.Contains(payloads, "\"attackerId\":\"red-1\"") || !strings.Contains(payloads, "\"attackerId\":\"red-2\"") || !strings.Contains(payloads, "\"targetId\":\"blue-1\"") {
			t.Fatalf("expected %s to receive both teamfight attack broadcasts, got %s", name, payloads)
		}
	}
}

func TestRuntimeSceneCombatSummaryAggregatesRecentTeamFightEvents(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("combat-summary-scene", 10*time.Millisecond)
	zone := world.NewZone("combat-summary-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	red1Conn := connection.NewMemory("summary-red-1")
	if _, err := r.ConnectPlayer(red1Conn, "summary-red-1", "combat-summary-zone", "combat-summary-scene"); err != nil {
		t.Fatalf("connect summary-red-1: %v", err)
	}
	red2Conn := connection.NewMemory("summary-red-2")
	if _, err := r.ConnectPlayer(red2Conn, "summary-red-2", "combat-summary-zone", "combat-summary-scene"); err != nil {
		t.Fatalf("connect summary-red-2: %v", err)
	}
	blue1Conn := connection.NewMemory("summary-blue-1")
	blue1Actor, err := r.ConnectPlayer(blue1Conn, "summary-blue-1", "combat-summary-zone", "combat-summary-scene")
	if err != nil {
		t.Fatalf("connect summary-blue-1: %v", err)
	}
	blue1Actor.SetHealth(15)

	r.Social().SetRelation("summary-red-1", "summary-blue-1", social.RelationHostile)
	r.Social().SetRelation("summary-red-2", "summary-blue-1", social.RelationHostile)

	if err := r.AttackPlayer("summary-red-1", "summary-blue-1", 4); err != nil {
		t.Fatalf("summary-red-1 attack player: %v", err)
	}
	if err := r.AttackPlayer("summary-red-2", "summary-blue-1", 20); err != nil {
		t.Fatalf("summary-red-2 attack player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	summary, err := r.SceneCombatSummary("combat-summary-zone", "combat-summary-scene", 8)
	if err != nil {
		t.Fatalf("scene combat summary: %v", err)
	}
	if summary.ZoneID != "combat-summary-zone" || summary.SceneID != "combat-summary-scene" {
		t.Fatalf("expected combat summary to keep scene identity, got %+v", summary)
	}
	if summary.SceneVersion != scene.SyncVersion() {
		t.Fatalf("expected combat summary scene version %d, got %d", scene.SyncVersion(), summary.SceneVersion)
	}
	if summary.RecentAttackCount != 2 {
		t.Fatalf("expected combat summary to count 2 attacks, got %+v", summary)
	}
	if summary.RecentKillCount != 1 {
		t.Fatalf("expected combat summary to count 1 kill, got %+v", summary)
	}
	if !reflect.DeepEqual(summary.ActiveCombatants, []string{"summary-blue-1", "summary-red-1", "summary-red-2"}) {
		t.Fatalf("expected combat summary to expose stable combatants, got %+v", summary.ActiveCombatants)
	}
	if len(summary.RecentEvents) != 3 {
		t.Fatalf("expected combat summary to keep 3 recent combat events, got %+v", summary.RecentEvents)
	}
	if summary.RecentEvents[0].EventType != "actor_attacked" || summary.RecentEvents[1].EventType != "actor_attacked" || summary.RecentEvents[2].EventType != "actor_died" {
		t.Fatalf("expected combat summary recent events to keep attack/attack/death order, got %+v", summary.RecentEvents)
	}
	if summary.RecentEvents[1].SourceID != "summary-red-2" || summary.RecentEvents[1].TargetID != "summary-blue-1" || summary.RecentEvents[1].Damage != 20 {
		t.Fatalf("expected combat summary to keep decisive attack details, got %+v", summary.RecentEvents[1])
	}
	if summary.LatestCombatVersion != summary.RecentEvents[len(summary.RecentEvents)-1].Version {
		t.Fatalf("expected latest combat version to match newest recent combat event, got %+v", summary)
	}
	if summary.GeneratedAt.IsZero() {
		t.Fatalf("expected combat summary to expose generation time, got %+v", summary)
	}
}

func TestRuntimeAttackChangesHealthAndBroadcastsDeath(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("death-scene", 10*time.Millisecond)
	zone := world.NewZone("death-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("attacker-death")
	attackerActor, err := r.ConnectPlayer(attackerConn, "attacker-death", "death-zone", "death-scene")
	if err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("target-death")
	targetActor, err := r.ConnectPlayer(targetConn, "target-death", "death-zone", "death-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(10)
	attackerActor.SetHealth(100)
	r.Social().SetRelation("attacker-death", "target-death", social.RelationHostile)

	if err := r.AttackPlayer("attacker-death", "target-death", 12); err != nil {
		t.Fatalf("attack player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 0 {
		t.Fatalf("expected target health to drop to 0, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "actor_died") || !strings.Contains(payloads, "target-death") {
		t.Fatalf("expected death event for target, got %s", payloads)
	}
}

func TestRuntimePlayerCanAttackMonsterActor(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("monster-scene", 10*time.Millisecond)
	zone := world.NewZone("monster-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("hero-monster")
	if _, err := r.ConnectPlayer(heroConn, "hero-monster", "monster-zone", "monster-scene"); err != nil {
		t.Fatalf("connect hero: %v", err)
	}

	monster := scene.Enter(world.NewMonster("slime-target", 0, 0, 30))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.AttackActor("hero-monster", "slime-target", 12); err != nil {
		t.Fatalf("attack monster: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := monster.Health(); health != 18 {
		t.Fatalf("expected monster health 18, got %d", health)
	}
	payloads := joinPayloads(heroConn.Outbox())
	if !strings.Contains(payloads, "actor_attacked") || !strings.Contains(payloads, "slime-target") || !strings.Contains(payloads, "\"targetKind\":\"monster\"") {
		t.Fatalf("expected attack payload to describe monster target, got %s", payloads)
	}
}

func TestRuntimeThreatAPITracksHighestThreatTarget(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("runtime-threat-scene", 10*time.Millisecond)
	zone := world.NewZone("runtime-threat-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	nearConn := connection.NewMemory("runtime-threat-near")
	farConn := connection.NewMemory("runtime-threat-far")
	nearActor, err := r.ConnectPlayer(nearConn, "runtime-threat-near", "runtime-threat-zone", "runtime-threat-scene")
	if err != nil {
		t.Fatalf("connect near player: %v", err)
	}
	farActor, err := r.ConnectPlayer(farConn, "runtime-threat-far", "runtime-threat-zone", "runtime-threat-scene")
	if err != nil {
		t.Fatalf("connect far player: %v", err)
	}
	nearActor.SetPosition(-1, 0)
	farActor.SetPosition(4, 0)

	monster := scene.Enter(world.NewMonster("runtime-threat-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.AddThreat("runtime-threat-zone", "runtime-threat-scene", "runtime-threat-slime", "runtime-threat-near", 5); err != nil {
		t.Fatalf("add near threat: %v", err)
	}
	if err := r.AddThreat("runtime-threat-zone", "runtime-threat-scene", "runtime-threat-slime", "runtime-threat-far", 12); err != nil {
		t.Fatalf("add far threat: %v", err)
	}

	snapshot, err := r.ThreatSnapshot("runtime-threat-zone", "runtime-threat-scene", "runtime-threat-slime")
	if err != nil {
		t.Fatalf("threat snapshot: %v", err)
	}
	if snapshot["runtime-threat-near"] != 5 || snapshot["runtime-threat-far"] != 12 {
		t.Fatalf("expected stable runtime threat snapshot, got %+v", snapshot)
	}

	targetID, err := r.HighestThreatTarget("runtime-threat-zone", "runtime-threat-scene", "runtime-threat-slime", world.ActorKindPlayer, 10)
	if err != nil {
		t.Fatalf("highest threat target: %v", err)
	}
	if targetID != "runtime-threat-far" {
		t.Fatalf("expected far player as highest threat target, got %s", targetID)
	}
}

func TestRuntimeConnectPlayerOnNavigationSceneAllocatesDistinctSpawnTile(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("runtime-connect-spawn-scene", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, nil))
	zone := world.NewZone("runtime-connect-spawn-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	first, err := r.ConnectPlayer(connection.NewMemory("runtime-connect-spawn-a"), "runtime-connect-spawn-a", "runtime-connect-spawn-zone", "runtime-connect-spawn-scene")
	if err != nil {
		t.Fatalf("connect first player: %v", err)
	}
	second, err := r.ConnectPlayer(connection.NewMemory("runtime-connect-spawn-b"), "runtime-connect-spawn-b", "runtime-connect-spawn-zone", "runtime-connect-spawn-scene")
	if err != nil {
		t.Fatalf("connect second player: %v", err)
	}

	fx, fy := first.Position()
	sx, sy := second.Position()
	if fx != 0 || fy != 0 {
		t.Fatalf("expected first player to keep default spawn (0,0), got (%d,%d)", fx, fy)
	}
	if sx == fx && sy == fy {
		t.Fatalf("expected second player to spawn on a distinct tile, got (%d,%d)", sx, sy)
	}
}

func TestRuntimeConnectPlayerUsesSceneConfiguredSpawnPoints(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("runtime-connect-configured-spawn-scene", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(6, 6, nil))
	scene.SetPlayerSpawnPoints([]navigation.Coord{
		{X: 2, Y: 2},
		{X: 3, Y: 2},
	})
	zone := world.NewZone("runtime-connect-configured-spawn-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	first, err := r.ConnectPlayer(connection.NewMemory("runtime-connect-configured-a"), "runtime-connect-configured-a", "runtime-connect-configured-spawn-zone", "runtime-connect-configured-spawn-scene")
	if err != nil {
		t.Fatalf("connect first player: %v", err)
	}
	second, err := r.ConnectPlayer(connection.NewMemory("runtime-connect-configured-b"), "runtime-connect-configured-b", "runtime-connect-configured-spawn-zone", "runtime-connect-configured-spawn-scene")
	if err != nil {
		t.Fatalf("connect second player: %v", err)
	}

	if x, y := first.Position(); x != 2 || y != 2 {
		t.Fatalf("expected first player to use first configured spawn point, got (%d,%d)", x, y)
	}
	if x, y := second.Position(); x != 3 || y != 2 {
		t.Fatalf("expected second player to use second configured spawn point, got (%d,%d)", x, y)
	}
}

func TestRuntimeResetSceneThreatsClearsThreatTablesAndTargetSelection(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("runtime-threat-reset-scene", 10*time.Millisecond)
	zone := world.NewZone("runtime-threat-reset-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	nearConn := connection.NewMemory("runtime-threat-reset-near")
	farConn := connection.NewMemory("runtime-threat-reset-far")
	nearActor, err := r.ConnectPlayer(nearConn, "runtime-threat-reset-near", "runtime-threat-reset-zone", "runtime-threat-reset-scene")
	if err != nil {
		t.Fatalf("connect near player: %v", err)
	}
	farActor, err := r.ConnectPlayer(farConn, "runtime-threat-reset-far", "runtime-threat-reset-zone", "runtime-threat-reset-scene")
	if err != nil {
		t.Fatalf("connect far player: %v", err)
	}
	nearActor.SetPosition(-1, 0)
	farActor.SetPosition(4, 0)

	monster := scene.Enter(world.NewMonster("runtime-threat-reset-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.AddThreat("runtime-threat-reset-zone", "runtime-threat-reset-scene", "runtime-threat-reset-slime", "runtime-threat-reset-near", 5); err != nil {
		t.Fatalf("add near threat: %v", err)
	}
	if err := r.AddThreat("runtime-threat-reset-zone", "runtime-threat-reset-scene", "runtime-threat-reset-slime", "runtime-threat-reset-far", 12); err != nil {
		t.Fatalf("add far threat: %v", err)
	}

	if err := r.ResetSceneThreats("runtime-threat-reset-zone", "runtime-threat-reset-scene"); err != nil {
		t.Fatalf("reset scene threats: %v", err)
	}

	snapshot, err := r.ThreatSnapshot("runtime-threat-reset-zone", "runtime-threat-reset-scene", "runtime-threat-reset-slime")
	if err != nil {
		t.Fatalf("threat snapshot after reset: %v", err)
	}
	if len(snapshot) != 0 {
		t.Fatalf("expected scene threat reset to clear snapshot, got %+v", snapshot)
	}

	targetID, err := r.HighestThreatTarget("runtime-threat-reset-zone", "runtime-threat-reset-scene", "runtime-threat-reset-slime", world.ActorKindPlayer, 10)
	if err != nil {
		t.Fatalf("highest threat target after reset: %v", err)
	}
	if targetID != "" {
		t.Fatalf("expected no highest threat target after reset, got %s", targetID)
	}
}

func TestRuntimeCastSkillBroadcastsSkillAttackEvent(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("skill-scene", 10*time.Millisecond)
	zone := world.NewZone("skill-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	mageConn := connection.NewMemory("mage-skill")
	if _, err := r.ConnectPlayer(mageConn, "mage-skill", "skill-zone", "skill-scene"); err != nil {
		t.Fatalf("connect mage: %v", err)
	}
	monster := scene.Enter(world.NewMonster("skill-slime", 0, 0, 50))

	if err := r.CastSkill("mage-skill", "skill-slime", "fireball", 21); err != nil {
		t.Fatalf("cast skill: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := monster.Health(); health != 29 {
		t.Fatalf("expected skill damage to reduce monster to 29 hp, got %d", health)
	}
	payloads := joinPayloads(mageConn.Outbox())
	if !strings.Contains(payloads, "\"kind\":\"skill\"") || !strings.Contains(payloads, "\"skillId\":\"fireball\"") {
		t.Fatalf("expected skill attack payload, got %s", payloads)
	}
}

func TestRuntimeCastSkillWithCastTimeStartsThenCompletesLater(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("cast-time-scene", 10*time.Millisecond)
	zone := world.NewZone("cast-time-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("cast-time-caster")
	if _, err := r.ConnectPlayer(casterConn, "cast-time-caster", "cast-time-zone", "cast-time-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	monster := scene.Enter(world.NewMonster("cast-time-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("cast-time-caster", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		CastTime: 80 * time.Millisecond,
	})

	if err := r.CastSkill("cast-time-caster", "cast-time-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}

	time.Sleep(20 * time.Millisecond)
	if health := monster.Health(); health != 60 {
		t.Fatalf("expected cast time to delay damage, got health %d", health)
	}

	payloads := joinPayloads(casterConn.Outbox())
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_started\"") || !strings.Contains(payloads, "\"skillId\":\"meteor\"") {
		t.Fatalf("expected cast started payload, got %s", payloads)
	}

	time.Sleep(120 * time.Millisecond)
	if health := monster.Health(); health != 42 {
		t.Fatalf("expected delayed skill damage to reduce monster to 42 hp, got %d", health)
	}

	payloads = joinPayloads(casterConn.Outbox())
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_completed\"") || !strings.Contains(payloads, "\"kind\":\"skill\"") {
		t.Fatalf("expected cast completed and skill attack payloads, got %s", payloads)
	}
}

func TestRuntimeCastTimeSkillCompletionEmitsCastingToIdleTransition(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("cast-complete-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("cast-complete-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("cast-complete-transition-player")
	if _, err := r.ConnectPlayer(conn, "cast-complete-transition-player", "cast-complete-transition-zone", "cast-complete-transition-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("cast-complete-transition-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("cast-complete-transition-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		CastTime: 70 * time.Millisecond,
	})

	if err := r.CastSkill("cast-complete-transition-player", "cast-complete-transition-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"fromStage\":\"casting\"") || !strings.Contains(payloads, "\"toStage\":\"idle\"") || !strings.Contains(payloads, "\"reason\":\"cast_completed\"") || !strings.Contains(payloads, "\"reasonType\":\"cast\"") {
		t.Fatalf("expected cast_completed combat transition payload, got %s", payloads)
	}

	snapshot, err := r.BuildPlayerSnapshot("cast-complete-transition-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.Combat.LastTransition == nil || snapshot.Combat.LastTransition.FromStage != rt.CombatStageCasting || snapshot.Combat.LastTransition.ToStage != rt.CombatStageIdle || snapshot.Combat.LastTransition.Reason != "cast_completed" || runtimeReadStructStringField(t, reflect.ValueOf(snapshot.Combat.LastTransition), "ReasonType") != "cast" {
		t.Fatalf("expected last transition casting -> idle after completion, got %+v", snapshot.Combat.LastTransition)
	}
}

func TestRuntimeCombatUsesStatsEquipmentAndBuffs(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("formula-scene", 10*time.Millisecond)
	zone := world.NewZone("formula-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("formula-attacker")
	attackerActor, err := r.ConnectPlayer(attackerConn, "formula-attacker", "formula-zone", "formula-scene")
	if err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("formula-target")
	targetActor, err := r.ConnectPlayer(targetConn, "formula-target", "formula-zone", "formula-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	if err := r.Inventory().Grant("formula-attacker", "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}
	r.Equipment().SetItemModifiers("iron-sword", map[string]int{
		"attack": 4,
	})
	if err := r.Equipment().Equip("formula-attacker", "weapon", "iron-sword"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}

	if err := r.Stats().Set("formula-attacker", "attack", stats.Value{Base: 6, Current: 6}); err != nil {
		t.Fatalf("set attacker attack: %v", err)
	}
	if err := r.Stats().Set("formula-target", "defense", stats.Value{Base: 3, Current: 3}); err != nil {
		t.Fatalf("set target defense: %v", err)
	}
	if err := r.Buffs().Add("formula-attacker", buffs.Entry{
		BuffID: "battle-cry",
		Stacks: 1,
		Modifiers: map[string]int{
			"attack": 5,
		},
	}); err != nil {
		t.Fatalf("add attacker buff: %v", err)
	}
	if err := r.Buffs().Add("formula-target", buffs.Entry{
		BuffID: "guard",
		Stacks: 1,
		Modifiers: map[string]int{
			"defense": 2,
		},
	}); err != nil {
		t.Fatalf("add target buff: %v", err)
	}

	targetActor.SetHealth(40)
	attackerActor.SetHealth(100)
	r.Social().SetRelation("formula-attacker", "formula-target", social.RelationHostile)

	if err := r.AttackActor("formula-attacker", "formula-target", 10); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 20 {
		t.Fatalf("expected target health 20 after formula damage, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"damage\":20") {
		t.Fatalf("expected attack payload damage 20, got %s", payloads)
	}
}

func TestRuntimeCombatUsesEquipmentTemplatesInFormula(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("template-formula-scene", 10*time.Millisecond)
	zone := world.NewZone("template-formula-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("template-formula-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "template-formula-attacker", "template-formula-zone", "template-formula-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("template-formula-target")
	targetActor, err := r.ConnectPlayer(targetConn, "template-formula-target", "template-formula-zone", "template-formula-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	if err := r.Inventory().Grant("template-formula-attacker", "bronze-sword-001", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}
	r.Equipment().SetTemplate(equipment.Template{
		TemplateID: "bronze-sword",
		Slot:       "weapon",
		Modifiers: map[string]int{
			"attack": 7,
		},
	})
	if err := r.Equipment().BindItemTemplate("bronze-sword-001", "bronze-sword"); err != nil {
		t.Fatalf("bind template: %v", err)
	}
	if err := r.Equipment().Equip("template-formula-attacker", "weapon", "bronze-sword-001"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}

	if err := r.Stats().Set("template-formula-attacker", "attack", stats.Value{Base: 3, Current: 3}); err != nil {
		t.Fatalf("set attacker attack: %v", err)
	}
	if err := r.Stats().Set("template-formula-target", "defense", stats.Value{Base: 2, Current: 2}); err != nil {
		t.Fatalf("set target defense: %v", err)
	}

	targetActor.SetHealth(40)
	r.Social().SetRelation("template-formula-attacker", "template-formula-target", social.RelationHostile)

	if err := r.AttackActor("template-formula-attacker", "template-formula-target", 10); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 22 {
		t.Fatalf("expected template-based equipment formula damage to leave 22 health, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"damage\":18") {
		t.Fatalf("expected template-based equipment damage 18, got %s", payloads)
	}
}

func TestRuntimeCombatCanMissWhenTargetDodgeExceedsHit(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("miss-scene", 10*time.Millisecond)
	zone := world.NewZone("miss-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("miss-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "miss-attacker", "miss-zone", "miss-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("miss-target")
	targetActor, err := r.ConnectPlayer(targetConn, "miss-target", "miss-zone", "miss-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(50)
	r.Social().SetRelation("miss-attacker", "miss-target", social.RelationHostile)

	if err := r.Stats().Set("miss-attacker", "hit", stats.Value{Base: 5, Current: 5}); err != nil {
		t.Fatalf("set attacker hit: %v", err)
	}
	if err := r.Stats().Set("miss-target", "dodge", stats.Value{Base: 12, Current: 12}); err != nil {
		t.Fatalf("set target dodge: %v", err)
	}

	if err := r.AttackActor("miss-attacker", "miss-target", 18); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 50 {
		t.Fatalf("expected missed attack not to change target health, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"missed\":true") || !strings.Contains(payloads, "\"damage\":0") {
		t.Fatalf("expected miss payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("miss-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "missed" {
		t.Fatalf("expected miss to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "hit_quality" {
		t.Fatalf("expected miss reasonType=hit_quality, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"missed\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"hit_quality\"") {
		t.Fatalf("expected miss combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanCritAndApplyResistance(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("crit-scene", 10*time.Millisecond)
	zone := world.NewZone("crit-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("crit-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "crit-attacker", "crit-zone", "crit-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("crit-target")
	targetActor, err := r.ConnectPlayer(targetConn, "crit-target", "crit-zone", "crit-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(60)
	r.Social().SetRelation("crit-attacker", "crit-target", social.RelationHostile)

	if err := r.Stats().Set("crit-attacker", "crit", stats.Value{Base: 15, Current: 15}); err != nil {
		t.Fatalf("set attacker crit: %v", err)
	}
	if err := r.Stats().Set("crit-target", "crit_resist", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set target crit resist: %v", err)
	}
	if err := r.Stats().Set("crit-target", "resistance", stats.Value{Base: 25, Current: 25}); err != nil {
		t.Fatalf("set target resistance: %v", err)
	}

	if err := r.AttackActor("crit-attacker", "crit-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 30 {
		t.Fatalf("expected crit and resistance to reduce target health to 30, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"critical\":true") || !strings.Contains(payloads, "\"mitigated\":10") || !strings.Contains(payloads, "\"damage\":30") {
		t.Fatalf("expected crit and resistance payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("crit-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "critical" {
		t.Fatalf("expected critical hit to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "critical" {
		t.Fatalf("expected critical hit reasonType=critical, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"critical\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"critical\"") {
		t.Fatalf("expected critical combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanBlockPartOfIncomingDamage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("block-scene", 10*time.Millisecond)
	zone := world.NewZone("block-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("block-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "block-attacker", "block-zone", "block-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("block-target")
	targetActor, err := r.ConnectPlayer(targetConn, "block-target", "block-zone", "block-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(60)
	r.Social().SetRelation("block-attacker", "block-target", social.RelationHostile)

	if err := r.Stats().Set("block-target", "block", stats.Value{Base: 12, Current: 12}); err != nil {
		t.Fatalf("set target block: %v", err)
	}
	if err := r.Stats().Set("block-attacker", "block_break", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set attacker block break: %v", err)
	}

	if err := r.AttackActor("block-attacker", "block-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 50 {
		t.Fatalf("expected block to reduce final damage to 10, got health %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"blocked\":true") || !strings.Contains(payloads, "\"blockedDamage\":10") || !strings.Contains(payloads, "\"damage\":10") {
		t.Fatalf("expected blocked payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("block-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "blocked" {
		t.Fatalf("expected blocked to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "block" {
		t.Fatalf("expected blocked reasonType=block, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"blocked\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"block\"") {
		t.Fatalf("expected blocked combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanProduceGlancingHit(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("glancing-scene", 10*time.Millisecond)
	zone := world.NewZone("glancing-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("glancing-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "glancing-attacker", "glancing-zone", "glancing-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("glancing-target")
	targetActor, err := r.ConnectPlayer(targetConn, "glancing-target", "glancing-zone", "glancing-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(60)
	r.Social().SetRelation("glancing-attacker", "glancing-target", social.RelationHostile)

	if err := r.Stats().Set("glancing-target", "glance", stats.Value{Base: 12, Current: 12}); err != nil {
		t.Fatalf("set target glance: %v", err)
	}
	if err := r.Stats().Set("glancing-attacker", "precision", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set attacker precision: %v", err)
	}

	if err := r.AttackActor("glancing-attacker", "glancing-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 50 {
		t.Fatalf("expected glancing hit to reduce final damage to 10, got health %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"glancing\":true") || !strings.Contains(payloads, "\"glancingDamage\":10") || !strings.Contains(payloads, "\"damage\":10") {
		t.Fatalf("expected glancing payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("glancing-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "glancing" {
		t.Fatalf("expected glancing to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "hit_quality" {
		t.Fatalf("expected glancing reasonType=hit_quality, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"glancing\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"hit_quality\"") {
		t.Fatalf("expected glancing combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanBeImmuneToDamage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("immune-scene", 10*time.Millisecond)
	zone := world.NewZone("immune-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("immune-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "immune-attacker", "immune-zone", "immune-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("immune-target")
	targetActor, err := r.ConnectPlayer(targetConn, "immune-target", "immune-zone", "immune-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(60)
	r.Social().SetRelation("immune-attacker", "immune-target", social.RelationHostile)

	if err := r.Stats().Set("immune-target", "damage_immune", stats.Value{Base: 12, Current: 12}); err != nil {
		t.Fatalf("set target immunity: %v", err)
	}
	if err := r.Stats().Set("immune-attacker", "immune_break", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set attacker immune break: %v", err)
	}

	if err := r.AttackActor("immune-attacker", "immune-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 60 {
		t.Fatalf("expected immune target health to stay 60, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"immune\":true") || !strings.Contains(payloads, "\"damage\":0") || !strings.Contains(payloads, "\"remainingHealth\":60") {
		t.Fatalf("expected immune payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("immune-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "damage_immune" {
		t.Fatalf("expected immune attack to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "immunity" {
		t.Fatalf("expected immune attack reasonType=immunity, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"damage_immune\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"immunity\"") {
		t.Fatalf("expected immune attack combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanExecuteLowHealthTargetThroughShield(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("execute-scene", 10*time.Millisecond)
	zone := world.NewZone("execute-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("execute-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "execute-attacker", "execute-zone", "execute-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("execute-target")
	targetActor, err := r.ConnectPlayer(targetConn, "execute-target", "execute-zone", "execute-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(15)
	if err := r.ApplyShield("execute-attacker", "execute-target", 12); err != nil {
		t.Fatalf("apply shield: %v", err)
	}
	r.Social().SetRelation("execute-attacker", "execute-target", social.RelationHostile)

	if err := r.Stats().Set("execute-attacker", "execute_threshold", stats.Value{Base: 20, Current: 20}); err != nil {
		t.Fatalf("set execute threshold: %v", err)
	}
	if err := r.Stats().Set("execute-target", "execute_guard", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set execute guard: %v", err)
	}

	if err := r.AttackActor("execute-attacker", "execute-target", 5); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 0 {
		t.Fatalf("expected executed target health to drop to 0, got %d", health)
	}
	if shield := targetActor.Shield(); shield != 0 {
		t.Fatalf("expected execute to consume remaining shield, got %d", shield)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"executed\":true") || !strings.Contains(payloads, "\"remainingHealth\":0") || !strings.Contains(payloads, "actor_died") {
		t.Fatalf("expected execute payload and death event, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"executed\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"execution\"") ||
		!strings.Contains(payloads, "\"resultTags\":[\"executed\",\"shield_broken\"]") {
		t.Fatalf("expected execute combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatObservationKeepsCriticalReasonAndResultTags(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("critical-tags-scene", 10*time.Millisecond)
	zone := world.NewZone("critical-tags-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("critical-tags-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "critical-tags-attacker", "critical-tags-zone", "critical-tags-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("critical-tags-target")
	targetActor, err := r.ConnectPlayer(targetConn, "critical-tags-target", "critical-tags-zone", "critical-tags-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(60)
	r.Social().SetRelation("critical-tags-attacker", "critical-tags-target", social.RelationHostile)

	if err := r.Stats().Set("critical-tags-attacker", "crit", stats.Value{Base: 15, Current: 15}); err != nil {
		t.Fatalf("set attacker crit: %v", err)
	}
	if err := r.Stats().Set("critical-tags-target", "block", stats.Value{Base: 12, Current: 12}); err != nil {
		t.Fatalf("set target block: %v", err)
	}

	if err := r.AttackActor("critical-tags-attacker", "critical-tags-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 40 {
		t.Fatalf("expected critical blocked hit to reduce final damage to 20, got health %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"critical\":true") || !strings.Contains(payloads, "\"blocked\":true") || !strings.Contains(payloads, "\"damage\":20") {
		t.Fatalf("expected critical blocked payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("critical-tags-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "critical" {
		t.Fatalf("expected critical blocked hit to keep critical as last combat transition reason, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "critical" {
		t.Fatalf("expected critical blocked hit reasonType=critical, got %+v", snapshot.LastTransition)
	}
	if !reflect.DeepEqual(snapshot.LastTransition.ResultTags, []world.CombatTag{world.CombatTagBlocked, world.CombatTagCritical}) {
		t.Fatalf("expected critical blocked resultTags [blocked critical], got %+v", snapshot.LastTransition.ResultTags)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"critical\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"critical\"") ||
		!strings.Contains(payloads, "\"resultTags\":[\"blocked\",\"critical\"]") {
		t.Fatalf("expected critical blocked combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanTriggerFatalProtection(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("fatal-protect-scene", 10*time.Millisecond)
	zone := world.NewZone("fatal-protect-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("fatal-protect-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "fatal-protect-attacker", "fatal-protect-zone", "fatal-protect-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("fatal-protect-target")
	targetActor, err := r.ConnectPlayer(targetConn, "fatal-protect-target", "fatal-protect-zone", "fatal-protect-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(30)
	r.Social().SetRelation("fatal-protect-attacker", "fatal-protect-target", social.RelationHostile)

	if err := r.Stats().Set("fatal-protect-target", "fatal_protect", stats.Value{Base: 10, Current: 10}); err != nil {
		t.Fatalf("set fatal protect: %v", err)
	}
	if err := r.Stats().Set("fatal-protect-attacker", "protect_break", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set protect break: %v", err)
	}

	if err := r.AttackActor("fatal-protect-attacker", "fatal-protect-target", 40); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 1 {
		t.Fatalf("expected fatal protection to keep target at 1 health, got %d", health)
	}
	if !targetActor.Alive() {
		t.Fatalf("expected target to remain alive after fatal protection")
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"fatalProtected\":true") || !strings.Contains(payloads, "\"preventedDamage\":11") || !strings.Contains(payloads, "\"remainingHealth\":1") {
		t.Fatalf("expected fatal protection payload, got %s", payloads)
	}
	if strings.Contains(payloads, "actor_died") {
		t.Fatalf("expected fatal protection to suppress death event, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("fatal-protect-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "fatal_protected" {
		t.Fatalf("expected fatal protection to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "near_death" {
		t.Fatalf("expected fatal protection reasonType=near_death, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"fatal_protected\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"near_death\"") {
		t.Fatalf("expected fatal protection combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatCanPerfectBlockAllDamage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("perfect-block-scene", 10*time.Millisecond)
	zone := world.NewZone("perfect-block-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("perfect-block-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "perfect-block-attacker", "perfect-block-zone", "perfect-block-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("perfect-block-target")
	targetActor, err := r.ConnectPlayer(targetConn, "perfect-block-target", "perfect-block-zone", "perfect-block-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(60)
	r.Social().SetRelation("perfect-block-attacker", "perfect-block-target", social.RelationHostile)

	if err := r.Stats().Set("perfect-block-target", "perfect_block", stats.Value{Base: 10, Current: 10}); err != nil {
		t.Fatalf("set perfect block: %v", err)
	}
	if err := r.Stats().Set("perfect-block-attacker", "block_break", stats.Value{Base: 0, Current: 0}); err != nil {
		t.Fatalf("set block break: %v", err)
	}

	if err := r.AttackActor("perfect-block-attacker", "perfect-block-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 60 {
		t.Fatalf("expected perfect block to keep target health at 60, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"perfectBlocked\":true") || !strings.Contains(payloads, "\"damage\":0") {
		t.Fatalf("expected perfect block payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("perfect-block-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "perfect_blocked" {
		t.Fatalf("expected perfect blocked to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "block" {
		t.Fatalf("expected perfect blocked reasonType=block, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"perfect_blocked\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"block\"") {
		t.Fatalf("expected perfect blocked combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCombatMarksShieldBrokenWhenShieldIsConsumed(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("shield-break-scene", 10*time.Millisecond)
	zone := world.NewZone("shield-break-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("shield-break-caster")
	if _, err := r.ConnectPlayer(casterConn, "shield-break-caster", "shield-break-zone", "shield-break-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("shield-break-target")
	targetActor, err := r.ConnectPlayer(targetConn, "shield-break-target", "shield-break-zone", "shield-break-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	attackerConn := connection.NewMemory("shield-break-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "shield-break-attacker", "shield-break-zone", "shield-break-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}

	targetActor.SetHealth(50)
	if err := r.ApplyShield("shield-break-caster", "shield-break-target", 12); err != nil {
		t.Fatalf("apply shield: %v", err)
	}
	r.Social().SetRelation("shield-break-attacker", "shield-break-target", social.RelationHostile)

	if err := r.AttackActor("shield-break-attacker", "shield-break-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if shield := targetActor.Shield(); shield != 0 {
		t.Fatalf("expected shield to be consumed, got %d", shield)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"shieldBroken\":true") {
		t.Fatalf("expected shield broken payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("shield-break-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "shield_broken" {
		t.Fatalf("expected shield broken to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "defense_break" {
		t.Fatalf("expected shield broken reasonType=defense_break, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"shield_broken\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"defense_break\"") {
		t.Fatalf("expected shield broken combat observation payload, got %s", payloads)
	}
}

func TestRuntimeCastSkillValidatesLearnManaAndCooldown(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("skill-rule-scene", 10*time.Millisecond)
	zone := world.NewZone("skill-rule-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("skill-rule-player")
	if _, err := r.ConnectPlayer(conn, "skill-rule-player", "skill-rule-zone", "skill-rule-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("skill-rule-slime", 0, 0, 80))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("skill-rule-player", "mana", stats.Value{Base: 30, Current: 30}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("skill-rule-player", "fireball", 1); err != nil {
		t.Fatalf("learn fireball: %v", err)
	}
	r.Skills().SetDefinition("fireball", skills.Definition{
		SkillID:  "fireball",
		ManaCost: 10,
		Cooldown: 50 * time.Millisecond,
	})

	if err := r.CastSkill("skill-rule-player", "skill-rule-slime", "fireball", 12); err != nil {
		t.Fatalf("cast first skill: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if mana := r.Stats().Current("skill-rule-player", "mana"); mana != 20 {
		t.Fatalf("expected mana 20 after first cast, got %d", mana)
	}
	if health := monster.Health(); health != 68 {
		t.Fatalf("expected monster health 68 after first cast, got %d", health)
	}

	if err := r.CastSkill("skill-rule-player", "skill-rule-slime", "fireball", 12); err == nil {
		t.Fatalf("expected second cast during cooldown to fail")
	}

	time.Sleep(60 * time.Millisecond)
	if err := r.CastSkill("skill-rule-player", "skill-rule-slime", "fireball", 12); err != nil {
		t.Fatalf("cast second skill after cooldown: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if mana := r.Stats().Current("skill-rule-player", "mana"); mana != 10 {
		t.Fatalf("expected mana 10 after second successful cast, got %d", mana)
	}
}

func TestRuntimeMoveInterruptsSkillCastAndRefundsMana(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("cast-move-scene", 10*time.Millisecond)
	zone := world.NewZone("cast-move-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("cast-move-player")
	if _, err := r.ConnectPlayer(conn, "cast-move-player", "cast-move-zone", "cast-move-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("cast-move-slime", 0, 0, 70))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("cast-move-player", "mana", stats.Value{Base: 20, Current: 20}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("cast-move-player", "storm", 1); err != nil {
		t.Fatalf("learn storm: %v", err)
	}
	r.Skills().SetDefinition("storm", skills.Definition{
		SkillID:  "storm",
		ManaCost: 12,
		CastTime: 90 * time.Millisecond,
		Cooldown: 60 * time.Millisecond,
	})

	if err := r.CastSkill("cast-move-player", "cast-move-slime", "storm", 20); err != nil {
		t.Fatalf("cast storm: %v", err)
	}
	if mana := r.Stats().Current("cast-move-player", "mana"); mana != 8 {
		t.Fatalf("expected mana to be reserved during cast, got %d", mana)
	}

	time.Sleep(20 * time.Millisecond)
	if err := r.MovePlayer("cast-move-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if health := monster.Health(); health != 70 {
		t.Fatalf("expected interrupted cast not to damage target, got %d", health)
	}
	if mana := r.Stats().Current("cast-move-player", "mana"); mana != 20 {
		t.Fatalf("expected interrupted cast to refund mana, got %d", mana)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_interrupted\"") || !strings.Contains(payloads, "\"reason\":\"move\"") {
		t.Fatalf("expected cast interrupted payload, got %s", payloads)
	}

	if err := r.CastSkill("cast-move-player", "cast-move-slime", "storm", 20); err != nil {
		t.Fatalf("expected recast after interrupt without cooldown lock, got %v", err)
	}
}

func TestRuntimeControlBuffInterruptsSkillCast(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("cast-control-scene", 10*time.Millisecond)
	zone := world.NewZone("cast-control-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("cast-control-player")
	if _, err := r.ConnectPlayer(conn, "cast-control-player", "cast-control-zone", "cast-control-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("cast-control-slime", 0, 0, 55))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("cast-control-player", "mana", stats.Value{Base: 25, Current: 25}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("cast-control-player", "flare", 1); err != nil {
		t.Fatalf("learn flare: %v", err)
	}
	r.Skills().SetDefinition("flare", skills.Definition{
		SkillID:  "flare",
		ManaCost: 10,
		CastTime: 100 * time.Millisecond,
	})

	if err := r.CastSkill("cast-control-player", "cast-control-slime", "flare", 16); err != nil {
		t.Fatalf("cast flare: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if err := r.Buffs().Add("cast-control-player", buffs.Entry{
		BuffID:      "silence-cast",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlSilence,
		Dispellable: true,
		ExpiresAt:   time.Now().Add(time.Second),
	}); err != nil {
		t.Fatalf("add silence: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := monster.Health(); health != 55 {
		t.Fatalf("expected silence to interrupt cast before damage, got %d", health)
	}
	if mana := r.Stats().Current("cast-control-player", "mana"); mana != 25 {
		t.Fatalf("expected interrupted cast to refund mana, got %d", mana)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_interrupted\"") || !strings.Contains(payloads, "control:silence") {
		t.Fatalf("expected silence interruption payload, got %s", payloads)
	}
}

func TestRuntimeChannelSkillAppliesMultipleTicksBeforeCompletion(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("channel-scene", 10*time.Millisecond)
	zone := world.NewZone("channel-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("channel-player")
	if _, err := r.ConnectPlayer(conn, "channel-player", "channel-zone", "channel-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("channel-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("channel-player", "arc-beam", 1); err != nil {
		t.Fatalf("learn arc-beam: %v", err)
	}
	r.Skills().SetDefinition("arc-beam", skills.Definition{
		SkillID:         "arc-beam",
		ChannelTicks:    3,
		ChannelInterval: 40 * time.Millisecond,
	})

	if err := r.CastSkill("channel-player", "channel-slime", "arc-beam", 6); err != nil {
		t.Fatalf("cast arc-beam: %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	if health := monster.Health(); health != 60 {
		t.Fatalf("expected no damage before first channel tick, got %d", health)
	}

	time.Sleep(35 * time.Millisecond)
	if health := monster.Health(); health != 54 {
		t.Fatalf("expected first channel tick to reduce health to 54, got %d", health)
	}

	time.Sleep(45 * time.Millisecond)
	if health := monster.Health(); health != 48 {
		t.Fatalf("expected second channel tick to reduce health to 48, got %d", health)
	}

	time.Sleep(60 * time.Millisecond)
	if health := monster.Health(); health != 42 {
		t.Fatalf("expected third channel tick to reduce health to 42, got %d", health)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_started\"") || !strings.Contains(payloads, "\"eventType\":\"actor_cast_completed\"") {
		t.Fatalf("expected channel start and completion payloads, got %s", payloads)
	}
}

func TestRuntimeChannelSkillCanContinueWhileMovingWhenAllowed(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("channel-move-scene", 10*time.Millisecond)
	zone := world.NewZone("channel-move-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("channel-move-player")
	if _, err := r.ConnectPlayer(conn, "channel-move-player", "channel-move-zone", "channel-move-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("channel-move-slime", 0, 0, 65))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("channel-move-player", "spin-beam", 1); err != nil {
		t.Fatalf("learn spin-beam: %v", err)
	}
	r.Skills().SetDefinition("spin-beam", skills.Definition{
		SkillID:         "spin-beam",
		ChannelTicks:    3,
		ChannelInterval: 35 * time.Millisecond,
		AllowMove:       true,
	})

	if err := r.CastSkill("channel-move-player", "channel-move-slime", "spin-beam", 5); err != nil {
		t.Fatalf("cast spin-beam: %v", err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := r.MovePlayer("channel-move-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	if health := monster.Health(); health != 50 {
		t.Fatalf("expected move-allowed channel to complete all ticks, got %d", health)
	}
	payloads := joinPayloads(conn.Outbox())
	if strings.Contains(payloads, "\"eventType\":\"actor_cast_interrupted\"") {
		t.Fatalf("expected move-allowed channel not to be interrupted, got %s", payloads)
	}
}

func TestRuntimePureChannelSkillEmitsChannelStartedTransitionAndSnapshotStage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("pure-channel-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("pure-channel-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("pure-channel-transition-player")
	if _, err := r.ConnectPlayer(conn, "pure-channel-transition-player", "pure-channel-transition-zone", "pure-channel-transition-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("pure-channel-transition-slime", 0, 0, 72))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("pure-channel-transition-player", "beam", 1); err != nil {
		t.Fatalf("learn beam: %v", err)
	}
	r.Skills().SetDefinition("beam", skills.Definition{
		SkillID:         "beam",
		ChannelTicks:    3,
		ChannelInterval: 40 * time.Millisecond,
	})

	if err := r.CastSkill("pure-channel-transition-player", "pure-channel-transition-slime", "beam", 6); err != nil {
		t.Fatalf("cast beam: %v", err)
	}
	time.Sleep(15 * time.Millisecond)

	snapshot, err := r.BuildPlayerSnapshot("pure-channel-transition-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.Combat.Stage != rt.CombatStageChanneling {
		t.Fatalf("expected pure channel snapshot stage channeling, got %+v", snapshot.Combat)
	}
	if snapshot.Combat.Casting == nil || !runtimeReadStructBoolField(t, reflect.ValueOf(snapshot.Combat.Casting), "Channeling") {
		t.Fatalf("expected pure channel snapshot to mark active cast as channeling, got %+v", snapshot.Combat.Casting)
	}

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"channeling\"") || !strings.Contains(payloads, "\"reason\":\"channel_started\"") || !strings.Contains(payloads, "\"reasonType\":\"channel\"") {
		t.Fatalf("expected channel_started combat transition payload, got %s", payloads)
	}
}

func TestRuntimeReconnectPlayerPushesPureChannelStateSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("reconnect-pure-channel-scene", 10*time.Millisecond)
	zone := world.NewZone("reconnect-pure-channel-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reconnect-pure-channel-old")
	if _, err := r.ConnectPlayer(oldConn, "reconnect-pure-channel-player", "reconnect-pure-channel-zone", "reconnect-pure-channel-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("reconnect-pure-channel-slime", 0, 0, 72))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("reconnect-pure-channel-player", "beam", 1); err != nil {
		t.Fatalf("learn beam: %v", err)
	}
	r.Skills().SetDefinition("beam", skills.Definition{
		SkillID:         "beam",
		ChannelTicks:    3,
		ChannelInterval: 40 * time.Millisecond,
	})

	if err := r.CastSkill("reconnect-pure-channel-player", "reconnect-pure-channel-slime", "beam", 6); err != nil {
		t.Fatalf("cast beam: %v", err)
	}
	time.Sleep(15 * time.Millisecond)

	newConn := connection.NewMemory("reconnect-pure-channel-new")
	snapshot, err := r.ReconnectPlayer(newConn, "reconnect-pure-channel-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}

	combat, ok := snapshot.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected reconnect snapshot to carry combat state, got %#v", snapshot.PlayerState)
	}
	if combat.Stage != rt.CombatStageChanneling {
		t.Fatalf("expected reconnect combat snapshot to keep channeling stage, got %+v", combat)
	}
	if combat.Casting == nil || !runtimeReadStructBoolField(t, reflect.ValueOf(combat.Casting), "Channeling") {
		t.Fatalf("expected reconnect combat snapshot to expose channeling cast flag, got %+v", combat.Casting)
	}
	if combat.Casting == nil || combat.Casting.SkillID != "beam" {
		t.Fatalf("expected reconnect combat snapshot to expose beam cast, got %+v", combat.Casting)
	}

	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"playerState\"") || !strings.Contains(payloads, "\"channeling\":true") {
		t.Fatalf("expected reconnect payload to include explicit channeling cast flag, got %s", payloads)
	}
}

func TestRuntimeMoveInterruptDuringPureChannelEmitsChannelingToIdleTransition(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("pure-channel-move-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("pure-channel-move-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("pure-channel-move-transition-player")
	if _, err := r.ConnectPlayer(conn, "pure-channel-move-transition-player", "pure-channel-move-transition-zone", "pure-channel-move-transition-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("pure-channel-move-transition-slime", 0, 0, 80))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("pure-channel-move-transition-player", "drill", 1); err != nil {
		t.Fatalf("learn drill: %v", err)
	}
	r.Skills().SetDefinition("drill", skills.Definition{
		SkillID:         "drill",
		ChannelTicks:    4,
		ChannelInterval: 40 * time.Millisecond,
	})

	if err := r.CastSkill("pure-channel-move-transition-player", "pure-channel-move-transition-slime", "drill", 5); err != nil {
		t.Fatalf("cast drill: %v", err)
	}
	time.Sleep(55 * time.Millisecond)
	if health := monster.Health(); health != 75 {
		t.Fatalf("expected first pure channel tick before move interrupt, got %d", health)
	}

	if err := r.MovePlayer("pure-channel-move-transition-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"fromStage\":\"channeling\"") || !strings.Contains(payloads, "\"toStage\":\"idle\"") || !strings.Contains(payloads, "\"reason\":\"move\"") {
		t.Fatalf("expected move interrupt combat transition from channeling to idle, got %s", payloads)
	}

	snapshot, err := r.BuildPlayerSnapshot("pure-channel-move-transition-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.Combat.LastTransition == nil || snapshot.Combat.LastTransition.FromStage != rt.CombatStageChanneling || snapshot.Combat.LastTransition.ToStage != rt.CombatStageIdle || snapshot.Combat.LastTransition.Reason != "move" {
		t.Fatalf("expected last transition channeling -> idle after move interrupt, got %+v", snapshot.Combat.LastTransition)
	}
}

func TestRuntimeChannelSkillInterruptStopsFurtherTicksWithoutRefundAfterProgress(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("channel-interrupt-scene", 10*time.Millisecond)
	zone := world.NewZone("channel-interrupt-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("channel-interrupt-player")
	if _, err := r.ConnectPlayer(conn, "channel-interrupt-player", "channel-interrupt-zone", "channel-interrupt-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("channel-interrupt-slime", 0, 0, 80))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("channel-interrupt-player", "mana", stats.Value{Base: 40, Current: 40}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("channel-interrupt-player", "drain-ray", 1); err != nil {
		t.Fatalf("learn drain-ray: %v", err)
	}
	r.Skills().SetDefinition("drain-ray", skills.Definition{
		SkillID:         "drain-ray",
		ManaCost:        10,
		ChannelTicks:    4,
		ChannelInterval: 40 * time.Millisecond,
	})

	if err := r.CastSkill("channel-interrupt-player", "channel-interrupt-slime", "drain-ray", 7); err != nil {
		t.Fatalf("cast drain-ray: %v", err)
	}

	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) && monster.Health() == 80 {
		time.Sleep(10 * time.Millisecond)
	}
	if health := monster.Health(); health != 73 {
		t.Fatalf("expected first channel tick to land before interrupt, got %d", health)
	}

	if err := r.Buffs().Add("channel-interrupt-player", buffs.Entry{
		BuffID:      "stun-channel",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlStun,
		Dispellable: true,
		ExpiresAt:   time.Now().Add(time.Second),
	}); err != nil {
		t.Fatalf("add stun: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if health := monster.Health(); health != 73 {
		t.Fatalf("expected interrupt to stop later channel ticks, got %d", health)
	}
	if mana := r.Stats().Current("channel-interrupt-player", "mana"); mana != 30 {
		t.Fatalf("expected progressed channel not to refund mana, got %d", mana)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_interrupted\"") || !strings.Contains(payloads, "control:stun") {
		t.Fatalf("expected channel interrupt payload, got %s", payloads)
	}

	if err := r.Buffs().Remove("channel-interrupt-player", "stun-channel"); err != nil {
		t.Fatalf("remove stun: %v", err)
	}
	if err := r.CastSkill("channel-interrupt-player", "channel-interrupt-slime", "drain-ray", 7); err != nil {
		t.Fatalf("expected interrupt to stop future ticks without locking recast, got %v", err)
	}
}

func TestRuntimeControlInterruptDuringChannelEmitsChannelingToControlledTransition(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("channel-control-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("channel-control-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("channel-control-transition-player")
	if _, err := r.ConnectPlayer(conn, "channel-control-transition-player", "channel-control-transition-zone", "channel-control-transition-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("channel-control-transition-slime", 0, 0, 80))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("channel-control-transition-player", "mana", stats.Value{Base: 40, Current: 40}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("channel-control-transition-player", "drain-ray", 1); err != nil {
		t.Fatalf("learn drain-ray: %v", err)
	}
	r.Skills().SetDefinition("drain-ray", skills.Definition{
		SkillID:         "drain-ray",
		ManaCost:        10,
		ChannelTicks:    4,
		ChannelInterval: 40 * time.Millisecond,
	})

	if err := r.CastSkill("channel-control-transition-player", "channel-control-transition-slime", "drain-ray", 7); err != nil {
		t.Fatalf("cast drain-ray: %v", err)
	}
	time.Sleep(55 * time.Millisecond)

	if err := r.Buffs().Add("channel-control-transition-player", buffs.Entry{
		BuffID:      "channel-control-stun",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlStun,
		Dispellable: true,
		ExpiresAt:   time.Now().Add(time.Second),
	}); err != nil {
		t.Fatalf("add stun: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"fromStage\":\"channeling\"") || !strings.Contains(payloads, "\"toStage\":\"controlled\"") || !strings.Contains(payloads, "\"reason\":\"control:stun\"") {
		t.Fatalf("expected control interrupt combat transition from channeling to controlled, got %s", payloads)
	}

	snapshot, err := r.BuildPlayerSnapshot("channel-control-transition-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.Combat.Stage != rt.CombatStageControlled {
		t.Fatalf("expected snapshot stage controlled after stun interrupt, got %+v", snapshot.Combat)
	}
	if snapshot.Combat.LastTransition == nil || snapshot.Combat.LastTransition.FromStage != rt.CombatStageChanneling || snapshot.Combat.LastTransition.ToStage != rt.CombatStageControlled || snapshot.Combat.LastTransition.Reason != "control:stun" {
		t.Fatalf("expected last transition channeling -> controlled after stun interrupt, got %+v", snapshot.Combat.LastTransition)
	}
}

func TestRuntimeControlInterruptDuringCastAndClearEmitsCastingToControlledThenIdle(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("cast-control-clear-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("cast-control-clear-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("cast-control-clear-transition-player")
	if _, err := r.ConnectPlayer(conn, "cast-control-clear-transition-player", "cast-control-clear-transition-zone", "cast-control-clear-transition-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("cast-control-clear-transition-slime", 0, 0, 80))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("cast-control-clear-transition-player", "mana", stats.Value{Base: 40, Current: 40}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("cast-control-clear-transition-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 10,
		CastTime: 200 * time.Millisecond,
	})

	if err := r.CastSkill("cast-control-clear-transition-player", "cast-control-clear-transition-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.Buffs().Add("cast-control-clear-transition-player", buffs.Entry{
		BuffID:      "cast-control-clear-silence",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlSilence,
		Dispellable: true,
		ExpiresAt:   time.Now().Add(time.Second),
	}); err != nil {
		t.Fatalf("add silence: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.Buffs().Remove("cast-control-clear-transition-player", "cast-control-clear-silence"); err != nil {
		t.Fatalf("remove silence: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"fromStage\":\"casting\"") || !strings.Contains(payloads, "\"toStage\":\"controlled\"") || !strings.Contains(payloads, "\"reason\":\"control:silence\"") || !strings.Contains(payloads, "\"reasonType\":\"control\"") {
		t.Fatalf("expected cast interrupt combat transition from casting to controlled, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"fromStage\":\"controlled\"") || !strings.Contains(payloads, "\"toStage\":\"idle\"") || !strings.Contains(payloads, "\"reason\":\"control_cleared:silence\"") || !strings.Contains(payloads, "\"reasonType\":\"control\"") {
		t.Fatalf("expected control cleared transition back to idle, got %s", payloads)
	}

	snapshot, err := r.BuildPlayerSnapshot("cast-control-clear-transition-player")
	if err != nil {
		t.Fatalf("build player snapshot: %v", err)
	}
	if snapshot.Combat.Stage != rt.CombatStageIdle {
		t.Fatalf("expected player stage idle after control cleared, got %+v", snapshot.Combat)
	}
	if snapshot.Combat.LastTransition == nil || snapshot.Combat.LastTransition.FromStage != rt.CombatStageControlled || snapshot.Combat.LastTransition.ToStage != rt.CombatStageIdle || snapshot.Combat.LastTransition.Reason != "control_cleared:silence" || runtimeReadStructStringField(t, reflect.ValueOf(snapshot.Combat.LastTransition), "ReasonType") != "control" {
		t.Fatalf("expected latest transition controlled -> idle after control clear, got %+v", snapshot.Combat.LastTransition)
	}
}

func TestRuntimeCastSkillAppliesSharedCooldownAcrossSkills(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("skill-shared-cooldown-scene", 10*time.Millisecond)
	zone := world.NewZone("skill-shared-cooldown-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("shared-cooldown-player")
	if _, err := r.ConnectPlayer(conn, "shared-cooldown-player", "skill-shared-cooldown-zone", "skill-shared-cooldown-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	firstTarget := scene.Enter(world.NewMonster("shared-cooldown-slime-a", 0, 0, 60))
	secondTarget := scene.Enter(world.NewMonster("shared-cooldown-slime-b", 1, 0, 60))
	if firstTarget == nil || secondTarget == nil {
		t.Fatalf("expected monster targets")
	}

	if err := r.Skills().Learn("shared-cooldown-player", "fireball", 1); err != nil {
		t.Fatalf("learn fireball: %v", err)
	}
	if err := r.Skills().Learn("shared-cooldown-player", "ice-lance", 1); err != nil {
		t.Fatalf("learn ice-lance: %v", err)
	}
	r.Skills().SetDefinition("fireball", skills.Definition{
		SkillID:        "fireball",
		SharedCooldown: 80 * time.Millisecond,
	})
	r.Skills().SetDefinition("ice-lance", skills.Definition{
		SkillID:        "ice-lance",
		SharedCooldown: 80 * time.Millisecond,
	})

	if err := r.CastSkill("shared-cooldown-player", "shared-cooldown-slime-a", "fireball", 10); err != nil {
		t.Fatalf("cast fireball: %v", err)
	}
	if err := r.CastSkill("shared-cooldown-player", "shared-cooldown-slime-b", "ice-lance", 9); !errors.Is(err, rt.ErrSkillNotReady) {
		t.Fatalf("expected shared cooldown rejection, got %v", err)
	}

	time.Sleep(100 * time.Millisecond)
	if err := r.CastSkill("shared-cooldown-player", "shared-cooldown-slime-b", "ice-lance", 9); err != nil {
		t.Fatalf("cast ice-lance after shared cooldown: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := firstTarget.Health(); health != 50 {
		t.Fatalf("expected first target health 50, got %d", health)
	}
	if health := secondTarget.Health(); health != 51 {
		t.Fatalf("expected second target health 51, got %d", health)
	}
}

func TestRuntimeCastSkillHitsNearbyTargetsForAreaSkill(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("skill-area-scene", 10*time.Millisecond)
	zone := world.NewZone("skill-area-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("skill-area-player")
	if _, err := r.ConnectPlayer(casterConn, "skill-area-player", "skill-area-zone", "skill-area-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	primary := scene.Enter(world.NewMonster("skill-area-slime-a", 0, 0, 50))
	nearby := scene.Enter(world.NewMonster("skill-area-slime-b", 2, 1, 50))
	distant := scene.Enter(world.NewMonster("skill-area-slime-c", 9, 9, 50))
	if primary == nil || nearby == nil || distant == nil {
		t.Fatalf("expected area targets")
	}

	if err := r.Skills().Learn("skill-area-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:    "meteor",
		AreaRadius: 3,
		MaxTargets: 3,
	})

	if err := r.CastSkill("skill-area-player", "skill-area-slime-a", "meteor", 11); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := primary.Health(); health != 39 {
		t.Fatalf("expected primary target health 39, got %d", health)
	}
	if health := nearby.Health(); health != 39 {
		t.Fatalf("expected nearby target health 39, got %d", health)
	}
	if health := distant.Health(); health != 50 {
		t.Fatalf("expected distant target health 50, got %d", health)
	}

	payloads := joinPayloads(casterConn.Outbox())
	if strings.Count(payloads, "\"skillId\":\"meteor\"") < 2 {
		t.Fatalf("expected area skill to emit multiple attack payloads, got %s", payloads)
	}
}

func TestRuntimeCastSkillRejectsIllegalTargetKind(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("skill-target-kind-scene", 10*time.Millisecond)
	zone := world.NewZone("skill-target-kind-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("skill-target-kind-caster"), "skill-target-kind-caster", "skill-target-kind-zone", "skill-target-kind-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("skill-target-kind-player")
	targetActor, err := r.ConnectPlayer(targetConn, "skill-target-kind-player", "skill-target-kind-zone", "skill-target-kind-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(40)
	r.Social().SetRelation("skill-target-kind-caster", "skill-target-kind-player", social.RelationHostile)

	if err := r.Skills().Learn("skill-target-kind-caster", "monster-shot", 1); err != nil {
		t.Fatalf("learn monster-shot: %v", err)
	}
	r.Skills().SetDefinition("monster-shot", skills.Definition{
		SkillID:        "monster-shot",
		TargetRelation: skills.TargetRelationHostile,
		TargetKind:     skills.TargetKindMonster,
	})

	if err := r.CastSkill("skill-target-kind-caster", "skill-target-kind-player", "monster-shot", 12); !errors.Is(err, rt.ErrSkillTargetNotAllowed) {
		t.Fatalf("expected illegal target rejection, got %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 40 {
		t.Fatalf("expected rejected cast not to change target health, got %d", health)
	}
	if payloads := joinPayloads(targetConn.Outbox()); strings.Contains(payloads, "\"skillId\":\"monster-shot\"") {
		t.Fatalf("expected rejected cast not to emit skill payload, got %s", payloads)
	}
}

func TestRuntimeHealActorRestoresHealthAndBroadcastsEvent(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("heal-scene", 10*time.Millisecond)
	zone := world.NewZone("heal-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	healerConn := connection.NewMemory("healer")
	if _, err := r.ConnectPlayer(healerConn, "healer", "heal-zone", "heal-scene"); err != nil {
		t.Fatalf("connect healer: %v", err)
	}
	targetConn := connection.NewMemory("heal-target")
	targetActor, err := r.ConnectPlayer(targetConn, "heal-target", "heal-zone", "heal-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetHealth(30)
	if err := r.HealActor("healer", "heal-target", 15); err != nil {
		t.Fatalf("heal target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 45 {
		t.Fatalf("expected healed target health 45, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "actor_healed") || !strings.Contains(payloads, "\"amount\":15") {
		t.Fatalf("expected heal event payload, got %s", payloads)
	}
}

func TestRuntimeApplyShieldAbsorbsIncomingDamage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("shield-scene", 10*time.Millisecond)
	zone := world.NewZone("shield-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("shield-caster")
	if _, err := r.ConnectPlayer(casterConn, "shield-caster", "shield-zone", "shield-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("shield-target")
	targetActor, err := r.ConnectPlayer(targetConn, "shield-target", "shield-zone", "shield-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	attackerConn := connection.NewMemory("shield-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "shield-attacker", "shield-zone", "shield-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}

	targetActor.SetHealth(50)
	if err := r.ApplyShield("shield-caster", "shield-target", 12); err != nil {
		t.Fatalf("apply shield: %v", err)
	}
	r.Social().SetRelation("shield-attacker", "shield-target", social.RelationHostile)
	if err := r.AttackActor("shield-attacker", "shield-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if health := targetActor.Health(); health != 42 {
		t.Fatalf("expected shielded target health 42, got %d", health)
	}
	if shield := targetActor.Shield(); shield != 0 {
		t.Fatalf("expected shield to be consumed, got %d", shield)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "actor_shielded") || !strings.Contains(payloads, "\"absorbed\":12") {
		t.Fatalf("expected shield payloads with absorbed damage, got %s", payloads)
	}
}

func TestRuntimeShieldPierceBypassesPartOfShield(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("shield-pierce-scene", 10*time.Millisecond)
	zone := world.NewZone("shield-pierce-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("shield-pierce-caster")
	if _, err := r.ConnectPlayer(casterConn, "shield-pierce-caster", "shield-pierce-zone", "shield-pierce-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("shield-pierce-target")
	targetActor, err := r.ConnectPlayer(targetConn, "shield-pierce-target", "shield-pierce-zone", "shield-pierce-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	attackerConn := connection.NewMemory("shield-pierce-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "shield-pierce-attacker", "shield-pierce-zone", "shield-pierce-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}

	targetActor.SetHealth(50)
	if err := r.ApplyShield("shield-pierce-caster", "shield-pierce-target", 20); err != nil {
		t.Fatalf("apply shield: %v", err)
	}
	if err := r.Stats().Set("shield-pierce-attacker", "shield_pierce", stats.Value{Base: 50, Current: 50}); err != nil {
		t.Fatalf("set shield pierce: %v", err)
	}
	r.Social().SetRelation("shield-pierce-attacker", "shield-pierce-target", social.RelationHostile)

	if err := r.AttackActor("shield-pierce-attacker", "shield-pierce-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if health := targetActor.Health(); health != 40 {
		t.Fatalf("expected shield pierce to bypass 10 damage to health, got %d", health)
	}
	if shield := targetActor.Shield(); shield != 10 {
		t.Fatalf("expected only 10 shield to be consumed, got %d", shield)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"absorbed\":10") || !strings.Contains(payloads, "\"shieldPenetrated\":10") || !strings.Contains(payloads, "\"remainingShield\":10") {
		t.Fatalf("expected shield pierce payload, got %s", payloads)
	}
}

func TestRuntimeBarrierAbsorbsBeforeNormalShield(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("barrier-scene", 10*time.Millisecond)
	zone := world.NewZone("barrier-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("barrier-caster")
	if _, err := r.ConnectPlayer(casterConn, "barrier-caster", "barrier-zone", "barrier-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("barrier-target")
	targetActor, err := r.ConnectPlayer(targetConn, "barrier-target", "barrier-zone", "barrier-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	attackerConn := connection.NewMemory("barrier-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "barrier-attacker", "barrier-zone", "barrier-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}

	targetActor.SetHealth(50)
	if err := r.ApplyShield("barrier-caster", "barrier-target", 10); err != nil {
		t.Fatalf("apply shield: %v", err)
	}
	if err := r.ApplyBarrier("barrier-caster", "barrier-target", 8); err != nil {
		t.Fatalf("apply barrier: %v", err)
	}
	r.Social().SetRelation("barrier-attacker", "barrier-target", social.RelationHostile)

	if err := r.AttackActor("barrier-attacker", "barrier-target", 12); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if health := targetActor.Health(); health != 50 {
		t.Fatalf("expected barrier + shield to keep health 50, got %d", health)
	}
	if barrier := targetActor.Barrier(); barrier != 0 {
		t.Fatalf("expected barrier to be consumed first, got %d", barrier)
	}
	if shield := targetActor.Shield(); shield != 6 {
		t.Fatalf("expected normal shield to remain 6 after barrier absorbs first, got %d", shield)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"barrierAbsorbed\":8") || !strings.Contains(payloads, "\"barrierBroken\":true") || !strings.Contains(payloads, "\"remainingShield\":6") || !strings.Contains(payloads, "\"tags\":[\"barrier_broken\"]") {
		t.Fatalf("expected barrier-first payload, got %s", payloads)
	}
	snapshot := r.BuildCombatStateSnapshot("barrier-target")
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "barrier_broken" {
		t.Fatalf("expected barrier broken to update last combat transition, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, reflect.ValueOf(snapshot.LastTransition), "ReasonType") != "defense_break" {
		t.Fatalf("expected barrier broken reasonType=defense_break, got %+v", snapshot.LastTransition)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"barrier_broken\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"defense_break\"") {
		t.Fatalf("expected barrier broken combat observation payload, got %s", payloads)
	}
}

func TestRuntimeShieldPierceStillLeavesBarrierToAbsorbNonPiercedDamage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("barrier-pierce-scene", 10*time.Millisecond)
	zone := world.NewZone("barrier-pierce-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("barrier-pierce-caster")
	if _, err := r.ConnectPlayer(casterConn, "barrier-pierce-caster", "barrier-pierce-zone", "barrier-pierce-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("barrier-pierce-target")
	targetActor, err := r.ConnectPlayer(targetConn, "barrier-pierce-target", "barrier-pierce-zone", "barrier-pierce-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	attackerConn := connection.NewMemory("barrier-pierce-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "barrier-pierce-attacker", "barrier-pierce-zone", "barrier-pierce-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}

	targetActor.SetHealth(50)
	if err := r.ApplyShield("barrier-pierce-caster", "barrier-pierce-target", 20); err != nil {
		t.Fatalf("apply shield: %v", err)
	}
	if err := r.ApplyBarrier("barrier-pierce-caster", "barrier-pierce-target", 8); err != nil {
		t.Fatalf("apply barrier: %v", err)
	}
	if err := r.Stats().Set("barrier-pierce-attacker", "shield_pierce", stats.Value{Base: 50, Current: 50}); err != nil {
		t.Fatalf("set shield pierce: %v", err)
	}
	r.Social().SetRelation("barrier-pierce-attacker", "barrier-pierce-target", social.RelationHostile)

	if err := r.AttackActor("barrier-pierce-attacker", "barrier-pierce-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if health := targetActor.Health(); health != 40 {
		t.Fatalf("expected shield pierce to still deal 10 to health, got %d", health)
	}
	if barrier := targetActor.Barrier(); barrier != 0 {
		t.Fatalf("expected barrier to absorb all non-pierced damage first, got %d", barrier)
	}
	if shield := targetActor.Shield(); shield != 18 {
		t.Fatalf("expected normal shield to remain 18 after barrier layer, got %d", shield)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"barrierAbsorbed\":8") || !strings.Contains(payloads, "\"shieldPenetrated\":10") || !strings.Contains(payloads, "\"remainingShield\":18") {
		t.Fatalf("expected barrier + pierce payload, got %s", payloads)
	}
}

func TestRuntimeBroadcastsInstanceBossResultTags(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("boss-tag-lobby", 10*time.Millisecond)
	template := world.NewScene("boss-tag-template", 10*time.Millisecond)
	zone := world.NewZone("boss-tag-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("boss-tag-a")
	connB := connection.NewMemory("boss-tag-b")
	if _, err := r.ConnectPlayer(connA, "boss-tag-a", "boss-tag-zone", "boss-tag-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "boss-tag-b", "boss-tag-zone", "boss-tag-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("boss-tag-zone", "boss-tag-template", []string{"boss-tag-a", "boss-tag-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 1,
		BossID:     "boss-tag-1",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := r.CompleteInstanceBossWithCombatTags(instance.ID, "boss-tag-1", economy.Reward{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 20}},
	}, []world.CombatTag{world.CombatTagExecuted, world.CombatTagCritical})
	if err != nil {
		t.Fatalf("complete boss with combat tags: %v", err)
	}
	if len(progress.BossResultTags) != 2 || progress.BossResultTags[0] != "executed" || progress.BossResultTags[1] != "critical" {
		t.Fatalf("expected boss result tags on progress, got %+v", progress.BossResultTags)
	}

	delivered, err := r.BroadcastInstanceResult(instance.ID)
	if err != nil {
		t.Fatalf("broadcast instance result: %v", err)
	}
	if delivered != 2 {
		t.Fatalf("expected result broadcast to 2 players, got %d", delivered)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"bossResultTags\":[\"executed\",\"critical\"]") {
		t.Fatalf("expected boss result tags in payload, got %s", payloadsA)
	}
}

func TestRuntimeBuffPeriodicEffectsTickAndExpire(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("periodic-scene", 10*time.Millisecond)
	zone := world.NewZone("periodic-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	dotConn := connection.NewMemory("dot-target")
	dotActor, err := r.ConnectPlayer(dotConn, "dot-target", "periodic-zone", "periodic-scene")
	if err != nil {
		t.Fatalf("connect dot target: %v", err)
	}
	hotConn := connection.NewMemory("hot-target")
	hotActor, err := r.ConnectPlayer(hotConn, "hot-target", "periodic-zone", "periodic-scene")
	if err != nil {
		t.Fatalf("connect hot target: %v", err)
	}

	dotActor.SetHealth(40)
	hotActor.SetHealth(20)
	expiresAt := time.Now().Add(70 * time.Millisecond)
	if err := r.Buffs().Add("dot-target", buffs.Entry{
		BuffID:         "burn",
		SourceID:       "burn-source",
		PeriodicDamage: 5,
		TickInterval:   10 * time.Millisecond,
		ExpiresAt:      expiresAt,
	}); err != nil {
		t.Fatalf("add burn buff: %v", err)
	}
	if err := r.Buffs().Add("hot-target", buffs.Entry{
		BuffID:       "renew",
		SourceID:     "renew-source",
		PeriodicHeal: 4,
		TickInterval: 10 * time.Millisecond,
		ExpiresAt:    expiresAt,
	}); err != nil {
		t.Fatalf("add renew buff: %v", err)
	}

	time.Sleep(90 * time.Millisecond)

	if health := dotActor.Health(); health > 25 {
		t.Fatalf("expected periodic damage to tick multiple times, got health %d", health)
	}
	if health := hotActor.Health(); health < 32 {
		t.Fatalf("expected periodic heal to tick multiple times, got health %d", health)
	}

	dotHealthAfterExpire := dotActor.Health()
	hotHealthAfterExpire := hotActor.Health()
	time.Sleep(40 * time.Millisecond)

	if dotActor.Health() != dotHealthAfterExpire {
		t.Fatalf("expected periodic damage to stop after expire, got %d then %d", dotHealthAfterExpire, dotActor.Health())
	}
	if hotActor.Health() != hotHealthAfterExpire {
		t.Fatalf("expected periodic heal to stop after expire, got %d then %d", hotHealthAfterExpire, hotActor.Health())
	}
}

func TestRuntimeControlEffectsBlockActionsAndCanBeDispelled(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("control-scene", 10*time.Millisecond)
	zone := world.NewZone("control-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("control-player")
	if _, err := r.ConnectPlayer(conn, "control-player", "control-zone", "control-scene"); err != nil {
		t.Fatalf("connect control player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("control-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("control-player", "fireball", 1); err != nil {
		t.Fatalf("learn fireball: %v", err)
	}
	r.Skills().SetDefinition("fireball", skills.Definition{
		SkillID: "fireball",
	})

	if err := r.Buffs().Add("control-player", buffs.Entry{
		BuffID:      "silence-a",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlSilence,
		Dispellable: true,
	}); err != nil {
		t.Fatalf("add silence: %v", err)
	}
	if err := r.CastSkill("control-player", "control-slime", "fireball", 12); !errors.Is(err, rt.ErrActionBlockedByControl) {
		t.Fatalf("expected silence to block skill cast, got %v", err)
	}

	removed, err := r.DispelBuffs("control-player", buffs.DispelFilter{
		Category:        buffs.CategoryControl,
		OnlyDispellable: true,
	})
	if err != nil {
		t.Fatalf("dispel silence: %v", err)
	}
	if len(removed) != 1 || removed[0].BuffID != "silence-a" {
		t.Fatalf("expected silence-a to be removed, got %+v", removed)
	}
	if err := r.CastSkill("control-player", "control-slime", "fireball", 12); err != nil {
		t.Fatalf("expected cast after dispel to succeed, got %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.Buffs().Add("control-player", buffs.Entry{
		BuffID:      "stun-a",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlStun,
		Dispellable: true,
	}); err != nil {
		t.Fatalf("add stun: %v", err)
	}
	if err := r.AttackActor("control-player", "control-slime", 8); !errors.Is(err, rt.ErrActionBlockedByControl) {
		t.Fatalf("expected stun to block attack, got %v", err)
	}

	if health := monster.Health(); health != 48 {
		t.Fatalf("expected only the post-dispel skill cast to land, got health %d", health)
	}
}

func TestRuntimeApplyPlayerMutationWritesAcrossServices(t *testing.T) {
	r := rt.New()

	if err := r.Quests().Accept("mut-player", "main-001", 3); err != nil {
		t.Fatalf("accept quest: %v", err)
	}
	if err := r.Stats().Set("mut-player", "mana", stats.Value{Base: 20, Current: 20}); err != nil {
		t.Fatalf("set mana: %v", err)
	}

	err := r.ApplyPlayerMutation("mut-player", rt.PlayerMutation{
		Reward: economy.Reward{
			Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 50}},
			Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		},
		StatDeltas: map[string]int{
			"mana": -5,
		},
		QuestProgress: map[string]int{
			"main-001": 3,
		},
		AchievementProgress: []rt.AchievementProgress{
			{AchievementID: "kill-10", Delta: 10, Target: 10},
		},
	})
	if err != nil {
		t.Fatalf("apply player mutation: %v", err)
	}

	if balance := r.Economy().Balance("mut-player", "gold"); balance != 50 {
		t.Fatalf("expected gold 50, got %d", balance)
	}
	if count := r.Inventory().Count("mut-player", "potion"); count != 2 {
		t.Fatalf("expected potion count 2, got %d", count)
	}
	if mana := r.Stats().Current("mut-player", "mana"); mana != 15 {
		t.Fatalf("expected mana 15, got %d", mana)
	}
	if snapshot := r.Quests().Snapshot("mut-player"); snapshot["main-001"].Status != quests.StatusCompleted {
		t.Fatalf("expected quest completed, got %+v", snapshot["main-001"])
	}
	if snapshot := r.Achievements().Snapshot("mut-player"); snapshot["kill-10"].CompletedAt.IsZero() {
		t.Fatalf("expected achievement completed, got %+v", snapshot["kill-10"])
	}
}

func TestRuntimeTradeServiceUsesInventoryAndEconomyAssets(t *testing.T) {
	r := rt.New()

	if err := r.Inventory().Grant("trade-a", "potion", 2); err != nil {
		t.Fatalf("grant trade-a potion: %v", err)
	}
	if err := r.Economy().GrantCurrency("trade-a", "gold", 10); err != nil {
		t.Fatalf("grant trade-a gold: %v", err)
	}
	if err := r.Inventory().Grant("trade-b", "elixir", 1); err != nil {
		t.Fatalf("grant trade-b elixir: %v", err)
	}

	session, err := r.Trade().Open("trade-a", "trade-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := r.Trade().Offer(session.ID, "trade-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	}); err != nil {
		t.Fatalf("offer trade-a: %v", err)
	}
	if _, err := r.Trade().Offer(session.ID, "trade-b", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer trade-b: %v", err)
	}
	if _, err := r.Trade().Confirm(session.ID, "trade-a"); err != nil {
		t.Fatalf("confirm trade-a: %v", err)
	}
	if _, err := r.Trade().Confirm(session.ID, "trade-b"); err != nil {
		t.Fatalf("confirm trade-b: %v", err)
	}

	if r.Inventory().Count("trade-b", "potion") != 2 {
		t.Fatalf("expected trade-b to receive potions, got %d", r.Inventory().Count("trade-b", "potion"))
	}
	if r.Inventory().Count("trade-a", "elixir") != 1 {
		t.Fatalf("expected trade-a to receive elixir, got %d", r.Inventory().Count("trade-a", "elixir"))
	}
	if r.Economy().Balance("trade-b", "gold") != 10 {
		t.Fatalf("expected trade-b gold 10 after settlement, got %d", r.Economy().Balance("trade-b", "gold"))
	}
}

func TestRuntimeAuctionServiceUsesInventoryAndEconomyAssets(t *testing.T) {
	r := rt.New()

	if err := r.Inventory().Grant("auction-seller", "ruby", 2); err != nil {
		t.Fatalf("grant seller ruby: %v", err)
	}
	if err := r.Economy().GrantCurrency("auction-buyer", "gold", 120); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	r.Auction().SetFeeRate(1000)
	listing, err := r.Auction().List(auction.Listing{
		SellerID:   "auction-seller",
		ItemID:     "ruby",
		Quantity:   2,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	if r.Inventory().Count("auction-seller", "ruby") != 0 {
		t.Fatalf("expected seller ruby to be frozen, got %d", r.Inventory().Count("auction-seller", "ruby"))
	}

	listing, err = r.Auction().Buy(listing.ID, "auction-buyer")
	if err != nil {
		t.Fatalf("buy auction: %v", err)
	}
	if listing.Status != auction.StatusSold {
		t.Fatalf("expected sold listing, got %+v", listing)
	}
	if r.Inventory().Count("auction-buyer", "ruby") != 2 {
		t.Fatalf("expected buyer to receive ruby, got %d", r.Inventory().Count("auction-buyer", "ruby"))
	}
	if r.Economy().Balance("auction-buyer", "gold") != 20 {
		t.Fatalf("expected buyer gold 20 after purchase, got %d", r.Economy().Balance("auction-buyer", "gold"))
	}
	if r.Economy().Balance("auction-seller", "gold") != 90 {
		t.Fatalf("expected seller proceeds 90, got %d", r.Economy().Balance("auction-seller", "gold"))
	}
}

func TestRuntimeCanSaveAndRestorePlayerSnapshot(t *testing.T) {
	r1 := rt.New()
	scene1 := world.NewScene("restore-scene", 10*time.Millisecond)
	zone1 := world.NewZone("restore-zone")
	zone1.AddScene(scene1)
	r1.World().AddZone(zone1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene1.Start(ctx); err != nil {
		t.Fatalf("start scene1: %v", err)
	}

	conn := connection.NewMemory("restore-player")
	actor, err := r1.ConnectPlayer(conn, "restore-player", "restore-zone", "restore-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(7, 9)
	actor.SetHealth(33)
	if err := r1.Inventory().Grant("restore-player", "potion", 2); err != nil {
		t.Fatalf("grant inventory: %v", err)
	}
	if err := r1.Stats().Set("restore-player", "mana", stats.Value{Base: 20, Current: 14}); err != nil {
		t.Fatalf("set stats: %v", err)
	}
	if err := r1.Economy().GrantCurrency("restore-player", "gold", 90); err != nil {
		t.Fatalf("grant currency: %v", err)
	}

	snapshot, err := r1.BuildPlayerSnapshot("restore-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}

	repo := jsonrepo.NewPlayerSnapshotRepository(filepath.Join(t.TempDir(), "snapshots"))
	if err := repo.Save("restore-player", snapshot); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	loaded, err := repo.Load("restore-player")
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}

	r2 := rt.New()
	scene2 := world.NewScene("restore-scene", 10*time.Millisecond)
	zone2 := world.NewZone("restore-zone")
	zone2.AddScene(scene2)
	r2.World().AddZone(zone2)
	if err := scene2.Start(ctx); err != nil {
		t.Fatalf("start scene2: %v", err)
	}

	if err := r2.RestorePlayerSnapshot(loaded); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}

	playerCtx := r2.Player("restore-player")
	if playerCtx == nil {
		t.Fatalf("expected restored player context")
	}
	if zoneID, sceneID := playerCtx.Location(); zoneID != "restore-zone" || sceneID != "restore-scene" {
		t.Fatalf("expected restored location restore-zone/restore-scene, got %s/%s", zoneID, sceneID)
	}
	restoredActor := scene2.Actor("restore-player")
	if restoredActor == nil {
		t.Fatalf("expected restored scene actor")
	}
	if x, y := restoredActor.Position(); x != 7 || y != 9 {
		t.Fatalf("expected restored position (7,9), got (%d,%d)", x, y)
	}
	if restoredActor.Health() != 33 {
		t.Fatalf("expected restored health 33, got %d", restoredActor.Health())
	}
	if r2.Inventory().Count("restore-player", "potion") != 2 {
		t.Fatalf("expected restored potion count 2")
	}
	if r2.Stats().Current("restore-player", "mana") != 14 {
		t.Fatalf("expected restored mana 14, got %d", r2.Stats().Current("restore-player", "mana"))
	}
	if r2.Economy().Balance("restore-player", "gold") != 90 {
		t.Fatalf("expected restored gold 90, got %d", r2.Economy().Balance("restore-player", "gold"))
	}
}

func TestRuntimeCanSaveAndRestorePlayerSnapshotWithBoundInventory(t *testing.T) {
	r1 := rt.New()
	scene1 := world.NewScene("restore-bound-scene", 10*time.Millisecond)
	zone1 := world.NewZone("restore-bound-zone")
	zone1.AddScene(scene1)
	r1.World().AddZone(zone1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene1.Start(ctx); err != nil {
		t.Fatalf("start scene1: %v", err)
	}

	if _, err := r1.ConnectPlayer(connection.NewMemory("restore-bound-player"), "restore-bound-player", "restore-bound-zone", "restore-bound-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r1.Inventory().ApplyStacks("restore-bound-player", []inventory.ItemStack{
		{ItemID: "soul-stone", Quantity: 1},
		{ItemID: "soul-stone", Quantity: 2, Bound: true},
	}); err != nil {
		t.Fatalf("apply mixed inventory stacks: %v", err)
	}

	snapshot, err := r1.BuildPlayerSnapshot("restore-bound-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}

	r2 := rt.New()
	scene2 := world.NewScene("restore-bound-scene", 10*time.Millisecond)
	zone2 := world.NewZone("restore-bound-zone")
	zone2.AddScene(scene2)
	r2.World().AddZone(zone2)
	if err := scene2.Start(ctx); err != nil {
		t.Fatalf("start scene2: %v", err)
	}

	if err := r2.RestorePlayerSnapshot(snapshot); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if got := r2.Inventory().Count("restore-bound-player", "soul-stone"); got != 3 {
		t.Fatalf("expected restored soul-stone total 3, got %d", got)
	}
	if got := r2.Inventory().BoundCount("restore-bound-player", "soul-stone"); got != 2 {
		t.Fatalf("expected restored bound soul-stone count 2, got %d", got)
	}
}

func TestRuntimeRestorePlayerSnapshotOverwritesBarrierAndShieldState(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("restore-barrier-shield-scene", 10*time.Millisecond)
	zone := world.NewZone("restore-barrier-shield-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	first := rt.PlayerSnapshot{
		PlayerID: "restore-barrier-shield-player",
		ZoneID:   "restore-barrier-shield-zone",
		SceneID:  "restore-barrier-shield-scene",
		X:        3,
		Y:        4,
		Health:   46,
		Barrier:  11,
		Shield:   7,
	}
	if err := r.RestorePlayerSnapshot(first); err != nil {
		t.Fatalf("restore first snapshot: %v", err)
	}

	restoredActor := scene.Actor("restore-barrier-shield-player")
	if restoredActor == nil {
		t.Fatalf("expected restored actor after first snapshot")
	}
	if restoredActor.Barrier() != 11 || restoredActor.Shield() != 7 {
		t.Fatalf("expected first snapshot barrier=11 shield=7, got barrier=%d shield=%d", restoredActor.Barrier(), restoredActor.Shield())
	}

	second := rt.PlayerSnapshot{
		PlayerID: "restore-barrier-shield-player",
		ZoneID:   "restore-barrier-shield-zone",
		SceneID:  "restore-barrier-shield-scene",
		X:        8,
		Y:        9,
		Health:   52,
		Barrier:  0,
		Shield:   0,
	}
	if err := r.RestorePlayerSnapshot(second); err != nil {
		t.Fatalf("restore second snapshot: %v", err)
	}

	if x, y := restoredActor.Position(); x != 8 || y != 9 {
		t.Fatalf("expected second snapshot position (8,9), got (%d,%d)", x, y)
	}
	if restoredActor.Health() != 52 {
		t.Fatalf("expected second snapshot health 52, got %d", restoredActor.Health())
	}
	if restoredActor.Barrier() != 0 || restoredActor.Shield() != 0 {
		t.Fatalf("expected second snapshot to clear barrier/shield, got barrier=%d shield=%d", restoredActor.Barrier(), restoredActor.Shield())
	}
}

// TestRuntimeRestorePlayerSnapshotCurrenciesAreIdempotent 验证货币恢复是覆盖式写入而不是发放。
// 同一份快照连续恢复两次，余额必须保持不变；快照里没有的币种必须被清零。
// 否则登录重试或断线重连会把余额累加成两倍，且上一轮会话的余额会残留。
func TestRuntimeRestorePlayerSnapshotCurrenciesAreIdempotent(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("restore-currency-scene", 10*time.Millisecond)
	zone := world.NewZone("restore-currency-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	const playerID = "restore-currency-player"
	snapshot := rt.PlayerSnapshot{
		PlayerID:   playerID,
		ZoneID:     "restore-currency-zone",
		SceneID:    "restore-currency-scene",
		Health:     100,
		Currencies: map[string]int{"gold": 90, "gem": 5},
	}
	for round := 0; round < 2; round++ {
		if err := r.RestorePlayerSnapshot(snapshot); err != nil {
			t.Fatalf("round %d restore snapshot: %v", round, err)
		}
	}
	if got := r.Economy().Balance(playerID, "gold"); got != 90 {
		t.Fatalf("expected gold to stay 90 after repeated restore, got %d", got)
	}
	if got := r.Economy().Balance(playerID, "gem"); got != 5 {
		t.Fatalf("expected gem to stay 5 after repeated restore, got %d", got)
	}

	// 快照里不再包含 gem 时，恢复必须把它清零，而不是保留上一轮余额。
	narrowed := snapshot
	narrowed.Currencies = map[string]int{"gold": 90}
	if err := r.RestorePlayerSnapshot(narrowed); err != nil {
		t.Fatalf("restore narrowed snapshot: %v", err)
	}
	if got := r.Economy().Balance(playerID, "gem"); got != 0 {
		t.Fatalf("expected gem to be cleared by narrowed snapshot, got %d", got)
	}
	if got := r.Economy().Balance(playerID, "gold"); got != 90 {
		t.Fatalf("expected gold 90 after narrowed snapshot, got %d", got)
	}
}

func TestRuntimeBuildPlayerSnapshotIncludesCombatState(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("combat-snapshot-scene", 10*time.Millisecond)
	zone := world.NewZone("combat-snapshot-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("combat-snapshot-conn")
	if _, err := r.ConnectPlayer(conn, "combat-snapshot-player", "combat-snapshot-zone", "combat-snapshot-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("combat-snapshot-slime", 0, 0, 70))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("combat-snapshot-player", "mana", stats.Value{Base: 30, Current: 30}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("combat-snapshot-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 10,
		CastTime: 150 * time.Millisecond,
	})
	now := time.Now()
	r.Skills().StartCooldown("combat-snapshot-player", "blink", now, 2*time.Second)
	if err := r.Buffs().Add("combat-snapshot-player", buffs.Entry{
		BuffID:    "root-snapshot",
		Category:  buffs.CategoryControl,
		Control:   buffs.ControlRoot,
		ExpiresAt: time.Now().Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("add root: %v", err)
	}

	if err := r.CastSkill("combat-snapshot-player", "combat-snapshot-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	r.Skills().StartSharedCooldown("combat-snapshot-player", time.Now(), 800*time.Millisecond)
	time.Sleep(20 * time.Millisecond)

	snapshot, err := r.BuildPlayerSnapshot("combat-snapshot-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.Combat.Casting == nil {
		t.Fatalf("expected active casting state in snapshot")
	}
	if snapshot.Combat.Casting.SkillID != "meteor" || snapshot.Combat.Casting.TargetID != "combat-snapshot-slime" {
		t.Fatalf("expected meteor cast target snapshot, got %+v", snapshot.Combat.Casting)
	}
	if len(snapshot.Combat.Controls) != 1 || snapshot.Combat.Controls[0].Control != buffs.ControlRoot {
		t.Fatalf("expected root control snapshot, got %+v", snapshot.Combat.Controls)
	}
	if snapshot.Combat.SharedCooldownReadyAt.IsZero() {
		t.Fatalf("expected shared cooldown snapshot")
	}
	if !snapshot.Combat.SkillCooldownReadyAt["blink"].After(time.Now()) {
		t.Fatalf("expected blink cooldown readyAt in future, got %+v", snapshot.Combat.SkillCooldownReadyAt)
	}
	if snapshot.Combat.Stage != rt.CombatStageCasting {
		t.Fatalf("expected combat snapshot stage casting, got %+v", snapshot.Combat)
	}
}

func TestRuntimeDisconnectSnapshotRestoresRecoverableCombatState(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r1 := rt.New()
	r1.SetPlayerSnapshotRepository(repo)
	scene1 := world.NewScene("combat-restore-scene", 10*time.Millisecond)
	zone1 := world.NewZone("combat-restore-zone")
	zone1.AddScene(scene1)
	r1.World().AddZone(zone1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene1.Start(ctx); err != nil {
		t.Fatalf("start scene1: %v", err)
	}

	conn := connection.NewMemory("combat-restore-conn")
	if _, err := r1.ConnectPlayer(conn, "combat-restore-player", "combat-restore-zone", "combat-restore-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene1.Enter(world.NewMonster("combat-restore-slime", 0, 0, 65))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r1.Stats().Set("combat-restore-player", "mana", stats.Value{Base: 24, Current: 24}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r1.Skills().Learn("combat-restore-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r1.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 8,
		CastTime: 200 * time.Millisecond,
	})
	now := time.Now()
	r1.Skills().StartCooldown("combat-restore-player", "blink", now, 2*time.Second)
	if err := r1.Buffs().Add("combat-restore-player", buffs.Entry{
		BuffID:    "root-restore",
		Category:  buffs.CategoryControl,
		Control:   buffs.ControlRoot,
		ExpiresAt: time.Now().Add(3 * time.Second),
	}); err != nil {
		t.Fatalf("add root: %v", err)
	}
	if err := r1.CastSkill("combat-restore-player", "combat-restore-slime", "meteor", 16); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	r1.Skills().StartSharedCooldown("combat-restore-player", time.Now(), time.Second)
	time.Sleep(20 * time.Millisecond)

	if err := r1.DisconnectPlayer("combat-restore-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	saved := repo.snapshots["combat-restore-player"]
	if saved.Combat.Casting != nil {
		t.Fatalf("expected disconnect snapshot to clear active cast, got %+v", saved.Combat.Casting)
	}
	if len(saved.Combat.Controls) != 1 || saved.Combat.Controls[0].Control != buffs.ControlRoot {
		t.Fatalf("expected saved root control snapshot, got %+v", saved.Combat.Controls)
	}
	if saved.Combat.SharedCooldownReadyAt.IsZero() {
		t.Fatalf("expected saved shared cooldown snapshot")
	}
	if !saved.Combat.SkillCooldownReadyAt["blink"].After(time.Now()) {
		t.Fatalf("expected saved blink cooldown in future, got %+v", saved.Combat.SkillCooldownReadyAt)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	scene2 := world.NewScene("combat-restore-scene", 10*time.Millisecond)
	zone2 := world.NewZone("combat-restore-zone")
	zone2.AddScene(scene2)
	r2.World().AddZone(zone2)
	if err := scene2.Start(ctx); err != nil {
		t.Fatalf("start scene2: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("combat-restore-new"), "combat-restore-player", "combat-restore-zone", "combat-restore-scene"); err != nil {
		t.Fatalf("reload player from snapshot: %v", err)
	}

	if !r2.Buffs().HasControl("combat-restore-player", buffs.ControlRoot) {
		t.Fatalf("expected restored player to keep root control state")
	}
	if remaining := r2.Skills().CooldownRemaining("combat-restore-player", "blink", time.Now()); remaining <= 0 {
		t.Fatalf("expected restored blink cooldown remaining, got %s", remaining)
	}
	if remaining := r2.Skills().SharedCooldownRemaining("combat-restore-player", time.Now()); remaining <= 0 {
		t.Fatalf("expected restored shared cooldown remaining, got %s", remaining)
	}
	if snapshot := r2.BuildCombatStateSnapshot("combat-restore-player"); snapshot.Casting != nil {
		t.Fatalf("expected restored runtime not to resume interrupted cast, got %+v", snapshot.Casting)
	}
}

func TestRuntimeCombatStateRecoveryPolicyMatchesDisconnectRestoreBoundary(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r1 := rt.New()
	r1.SetPlayerSnapshotRepository(repo)
	scene1 := world.NewScene("combat-policy-restore-scene", 10*time.Millisecond)
	zone1 := world.NewZone("combat-policy-restore-zone")
	zone1.AddScene(scene1)
	r1.World().AddZone(zone1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene1.Start(ctx); err != nil {
		t.Fatalf("start scene1: %v", err)
	}

	conn := connection.NewMemory("combat-policy-restore-conn")
	if _, err := r1.ConnectPlayer(conn, "combat-policy-restore-player", "combat-policy-restore-zone", "combat-policy-restore-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene1.Enter(world.NewMonster("combat-policy-restore-slime", 0, 0, 65))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r1.Stats().Set("combat-policy-restore-player", "mana", stats.Value{Base: 24, Current: 24}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r1.Skills().Learn("combat-policy-restore-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r1.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 8,
		CastTime: 200 * time.Millisecond,
	})
	now := time.Now()
	r1.Skills().StartCooldown("combat-policy-restore-player", "blink", now, 2*time.Second)
	if err := r1.Buffs().Add("combat-policy-restore-player", buffs.Entry{
		BuffID:    "root-policy-restore",
		Category:  buffs.CategoryControl,
		Control:   buffs.ControlRoot,
		ExpiresAt: time.Now().Add(3 * time.Second),
	}); err != nil {
		t.Fatalf("add root: %v", err)
	}
	if err := r1.CastSkill("combat-policy-restore-player", "combat-policy-restore-slime", "meteor", 16); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	r1.Skills().StartSharedCooldown("combat-policy-restore-player", time.Now(), time.Second)
	time.Sleep(20 * time.Millisecond)

	if err := r1.DisconnectPlayer("combat-policy-restore-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	policy := r1.CombatStateRecoveryPolicy()
	if !policy.RestoreControls ||
		!policy.RestoreSkillCooldowns ||
		!policy.RestoreSharedCooldown ||
		!policy.RestoreLastTransition ||
		!policy.ClearActiveSkillCastOnRecover {
		t.Fatalf("expected explicit recovery policy to keep recoverable state and clear active cast, got %+v", policy)
	}

	saved := repo.snapshots["combat-policy-restore-player"]
	if saved.Combat.Casting != nil {
		t.Fatalf("expected saved combat snapshot to clear active cast before recover, got %+v", saved.Combat.Casting)
	}
	if saved.Combat.LastTransition == nil || saved.Combat.LastTransition.Reason != "disconnect" {
		t.Fatalf("expected saved combat snapshot to keep disconnect transition, got %+v", saved.Combat.LastTransition)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	scene2 := world.NewScene("combat-policy-restore-scene", 10*time.Millisecond)
	zone2 := world.NewZone("combat-policy-restore-zone")
	zone2.AddScene(scene2)
	r2.World().AddZone(zone2)
	if err := scene2.Start(ctx); err != nil {
		t.Fatalf("start scene2: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("combat-policy-restore-new"), "combat-policy-restore-player", "combat-policy-restore-zone", "combat-policy-restore-scene"); err != nil {
		t.Fatalf("reload player from snapshot: %v", err)
	}

	restored := r2.BuildCombatStateSnapshot("combat-policy-restore-player")
	if restored.Casting != nil {
		t.Fatalf("expected restored runtime not to resume disconnected cast, got %+v", restored.Casting)
	}
	if restored.Stage != rt.CombatStageControlled {
		t.Fatalf("expected restored stage to remain controlled because root is recoverable, got %+v", restored)
	}
	if len(restored.Controls) != 1 || restored.Controls[0].Control != buffs.ControlRoot {
		t.Fatalf("expected restored root control snapshot, got %+v", restored.Controls)
	}
	if restored.LastTransition == nil || restored.LastTransition.Reason != "disconnect" || restored.LastTransition.ReasonType != rt.CombatTransitionReasonTypeCast {
		t.Fatalf("expected restored last transition to keep disconnect cast interruption, got %+v", restored.LastTransition)
	}
	if remaining := r2.Skills().CooldownRemaining("combat-policy-restore-player", "blink", time.Now()); remaining <= 0 {
		t.Fatalf("expected restored blink cooldown remaining, got %s", remaining)
	}
	if remaining := r2.Skills().SharedCooldownRemaining("combat-policy-restore-player", time.Now()); remaining <= 0 {
		t.Fatalf("expected restored shared cooldown remaining, got %s", remaining)
	}
}

func TestRuntimeDisconnectSnapshotRestoresReviveProtection(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r1 := rt.New()
	r1.SetReviveProtectionDuration(300 * time.Millisecond)
	r1.SetPlayerSnapshotRepository(repo)
	scene1 := world.NewScene("revive-protect-restore-scene", 10*time.Millisecond)
	zone1 := world.NewZone("revive-protect-restore-zone")
	zone1.AddScene(scene1)
	r1.World().AddZone(zone1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene1.Start(ctx); err != nil {
		t.Fatalf("start scene1: %v", err)
	}

	if _, err := r1.ConnectPlayer(connection.NewMemory("revive-protect-restore-a"), "revive-protect-restore-a", "revive-protect-restore-zone", "revive-protect-restore-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("revive-protect-restore-target")
	targetActor, err := r1.ConnectPlayer(targetConn, "revive-protect-restore-target", "revive-protect-restore-zone", "revive-protect-restore-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r1.Social().SetRelation("revive-protect-restore-a", "revive-protect-restore-target", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r1.RevivePlayer("revive-protect-restore-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r1.DisconnectPlayer("revive-protect-restore-target"); err != nil {
		t.Fatalf("disconnect target: %v", err)
	}

	saved := repo.snapshots["revive-protect-restore-target"]
	if saved.Combat.ReviveProtectedUntil.IsZero() || !saved.Combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected saved snapshot to keep revive protection, got %+v", saved.Combat)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	scene2 := world.NewScene("revive-protect-restore-scene", 10*time.Millisecond)
	zone2 := world.NewZone("revive-protect-restore-zone")
	zone2.AddScene(scene2)
	r2.World().AddZone(zone2)
	if err := scene2.Start(ctx); err != nil {
		t.Fatalf("start scene2: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("revive-protect-restore-target-new"), "revive-protect-restore-target", "revive-protect-restore-zone", "revive-protect-restore-scene"); err != nil {
		t.Fatalf("reload target from snapshot: %v", err)
	}
	if _, err := r2.ConnectPlayer(connection.NewMemory("revive-protect-restore-a-new"), "revive-protect-restore-a", "revive-protect-restore-zone", "revive-protect-restore-scene"); err != nil {
		t.Fatalf("reload attacker: %v", err)
	}
	r2.Social().SetRelation("revive-protect-restore-a", "revive-protect-restore-target", social.RelationHostile)

	reloaded := r2.World().Scene("revive-protect-restore-zone", "revive-protect-restore-scene").Actor("revive-protect-restore-target")
	if reloaded == nil {
		t.Fatalf("expected restored target actor")
	}
	if err := r2.AttackPlayer("revive-protect-restore-a", "revive-protect-restore-target", 10); err != nil {
		t.Fatalf("attack restored target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if reloaded.Health() != reloaded.MaxHealth() {
		t.Fatalf("expected restored revive protection to block damage, got %d", reloaded.Health())
	}
	if snapshot := r2.BuildCombatStateSnapshot("revive-protect-restore-target"); snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected restored combat snapshot to keep revive protection, got %+v", snapshot)
	}
}

func TestRuntimeDisconnectSnapshotRestoresReviveCooldown(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r1 := rt.New()
	r1.SetReviveCooldownDuration(220 * time.Millisecond)
	r1.SetPlayerSnapshotRepository(repo)
	scene1 := world.NewScene("revive-cooldown-restore-scene", 10*time.Millisecond)
	zone1 := world.NewZone("revive-cooldown-restore-zone")
	zone1.AddScene(scene1)
	r1.World().AddZone(zone1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene1.Start(ctx); err != nil {
		t.Fatalf("start scene1: %v", err)
	}

	if _, err := r1.ConnectPlayer(connection.NewMemory("revive-cooldown-restore-attacker"), "revive-cooldown-restore-attacker", "revive-cooldown-restore-zone", "revive-cooldown-restore-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("revive-cooldown-restore-target")
	targetActor, err := r1.ConnectPlayer(targetConn, "revive-cooldown-restore-target", "revive-cooldown-restore-zone", "revive-cooldown-restore-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r1.Social().SetRelation("revive-cooldown-restore-attacker", "revive-cooldown-restore-target", social.RelationHostile)

	targetActor.SetHealth(5)
	if err := r1.AttackPlayer("revive-cooldown-restore-attacker", "revive-cooldown-restore-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r1.DisconnectPlayer("revive-cooldown-restore-target"); err != nil {
		t.Fatalf("disconnect target: %v", err)
	}

	saved := repo.snapshots["revive-cooldown-restore-target"]
	if saved.Combat.ReviveCooldownUntil.IsZero() || !saved.Combat.ReviveCooldownUntil.After(time.Now()) {
		t.Fatalf("expected saved snapshot to keep revive cooldown, got %+v", saved.Combat)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	scene2 := world.NewScene("revive-cooldown-restore-scene", 10*time.Millisecond)
	zone2 := world.NewZone("revive-cooldown-restore-zone")
	zone2.AddScene(scene2)
	r2.World().AddZone(zone2)
	if err := scene2.Start(ctx); err != nil {
		t.Fatalf("start scene2: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("revive-cooldown-restore-target-new"), "revive-cooldown-restore-target", "revive-cooldown-restore-zone", "revive-cooldown-restore-scene"); err != nil {
		t.Fatalf("reload target from snapshot: %v", err)
	}

	restoredCombat := r2.BuildCombatStateSnapshot("revive-cooldown-restore-target")
	if restoredCombat.ReviveCooldownUntil.IsZero() || !restoredCombat.ReviveCooldownUntil.After(time.Now()) {
		t.Fatalf("expected restored combat snapshot to keep revive cooldown, got %+v", restoredCombat)
	}
	if err := r2.RevivePlayer("revive-cooldown-restore-target"); !errors.Is(err, rt.ErrReviveNotReady) {
		t.Fatalf("expected restored revive cooldown to block revive, got %v", err)
	}

	time.Sleep(time.Until(saved.Combat.ReviveCooldownUntil) + 40*time.Millisecond)

	if err := r2.RevivePlayer("revive-cooldown-restore-target"); err != nil {
		t.Fatalf("expected revive after restored cooldown expiry to succeed, got %v", err)
	}
}

func TestRuntimeSafeZoneReviveKeepsProtectionAcrossSnapshotRestore(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r1 := rt.New()
	r1.SetReviveCooldownDuration(70 * time.Millisecond)
	r1.SetReviveProtectionDuration(300 * time.Millisecond)
	r1.SetPlayerSnapshotRepository(repo)
	fieldScene := world.NewScene("safe-revive-field-scene", 10*time.Millisecond)
	safeScene := world.NewScene("safe-revive-scene", 10*time.Millisecond)
	zone := world.NewZone("safe-revive-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r1.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	if _, err := r1.ConnectPlayer(connection.NewMemory("safe-revive-attacker"), "safe-revive-attacker", "safe-revive-zone", "safe-revive-field-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetActor, err := r1.ConnectPlayer(connection.NewMemory("safe-revive-target"), "safe-revive-target", "safe-revive-zone", "safe-revive-field-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r1.Social().SetRelation("safe-revive-attacker", "safe-revive-target", social.RelationHostile)
	r1.SetPlayerReviveDestination("safe-revive-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-revive-zone",
		SceneID: "safe-revive-scene",
		X:       3,
		Y:       7,
	})

	targetActor.SetHealth(5)
	if err := r1.AttackPlayer("safe-revive-attacker", "safe-revive-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r1.RevivePlayer("safe-revive-target"); err != nil {
		t.Fatalf("revive into safe zone: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	snapshot, err := r1.BuildPlayerSnapshot("safe-revive-target")
	if err != nil {
		t.Fatalf("build safe revive snapshot: %v", err)
	}
	if snapshot.ZoneID != "safe-revive-zone" || snapshot.SceneID != "safe-revive-scene" {
		t.Fatalf("expected snapshot to follow safe zone revive location, got %+v", snapshot)
	}
	if snapshot.X != 3 || snapshot.Y != 7 {
		t.Fatalf("expected snapshot to capture safe zone revive point, got %+v", snapshot)
	}
	if snapshot.Combat.ReviveProtectedUntil.IsZero() || !snapshot.Combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected safe zone revive snapshot to keep revive protection, got %+v", snapshot.Combat)
	}

	if err := r1.DisconnectPlayer("safe-revive-target"); err != nil {
		t.Fatalf("disconnect safe revive target: %v", err)
	}
	saved := repo.snapshots["safe-revive-target"]
	if saved.ZoneID != "safe-revive-zone" || saved.SceneID != "safe-revive-scene" {
		t.Fatalf("expected saved snapshot to keep safe zone location, got %+v", saved)
	}
	if saved.Combat.ReviveProtectedUntil.IsZero() || !saved.Combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected saved snapshot to keep revive protection after safe zone revive, got %+v", saved.Combat)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	restoredFieldScene := world.NewScene("safe-revive-field-scene", 10*time.Millisecond)
	restoredSafeScene := world.NewScene("safe-revive-scene", 10*time.Millisecond)
	restoredZone := world.NewZone("safe-revive-zone")
	restoredZone.AddScene(restoredFieldScene)
	restoredZone.AddScene(restoredSafeScene)
	r2.World().AddZone(restoredZone)
	if err := restoredFieldScene.Start(ctx); err != nil {
		t.Fatalf("start restored field scene: %v", err)
	}
	if err := restoredSafeScene.Start(ctx); err != nil {
		t.Fatalf("start restored safe scene: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("safe-revive-target-new"), "safe-revive-target", "safe-revive-zone", "safe-revive-field-scene"); err != nil {
		t.Fatalf("reload safe revive target: %v", err)
	}
	restoredActor := restoredSafeScene.Actor("safe-revive-target")
	if restoredActor == nil {
		t.Fatalf("expected restored actor in safe revive scene")
	}
	if x, y := restoredActor.Position(); x != 3 || y != 7 {
		t.Fatalf("expected restored actor to keep safe revive coordinates, got (%d,%d)", x, y)
	}
	restoredCombat := r2.BuildCombatStateSnapshot("safe-revive-target")
	if restoredCombat.ReviveProtectedUntil.IsZero() || !restoredCombat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected restored combat snapshot to keep safe revive protection, got %+v", restoredCombat)
	}
}

func TestRuntimeSafeZoneReviveBlocksMoveAttackAndSkillDuringActionLock(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(70 * time.Millisecond)
	r.SetSafeReviveActionLockDuration(180 * time.Millisecond)
	fieldScene := world.NewScene("safe-lock-field", 10*time.Millisecond)
	safeScene := world.NewScene("safe-lock-safe", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("safe-lock-attacker"), "safe-lock-attacker", "safe-lock-zone", "safe-lock-field"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("safe-lock-observer"), "safe-lock-observer", "safe-lock-zone", "safe-lock-safe"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}
	targetActor, err := r.ConnectPlayer(connection.NewMemory("safe-lock-target"), "safe-lock-target", "safe-lock-zone", "safe-lock-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("safe-lock-attacker", "safe-lock-target", social.RelationHostile)
	r.Social().SetRelation("safe-lock-target", "safe-lock-observer", social.RelationHostile)
	if err := r.Skills().Learn("safe-lock-target", "safe-lock-spark", 1); err != nil {
		t.Fatalf("learn safe-lock skill: %v", err)
	}
	r.Skills().SetDefinition("safe-lock-spark", skills.Definition{SkillID: "safe-lock-spark"})
	r.SetPlayerReviveDestination("safe-lock-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-zone",
		SceneID: "safe-lock-safe",
		X:       6,
		Y:       15,
	})

	targetActor.SetHealth(5)
	if err := r.AttackPlayer("safe-lock-attacker", "safe-lock-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r.RevivePlayer("safe-lock-target"); err != nil {
		t.Fatalf("revive target into safe zone: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	combat := r.BuildCombatStateSnapshot("safe-lock-target")
	if combat.SafeReviveActionLockedUntil.IsZero() || !combat.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected safe revive action lock to enter combat snapshot, got %+v", combat)
	}
	if err := r.MovePlayer("safe-lock-target", 1, 0); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected move to be blocked by safe revive action lock, got %v", err)
	}
	if err := r.AttackPlayer("safe-lock-target", "safe-lock-observer", 6); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected attack to be blocked by safe revive action lock, got %v", err)
	}
	if err := r.CastSkill("safe-lock-target", "safe-lock-observer", "safe-lock-spark", 7); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected skill cast to be blocked by safe revive action lock, got %v", err)
	}

	time.Sleep(200 * time.Millisecond)
	if err := r.MovePlayer("safe-lock-target", 1, 0); err != nil {
		t.Fatalf("expected move to recover after safe revive action lock expires, got %v", err)
	}
}

func TestRuntimeDisconnectSnapshotRestoresSafeReviveActionLock(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}
	r1 := rt.New()
	r1.SetPlayerSnapshotRepository(repo)
	r1.SetReviveCooldownDuration(70 * time.Millisecond)
	r1.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	fieldScene := world.NewScene("safe-lock-restore-field", 10*time.Millisecond)
	safeScene := world.NewScene("safe-lock-restore-safe", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-restore-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r1.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	if _, err := r1.ConnectPlayer(connection.NewMemory("safe-lock-restore-attacker"), "safe-lock-restore-attacker", "safe-lock-restore-zone", "safe-lock-restore-field"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetActor, err := r1.ConnectPlayer(connection.NewMemory("safe-lock-restore-target"), "safe-lock-restore-target", "safe-lock-restore-zone", "safe-lock-restore-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r1.Social().SetRelation("safe-lock-restore-attacker", "safe-lock-restore-target", social.RelationHostile)
	r1.SetPlayerReviveDestination("safe-lock-restore-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-restore-zone",
		SceneID: "safe-lock-restore-safe",
		X:       8,
		Y:       11,
	})

	targetActor.SetHealth(5)
	if err := r1.AttackPlayer("safe-lock-restore-attacker", "safe-lock-restore-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r1.RevivePlayer("safe-lock-restore-target"); err != nil {
		t.Fatalf("revive target into safe zone: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	combatBefore := r1.BuildCombatStateSnapshot("safe-lock-restore-target")
	if combatBefore.SafeReviveActionLockedUntil.IsZero() || !combatBefore.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected pre-disconnect combat snapshot to keep safe revive action lock, got %+v", combatBefore)
	}
	if err := r1.DisconnectPlayer("safe-lock-restore-target"); err != nil {
		t.Fatalf("disconnect target: %v", err)
	}
	saved := repo.snapshots["safe-lock-restore-target"]
	if saved.Combat.SafeReviveActionLockedUntil.IsZero() || !saved.Combat.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected saved snapshot to keep safe revive action lock, got %+v", saved.Combat)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	restoredFieldScene := world.NewScene("safe-lock-restore-field", 10*time.Millisecond)
	restoredSafeScene := world.NewScene("safe-lock-restore-safe", 10*time.Millisecond)
	restoredZone := world.NewZone("safe-lock-restore-zone")
	restoredZone.AddScene(restoredFieldScene)
	restoredZone.AddScene(restoredSafeScene)
	r2.World().AddZone(restoredZone)
	if err := restoredFieldScene.Start(ctx); err != nil {
		t.Fatalf("start restored field scene: %v", err)
	}
	if err := restoredSafeScene.Start(ctx); err != nil {
		t.Fatalf("start restored safe scene: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("safe-lock-restore-target-new"), "safe-lock-restore-target", "safe-lock-restore-zone", "safe-lock-restore-field"); err != nil {
		t.Fatalf("reload target: %v", err)
	}
	restoredCombat := r2.BuildCombatStateSnapshot("safe-lock-restore-target")
	if restoredCombat.SafeReviveActionLockedUntil.IsZero() || !restoredCombat.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected restored combat snapshot to keep safe revive action lock, got %+v", restoredCombat)
	}
	if err := r2.MovePlayer("safe-lock-restore-target", 1, 0); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected restored safe revive action lock to block move, got %v", err)
	}

	time.Sleep(320 * time.Millisecond)
	if err := r2.MovePlayer("safe-lock-restore-target", 1, 0); err != nil {
		t.Fatalf("expected move to recover after restored safe revive action lock expires, got %v", err)
	}
}

func TestRuntimeSafeReviveActionLockExpiryUpdatesCombatStateObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("safe-lock-expire-transition-field", 10*time.Millisecond)
	safeScene := world.NewScene("safe-lock-expire-transition-safe", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-expire-transition-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetConn := connection.NewMemory("safe-lock-expire-transition-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-expire-transition-target", "safe-lock-expire-transition-zone", "safe-lock-expire-transition-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-expire-transition-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-expire-transition-zone",
		SceneID: "safe-lock-expire-transition-safe",
		X:       5,
		Y:       14,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-expire-transition-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("safe-lock-expire-transition-target")
	if snapshot.Stage != rt.CombatStageIdle {
		t.Fatalf("expected safe revive action lock expiry to leave combat stage at idle, got %+v", snapshot)
	}
	if !snapshot.SafeReviveActionLockedUntil.IsZero() {
		t.Fatalf("expected safe revive action lock expiry to clear snapshot field, got %+v", snapshot)
	}
	if snapshot.LastTransition == nil ||
		snapshot.LastTransition.FromStage != rt.CombatStageIdle ||
		snapshot.LastTransition.ToStage != rt.CombatStageIdle ||
		snapshot.LastTransition.Reason != "safe_revive_action_lock_expired" ||
		snapshot.LastTransition.RecoveryReason != rt.CombatRecoveryReasonExpired {
		t.Fatalf("expected safe revive action lock expiry to update last combat observation, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"safe_revive_action_lock_expired\"") ||
		!strings.Contains(payloads, "\"recoveryReason\":\"expired\"") ||
		!strings.Contains(payloads, "\"toStage\":\"idle\"") {
		t.Fatalf("expected target to receive safe revive action lock expiry combat observation, got %s", payloads)
	}
}

func TestRuntimeSafeReviveActionLockExpiryBroadcastMatchesCombatStateObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("safe-lock-expire-consistency-field", 10*time.Millisecond)
	safeScene := world.NewScene("safe-lock-expire-consistency-safe", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-expire-consistency-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetConn := connection.NewMemory("safe-lock-expire-consistency-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-expire-consistency-target", "safe-lock-expire-consistency-zone", "safe-lock-expire-consistency-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	watcherConn := connection.NewMemory("safe-lock-expire-consistency-watcher")
	if _, err := r.ConnectPlayer(watcherConn, "safe-lock-expire-consistency-watcher", "safe-lock-expire-consistency-zone", "safe-lock-expire-consistency-safe"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-expire-consistency-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-expire-consistency-zone",
		SceneID: "safe-lock-expire-consistency-safe",
		X:       7,
		Y:       9,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-expire-consistency-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	targetPayloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(targetPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") ||
		!strings.Contains(targetPayloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(targetPayloads, "\"reason\":\"safe_revive_action_lock_expired\"") {
		t.Fatalf("expected target to receive both safe revive action lock expiry broadcast and combat observation, got %s", targetPayloads)
	}

	watcherPayloads := joinPayloads(watcherConn.Outbox())
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") ||
		!strings.Contains(watcherPayloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(watcherPayloads, "\"reason\":\"safe_revive_action_lock_expired\"") {
		t.Fatalf("expected watcher to receive both safe revive action lock expiry broadcast and combat observation, got %s", watcherPayloads)
	}
}

func TestRuntimeForceStateSyncCorrectionAfterSafeReviveActionLockExpiryClearsPlayerStateField(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("sync-force-safe-lock-expire-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-force-safe-lock-expire-safe", 10*time.Millisecond)
	zone := world.NewZone("sync-force-safe-lock-expire-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	conn := connection.NewMemory("sync-force-safe-lock-expire-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-force-safe-lock-expire-player", "sync-force-safe-lock-expire-zone", "sync-force-safe-lock-expire-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-force-safe-lock-expire-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-force-safe-lock-expire-zone",
		SceneID: "sync-force-safe-lock-expire-safe",
		X:       3,
		Y:       6,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-force-safe-lock-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	beforeOutbox := len(conn.Outbox())
	correction, err := r.ForceStateSyncCorrection("sync-force-safe-lock-expire-player")
	if err != nil {
		t.Fatalf("force correction after expiry: %v", err)
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected correction to carry combat playerState after expiry, got %#v", correction.PlayerState)
	}
	if !combat.SafeReviveActionLockedUntil.IsZero() {
		t.Fatalf("expected correction playerState to clear safe revive action lock after expiry, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected force correction after expiry to push a new payload")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if strings.Contains(payloads, "\"safeReviveActionLockedUntil\"") {
		t.Fatalf("expected correction payload after expiry not to include safe revive action lock, got %s", payloads)
	}
}

func TestRuntimeTransferKeepsSafeReviveActionLockAcrossScenes(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	fieldScene := world.NewScene("safe-lock-transfer-field", 10*time.Millisecond)
	safeScene := world.NewScene("safe-lock-transfer-safe", 10*time.Millisecond)
	sceneB := world.NewScene("safe-lock-transfer-scene-b", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-transfer-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	targetConn := connection.NewMemory("safe-lock-transfer-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-transfer-target", "safe-lock-transfer-zone", "safe-lock-transfer-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-transfer-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-transfer-zone",
		SceneID: "safe-lock-transfer-safe",
		X:       4,
		Y:       8,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-transfer-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.TransferPlayer("safe-lock-transfer-target", "safe-lock-transfer-zone", "safe-lock-transfer-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("safe-lock-transfer-target")
	if snapshot.SafeReviveActionLockedUntil.IsZero() || !snapshot.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected transferred player snapshot to keep safe revive action lock, got %+v", snapshot)
	}
	if err := r.MovePlayer("safe-lock-transfer-target", 1, 0); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected transferred player move to stay blocked by safe revive action lock, got %v", err)
	}

	time.Sleep(320 * time.Millisecond)
	if err := r.MovePlayer("safe-lock-transfer-target", 1, 0); err != nil {
		t.Fatalf("expected transferred player move to recover after safe revive action lock expiry, got %v", err)
	}
}

func TestRuntimeTransferRoutesSafeReviveActionLockExpiryBroadcastToNewScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(80 * time.Millisecond)
	fieldScene := world.NewScene("safe-lock-transfer-expire-field", 10*time.Millisecond)
	safeScene := world.NewScene("safe-lock-transfer-expire-safe", 10*time.Millisecond)
	sceneB := world.NewScene("safe-lock-transfer-expire-scene-b", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-transfer-expire-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldWatcherConn := connection.NewMemory("safe-lock-transfer-expire-old-watcher")
	if _, err := r.ConnectPlayer(oldWatcherConn, "safe-lock-transfer-expire-old-watcher", "safe-lock-transfer-expire-zone", "safe-lock-transfer-expire-safe"); err != nil {
		t.Fatalf("connect old watcher: %v", err)
	}
	newWatcherConn := connection.NewMemory("safe-lock-transfer-expire-new-watcher")
	if _, err := r.ConnectPlayer(newWatcherConn, "safe-lock-transfer-expire-new-watcher", "safe-lock-transfer-expire-zone", "safe-lock-transfer-expire-scene-b"); err != nil {
		t.Fatalf("connect new watcher: %v", err)
	}
	targetConn := connection.NewMemory("safe-lock-transfer-expire-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-transfer-expire-target", "safe-lock-transfer-expire-zone", "safe-lock-transfer-expire-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-transfer-expire-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-transfer-expire-zone",
		SceneID: "safe-lock-transfer-expire-safe",
		X:       6,
		Y:       10,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-transfer-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	oldBefore := len(oldWatcherConn.Outbox())
	newBefore := len(newWatcherConn.Outbox())
	if _, err := r.TransferPlayer("safe-lock-transfer-expire-target", "safe-lock-transfer-expire-zone", "safe-lock-transfer-expire-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	oldPayloads := joinPayloads(oldWatcherConn.Outbox()[oldBefore:])
	if strings.Contains(oldPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") && strings.Contains(oldPayloads, "safe-lock-transfer-expire-target") {
		t.Fatalf("expected old scene not to receive safe revive action lock expiry after transfer, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newWatcherConn.Outbox()[newBefore:])
	if !strings.Contains(newPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") ||
		!strings.Contains(newPayloads, "\"reason\":\"safe_revive_action_lock_expired\"") ||
		!strings.Contains(newPayloads, "safe-lock-transfer-expire-target") {
		t.Fatalf("expected new scene to receive safe revive action lock expiry after transfer, got %s", newPayloads)
	}
}

func TestRuntimeCreateInstanceKeepsSafeReviveActionLockAcrossInstanceEntry(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	lobby := world.NewScene("safe-lock-instance-entry-lobby", 10*time.Millisecond)
	template := world.NewScene("safe-lock-instance-entry-template", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-instance-entry-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	targetConn := connection.NewMemory("safe-lock-instance-entry-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-instance-entry-target", "safe-lock-instance-entry-zone", "safe-lock-instance-entry-lobby")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-instance-entry-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-instance-entry-zone",
		SceneID: "safe-lock-instance-entry-lobby",
		X:       2,
		Y:       5,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-instance-entry-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	instance, err := r.CreateInstance("safe-lock-instance-entry-zone", "safe-lock-instance-entry-template", []string{"safe-lock-instance-entry-target"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	instanceScene := r.World().Scene("safe-lock-instance-entry-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	instanceTarget := instanceScene.Actor("safe-lock-instance-entry-target")
	if instanceTarget == nil {
		t.Fatalf("expected target actor in instance scene")
	}
	snapshot := r.BuildCombatStateSnapshot("safe-lock-instance-entry-target")
	if snapshot.SafeReviveActionLockedUntil.IsZero() || !snapshot.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected instance entry snapshot to keep safe revive action lock, got %+v", snapshot)
	}
	if err := r.MovePlayer("safe-lock-instance-entry-target", 1, 0); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected instance entry to keep safe revive action lock, got %v", err)
	}
}

func TestRuntimeCloseInstanceRoomRoutesSafeReviveActionLockExpiryBroadcastToReturnScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(120 * time.Millisecond)
	lobby := world.NewScene("safe-lock-instance-return-lobby", 10*time.Millisecond)
	template := world.NewScene("safe-lock-instance-return-template", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-instance-return-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	targetConn := connection.NewMemory("safe-lock-instance-return-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-instance-return-target", "safe-lock-instance-return-zone", "safe-lock-instance-return-lobby")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	lobbyWatcherConn := connection.NewMemory("safe-lock-instance-return-watcher")
	if _, err := r.ConnectPlayer(lobbyWatcherConn, "safe-lock-instance-return-watcher", "safe-lock-instance-return-zone", "safe-lock-instance-return-lobby"); err != nil {
		t.Fatalf("connect lobby watcher: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-instance-return-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-instance-return-zone",
		SceneID: "safe-lock-instance-return-lobby",
		X:       1,
		Y:       4,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-instance-return-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	instance, err := r.CreateInstance("safe-lock-instance-return-zone", "safe-lock-instance-return-template", []string{"safe-lock-instance-return-target"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 1,
		BossID:     "boss-safe-lock-instance-return",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBoss(instance.ID, "boss-safe-lock-instance-return", economy.Reward{}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	targetBefore := len(targetConn.Outbox())
	watcherBefore := len(lobbyWatcherConn.Outbox())
	if _, err := r.CloseInstanceRoom(instance.ID, "safe-lock-instance-return-zone", "safe-lock-instance-return-lobby"); err != nil {
		t.Fatalf("close instance room: %v", err)
	}
	time.Sleep(160 * time.Millisecond)

	targetOutbox := targetConn.Outbox()[targetBefore:]
	targetPayloads := joinPayloads(targetOutbox)
	if !strings.Contains(targetPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") || !strings.Contains(targetPayloads, "\"sceneId\":\"safe-lock-instance-return-lobby\"") {
		t.Fatalf("expected target action lock expiry broadcast to route to return lobby, got %s", targetPayloads)
	}
	for _, payload := range targetOutbox {
		line := string(payload)
		if strings.Contains(line, "\"route\":\"combat.safe_revive_action_lock.expired\"") && strings.Contains(line, instance.SceneID) {
			t.Fatalf("expected no action lock expiry broadcast for removed instance scene, got %s", line)
		}
	}

	watcherPayloads := joinPayloads(lobbyWatcherConn.Outbox()[watcherBefore:])
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") || !strings.Contains(watcherPayloads, "safe-lock-instance-return-target") {
		t.Fatalf("expected lobby watcher to receive action lock expiry broadcast after return, got %s", watcherPayloads)
	}
}

func TestRuntimeRevivePlayerFallsBackToSceneDefaultDestination(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("scene-default-revive-field", 10*time.Millisecond)
	graveyardScene := world.NewScene("scene-default-revive-graveyard", 10*time.Millisecond)
	zone := world.NewZone("scene-default-revive-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(graveyardScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := graveyardScene.Start(ctx); err != nil {
		t.Fatalf("start graveyard scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("scene-default-revive-attacker"), "scene-default-revive-attacker", "scene-default-revive-zone", "scene-default-revive-field"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetActor, err := r.ConnectPlayer(connection.NewMemory("scene-default-revive-target"), "scene-default-revive-target", "scene-default-revive-zone", "scene-default-revive-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("scene-default-revive-attacker", "scene-default-revive-target", social.RelationHostile)
	r.SetSceneReviveDestination("scene-default-revive-zone", "scene-default-revive-field", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindGraveyard,
		ZoneID:  "scene-default-revive-zone",
		SceneID: "scene-default-revive-graveyard",
		X:       20,
		Y:       8,
	})

	targetActor.SetHealth(5)
	if err := r.AttackPlayer("scene-default-revive-attacker", "scene-default-revive-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r.RevivePlayer("scene-default-revive-target"); err != nil {
		t.Fatalf("revive using scene default destination: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetCtx := r.Gateway().Player("scene-default-revive-target")
	if targetCtx == nil {
		t.Fatalf("expected target player context")
	}
	if zoneID, sceneID := targetCtx.Location(); zoneID != "scene-default-revive-zone" || sceneID != "scene-default-revive-graveyard" {
		t.Fatalf("expected scene default revive destination to relocate target, got zone=%q scene=%q", zoneID, sceneID)
	}
	graveyardActor := graveyardScene.Actor("scene-default-revive-target")
	if graveyardActor == nil {
		t.Fatalf("expected graveyard actor after scene default revive")
	}
	if x, y := graveyardActor.Position(); x != 20 || y != 8 {
		t.Fatalf("expected scene default revive point (20,8), got (%d,%d)", x, y)
	}
}

func TestRuntimePlayerReviveDestinationOverridesSceneDefault(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("scene-override-revive-field", 10*time.Millisecond)
	graveyardScene := world.NewScene("scene-override-revive-graveyard", 10*time.Millisecond)
	safeScene := world.NewScene("scene-override-revive-safe", 10*time.Millisecond)
	zone := world.NewZone("scene-override-revive-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(graveyardScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := graveyardScene.Start(ctx); err != nil {
		t.Fatalf("start graveyard scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("scene-override-revive-attacker"), "scene-override-revive-attacker", "scene-override-revive-zone", "scene-override-revive-field"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetActor, err := r.ConnectPlayer(connection.NewMemory("scene-override-revive-target"), "scene-override-revive-target", "scene-override-revive-zone", "scene-override-revive-field")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("scene-override-revive-attacker", "scene-override-revive-target", social.RelationHostile)
	r.SetSceneReviveDestination("scene-override-revive-zone", "scene-override-revive-field", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindGraveyard,
		ZoneID:  "scene-override-revive-zone",
		SceneID: "scene-override-revive-graveyard",
		X:       11,
		Y:       4,
	})
	r.SetPlayerReviveDestination("scene-override-revive-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "scene-override-revive-zone",
		SceneID: "scene-override-revive-safe",
		X:       2,
		Y:       16,
	})

	targetActor.SetHealth(5)
	if err := r.AttackPlayer("scene-override-revive-attacker", "scene-override-revive-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r.RevivePlayer("scene-override-revive-target"); err != nil {
		t.Fatalf("revive using player override destination: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetCtx := r.Gateway().Player("scene-override-revive-target")
	if targetCtx == nil {
		t.Fatalf("expected target player context")
	}
	if zoneID, sceneID := targetCtx.Location(); zoneID != "scene-override-revive-zone" || sceneID != "scene-override-revive-safe" {
		t.Fatalf("expected player revive destination to override scene default, got zone=%q scene=%q", zoneID, sceneID)
	}
	if actor := graveyardScene.Actor("scene-override-revive-target"); actor != nil {
		t.Fatalf("expected scene default graveyard not to win over player override, got %+v", actor)
	}
	safeActor := safeScene.Actor("scene-override-revive-target")
	if safeActor == nil {
		t.Fatalf("expected safe scene actor after player override revive")
	}
	if x, y := safeActor.Position(); x != 2 || y != 16 {
		t.Fatalf("expected player revive override point (2,16), got (%d,%d)", x, y)
	}
}

func TestRuntimeInstanceSceneInheritsTemplateReviveDestination(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(70 * time.Millisecond)
	lobbyScene := world.NewScene("instance-revive-lobby", 10*time.Millisecond)
	templateScene := world.NewScene("instance-revive-template", 10*time.Millisecond)
	graveyardScene := world.NewScene("instance-revive-graveyard", 10*time.Millisecond)
	zone := world.NewZone("instance-revive-zone")
	zone.AddScene(lobbyScene)
	zone.AddScene(templateScene)
	zone.AddScene(graveyardScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := lobbyScene.Start(ctx); err != nil {
		t.Fatalf("start lobby scene: %v", err)
	}
	if err := templateScene.Start(ctx); err != nil {
		t.Fatalf("start template scene: %v", err)
	}
	if err := graveyardScene.Start(ctx); err != nil {
		t.Fatalf("start graveyard scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("instance-revive-attacker"), "instance-revive-attacker", "instance-revive-zone", "instance-revive-lobby"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("instance-revive-target"), "instance-revive-target", "instance-revive-zone", "instance-revive-lobby"); err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("instance-revive-attacker", "instance-revive-target", social.RelationHostile)
	r.SetSceneReviveDestination("instance-revive-zone", "instance-revive-template", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindGraveyard,
		ZoneID:  "instance-revive-zone",
		SceneID: "instance-revive-graveyard",
		X:       33,
		Y:       12,
	})

	instance, err := r.CreateInstance("instance-revive-zone", "instance-revive-template", []string{"instance-revive-attacker", "instance-revive-target"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	gotDestination, ok := r.SceneReviveDestination("instance-revive-zone", instance.SceneID)
	if !ok {
		t.Fatalf("expected instance scene to inherit template revive destination")
	}
	if gotDestination.SceneID != "instance-revive-graveyard" || gotDestination.X != 33 || gotDestination.Y != 12 {
		t.Fatalf("expected inherited revive destination to match template, got %+v", gotDestination)
	}

	targetActor := r.World().Scene("instance-revive-zone", instance.SceneID).Actor("instance-revive-target")
	if targetActor == nil {
		t.Fatalf("expected target actor in instance scene")
	}
	targetActor.SetHealth(5)
	if err := r.AttackPlayer("instance-revive-attacker", "instance-revive-target", 10); err != nil {
		t.Fatalf("attack target to death inside instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r.RevivePlayer("instance-revive-target"); err != nil {
		t.Fatalf("revive using inherited instance destination: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetCtx := r.Gateway().Player("instance-revive-target")
	if targetCtx == nil {
		t.Fatalf("expected target player context")
	}
	if zoneID, sceneID := targetCtx.Location(); zoneID != "instance-revive-zone" || sceneID != "instance-revive-graveyard" {
		t.Fatalf("expected inherited revive destination to relocate target, got zone=%q scene=%q", zoneID, sceneID)
	}
	graveyardActor := graveyardScene.Actor("instance-revive-target")
	if graveyardActor == nil {
		t.Fatalf("expected target actor in graveyard after inherited revive")
	}
	if x, y := graveyardActor.Position(); x != 33 || y != 12 {
		t.Fatalf("expected inherited revive point (33,12), got (%d,%d)", x, y)
	}
}

func TestRuntimeInstanceSceneReviveDestinationOverridesInheritedTemplateDestination(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(70 * time.Millisecond)
	lobbyScene := world.NewScene("instance-revive-override-lobby", 10*time.Millisecond)
	templateScene := world.NewScene("instance-revive-override-template", 10*time.Millisecond)
	graveyardScene := world.NewScene("instance-revive-override-graveyard", 10*time.Millisecond)
	safeScene := world.NewScene("instance-revive-override-safe", 10*time.Millisecond)
	zone := world.NewZone("instance-revive-override-zone")
	zone.AddScene(lobbyScene)
	zone.AddScene(templateScene)
	zone.AddScene(graveyardScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := lobbyScene.Start(ctx); err != nil {
		t.Fatalf("start lobby scene: %v", err)
	}
	if err := templateScene.Start(ctx); err != nil {
		t.Fatalf("start template scene: %v", err)
	}
	if err := graveyardScene.Start(ctx); err != nil {
		t.Fatalf("start graveyard scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("instance-revive-override-attacker"), "instance-revive-override-attacker", "instance-revive-override-zone", "instance-revive-override-lobby"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("instance-revive-override-target"), "instance-revive-override-target", "instance-revive-override-zone", "instance-revive-override-lobby"); err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("instance-revive-override-attacker", "instance-revive-override-target", social.RelationHostile)
	r.SetSceneReviveDestination("instance-revive-override-zone", "instance-revive-override-template", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindGraveyard,
		ZoneID:  "instance-revive-override-zone",
		SceneID: "instance-revive-override-graveyard",
		X:       14,
		Y:       6,
	})

	instance, err := r.CreateInstance("instance-revive-override-zone", "instance-revive-override-template", []string{"instance-revive-override-attacker", "instance-revive-override-target"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	r.SetSceneReviveDestination("instance-revive-override-zone", instance.SceneID, rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "instance-revive-override-zone",
		SceneID: "instance-revive-override-safe",
		X:       4,
		Y:       19,
	})

	targetActor := r.World().Scene("instance-revive-override-zone", instance.SceneID).Actor("instance-revive-override-target")
	if targetActor == nil {
		t.Fatalf("expected target actor in instance scene")
	}
	targetActor.SetHealth(5)
	if err := r.AttackPlayer("instance-revive-override-attacker", "instance-revive-override-target", 10); err != nil {
		t.Fatalf("attack target to death inside instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r.RevivePlayer("instance-revive-override-target"); err != nil {
		t.Fatalf("revive using instance override destination: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetCtx := r.Gateway().Player("instance-revive-override-target")
	if targetCtx == nil {
		t.Fatalf("expected target player context")
	}
	if zoneID, sceneID := targetCtx.Location(); zoneID != "instance-revive-override-zone" || sceneID != "instance-revive-override-safe" {
		t.Fatalf("expected instance override destination to win, got zone=%q scene=%q", zoneID, sceneID)
	}
	if actor := graveyardScene.Actor("instance-revive-override-target"); actor != nil {
		t.Fatalf("expected inherited template graveyard not to win after instance override, got %+v", actor)
	}
	safeActor := safeScene.Actor("instance-revive-override-target")
	if safeActor == nil {
		t.Fatalf("expected target actor in safe scene after instance override revive")
	}
	if x, y := safeActor.Position(); x != 4 || y != 19 {
		t.Fatalf("expected instance override revive point (4,19), got (%d,%d)", x, y)
	}
}

func TestRuntimeConnectPlayerLoadsSnapshotFromRepository(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{
		snapshots: map[string]rt.PlayerSnapshot{
			"auto-player": {
				PlayerID: "auto-player",
				ZoneID:   "persist-zone",
				SceneID:  "persist-scene",
				X:        12,
				Y:        5,
				Health:   44,
				Inventory: []inventory.ItemStack{
					{ItemID: "potion", Quantity: 3},
				},
				Stats: map[string]stats.Value{
					"mana": {Base: 18, Current: 11},
				},
				Currencies: map[string]int{
					"gold": 88,
				},
			},
		},
	}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	scene := world.NewScene("persist-scene", 10*time.Millisecond)
	zone := world.NewZone("persist-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("auto-player-conn")
	actor, err := r.ConnectPlayer(conn, "auto-player", "fallback-zone", "fallback-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if actor == nil {
		t.Fatalf("expected restored actor")
	}
	if zoneID, sceneID := r.Player("auto-player").Location(); zoneID != "persist-zone" || sceneID != "persist-scene" {
		t.Fatalf("expected restored location persist-zone/persist-scene, got %s/%s", zoneID, sceneID)
	}
	if x, y := actor.Position(); x != 12 || y != 5 {
		t.Fatalf("expected restored position (12,5), got (%d,%d)", x, y)
	}
	if actor.Health() != 44 {
		t.Fatalf("expected restored health 44, got %d", actor.Health())
	}
	if got := r.Inventory().Count("auto-player", "potion"); got != 3 {
		t.Fatalf("expected restored potions 3, got %d", got)
	}
	if got := r.Stats().Current("auto-player", "mana"); got != 11 {
		t.Fatalf("expected restored mana 11, got %d", got)
	}
	if got := r.Economy().Balance("auto-player", "gold"); got != 88 {
		t.Fatalf("expected restored gold 88, got %d", got)
	}
}

func TestRuntimeDisconnectPlayerPersistsSnapshotToRepository(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	scene := world.NewScene("save-scene", 10*time.Millisecond)
	zone := world.NewZone("save-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("save-conn")
	actor, err := r.ConnectPlayer(conn, "save-player", "save-zone", "save-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(6, 4)
	actor.SetHealth(27)
	if err := r.Inventory().Grant("save-player", "potion", 4); err != nil {
		t.Fatalf("grant inventory: %v", err)
	}
	if err := r.Stats().Set("save-player", "mana", stats.Value{Base: 15, Current: 9}); err != nil {
		t.Fatalf("set stats: %v", err)
	}
	if err := r.Economy().GrantCurrency("save-player", "gold", 120); err != nil {
		t.Fatalf("grant currency: %v", err)
	}

	if err := r.DisconnectPlayer("save-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	snapshot := repo.snapshots["save-player"]
	if snapshot.PlayerID != "save-player" {
		t.Fatalf("expected saved snapshot for save-player, got %+v", snapshot)
	}
	if snapshot.ZoneID != "save-zone" || snapshot.SceneID != "save-scene" {
		t.Fatalf("expected saved location save-zone/save-scene, got %s/%s", snapshot.ZoneID, snapshot.SceneID)
	}
	if snapshot.X != 6 || snapshot.Y != 4 || snapshot.Health != 27 {
		t.Fatalf("expected saved actor state health=27 pos=(6,4), got health=%d pos=(%d,%d)", snapshot.Health, snapshot.X, snapshot.Y)
	}
	if conn.Closed() == false {
		t.Fatalf("expected connection to be closed after disconnect")
	}
}

func TestRuntimeStopPersistsConnectedPlayersToSnapshotRepository(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	scene := world.NewScene("stop-scene", 10*time.Millisecond)
	zone := world.NewZone("stop-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor, err := r.ConnectPlayer(connection.NewMemory("stop-conn"), "stop-player", "stop-zone", "stop-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(3, 8)
	actor.SetHealth(18)

	if err := r.Stop(context.Background()); err != nil {
		t.Fatalf("stop runtime: %v", err)
	}

	snapshot := repo.snapshots["stop-player"]
	if snapshot.PlayerID != "stop-player" {
		t.Fatalf("expected saved snapshot for stop-player, got %+v", snapshot)
	}
	if snapshot.X != 3 || snapshot.Y != 8 || snapshot.Health != 18 {
		t.Fatalf("expected saved actor state health=18 pos=(3,8), got health=%d pos=(%d,%d)", snapshot.Health, snapshot.X, snapshot.Y)
	}
}

func TestRuntimeVersionedSnapshotRepositoryBumpsVersionOnSave(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{
		snapshots: map[string]rt.PlayerSnapshot{
			"versioned-player": {
				PlayerID: "versioned-player",
				ZoneID:   "version-zone",
				SceneID:  "version-scene",
				Health:   31,
				Version:  4,
			},
		},
	}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	scene := world.NewScene("version-scene", 10*time.Millisecond)
	zone := world.NewZone("version-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("version-conn")
	actor, err := r.ConnectPlayer(conn, "versioned-player", "version-zone", "version-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(9, 7)

	if err := r.DisconnectPlayer("versioned-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	snapshot := repo.snapshots["versioned-player"]
	if snapshot.Version != 5 {
		t.Fatalf("expected saved version 5, got %d", snapshot.Version)
	}
	if len(repo.versionedSaveCalls) != 1 || repo.versionedSaveCalls[0] != 4 {
		t.Fatalf("expected versioned save call with expected version 4, got %+v", repo.versionedSaveCalls)
	}
}

func TestRuntimeAsyncSnapshotQueueRetriesAndEventuallySaves(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{
		failSaveTimes: 1,
	}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.EnableAsyncPlayerSnapshotSaves(rt.AsyncSnapshotSaveConfig{
		Workers:      1,
		QueueSize:    8,
		RetryDelay:   10 * time.Millisecond,
		MaxRetry:     2,
		FlushTimeout: 500 * time.Millisecond,
	})

	scene := world.NewScene("async-scene", 10*time.Millisecond)
	zone := world.NewZone("async-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor, err := r.ConnectPlayer(connection.NewMemory("async-conn"), "async-player", "async-zone", "async-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(4, 6)

	if err := r.DisconnectPlayer("async-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}
	if err := r.Stop(context.Background()); err != nil {
		t.Fatalf("stop runtime: %v", err)
	}

	snapshot := repo.snapshots["async-player"]
	if snapshot.PlayerID != "async-player" || snapshot.X != 4 || snapshot.Y != 6 {
		t.Fatalf("expected async snapshot saved after retry, got %+v", snapshot)
	}
	if len(repo.versionedSaveCalls) != 1 || repo.versionedSaveCalls[0] != 0 {
		t.Fatalf("expected one successful versioned save after retry, got %+v", repo.versionedSaveCalls)
	}
}

func TestRuntimeSnapshotSaveCoordinatorRunsPrepareThenCommit(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}
	callLog := []string{}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetPlayerSnapshotSaveCoordinator(rt.NewStagedPlayerSnapshotSaveCoordinator(
		runtimeSnapshotSaveStageStub{name: "inventory", callLog: &callLog},
		runtimeSnapshotSaveStageStub{name: "presence", callLog: &callLog},
	))

	scene := world.NewScene("coordinator-scene", 10*time.Millisecond)
	zone := world.NewZone("coordinator-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor, err := r.ConnectPlayer(connection.NewMemory("coordinator-conn"), "coordinator-player", "coordinator-zone", "coordinator-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(2, 3)

	if err := r.DisconnectPlayer("coordinator-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	expected := []string{
		"prepare:inventory",
		"prepare:presence",
		"commit:inventory",
		"commit:presence",
	}
	if strings.Join(callLog, ",") != strings.Join(expected, ",") {
		t.Fatalf("expected call order %v, got %v", expected, callLog)
	}
	if repo.snapshots["coordinator-player"].Version != 1 {
		t.Fatalf("expected coordinated save to persist version 1, got %+v", repo.snapshots["coordinator-player"])
	}
}

func TestRuntimeSnapshotSaveCoordinatorRollsBackPreparedStagesOnFailure(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}
	callLog := []string{}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetPlayerSnapshotSaveCoordinator(rt.NewStagedPlayerSnapshotSaveCoordinator(
		runtimeSnapshotSaveStageStub{name: "inventory", callLog: &callLog},
		runtimeSnapshotSaveStageStub{name: "mail", callLog: &callLog, failPrepare: true},
	))

	scene := world.NewScene("rollback-scene", 10*time.Millisecond)
	zone := world.NewZone("rollback-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("rollback-conn"), "rollback-player", "rollback-zone", "rollback-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.DisconnectPlayer("rollback-player"); err == nil {
		t.Fatalf("expected coordinated save to fail on prepare")
	}

	expected := []string{
		"prepare:inventory",
		"prepare:mail",
		"rollback:inventory",
	}
	if strings.Join(callLog, ",") != strings.Join(expected, ",") {
		t.Fatalf("expected call order %v, got %v", expected, callLog)
	}
	if _, ok := repo.snapshots["rollback-player"]; ok {
		t.Fatalf("expected repo save to be skipped after prepare failure")
	}
}

func TestRuntimeSnapshotSaveCoordinatorUsesRepositoryTransaction(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{}
	callLog := []string{}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetPlayerSnapshotSaveCoordinator(rt.NewStagedPlayerSnapshotSaveCoordinator(
		runtimeSnapshotSaveStageStub{name: "inventory", callLog: &callLog},
	))

	scene := world.NewScene("tx-save-scene", 10*time.Millisecond)
	zone := world.NewZone("tx-save-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor, err := r.ConnectPlayer(connection.NewMemory("tx-save-conn"), "tx-save-player", "tx-save-zone", "tx-save-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(7, 9)

	if err := r.DisconnectPlayer("tx-save-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	if strings.Join(repo.txCalls, ",") != "begin,commit" {
		t.Fatalf("expected transaction begin/commit, got %v", repo.txCalls)
	}
	if repo.snapshots["tx-save-player"].Version != 1 {
		t.Fatalf("expected transactional save to persist version 1, got %+v", repo.snapshots["tx-save-player"])
	}
}

func TestRuntimeSnapshotSaveTransactionFailureCreatesCompensationTask(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{
		failWithinTx: true,
		shardID:      "tx-shard-a",
	}
	store := rt.NewMemoryCompensationTaskStore()

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetCompensationTaskStore(store)
	r.SetPlayerSnapshotSaveCoordinator(rt.NewStagedPlayerSnapshotSaveCoordinator(
		runtimeSnapshotSaveStageStub{name: "inventory", callLog: &[]string{}},
	))

	scene := world.NewScene("tx-fail-scene", 10*time.Millisecond)
	zone := world.NewZone("tx-fail-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("tx-fail-conn"), "tx-fail-player", "tx-fail-zone", "tx-fail-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.DisconnectPlayer("tx-fail-player"); err == nil {
		t.Fatalf("expected disconnect save to fail on transaction")
	}

	tasks := store.ListDueCompensationTasks(10, time.Now().Add(time.Second))
	if len(tasks) != 1 {
		t.Fatalf("expected one compensation task after transaction failure, got %d", len(tasks))
	}
	if tasks[0].PlayerID != "tx-fail-player" || tasks[0].SnapshotSave == nil {
		t.Fatalf("expected transaction failure compensation payload, got %+v", tasks[0])
	}
	if len(repo.txCalls) == 0 || repo.txCalls[len(repo.txCalls)-1] != "rollback" {
		t.Fatalf("expected transaction rollback on failure, got %v", repo.txCalls)
	}
}

func TestRuntimeMailClaimAttachmentsWritesIntoInventory(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("mail-scene", 10*time.Millisecond)
	zone := world.NewZone("mail-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("mail-player")
	if _, err := r.ConnectPlayer(conn, "mail-player", "mail-zone", "mail-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	msg, err := r.Mail().SendToPlayer("mail-player", mail.Message{
		Subject: "welcome",
		Body:    "starter gift",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 100},
			{ItemID: "potion", Quantity: 3},
		},
	})
	if err != nil {
		t.Fatalf("send mail: %v", err)
	}

	if _, err := r.Mail().ClaimAttachments("mail-player", msg.ID); err != nil {
		t.Fatalf("claim attachments: %v", err)
	}

	if got := r.Inventory().Count("mail-player", "gold"); got != 100 {
		t.Fatalf("expected 100 gold, got %d", got)
	}
	if got := r.Inventory().Count("mail-player", "potion"); got != 3 {
		t.Fatalf("expected 3 potions, got %d", got)
	}

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "mail_received") || !strings.Contains(payloads, "mail_claimed") {
		t.Fatalf("expected online mail notifications, got %s", payloads)
	}
}

func TestRuntimeBroadcastServiceSendsWorldAndSceneMessages(t *testing.T) {
	r := rt.New()
	sceneA := world.NewScene("broadcast-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("broadcast-scene-b", 10*time.Millisecond)
	zone := world.NewZone("broadcast-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	connA := connection.NewMemory("broadcast-a")
	if _, err := r.ConnectPlayer(connA, "broadcast-a", "broadcast-zone", "broadcast-scene-a"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	connB := connection.NewMemory("broadcast-b")
	if _, err := r.ConnectPlayer(connB, "broadcast-b", "broadcast-zone", "broadcast-scene-b"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	if _, err := r.Broadcast().World("system.notice", map[string]string{"message": "hello world"}); err != nil {
		t.Fatalf("world broadcast: %v", err)
	}
	if _, err := r.Broadcast().Scene("broadcast-zone", "broadcast-scene-a", "scene.notice", map[string]string{"message": "scene only"}); err != nil {
		t.Fatalf("scene broadcast: %v", err)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"system.notice\"") || !strings.Contains(payloadsA, "\"route\":\"scene.notice\"") {
		t.Fatalf("expected player a to receive world and scene notices, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"system.notice\"") {
		t.Fatalf("expected player b to receive world notice, got %s", payloadsB)
	}
	if strings.Contains(payloadsB, "\"route\":\"scene.notice\"") {
		t.Fatalf("expected player b not to receive scene-only notice, got %s", payloadsB)
	}
}

func TestRuntimeRevivePlayerRestoresStateAndBroadcastsRevive(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("revive-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("revive-player")
	actor, err := r.ConnectPlayer(conn, "revive-player", "revive-zone", "revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.MovePlayer("revive-player", 8, 6); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	actor.SetHealth(0)

	if err := r.MovePlayer("revive-player", 1, 1); err != nil {
		t.Fatalf("move while dead: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	x, y := actor.Position()
	if x != 1 || y != 0 {
		t.Fatalf("expected dead player not to move, got (%d,%d)", x, y)
	}

	if err := r.RevivePlayer("revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if !actor.Alive() {
		t.Fatalf("expected revived player to be alive")
	}
	if actor.Health() != actor.MaxHealth() {
		t.Fatalf("expected revived player to restore max health, got %d", actor.Health())
	}
	x, y = actor.Position()
	if x != 0 || y != 0 {
		t.Fatalf("expected revived player back to spawn (0,0), got (%d,%d)", x, y)
	}

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "actor_revived") || !strings.Contains(payloads, "revive-player") {
		t.Fatalf("expected revive payload, got %s", payloads)
	}
}

func TestRuntimeRevivePlayerRespectsReviveCooldownBeforeAllowingRevive(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(90 * time.Millisecond)
	scene := world.NewScene("revive-cooldown-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-cooldown-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("revive-cooldown-attacker"), "revive-cooldown-attacker", "revive-cooldown-zone", "revive-cooldown-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("revive-cooldown-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-cooldown-target", "revive-cooldown-zone", "revive-cooldown-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("revive-cooldown-attacker", "revive-cooldown-target", social.RelationHostile)

	targetActor.SetHealth(5)
	if err := r.AttackPlayer("revive-cooldown-attacker", "revive-cooldown-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-cooldown-target")
	if snapshot.ReviveCooldownUntil.IsZero() || !snapshot.ReviveCooldownUntil.After(time.Now()) {
		t.Fatalf("expected dead target snapshot to expose revive cooldown, got %+v", snapshot)
	}
	if err := r.RevivePlayer("revive-cooldown-target"); !errors.Is(err, rt.ErrReviveNotReady) {
		t.Fatalf("expected revive before cooldown ready to fail with ErrReviveNotReady, got %v", err)
	}

	time.Sleep(100 * time.Millisecond)

	if err := r.RevivePlayer("revive-cooldown-target"); err != nil {
		t.Fatalf("expected revive after cooldown to succeed, got %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if !targetActor.Alive() {
		t.Fatalf("expected target to revive after cooldown")
	}
	if cooldownUntil := r.ReviveCooldownUntil("revive-cooldown-target"); !cooldownUntil.IsZero() {
		t.Fatalf("expected revive cooldown to clear after successful revive, got %v", cooldownUntil)
	}
}

func TestRuntimeRevivePlayerUsesConfiguredGraveyardDestination(t *testing.T) {
	r := rt.New()
	r.SetReviveCooldownDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("revive-destination-field-scene", 10*time.Millisecond)
	graveyardScene := world.NewScene("revive-destination-graveyard-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-destination-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(graveyardScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := graveyardScene.Start(ctx); err != nil {
		t.Fatalf("start graveyard scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("revive-destination-attacker"), "revive-destination-attacker", "revive-destination-zone", "revive-destination-field-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetActor, err := r.ConnectPlayer(connection.NewMemory("revive-destination-target"), "revive-destination-target", "revive-destination-zone", "revive-destination-field-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("revive-destination-attacker", "revive-destination-target", social.RelationHostile)
	r.SetPlayerReviveDestination("revive-destination-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindGraveyard,
		ZoneID:  "revive-destination-zone",
		SceneID: "revive-destination-graveyard-scene",
		X:       14,
		Y:       5,
	})

	targetActor.SetHealth(5)
	if err := r.AttackPlayer("revive-destination-attacker", "revive-destination-target", 10); err != nil {
		t.Fatalf("attack target to death: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)

	if err := r.RevivePlayer("revive-destination-target"); err != nil {
		t.Fatalf("revive into graveyard destination: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	playerCtx := r.Gateway().Player("revive-destination-target")
	if playerCtx == nil {
		t.Fatalf("expected target player context")
	}
	if zoneID, sceneID := playerCtx.Location(); zoneID != "revive-destination-zone" || sceneID != "revive-destination-graveyard-scene" {
		t.Fatalf("expected target to relocate into graveyard scene, got zone=%q scene=%q", zoneID, sceneID)
	}
	if actor := fieldScene.Actor("revive-destination-target"); actor != nil {
		t.Fatalf("expected field scene to release target after graveyard revive, got %+v", actor)
	}
	graveyardActor := graveyardScene.Actor("revive-destination-target")
	if graveyardActor == nil || !graveyardActor.Alive() {
		t.Fatalf("expected graveyard scene to own revived actor, got %+v", graveyardActor)
	}
	if x, y := graveyardActor.Position(); x != 14 || y != 5 {
		t.Fatalf("expected graveyard revive point (14,5), got (%d,%d)", x, y)
	}
	if x, y := graveyardActor.SpawnPosition(); x != 14 || y != 5 {
		t.Fatalf("expected graveyard spawn anchor (14,5), got (%d,%d)", x, y)
	}
}

func TestRuntimeReviveProtectionBlocksDamageAndExposesSnapshot(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(200 * time.Millisecond)
	scene := world.NewScene("revive-protect-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("revive-protect-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "revive-protect-attacker", "revive-protect-zone", "revive-protect-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("revive-protect-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-target", "revive-protect-zone", "revive-protect-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("revive-protect-attacker", "revive-protect-target", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.AttackPlayer("revive-protect-attacker", "revive-protect-target", 12); err != nil {
		t.Fatalf("attack revived target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if targetActor.Health() != targetActor.MaxHealth() {
		t.Fatalf("expected revive protection to block damage, got health %d", targetActor.Health())
	}
	snapshot, err := r.BuildPlayerSnapshot("revive-protect-target")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.Combat.ReviveProtectedUntil.IsZero() || !snapshot.Combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected combat snapshot to expose future revive protection, got %+v", snapshot.Combat)
	}

	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"immune\":true") || !strings.Contains(payloads, "\"damage\":0") {
		t.Fatalf("expected protected target to receive immune damage payload, got %s", payloads)
	}
}

func TestRuntimeReviveProtectionExpiresAndAllowsDamageAgain(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(80 * time.Millisecond)
	scene := world.NewScene("revive-protect-expire-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-expire-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-expire-attacker"), "revive-protect-expire-attacker", "revive-protect-expire-zone", "revive-protect-expire-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("revive-protect-expire-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-expire-target", "revive-protect-expire-zone", "revive-protect-expire-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.Social().SetRelation("revive-protect-expire-attacker", "revive-protect-expire-target", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackPlayer("revive-protect-expire-attacker", "revive-protect-expire-target", 10); err != nil {
		t.Fatalf("attack during protection: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if targetActor.Health() != targetActor.MaxHealth() {
		t.Fatalf("expected first hit during protection to be blocked, got %d", targetActor.Health())
	}

	time.Sleep(90 * time.Millisecond)
	if err := r.AttackPlayer("revive-protect-expire-attacker", "revive-protect-expire-target", 10); err != nil {
		t.Fatalf("attack after protection expired: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if targetActor.Health() != targetActor.MaxHealth()-10 {
		t.Fatalf("expected damage after protection expired, got health %d", targetActor.Health())
	}
	snapshot, err := r.BuildPlayerSnapshot("revive-protect-expire-target")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if !snapshot.Combat.ReviveProtectedUntil.IsZero() && snapshot.Combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected revive protection to be cleared after expiry, got %+v", snapshot.Combat)
	}
}

func TestRuntimeReviveProtectionExpiryClearsCombatSnapshotState(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("revive-protect-expire-snapshot-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-expire-snapshot-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("revive-protect-expire-snapshot-player")
	actor, err := r.ConnectPlayer(conn, "revive-protect-expire-snapshot-player", "revive-protect-expire-snapshot-zone", "revive-protect-expire-snapshot-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-expire-snapshot-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	snapshot, err := r.BuildPlayerSnapshot("revive-protect-expire-snapshot-player")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if !snapshot.Combat.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected expired revive protection to be cleared from combat snapshot, got %+v", snapshot.Combat)
	}
}

func TestRuntimeReviveProtectionExpiryBroadcastsSceneSignal(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("revive-protect-expire-broadcast-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-expire-broadcast-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-expire-broadcast-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-expire-broadcast-target", "revive-protect-expire-broadcast-zone", "revive-protect-expire-broadcast-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	watcherConn := connection.NewMemory("revive-protect-expire-broadcast-watcher")
	if _, err := r.ConnectPlayer(watcherConn, "revive-protect-expire-broadcast-watcher", "revive-protect-expire-broadcast-zone", "revive-protect-expire-broadcast-scene"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-expire-broadcast-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	targetPayloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(targetPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(targetPayloads, "revive-protect-expire-broadcast-target") {
		t.Fatalf("expected target to receive revive protection expiry broadcast, got %s", targetPayloads)
	}
	watcherPayloads := joinPayloads(watcherConn.Outbox())
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(watcherPayloads, "revive-protect-expire-broadcast-target") {
		t.Fatalf("expected watcher to receive revive protection expiry broadcast, got %s", watcherPayloads)
	}
}

func TestRuntimeReviveProtectionExpiryUpdatesCombatStateObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("revive-protect-expire-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-expire-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-expire-transition-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-expire-transition-target", "revive-protect-expire-transition-zone", "revive-protect-expire-transition-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-expire-transition-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-expire-transition-target")
	if snapshot.Stage != rt.CombatStageIdle {
		t.Fatalf("expected revive protection expiry to leave combat stage at idle, got %+v", snapshot)
	}
	if snapshot.LastTransition == nil ||
		snapshot.LastTransition.FromStage != rt.CombatStageIdle ||
		snapshot.LastTransition.ToStage != rt.CombatStageIdle ||
		snapshot.LastTransition.Reason != "revive_protection_expired" {
		t.Fatalf("expected revive protection expiry to update last combat observation, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"revive_protection_expired\"") ||
		!strings.Contains(payloads, "\"toStage\":\"idle\"") {
		t.Fatalf("expected target to receive revive protection expiry combat stage observation, got %s", payloads)
	}
}

func TestRuntimeReviveProtectionExpiryBroadcastMatchesCombatStateObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("revive-protect-expire-consistency-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-expire-consistency-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-expire-consistency-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-expire-consistency-target", "revive-protect-expire-consistency-zone", "revive-protect-expire-consistency-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	watcherConn := connection.NewMemory("revive-protect-expire-consistency-watcher")
	if _, err := r.ConnectPlayer(watcherConn, "revive-protect-expire-consistency-watcher", "revive-protect-expire-consistency-zone", "revive-protect-expire-consistency-scene"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-expire-consistency-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	targetPayloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(targetPayloads, "\"route\":\"combat.revive_protection.expired\"") ||
		!strings.Contains(targetPayloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(targetPayloads, "\"reason\":\"revive_protection_expired\"") {
		t.Fatalf("expected target to receive both expiry broadcast and combat observation, got %s", targetPayloads)
	}

	watcherPayloads := joinPayloads(watcherConn.Outbox())
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.revive_protection.expired\"") ||
		!strings.Contains(watcherPayloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(watcherPayloads, "\"reason\":\"revive_protection_expired\"") {
		t.Fatalf("expected watcher to receive both expiry broadcast and combat observation, got %s", watcherPayloads)
	}
}

func TestRuntimeAttackBreaksReviveProtectionAndAllowsCounterDamage(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-break-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-break-hero", "revive-protect-break-zone", "revive-protect-break-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-break-enemy"), "revive-protect-break-enemy", "revive-protect-break-zone", "revive-protect-break-scene"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("revive-protect-break-hero", "revive-protect-break-enemy", social.RelationHostile)
	r.Social().SetRelation("revive-protect-break-enemy", "revive-protect-break-hero", social.RelationHostile)

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackActor("revive-protect-break-hero", "revive-protect-break-slime", 6); err != nil {
		t.Fatalf("hero attack slime: %v", err)
	}
	if err := r.AttackPlayer("revive-protect-break-enemy", "revive-protect-break-hero", 12); err != nil {
		t.Fatalf("enemy attack hero: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if heroActor.Health() != heroActor.MaxHealth()-12 {
		t.Fatalf("expected counter damage after protection break, got health %d", heroActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-break-hero")
	if !snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected active attack to clear revive protection from snapshot, got %+v", snapshot)
	}
}

func TestRuntimeAttackBreaksReviveProtectionBroadcastsSceneSignal(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-broadcast-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-broadcast-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-break-broadcast-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-break-broadcast-target", "revive-protect-break-broadcast-zone", "revive-protect-break-broadcast-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	watcherConn := connection.NewMemory("revive-protect-break-broadcast-watcher")
	if _, err := r.ConnectPlayer(watcherConn, "revive-protect-break-broadcast-watcher", "revive-protect-break-broadcast-zone", "revive-protect-break-broadcast-scene"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-broadcast-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-broadcast-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackActor("revive-protect-break-broadcast-target", "revive-protect-break-broadcast-slime", 6); err != nil {
		t.Fatalf("target attack slime: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetPayloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(targetPayloads, "\"route\":\"combat.revive_protection.broken\"") || !strings.Contains(targetPayloads, "\"reason\":\"attack\"") {
		t.Fatalf("expected target to receive revive protection broken broadcast, got %s", targetPayloads)
	}
	watcherPayloads := joinPayloads(watcherConn.Outbox())
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.revive_protection.broken\"") || !strings.Contains(watcherPayloads, "revive-protect-break-broadcast-target") {
		t.Fatalf("expected watcher to receive revive protection broken broadcast, got %s", watcherPayloads)
	}
}

func TestRuntimeAttackBreaksReviveProtectionUpdatesCombatStateObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-break-transition-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-break-transition-target", "revive-protect-break-transition-zone", "revive-protect-break-transition-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-transition-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-transition-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackActor("revive-protect-break-transition-target", "revive-protect-break-transition-slime", 6); err != nil {
		t.Fatalf("target attack slime: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-break-transition-target")
	if snapshot.Stage != rt.CombatStageIdle {
		t.Fatalf("expected broken revive protection to leave combat stage at idle, got %+v", snapshot)
	}
	if snapshot.LastTransition == nil ||
		snapshot.LastTransition.FromStage != rt.CombatStageIdle ||
		snapshot.LastTransition.ToStage != rt.CombatStageIdle ||
		snapshot.LastTransition.Reason != "revive_protection_broken" {
		t.Fatalf("expected broken revive protection to update last combat observation, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"revive_protection_broken\"") ||
		!strings.Contains(payloads, "\"toStage\":\"idle\"") {
		t.Fatalf("expected target to receive revive protection broken combat observation, got %s", payloads)
	}
}

func TestRuntimeAttackBreakBroadcastMatchesCombatStateObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-consistency-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-consistency-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-break-consistency-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-break-consistency-target", "revive-protect-break-consistency-zone", "revive-protect-break-consistency-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	watcherConn := connection.NewMemory("revive-protect-break-consistency-watcher")
	if _, err := r.ConnectPlayer(watcherConn, "revive-protect-break-consistency-watcher", "revive-protect-break-consistency-zone", "revive-protect-break-consistency-scene"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-consistency-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-consistency-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackActor("revive-protect-break-consistency-target", "revive-protect-break-consistency-slime", 6); err != nil {
		t.Fatalf("target attack slime: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetPayloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(targetPayloads, "\"route\":\"combat.revive_protection.broken\"") ||
		!strings.Contains(targetPayloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(targetPayloads, "\"reason\":\"revive_protection_broken\"") {
		t.Fatalf("expected target to receive both broken broadcast and combat observation, got %s", targetPayloads)
	}

	watcherPayloads := joinPayloads(watcherConn.Outbox())
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.revive_protection.broken\"") ||
		!strings.Contains(watcherPayloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(watcherPayloads, "\"reason\":\"revive_protection_broken\"") {
		t.Fatalf("expected watcher to receive both broken broadcast and combat observation, got %s", watcherPayloads)
	}
}

func TestRuntimeAttackBreaksReviveProtectionObservationCarriesAttackSource(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-source-attack-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-source-attack-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-break-source-attack-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-break-source-attack-hero", "revive-protect-break-source-attack-zone", "revive-protect-break-source-attack-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-source-attack-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-source-attack-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.AttackActor("revive-protect-break-source-attack-hero", "revive-protect-break-source-attack-slime", 6); err != nil {
		t.Fatalf("hero attack slime: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-break-source-attack-hero")
	if snapshot.LastTransition == nil {
		t.Fatalf("expected attack break observation, got %+v", snapshot)
	}
	transition := reflect.ValueOf(snapshot.LastTransition)
	if runtimeReadStructStringField(t, transition, "ActionSource") != "attack" {
		t.Fatalf("expected attack break observation to carry action source attack, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, transition, "TargetID") != "revive-protect-break-source-attack-slime" {
		t.Fatalf("expected attack break observation to carry target id, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, transition, "SkillID") != "" {
		t.Fatalf("expected attack break observation to keep empty skill id, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"recovery\"") ||
		!strings.Contains(payloads, "\"actionSource\":\"attack\"") ||
		!strings.Contains(payloads, "\"targetId\":\"revive-protect-break-source-attack-slime\"") {
		t.Fatalf("expected attack break observation payload to carry attack source, got %s", payloads)
	}
}

func TestRuntimeSkillBreaksReviveProtectionObservationCarriesSkillSourceAndSkillID(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-source-skill-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-source-skill-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-break-source-skill-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-break-source-skill-hero", "revive-protect-break-source-skill-zone", "revive-protect-break-source-skill-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-source-skill-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	if err := r.Skills().Learn("revive-protect-break-source-skill-hero", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		CastTime: 80 * time.Millisecond,
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-source-skill-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-break-source-skill-hero", "revive-protect-break-source-skill-slime", "meteor", 8); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-break-source-skill-hero")
	if snapshot.LastTransition == nil {
		t.Fatalf("expected skill break observation, got %+v", snapshot)
	}
	transition := reflect.ValueOf(snapshot.LastTransition)
	if runtimeReadStructStringField(t, transition, "ActionSource") != "skill" {
		t.Fatalf("expected skill break observation to carry action source skill, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, transition, "SkillID") != "meteor" {
		t.Fatalf("expected skill break observation to carry skill id meteor, got %+v", snapshot.LastTransition)
	}
	if runtimeReadStructStringField(t, transition, "TargetID") != "revive-protect-break-source-skill-slime" {
		t.Fatalf("expected skill break observation to carry target id, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"recovery\"") ||
		!strings.Contains(payloads, "\"actionSource\":\"skill\"") ||
		!strings.Contains(payloads, "\"skillId\":\"meteor\"") ||
		!strings.Contains(payloads, "\"targetId\":\"revive-protect-break-source-skill-slime\"") {
		t.Fatalf("expected skill break observation payload to carry skill source, got %s", payloads)
	}
}

func TestRuntimeAttackBreaksReviveProtectionObservationCarriesBrokenRecoveryReason(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-break-recovery-attack-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-break-recovery-attack-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-break-recovery-attack-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-break-recovery-attack-hero", "revive-protect-break-recovery-attack-zone", "revive-protect-break-recovery-attack-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-break-recovery-attack-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-break-recovery-attack-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.AttackActor("revive-protect-break-recovery-attack-hero", "revive-protect-break-recovery-attack-slime", 6); err != nil {
		t.Fatalf("hero attack slime: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-break-recovery-attack-hero")
	if snapshot.LastTransition == nil {
		t.Fatalf("expected attack break observation, got %+v", snapshot)
	}
	transition := reflect.ValueOf(snapshot.LastTransition)
	if runtimeReadStructStringField(t, transition, "RecoveryReason") != "broken" {
		t.Fatalf("expected attack break observation to carry broken recovery reason, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"recovery\"") ||
		!strings.Contains(payloads, "\"recoveryReason\":\"broken\"") {
		t.Fatalf("expected attack break observation payload to carry broken recovery reason, got %s", payloads)
	}
}

func TestRuntimeReviveProtectionExpiredObservationCarriesExpiredRecoveryReason(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(80 * time.Millisecond)
	scene := world.NewScene("revive-protect-expire-recovery-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-expire-recovery-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-expire-recovery-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-expire-recovery-hero", "revive-protect-expire-recovery-zone", "revive-protect-expire-recovery-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-expire-recovery-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(140 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-expire-recovery-hero")
	if snapshot.LastTransition == nil {
		t.Fatalf("expected expire observation, got %+v", snapshot)
	}
	transition := reflect.ValueOf(snapshot.LastTransition)
	if runtimeReadStructStringField(t, transition, "RecoveryReason") != "expired" {
		t.Fatalf("expected expire observation to carry expired recovery reason, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(heroConn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reasonType\":\"recovery\"") ||
		!strings.Contains(payloads, "\"recoveryReason\":\"expired\"") {
		t.Fatalf("expected expire observation payload to carry expired recovery reason, got %s", payloads)
	}
}

func TestRuntimeInstantSkillBreaksReviveProtectionAndAllowsCounterDamage(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-instant-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-instant-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-instant-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-instant-hero", "revive-protect-skill-instant-zone", "revive-protect-skill-instant-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-skill-instant-enemy"), "revive-protect-skill-instant-enemy", "revive-protect-skill-instant-zone", "revive-protect-skill-instant-scene"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-instant-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("revive-protect-skill-instant-hero", "revive-protect-skill-instant-enemy", social.RelationHostile)
	r.Social().SetRelation("revive-protect-skill-instant-enemy", "revive-protect-skill-instant-hero", social.RelationHostile)
	if err := r.Skills().Learn("revive-protect-skill-instant-hero", "fireball", 1); err != nil {
		t.Fatalf("learn fireball: %v", err)
	}
	r.Skills().SetDefinition("fireball", skills.Definition{
		SkillID: "fireball",
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-instant-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-instant-hero", "revive-protect-skill-instant-slime", "fireball", 6); err != nil {
		t.Fatalf("cast fireball: %v", err)
	}
	if err := r.AttackPlayer("revive-protect-skill-instant-enemy", "revive-protect-skill-instant-hero", 12); err != nil {
		t.Fatalf("enemy attack hero: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if health := monster.Health(); health != 54 {
		t.Fatalf("expected instant skill damage to reduce monster to 54 hp, got %d", health)
	}
	if heroActor.Health() != heroActor.MaxHealth()-12 {
		t.Fatalf("expected counter damage after instant skill to reduce hero health, got %d", heroActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-instant-hero")
	if !snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected instant skill to clear revive protection from snapshot, got %+v", snapshot)
	}
	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") || !strings.Contains(payloads, "\"reason\":\"skill\"") || !strings.Contains(payloads, "\"skillId\":\"fireball\"") {
		t.Fatalf("expected instant skill to broadcast revive protection broken payload with skill id, got %s", payloads)
	}
}

func TestRuntimeCastTimeSkillBreaksReviveProtectionBeforeDamageResolves(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-cast-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-cast-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-cast-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-cast-hero", "revive-protect-skill-cast-zone", "revive-protect-skill-cast-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-skill-cast-enemy"), "revive-protect-skill-cast-enemy", "revive-protect-skill-cast-zone", "revive-protect-skill-cast-scene"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-cast-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("revive-protect-skill-cast-hero", "revive-protect-skill-cast-enemy", social.RelationHostile)
	r.Social().SetRelation("revive-protect-skill-cast-enemy", "revive-protect-skill-cast-hero", social.RelationHostile)
	if err := r.Skills().Learn("revive-protect-skill-cast-hero", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		CastTime: 80 * time.Millisecond,
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-cast-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-cast-hero", "revive-protect-skill-cast-slime", "meteor", 8); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if health := monster.Health(); health != 60 {
		t.Fatalf("expected cast-time skill not to deal damage before cast completes, got %d", health)
	}
	if err := r.AttackPlayer("revive-protect-skill-cast-enemy", "revive-protect-skill-cast-hero", 11); err != nil {
		t.Fatalf("enemy attack hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if heroActor.Health() != heroActor.MaxHealth()-11 {
		t.Fatalf("expected cast-time skill to break protection before damage resolves, got %d", heroActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-cast-hero")
	if !snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected cast-time skill to clear revive protection from snapshot, got %+v", snapshot)
	}
	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") || !strings.Contains(payloads, "\"reason\":\"skill\"") || !strings.Contains(payloads, "\"skillId\":\"meteor\"") {
		t.Fatalf("expected cast-time skill to broadcast revive protection broken payload with skill id, got %s", payloads)
	}

	time.Sleep(70 * time.Millisecond)
	if health := monster.Health(); health != 52 {
		t.Fatalf("expected cast-time skill to resolve after cast completion, got %d", health)
	}
}

func TestRuntimeCastTimeSkillBreaksReviveProtectionKeepsCastingObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-cast-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-cast-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-cast-transition-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-cast-transition-hero", "revive-protect-skill-cast-transition-zone", "revive-protect-skill-cast-transition-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-cast-transition-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	if err := r.Skills().Learn("revive-protect-skill-cast-transition-hero", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		CastTime: 80 * time.Millisecond,
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-cast-transition-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-cast-transition-hero", "revive-protect-skill-cast-transition-slime", "meteor", 8); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-cast-transition-hero")
	if snapshot.Stage != rt.CombatStageCasting {
		t.Fatalf("expected cast-time skill to keep combat stage casting after protection break, got %+v", snapshot)
	}
	if snapshot.LastTransition == nil ||
		snapshot.LastTransition.FromStage != rt.CombatStageCasting ||
		snapshot.LastTransition.ToStage != rt.CombatStageCasting ||
		snapshot.LastTransition.Reason != "revive_protection_broken" {
		t.Fatalf("expected cast-time skill to update last combat observation as casting, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") ||
		!strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"revive_protection_broken\"") ||
		!strings.Contains(payloads, "\"toStage\":\"casting\"") {
		t.Fatalf("expected cast-time skill to keep casting observation when protection breaks, got %s", payloads)
	}
}

func TestRuntimeChannelSkillBreaksReviveProtectionBeforeFirstTick(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-channel-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-channel-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-channel-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-channel-hero", "revive-protect-skill-channel-zone", "revive-protect-skill-channel-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-skill-channel-enemy"), "revive-protect-skill-channel-enemy", "revive-protect-skill-channel-zone", "revive-protect-skill-channel-scene"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-channel-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("revive-protect-skill-channel-hero", "revive-protect-skill-channel-enemy", social.RelationHostile)
	r.Social().SetRelation("revive-protect-skill-channel-enemy", "revive-protect-skill-channel-hero", social.RelationHostile)
	if err := r.Skills().Learn("revive-protect-skill-channel-hero", "arc-beam", 1); err != nil {
		t.Fatalf("learn arc-beam: %v", err)
	}
	r.Skills().SetDefinition("arc-beam", skills.Definition{
		SkillID:         "arc-beam",
		ChannelTicks:    3,
		ChannelInterval: 40 * time.Millisecond,
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-channel-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-channel-hero", "revive-protect-skill-channel-slime", "arc-beam", 7); err != nil {
		t.Fatalf("cast arc-beam: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if health := monster.Health(); health != 60 {
		t.Fatalf("expected channel skill not to deal damage before first tick, got %d", health)
	}
	if err := r.AttackPlayer("revive-protect-skill-channel-enemy", "revive-protect-skill-channel-hero", 9); err != nil {
		t.Fatalf("enemy attack hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if heroActor.Health() != heroActor.MaxHealth()-9 {
		t.Fatalf("expected channel skill to break protection before first tick, got %d", heroActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-channel-hero")
	if !snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected channel skill to clear revive protection from snapshot, got %+v", snapshot)
	}
	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") || !strings.Contains(payloads, "\"reason\":\"skill\"") || !strings.Contains(payloads, "\"skillId\":\"arc-beam\"") {
		t.Fatalf("expected channel skill to broadcast revive protection broken payload with skill id, got %s", payloads)
	}
}

func TestRuntimeChannelSkillBreaksReviveProtectionKeepsChannelingObservation(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-channel-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-channel-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-channel-transition-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-channel-transition-hero", "revive-protect-skill-channel-transition-zone", "revive-protect-skill-channel-transition-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-channel-transition-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	if err := r.Skills().Learn("revive-protect-skill-channel-transition-hero", "arc-beam", 1); err != nil {
		t.Fatalf("learn arc-beam: %v", err)
	}
	r.Skills().SetDefinition("arc-beam", skills.Definition{
		SkillID:         "arc-beam",
		ChannelTicks:    3,
		ChannelInterval: 40 * time.Millisecond,
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-channel-transition-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-channel-transition-hero", "revive-protect-skill-channel-transition-slime", "arc-beam", 7); err != nil {
		t.Fatalf("cast arc-beam: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-channel-transition-hero")
	if snapshot.Stage != rt.CombatStageChanneling {
		t.Fatalf("expected channel skill to keep combat stage channeling after protection break, got %+v", snapshot)
	}
	if snapshot.LastTransition == nil ||
		snapshot.LastTransition.FromStage != rt.CombatStageChanneling ||
		snapshot.LastTransition.ToStage != rt.CombatStageChanneling ||
		snapshot.LastTransition.Reason != "revive_protection_broken" {
		t.Fatalf("expected channel skill to update last combat observation as channeling, got %+v", snapshot.LastTransition)
	}

	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") ||
		!strings.Contains(payloads, "\"type\":\"combat_state_transition\"") ||
		!strings.Contains(payloads, "\"reason\":\"revive_protection_broken\"") ||
		!strings.Contains(payloads, "\"toStage\":\"channeling\"") {
		t.Fatalf("expected channel skill to keep channeling observation when protection breaks, got %s", payloads)
	}
}

func TestRuntimeBlockedSkillCastKeepsReviveProtection(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-blocked-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-blocked-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-blocked-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-blocked-hero", "revive-protect-skill-blocked-zone", "revive-protect-skill-blocked-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-skill-blocked-enemy"), "revive-protect-skill-blocked-enemy", "revive-protect-skill-blocked-zone", "revive-protect-skill-blocked-scene"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-blocked-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("revive-protect-skill-blocked-hero", "revive-protect-skill-blocked-enemy", social.RelationHostile)
	r.Social().SetRelation("revive-protect-skill-blocked-enemy", "revive-protect-skill-blocked-hero", social.RelationHostile)
	if err := r.Skills().Learn("revive-protect-skill-blocked-hero", "fireball", 1); err != nil {
		t.Fatalf("learn fireball: %v", err)
	}
	if err := r.Buffs().Add("revive-protect-skill-blocked-hero", buffs.Entry{
		BuffID:      "revive-protect-skill-blocked-silence",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlSilence,
		Dispellable: true,
		ExpiresAt:   time.Now().Add(time.Second),
	}); err != nil {
		t.Fatalf("add silence: %v", err)
	}

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-blocked-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-blocked-hero", "revive-protect-skill-blocked-slime", "fireball", 6); !errors.Is(err, rt.ErrActionBlockedByControl) {
		t.Fatalf("expected blocked cast to fail with control error, got %v", err)
	}
	if err := r.AttackPlayer("revive-protect-skill-blocked-enemy", "revive-protect-skill-blocked-hero", 12); err != nil {
		t.Fatalf("enemy attack hero: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if health := monster.Health(); health != 60 {
		t.Fatalf("expected blocked cast not to damage monster, got %d", health)
	}
	if heroActor.Health() != heroActor.MaxHealth() {
		t.Fatalf("expected revive protection to remain after blocked cast, got %d", heroActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-blocked-hero")
	if snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected blocked cast to keep revive protection in snapshot, got %+v", snapshot)
	}
	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") {
		t.Fatalf("expected blocked cast not to broadcast revive protection broken payload, got %s", payloads)
	}
}

func TestRuntimeInterruptedSkillCastDoesNotRestoreReviveProtection(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-skill-interrupt-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-skill-interrupt-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroConn := connection.NewMemory("revive-protect-skill-interrupt-hero")
	heroActor, err := r.ConnectPlayer(heroConn, "revive-protect-skill-interrupt-hero", "revive-protect-skill-interrupt-zone", "revive-protect-skill-interrupt-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-skill-interrupt-enemy"), "revive-protect-skill-interrupt-enemy", "revive-protect-skill-interrupt-zone", "revive-protect-skill-interrupt-scene"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-skill-interrupt-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("revive-protect-skill-interrupt-hero", "revive-protect-skill-interrupt-enemy", social.RelationHostile)
	r.Social().SetRelation("revive-protect-skill-interrupt-enemy", "revive-protect-skill-interrupt-hero", social.RelationHostile)
	if err := r.Skills().Learn("revive-protect-skill-interrupt-hero", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		CastTime: 100 * time.Millisecond,
	})

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-skill-interrupt-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(heroConn.Outbox())
	if err := r.CastSkill("revive-protect-skill-interrupt-hero", "revive-protect-skill-interrupt-slime", "meteor", 8); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if err := r.MovePlayer("revive-protect-skill-interrupt-hero", 1, 0); err != nil {
		t.Fatalf("move hero to interrupt cast: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if health := monster.Health(); health != 60 {
		t.Fatalf("expected interrupted cast not to damage monster, got %d", health)
	}
	if err := r.AttackPlayer("revive-protect-skill-interrupt-enemy", "revive-protect-skill-interrupt-hero", 10); err != nil {
		t.Fatalf("enemy attack hero: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if heroActor.Health() != heroActor.MaxHealth()-10 {
		t.Fatalf("expected interrupted cast to keep revive protection broken, got %d", heroActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-skill-interrupt-hero")
	if !snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected interrupted cast not to restore revive protection, got %+v", snapshot)
	}
	payloads := joinPayloads(heroConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"route\":\"combat.revive_protection.broken\"") || !strings.Contains(payloads, "\"skillId\":\"meteor\"") {
		t.Fatalf("expected interrupted cast to retain prior protection break broadcast, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"eventType\":\"actor_cast_interrupted\"") || !strings.Contains(payloads, "move") {
		t.Fatalf("expected interrupted cast payload to include move interruption, got %s", payloads)
	}
}

func TestRuntimeTransferKeepsReviveProtectionAcrossScenes(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	sceneA := world.NewScene("revive-protect-transfer-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("revive-protect-transfer-scene-b", 10*time.Millisecond)
	zoneA := world.NewZone("revive-protect-transfer-zone-a")
	zoneB := world.NewZone("revive-protect-transfer-zone-b")
	zoneA.AddScene(sceneA)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-transfer-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-transfer-target", "revive-protect-transfer-zone-a", "revive-protect-transfer-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-transfer-enemy"), "revive-protect-transfer-enemy", "revive-protect-transfer-zone-b", "revive-protect-transfer-scene-b"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	r.Social().SetRelation("revive-protect-transfer-enemy", "revive-protect-transfer-target", social.RelationHostile)
	r.Social().SetRelation("revive-protect-transfer-target", "revive-protect-transfer-enemy", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-transfer-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.TransferPlayer("revive-protect-transfer-target", "revive-protect-transfer-zone-b", "revive-protect-transfer-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackPlayer("revive-protect-transfer-enemy", "revive-protect-transfer-target", 12); err != nil {
		t.Fatalf("enemy attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if targetActor.Health() != targetActor.MaxHealth() {
		t.Fatalf("expected transferred player to keep revive protection, got %d", targetActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-transfer-target")
	if snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected transferred player snapshot to keep revive protection, got %+v", snapshot)
	}
}

func TestRuntimeTransferRoutesReviveProtectionExpiryBroadcastToNewScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(80 * time.Millisecond)
	sceneA := world.NewScene("revive-protect-transfer-expire-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("revive-protect-transfer-expire-scene-b", 10*time.Millisecond)
	zoneA := world.NewZone("revive-protect-transfer-expire-zone-a")
	zoneB := world.NewZone("revive-protect-transfer-expire-zone-b")
	zoneA.AddScene(sceneA)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldWatcherConn := connection.NewMemory("revive-protect-transfer-expire-old-watcher")
	if _, err := r.ConnectPlayer(oldWatcherConn, "revive-protect-transfer-expire-old-watcher", "revive-protect-transfer-expire-zone-a", "revive-protect-transfer-expire-scene-a"); err != nil {
		t.Fatalf("connect old watcher: %v", err)
	}
	newWatcherConn := connection.NewMemory("revive-protect-transfer-expire-new-watcher")
	if _, err := r.ConnectPlayer(newWatcherConn, "revive-protect-transfer-expire-new-watcher", "revive-protect-transfer-expire-zone-b", "revive-protect-transfer-expire-scene-b"); err != nil {
		t.Fatalf("connect new watcher: %v", err)
	}
	targetConn := connection.NewMemory("revive-protect-transfer-expire-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-transfer-expire-target", "revive-protect-transfer-expire-zone-a", "revive-protect-transfer-expire-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-transfer-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	oldBefore := len(oldWatcherConn.Outbox())
	newBefore := len(newWatcherConn.Outbox())
	if _, err := r.TransferPlayer("revive-protect-transfer-expire-target", "revive-protect-transfer-expire-zone-b", "revive-protect-transfer-expire-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	oldPayloads := joinPayloads(oldWatcherConn.Outbox()[oldBefore:])
	if strings.Contains(oldPayloads, "\"route\":\"combat.revive_protection.expired\"") && strings.Contains(oldPayloads, "revive-protect-transfer-expire-target") {
		t.Fatalf("expected old scene not to receive revive protection expiry after transfer, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newWatcherConn.Outbox()[newBefore:])
	if !strings.Contains(newPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(newPayloads, "revive-protect-transfer-expire-target") {
		t.Fatalf("expected new scene to receive revive protection expiry after transfer, got %s", newPayloads)
	}
}

func TestRuntimeCreateInstanceKeepsReviveProtectionAcrossInstanceEntry(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	lobby := world.NewScene("revive-protect-instance-entry-lobby", 10*time.Millisecond)
	template := world.NewScene("revive-protect-instance-entry-template", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-instance-entry-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-instance-entry-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-instance-entry-target", "revive-protect-instance-entry-zone", "revive-protect-instance-entry-lobby")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-instance-entry-enemy"), "revive-protect-instance-entry-enemy", "revive-protect-instance-entry-zone", "revive-protect-instance-entry-lobby"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	r.Social().SetRelation("revive-protect-instance-entry-enemy", "revive-protect-instance-entry-target", social.RelationHostile)
	r.Social().SetRelation("revive-protect-instance-entry-target", "revive-protect-instance-entry-enemy", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-instance-entry-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	instance, err := r.CreateInstance("revive-protect-instance-entry-zone", "revive-protect-instance-entry-template", []string{"revive-protect-instance-entry-target", "revive-protect-instance-entry-enemy"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.AttackPlayer("revive-protect-instance-entry-enemy", "revive-protect-instance-entry-target", 12); err != nil {
		t.Fatalf("enemy attack target in instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	instanceScene := r.World().Scene("revive-protect-instance-entry-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	instanceTarget := instanceScene.Actor("revive-protect-instance-entry-target")
	if instanceTarget == nil {
		t.Fatalf("expected target actor in instance scene")
	}
	if instanceTarget.Health() != instanceTarget.MaxHealth() {
		t.Fatalf("expected instance entry to keep revive protection, got %d", instanceTarget.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-instance-entry-target")
	if snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected instance entry snapshot to keep revive protection, got %+v", snapshot)
	}
}

func TestRuntimeCreateInstanceClonesTemplateMonstersIntoInstanceScene(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-template-monster-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-template-monster-template", 10*time.Millisecond)
	if actor := template.Enter(world.NewMonster("instance-template-boss", 7, 9, 320)); actor == nil {
		t.Fatalf("expected template boss actor")
	}
	zone := world.NewZone("instance-template-monster-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"instance-template-monster-a", "instance-template-monster-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "instance-template-monster-zone", "instance-template-monster-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("instance-template-monster-zone", "instance-template-monster-template", []string{"instance-template-monster-a", "instance-template-monster-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("instance-template-monster-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}

	boss := instanceScene.Actor("instance-template-boss")
	if boss == nil {
		t.Fatalf("expected template monster cloned into instance scene")
	}
	x, y := boss.Position()
	if x != 7 || y != 9 || boss.MaxHealth() != 320 || !boss.Alive() {
		t.Fatalf("expected cloned template monster state, got pos=(%d,%d) hp=%d max=%d alive=%v", x, y, boss.Health(), boss.MaxHealth(), boss.Alive())
	}
}

func TestRuntimeCloseInstanceRoomRoutesReviveProtectionExpiryBroadcastToReturnScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(80 * time.Millisecond)
	lobby := world.NewScene("revive-protect-instance-return-lobby", 10*time.Millisecond)
	template := world.NewScene("revive-protect-instance-return-template", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-instance-return-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-instance-return-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-instance-return-target", "revive-protect-instance-return-zone", "revive-protect-instance-return-lobby")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	lobbyWatcherConn := connection.NewMemory("revive-protect-instance-return-watcher")
	if _, err := r.ConnectPlayer(lobbyWatcherConn, "revive-protect-instance-return-watcher", "revive-protect-instance-return-zone", "revive-protect-instance-return-lobby"); err != nil {
		t.Fatalf("connect lobby watcher: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-instance-return-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	instance, err := r.CreateInstance("revive-protect-instance-return-zone", "revive-protect-instance-return-template", []string{"revive-protect-instance-return-target"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 1,
		BossID:     "boss-revive-protect-instance-return",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBoss(instance.ID, "boss-revive-protect-instance-return", economy.Reward{}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	targetBefore := len(targetConn.Outbox())
	watcherBefore := len(lobbyWatcherConn.Outbox())
	if _, err := r.CloseInstanceRoom(instance.ID, "revive-protect-instance-return-zone", "revive-protect-instance-return-lobby"); err != nil {
		t.Fatalf("close instance room: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	targetOutbox := targetConn.Outbox()[targetBefore:]
	targetPayloads := joinPayloads(targetOutbox)
	if !strings.Contains(targetPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(targetPayloads, "\"sceneId\":\"revive-protect-instance-return-lobby\"") {
		t.Fatalf("expected target expiry broadcast to route to return lobby, got %s", targetPayloads)
	}
	for _, payload := range targetOutbox {
		line := string(payload)
		if strings.Contains(line, "\"route\":\"combat.revive_protection.expired\"") && strings.Contains(line, instance.SceneID) {
			t.Fatalf("expected no expiry broadcast for removed instance scene, got %s", line)
		}
	}

	watcherPayloads := joinPayloads(lobbyWatcherConn.Outbox()[watcherBefore:])
	if !strings.Contains(watcherPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(watcherPayloads, "revive-protect-instance-return-target") {
		t.Fatalf("expected lobby watcher to receive expiry broadcast after return, got %s", watcherPayloads)
	}
}

func TestRuntimeTransferPartyKeepsReviveProtectionForPartyMember(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	sceneA := world.NewScene("revive-protect-party-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("revive-protect-party-scene-b", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-party-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	targetConn := connection.NewMemory("revive-protect-party-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-party-target", "revive-protect-party-zone", "revive-protect-party-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-party-member"), "revive-protect-party-member", "revive-protect-party-zone", "revive-protect-party-scene-a"); err != nil {
		t.Fatalf("connect party member: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-party-enemy"), "revive-protect-party-enemy", "revive-protect-party-zone", "revive-protect-party-scene-b"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	party, err := r.Social().CreateParty("revive-protect-party-target", "revive-protect-party-member")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	r.Social().SetRelation("revive-protect-party-enemy", "revive-protect-party-target", social.RelationHostile)
	r.Social().SetRelation("revive-protect-party-target", "revive-protect-party-enemy", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-party-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	transferred, err := r.TransferParty(party.ID, "revive-protect-party-zone", "revive-protect-party-scene-b")
	if err != nil {
		t.Fatalf("transfer party: %v", err)
	}
	if len(transferred) != 2 {
		t.Fatalf("expected both party members to transfer, got %d", len(transferred))
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackPlayer("revive-protect-party-enemy", "revive-protect-party-target", 12); err != nil {
		t.Fatalf("enemy attack target after party transfer: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	targetSceneActor := sceneB.Actor("revive-protect-party-target")
	if targetSceneActor == nil {
		t.Fatalf("expected transferred target actor in scene b")
	}
	if targetSceneActor.Health() != targetSceneActor.MaxHealth() {
		t.Fatalf("expected party transfer to keep revive protection, got %d", targetSceneActor.Health())
	}
	snapshot := r.BuildCombatStateSnapshot("revive-protect-party-target")
	if snapshot.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected party transfer snapshot to keep revive protection, got %+v", snapshot)
	}
}

func TestRuntimeTransferPartyRoutesReviveProtectionExpiryBroadcastToTargetScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(80 * time.Millisecond)
	sceneA := world.NewScene("revive-protect-party-expire-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("revive-protect-party-expire-scene-b", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-party-expire-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldWatcherConn := connection.NewMemory("revive-protect-party-expire-old-watcher")
	if _, err := r.ConnectPlayer(oldWatcherConn, "revive-protect-party-expire-old-watcher", "revive-protect-party-expire-zone", "revive-protect-party-expire-scene-a"); err != nil {
		t.Fatalf("connect old watcher: %v", err)
	}
	newWatcherConn := connection.NewMemory("revive-protect-party-expire-new-watcher")
	if _, err := r.ConnectPlayer(newWatcherConn, "revive-protect-party-expire-new-watcher", "revive-protect-party-expire-zone", "revive-protect-party-expire-scene-b"); err != nil {
		t.Fatalf("connect new watcher: %v", err)
	}
	targetConn := connection.NewMemory("revive-protect-party-expire-target")
	targetActor, err := r.ConnectPlayer(targetConn, "revive-protect-party-expire-target", "revive-protect-party-expire-zone", "revive-protect-party-expire-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-party-expire-member"), "revive-protect-party-expire-member", "revive-protect-party-expire-zone", "revive-protect-party-expire-scene-a"); err != nil {
		t.Fatalf("connect party member: %v", err)
	}
	party, err := r.Social().CreateParty("revive-protect-party-expire-target", "revive-protect-party-expire-member")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-party-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	oldBefore := len(oldWatcherConn.Outbox())
	newBefore := len(newWatcherConn.Outbox())
	if _, err := r.TransferParty(party.ID, "revive-protect-party-expire-zone", "revive-protect-party-expire-scene-b"); err != nil {
		t.Fatalf("transfer party: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	oldPayloads := joinPayloads(oldWatcherConn.Outbox()[oldBefore:])
	if strings.Contains(oldPayloads, "\"route\":\"combat.revive_protection.expired\"") && strings.Contains(oldPayloads, "revive-protect-party-expire-target") {
		t.Fatalf("expected old scene watcher not to receive revive protection expiry after party transfer, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newWatcherConn.Outbox()[newBefore:])
	if !strings.Contains(newPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(newPayloads, "revive-protect-party-expire-target") {
		t.Fatalf("expected target scene watcher to receive revive protection expiry after party transfer, got %s", newPayloads)
	}
}

func TestRuntimeTransferPartyKeepsSafeReviveActionLockForPartyMember(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	sceneA := world.NewScene("safe-lock-party-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("safe-lock-party-scene-b", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-party-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	targetConn := connection.NewMemory("safe-lock-party-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-party-target", "safe-lock-party-zone", "safe-lock-party-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("safe-lock-party-member"), "safe-lock-party-member", "safe-lock-party-zone", "safe-lock-party-scene-a"); err != nil {
		t.Fatalf("connect party member: %v", err)
	}
	party, err := r.Social().CreateParty("safe-lock-party-target", "safe-lock-party-member")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-party-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-party-zone",
		SceneID: "safe-lock-party-scene-a",
		X:       3,
		Y:       7,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-party-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	transferred, err := r.TransferParty(party.ID, "safe-lock-party-zone", "safe-lock-party-scene-b")
	if err != nil {
		t.Fatalf("transfer party: %v", err)
	}
	if len(transferred) != 2 {
		t.Fatalf("expected both party members to transfer, got %d", len(transferred))
	}
	time.Sleep(30 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("safe-lock-party-target")
	if snapshot.SafeReviveActionLockedUntil.IsZero() || !snapshot.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected party transfer snapshot to keep safe revive action lock, got %+v", snapshot)
	}
	if err := r.MovePlayer("safe-lock-party-target", 1, 0); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected party transfer to keep safe revive action lock, got %v", err)
	}

	time.Sleep(320 * time.Millisecond)
	if err := r.MovePlayer("safe-lock-party-target", 1, 0); err != nil {
		t.Fatalf("expected move to recover after party-transfer safe revive action lock expiry, got %v", err)
	}
}

func TestRuntimeTransferPartyRoutesSafeReviveActionLockExpiryBroadcastToTargetScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(80 * time.Millisecond)
	sceneA := world.NewScene("safe-lock-party-expire-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("safe-lock-party-expire-scene-b", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-party-expire-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldWatcherConn := connection.NewMemory("safe-lock-party-expire-old-watcher")
	if _, err := r.ConnectPlayer(oldWatcherConn, "safe-lock-party-expire-old-watcher", "safe-lock-party-expire-zone", "safe-lock-party-expire-scene-a"); err != nil {
		t.Fatalf("connect old watcher: %v", err)
	}
	newWatcherConn := connection.NewMemory("safe-lock-party-expire-new-watcher")
	if _, err := r.ConnectPlayer(newWatcherConn, "safe-lock-party-expire-new-watcher", "safe-lock-party-expire-zone", "safe-lock-party-expire-scene-b"); err != nil {
		t.Fatalf("connect new watcher: %v", err)
	}
	targetConn := connection.NewMemory("safe-lock-party-expire-target")
	targetActor, err := r.ConnectPlayer(targetConn, "safe-lock-party-expire-target", "safe-lock-party-expire-zone", "safe-lock-party-expire-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("safe-lock-party-expire-member"), "safe-lock-party-expire-member", "safe-lock-party-expire-zone", "safe-lock-party-expire-scene-a"); err != nil {
		t.Fatalf("connect party member: %v", err)
	}
	party, err := r.Social().CreateParty("safe-lock-party-expire-target", "safe-lock-party-expire-member")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-party-expire-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-party-expire-zone",
		SceneID: "safe-lock-party-expire-scene-a",
		X:       2,
		Y:       6,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-party-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	oldBefore := len(oldWatcherConn.Outbox())
	newBefore := len(newWatcherConn.Outbox())
	if _, err := r.TransferParty(party.ID, "safe-lock-party-expire-zone", "safe-lock-party-expire-scene-b"); err != nil {
		t.Fatalf("transfer party: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	oldPayloads := joinPayloads(oldWatcherConn.Outbox()[oldBefore:])
	if strings.Contains(oldPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") && strings.Contains(oldPayloads, "safe-lock-party-expire-target") {
		t.Fatalf("expected old scene watcher not to receive safe revive action lock expiry after party transfer, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newWatcherConn.Outbox()[newBefore:])
	if !strings.Contains(newPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") || !strings.Contains(newPayloads, "safe-lock-party-expire-target") {
		t.Fatalf("expected target scene watcher to receive safe revive action lock expiry after party transfer, got %s", newPayloads)
	}
}

func TestRuntimeReconnectAfterTransferKeepsReviveProtectionAndCurrentSceneSnapshot(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	sceneA := world.NewScene("revive-protect-reconnect-transfer-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("revive-protect-reconnect-transfer-scene-b", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-reconnect-transfer-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldConn := connection.NewMemory("revive-protect-reconnect-transfer-old")
	targetActor, err := r.ConnectPlayer(oldConn, "revive-protect-reconnect-transfer-target", "revive-protect-reconnect-transfer-zone", "revive-protect-reconnect-transfer-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("revive-protect-reconnect-transfer-enemy"), "revive-protect-reconnect-transfer-enemy", "revive-protect-reconnect-transfer-zone", "revive-protect-reconnect-transfer-scene-b"); err != nil {
		t.Fatalf("connect enemy: %v", err)
	}
	r.Social().SetRelation("revive-protect-reconnect-transfer-enemy", "revive-protect-reconnect-transfer-target", social.RelationHostile)
	r.Social().SetRelation("revive-protect-reconnect-transfer-target", "revive-protect-reconnect-transfer-enemy", social.RelationHostile)

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-reconnect-transfer-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.TransferPlayer("revive-protect-reconnect-transfer-target", "revive-protect-reconnect-transfer-zone", "revive-protect-reconnect-transfer-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}

	newConn := connection.NewMemory("revive-protect-reconnect-transfer-new")
	snapshot, err := r.ReconnectPlayer(newConn, "revive-protect-reconnect-transfer-target")
	if err != nil {
		t.Fatalf("reconnect target: %v", err)
	}
	if snapshot.SceneID != "revive-protect-reconnect-transfer-scene-b" {
		t.Fatalf("expected reconnect snapshot to point at transferred scene, got %s", snapshot.SceneID)
	}
	combat, ok := snapshot.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected reconnect snapshot to carry combat state, got %#v", snapshot.PlayerState)
	}
	if combat.ReviveProtectedUntil.IsZero() || !combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected reconnect snapshot to keep revive protection after transfer, got %+v", combat)
	}

	if err := r.AttackPlayer("revive-protect-reconnect-transfer-enemy", "revive-protect-reconnect-transfer-target", 12); err != nil {
		t.Fatalf("enemy attack reconnected target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	transferredActor := sceneB.Actor("revive-protect-reconnect-transfer-target")
	if transferredActor == nil {
		t.Fatalf("expected transferred target actor in scene b")
	}
	if transferredActor.Health() != transferredActor.MaxHealth() {
		t.Fatalf("expected reconnect after transfer to keep revive protection, got %d", transferredActor.Health())
	}
	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"sceneId\":\"revive-protect-reconnect-transfer-scene-b\"") || !strings.Contains(payloads, "\"reviveProtectedUntil\"") {
		t.Fatalf("expected reconnect payload to carry transferred scene and revive protection, got %s", payloads)
	}
}

func TestRuntimeReconnectAfterTransferRoutesReviveProtectionExpiryBroadcastToCurrentScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(80 * time.Millisecond)
	sceneA := world.NewScene("revive-protect-reconnect-expire-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("revive-protect-reconnect-expire-scene-b", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-reconnect-expire-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldWatcherConn := connection.NewMemory("revive-protect-reconnect-expire-old-watcher")
	if _, err := r.ConnectPlayer(oldWatcherConn, "revive-protect-reconnect-expire-old-watcher", "revive-protect-reconnect-expire-zone", "revive-protect-reconnect-expire-scene-a"); err != nil {
		t.Fatalf("connect old watcher: %v", err)
	}
	newWatcherConn := connection.NewMemory("revive-protect-reconnect-expire-new-watcher")
	if _, err := r.ConnectPlayer(newWatcherConn, "revive-protect-reconnect-expire-new-watcher", "revive-protect-reconnect-expire-zone", "revive-protect-reconnect-expire-scene-b"); err != nil {
		t.Fatalf("connect new watcher: %v", err)
	}
	oldConn := connection.NewMemory("revive-protect-reconnect-expire-old")
	targetActor, err := r.ConnectPlayer(oldConn, "revive-protect-reconnect-expire-target", "revive-protect-reconnect-expire-zone", "revive-protect-reconnect-expire-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-reconnect-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if _, err := r.TransferPlayer("revive-protect-reconnect-expire-target", "revive-protect-reconnect-expire-zone", "revive-protect-reconnect-expire-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}

	newConn := connection.NewMemory("revive-protect-reconnect-expire-new")
	if _, err := r.ReconnectPlayer(newConn, "revive-protect-reconnect-expire-target"); err != nil {
		t.Fatalf("reconnect target: %v", err)
	}

	oldBefore := len(oldWatcherConn.Outbox())
	newBefore := len(newWatcherConn.Outbox())
	targetBefore := len(newConn.Outbox())
	time.Sleep(120 * time.Millisecond)

	oldPayloads := joinPayloads(oldWatcherConn.Outbox()[oldBefore:])
	if strings.Contains(oldPayloads, "\"route\":\"combat.revive_protection.expired\"") && strings.Contains(oldPayloads, "revive-protect-reconnect-expire-target") {
		t.Fatalf("expected old scene watcher not to receive revive protection expiry after reconnect, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newWatcherConn.Outbox()[newBefore:])
	if !strings.Contains(newPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(newPayloads, "revive-protect-reconnect-expire-target") {
		t.Fatalf("expected new scene watcher to receive revive protection expiry after reconnect, got %s", newPayloads)
	}
	targetPayloads := joinPayloads(newConn.Outbox()[targetBefore:])
	if !strings.Contains(targetPayloads, "\"route\":\"combat.revive_protection.expired\"") || !strings.Contains(targetPayloads, "\"sceneId\":\"revive-protect-reconnect-expire-scene-b\"") {
		t.Fatalf("expected reconnected target to receive expiry broadcast in current scene, got %s", targetPayloads)
	}
}

func TestRuntimeReconnectAfterTransferKeepsSafeReviveActionLockAndCurrentSceneSnapshot(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	sceneA := world.NewScene("safe-lock-reconnect-transfer-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("safe-lock-reconnect-transfer-scene-b", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-reconnect-transfer-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldConn := connection.NewMemory("safe-lock-reconnect-transfer-old")
	targetActor, err := r.ConnectPlayer(oldConn, "safe-lock-reconnect-transfer-target", "safe-lock-reconnect-transfer-zone", "safe-lock-reconnect-transfer-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-reconnect-transfer-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-reconnect-transfer-zone",
		SceneID: "safe-lock-reconnect-transfer-scene-a",
		X:       2,
		Y:       9,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-reconnect-transfer-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.TransferPlayer("safe-lock-reconnect-transfer-target", "safe-lock-reconnect-transfer-zone", "safe-lock-reconnect-transfer-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}

	newConn := connection.NewMemory("safe-lock-reconnect-transfer-new")
	snapshot, err := r.ReconnectPlayer(newConn, "safe-lock-reconnect-transfer-target")
	if err != nil {
		t.Fatalf("reconnect target: %v", err)
	}
	if snapshot.SceneID != "safe-lock-reconnect-transfer-scene-b" {
		t.Fatalf("expected reconnect snapshot to point at transferred scene, got %s", snapshot.SceneID)
	}
	combat, ok := snapshot.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected reconnect snapshot to carry combat state, got %#v", snapshot.PlayerState)
	}
	if combat.SafeReviveActionLockedUntil.IsZero() || !combat.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected reconnect snapshot to keep safe revive action lock after transfer, got %+v", combat)
	}
	if err := r.MovePlayer("safe-lock-reconnect-transfer-target", 1, 0); !errors.Is(err, rt.ErrActionBlockedBySafeReviveLock) {
		t.Fatalf("expected reconnect after transfer to keep safe revive action lock, got %v", err)
	}
	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"sceneId\":\"safe-lock-reconnect-transfer-scene-b\"") || !strings.Contains(payloads, "\"safeReviveActionLockedUntil\"") {
		t.Fatalf("expected reconnect payload to carry transferred scene and safe revive action lock, got %s", payloads)
	}
}

func TestRuntimeReconnectAfterTransferRoutesSafeReviveActionLockExpiryBroadcastToCurrentScene(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(80 * time.Millisecond)
	sceneA := world.NewScene("safe-lock-reconnect-expire-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("safe-lock-reconnect-expire-scene-b", 10*time.Millisecond)
	zone := world.NewZone("safe-lock-reconnect-expire-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldWatcherConn := connection.NewMemory("safe-lock-reconnect-expire-old-watcher")
	if _, err := r.ConnectPlayer(oldWatcherConn, "safe-lock-reconnect-expire-old-watcher", "safe-lock-reconnect-expire-zone", "safe-lock-reconnect-expire-scene-a"); err != nil {
		t.Fatalf("connect old watcher: %v", err)
	}
	newWatcherConn := connection.NewMemory("safe-lock-reconnect-expire-new-watcher")
	if _, err := r.ConnectPlayer(newWatcherConn, "safe-lock-reconnect-expire-new-watcher", "safe-lock-reconnect-expire-zone", "safe-lock-reconnect-expire-scene-b"); err != nil {
		t.Fatalf("connect new watcher: %v", err)
	}
	oldConn := connection.NewMemory("safe-lock-reconnect-expire-old")
	targetActor, err := r.ConnectPlayer(oldConn, "safe-lock-reconnect-expire-target", "safe-lock-reconnect-expire-zone", "safe-lock-reconnect-expire-scene-a")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	r.SetPlayerReviveDestination("safe-lock-reconnect-expire-target", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-lock-reconnect-expire-zone",
		SceneID: "safe-lock-reconnect-expire-scene-a",
		X:       4,
		Y:       6,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("safe-lock-reconnect-expire-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if _, err := r.TransferPlayer("safe-lock-reconnect-expire-target", "safe-lock-reconnect-expire-zone", "safe-lock-reconnect-expire-scene-b"); err != nil {
		t.Fatalf("transfer target: %v", err)
	}

	newConn := connection.NewMemory("safe-lock-reconnect-expire-new")
	if _, err := r.ReconnectPlayer(newConn, "safe-lock-reconnect-expire-target"); err != nil {
		t.Fatalf("reconnect target: %v", err)
	}

	oldBefore := len(oldWatcherConn.Outbox())
	newBefore := len(newWatcherConn.Outbox())
	targetBefore := len(newConn.Outbox())
	time.Sleep(120 * time.Millisecond)

	oldPayloads := joinPayloads(oldWatcherConn.Outbox()[oldBefore:])
	if strings.Contains(oldPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") && strings.Contains(oldPayloads, "safe-lock-reconnect-expire-target") {
		t.Fatalf("expected old scene watcher not to receive safe revive action lock expiry after reconnect, got %s", oldPayloads)
	}
	newPayloads := joinPayloads(newWatcherConn.Outbox()[newBefore:])
	if !strings.Contains(newPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") || !strings.Contains(newPayloads, "safe-lock-reconnect-expire-target") {
		t.Fatalf("expected new scene watcher to receive safe revive action lock expiry after reconnect, got %s", newPayloads)
	}
	targetPayloads := joinPayloads(newConn.Outbox()[targetBefore:])
	if !strings.Contains(targetPayloads, "\"route\":\"combat.safe_revive_action_lock.expired\"") || !strings.Contains(targetPayloads, "\"sceneId\":\"safe-lock-reconnect-expire-scene-b\"") {
		t.Fatalf("expected reconnected target to receive action lock expiry broadcast in current scene, got %s", targetPayloads)
	}
}

func TestRuntimeDeathAndReviveEmitCombatStageTransitionEvents(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("combat-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("combat-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("combat-transition-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "combat-transition-attacker", "combat-transition-zone", "combat-transition-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("combat-transition-target")
	targetActor, err := r.ConnectPlayer(targetConn, "combat-transition-target", "combat-transition-zone", "combat-transition-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(10)
	r.Social().SetRelation("combat-transition-attacker", "combat-transition-target", social.RelationHostile)

	if err := r.AttackPlayer("combat-transition-attacker", "combat-transition-target", 12); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.RevivePlayer("combat-transition-target"); err != nil {
		t.Fatalf("revive target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"dead\"") || !strings.Contains(payloads, "\"reason\":\"death\"") {
		t.Fatalf("expected death combat stage transition payload, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"dead\"") || !strings.Contains(payloads, "\"reasonType\":\"death\"") {
		t.Fatalf("expected death combat stage reason type payload, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"idle\"") || !strings.Contains(payloads, "\"reason\":\"revive\"") {
		t.Fatalf("expected revive combat stage transition payload, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"idle\"") || !strings.Contains(payloads, "\"reasonType\":\"revive\"") {
		t.Fatalf("expected revive combat stage reason type payload, got %s", payloads)
	}

	snapshot, err := r.BuildPlayerSnapshot("combat-transition-target")
	if err != nil {
		t.Fatalf("build player snapshot: %v", err)
	}
	if snapshot.Combat.LastTransition == nil || snapshot.Combat.LastTransition.ToStage != rt.CombatStageIdle || snapshot.Combat.LastTransition.Reason != "revive" || runtimeReadStructStringField(t, reflect.ValueOf(snapshot.Combat.LastTransition), "ReasonType") != "revive" {
		t.Fatalf("expected last combat transition snapshot after revive, got %+v", snapshot.Combat.LastTransition)
	}
}

func TestRuntimeControlApplyAndClearEmitCombatStageTransitionEvents(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("combat-control-transition-scene", 10*time.Millisecond)
	zone := world.NewZone("combat-control-transition-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("combat-control-transition-player")
	if _, err := r.ConnectPlayer(conn, "combat-control-transition-player", "combat-control-transition-zone", "combat-control-transition-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.Buffs().Add("combat-control-transition-player", buffs.Entry{
		BuffID:      "combat-control-silence",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlSilence,
		Dispellable: true,
		ExpiresAt:   time.Now().Add(time.Second),
	}); err != nil {
		t.Fatalf("add silence control: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if err := r.Buffs().Remove("combat-control-transition-player", "combat-control-silence"); err != nil {
		t.Fatalf("remove silence control: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"controlled\"") || !strings.Contains(payloads, "\"reason\":\"control_applied:silence\"") || !strings.Contains(payloads, "\"reasonType\":\"control\"") {
		t.Fatalf("expected control applied combat transition payload, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"type\":\"combat_state_transition\"") || !strings.Contains(payloads, "\"toStage\":\"idle\"") || !strings.Contains(payloads, "\"reason\":\"control_cleared:silence\"") || !strings.Contains(payloads, "\"reasonType\":\"control\"") {
		t.Fatalf("expected control cleared combat transition payload, got %s", payloads)
	}

	snapshot, err := r.BuildPlayerSnapshot("combat-control-transition-player")
	if err != nil {
		t.Fatalf("build player snapshot: %v", err)
	}
	if snapshot.Combat.LastTransition == nil || snapshot.Combat.LastTransition.FromStage != rt.CombatStageControlled || snapshot.Combat.LastTransition.ToStage != rt.CombatStageIdle || snapshot.Combat.LastTransition.Reason != "control_cleared:silence" || runtimeReadStructStringField(t, reflect.ValueOf(snapshot.Combat.LastTransition), "ReasonType") != "control" {
		t.Fatalf("expected last combat transition snapshot after control cleared, got %+v", snapshot.Combat.LastTransition)
	}
}

func TestRuntimeSceneCombatStageViewsExposeStableLightweightStageSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("combat-stage-view-scene", 10*time.Millisecond)
	zone := world.NewZone("combat-stage-view-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("combat-stage-view-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "combat-stage-view-attacker", "combat-stage-view-zone", "combat-stage-view-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	casterConn := connection.NewMemory("combat-stage-view-caster")
	if _, err := r.ConnectPlayer(casterConn, "combat-stage-view-caster", "combat-stage-view-zone", "combat-stage-view-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("combat-stage-view-target")
	targetActor, err := r.ConnectPlayer(targetConn, "combat-stage-view-target", "combat-stage-view-zone", "combat-stage-view-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(10)
	monster := scene.Enter(world.NewMonster("combat-stage-view-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("combat-stage-view-caster", "mana", stats.Value{Base: 30, Current: 30}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("combat-stage-view-caster", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 10,
		CastTime: 200 * time.Millisecond,
	})
	if err := r.CastSkill("combat-stage-view-caster", "combat-stage-view-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}

	if err := r.Buffs().Add("combat-stage-view-attacker", buffs.Entry{
		BuffID:    "silence-stage-view",
		Category:  buffs.CategoryControl,
		Control:   buffs.ControlSilence,
		ExpiresAt: time.Now().Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("add silence: %v", err)
	}

	r.Social().SetRelation("combat-stage-view-attacker", "combat-stage-view-target", social.RelationHostile)
	if err := r.AttackPlayer("combat-stage-view-attacker", "combat-stage-view-target", 12); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	views := r.SceneCombatStageViews("combat-stage-view-zone", "combat-stage-view-scene")
	if len(views) != 3 {
		t.Fatalf("expected 3 player stage views, got %+v", views)
	}
	if !slices.Equal([]string{views[0].PlayerID, views[1].PlayerID, views[2].PlayerID}, []string{
		"combat-stage-view-attacker",
		"combat-stage-view-caster",
		"combat-stage-view-target",
	}) {
		t.Fatalf("expected stage views to keep stable player ordering, got %+v", views)
	}
	if views[0].Stage != rt.CombatStageControlled || views[0].LastTransition == nil || views[0].LastTransition.Reason != "control_applied:silence" {
		t.Fatalf("expected attacker view to expose controlled stage and latest control transition, got %+v", views[0])
	}
	if views[1].Stage != rt.CombatStageCasting || views[1].LastTransition == nil || views[1].LastTransition.Reason != "cast_started" {
		t.Fatalf("expected caster view to expose casting stage and latest cast transition, got %+v", views[1])
	}
	if views[2].Stage != rt.CombatStageDead || views[2].LastTransition == nil || views[2].LastTransition.Reason != "death" {
		t.Fatalf("expected target view to expose dead stage and latest death transition, got %+v", views[2])
	}
	for _, view := range views {
		if view.ZoneID != "combat-stage-view-zone" || view.SceneID != "combat-stage-view-scene" {
			t.Fatalf("expected stage view to keep scene identity, got %+v", view)
		}
		if !view.RecoveryPolicy.ClearActiveSkillCastOnRecover || !view.RecoveryPolicy.RestoreControls {
			t.Fatalf("expected stage view to expose runtime recovery policy, got %+v", view.RecoveryPolicy)
		}
	}

	single := r.CombatStageView("combat-stage-view-caster")
	if single.PlayerID != "combat-stage-view-caster" || single.Stage != rt.CombatStageCasting || single.LastTransition == nil || single.LastTransition.Reason != "cast_started" {
		t.Fatalf("expected single-player stage view to mirror caster state, got %+v", single)
	}
}

func TestRuntimeRejectsNonHostilePlayerAttack(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("relation-scene", 10*time.Millisecond)
	zone := world.NewZone("relation-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("friendly-a"), "friendly-a", "relation-zone", "relation-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("friendly-b"), "friendly-b", "relation-zone", "relation-scene"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	if err := r.AttackActor("friendly-a", "friendly-b", 10); err == nil {
		t.Fatalf("expected non-hostile player attack to be rejected")
	}
}

func TestRuntimeRejectsHostilePlayerAttackInPlayerCombatDisabledScene(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("safe-zone-scene", 10*time.Millisecond)
	zone := world.NewZone("safe-zone-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	if err := r.SetScenePlayerCombatEnabled("safe-zone-zone", "safe-zone-scene", false); err != nil {
		t.Fatalf("disable player combat: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("safe-zone-a"), "safe-zone-a", "safe-zone-zone", "safe-zone-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("safe-zone-b"), "safe-zone-b", "safe-zone-zone", "safe-zone-scene"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	r.Social().SetRelation("safe-zone-a", "safe-zone-b", social.RelationHostile)

	if err := r.AttackActor("safe-zone-a", "safe-zone-b", 10); err == nil {
		t.Fatalf("expected hostile player attack to be rejected when player combat is disabled")
	}
}

func TestRuntimeAllowsHostilePlayerAttackAndPlayerVsMonster(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("hostile-scene", 10*time.Millisecond)
	zone := world.NewZone("hostile-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("hostile-a"), "hostile-a", "hostile-zone", "hostile-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	targetConn := connection.NewMemory("hostile-b")
	targetActor, err := r.ConnectPlayer(targetConn, "hostile-b", "hostile-zone", "hostile-scene")
	if err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	targetActor.SetHealth(20)

	r.Social().SetRelation("hostile-a", "hostile-b", social.RelationHostile)
	if err := r.AttackActor("hostile-a", "hostile-b", 7); err != nil {
		t.Fatalf("expected hostile player attack to pass: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if targetActor.Health() != 13 {
		t.Fatalf("expected hostile player attack to reduce hp to 13, got %d", targetActor.Health())
	}

	monster := scene.Enter(world.NewMonster("relation-slime", 0, 0, 20))
	if err := r.AttackActor("hostile-a", "relation-slime", 5); err != nil {
		t.Fatalf("expected player vs monster attack to pass: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if monster.Health() != 15 {
		t.Fatalf("expected monster hp 15, got %d", monster.Health())
	}
}

func TestRuntimeRejectsSamePartyPlayerAttackEvenWhenHostile(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("same-party-relation-scene", 10*time.Millisecond)
	zone := world.NewZone("same-party-relation-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("same-party-a"), "same-party-a", "same-party-relation-zone", "same-party-relation-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	targetActor, err := r.ConnectPlayer(connection.NewMemory("same-party-b"), "same-party-b", "same-party-relation-zone", "same-party-relation-scene")
	if err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	targetActor.SetHealth(20)

	if _, err := r.Social().CreateParty("same-party-a", "same-party-b"); err != nil {
		t.Fatalf("create party: %v", err)
	}
	r.Social().SetRelation("same-party-a", "same-party-b", social.RelationHostile)

	decision, err := r.CombatRelation("same-party-a", "same-party-b")
	if err != nil {
		t.Fatalf("combat relation: %v", err)
	}
	if decision.Allowed || decision.Reason != rt.CombatRelationReasonSamePartyProtected {
		t.Fatalf("expected same-party relation to reject attack, got %+v", decision)
	}

	if err := r.AttackActor("same-party-a", "same-party-b", 10); err == nil {
		t.Fatalf("expected same-party player attack to be rejected")
	}
	time.Sleep(40 * time.Millisecond)
	if targetActor.Health() != 20 {
		t.Fatalf("expected same-party target hp to remain 20, got %d", targetActor.Health())
	}
}

func TestRuntimeRejectsSameGuildPlayerAttackEvenWhenHostile(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("same-guild-relation-scene", 10*time.Millisecond)
	zone := world.NewZone("same-guild-relation-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("same-guild-a"), "same-guild-a", "same-guild-relation-zone", "same-guild-relation-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	targetActor, err := r.ConnectPlayer(connection.NewMemory("same-guild-b"), "same-guild-b", "same-guild-relation-zone", "same-guild-relation-scene")
	if err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	targetActor.SetHealth(22)

	if _, err := r.Guild().Create("Relation Guild", "same-guild-a", "same-guild-b"); err != nil {
		t.Fatalf("create guild: %v", err)
	}
	r.Social().SetRelation("same-guild-a", "same-guild-b", social.RelationHostile)

	decision, err := r.CombatRelation("same-guild-a", "same-guild-b")
	if err != nil {
		t.Fatalf("combat relation: %v", err)
	}
	if decision.Allowed || decision.Reason != rt.CombatRelationReasonSameGuildProtected {
		t.Fatalf("expected same-guild relation to reject attack, got %+v", decision)
	}

	if err := r.AttackActor("same-guild-a", "same-guild-b", 10); err == nil {
		t.Fatalf("expected same-guild player attack to be rejected")
	}
	time.Sleep(40 * time.Millisecond)
	if targetActor.Health() != 22 {
		t.Fatalf("expected same-guild target hp to remain 22, got %d", targetActor.Health())
	}
}

func TestRuntimeAOIFiltersDistantMovementBroadcast(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("aoi-scene", 10*time.Millisecond)
	scene.SetAOIRadius(10)
	zone := world.NewZone("aoi-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	moverConn := connection.NewMemory("aoi-mover")
	if _, err := r.ConnectPlayer(moverConn, "aoi-mover", "aoi-zone", "aoi-scene"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	observerConn := connection.NewMemory("aoi-observer")
	observer, err := r.ConnectPlayer(observerConn, "aoi-observer", "aoi-zone", "aoi-scene")
	if err != nil {
		t.Fatalf("connect observer: %v", err)
	}
	observer.SetPosition(100, 100)
	time.Sleep(40 * time.Millisecond)
	before := len(observerConn.Outbox())

	if err := r.MovePlayer("aoi-mover", 1, 0); err != nil {
		t.Fatalf("move mover: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	after := len(observerConn.Outbox())

	if after != before {
		t.Fatalf("expected distant observer not to receive movement broadcast, before=%d after=%d", before, after)
	}
}

func TestRuntimeTransfersPlayerBetweenScenes(t *testing.T) {
	r := rt.New()
	sceneA := world.NewScene("scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("scene-b", 10*time.Millisecond)
	zoneA := world.NewZone("zone-a")
	zoneB := world.NewZone("zone-b")
	zoneA.AddScene(sceneA)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	conn := connection.NewMemory("conn-transfer")
	if _, err := r.ConnectPlayer(conn, "player-transfer", "zone-a", "scene-a"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	actor, err := r.TransferPlayer("player-transfer", "zone-b", "scene-b")
	if err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	if actor == nil {
		t.Fatalf("expected transfer to return target scene actor")
	}

	playerCtx := r.Player("player-transfer")
	if playerCtx == nil {
		t.Fatalf("expected player context after transfer")
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID != "zone-b" || sceneID != "scene-b" {
		t.Fatalf("expected updated location zone-b/scene-b, got %s/%s", zoneID, sceneID)
	}
	if sceneA.ActorCount() != 0 {
		t.Fatalf("expected source scene to remove transferred actor")
	}
	if sceneB.ActorCount() != 1 {
		t.Fatalf("expected target scene to contain transferred actor")
	}
}

func TestRuntimeTransferPreservesActorStateAndMovesFutureBroadcasts(t *testing.T) {
	r := rt.New()
	sceneA := world.NewScene("handoff-a", 10*time.Millisecond)
	sceneB := world.NewScene("handoff-b", 10*time.Millisecond)
	zone := world.NewZone("handoff-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	oldObserver := connection.NewMemory("handoff-old")
	if _, err := r.ConnectPlayer(oldObserver, "handoff-old", "handoff-zone", "handoff-a"); err != nil {
		t.Fatalf("connect old observer: %v", err)
	}
	newObserver := connection.NewMemory("handoff-new")
	if _, err := r.ConnectPlayer(newObserver, "handoff-new", "handoff-zone", "handoff-b"); err != nil {
		t.Fatalf("connect new observer: %v", err)
	}
	playerConn := connection.NewMemory("handoff-player")
	actor, err := r.ConnectPlayer(playerConn, "handoff-player", "handoff-zone", "handoff-a")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.MovePlayer("handoff-player", 12, 5); err != nil {
		t.Fatalf("move player before transfer: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	actor.SetHealth(23)

	beforeOld := len(oldObserver.Outbox())
	beforeNew := len(newObserver.Outbox())

	transferred, err := r.TransferPlayer("handoff-player", "handoff-zone", "handoff-b")
	if err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if transferred == nil {
		t.Fatalf("expected transferred actor")
	}
	if transferred.Health() != 23 {
		t.Fatalf("expected transferred health 23, got %d", transferred.Health())
	}
	x, y := transferred.Position()
	if x != 1 || y != 0 {
		t.Fatalf("expected transferred position (1,0), got (%d,%d)", x, y)
	}

	if err := r.MovePlayer("handoff-player", 1, 0); err != nil {
		t.Fatalf("move player after transfer: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	afterOld := len(oldObserver.Outbox())
	afterNew := len(newObserver.Outbox())
	if afterOld <= beforeOld {
		t.Fatalf("expected old scene observer to receive leave sync after transfer, before=%d after=%d", beforeOld, afterOld)
	}
	oldPayloads := joinPayloads(oldObserver.Outbox()[beforeOld:])
	if !strings.Contains(oldPayloads, "actor_left") || strings.Contains(oldPayloads, "actor_moved") {
		t.Fatalf("expected old scene observer to receive leave sync without later moved event, got %s", oldPayloads)
	}
	if afterNew <= beforeNew {
		t.Fatalf("expected new scene observer to receive enter/move events, before=%d after=%d", beforeNew, afterNew)
	}
	newPayloads := joinPayloads(newObserver.Outbox())
	if !strings.Contains(newPayloads, "actor_moved") || !strings.Contains(newPayloads, "handoff-player") {
		t.Fatalf("expected new observer to receive moved event after transfer, got %s", newPayloads)
	}
}

func TestRuntimeSceneEventsUseUnifiedStateSyncEnvelope(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	moverConn := connection.NewMemory("sync-mover")
	if _, err := r.ConnectPlayer(moverConn, "sync-mover", "sync-zone", "sync-scene"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	watcherConn := connection.NewMemory("sync-watcher")
	if _, err := r.ConnectPlayer(watcherConn, "sync-watcher", "sync-zone", "sync-scene"); err != nil {
		t.Fatalf("connect watcher: %v", err)
	}

	if err := r.MovePlayer("sync-mover", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	payloads := joinPayloads(watcherConn.Outbox())
	if !strings.Contains(payloads, "\"type\":\"state_sync\"") {
		t.Fatalf("expected state_sync envelope, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"kind\":\"event\"") || !strings.Contains(payloads, "\"eventType\":\"actor_moved\"") {
		t.Fatalf("expected event sync payload, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"version\":") {
		t.Fatalf("expected sync payload version, got %s", payloads)
	}
}

func TestRuntimeSceneEventsSendDeltaFrameStateSyncToObservers(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-delta-frame-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-delta-frame-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	moverConn := connection.NewMemory("sync-delta-frame-mover")
	if _, err := r.ConnectPlayer(moverConn, "sync-delta-frame-mover", "sync-delta-frame-zone", "sync-delta-frame-scene"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	observerConn := connection.NewMemory("sync-delta-frame-observer")
	if _, err := r.ConnectPlayer(observerConn, "sync-delta-frame-observer", "sync-delta-frame-zone", "sync-delta-frame-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	before := len(observerConn.Outbox())
	if err := r.MovePlayer("sync-delta-frame-mover", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}

	waitForRuntimeCondition(t, time.Second, func() bool {
		if len(observerConn.Outbox()) <= before {
			return false
		}
		payloads := joinPayloads(observerConn.Outbox()[before:])
		return strings.Contains(payloads, "\"syncMode\":\"delta_frame\"")
	})

	payloads := joinPayloads(observerConn.Outbox()[before:])
	if !strings.Contains(payloads, "\"type\":\"state_sync\"") {
		t.Fatalf("expected state_sync envelope, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"syncMode\":\"delta_frame\"") {
		t.Fatalf("expected observer sync payload to use delta_frame mode, got %s", payloads)
	}
	if !strings.Contains(payloads, "\"zoneId\":\"sync-delta-frame-zone\"") {
		t.Fatalf("expected observer sync payload to carry zone id, got %s", payloads)
	}
	if !strings.Contains(payloads, "sync-delta-frame-mover") {
		t.Fatalf("expected observer sync payload to mention moved actor, got %s", payloads)
	}
}

func TestRuntimeSceneSyncPumpSendsDeltaFrameEnvelope(t *testing.T) {
	r, scene := newObserverSyncRuntime(t, "delta-frame-zone", "delta-frame-scene")

	observerConn := connection.NewMemory("delta-frame-observer")
	if _, err := r.ConnectPlayer(observerConn, "delta-frame-observer", "delta-frame-zone", "delta-frame-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	targetConn := connection.NewMemory("delta-frame-target")
	targetActor, err := r.ConnectPlayer(targetConn, "delta-frame-target", "delta-frame-zone", "delta-frame-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetPosition(1, 0)
	beforeOutbox := len(observerConn.Outbox())
	scene.EnqueueCommand("delta-frame-target", world.MoveCommand{DX: 1, DY: 0})

	waitForObserverSync(t, time.Second, func() bool {
		if len(observerConn.Outbox()) <= beforeOutbox {
			return false
		}
		payloads := joinPayloads(observerConn.Outbox()[beforeOutbox:])
		return strings.Contains(payloads, "\"type\":\"state_sync\"") &&
			strings.Contains(payloads, "\"syncMode\":\"delta_frame\"")
	})
}

func TestRuntimeSceneSyncPumpUsesConfiguredPressureHints(t *testing.T) {
	r, scene := newObserverSyncRuntime(t, "delta-frame-pressure-zone", "delta-frame-pressure-scene")
	scene.SetAOIRadius(64)

	method := reflect.ValueOf(r).MethodByName("SetSceneSyncConfig")
	if !method.IsValid() {
		t.Fatal("expected runtime to expose SetSceneSyncConfig")
	}
	method.Call([]reflect.Value{reflect.ValueOf(rt.SceneSyncConfig{
		Pressure: rt.SceneSyncPressureConfig{
			HotDirtyObjectThreshold: 1,
		},
	})})

	observerConn := connection.NewMemory("delta-frame-pressure-observer")
	if _, err := r.ConnectPlayer(observerConn, "delta-frame-pressure-observer", "delta-frame-pressure-zone", "delta-frame-pressure-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	targetConn := connection.NewMemory("delta-frame-pressure-target")
	targetActor, err := r.ConnectPlayer(targetConn, "delta-frame-pressure-target", "delta-frame-pressure-zone", "delta-frame-pressure-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetPosition(20, 0)
	beforeOutbox := len(observerConn.Outbox())
	scene.EnqueueCommand("delta-frame-pressure-target", world.MoveCommand{DX: 1, DY: 0})

	waitForObserverSync(t, time.Second, func() bool {
		if len(observerConn.Outbox()) <= beforeOutbox {
			return false
		}
		payloads := joinPayloads(observerConn.Outbox()[beforeOutbox:])
		return strings.Contains(payloads, "\"pressure\":\"hot\"") &&
			strings.Contains(payloads, "\"layer\":\"far\"")
	})
}

func TestRuntimeConfirmStateSyncReplaysObserverFramesWithinWindow(t *testing.T) {
	r, scene := newObserverSyncRuntime(t, "observer-replay-zone", "observer-replay-scene")

	observerConn := connection.NewMemory("observer-replay-observer")
	if _, err := r.ConnectPlayer(observerConn, "observer-replay-observer", "observer-replay-zone", "observer-replay-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	targetConn := connection.NewMemory("observer-replay-target")
	targetActor, err := r.ConnectPlayer(targetConn, "observer-replay-target", "observer-replay-zone", "observer-replay-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}

	targetActor.SetPosition(1, 0)
	scene.EnqueueCommand("observer-replay-target", world.MoveCommand{DX: 1, DY: 0})
	waitForObserverSync(t, time.Second, func() bool {
		payloads := joinPayloads(observerConn.Outbox())
		return strings.Contains(payloads, "\"syncMode\":\"delta_frame\"") &&
			strings.Contains(payloads, "\"objectId\":\"observer-replay-target\"") &&
			strings.Contains(payloads, "\"x\":2")
	})

	latest, err := r.SceneSnapshot("observer-replay-zone", "observer-replay-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	beforeReplay := len(observerConn.Outbox())
	result, err := r.ConfirmStateSyncWithCursor("observer-replay-observer", rt.ClientSyncCursor{
		FrameVersion: 0,
		EventVersion: latest.Version - 1,
	})
	if err != nil {
		t.Fatalf("confirm state sync with cursor: %v", err)
	}
	if result.Mode != rt.StateSyncModeReplay {
		t.Fatalf("expected observer frame replay mode, got %+v", result)
	}
	if result.Reason != rt.StateSyncReasonWindowHit {
		t.Fatalf("expected observer frame replay reason window_hit, got %+v", result)
	}
	if result.ObserverFrame == nil || result.ObserverFrame.FrameVersion == 0 {
		t.Fatalf("expected observer frame replay to expose last replayed frame, got %+v", result)
	}
	if result.ObserverFrame.SyncMode != rt.ObserverSyncModeDeltaFrame {
		t.Fatalf("expected replayed observer frame to keep delta_frame mode, got %+v", result.ObserverFrame)
	}
	if len(result.ReplayedFrameVersions) == 0 {
		t.Fatalf("expected replayed observer frame versions, got %+v", result)
	}
	if len(observerConn.Outbox()) <= beforeReplay {
		t.Fatalf("expected observer replay to push frame payloads")
	}

	payloads := joinPayloads(observerConn.Outbox()[beforeReplay:])
	if !strings.Contains(payloads, "\"type\":\"state_sync\"") || !strings.Contains(payloads, "\"syncMode\":\"delta_frame\"") {
		t.Fatalf("expected observer replay payload to keep state_sync shell and delta_frame replay, got %s", payloads)
	}
	if !strings.Contains(payloads, "observer-replay-target") {
		t.Fatalf("expected observer replay payload to mention replay target, got %s", payloads)
	}
}

func TestRuntimeSceneSnapshotReturnsVersionedActorSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("snapshot-scene", 10*time.Millisecond)
	zone := world.NewZone("snapshot-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor, err := r.ConnectPlayer(connection.NewMemory("snapshot-player"), "snapshot-player", "snapshot-zone", "snapshot-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.Move(6, 8)
	actor.SetHealth(41)
	scene.Enter(world.NewMonster("snapshot-boss", 10, 11, 200))

	snapshot, err := r.SceneSnapshot("snapshot-zone", "snapshot-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if snapshot.SceneID != "snapshot-scene" {
		t.Fatalf("expected snapshot scene id, got %s", snapshot.SceneID)
	}
	if snapshot.Version < 2 {
		t.Fatalf("expected snapshot version >= 2, got %d", snapshot.Version)
	}
	if len(snapshot.Actors) != 2 {
		t.Fatalf("expected 2 actors, got %d", len(snapshot.Actors))
	}

	var playerState *world.ActorSnapshot
	for i := range snapshot.Actors {
		actorState := snapshot.Actors[i]
		if actorState.ActorID == "snapshot-player" {
			playerState = &actorState
			break
		}
	}
	if playerState == nil {
		t.Fatalf("expected player actor in snapshot")
	}
	if playerState.Health != 41 || playerState.X != 6 || playerState.Y != 8 {
		t.Fatalf("expected player snapshot state health=41 pos=(6,8), got health=%d pos=(%d,%d)", playerState.Health, playerState.X, playerState.Y)
	}
}

func TestRuntimeReconnectPlayerRebindsConnectionAndPushesSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("reconnect-scene", 10*time.Millisecond)
	zone := world.NewZone("reconnect-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reconnect-old")
	actor, err := r.ConnectPlayer(oldConn, "reconnect-player", "reconnect-zone", "reconnect-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("reconnect-player", 5, 2); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	actor.SetHealth(19)

	newConn := connection.NewMemory("reconnect-new")
	snapshot, err := r.ReconnectPlayer(newConn, "reconnect-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}
	if snapshot.Kind != world.SyncKindSnapshot {
		t.Fatalf("expected snapshot sync kind, got %s", snapshot.Kind)
	}
	if snapshot.SceneID != "reconnect-scene" {
		t.Fatalf("expected reconnect snapshot for reconnect-scene, got %s", snapshot.SceneID)
	}
	if snapshot.Snapshot == nil {
		t.Fatalf("expected reconnect snapshot payload")
	}
	if scene.ActorCount() != 1 {
		t.Fatalf("expected reconnect not to duplicate actor, got %d actors", scene.ActorCount())
	}

	var playerState *world.ActorSnapshot
	for i := range snapshot.Snapshot.Actors {
		actorState := snapshot.Snapshot.Actors[i]
		if actorState.ActorID == "reconnect-player" {
			playerState = &actorState
			break
		}
	}
	if playerState == nil {
		t.Fatalf("expected reconnect player in snapshot")
	}
	if playerState.Health != 19 || playerState.X != 1 || playerState.Y != 0 {
		t.Fatalf("expected reconnect snapshot to keep health=19 pos=(1,0), got health=%d pos=(%d,%d)", playerState.Health, playerState.X, playerState.Y)
	}

	reconnectPayloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(reconnectPayloads, "\"type\":\"state_sync\"") || !strings.Contains(reconnectPayloads, "\"kind\":\"snapshot\"") {
		t.Fatalf("expected new connection to receive snapshot sync payload, got %s", reconnectPayloads)
	}

	beforeOld := len(oldConn.Outbox())
	beforeNew := len(newConn.Outbox())
	if err := r.MovePlayer("reconnect-player", 1, 0); err != nil {
		t.Fatalf("move after reconnect: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if !oldConn.Closed() {
		t.Fatalf("expected old connection to be closed after reconnect")
	}
	if len(oldConn.Outbox()) != beforeOld {
		t.Fatalf("expected old connection not to receive new payloads after reconnect")
	}
	if len(newConn.Outbox()) <= beforeNew {
		t.Fatalf("expected new connection to receive future state sync events")
	}

	cursor := r.StateSyncCursor("reconnect-player")
	if cursor.LastCorrectionVersion != snapshot.Version {
		t.Fatalf("expected reconnect to record correction version %d, got %+v", snapshot.Version, cursor)
	}
	if cursor.AckedVersion != 0 {
		t.Fatalf("expected reconnect not to auto-advance acked version before client confirm, got %+v", cursor)
	}
}

func TestRuntimeReconnectPlayerRecordsLatestStateSyncDecisionSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("reconnect-decision-scene", 10*time.Millisecond)
	zone := world.NewZone("reconnect-decision-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reconnect-decision-old")
	if _, err := r.ConnectPlayer(oldConn, "reconnect-decision-player", "reconnect-decision-zone", "reconnect-decision-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("reconnect-decision-player", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	newConn := connection.NewMemory("reconnect-decision-new")
	snapshot, err := r.ReconnectPlayer(newConn, "reconnect-decision-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}

	decision, ok := r.LastStateSyncDecision("reconnect-decision-player")
	if !ok {
		t.Fatalf("expected reconnect to record latest state sync decision snapshot")
	}
	if decision.PlayerID != "reconnect-decision-player" || decision.ZoneID != "reconnect-decision-zone" || decision.SceneID != "reconnect-decision-scene" {
		t.Fatalf("expected reconnect decision snapshot identity, got %+v", decision)
	}
	if decision.UpdatedAt.IsZero() {
		t.Fatalf("expected reconnect decision snapshot updated time")
	}
	if decision.Decision.Mode != rt.StateSyncModeSnapshot || decision.Decision.Reason != rt.StateSyncReasonForcedSnapshot {
		t.Fatalf("expected reconnect decision snapshot to be forced snapshot-style correction, got %+v", decision)
	}
	if !decision.Decision.Downgraded || decision.Decision.CorrectionVersion != snapshot.Version {
		t.Fatalf("expected reconnect decision snapshot correction metadata, got %+v", decision)
	}
	if decision.Decision.Envelope.Kind != world.SyncKindSnapshot || decision.Decision.Envelope.Version != snapshot.Version {
		t.Fatalf("expected reconnect decision snapshot to keep authoritative envelope, got %+v", decision.Decision.Envelope)
	}

	summary := r.StateSyncDecisionHealth("reconnect-decision-player")
	if summary.TotalDecisions != 0 || summary.ForcedSnapshotCount != 0 || summary.DowngradedCount != 0 {
		t.Fatalf("expected reconnect decision not to pollute confirm-based health history, got %+v", summary)
	}
	if summary.RiskLevel != rt.StateSyncHealthRiskNormal {
		t.Fatalf("expected reconnect-only health summary to stay normal, got %+v", summary)
	}
	if summary.LatestDecision != nil {
		t.Fatalf("expected reconnect-only health summary not to override latest confirm decision, got %+v", summary)
	}
}

func TestRuntimeReconnectPlayerRecordsStateSyncCorrectionMetricsAndAudit(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("reconnect-correction-scene", 10*time.Millisecond)
	zone := world.NewZone("reconnect-correction-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reconnect-correction-old")
	targetActor, err := r.ConnectPlayer(oldConn, "reconnect-correction-player", "reconnect-correction-zone", "reconnect-correction-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("reconnect-correction-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	newConn := connection.NewMemory("reconnect-correction-new")
	snapshot, err := r.ReconnectPlayer(newConn, "reconnect-correction-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}

	metrics := r.Metrics().Snapshot()
	if metrics["state_sync_correction_total"] != 1 || metrics["state_sync_correction_revive_protection_total"] != 1 || metrics["state_sync_correction_reconnect_total"] != 1 {
		t.Fatalf("expected reconnect snapshot to record correction metrics, got %+v", metrics)
	}
	if metrics["state_sync_confirm_total"] != 0 {
		t.Fatalf("expected reconnect snapshot not to increment confirm metrics, got %+v", metrics)
	}

	var correctionEvent rt.AuditEvent
	found := false
	for _, event := range sink.Events() {
		if event.Type == "state_sync_correction" {
			correctionEvent = event
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected reconnect to emit state_sync_correction audit event, got %+v", sink.Events())
	}
	if correctionEvent.PlayerID != "reconnect-correction-player" || correctionEvent.ZoneID != "reconnect-correction-zone" || correctionEvent.SceneID != "reconnect-correction-scene" {
		t.Fatalf("expected reconnect correction audit identity, got %+v", correctionEvent)
	}
	if correctionEvent.Fields["reason"] != string(rt.StateSyncReasonForcedSnapshot) || correctionEvent.Fields["correctionVersion"] != strconv.FormatUint(snapshot.Version, 10) {
		t.Fatalf("expected reconnect correction audit metadata, got %+v", correctionEvent)
	}
	if correctionEvent.Fields["trigger"] != "reconnect" {
		t.Fatalf("expected reconnect correction audit trigger=reconnect, got %+v", correctionEvent)
	}
	if correctionEvent.Fields["reviveProtectionObserved"] != "true" {
		t.Fatalf("expected reconnect correction audit to observe revive protection, got %+v", correctionEvent)
	}
}

func TestRuntimeReconnectPlayerPushesCombatStateSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("reconnect-combat-scene", 10*time.Millisecond)
	zone := world.NewZone("reconnect-combat-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reconnect-combat-old")
	if _, err := r.ConnectPlayer(oldConn, "reconnect-combat-player", "reconnect-combat-zone", "reconnect-combat-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("reconnect-combat-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Stats().Set("reconnect-combat-player", "mana", stats.Value{Base: 30, Current: 30}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("reconnect-combat-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 10,
		CastTime: 150 * time.Millisecond,
	})
	r.Skills().StartCooldown("reconnect-combat-player", "blink", time.Now(), 2*time.Second)
	if err := r.Buffs().Add("reconnect-combat-player", buffs.Entry{
		BuffID:    "root-reconnect",
		Category:  buffs.CategoryControl,
		Control:   buffs.ControlRoot,
		ExpiresAt: time.Now().Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("add root: %v", err)
	}
	if err := r.CastSkill("reconnect-combat-player", "reconnect-combat-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	r.Skills().StartSharedCooldown("reconnect-combat-player", time.Now(), 800*time.Millisecond)
	time.Sleep(20 * time.Millisecond)

	newConn := connection.NewMemory("reconnect-combat-new")
	snapshot, err := r.ReconnectPlayer(newConn, "reconnect-combat-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}

	combat, ok := snapshot.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected reconnect snapshot to carry combat state, got %#v", snapshot.PlayerState)
	}
	if combat.Casting == nil || combat.Casting.SkillID != "meteor" {
		t.Fatalf("expected reconnect combat snapshot to include active meteor cast, got %+v", combat.Casting)
	}
	if len(combat.Controls) != 1 || combat.Controls[0].Control != buffs.ControlRoot {
		t.Fatalf("expected reconnect combat snapshot to include root control, got %+v", combat.Controls)
	}
	if combat.SharedCooldownReadyAt.IsZero() {
		t.Fatalf("expected reconnect combat snapshot to include shared cooldown")
	}
	if !combat.SkillCooldownReadyAt["blink"].After(time.Now()) {
		t.Fatalf("expected reconnect combat snapshot to include blink cooldown, got %+v", combat.SkillCooldownReadyAt)
	}

	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"playerState\"") || !strings.Contains(payloads, "\"skillId\":\"meteor\"") {
		t.Fatalf("expected reconnect payload to include combat playerState, got %s", payloads)
	}
}

func TestRuntimeReconnectPlayerPushesReviveProtectionInPlayerState(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("reconnect-revive-protect-scene", 10*time.Millisecond)
	zone := world.NewZone("reconnect-revive-protect-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("reconnect-revive-protect-old")
	targetActor, err := r.ConnectPlayer(oldConn, "reconnect-revive-protect-player", "reconnect-revive-protect-zone", "reconnect-revive-protect-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("reconnect-revive-protect-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	newConn := connection.NewMemory("reconnect-revive-protect-new")
	snapshot, err := r.ReconnectPlayer(newConn, "reconnect-revive-protect-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}

	combat, ok := snapshot.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected reconnect snapshot to carry combat state, got %#v", snapshot.PlayerState)
	}
	if combat.ReviveProtectedUntil.IsZero() || !combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected reconnect combat snapshot to carry revive protection, got %+v", combat)
	}

	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"playerState\"") || !strings.Contains(payloads, "\"reviveProtectedUntil\"") {
		t.Fatalf("expected reconnect payload to include revive protection playerState, got %s", payloads)
	}
}

func TestRuntimeRegisterCombatDebugGMCommandsExposesPlayerCombatState(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("gm-combat-player-scene", 10*time.Millisecond)
	zone := world.NewZone("gm-combat-player-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("gm-combat-player-conn")
	if _, err := r.ConnectPlayer(conn, "gm-combat-player", "gm-combat-player-zone", "gm-combat-player-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("gm-combat-player-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	if err := r.Stats().Set("gm-combat-player", "mana", stats.Value{Base: 30, Current: 30}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("gm-combat-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 10,
		CastTime: 150 * time.Millisecond,
	})
	if err := r.CastSkill("gm-combat-player", "gm-combat-player-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	if err := r.RegisterCombatDebugGMCommands(); err != nil {
		t.Fatalf("register combat debug gm commands: %v", err)
	}
	result, err := r.GM().Execute(context.Background(), gm.Request{
		Name: "combat.player_state",
		Args: map[string]string{"playerId": "gm-combat-player"},
	})
	if err != nil {
		t.Fatalf("execute combat.player_state: %v", err)
	}
	combat, ok := result.Payload.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected gm payload to expose combat snapshot, got %#v", result.Payload)
	}
	if combat.Stage != rt.CombatStageCasting {
		t.Fatalf("expected gm combat snapshot stage casting, got %+v", combat)
	}
	if combat.Casting == nil || combat.Casting.SkillID != "meteor" {
		t.Fatalf("expected gm combat snapshot to expose active meteor cast, got %+v", combat.Casting)
	}
}

func TestRuntimeRegisterCombatDebugGMCommandsExposesSceneCombatSummary(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("gm-combat-scene", 10*time.Millisecond)
	zone := world.NewZone("gm-combat-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("gm-combat-a"), "gm-combat-a", "gm-combat-zone", "gm-combat-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("gm-combat-b"), "gm-combat-b", "gm-combat-zone", "gm-combat-scene"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	monster := scene.Enter(world.NewMonster("gm-combat-slime", 0, 0, 48))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	if err := r.AttackActor("gm-combat-a", "gm-combat-slime", 12); err != nil {
		t.Fatalf("attack: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.RegisterCombatDebugGMCommands(); err != nil {
		t.Fatalf("register combat debug gm commands: %v", err)
	}
	result, err := r.GM().Execute(context.Background(), gm.Request{
		Name: "combat.scene_summary",
		Args: map[string]string{
			"zoneId":  "gm-combat-zone",
			"sceneId": "gm-combat-scene",
			"limit":   "4",
		},
	})
	if err != nil {
		t.Fatalf("execute combat.scene_summary: %v", err)
	}
	summary, ok := result.Payload.(rt.SceneCombatSummary)
	if !ok {
		t.Fatalf("expected gm payload to expose scene combat summary, got %#v", result.Payload)
	}
	if summary.ZoneID != "gm-combat-zone" || summary.SceneID != "gm-combat-scene" {
		t.Fatalf("expected scene combat summary identity, got %+v", summary)
	}
	if summary.RecentAttackCount == 0 || len(summary.RecentEvents) == 0 {
		t.Fatalf("expected scene combat summary to expose recent combat, got %+v", summary)
	}
}

func TestRuntimeConfirmStateSyncAdvancesAckCursor(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-confirm-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-confirm-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-confirm-conn")
	if _, err := r.ConnectPlayer(conn, "sync-confirm-player", "sync-confirm-zone", "sync-confirm-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-confirm-player", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	snapshot, err := r.SceneSnapshot("sync-confirm-zone", "sync-confirm-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	correction, corrected, err := r.ConfirmStateSync("sync-confirm-player", snapshot.Version)
	if err != nil {
		t.Fatalf("confirm state sync: %v", err)
	}
	if corrected {
		t.Fatalf("expected matching version not to trigger correction, got %+v", correction)
	}

	cursor := r.StateSyncCursor("sync-confirm-player")
	if cursor.AckedVersion != snapshot.Version {
		t.Fatalf("expected acked version %d, got %+v", snapshot.Version, cursor)
	}
}

func TestRuntimeConfirmStateSyncGapTriggersAuthoritativeCorrection(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-correct-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone := world.NewZone("sync-correct-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-correct-conn")
	if _, err := r.ConnectPlayer(conn, "sync-correct-player", "sync-correct-zone", "sync-correct-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-correct-player", 4, 3); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-correct-zone", "sync-correct-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	beforeOutbox := len(conn.Outbox())
	correction, corrected, err := r.ConfirmStateSync("sync-correct-player", latest.Version-1)
	if err != nil {
		t.Fatalf("confirm state sync with gap: %v", err)
	}
	if !corrected {
		t.Fatalf("expected version gap to trigger correction")
	}
	if correction.Kind != world.SyncKindSnapshot || correction.Snapshot == nil {
		t.Fatalf("expected snapshot correction envelope, got %+v", correction)
	}
	if correction.Version != latest.Version {
		t.Fatalf("expected correction version %d, got %d", latest.Version, correction.Version)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected authoritative correction payload to be pushed to player connection")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"type\":\"state_sync\"") || !strings.Contains(payloads, "\"kind\":\"snapshot\"") {
		t.Fatalf("expected correction payload to push snapshot sync, got %s", payloads)
	}

	cursor := r.StateSyncCursor("sync-correct-player")
	if cursor.AckedVersion != latest.Version-1 {
		t.Fatalf("expected cursor to retain last client ack version %d, got %+v", latest.Version-1, cursor)
	}
	if cursor.LastCorrectionVersion != latest.Version {
		t.Fatalf("expected cursor correction version %d, got %+v", latest.Version, cursor)
	}
}

func TestRuntimeConfirmStateSyncGapAfterTransferKeepsReviveProtectionInSnapshotCorrection(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	sceneA := world.NewScene("sync-correct-revive-transfer-scene-a", 10*time.Millisecond)
	sceneA.SetEventWindowSize(0)
	sceneB := world.NewScene("sync-correct-revive-transfer-scene-b", 10*time.Millisecond)
	sceneB.SetEventWindowSize(0)
	zone := world.NewZone("sync-correct-revive-transfer-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	conn := connection.NewMemory("sync-correct-revive-transfer-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-correct-revive-transfer-player", "sync-correct-revive-transfer-zone", "sync-correct-revive-transfer-scene-a")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-correct-revive-transfer-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.TransferPlayer("sync-correct-revive-transfer-player", "sync-correct-revive-transfer-zone", "sync-correct-revive-transfer-scene-b"); err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-correct-revive-transfer-zone", "sync-correct-revive-transfer-scene-b")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	beforeOutbox := len(conn.Outbox())
	correction, corrected, err := r.ConfirmStateSync("sync-correct-revive-transfer-player", latest.Version-1)
	if err != nil {
		t.Fatalf("confirm state sync with gap: %v", err)
	}
	if !corrected {
		t.Fatalf("expected version gap after transfer to trigger snapshot correction")
	}
	if correction.SceneID != "sync-correct-revive-transfer-scene-b" {
		t.Fatalf("expected snapshot correction to target transferred scene, got %s", correction.SceneID)
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected snapshot correction to carry combat playerState, got %#v", correction.PlayerState)
	}
	if combat.ReviveProtectedUntil.IsZero() || !combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected snapshot correction to keep revive protection after transfer, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected snapshot correction payload to be pushed")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"sceneId\":\"sync-correct-revive-transfer-scene-b\"") || !strings.Contains(payloads, "\"reviveProtectedUntil\"") {
		t.Fatalf("expected snapshot correction payload to expose transferred scene and revive protection, got %s", payloads)
	}
}

func TestRuntimeForceStateSyncCorrectionPushesAuthoritativeSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-force-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-force-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-force-conn")
	if _, err := r.ConnectPlayer(conn, "sync-force-player", "sync-force-zone", "sync-force-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-force-player", 3, 2); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	beforeOutbox := len(conn.Outbox())
	correction, err := r.ForceStateSyncCorrection("sync-force-player")
	if err != nil {
		t.Fatalf("force correction: %v", err)
	}
	if correction.Kind != world.SyncKindSnapshot || correction.Snapshot == nil {
		t.Fatalf("expected force correction to return snapshot envelope, got %+v", correction)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected force correction to push a new payload")
	}

	cursor := r.StateSyncCursor("sync-force-player")
	if cursor.LastCorrectionVersion != correction.Version {
		t.Fatalf("expected force correction to record correction version %d, got %+v", correction.Version, cursor)
	}
}

func TestRuntimeForceStateSyncCorrectionAfterTransferKeepsReviveProtectionInPlayerState(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	sceneA := world.NewScene("sync-force-revive-transfer-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("sync-force-revive-transfer-scene-b", 10*time.Millisecond)
	zone := world.NewZone("sync-force-revive-transfer-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	conn := connection.NewMemory("sync-force-revive-transfer-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-force-revive-transfer-player", "sync-force-revive-transfer-zone", "sync-force-revive-transfer-scene-a")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-force-revive-transfer-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.TransferPlayer("sync-force-revive-transfer-player", "sync-force-revive-transfer-zone", "sync-force-revive-transfer-scene-b"); err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(conn.Outbox())
	correction, err := r.ForceStateSyncCorrection("sync-force-revive-transfer-player")
	if err != nil {
		t.Fatalf("force correction: %v", err)
	}
	if correction.SceneID != "sync-force-revive-transfer-scene-b" {
		t.Fatalf("expected correction snapshot to point at transferred scene, got %s", correction.SceneID)
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected correction to carry combat playerState, got %#v", correction.PlayerState)
	}
	if combat.ReviveProtectedUntil.IsZero() || !combat.ReviveProtectedUntil.After(time.Now()) {
		t.Fatalf("expected correction playerState to keep revive protection after transfer, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected force correction to push a new payload")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"sceneId\":\"sync-force-revive-transfer-scene-b\"") || !strings.Contains(payloads, "\"reviveProtectedUntil\"") {
		t.Fatalf("expected correction payload to expose transferred scene and revive protection, got %s", payloads)
	}
}

func TestRuntimeForceStateSyncCorrectionKeepsSafeReviveActionLockInPlayerState(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	fieldScene := world.NewScene("sync-force-safe-lock-active-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-force-safe-lock-active-safe", 10*time.Millisecond)
	zone := world.NewZone("sync-force-safe-lock-active-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	conn := connection.NewMemory("sync-force-safe-lock-active-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-force-safe-lock-active-player", "sync-force-safe-lock-active-zone", "sync-force-safe-lock-active-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-force-safe-lock-active-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-force-safe-lock-active-zone",
		SceneID: "sync-force-safe-lock-active-safe",
		X:       4,
		Y:       6,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-force-safe-lock-active-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	beforeOutbox := len(conn.Outbox())
	correction, err := r.ForceStateSyncCorrection("sync-force-safe-lock-active-player")
	if err != nil {
		t.Fatalf("force correction: %v", err)
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected correction to carry combat playerState, got %#v", correction.PlayerState)
	}
	if combat.SafeReviveActionLockedUntil.IsZero() || !combat.SafeReviveActionLockedUntil.After(time.Now()) {
		t.Fatalf("expected correction playerState to keep safe revive action lock, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected force correction to push a new payload")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"safeReviveActionLockedUntil\"") {
		t.Fatalf("expected correction payload to include safe revive action lock, got %s", payloads)
	}
}

func TestRuntimeForceStateSyncCorrectionAfterReviveProtectionExpiryClearsPlayerStateField(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("sync-force-revive-expire-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-force-revive-expire-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-force-revive-expire-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-force-revive-expire-player", "sync-force-revive-expire-zone", "sync-force-revive-expire-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-force-revive-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	beforeOutbox := len(conn.Outbox())
	correction, err := r.ForceStateSyncCorrection("sync-force-revive-expire-player")
	if err != nil {
		t.Fatalf("force correction after expiry: %v", err)
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected correction to carry combat playerState after expiry, got %#v", correction.PlayerState)
	}
	if !combat.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected correction playerState to clear revive protection after expiry, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected force correction after expiry to push a new payload")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if strings.Contains(payloads, "\"reviveProtectedUntil\"") {
		t.Fatalf("expected correction payload after expiry not to include revive protection, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncWithinWindowReplaysMissingEvents(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-replay-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-replay-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-replay-conn")
	if _, err := r.ConnectPlayer(conn, "sync-replay-player", "sync-replay-zone", "sync-replay-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-replay-player", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-replay-zone", "sync-replay-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	beforeOutbox := len(conn.Outbox())
	correction, corrected, err := r.ConfirmStateSync("sync-replay-player", latest.Version-1)
	if err != nil {
		t.Fatalf("confirm state sync with replay: %v", err)
	}
	if corrected {
		t.Fatalf("expected version gap inside replay window not to fall back to snapshot, got %+v", correction)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected replay request to push at least one missing event")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"kind\":\"event\"") || !strings.Contains(payloads, "\"eventType\":\"actor_moved\"") {
		t.Fatalf("expected replay payload to contain missing actor_moved event, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncWithOptionsReturnsReplayDecision(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-decision-replay-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-decision-replay-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-decision-replay-conn")
	if _, err := r.ConnectPlayer(conn, "sync-decision-replay-player", "sync-decision-replay-zone", "sync-decision-replay-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-decision-replay-player", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-decision-replay-zone", "sync-decision-replay-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	result, err := r.ConfirmStateSyncWithOptions("sync-decision-replay-player", latest.Version-1, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync with options: %v", err)
	}
	if result.Mode != rt.StateSyncModeReplay {
		t.Fatalf("expected replay mode, got %+v", result)
	}
	if result.Reason != rt.StateSyncReasonWindowHit {
		t.Fatalf("expected replay reason window_hit, got %+v", result)
	}
	if result.AckedVersion != latest.Version-1 || result.LastVersion != latest.Version {
		t.Fatalf("expected replay result to carry ack=%d last=%d, got %+v", latest.Version-1, latest.Version, result)
	}
	if len(result.ReplayedVersions) == 0 || result.ReplayedVersions[len(result.ReplayedVersions)-1] != latest.Version {
		t.Fatalf("expected replayed versions to include latest version %d, got %+v", latest.Version, result.ReplayedVersions)
	}
	if result.ReplayCount != len(result.ReplayedVersions) {
		t.Fatalf("expected replay count %d, got %+v", len(result.ReplayedVersions), result)
	}
	if result.Downgraded {
		t.Fatalf("expected replay result not to be downgraded, got %+v", result)
	}
}

func TestRuntimeConfirmStateSyncWithOptionsPrefersObserverFrameReplay(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-observer-frame-replay-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-observer-frame-replay-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	moverConn := connection.NewMemory("sync-observer-frame-replay-mover")
	if _, err := r.ConnectPlayer(moverConn, "sync-observer-frame-replay-mover", "sync-observer-frame-replay-zone", "sync-observer-frame-replay-scene"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	observerConn := connection.NewMemory("sync-observer-frame-replay-observer")
	if _, err := r.ConnectPlayer(observerConn, "sync-observer-frame-replay-observer", "sync-observer-frame-replay-zone", "sync-observer-frame-replay-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	if err := r.MovePlayer("sync-observer-frame-replay-mover", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-observer-frame-replay-zone", "sync-observer-frame-replay-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	beforeOutbox := len(observerConn.Outbox())
	result, err := r.ConfirmStateSyncWithOptions("sync-observer-frame-replay-observer", latest.Version-1, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync with options: %v", err)
	}
	if result.Mode != rt.StateSyncModeReplay {
		t.Fatalf("expected replay mode, got %+v", result)
	}
	if len(observerConn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected observer replay request to push replay payload")
	}

	payloads := joinPayloads(observerConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"syncMode\":\"delta_frame\"") {
		t.Fatalf("expected observer replay to prefer delta_frame payload, got %s", payloads)
	}
	if strings.Contains(payloads, "\"kind\":\"event\"") {
		t.Fatalf("expected observer replay not to fall back to legacy event replay envelope, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncReplayCarriesCombatPlayerStateOnLastEvent(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-replay-combat-state-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-replay-combat-state-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-replay-combat-state-conn")
	if _, err := r.ConnectPlayer(conn, "sync-replay-combat-state-player", "sync-replay-combat-state-zone", "sync-replay-combat-state-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	monster := scene.Enter(world.NewMonster("sync-replay-combat-state-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	if err := r.Stats().Set("sync-replay-combat-state-player", "mana", stats.Value{Base: 30, Current: 30}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("sync-replay-combat-state-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 10,
		CastTime: 150 * time.Millisecond,
	})

	beforeOutbox := len(conn.Outbox())
	if err := r.CastSkill("sync-replay-combat-state-player", "sync-replay-combat-state-slime", "meteor", 18); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	waitForRuntimeCondition(t, time.Second, func() bool {
		payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
		return strings.Contains(payloads, "\"type\":\"actor_cast_started\"") ||
			strings.Contains(payloads, "\"eventType\":\"actor_cast_started\"")
	})

	latest, err := r.SceneSnapshot("sync-replay-combat-state-zone", "sync-replay-combat-state-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	result, err := r.ConfirmStateSyncWithOptions("sync-replay-combat-state-player", latest.Version-1, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync with replay combat state: %v", err)
	}
	if result.Mode != rt.StateSyncModeReplay {
		t.Fatalf("expected replay mode, got %+v", result)
	}
	if result.Envelope.Kind != world.SyncKindEvent || result.Envelope.EventType != "actor_cast_started" {
		t.Fatalf("expected replay decision envelope to keep last replayed event, got %+v", result.Envelope)
	}
	combat, ok := result.Envelope.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected replay decision to carry combat playerState, got %#v", result.Envelope.PlayerState)
	}
	if combat.Casting == nil || combat.Casting.SkillID != "meteor" {
		t.Fatalf("expected replay decision combat state to include active meteor cast, got %+v", combat)
	}

	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !(strings.Contains(payloads, "\"type\":\"actor_cast_started\"") || strings.Contains(payloads, "\"eventType\":\"actor_cast_started\"")) ||
		!strings.Contains(payloads, "\"playerState\"") ||
		!strings.Contains(payloads, "\"skillId\":\"meteor\"") {
		t.Fatalf("expected replay payload to include combat playerState, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncOutsideWindowFallsBackToSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-window-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(1)
	zone := world.NewZone("sync-window-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-window-conn")
	if _, err := r.ConnectPlayer(conn, "sync-window-player", "sync-window-zone", "sync-window-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-window-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	if err := r.MovePlayer("sync-window-player", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-window-zone", "sync-window-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	beforeOutbox := len(conn.Outbox())
	correction, corrected, err := r.ConfirmStateSync("sync-window-player", latest.Version-2)
	if err != nil {
		t.Fatalf("confirm state sync outside window: %v", err)
	}
	if !corrected {
		t.Fatalf("expected gap outside replay window to fall back to snapshot correction")
	}
	if correction.Kind != world.SyncKindSnapshot || correction.Snapshot == nil {
		t.Fatalf("expected snapshot correction when replay window is insufficient, got %+v", correction)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected snapshot correction payload to be pushed")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"kind\":\"snapshot\"") {
		t.Fatalf("expected fallback payload to contain snapshot correction, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncWindowMissAfterReviveProtectionExpiryClearsSnapshotField(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("sync-window-revive-expire-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(1)
	zone := world.NewZone("sync-window-revive-expire-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-window-revive-expire-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-window-revive-expire-player", "sync-window-revive-expire-zone", "sync-window-revive-expire-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-window-revive-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-window-revive-expire-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	if err := r.MovePlayer("sync-window-revive-expire-player", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-window-revive-expire-zone", "sync-window-revive-expire-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	beforeOutbox := len(conn.Outbox())
	correction, corrected, err := r.ConfirmStateSync("sync-window-revive-expire-player", latest.Version-2)
	if err != nil {
		t.Fatalf("confirm state sync after expiry: %v", err)
	}
	if !corrected {
		t.Fatalf("expected window miss after expiry to trigger snapshot correction")
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected snapshot correction to carry combat playerState after expiry, got %#v", correction.PlayerState)
	}
	if !combat.ReviveProtectedUntil.IsZero() {
		t.Fatalf("expected snapshot correction to clear revive protection after expiry, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected snapshot correction after expiry to push a payload")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if strings.Contains(payloads, "\"reviveProtectedUntil\"") {
		t.Fatalf("expected snapshot correction payload after expiry not to include revive protection, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncWindowMissAfterSafeReviveActionLockExpiryClearsSnapshotField(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("sync-window-safe-lock-expire-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-window-safe-lock-expire-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(1)
	zone := world.NewZone("sync-window-safe-lock-expire-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	conn := connection.NewMemory("sync-window-safe-lock-expire-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-window-safe-lock-expire-player", "sync-window-safe-lock-expire-zone", "sync-window-safe-lock-expire-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("sync-window-safe-lock-expire-mover-conn"), "sync-window-safe-lock-expire-mover", "sync-window-safe-lock-expire-zone", "sync-window-safe-lock-expire-safe"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	r.SetPlayerReviveDestination("sync-window-safe-lock-expire-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-window-safe-lock-expire-zone",
		SceneID: "sync-window-safe-lock-expire-safe",
		X:       3,
		Y:       5,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-window-safe-lock-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if err := r.MovePlayer("sync-window-safe-lock-expire-mover", 1, 0); err != nil {
		t.Fatalf("move mover first time: %v", err)
	}
	if err := r.MovePlayer("sync-window-safe-lock-expire-mover", 1, 0); err != nil {
		t.Fatalf("move mover second time: %v", err)
	}
	waitForRuntimeCondition(t, time.Second, func() bool {
		actor := safeScene.Actor("sync-window-safe-lock-expire-mover")
		if actor == nil {
			return false
		}
		x, _ := actor.Position()
		return x == 2
	})

	latest, err := r.SceneSnapshot("sync-window-safe-lock-expire-zone", "sync-window-safe-lock-expire-safe")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	beforeOutbox := len(conn.Outbox())
	confirmedVersion := latest.Version - 2
	correction, corrected, err := r.ConfirmStateSync("sync-window-safe-lock-expire-player", confirmedVersion)
	if err != nil {
		t.Fatalf("confirm state sync after expiry: %v", err)
	}
	if !corrected {
		t.Fatalf("expected window miss after safe revive action lock expiry to trigger snapshot correction: latest=%d confirmed=%d window=%+v", latest.Version, confirmedVersion, safeScene.EventWindowStatus())
	}
	combat, ok := correction.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected snapshot correction to carry combat playerState after expiry, got %#v", correction.PlayerState)
	}
	if !combat.SafeReviveActionLockedUntil.IsZero() {
		t.Fatalf("expected snapshot correction to clear safe revive action lock after expiry, got %+v", combat)
	}
	if len(conn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected snapshot correction after expiry to push a payload")
	}
	payloads := joinPayloads(conn.Outbox()[beforeOutbox:])
	if strings.Contains(payloads, "\"safeReviveActionLockedUntil\"") {
		t.Fatalf("expected snapshot correction payload after expiry not to include safe revive action lock, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncWithOptionsCanForceSnapshotDowngrade(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-force-downgrade-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-force-downgrade-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-force-downgrade-conn")
	if _, err := r.ConnectPlayer(conn, "sync-force-downgrade-player", "sync-force-downgrade-zone", "sync-force-downgrade-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-force-downgrade-player", 3, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-force-downgrade-zone", "sync-force-downgrade-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	result, err := r.ConfirmStateSyncWithOptions("sync-force-downgrade-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	})
	if err != nil {
		t.Fatalf("confirm state sync force snapshot: %v", err)
	}
	if result.Mode != rt.StateSyncModeSnapshot {
		t.Fatalf("expected forced snapshot mode, got %+v", result)
	}
	if result.Reason != rt.StateSyncReasonForcedSnapshot {
		t.Fatalf("expected forced snapshot reason, got %+v", result)
	}
	if result.Envelope.Kind != world.SyncKindSnapshot || result.Envelope.Snapshot == nil {
		t.Fatalf("expected forced downgrade to return snapshot envelope, got %+v", result)
	}
	if result.CorrectionVersion != latest.Version {
		t.Fatalf("expected forced snapshot correction version %d, got %+v", latest.Version, result)
	}
	if !result.Downgraded || result.ReplayCount != 0 {
		t.Fatalf("expected forced snapshot to mark downgraded without replay count, got %+v", result)
	}
}

func TestRuntimeConfirmStateSyncWithOptionsReturnsUpToDateGatewaySummary(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-up-to-date-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-up-to-date-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-up-to-date-conn")
	if _, err := r.ConnectPlayer(conn, "sync-up-to-date-player", "sync-up-to-date-zone", "sync-up-to-date-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-up-to-date-player", 1, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-up-to-date-zone", "sync-up-to-date-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	result, err := r.ConfirmStateSyncWithOptions("sync-up-to-date-player", latest.Version, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync up to date: %v", err)
	}
	if result.Mode != rt.StateSyncModeIdle || result.Reason != rt.StateSyncReasonUpToDate {
		t.Fatalf("expected idle up_to_date result, got %+v", result)
	}
	if result.ReplayCount != 0 || result.Downgraded {
		t.Fatalf("expected no replay and no downgrade, got %+v", result)
	}
}

func TestRuntimeConfirmStateSyncWithOptionsReturnsWindowMissGatewaySummary(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-window-miss-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(1)
	zone := world.NewZone("sync-window-miss-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-window-miss-conn")
	if _, err := r.ConnectPlayer(conn, "sync-window-miss-player", "sync-window-miss-zone", "sync-window-miss-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-window-miss-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	if err := r.MovePlayer("sync-window-miss-player", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-window-miss-zone", "sync-window-miss-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	result, err := r.ConfirmStateSyncWithOptions("sync-window-miss-player", latest.Version-2, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync window miss: %v", err)
	}
	if result.Mode != rt.StateSyncModeSnapshot || result.Reason != rt.StateSyncReasonWindowMiss {
		t.Fatalf("expected snapshot window_miss result, got %+v", result)
	}
	if !result.Downgraded || result.CorrectionVersion != latest.Version {
		t.Fatalf("expected window miss to downgrade to latest correction, got %+v", result)
	}
}

func TestRuntimeConfirmStateSyncWithOptionsReplaysObserverFramesAfterEventWindowMiss(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-observer-frame-miss-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-observer-frame-miss-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	moverConn := connection.NewMemory("sync-observer-frame-miss-mover")
	if _, err := r.ConnectPlayer(moverConn, "sync-observer-frame-miss-mover", "sync-observer-frame-miss-zone", "sync-observer-frame-miss-scene"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	observerConn := connection.NewMemory("sync-observer-frame-miss-observer")
	if _, err := r.ConnectPlayer(observerConn, "sync-observer-frame-miss-observer", "sync-observer-frame-miss-zone", "sync-observer-frame-miss-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	if err := r.MovePlayer("sync-observer-frame-miss-mover", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	if err := r.MovePlayer("sync-observer-frame-miss-mover", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	scene.SetEventWindowSize(1)

	latest, err := r.SceneSnapshot("sync-observer-frame-miss-zone", "sync-observer-frame-miss-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	beforeOutbox := len(observerConn.Outbox())
	result, err := r.ConfirmStateSyncWithOptions("sync-observer-frame-miss-observer", latest.Version-2, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync window miss: %v", err)
	}
	if result.Mode != rt.StateSyncModeReplay || result.Reason != rt.StateSyncReasonWindowHit {
		t.Fatalf("expected observer frame replay to cover scene window miss, got %+v", result)
	}
	if len(observerConn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected observer replay payload to be pushed")
	}

	payloads := joinPayloads(observerConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"syncMode\":\"delta_frame\"") {
		t.Fatalf("expected observer frame replay to keep delta_frame payload, got %s", payloads)
	}

	cursor := r.StateSyncCursor("sync-observer-frame-miss-observer")
	if cursor.LastReplayFrameVersion == 0 {
		t.Fatalf("expected observer frame replay to advance frame replay cursor, got %+v", cursor)
	}
	if cursor.LastCorrectionVersion != 0 {
		t.Fatalf("expected observer frame replay not to record snapshot correction version, got %+v", cursor)
	}
}

func TestRuntimeConfirmStateSyncWithCursorStaleInterestRevisionForcesSnapshotCorrection(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-observer-interest-correction-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-observer-interest-correction-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-observer-interest-correction-mover"), "sync-observer-interest-correction-mover", "sync-observer-interest-correction-zone", "sync-observer-interest-correction-scene"); err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	observerConn := connection.NewMemory("sync-observer-interest-correction-observer")
	if _, err := r.ConnectPlayer(observerConn, "sync-observer-interest-correction-observer", "sync-observer-interest-correction-zone", "sync-observer-interest-correction-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	if err := r.MovePlayer("sync-observer-interest-correction-mover", 1, 0); err != nil {
		t.Fatalf("move mover: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-observer-interest-correction-zone", "sync-observer-interest-correction-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}

	beforeOutbox := len(observerConn.Outbox())
	result, err := r.ConfirmStateSyncWithCursor("sync-observer-interest-correction-observer", rt.ClientSyncCursor{
		FrameVersion:     0,
		EventVersion:     latest.Version - 1,
		InterestRevision: 1,
	})
	if err != nil {
		t.Fatalf("confirm state sync with stale interest revision: %v", err)
	}
	if result.Mode != rt.StateSyncModeSnapshot || result.Reason != rt.StateSyncReasonWindowMiss {
		t.Fatalf("expected stale interest revision to force snapshot correction, got %+v", result)
	}
	if result.ObserverFrame == nil || result.ObserverFrame.SyncMode != rt.ObserverSyncModeSnapshotCorrection {
		t.Fatalf("expected observer snapshot correction frame, got %+v", result.ObserverFrame)
	}
	if len(observerConn.Outbox()) <= beforeOutbox {
		t.Fatalf("expected stale interest revision to push correction payload")
	}
	payloads := joinPayloads(observerConn.Outbox()[beforeOutbox:])
	if !strings.Contains(payloads, "\"syncMode\":\"snapshot_correction\"") {
		t.Fatalf("expected stale interest revision to push snapshot_correction payload, got %s", payloads)
	}
}

func TestRuntimeConfirmStateSyncDoesNotReplayHistoricallyUnobservedAOIEvent(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-aoi-replay-scene", 10*time.Millisecond)
	scene.SetAOIRadius(5)
	zone := world.NewZone("sync-aoi-replay-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	moverConn := connection.NewMemory("sync-aoi-mover")
	moverActor, err := r.ConnectPlayer(moverConn, "sync-aoi-mover", "sync-aoi-replay-zone", "sync-aoi-replay-scene")
	if err != nil {
		t.Fatalf("connect mover: %v", err)
	}
	watcherConn := connection.NewMemory("sync-aoi-watcher")
	watcherActor, err := r.ConnectPlayer(watcherConn, "sync-aoi-watcher", "sync-aoi-replay-zone", "sync-aoi-replay-scene")
	if err != nil {
		t.Fatalf("connect watcher: %v", err)
	}

	moverActor.SetPosition(20, 20)
	watcherActor.SetPosition(0, 0)
	time.Sleep(40 * time.Millisecond)
	baseVersion := scene.SyncVersion()
	beforeLive := len(watcherConn.Outbox())

	if err := r.MovePlayer("sync-aoi-mover", 1, 0); err != nil {
		t.Fatalf("move mover out of watcher aoi: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if len(watcherConn.Outbox()) != beforeLive {
		t.Fatalf("expected watcher not to receive distant live event, before=%d after=%d", beforeLive, len(watcherConn.Outbox()))
	}

	watcherActor.SetPosition(21, 20)
	beforeReplay := len(watcherConn.Outbox())
	correction, corrected, err := r.ConfirmStateSync("sync-aoi-watcher", baseVersion)
	if err != nil {
		t.Fatalf("confirm state sync with historical aoi gap: %v", err)
	}
	if corrected {
		t.Fatalf("expected window-covered but historically unseen event not to force snapshot correction, got %+v", correction)
	}
	if len(watcherConn.Outbox()) != beforeReplay {
		t.Fatalf("expected watcher not to receive historically unseen replay event, before=%d after=%d", beforeReplay, len(watcherConn.Outbox()))
	}
}

func TestRuntimeConfirmStateSyncWithOptionsAccumulatesMetricsByModeAndReason(t *testing.T) {
	r := rt.New()

	upToDateScene := world.NewScene("sync-metrics-up-to-date-scene", 10*time.Millisecond)
	upToDateZone := world.NewZone("sync-metrics-up-to-date-zone")
	upToDateZone.AddScene(upToDateScene)
	r.World().AddZone(upToDateZone)

	replayScene := world.NewScene("sync-metrics-replay-scene", 10*time.Millisecond)
	replayZone := world.NewZone("sync-metrics-replay-zone")
	replayZone.AddScene(replayScene)
	r.World().AddZone(replayZone)

	windowMissScene := world.NewScene("sync-metrics-window-miss-scene", 10*time.Millisecond)
	windowMissScene.SetEventWindowSize(1)
	windowMissZone := world.NewZone("sync-metrics-window-miss-zone")
	windowMissZone.AddScene(windowMissScene)
	r.World().AddZone(windowMissZone)

	forcedScene := world.NewScene("sync-metrics-forced-scene", 10*time.Millisecond)
	forcedZone := world.NewZone("sync-metrics-forced-zone")
	forcedZone.AddScene(forcedScene)
	r.World().AddZone(forcedZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, scene := range []*world.Scene{upToDateScene, replayScene, windowMissScene, forcedScene} {
		if err := scene.Start(ctx); err != nil {
			t.Fatalf("start scene: %v", err)
		}
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-metrics-up-to-date-conn"), "sync-metrics-up-to-date-player", "sync-metrics-up-to-date-zone", "sync-metrics-up-to-date-scene"); err != nil {
		t.Fatalf("connect up-to-date player: %v", err)
	}
	if err := r.MovePlayer("sync-metrics-up-to-date-player", 1, 0); err != nil {
		t.Fatalf("move up-to-date player: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-metrics-replay-conn"), "sync-metrics-replay-player", "sync-metrics-replay-zone", "sync-metrics-replay-scene"); err != nil {
		t.Fatalf("connect replay player: %v", err)
	}
	if err := r.MovePlayer("sync-metrics-replay-player", 1, 0); err != nil {
		t.Fatalf("move replay player: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-metrics-window-miss-conn"), "sync-metrics-window-miss-player", "sync-metrics-window-miss-zone", "sync-metrics-window-miss-scene"); err != nil {
		t.Fatalf("connect window miss player: %v", err)
	}
	if err := r.MovePlayer("sync-metrics-window-miss-player", 1, 0); err != nil {
		t.Fatalf("move window miss player first time: %v", err)
	}
	if err := r.MovePlayer("sync-metrics-window-miss-player", 1, 0); err != nil {
		t.Fatalf("move window miss player second time: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-metrics-forced-conn"), "sync-metrics-forced-player", "sync-metrics-forced-zone", "sync-metrics-forced-scene"); err != nil {
		t.Fatalf("connect forced player: %v", err)
	}
	if err := r.MovePlayer("sync-metrics-forced-player", 1, 0); err != nil {
		t.Fatalf("move forced player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	upToDateLatest, err := r.SceneSnapshot("sync-metrics-up-to-date-zone", "sync-metrics-up-to-date-scene")
	if err != nil {
		t.Fatalf("up-to-date scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-metrics-up-to-date-player", upToDateLatest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync: %v", err)
	}

	replayLatest, err := r.SceneSnapshot("sync-metrics-replay-zone", "sync-metrics-replay-scene")
	if err != nil {
		t.Fatalf("replay scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-metrics-replay-player", replayLatest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	windowMissLatest, err := r.SceneSnapshot("sync-metrics-window-miss-zone", "sync-metrics-window-miss-scene")
	if err != nil {
		t.Fatalf("window miss scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-metrics-window-miss-player", windowMissLatest.Version-2, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm window miss state sync: %v", err)
	}

	forcedLatest, err := r.SceneSnapshot("sync-metrics-forced-zone", "sync-metrics-forced-scene")
	if err != nil {
		t.Fatalf("forced scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-metrics-forced-player", forcedLatest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	metrics := r.Metrics().Snapshot()
	if metrics["state_sync_confirm_total"] != 4 {
		t.Fatalf("expected state sync confirm total 4, got %+v", metrics)
	}
	if metrics["state_sync_confirm_mode_idle_total"] != 1 {
		t.Fatalf("expected idle mode total 1, got %+v", metrics)
	}
	if metrics["state_sync_confirm_mode_replay_total"] != 1 {
		t.Fatalf("expected replay mode total 1, got %+v", metrics)
	}
	if metrics["state_sync_confirm_mode_snapshot_total"] != 2 {
		t.Fatalf("expected snapshot mode total 2, got %+v", metrics)
	}
	if metrics["state_sync_confirm_reason_up_to_date_total"] != 1 {
		t.Fatalf("expected up_to_date reason total 1, got %+v", metrics)
	}
	if metrics["state_sync_confirm_reason_window_hit_total"] != 1 {
		t.Fatalf("expected window_hit reason total 1, got %+v", metrics)
	}
	if metrics["state_sync_confirm_reason_window_miss_total"] != 1 {
		t.Fatalf("expected window_miss reason total 1, got %+v", metrics)
	}
	if metrics["state_sync_confirm_reason_forced_snapshot_total"] != 1 {
		t.Fatalf("expected forced_snapshot reason total 1, got %+v", metrics)
	}
}

func TestRuntimeConfirmStateSyncSnapshotDowngradeWritesAuditEvent(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-audit-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone := world.NewZone("sync-audit-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-audit-conn"), "sync-audit-player", "sync-audit-zone", "sync-audit-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-audit-player", 2, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-audit-zone", "sync-audit-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	result, err := r.ConfirmStateSyncWithOptions("sync-audit-player", latest.Version-1, rt.ConfirmStateSyncOptions{})
	if err != nil {
		t.Fatalf("confirm state sync: %v", err)
	}
	if result.Mode != rt.StateSyncModeSnapshot {
		t.Fatalf("expected snapshot downgrade, got %+v", result)
	}

	var correctionEvent rt.AuditEvent
	found := false
	for _, event := range sink.Events() {
		if event.Type == "state_sync_correction" {
			correctionEvent = event
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected state_sync_correction audit event, got %+v", sink.Events())
	}
	if correctionEvent.PlayerID != "sync-audit-player" || correctionEvent.ZoneID != "sync-audit-zone" || correctionEvent.SceneID != "sync-audit-scene" {
		t.Fatalf("expected correction audit to carry player and scene identity, got %+v", correctionEvent)
	}
	if correctionEvent.Fields["reason"] != string(rt.StateSyncReasonWindowMiss) {
		t.Fatalf("expected correction audit reason window_miss, got %+v", correctionEvent)
	}
	if correctionEvent.Fields["correctionVersion"] == "" || correctionEvent.Fields["ackedVersion"] == "" || correctionEvent.Fields["lastVersion"] == "" {
		t.Fatalf("expected correction audit to include version fields, got %+v", correctionEvent)
	}
}

func TestRuntimeConfirmStateSyncSnapshotDowngradeRecordsReviveProtectionMetricsAndAudit(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("sync-audit-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone := world.NewZone("sync-audit-revive-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("sync-audit-revive-conn")
	targetActor, err := r.ConnectPlayer(targetConn, "sync-audit-revive-player", "sync-audit-revive-zone", "sync-audit-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-audit-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-audit-revive-player", 2, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-audit-revive-zone", "sync-audit-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-audit-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm state sync: %v", err)
	}

	metrics := r.Metrics().Snapshot()
	if metrics["state_sync_correction_total"] != 1 || metrics["state_sync_correction_revive_protection_total"] != 1 {
		t.Fatalf("expected correction metrics to record revive protection context, got %+v", metrics)
	}

	var correctionEvent rt.AuditEvent
	found := false
	for _, event := range sink.Events() {
		if event.Type == "state_sync_correction" {
			correctionEvent = event
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected state_sync_correction audit event, got %+v", sink.Events())
	}
	if correctionEvent.Fields["reviveProtectionObserved"] != "true" {
		t.Fatalf("expected correction audit to mark revive protection observed, got %+v", correctionEvent)
	}
}

func TestRuntimeConfirmStateSyncSnapshotDowngradeAfterReviveProtectionExpiryClearsAuditContext(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	scene := world.NewScene("sync-audit-revive-expire-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone := world.NewZone("sync-audit-revive-expire-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetConn := connection.NewMemory("sync-audit-revive-expire-conn")
	targetActor, err := r.ConnectPlayer(targetConn, "sync-audit-revive-expire-player", "sync-audit-revive-expire-zone", "sync-audit-revive-expire-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-audit-revive-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-audit-revive-expire-player", 2, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-audit-revive-expire-zone", "sync-audit-revive-expire-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-audit-revive-expire-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm state sync after expiry: %v", err)
	}

	metrics := r.Metrics().Snapshot()
	if metrics["state_sync_correction_total"] != 1 {
		t.Fatalf("expected one correction metric, got %+v", metrics)
	}
	if metrics["state_sync_correction_revive_protection_total"] != 0 {
		t.Fatalf("expected no revive protection correction metric after expiry, got %+v", metrics)
	}

	var correctionEvent rt.AuditEvent
	found := false
	for _, event := range sink.Events() {
		if event.Type == "state_sync_correction" {
			correctionEvent = event
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected state_sync_correction audit event, got %+v", sink.Events())
	}
	if correctionEvent.Fields["reviveProtectionObserved"] != "false" {
		t.Fatalf("expected correction audit to clear revive protection observed flag after expiry, got %+v", correctionEvent)
	}
}

func TestRuntimeConfirmStateSyncSnapshotDowngradeRecordsSafeReviveActionLockMetricsAndAudit(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	fieldScene := world.NewScene("sync-audit-safe-lock-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-audit-safe-lock-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-audit-safe-lock-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-audit-safe-lock-conn"), "sync-audit-safe-lock-player", "sync-audit-safe-lock-zone", "sync-audit-safe-lock-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-audit-safe-lock-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-audit-safe-lock-zone",
		SceneID: "sync-audit-safe-lock-safe",
		X:       4,
		Y:       6,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-audit-safe-lock-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-audit-safe-lock-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	metrics := r.Metrics().Snapshot()
	if metrics["state_sync_correction_total"] != 1 || metrics["state_sync_correction_safe_revive_action_lock_total"] != 1 {
		t.Fatalf("expected correction metrics to record safe revive action lock context, got %+v", metrics)
	}

	var correctionEvent rt.AuditEvent
	found := false
	for _, event := range sink.Events() {
		if event.Type == "state_sync_correction" {
			correctionEvent = event
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected state_sync_correction audit event, got %+v", sink.Events())
	}
	if correctionEvent.Fields["safeReviveActionLockObserved"] != "true" {
		t.Fatalf("expected correction audit to mark safe revive action lock observed, got %+v", correctionEvent)
	}
}

func TestRuntimeConfirmStateSyncSnapshotDowngradeAfterSafeReviveActionLockExpiryClearsAuditContext(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(70 * time.Millisecond)
	fieldScene := world.NewScene("sync-audit-safe-lock-expire-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-audit-safe-lock-expire-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-audit-safe-lock-expire-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-audit-safe-lock-expire-conn"), "sync-audit-safe-lock-expire-player", "sync-audit-safe-lock-expire-zone", "sync-audit-safe-lock-expire-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-audit-safe-lock-expire-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-audit-safe-lock-expire-zone",
		SceneID: "sync-audit-safe-lock-expire-safe",
		X:       2,
		Y:       8,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-audit-safe-lock-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-audit-safe-lock-expire-player"); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	metrics := r.Metrics().Snapshot()
	if metrics["state_sync_correction_total"] != 1 {
		t.Fatalf("expected one correction metric, got %+v", metrics)
	}
	if metrics["state_sync_correction_safe_revive_action_lock_total"] != 0 {
		t.Fatalf("expected no safe revive action lock correction metric after expiry, got %+v", metrics)
	}

	var correctionEvent rt.AuditEvent
	found := false
	for _, event := range sink.Events() {
		if event.Type == "state_sync_correction" {
			correctionEvent = event
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected state_sync_correction audit event, got %+v", sink.Events())
	}
	if correctionEvent.Fields["safeReviveActionLockObserved"] != "false" {
		t.Fatalf("expected correction audit to clear safe revive action lock observed flag after expiry, got %+v", correctionEvent)
	}
}

func TestRuntimeLastStateSyncDecisionReturnsMissingForUnknownPlayer(t *testing.T) {
	r := rt.New()

	snapshot, ok := r.LastStateSyncDecision("missing-player")
	if ok {
		t.Fatalf("expected missing player to have no last state sync decision, got %+v", snapshot)
	}
}

func TestRuntimeLastStateSyncDecisionTracksReplayAndSnapshotOutcomes(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sync-last-decision-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-last-decision-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-last-decision-conn"), "sync-last-decision-player", "sync-last-decision-zone", "sync-last-decision-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-last-decision-player", 2, 1); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-last-decision-zone", "sync-last-decision-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-last-decision-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	replaySnapshot, ok := r.LastStateSyncDecision("sync-last-decision-player")
	if !ok {
		t.Fatalf("expected replay state sync decision snapshot to exist")
	}
	if replaySnapshot.PlayerID != "sync-last-decision-player" || replaySnapshot.ZoneID != "sync-last-decision-zone" || replaySnapshot.SceneID != "sync-last-decision-scene" {
		t.Fatalf("expected replay snapshot to carry player and scene identity, got %+v", replaySnapshot)
	}
	if replaySnapshot.UpdatedAt.IsZero() {
		t.Fatalf("expected replay snapshot updated time")
	}
	if replaySnapshot.Decision.Mode != rt.StateSyncModeReplay || replaySnapshot.Decision.Reason != rt.StateSyncReasonWindowHit {
		t.Fatalf("expected replay snapshot to carry replay decision, got %+v", replaySnapshot)
	}

	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-last-decision-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	forcedSnapshot, ok := r.LastStateSyncDecision("sync-last-decision-player")
	if !ok {
		t.Fatalf("expected forced snapshot decision snapshot to exist")
	}
	if forcedSnapshot.Decision.Mode != rt.StateSyncModeSnapshot || forcedSnapshot.Decision.Reason != rt.StateSyncReasonForcedSnapshot {
		t.Fatalf("expected forced snapshot decision to replace replay snapshot, got %+v", forcedSnapshot)
	}
	if forcedSnapshot.Decision.CorrectionVersion == 0 || !forcedSnapshot.Decision.Downgraded {
		t.Fatalf("expected forced snapshot decision to carry correction metadata, got %+v", forcedSnapshot)
	}
	if forcedSnapshot.UpdatedAt.Before(replaySnapshot.UpdatedAt) {
		t.Fatalf("expected forced snapshot updated time >= replay snapshot updated time, replay=%s forced=%s", replaySnapshot.UpdatedAt, forcedSnapshot.UpdatedAt)
	}
}

func TestRuntimeLastStateSyncDecisionAndHealthSummaryObserveReviveProtectionSnapshotCorrection(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("sync-last-decision-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone := world.NewZone("sync-last-decision-revive-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-last-decision-revive-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-last-decision-revive-player", "sync-last-decision-revive-zone", "sync-last-decision-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-last-decision-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-last-decision-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-last-decision-revive-zone", "sync-last-decision-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-last-decision-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	snapshot, ok := r.LastStateSyncDecision("sync-last-decision-revive-player")
	if !ok {
		t.Fatalf("expected last state sync decision snapshot to exist")
	}
	if !snapshot.ReviveProtectionObserved {
		t.Fatalf("expected last decision snapshot to observe revive protection, got %+v", snapshot)
	}
	summary := r.StateSyncDecisionHealth("sync-last-decision-revive-player")
	if summary.ReviveProtectionCount != 1 || !summary.LatestReviveProtection {
		t.Fatalf("expected summary to observe revive protection snapshot correction, got %+v", summary)
	}
	if summary.LatestDecision == nil || !summary.LatestDecision.ReviveProtectionObserved {
		t.Fatalf("expected latest decision in summary to observe revive protection, got %+v", summary)
	}
}

func TestRuntimeLastStateSyncDecisionAndHealthSummaryObserveSafeReviveActionLockSnapshotCorrection(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)
	fieldScene := world.NewScene("sync-last-decision-safe-lock-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-last-decision-safe-lock-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-last-decision-safe-lock-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-last-decision-safe-lock-conn"), "sync-last-decision-safe-lock-player", "sync-last-decision-safe-lock-zone", "sync-last-decision-safe-lock-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-last-decision-safe-lock-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-last-decision-safe-lock-zone",
		SceneID: "sync-last-decision-safe-lock-safe",
		X:       5,
		Y:       9,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-last-decision-safe-lock-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-last-decision-safe-lock-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	snapshot, ok := r.LastStateSyncDecision("sync-last-decision-safe-lock-player")
	if !ok {
		t.Fatalf("expected last state sync decision snapshot to exist")
	}
	if !snapshot.SafeReviveActionLockObserved {
		t.Fatalf("expected last decision snapshot to observe safe revive action lock, got %+v", snapshot)
	}
	summary := r.StateSyncDecisionHealth("sync-last-decision-safe-lock-player")
	if summary.SafeReviveActionLockCount != 1 || !summary.LatestSafeReviveActionLock {
		t.Fatalf("expected summary to observe safe revive action lock snapshot correction, got %+v", summary)
	}
	if summary.LatestDecision == nil || !summary.LatestDecision.SafeReviveActionLockObserved {
		t.Fatalf("expected latest decision in summary to observe safe revive action lock, got %+v", summary)
	}
}

func TestRuntimeStateSyncDecisionHistoryKeepsChronologicalWindow(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(3)

	scene := world.NewScene("sync-history-order-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-history-order-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-history-order-conn"), "sync-history-order-player", "sync-history-order-zone", "sync-history-order-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-history-order-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-history-order-zone", "sync-history-order-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-history-order-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync: %v", err)
	}

	if err := r.MovePlayer("sync-history-order-player", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latest, err = r.SceneSnapshot("sync-history-order-zone", "sync-history-order-scene")
	if err != nil {
		t.Fatalf("scene snapshot after second move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-history-order-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-history-order-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	history := r.StateSyncDecisionHistory("sync-history-order-player")
	if len(history) != 3 {
		t.Fatalf("expected history size 3, got %+v", history)
	}
	if history[0].Decision.Reason != rt.StateSyncReasonUpToDate {
		t.Fatalf("expected first history entry up_to_date, got %+v", history)
	}
	if history[1].Decision.Reason != rt.StateSyncReasonWindowHit {
		t.Fatalf("expected second history entry window_hit, got %+v", history)
	}
	if history[2].Decision.Reason != rt.StateSyncReasonForcedSnapshot {
		t.Fatalf("expected third history entry forced_snapshot, got %+v", history)
	}
	if !history[0].UpdatedAt.Before(history[2].UpdatedAt) && !history[0].UpdatedAt.Equal(history[2].UpdatedAt) {
		t.Fatalf("expected chronological history ordering, got %+v", history)
	}
}

func TestRuntimeStateSyncDecisionHistoryEvictsOldestWhenWindowExceeded(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	scene := world.NewScene("sync-history-evict-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-history-evict-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-history-evict-conn"), "sync-history-evict-player", "sync-history-evict-zone", "sync-history-evict-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-history-evict-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-history-evict-zone", "sync-history-evict-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-history-evict-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync: %v", err)
	}

	if err := r.MovePlayer("sync-history-evict-player", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latest, err = r.SceneSnapshot("sync-history-evict-zone", "sync-history-evict-scene")
	if err != nil {
		t.Fatalf("scene snapshot after second move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-history-evict-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-history-evict-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	history := r.StateSyncDecisionHistory("sync-history-evict-player")
	if len(history) != 2 {
		t.Fatalf("expected trimmed history size 2, got %+v", history)
	}
	if history[0].Decision.Reason != rt.StateSyncReasonWindowHit {
		t.Fatalf("expected oldest retained history entry window_hit, got %+v", history)
	}
	if history[1].Decision.Reason != rt.StateSyncReasonForcedSnapshot {
		t.Fatalf("expected newest retained history entry forced_snapshot, got %+v", history)
	}
}

func TestRuntimeStateSyncDecisionHealthSummaryAggregatesRecentWindow(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(3)

	scene := world.NewScene("sync-health-summary-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-health-summary-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-health-summary-conn"), "sync-health-summary-player", "sync-health-summary-zone", "sync-health-summary-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-health-summary-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-health-summary-zone", "sync-health-summary-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-health-summary-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync: %v", err)
	}

	if err := r.MovePlayer("sync-health-summary-player", 1, 0); err != nil {
		t.Fatalf("move player second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latest, err = r.SceneSnapshot("sync-health-summary-zone", "sync-health-summary-scene")
	if err != nil {
		t.Fatalf("scene snapshot after second move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-health-summary-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-health-summary-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	summary := r.StateSyncDecisionHealth("sync-health-summary-player")
	if summary.PlayerID != "sync-health-summary-player" || summary.WindowSize != 3 || summary.TotalDecisions != 3 {
		t.Fatalf("expected summary to carry player and window stats, got %+v", summary)
	}
	if summary.UpToDateCount != 1 || summary.WindowHitCount != 1 || summary.ForcedSnapshotCount != 1 {
		t.Fatalf("expected summary to count up_to_date/window_hit/forced_snapshot, got %+v", summary)
	}
	if summary.WindowMissCount != 0 || summary.SnapshotCount != 1 || summary.DowngradedCount != 1 {
		t.Fatalf("expected summary snapshot-related counts, got %+v", summary)
	}
	if summary.LatestDecision == nil || summary.LatestDecision.Decision.Reason != rt.StateSyncReasonForcedSnapshot {
		t.Fatalf("expected summary latest decision to be forced snapshot, got %+v", summary)
	}
}

func TestRuntimeStateSyncDecisionHealthSummaryIsStableForEmptyAndSingleHistory(t *testing.T) {
	r := rt.New()
	empty := r.StateSyncDecisionHealth("missing-player")
	if empty.PlayerID != "missing-player" || empty.TotalDecisions != 0 || empty.LatestDecision != nil {
		t.Fatalf("expected empty summary to stay readable, got %+v", empty)
	}

	scene := world.NewScene("sync-health-single-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-health-single-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-health-single-conn"), "sync-health-single-player", "sync-health-single-zone", "sync-health-single-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-health-single-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-health-single-zone", "sync-health-single-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-health-single-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync: %v", err)
	}

	summary := r.StateSyncDecisionHealth("sync-health-single-player")
	if summary.TotalDecisions != 1 || summary.UpToDateCount != 1 {
		t.Fatalf("expected single-history summary counts, got %+v", summary)
	}
	if summary.LatestDecision == nil || summary.LatestDecision.Decision.Reason != rt.StateSyncReasonUpToDate {
		t.Fatalf("expected single-history latest decision up_to_date, got %+v", summary)
	}
}

func TestRuntimeStateSyncSceneHealthSummaryAggregatesPlayersInScene(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	scene := world.NewScene("sync-scene-health-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-scene-health-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-scene-health-p1"), "sync-scene-health-player-1", "sync-scene-health-zone", "sync-scene-health-scene"); err != nil {
		t.Fatalf("connect player 1: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("sync-scene-health-p2"), "sync-scene-health-player-2", "sync-scene-health-zone", "sync-scene-health-scene"); err != nil {
		t.Fatalf("connect player 2: %v", err)
	}

	if err := r.MovePlayer("sync-scene-health-player-1", 1, 0); err != nil {
		t.Fatalf("move player 1: %v", err)
	}
	if err := r.MovePlayer("sync-scene-health-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-scene-health-zone", "sync-scene-health-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-scene-health-player-1", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 1 up-to-date state sync: %v", err)
	}

	if err := r.MovePlayer("sync-scene-health-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latest, err = r.SceneSnapshot("sync-scene-health-zone", "sync-scene-health-scene")
	if err != nil {
		t.Fatalf("scene snapshot after second move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-scene-health-player-2", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 2 replay state sync: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-scene-health-player-2"); err != nil {
		t.Fatalf("force player 2 snapshot correction: %v", err)
	}

	summary := r.StateSyncSceneHealth("sync-scene-health-zone", "sync-scene-health-scene")
	if summary.ZoneID != "sync-scene-health-zone" || summary.SceneID != "sync-scene-health-scene" {
		t.Fatalf("expected scene identity in summary, got %+v", summary)
	}
	if summary.PlayerCount != 2 || summary.PlayersWithHistory != 2 {
		t.Fatalf("expected player counts 2/2, got %+v", summary)
	}
	if summary.TotalDecisions != 3 {
		t.Fatalf("expected total decisions 3, got %+v", summary)
	}
	if summary.UpToDateCount != 1 || summary.WindowHitCount != 1 || summary.ForcedSnapshotCount != 1 {
		t.Fatalf("expected scene aggregate reason counts, got %+v", summary)
	}
	if summary.SnapshotCount != 1 || summary.DowngradedCount != 1 {
		t.Fatalf("expected scene snapshot/downgrade counts, got %+v", summary)
	}
}

func TestRuntimeStateSyncSceneHealthSummaryAggregatesReviveProtectionCorrections(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)

	scene := world.NewScene("sync-scene-health-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone := world.NewZone("sync-scene-health-revive-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-scene-health-revive-conn"), "sync-scene-health-revive-player", "sync-scene-health-revive-zone", "sync-scene-health-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-scene-health-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-scene-health-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-scene-health-revive-zone", "sync-scene-health-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-scene-health-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	summary := r.StateSyncSceneHealth("sync-scene-health-revive-zone", "sync-scene-health-revive-scene")
	if summary.ReviveProtectionCount != 1 {
		t.Fatalf("expected scene summary to aggregate revive protection corrections, got %+v", summary)
	}
}

func TestRuntimeStateSyncSceneHealthSummaryAggregatesSafeReviveActionLockCorrections(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)

	fieldScene := world.NewScene("sync-scene-health-safe-lock-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-scene-health-safe-lock-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-scene-health-safe-lock-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-scene-health-safe-lock-conn"), "sync-scene-health-safe-lock-player", "sync-scene-health-safe-lock-zone", "sync-scene-health-safe-lock-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-scene-health-safe-lock-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-scene-health-safe-lock-zone",
		SceneID: "sync-scene-health-safe-lock-safe",
		X:       6,
		Y:       4,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-scene-health-safe-lock-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-scene-health-safe-lock-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	summary := r.StateSyncSceneHealth("sync-scene-health-safe-lock-zone", "sync-scene-health-safe-lock-safe")
	if summary.SafeReviveActionLockCount != 1 || !summary.SafeReviveActionLockObserved {
		t.Fatalf("expected scene summary to aggregate safe revive action lock correction, got %+v", summary)
	}
}

func TestRuntimeStateSyncSceneHealthSummaryIsStableForEmptySceneAndPlayersWithoutHistory(t *testing.T) {
	r := rt.New()

	emptyScene := world.NewScene("sync-scene-empty-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-scene-empty-zone")
	zone.AddScene(emptyScene)
	waitingScene := world.NewScene("sync-scene-no-history-scene", 10*time.Millisecond)
	zone.AddScene(waitingScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := emptyScene.Start(ctx); err != nil {
		t.Fatalf("start empty scene: %v", err)
	}
	if err := waitingScene.Start(ctx); err != nil {
		t.Fatalf("start waiting scene: %v", err)
	}

	emptySummary := r.StateSyncSceneHealth("sync-scene-empty-zone", "sync-scene-empty-scene")
	if emptySummary.PlayerCount != 0 || emptySummary.PlayersWithHistory != 0 || emptySummary.TotalDecisions != 0 {
		t.Fatalf("expected empty scene summary to stay readable, got %+v", emptySummary)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-scene-no-history-conn"), "sync-scene-no-history-player", "sync-scene-empty-zone", "sync-scene-no-history-scene"); err != nil {
		t.Fatalf("connect no-history player: %v", err)
	}

	waitingSummary := r.StateSyncSceneHealth("sync-scene-empty-zone", "sync-scene-no-history-scene")
	if waitingSummary.PlayerCount != 1 || waitingSummary.PlayersWithHistory != 0 || waitingSummary.TotalDecisions != 0 {
		t.Fatalf("expected no-history scene summary to stay readable, got %+v", waitingSummary)
	}
}

func TestRuntimeStateSyncZoneHealthSummaryAggregatesScenesInZone(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zone := world.NewZone("sync-zone-health-zone")
	sceneA := world.NewScene("sync-zone-health-scene-a", 10*time.Millisecond)
	sceneB := world.NewScene("sync-zone-health-scene-b", 10*time.Millisecond)
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, scene := range []*world.Scene{sceneA, sceneB} {
		if err := scene.Start(ctx); err != nil {
			t.Fatalf("start scene: %v", err)
		}
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-zone-health-p1"), "sync-zone-health-player-1", "sync-zone-health-zone", "sync-zone-health-scene-a"); err != nil {
		t.Fatalf("connect player 1: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("sync-zone-health-p2"), "sync-zone-health-player-2", "sync-zone-health-zone", "sync-zone-health-scene-b"); err != nil {
		t.Fatalf("connect player 2: %v", err)
	}

	if err := r.MovePlayer("sync-zone-health-player-1", 1, 0); err != nil {
		t.Fatalf("move player 1: %v", err)
	}
	if err := r.MovePlayer("sync-zone-health-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latestA, err := r.SceneSnapshot("sync-zone-health-zone", "sync-zone-health-scene-a")
	if err != nil {
		t.Fatalf("scene a snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-zone-health-player-1", latestA.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 1 up-to-date state sync: %v", err)
	}

	if err := r.MovePlayer("sync-zone-health-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latestB, err := r.SceneSnapshot("sync-zone-health-zone", "sync-zone-health-scene-b")
	if err != nil {
		t.Fatalf("scene b snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-zone-health-player-2", latestB.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 2 replay state sync: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-zone-health-player-2"); err != nil {
		t.Fatalf("force player 2 snapshot correction: %v", err)
	}

	summary := r.StateSyncZoneHealth("sync-zone-health-zone")
	if summary.ZoneID != "sync-zone-health-zone" {
		t.Fatalf("expected zone identity in summary, got %+v", summary)
	}
	if summary.SceneCount != 2 || summary.ScenesWithHistory != 2 {
		t.Fatalf("expected scene counts 2/2, got %+v", summary)
	}
	if summary.PlayerCount != 2 || summary.PlayersWithHistory != 2 {
		t.Fatalf("expected player counts 2/2, got %+v", summary)
	}
	if summary.TotalDecisions != 3 {
		t.Fatalf("expected total decisions 3, got %+v", summary)
	}
	if summary.UpToDateCount != 1 || summary.WindowHitCount != 1 || summary.ForcedSnapshotCount != 1 {
		t.Fatalf("expected zone aggregate reason counts, got %+v", summary)
	}
	if summary.SnapshotCount != 1 || summary.DowngradedCount != 1 {
		t.Fatalf("expected zone snapshot/downgrade counts, got %+v", summary)
	}
}

func TestRuntimeStateSyncZoneHealthSummaryAggregatesReviveProtectionCorrections(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)

	zone := world.NewZone("sync-zone-health-revive-zone")
	scene := world.NewScene("sync-zone-health-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-zone-health-revive-conn"), "sync-zone-health-revive-player", "sync-zone-health-revive-zone", "sync-zone-health-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-zone-health-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-zone-health-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-zone-health-revive-zone", "sync-zone-health-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-zone-health-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	summary := r.StateSyncZoneHealth("sync-zone-health-revive-zone")
	if summary.ReviveProtectionCount != 1 {
		t.Fatalf("expected zone summary to aggregate revive protection corrections, got %+v", summary)
	}
}

func TestRuntimeStateSyncZoneHealthSummaryIsStableForEmptyZoneAndScenesWithoutHistory(t *testing.T) {
	r := rt.New()

	emptyZone := world.NewZone("sync-zone-empty-zone")
	emptyScene := world.NewScene("sync-zone-empty-scene", 10*time.Millisecond)
	emptyZone.AddScene(emptyScene)
	waitingZone := world.NewZone("sync-zone-waiting-zone")
	waitingScene := world.NewScene("sync-zone-waiting-scene", 10*time.Millisecond)
	waitingZone.AddScene(waitingScene)
	r.World().AddZone(emptyZone)
	r.World().AddZone(waitingZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := emptyScene.Start(ctx); err != nil {
		t.Fatalf("start empty scene: %v", err)
	}
	if err := waitingScene.Start(ctx); err != nil {
		t.Fatalf("start waiting scene: %v", err)
	}

	emptySummary := r.StateSyncZoneHealth("sync-zone-empty-zone")
	if emptySummary.SceneCount != 1 || emptySummary.ScenesWithHistory != 0 || emptySummary.TotalDecisions != 0 {
		t.Fatalf("expected empty zone summary to stay readable, got %+v", emptySummary)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-zone-waiting-conn"), "sync-zone-waiting-player", "sync-zone-waiting-zone", "sync-zone-waiting-scene"); err != nil {
		t.Fatalf("connect waiting player: %v", err)
	}

	waitingSummary := r.StateSyncZoneHealth("sync-zone-waiting-zone")
	if waitingSummary.SceneCount != 1 || waitingSummary.PlayerCount != 1 || waitingSummary.ScenesWithHistory != 0 || waitingSummary.TotalDecisions != 0 {
		t.Fatalf("expected waiting zone summary to stay readable, got %+v", waitingSummary)
	}
}

func TestRuntimeStateSyncWorldHealthSummaryAggregatesZonesInWorld(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zoneA := world.NewZone("sync-world-health-zone-a")
	sceneA := world.NewScene("sync-world-health-scene-a", 10*time.Millisecond)
	zoneA.AddScene(sceneA)
	zoneB := world.NewZone("sync-world-health-zone-b")
	sceneB := world.NewScene("sync-world-health-scene-b", 10*time.Millisecond)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, scene := range []*world.Scene{sceneA, sceneB} {
		if err := scene.Start(ctx); err != nil {
			t.Fatalf("start scene: %v", err)
		}
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-world-health-p1"), "sync-world-health-player-1", "sync-world-health-zone-a", "sync-world-health-scene-a"); err != nil {
		t.Fatalf("connect player 1: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("sync-world-health-p2"), "sync-world-health-player-2", "sync-world-health-zone-b", "sync-world-health-scene-b"); err != nil {
		t.Fatalf("connect player 2: %v", err)
	}

	if err := r.MovePlayer("sync-world-health-player-1", 1, 0); err != nil {
		t.Fatalf("move player 1: %v", err)
	}
	if err := r.MovePlayer("sync-world-health-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latestA, err := r.SceneSnapshot("sync-world-health-zone-a", "sync-world-health-scene-a")
	if err != nil {
		t.Fatalf("scene a snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-world-health-player-1", latestA.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 1 up-to-date state sync: %v", err)
	}

	if err := r.MovePlayer("sync-world-health-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latestB, err := r.SceneSnapshot("sync-world-health-zone-b", "sync-world-health-scene-b")
	if err != nil {
		t.Fatalf("scene b snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-world-health-player-2", latestB.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 2 replay state sync: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-world-health-player-2"); err != nil {
		t.Fatalf("force player 2 snapshot correction: %v", err)
	}

	summary := r.StateSyncWorldHealth()
	if summary.ZoneCount != 2 || summary.ZonesWithHistory != 2 {
		t.Fatalf("expected zone counts 2/2, got %+v", summary)
	}
	if summary.SceneCount != 2 || summary.ScenesWithHistory != 2 {
		t.Fatalf("expected scene counts 2/2, got %+v", summary)
	}
	if summary.PlayerCount != 2 || summary.PlayersWithHistory != 2 {
		t.Fatalf("expected player counts 2/2, got %+v", summary)
	}
	if summary.TotalDecisions != 3 {
		t.Fatalf("expected total decisions 3, got %+v", summary)
	}
	if summary.UpToDateCount != 1 || summary.WindowHitCount != 1 || summary.ForcedSnapshotCount != 1 {
		t.Fatalf("expected world aggregate reason counts, got %+v", summary)
	}
	if summary.SnapshotCount != 1 || summary.DowngradedCount != 1 {
		t.Fatalf("expected world snapshot/downgrade counts, got %+v", summary)
	}
}

func TestRuntimeStateSyncWorldHealthSummaryAggregatesReviveProtectionCorrections(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)

	zone := world.NewZone("sync-world-health-revive-zone")
	scene := world.NewScene("sync-world-health-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-world-health-revive-conn"), "sync-world-health-revive-player", "sync-world-health-revive-zone", "sync-world-health-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-world-health-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-world-health-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-world-health-revive-zone", "sync-world-health-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-world-health-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	summary := r.StateSyncWorldHealth()
	if summary.ReviveProtectionCount != 1 {
		t.Fatalf("expected world summary to aggregate revive protection corrections, got %+v", summary)
	}
}

func TestRuntimeStateSyncWorldHealthSummaryAggregatesSafeReviveActionLockCorrections(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)

	fieldScene := world.NewScene("sync-world-health-safe-lock-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-world-health-safe-lock-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-world-health-safe-lock-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-world-health-safe-lock-conn"), "sync-world-health-safe-lock-player", "sync-world-health-safe-lock-zone", "sync-world-health-safe-lock-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-world-health-safe-lock-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-world-health-safe-lock-zone",
		SceneID: "sync-world-health-safe-lock-safe",
		X:       8,
		Y:       2,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-world-health-safe-lock-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-world-health-safe-lock-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	summary := r.StateSyncWorldHealth()
	if summary.SafeReviveActionLockCount != 1 || !summary.SafeReviveActionLockObserved {
		t.Fatalf("expected world summary to aggregate safe revive action lock correction, got %+v", summary)
	}
}

func TestRuntimeStateSyncWorldHealthSummaryIsStableForEmptyWorldAndZonesWithoutHistory(t *testing.T) {
	r := rt.New()

	emptySummary := r.StateSyncWorldHealth()
	if emptySummary.ZoneCount != 0 || emptySummary.ZonesWithHistory != 0 || emptySummary.TotalDecisions != 0 {
		t.Fatalf("expected empty world summary to stay readable, got %+v", emptySummary)
	}

	waitingZone := world.NewZone("sync-world-waiting-zone")
	waitingScene := world.NewScene("sync-world-waiting-scene", 10*time.Millisecond)
	waitingZone.AddScene(waitingScene)
	r.World().AddZone(waitingZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := waitingScene.Start(ctx); err != nil {
		t.Fatalf("start waiting scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-world-waiting-conn"), "sync-world-waiting-player", "sync-world-waiting-zone", "sync-world-waiting-scene"); err != nil {
		t.Fatalf("connect waiting player: %v", err)
	}

	waitingSummary := r.StateSyncWorldHealth()
	if waitingSummary.ZoneCount != 1 || waitingSummary.SceneCount != 1 || waitingSummary.PlayerCount != 1 || waitingSummary.ZonesWithHistory != 0 || waitingSummary.TotalDecisions != 0 {
		t.Fatalf("expected waiting world summary to stay readable, got %+v", waitingSummary)
	}
}

func TestRuntimeStateSyncDecisionHealthAssignsRiskLevelAndTags(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	scene := world.NewScene("sync-risk-scene", 10*time.Millisecond)
	zone := world.NewZone("sync-risk-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-risk-conn"), "sync-risk-player", "sync-risk-zone", "sync-risk-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-risk-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-risk-zone", "sync-risk-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-risk-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	summary := r.StateSyncDecisionHealth("sync-risk-player")
	if summary.RiskLevel != rt.StateSyncHealthRiskCritical {
		t.Fatalf("expected critical risk level, got %+v", summary)
	}
	if !containsString(summary.RiskTags, "forced_snapshot") || !containsString(summary.RiskTags, "downgrade") {
		t.Fatalf("expected forced_snapshot and downgrade tags, got %+v", summary)
	}
}

func TestRuntimeStateSyncDecisionHealthDefaultsToNormalRiskForEmptyHistory(t *testing.T) {
	r := rt.New()

	summary := r.StateSyncDecisionHealth("missing-player")
	if summary.RiskLevel != rt.StateSyncHealthRiskNormal {
		t.Fatalf("expected empty history default risk normal, got %+v", summary)
	}
	if len(summary.RiskTags) != 0 {
		t.Fatalf("expected empty history to have no risk tags, got %+v", summary)
	}
}

func TestRuntimeStateSyncHealthHotspotsSortsByRiskAndStrength(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zoneA := world.NewZone("sync-hotspot-zone-a")
	sceneA := world.NewScene("sync-hotspot-scene-a", 10*time.Millisecond)
	zoneA.AddScene(sceneA)
	zoneB := world.NewZone("sync-hotspot-zone-b")
	sceneB := world.NewScene("sync-hotspot-scene-b", 10*time.Millisecond)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, scene := range []*world.Scene{sceneA, sceneB} {
		if err := scene.Start(ctx); err != nil {
			t.Fatalf("start scene: %v", err)
		}
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-p1"), "sync-hotspot-player-1", "sync-hotspot-zone-a", "sync-hotspot-scene-a"); err != nil {
		t.Fatalf("connect player 1: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-p2"), "sync-hotspot-player-2", "sync-hotspot-zone-b", "sync-hotspot-scene-b"); err != nil {
		t.Fatalf("connect player 2: %v", err)
	}

	if err := r.MovePlayer("sync-hotspot-player-1", 1, 0); err != nil {
		t.Fatalf("move player 1: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latestA, err := r.SceneSnapshot("sync-hotspot-zone-a", "sync-hotspot-scene-a")
	if err != nil {
		t.Fatalf("scene a snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-player-1", latestA.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm player 1 forced snapshot state sync: %v", err)
	}

	if err := r.MovePlayer("sync-hotspot-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2 second time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	latestB, err := r.SceneSnapshot("sync-hotspot-zone-b", "sync-hotspot-scene-b")
	if err != nil {
		t.Fatalf("scene b snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-player-2", latestB.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 2 replay state sync: %v", err)
	}

	hotspots := r.StateSyncHealthHotspots(6)
	if len(hotspots) != 6 {
		t.Fatalf("expected six hotspots (player/scene/zone x 2), got %+v", hotspots)
	}
	if hotspots[0].RiskLevel != rt.StateSyncHealthRiskCritical || hotspots[0].Scope != rt.StateSyncHealthScopePlayer || hotspots[0].PlayerID != "sync-hotspot-player-1" {
		t.Fatalf("expected first hotspot to be critical player, got %+v", hotspots[0])
	}
	if hotspots[1].RiskLevel != rt.StateSyncHealthRiskCritical || hotspots[1].Scope != rt.StateSyncHealthScopeScene || hotspots[1].SceneID != "sync-hotspot-scene-a" {
		t.Fatalf("expected second hotspot to be critical scene, got %+v", hotspots[1])
	}
	if hotspots[2].RiskLevel != rt.StateSyncHealthRiskCritical || hotspots[2].Scope != rt.StateSyncHealthScopeZone || hotspots[2].ZoneID != "sync-hotspot-zone-a" {
		t.Fatalf("expected third hotspot to be critical zone, got %+v", hotspots[2])
	}
	if hotspots[3].RiskLevel != rt.StateSyncHealthRiskAttention {
		t.Fatalf("expected remaining hotspots to start with attention entries, got %+v", hotspots)
	}
}

func TestRuntimeStateSyncHealthHotspotsReturnsEmptyWhenNoRiskData(t *testing.T) {
	r := rt.New()
	hotspots := r.StateSyncHealthHotspots(10)
	if len(hotspots) != 0 {
		t.Fatalf("expected no hotspots for empty runtime, got %+v", hotspots)
	}
}

func TestRuntimeStateSyncHealthHotspotsByScopeFiltersResults(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zone := world.NewZone("sync-hotspot-filter-zone")
	scene := world.NewScene("sync-hotspot-filter-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-filter-p1"), "sync-hotspot-filter-player", "sync-hotspot-filter-zone", "sync-hotspot-filter-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-filter-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-hotspot-filter-zone", "sync-hotspot-filter-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-filter-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	sceneHotspots := r.StateSyncHealthHotspotsByScope(rt.StateSyncHealthScopeScene, 10)
	if len(sceneHotspots) != 1 {
		t.Fatalf("expected one scene hotspot, got %+v", sceneHotspots)
	}
	if sceneHotspots[0].Scope != rt.StateSyncHealthScopeScene || sceneHotspots[0].SceneID != "sync-hotspot-filter-scene" {
		t.Fatalf("expected scene-scoped hotspot, got %+v", sceneHotspots[0])
	}
}

func TestRuntimeStateSyncSceneHotspotCarriesReviveProtectionCount(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)

	zone := world.NewZone("sync-hotspot-scene-revive-zone")
	scene := world.NewScene("sync-hotspot-scene-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-scene-revive-conn"), "sync-hotspot-scene-revive-player", "sync-hotspot-scene-revive-zone", "sync-hotspot-scene-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-hotspot-scene-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-scene-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-hotspot-scene-revive-zone", "sync-hotspot-scene-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-scene-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	hotspots := r.StateSyncHealthHotspotsByScope(rt.StateSyncHealthScopeScene, 10)
	if len(hotspots) != 1 {
		t.Fatalf("expected one scene hotspot, got %+v", hotspots)
	}
	if hotspots[0].ReviveProtectionCount != 1 {
		t.Fatalf("expected scene hotspot to carry revive protection count, got %+v", hotspots[0])
	}
}

func TestRuntimeStateSyncZoneHotspotCarriesReviveProtectionCount(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)

	zone := world.NewZone("sync-hotspot-zone-revive-zone")
	scene := world.NewScene("sync-hotspot-zone-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-zone-revive-conn"), "sync-hotspot-zone-revive-player", "sync-hotspot-zone-revive-zone", "sync-hotspot-zone-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-hotspot-zone-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-zone-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-hotspot-zone-revive-zone", "sync-hotspot-zone-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-zone-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	hotspots := r.StateSyncHealthHotspotsByScope(rt.StateSyncHealthScopeZone, 10)
	if len(hotspots) != 1 {
		t.Fatalf("expected one zone hotspot, got %+v", hotspots)
	}
	if hotspots[0].ReviveProtectionCount != 1 {
		t.Fatalf("expected zone hotspot to carry revive protection count, got %+v", hotspots[0])
	}
}

func TestRuntimeStateSyncSceneHotspotClearsLatestReviveProtectionObservationAfterExpiry(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)

	zone := world.NewZone("sync-hotspot-scene-expire-zone")
	scene := world.NewScene("sync-hotspot-scene-expire-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-scene-expire-conn"), "sync-hotspot-scene-expire-player", "sync-hotspot-scene-expire-zone", "sync-hotspot-scene-expire-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-hotspot-scene-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-scene-expire-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-hotspot-scene-expire-zone", "sync-hotspot-scene-expire-scene")
	if err != nil {
		t.Fatalf("scene snapshot before expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-scene-expire-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	time.Sleep(120 * time.Millisecond)
	if err := r.MovePlayer("sync-hotspot-scene-expire-player", 1, 0); err != nil {
		t.Fatalf("move player after expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-hotspot-scene-expire-zone", "sync-hotspot-scene-expire-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-scene-expire-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	hotspots := r.StateSyncHealthHotspotsByScope(rt.StateSyncHealthScopeScene, 10)
	if len(hotspots) != 1 {
		t.Fatalf("expected one scene hotspot, got %+v", hotspots)
	}
	if hotspots[0].ReviveProtectionCount != 1 || hotspots[0].ReviveProtectionObserved {
		t.Fatalf("expected scene hotspot to keep history count but clear latest revive protection observation, got %+v", hotspots[0])
	}
}

func TestRuntimeStateSyncSceneHotspotClearsLatestSafeReviveActionLockObservationAfterExpiry(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(70 * time.Millisecond)

	fieldScene := world.NewScene("sync-hotspot-scene-safe-lock-expire-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-hotspot-scene-safe-lock-expire-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-hotspot-scene-safe-lock-expire-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-scene-safe-lock-expire-conn"), "sync-hotspot-scene-safe-lock-expire-player", "sync-hotspot-scene-safe-lock-expire-zone", "sync-hotspot-scene-safe-lock-expire-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-hotspot-scene-safe-lock-expire-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-hotspot-scene-safe-lock-expire-zone",
		SceneID: "sync-hotspot-scene-safe-lock-expire-safe",
		X:       7,
		Y:       7,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-hotspot-scene-safe-lock-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-hotspot-scene-safe-lock-expire-player"); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	time.Sleep(110 * time.Millisecond)
	if _, err := r.ForceStateSyncCorrectionDetailed("sync-hotspot-scene-safe-lock-expire-player"); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	hotspots := r.StateSyncHealthHotspotsByScope(rt.StateSyncHealthScopeScene, 10)
	if len(hotspots) != 1 {
		t.Fatalf("expected one scene hotspot, got %+v", hotspots)
	}
	if hotspots[0].SafeReviveActionLockCount != 1 || hotspots[0].SafeReviveActionLockObserved {
		t.Fatalf("expected scene hotspot to keep history count but clear latest safe revive action lock observation, got %+v", hotspots[0])
	}
}

func TestRuntimeStateSyncZoneHotspotClearsLatestReviveProtectionObservationAfterExpiry(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)

	zone := world.NewZone("sync-hotspot-zone-expire-zone")
	scene := world.NewScene("sync-hotspot-zone-expire-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-zone-expire-conn"), "sync-hotspot-zone-expire-player", "sync-hotspot-zone-expire-zone", "sync-hotspot-zone-expire-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-hotspot-zone-expire-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-zone-expire-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-hotspot-zone-expire-zone", "sync-hotspot-zone-expire-scene")
	if err != nil {
		t.Fatalf("scene snapshot before expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-zone-expire-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	time.Sleep(120 * time.Millisecond)
	if err := r.MovePlayer("sync-hotspot-zone-expire-player", 1, 0); err != nil {
		t.Fatalf("move player after expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-hotspot-zone-expire-zone", "sync-hotspot-zone-expire-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-zone-expire-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	hotspots := r.StateSyncHealthHotspotsByScope(rt.StateSyncHealthScopeZone, 10)
	if len(hotspots) != 1 {
		t.Fatalf("expected one zone hotspot, got %+v", hotspots)
	}
	if hotspots[0].ReviveProtectionCount != 1 || hotspots[0].ReviveProtectionObserved {
		t.Fatalf("expected zone hotspot to keep history count but clear latest revive protection observation, got %+v", hotspots[0])
	}
}

func TestRuntimeStateSyncHealthHotspotsByScopeHonorsLimit(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zoneA := world.NewZone("sync-hotspot-limit-zone-a")
	sceneA := world.NewScene("sync-hotspot-limit-scene-a", 10*time.Millisecond)
	zoneA.AddScene(sceneA)
	zoneB := world.NewZone("sync-hotspot-limit-zone-b")
	sceneB := world.NewScene("sync-hotspot-limit-scene-b", 10*time.Millisecond)
	zoneB.AddScene(sceneB)
	r.World().AddZone(zoneA)
	r.World().AddZone(zoneB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, scene := range []*world.Scene{sceneA, sceneB} {
		if err := scene.Start(ctx); err != nil {
			t.Fatalf("start scene: %v", err)
		}
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-limit-p1"), "sync-hotspot-limit-player-1", "sync-hotspot-limit-zone-a", "sync-hotspot-limit-scene-a"); err != nil {
		t.Fatalf("connect player 1: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("sync-hotspot-limit-p2"), "sync-hotspot-limit-player-2", "sync-hotspot-limit-zone-b", "sync-hotspot-limit-scene-b"); err != nil {
		t.Fatalf("connect player 2: %v", err)
	}

	if err := r.MovePlayer("sync-hotspot-limit-player-1", 1, 0); err != nil {
		t.Fatalf("move player 1: %v", err)
	}
	if err := r.MovePlayer("sync-hotspot-limit-player-2", 1, 0); err != nil {
		t.Fatalf("move player 2: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latestA, err := r.SceneSnapshot("sync-hotspot-limit-zone-a", "sync-hotspot-limit-scene-a")
	if err != nil {
		t.Fatalf("scene a snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-limit-player-1", latestA.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm player 1 forced snapshot state sync: %v", err)
	}

	latestB, err := r.SceneSnapshot("sync-hotspot-limit-zone-b", "sync-hotspot-limit-scene-b")
	if err != nil {
		t.Fatalf("scene b snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-hotspot-limit-player-2", latestB.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm player 2 replay state sync: %v", err)
	}

	hotspots := r.StateSyncHealthHotspotsByScope("", 2)
	if len(hotspots) != 2 {
		t.Fatalf("expected hotspot limit 2, got %+v", hotspots)
	}
}

func TestRuntimeExportStateSyncHealthSnapshotReturnsStableStructuredSnapshot(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zone := world.NewZone("sync-snapshot-zone")
	scene := world.NewScene("sync-snapshot-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-snapshot-p1"), "sync-snapshot-player", "sync-snapshot-zone", "sync-snapshot-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-snapshot-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-snapshot-zone", "sync-snapshot-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-snapshot-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	snapshot := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeScene, 2)
	if snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected generated time in snapshot, got %+v", snapshot)
	}
	if snapshot.Scope != rt.StateSyncHealthScopeScene || snapshot.Limit != 2 {
		t.Fatalf("expected exported snapshot scope/limit, got %+v", snapshot)
	}
	if snapshot.World.ZoneCount != 1 || snapshot.World.TotalDecisions != 1 {
		t.Fatalf("expected world summary in snapshot, got %+v", snapshot)
	}
	if len(snapshot.Hotspots) != 1 {
		t.Fatalf("expected one scene-scoped hotspot in snapshot, got %+v", snapshot)
	}
	if snapshot.Hotspots[0].Scope != rt.StateSyncHealthScopeScene || snapshot.Hotspots[0].SceneID != "sync-snapshot-scene" {
		t.Fatalf("expected scene hotspot in exported snapshot, got %+v", snapshot.Hotspots[0])
	}
}

func TestRuntimeExportStateSyncHealthSnapshotPlayerHotspotObservesAndClearsReviveProtection(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)
	r.SetStateSyncDecisionHistorySize(2)

	zone := world.NewZone("sync-snapshot-revive-zone")
	scene := world.NewScene("sync-snapshot-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("sync-snapshot-revive-conn")
	targetActor, err := r.ConnectPlayer(conn, "sync-snapshot-revive-player", "sync-snapshot-revive-zone", "sync-snapshot-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-snapshot-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-snapshot-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-snapshot-revive-zone", "sync-snapshot-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-snapshot-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	beforeExpiry := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopePlayer, 2)
	if len(beforeExpiry.Hotspots) != 1 || !beforeExpiry.Hotspots[0].ReviveProtectionObserved || beforeExpiry.Hotspots[0].ReviveProtectionCount == 0 {
		t.Fatalf("expected player hotspot to observe revive protection before expiry, got %+v", beforeExpiry.Hotspots)
	}

	time.Sleep(110 * time.Millisecond)
	latest, err = r.SceneSnapshot("sync-snapshot-revive-zone", "sync-snapshot-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-snapshot-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	afterExpiry := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopePlayer, 2)
	if len(afterExpiry.Hotspots) != 1 {
		t.Fatalf("expected one player hotspot after expiry, got %+v", afterExpiry.Hotspots)
	}
	if afterExpiry.Hotspots[0].ReviveProtectionObserved {
		t.Fatalf("expected player hotspot latest state to clear revive protection after expiry, got %+v", afterExpiry.Hotspots[0])
	}
	if afterExpiry.Hotspots[0].ReviveProtectionCount != 1 {
		t.Fatalf("expected hotspot to keep historical count but not latest observation after expiry, got %+v", afterExpiry.Hotspots[0])
	}
}

func TestRuntimeExportStateSyncHealthSnapshotReturnsStableEmptyStructure(t *testing.T) {
	r := rt.New()

	snapshot := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 5)
	if snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected generated time in empty snapshot, got %+v", snapshot)
	}
	if snapshot.Scope != rt.StateSyncHealthScopeZone || snapshot.Limit != 5 {
		t.Fatalf("expected exported snapshot scope/limit, got %+v", snapshot)
	}
	if snapshot.World.ZoneCount != 0 || snapshot.World.TotalDecisions != 0 {
		t.Fatalf("expected empty world summary in snapshot, got %+v", snapshot)
	}
	if len(snapshot.Hotspots) != 0 {
		t.Fatalf("expected empty hotspot list in snapshot, got %+v", snapshot)
	}
}

func TestRuntimeExportStateSyncHealthSnapshotPresetReturnsDifferentThemes(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zone := world.NewZone("sync-preset-zone")
	scene := world.NewScene("sync-preset-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-preset-p1"), "sync-preset-player", "sync-preset-zone", "sync-preset-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-preset-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-preset-zone", "sync-preset-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-preset-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	playerSnapshot := exporter.ExportStateSyncHealthSnapshotPreset("players")
	if preset := runtimeStateSyncSnapshotPreset(t, playerSnapshot); preset != "players" {
		t.Fatalf("expected players preset tag, got %q", preset)
	}
	if playerSnapshot.Scope != rt.StateSyncHealthScopePlayer {
		t.Fatalf("expected players preset to use player scope, got %+v", playerSnapshot)
	}
	if len(playerSnapshot.Hotspots) != 1 || playerSnapshot.Hotspots[0].Scope != rt.StateSyncHealthScopePlayer {
		t.Fatalf("expected player-scoped hotspots for players preset, got %+v", playerSnapshot.Hotspots)
	}

	sceneSnapshot := exporter.ExportStateSyncHealthSnapshotPreset("scenes")
	if preset := runtimeStateSyncSnapshotPreset(t, sceneSnapshot); preset != "scenes" {
		t.Fatalf("expected scenes preset tag, got %q", preset)
	}
	if sceneSnapshot.Scope != rt.StateSyncHealthScopeScene {
		t.Fatalf("expected scenes preset to use scene scope, got %+v", sceneSnapshot)
	}
	if len(sceneSnapshot.Hotspots) != 1 || sceneSnapshot.Hotspots[0].Scope != rt.StateSyncHealthScopeScene {
		t.Fatalf("expected scene-scoped hotspots for scenes preset, got %+v", sceneSnapshot.Hotspots)
	}

	criticalSnapshot := exporter.ExportStateSyncHealthSnapshotPreset("critical")
	if preset := runtimeStateSyncSnapshotPreset(t, criticalSnapshot); preset != "critical" {
		t.Fatalf("expected critical preset tag, got %q", preset)
	}
	if len(criticalSnapshot.Hotspots) == 0 {
		t.Fatalf("expected critical preset to return critical hotspots, got %+v", criticalSnapshot)
	}
	for _, hotspot := range criticalSnapshot.Hotspots {
		if hotspot.RiskLevel != rt.StateSyncHealthRiskCritical {
			t.Fatalf("expected critical preset to keep only critical hotspots, got %+v", criticalSnapshot.Hotspots)
		}
	}
}

func TestRuntimeExportStateSyncHealthSnapshotPresetDefaultsForUnknownTheme(t *testing.T) {
	r := rt.New()

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	emptySnapshot := exporter.ExportStateSyncHealthSnapshotPreset("")
	unknownSnapshot := exporter.ExportStateSyncHealthSnapshotPreset("mystery")

	if preset := runtimeStateSyncSnapshotPreset(t, emptySnapshot); preset != "default" {
		t.Fatalf("expected empty preset to normalize to default, got %q", preset)
	}
	if preset := runtimeStateSyncSnapshotPreset(t, unknownSnapshot); preset != "default" {
		t.Fatalf("expected unknown preset to normalize to default, got %q", preset)
	}
	if emptySnapshot.Scope != rt.StateSyncHealthScopeScene || unknownSnapshot.Scope != rt.StateSyncHealthScopeScene {
		t.Fatalf("expected default preset to use scene scope, got empty=%+v unknown=%+v", emptySnapshot, unknownSnapshot)
	}
	if emptySnapshot.Limit != unknownSnapshot.Limit || emptySnapshot.Limit == 0 {
		t.Fatalf("expected stable default limit, got empty=%d unknown=%d", emptySnapshot.Limit, unknownSnapshot.Limit)
	}
	if len(emptySnapshot.Hotspots) != 0 || len(unknownSnapshot.Hotspots) != 0 {
		t.Fatalf("expected stable empty hotspot list for default preset without data, got empty=%+v unknown=%+v", emptySnapshot.Hotspots, unknownSnapshot.Hotspots)
	}
}

func TestRuntimeExportStateSyncHealthSnapshotPresetKeepsVersionConsistentBetweenDefaultAndEmptyPreset(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	beforeDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	beforeEmpty := exporter.ExportStateSyncHealthSnapshotPreset("")
	if beforeDefault.Version != beforeEmpty.Version {
		t.Fatalf("expected default and empty preset to keep same snapshot version before changes, got default=%q empty=%q", beforeDefault.Version, beforeEmpty.Version)
	}

	zone := world.NewZone("sync-version-default-empty-zone")
	scene := world.NewScene("sync-version-default-empty-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-version-default-empty-conn"), "sync-version-default-empty-player", "sync-version-default-empty-zone", "sync-version-default-empty-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-version-default-empty-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-version-default-empty-zone", "sync-version-default-empty-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-version-default-empty-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	afterEmpty := exporter.ExportStateSyncHealthSnapshotPreset("")
	if afterDefault.Version != afterEmpty.Version {
		t.Fatalf("expected default and empty preset to keep same snapshot version after changes, got default=%q empty=%q", afterDefault.Version, afterEmpty.Version)
	}
}

func TestRuntimeExportStateSyncHealthSnapshotPresetKeepsVersionConsistentBetweenDefaultAndUnknownPreset(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	beforeDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	beforeUnknown := exporter.ExportStateSyncHealthSnapshotPreset("mystery")
	if beforeDefault.Version != beforeUnknown.Version {
		t.Fatalf("expected default and unknown preset to keep same snapshot version before changes, got default=%q unknown=%q", beforeDefault.Version, beforeUnknown.Version)
	}

	zone := world.NewZone("sync-version-default-unknown-zone")
	scene := world.NewScene("sync-version-default-unknown-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-version-default-unknown-conn"), "sync-version-default-unknown-player", "sync-version-default-unknown-zone", "sync-version-default-unknown-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-version-default-unknown-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-version-default-unknown-zone", "sync-version-default-unknown-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-version-default-unknown-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	afterUnknown := exporter.ExportStateSyncHealthSnapshotPreset("mystery")
	if afterDefault.Version != afterUnknown.Version {
		t.Fatalf("expected default and unknown preset to keep same snapshot version after changes, got default=%q unknown=%q", afterDefault.Version, afterUnknown.Version)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsKeepsWorldRiskConclusionConsistentBetweenDefaultAndEmptyPreset(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	beforeDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	beforeEmpty := exporter.ExportStateSyncHealthSnapshotPreset("")

	zone := world.NewZone("sync-diff-world-default-empty-zone")
	scene := world.NewScene("sync-diff-world-default-empty-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-default-empty-conn"), "sync-diff-world-default-empty-player", "sync-diff-world-default-empty-zone", "sync-diff-world-default-empty-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-default-empty-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-default-empty-zone", "sync-diff-world-default-empty-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-default-empty-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	afterEmpty := exporter.ExportStateSyncHealthSnapshotPreset("")

	defaultComparison := r.CompareStateSyncHealthSnapshots(beforeDefault, afterDefault)
	emptyComparison := r.CompareStateSyncHealthSnapshots(beforeEmpty, afterEmpty)
	if defaultComparison.WorldRiskConclusion != emptyComparison.WorldRiskConclusion {
		t.Fatalf("expected default and empty preset to keep same world risk conclusion, got default=%+v empty=%+v", defaultComparison, emptyComparison)
	}
	if emptyComparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected empty preset normalization to keep upgraded world risk conclusion, got %+v", emptyComparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsKeepsWorldRiskConclusionConsistentBetweenDefaultAndUnknownPreset(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	beforeDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	beforeUnknown := exporter.ExportStateSyncHealthSnapshotPreset("mystery")

	zone := world.NewZone("sync-diff-world-default-unknown-zone")
	scene := world.NewScene("sync-diff-world-default-unknown-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-default-unknown-conn"), "sync-diff-world-default-unknown-player", "sync-diff-world-default-unknown-zone", "sync-diff-world-default-unknown-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-default-unknown-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-default-unknown-zone", "sync-diff-world-default-unknown-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-default-unknown-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	afterUnknown := exporter.ExportStateSyncHealthSnapshotPreset("mystery")

	defaultComparison := r.CompareStateSyncHealthSnapshots(beforeDefault, afterDefault)
	unknownComparison := r.CompareStateSyncHealthSnapshots(beforeUnknown, afterUnknown)
	if defaultComparison.WorldRiskConclusion != unknownComparison.WorldRiskConclusion {
		t.Fatalf("expected default and unknown preset to keep same world risk conclusion, got default=%+v unknown=%+v", defaultComparison, unknownComparison)
	}
	if unknownComparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected unknown preset normalization to keep upgraded world risk conclusion, got %+v", unknownComparison)
	}
}

func TestRuntimeCompareStateSyncWorldRiskExposesWorldOnlyDiff(t *testing.T) {
	r := rt.New()

	comparer, ok := any(r).(interface {
		CompareStateSyncWorldRisk(before, after rt.StateSyncHealthSnapshot) rt.StateSyncWorldRiskComparison
	})
	if !ok {
		t.Fatalf("expected runtime to expose world risk comparison helper")
	}

	before := rt.StateSyncHealthSnapshot{
		Version: "before-version",
		Preset:  "default",
		Scope:   rt.StateSyncHealthScopeScene,
		Limit:   10,
		World: rt.StateSyncWorldHealthSummary{
			RiskLevel: rt.StateSyncHealthRiskWarning,
			RiskTags:  []string{"window_miss"},
		},
	}
	after := rt.StateSyncHealthSnapshot{
		Version: "after-version",
		Preset:  "default",
		Scope:   rt.StateSyncHealthScopeScene,
		Limit:   10,
		World: rt.StateSyncWorldHealthSummary{
			RiskLevel:                rt.StateSyncHealthRiskCritical,
			RiskTags:                 []string{"window_miss", "revive_protection"},
			ReviveProtectionCount:    2,
			ReviveProtectionObserved: true,
		},
	}

	comparison := comparer.CompareStateSyncWorldRisk(before, after)
	if comparison.FromVersion != "before-version" || comparison.ToVersion != "after-version" {
		t.Fatalf("expected world risk comparison to keep snapshot versions, got %+v", comparison)
	}
	if comparison.BeforeWorldRisk != rt.StateSyncHealthRiskWarning || comparison.AfterWorldRisk != rt.StateSyncHealthRiskCritical {
		t.Fatalf("expected world risk comparison to expose before/after risk levels, got %+v", comparison)
	}
	if comparison.Conclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected world risk comparison to expose upgraded conclusion, got %+v", comparison)
	}
	if !reflect.DeepEqual(comparison.AddedWorldRiskTags, []string{"revive_protection"}) {
		t.Fatalf("expected world risk comparison to expose added tags, got %+v", comparison)
	}
	if comparison.BeforeWorldReviveProtectionCount != 0 || comparison.AfterWorldReviveProtectionCount != 2 {
		t.Fatalf("expected world risk comparison to expose revive protection count delta, got %+v", comparison)
	}
	if comparison.BeforeWorldReviveProtectionObserved || !comparison.AfterWorldReviveProtectionObserved {
		t.Fatalf("expected world risk comparison to expose revive protection observation delta, got %+v", comparison)
	}
	if !comparison.Changed {
		t.Fatalf("expected world risk comparison to mark world change, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncWorldRiskCarriesSafeReviveActionLockObservationChange(t *testing.T) {
	r := rt.New()

	before := rt.StateSyncHealthSnapshot{
		Version: "before-safe-lock-version",
		Preset:  "default",
		Scope:   rt.StateSyncHealthScopeScene,
		Limit:   10,
		World: rt.StateSyncWorldHealthSummary{
			RiskLevel:                    rt.StateSyncHealthRiskCritical,
			RiskTags:                     []string{"forced_snapshot"},
			SafeReviveActionLockCount:    1,
			SafeReviveActionLockObserved: true,
		},
	}
	after := rt.StateSyncHealthSnapshot{
		Version: "after-safe-lock-version",
		Preset:  "default",
		Scope:   rt.StateSyncHealthScopeScene,
		Limit:   10,
		World: rt.StateSyncWorldHealthSummary{
			RiskLevel:                    rt.StateSyncHealthRiskCritical,
			RiskTags:                     []string{"forced_snapshot"},
			SafeReviveActionLockCount:    1,
			SafeReviveActionLockObserved: false,
		},
	}

	comparison := r.CompareStateSyncWorldRisk(before, after)
	if comparison.BeforeWorldSafeReviveActionLockCount != 1 || comparison.AfterWorldSafeReviveActionLockCount != 1 {
		t.Fatalf("expected world risk comparison to keep safe revive action lock history count, got %+v", comparison)
	}
	if !comparison.BeforeWorldSafeReviveActionLockObserved || comparison.AfterWorldSafeReviveActionLockObserved {
		t.Fatalf("expected world risk comparison to expose safe revive action lock latest observation change, got %+v", comparison)
	}
	if !comparison.Changed {
		t.Fatalf("expected world risk comparison to treat safe revive action lock observation change as changed, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncWorldRiskKeepsConclusionConsistentBetweenDefaultAndUnknownPreset(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}
	comparer, ok := any(r).(interface {
		CompareStateSyncWorldRisk(before, after rt.StateSyncHealthSnapshot) rt.StateSyncWorldRiskComparison
	})
	if !ok {
		t.Fatalf("expected runtime to expose world risk comparison helper")
	}

	beforeDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	beforeUnknown := exporter.ExportStateSyncHealthSnapshotPreset("mystery")

	zone := world.NewZone("sync-world-risk-helper-zone")
	scene := world.NewScene("sync-world-risk-helper-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-world-risk-helper-conn"), "sync-world-risk-helper-player", "sync-world-risk-helper-zone", "sync-world-risk-helper-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-world-risk-helper-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-world-risk-helper-zone", "sync-world-risk-helper-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-world-risk-helper-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterDefault := exporter.ExportStateSyncHealthSnapshotPreset("default")
	afterUnknown := exporter.ExportStateSyncHealthSnapshotPreset("mystery")

	defaultComparison := comparer.CompareStateSyncWorldRisk(beforeDefault, afterDefault)
	unknownComparison := comparer.CompareStateSyncWorldRisk(beforeUnknown, afterUnknown)
	if defaultComparison.Conclusion != unknownComparison.Conclusion {
		t.Fatalf("expected default and unknown preset to keep same world risk conclusion, got default=%+v unknown=%+v", defaultComparison, unknownComparison)
	}
	if defaultComparison.ToVersion != unknownComparison.ToVersion {
		t.Fatalf("expected default and unknown preset to keep same world risk version, got default=%+v unknown=%+v", defaultComparison, unknownComparison)
	}
}

func TestRuntimeExportStateSyncWorldRiskPresetExposesWorldOnlySummary(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncWorldRiskPreset(string) rt.StateSyncWorldRiskSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose world risk snapshot exporter")
	}
	healthExporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose health snapshot exporter")
	}

	zone := world.NewZone("sync-world-risk-export-zone")
	scene := world.NewScene("sync-world-risk-export-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-world-risk-export-conn"), "sync-world-risk-export-player", "sync-world-risk-export-zone", "sync-world-risk-export-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-world-risk-export-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-world-risk-export-zone", "sync-world-risk-export-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-world-risk-export-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	fullSnapshot := healthExporter.ExportStateSyncHealthSnapshotPreset("default")
	snapshot := exporter.ExportStateSyncWorldRiskPreset("default")
	if snapshot.Version == "" {
		t.Fatalf("expected world risk snapshot version, got %+v", snapshot)
	}
	if snapshot.Preset != "default" {
		t.Fatalf("expected world risk snapshot to keep normalized preset, got %+v", snapshot)
	}
	if snapshot.Scope != rt.StateSyncHealthScopeScene || snapshot.Limit == 0 {
		t.Fatalf("expected world risk snapshot to carry preset scope and limit, got %+v", snapshot)
	}
	if snapshot.RiskLevel != fullSnapshot.World.RiskLevel {
		t.Fatalf("expected world risk snapshot to mirror world risk level, got world=%+v full=%+v", snapshot, fullSnapshot.World)
	}
	if !reflect.DeepEqual(snapshot.RiskTags, fullSnapshot.World.RiskTags) {
		t.Fatalf("expected world risk snapshot to mirror world risk tags, got world=%+v full=%+v", snapshot, fullSnapshot.World)
	}
	if snapshot.ReviveProtectionCount != fullSnapshot.World.ReviveProtectionCount || snapshot.ReviveProtectionObserved != fullSnapshot.World.ReviveProtectionObserved {
		t.Fatalf("expected world risk snapshot to mirror revive protection fields, got world=%+v full=%+v", snapshot, fullSnapshot.World)
	}
}

func TestRuntimeExportStateSyncWorldRiskPresetCarriesSafeReviveActionLockSummary(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(0)
	r.SetSafeReviveActionLockDuration(300 * time.Millisecond)

	fieldScene := world.NewScene("sync-world-risk-safe-lock-field", 10*time.Millisecond)
	safeScene := world.NewScene("sync-world-risk-safe-lock-safe", 10*time.Millisecond)
	safeScene.SetEventWindowSize(0)
	zone := world.NewZone("sync-world-risk-safe-lock-zone")
	zone.AddScene(fieldScene)
	zone.AddScene(safeScene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fieldScene.Start(ctx); err != nil {
		t.Fatalf("start field scene: %v", err)
	}
	if err := safeScene.Start(ctx); err != nil {
		t.Fatalf("start safe scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-world-risk-safe-lock-conn"), "sync-world-risk-safe-lock-player", "sync-world-risk-safe-lock-zone", "sync-world-risk-safe-lock-field")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.SetPlayerReviveDestination("sync-world-risk-safe-lock-player", rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "sync-world-risk-safe-lock-zone",
		SceneID: "sync-world-risk-safe-lock-safe",
		X:       9,
		Y:       3,
	})

	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-world-risk-safe-lock-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if _, err := r.ForceStateSyncCorrectionDetailed("sync-world-risk-safe-lock-player"); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	snapshot := r.ExportStateSyncWorldRiskPreset("default")
	if snapshot.SafeReviveActionLockCount != 1 || !snapshot.SafeReviveActionLockObserved {
		t.Fatalf("expected world risk preset export to carry safe revive action lock summary, got %+v", snapshot)
	}
}

func TestRuntimeExportStateSyncWorldRiskPresetKeepsVersionConsistentBetweenDefaultAndUnknownPreset(t *testing.T) {
	r := rt.New()

	exporter, ok := any(r).(interface {
		ExportStateSyncWorldRiskPreset(string) rt.StateSyncWorldRiskSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose world risk snapshot exporter")
	}

	defaultSnapshot := exporter.ExportStateSyncWorldRiskPreset("default")
	unknownSnapshot := exporter.ExportStateSyncWorldRiskPreset("mystery")
	if defaultSnapshot.Version != unknownSnapshot.Version {
		t.Fatalf("expected default and unknown preset to keep same world risk snapshot version, got default=%+v unknown=%+v", defaultSnapshot, unknownSnapshot)
	}
	if defaultSnapshot.Preset != unknownSnapshot.Preset {
		t.Fatalf("expected default and unknown preset to normalize to same preset, got default=%+v unknown=%+v", defaultSnapshot, unknownSnapshot)
	}
}

func TestStateSyncWorldRiskSnapshotMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.StateSyncWorldRiskSnapshot{})
	if err != nil {
		t.Fatalf("marshal world risk snapshot: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal world risk snapshot: %v", err)
	}

	runtimeAssertJSONKeys(t, payload,
		"version",
		"generatedAt",
		"preset",
		"scope",
		"limit",
		"riskLevel",
		"riskTags",
		"reviveProtectionCount",
		"reviveProtectionObserved",
		"safeReviveActionLockCount",
		"safeReviveActionLockObserved",
	)
	runtimeAssertJSONEmptyArray(t, payload, "riskTags")
}

func TestCombatStateTransitionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.CombatStateTransition{
		PlayerID:  "combat-json-player",
		ZoneID:    "combat-json-zone",
		SceneID:   "combat-json-scene",
		FromStage: rt.CombatStageIdle,
		ToStage:   rt.CombatStageIdle,
		Reason:    "revive_protection_broken",
	})
	if err != nil {
		t.Fatalf("marshal combat state transition: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal combat state transition: %v", err)
	}

	runtimeAssertJSONKeys(t, payload,
		"playerId",
		"zoneId",
		"sceneId",
		"fromStage",
		"toStage",
		"reason",
		"reasonType",
		"recoveryReason",
		"actionSource",
		"targetId",
		"skillId",
		"triggeredAt",
	)
	runtimeAssertJSONStringValue(t, payload, "reasonType", "")
	runtimeAssertJSONStringValue(t, payload, "recoveryReason", "")
	runtimeAssertJSONStringValue(t, payload, "actionSource", "")
	runtimeAssertJSONStringValue(t, payload, "targetId", "")
	runtimeAssertJSONStringValue(t, payload, "skillId", "")
}

func TestRuntimeAttackBreakObservationMarshalJSONKeepsEmptySkillID(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)
	scene := world.NewScene("revive-protect-json-attack-scene", 10*time.Millisecond)
	zone := world.NewZone("revive-protect-json-attack-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	heroActor, err := r.ConnectPlayer(connection.NewMemory("revive-protect-json-attack-hero"), "revive-protect-json-attack-hero", "revive-protect-json-attack-zone", "revive-protect-json-attack-scene")
	if err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	monster := scene.Enter(world.NewMonster("revive-protect-json-attack-slime", 0, 0, 60))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	heroActor.SetHealth(0)
	if err := r.RevivePlayer("revive-protect-json-attack-hero"); err != nil {
		t.Fatalf("revive hero: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	if err := r.AttackPlayer("revive-protect-json-attack-hero", "revive-protect-json-attack-slime", 7); err != nil {
		t.Fatalf("attack slime: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	snapshot := r.BuildCombatStateSnapshot("revive-protect-json-attack-hero")
	if snapshot.LastTransition == nil {
		t.Fatalf("expected attack break observation, got %+v", snapshot)
	}

	data, err := json.Marshal(snapshot.LastTransition)
	if err != nil {
		t.Fatalf("marshal attack break transition: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal attack break transition: %v", err)
	}

	runtimeAssertJSONKeys(t, payload, "reasonType", "actionSource", "targetId", "skillId")
	runtimeAssertJSONStringValue(t, payload, "reasonType", "recovery")
	runtimeAssertJSONStringValue(t, payload, "actionSource", "attack")
	runtimeAssertJSONStringValue(t, payload, "targetId", "revive-protect-json-attack-slime")
	runtimeAssertJSONStringValue(t, payload, "skillId", "")
	runtimeAssertJSONStringValue(t, payload, "recoveryReason", "broken")
}

func TestStateSyncWorldRiskComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.StateSyncWorldRiskComparison{})
	if err != nil {
		t.Fatalf("marshal world risk comparison: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal world risk comparison: %v", err)
	}

	runtimeAssertJSONKeys(t, payload,
		"fromVersion",
		"toVersion",
		"beforePreset",
		"afterPreset",
		"beforeWorldRisk",
		"afterWorldRisk",
		"conclusion",
		"beforeWorldRiskTags",
		"afterWorldRiskTags",
		"addedWorldRiskTags",
		"removedWorldRiskTags",
		"beforeWorldReviveProtectionCount",
		"afterWorldReviveProtectionCount",
		"beforeWorldReviveProtectionObserved",
		"afterWorldReviveProtectionObserved",
		"beforeWorldSafeReviveActionLockCount",
		"afterWorldSafeReviveActionLockCount",
		"beforeWorldSafeReviveActionLockObserved",
		"afterWorldSafeReviveActionLockObserved",
		"changed",
	)
	runtimeAssertJSONEmptyArray(t, payload, "beforeWorldRiskTags")
	runtimeAssertJSONEmptyArray(t, payload, "afterWorldRiskTags")
	runtimeAssertJSONEmptyArray(t, payload, "addedWorldRiskTags")
	runtimeAssertJSONEmptyArray(t, payload, "removedWorldRiskTags")
}

func TestRuntimeExportStateSyncHealthSnapshotCarriesStableVersionForSameData(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(2)

	zone := world.NewZone("sync-version-zone")
	scene := world.NewScene("sync-version-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-version-p1"), "sync-version-player", "sync-version-zone", "sync-version-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-version-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-version-zone", "sync-version-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-version-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	first := r.ExportStateSyncHealthSnapshotPreset("players")
	time.Sleep(5 * time.Millisecond)
	second := r.ExportStateSyncHealthSnapshotPreset("players")

	firstVersion := runtimeStateSyncSnapshotVersion(t, first)
	secondVersion := runtimeStateSyncSnapshotVersion(t, second)
	if firstVersion == "" || secondVersion == "" {
		t.Fatalf("expected non-empty snapshot version, got first=%q second=%q", firstVersion, secondVersion)
	}
	if firstVersion != secondVersion {
		t.Fatalf("expected stable snapshot version for same data, got first=%q second=%q", firstVersion, secondVersion)
	}
	if first.GeneratedAt.Equal(second.GeneratedAt) {
		t.Fatalf("expected generated time to still reflect export time, got first=%v second=%v", first.GeneratedAt, second.GeneratedAt)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsReturnsStableDiff(t *testing.T) {
	r := rt.New()

	before := r.ExportStateSyncHealthSnapshotPreset("players")

	zone := world.NewZone("sync-diff-zone")
	scene := world.NewScene("sync-diff-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-p1"), "sync-diff-player", "sync-diff-zone", "sync-diff-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-zone", "sync-diff-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("confirm forced snapshot state sync: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshotPreset("players")

	method := reflect.ValueOf(r).MethodByName("CompareStateSyncHealthSnapshots")
	if !method.IsValid() {
		t.Fatalf("expected runtime to expose state sync snapshot comparison method")
	}

	results := method.Call([]reflect.Value{reflect.ValueOf(before), reflect.ValueOf(after)})
	if len(results) != 1 {
		t.Fatalf("expected one comparison result, got %d", len(results))
	}

	comparison := results[0]
	if runtimeReadStructStringField(t, comparison, "FromVersion") != runtimeStateSyncSnapshotVersion(t, before) {
		t.Fatalf("expected comparison to keep from version, got %#v", comparison.Interface())
	}
	if runtimeReadStructStringField(t, comparison, "ToVersion") != runtimeStateSyncSnapshotVersion(t, after) {
		t.Fatalf("expected comparison to keep to version, got %#v", comparison.Interface())
	}
	if !runtimeReadStructBoolField(t, comparison, "Changed") {
		t.Fatalf("expected comparison to detect snapshot change, got %#v", comparison.Interface())
	}
	addedHotspots := runtimeReadStructSliceLen(t, comparison, "AddedHotspots")
	if addedHotspots == 0 {
		t.Fatalf("expected comparison to expose added hotspots, got %#v", comparison.Interface())
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsDetectsSceneReviveProtectionCountChange(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(300 * time.Millisecond)

	before := r.ExportStateSyncHealthSnapshotPreset("scenes")

	zone := world.NewZone("sync-diff-scene-revive-zone")
	scene := world.NewScene("sync-diff-scene-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-diff-scene-revive-conn"), "sync-diff-scene-revive-player", "sync-diff-scene-revive-zone", "sync-diff-scene-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-diff-scene-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-scene-revive-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-scene-revive-zone", "sync-diff-scene-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-scene-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshotPreset("scenes")
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if !comparison.Changed {
		t.Fatalf("expected scene snapshot comparison to detect revive protection hotspot change, got %+v", comparison)
	}
	if len(comparison.AddedHotspots) != 1 {
		t.Fatalf("expected one added scene hotspot, got %+v", comparison)
	}
	if comparison.AddedHotspots[0].Scope != rt.StateSyncHealthScopeScene || comparison.AddedHotspots[0].ReviveProtectionCount != 1 {
		t.Fatalf("expected added scene hotspot to carry revive protection count, got %+v", comparison.AddedHotspots)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsDetectsZoneLatestReviveProtectionObservationChange(t *testing.T) {
	r := rt.New()
	r.SetReviveProtectionDuration(70 * time.Millisecond)

	zone := world.NewZone("sync-diff-zone-revive-zone")
	scene := world.NewScene("sync-diff-zone-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-diff-zone-revive-conn"), "sync-diff-zone-revive-player", "sync-diff-zone-revive-zone", "sync-diff-zone-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-diff-zone-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-zone-revive-player", 1, 0); err != nil {
		t.Fatalf("move player before expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-zone-revive-zone", "sync-diff-zone-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot before expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-zone-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	before := r.ExportStateSyncHealthSnapshotPreset("zones")

	time.Sleep(120 * time.Millisecond)
	if err := r.MovePlayer("sync-diff-zone-revive-player", 1, 0); err != nil {
		t.Fatalf("move player after expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-diff-zone-revive-zone", "sync-diff-zone-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-zone-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshotPreset("zones")
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if !comparison.Changed {
		t.Fatalf("expected zone snapshot comparison to detect latest revive protection observation change, got %+v", comparison)
	}
	if len(comparison.ChangedHotspots) != 1 {
		t.Fatalf("expected one changed zone hotspot, got %+v", comparison)
	}
	changed := comparison.ChangedHotspots[0]
	if changed.Scope != rt.StateSyncHealthScopeZone || !changed.BeforeReviveProtectionObserved || changed.AfterReviveProtectionObserved {
		t.Fatalf("expected zone hotspot latest revive protection observation to flip true->false, got %+v", changed)
	}
	if changed.BeforeReviveProtectionCount != 1 || changed.AfterReviveProtectionCount != 1 {
		t.Fatalf("expected zone hotspot to keep history count while clearing latest observation, got %+v", changed)
	}
}

func TestRuntimeExportStateSyncHealthSnapshotVersionChangesWhenWorldReviveProtectionSummaryChangesWithoutHotspots(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)
	r.SetReviveProtectionDuration(70 * time.Millisecond)

	zone := world.NewZone("sync-version-world-revive-zone")
	scene := world.NewScene("sync-version-world-revive-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-version-world-revive-conn"), "sync-version-world-revive-player", "sync-version-world-revive-zone", "sync-version-world-revive-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-version-world-revive-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-version-world-revive-player", 1, 0); err != nil {
		t.Fatalf("move player before expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-version-world-revive-zone", "sync-version-world-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot before expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-version-world-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	if before.World.ReviveProtectionCount != 1 || !before.World.ReviveProtectionObserved {
		t.Fatalf("expected world summary before expiry to expose revive protection, got %+v", before.World)
	}

	time.Sleep(120 * time.Millisecond)
	if err := r.MovePlayer("sync-version-world-revive-player", 1, 0); err != nil {
		t.Fatalf("move player after expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-version-world-revive-zone", "sync-version-world-revive-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-version-world-revive-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	if after.World.ReviveProtectionCount != 0 || after.World.ReviveProtectionObserved {
		t.Fatalf("expected world summary after expiry to clear revive protection, got %+v", after.World)
	}
	if runtimeStateSyncSnapshotVersion(t, before) == runtimeStateSyncSnapshotVersion(t, after) {
		t.Fatalf("expected snapshot version to change when world revive protection summary changes without hotspots, got before=%+v after=%+v", before, after)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesWorldReviveProtectionCountChange(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)
	r.SetReviveProtectionDuration(70 * time.Millisecond)

	zone := world.NewZone("sync-diff-world-count-zone")
	scene := world.NewScene("sync-diff-world-count-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-count-conn"), "sync-diff-world-count-player", "sync-diff-world-count-zone", "sync-diff-world-count-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-diff-world-count-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-count-player", 1, 0); err != nil {
		t.Fatalf("move player before expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-count-zone", "sync-diff-world-count-scene")
	if err != nil {
		t.Fatalf("scene snapshot before expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-count-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)

	time.Sleep(120 * time.Millisecond)
	if err := r.MovePlayer("sync-diff-world-count-player", 1, 0); err != nil {
		t.Fatalf("move player after expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-diff-world-count-zone", "sync-diff-world-count-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-count-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if comparison.BeforeWorldReviveProtectionCount != 1 || comparison.AfterWorldReviveProtectionCount != 0 {
		t.Fatalf("expected comparison to expose world revive protection count change 1->0, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesWorldLatestReviveProtectionObservationChange(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)
	r.SetReviveProtectionDuration(70 * time.Millisecond)

	zone := world.NewZone("sync-diff-world-observed-zone")
	scene := world.NewScene("sync-diff-world-observed-scene", 10*time.Millisecond)
	scene.SetEventWindowSize(0)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	targetActor, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-observed-conn"), "sync-diff-world-observed-player", "sync-diff-world-observed-zone", "sync-diff-world-observed-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	targetActor.SetHealth(0)
	if err := r.RevivePlayer("sync-diff-world-observed-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-observed-player", 1, 0); err != nil {
		t.Fatalf("move player before expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-observed-zone", "sync-diff-world-observed-scene")
	if err != nil {
		t.Fatalf("scene snapshot before expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-observed-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction before expiry: %v", err)
	}

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)

	time.Sleep(120 * time.Millisecond)
	if err := r.MovePlayer("sync-diff-world-observed-player", 1, 0); err != nil {
		t.Fatalf("move player after expiry: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-diff-world-observed-zone", "sync-diff-world-observed-scene")
	if err != nil {
		t.Fatalf("scene snapshot after expiry: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-observed-player", latest.Version-1, rt.ConfirmStateSyncOptions{
		ForceSnapshot: true,
	}); err != nil {
		t.Fatalf("force snapshot correction after expiry: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if !comparison.BeforeWorldReviveProtectionObserved || comparison.AfterWorldReviveProtectionObserved {
		t.Fatalf("expected comparison to expose world latest revive protection observation true->false, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesAddedWorldRiskTags(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)

	zone := world.NewZone("sync-diff-world-tags-add-zone")
	scene := world.NewScene("sync-diff-world-tags-add-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-tags-add-conn"), "sync-diff-world-tags-add-player", "sync-diff-world-tags-add-zone", "sync-diff-world-tags-add-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-tags-add-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-tags-add-zone", "sync-diff-world-tags-add-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-tags-add-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if len(comparison.AddedWorldRiskTags) != 1 || comparison.AddedWorldRiskTags[0] != "window_hit" {
		t.Fatalf("expected comparison to expose added world risk tag window_hit, got %+v", comparison)
	}
	if len(comparison.BeforeWorldRiskTags) != 0 || len(comparison.AfterWorldRiskTags) != 1 || comparison.AfterWorldRiskTags[0] != "window_hit" {
		t.Fatalf("expected comparison to expose before/after world risk tags, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesRemovedWorldRiskTags(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	zone := world.NewZone("sync-diff-world-tags-remove-zone")
	scene := world.NewScene("sync-diff-world-tags-remove-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-tags-remove-conn"), "sync-diff-world-tags-remove-player", "sync-diff-world-tags-remove-zone", "sync-diff-world-tags-remove-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-tags-remove-player", 1, 0); err != nil {
		t.Fatalf("move player first time: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-tags-remove-zone", "sync-diff-world-tags-remove-scene")
	if err != nil {
		t.Fatalf("scene snapshot before remove: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-tags-remove-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync before remove: %v", err)
	}

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)

	latest, err = r.SceneSnapshot("sync-diff-world-tags-remove-zone", "sync-diff-world-tags-remove-scene")
	if err != nil {
		t.Fatalf("scene snapshot for up-to-date confirm: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-tags-remove-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync after remove: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if len(comparison.RemovedWorldRiskTags) != 1 || comparison.RemovedWorldRiskTags[0] != "window_hit" {
		t.Fatalf("expected comparison to expose removed world risk tag window_hit, got %+v", comparison)
	}
	if len(comparison.BeforeWorldRiskTags) != 1 || comparison.BeforeWorldRiskTags[0] != "window_hit" || len(comparison.AfterWorldRiskTags) != 0 {
		t.Fatalf("expected comparison to expose before/after world risk tags, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesWorldRiskUpgradeConclusion(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)

	zone := world.NewZone("sync-diff-world-conclusion-up-zone")
	scene := world.NewScene("sync-diff-world-conclusion-up-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-conclusion-up-conn"), "sync-diff-world-conclusion-up-player", "sync-diff-world-conclusion-up-zone", "sync-diff-world-conclusion-up-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-conclusion-up-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-conclusion-up-zone", "sync-diff-world-conclusion-up-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-conclusion-up-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if reflect.TypeOf(comparison.WorldRiskConclusion).String() != "runtime.StateSyncWorldRiskConclusion" {
		t.Fatalf("expected world risk conclusion to use stable enum type, got %T", comparison.WorldRiskConclusion)
	}
	if comparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected world risk conclusion upgraded, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesWorldRiskTagsChangedConclusion(t *testing.T) {
	r := rt.New()

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	before.World.RiskLevel = rt.StateSyncHealthRiskWarning
	before.World.RiskTags = []string{"window_miss", "downgrade"}
	before.Version = ""

	after := before
	after.World.RiskTags = []string{"downgrade"}
	after.Version = ""

	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if reflect.TypeOf(comparison.WorldRiskConclusion).String() != "runtime.StateSyncWorldRiskConclusion" {
		t.Fatalf("expected world risk conclusion to use stable enum type, got %T", comparison.WorldRiskConclusion)
	}
	if comparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionTagsChanged {
		t.Fatalf("expected world risk conclusion tags_changed, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesWorldRiskDowngradedConclusion(t *testing.T) {
	r := rt.New()

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	before.World.RiskLevel = rt.StateSyncHealthRiskWarning
	before.World.RiskTags = []string{"window_miss"}
	before.Version = ""

	after := before
	after.World.RiskLevel = rt.StateSyncHealthRiskNormal
	after.World.RiskTags = nil
	after.Version = ""

	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if reflect.TypeOf(comparison.WorldRiskConclusion).String() != "runtime.StateSyncWorldRiskConclusion" {
		t.Fatalf("expected world risk conclusion to use stable enum type, got %T", comparison.WorldRiskConclusion)
	}
	if comparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionDowngraded {
		t.Fatalf("expected world risk conclusion downgraded, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsExposesWorldRiskUnchangedConclusion(t *testing.T) {
	r := rt.New()

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	before.World.RiskLevel = rt.StateSyncHealthRiskWarning
	before.World.RiskTags = []string{"window_miss"}
	before.Version = ""

	after := before
	after.Version = ""

	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if reflect.TypeOf(comparison.WorldRiskConclusion).String() != "runtime.StateSyncWorldRiskConclusion" {
		t.Fatalf("expected world risk conclusion to use stable enum type, got %T", comparison.WorldRiskConclusion)
	}
	if comparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUnchanged {
		t.Fatalf("expected world risk conclusion unchanged, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsKeepsChangedFalseWhenWorldRiskConclusionUnchanged(t *testing.T) {
	r := rt.New()

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	before.World.RiskLevel = rt.StateSyncHealthRiskWarning
	before.World.RiskTags = []string{"window_miss"}
	before.Version = ""

	after := before
	after.Version = ""

	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if comparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUnchanged {
		t.Fatalf("expected world risk conclusion unchanged, got %+v", comparison)
	}
	if comparison.Changed {
		t.Fatalf("expected unchanged world risk conclusion to keep Changed=false, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsKeepsChangedTrueWhenWorldRiskConclusionChanges(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	before := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)

	zone := world.NewZone("sync-diff-world-changed-flag-zone")
	scene := world.NewScene("sync-diff-world-changed-flag-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-changed-flag-conn"), "sync-diff-world-changed-flag-player", "sync-diff-world-changed-flag-zone", "sync-diff-world-changed-flag-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-changed-flag-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-changed-flag-zone", "sync-diff-world-changed-flag-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-changed-flag-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	after := r.ExportStateSyncHealthSnapshot(rt.StateSyncHealthScopeZone, 0)
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	if comparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected world risk conclusion upgraded, got %+v", comparison)
	}
	if !comparison.Changed {
		t.Fatalf("expected changed world risk conclusion to keep Changed=true, got %+v", comparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsKeepsWorldRiskConclusionConsistentAcrossPresets(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	beforePlayers := exporter.ExportStateSyncHealthSnapshotPreset("players")
	beforeZones := exporter.ExportStateSyncHealthSnapshotPreset("zones")

	zone := world.NewZone("sync-diff-world-preset-zone")
	scene := world.NewScene("sync-diff-world-preset-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-preset-conn"), "sync-diff-world-preset-player", "sync-diff-world-preset-zone", "sync-diff-world-preset-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-preset-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-preset-zone", "sync-diff-world-preset-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-preset-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterPlayers := exporter.ExportStateSyncHealthSnapshotPreset("players")
	afterZones := exporter.ExportStateSyncHealthSnapshotPreset("zones")

	playersComparison := r.CompareStateSyncHealthSnapshots(beforePlayers, afterPlayers)
	zonesComparison := r.CompareStateSyncHealthSnapshots(beforeZones, afterZones)
	if playersComparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded || zonesComparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected stable upgraded conclusion across presets, got players=%+v zones=%+v", playersComparison, zonesComparison)
	}
}

func TestRuntimeCompareStateSyncHealthSnapshotsKeepsWorldRiskConclusionStableWhenCriticalPresetFiltersHotspots(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)

	exporter, ok := any(r).(interface {
		ExportStateSyncHealthSnapshotPreset(string) rt.StateSyncHealthSnapshot
	})
	if !ok {
		t.Fatalf("expected runtime to expose preset snapshot exporter")
	}

	beforePlayers := exporter.ExportStateSyncHealthSnapshotPreset("players")
	beforeCritical := exporter.ExportStateSyncHealthSnapshotPreset("critical")

	zone := world.NewZone("sync-diff-world-critical-preset-zone")
	scene := world.NewScene("sync-diff-world-critical-preset-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-diff-world-critical-preset-conn"), "sync-diff-world-critical-preset-player", "sync-diff-world-critical-preset-zone", "sync-diff-world-critical-preset-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r.MovePlayer("sync-diff-world-critical-preset-player", 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-diff-world-critical-preset-zone", "sync-diff-world-critical-preset-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-diff-world-critical-preset-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}

	afterPlayers := exporter.ExportStateSyncHealthSnapshotPreset("players")
	afterCritical := exporter.ExportStateSyncHealthSnapshotPreset("critical")

	playersComparison := r.CompareStateSyncHealthSnapshots(beforePlayers, afterPlayers)
	criticalComparison := r.CompareStateSyncHealthSnapshots(beforeCritical, afterCritical)
	if playersComparison.WorldRiskConclusion != criticalComparison.WorldRiskConclusion {
		t.Fatalf("expected stable world risk conclusion after critical preset hotspot filtering, got players=%+v critical=%+v", playersComparison, criticalComparison)
	}
	if criticalComparison.WorldRiskConclusion != rt.StateSyncWorldRiskConclusionUpgraded {
		t.Fatalf("expected critical preset to keep upgraded world risk conclusion, got %+v", criticalComparison)
	}
}

func TestRuntimeCaptureStateSyncHealthTrendKeepsStableRecentWindow(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)
	runtimeSetStateSyncHealthTrendWindowSize(t, r, 3)

	zone := world.NewZone("sync-trend-window-zone")
	scene := world.NewScene("sync-trend-window-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-trend-window-conn"), "sync-trend-window-player", "sync-trend-window-zone", "sync-trend-window-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	first := runtimeCaptureStateSyncHealthTrend(t, r, "default")

	if err := r.MovePlayer("sync-trend-window-player", 1, 0); err != nil {
		t.Fatalf("move player for replay risk: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-trend-window-zone", "sync-trend-window-scene")
	if err != nil {
		t.Fatalf("scene snapshot after move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-trend-window-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync: %v", err)
	}
	second := runtimeCaptureStateSyncHealthTrend(t, r, "default")

	latest, err = r.SceneSnapshot("sync-trend-window-zone", "sync-trend-window-scene")
	if err != nil {
		t.Fatalf("scene snapshot for clear risk: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-trend-window-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync: %v", err)
	}
	third := runtimeCaptureStateSyncHealthTrend(t, r, "default")

	if err := r.MovePlayer("sync-trend-window-player", 2, 0); err != nil {
		t.Fatalf("move player for second replay risk: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err = r.SceneSnapshot("sync-trend-window-zone", "sync-trend-window-scene")
	if err != nil {
		t.Fatalf("scene snapshot after second move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-trend-window-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm second replay state sync: %v", err)
	}
	fourth := runtimeCaptureStateSyncHealthTrend(t, r, "default")

	window := runtimeStateSyncHealthTrendWindow(t, r, "default")
	if runtimeReadStructStringField(t, window, "Preset") != rt.StateSyncHealthSnapshotPresetDefault {
		t.Fatalf("expected default preset trend window, got %#v", window.Interface())
	}
	if runtimeReadStructIntField(t, window, "WindowSize") != 3 {
		t.Fatalf("expected trend window size 3, got %#v", window.Interface())
	}
	if runtimeReadStructSliceLen(t, window, "Entries") != 3 {
		t.Fatalf("expected trend window to keep latest 3 entries, got %#v", window.Interface())
	}
	if runtimeReadStructSliceLen(t, window, "Steps") != 2 {
		t.Fatalf("expected trend window to expose transitions between retained entries, got %#v", window.Interface())
	}

	entries := reflect.Indirect(window).FieldByName("Entries")
	if entries.Len() != 3 {
		t.Fatalf("expected retained entries length 3, got %#v", window.Interface())
	}
	if runtimeReadStructStringField(t, entries.Index(0), "Version") != runtimeStateSyncSnapshotVersion(t, second) {
		t.Fatalf("expected first retained trend entry to evict oldest snapshot %q and start from %q, got %#v", runtimeStateSyncSnapshotVersion(t, first), runtimeStateSyncSnapshotVersion(t, second), window.Interface())
	}
	if runtimeReadStructStringField(t, entries.Index(1), "Version") != runtimeStateSyncSnapshotVersion(t, third) {
		t.Fatalf("expected second retained trend entry version %q, got %#v", runtimeStateSyncSnapshotVersion(t, third), window.Interface())
	}
	if runtimeReadStructStringField(t, entries.Index(2), "Version") != runtimeStateSyncSnapshotVersion(t, fourth) {
		t.Fatalf("expected last retained trend entry version %q, got %#v", runtimeStateSyncSnapshotVersion(t, fourth), window.Interface())
	}
}

func TestRuntimeStateSyncHealthTrendSummarizesUpgradeRecoverAndFlat(t *testing.T) {
	r := rt.New()
	r.SetStateSyncDecisionHistorySize(1)
	runtimeSetStateSyncHealthTrendWindowSize(t, r, 4)

	zone := world.NewZone("sync-trend-summary-zone")
	scene := world.NewScene("sync-trend-summary-scene", 10*time.Millisecond)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("sync-trend-summary-conn"), "sync-trend-summary-player", "sync-trend-summary-zone", "sync-trend-summary-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	runtimeCaptureStateSyncHealthTrend(t, r, "default")

	if err := r.MovePlayer("sync-trend-summary-player", 1, 0); err != nil {
		t.Fatalf("move player for upgraded trend: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	latest, err := r.SceneSnapshot("sync-trend-summary-zone", "sync-trend-summary-scene")
	if err != nil {
		t.Fatalf("scene snapshot after first move: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-trend-summary-player", latest.Version-1, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm replay state sync for upgraded trend: %v", err)
	}
	runtimeCaptureStateSyncHealthTrend(t, r, "default")

	runtimeCaptureStateSyncHealthTrend(t, r, "default")

	latest, err = r.SceneSnapshot("sync-trend-summary-zone", "sync-trend-summary-scene")
	if err != nil {
		t.Fatalf("scene snapshot for recovered trend: %v", err)
	}
	if _, err := r.ConfirmStateSyncWithOptions("sync-trend-summary-player", latest.Version, rt.ConfirmStateSyncOptions{}); err != nil {
		t.Fatalf("confirm up-to-date state sync for recovered trend: %v", err)
	}
	runtimeCaptureStateSyncHealthTrend(t, r, "default")

	window := runtimeStateSyncHealthTrendWindow(t, r, "default")
	if runtimeReadStructSliceLen(t, window, "Entries") != 4 {
		t.Fatalf("expected 4 trend entries, got %#v", window.Interface())
	}
	if runtimeReadStructSliceLen(t, window, "Steps") != 3 {
		t.Fatalf("expected 3 trend steps, got %#v", window.Interface())
	}
	if runtimeReadStructIntField(t, window, "UpgradedCount") != 1 {
		t.Fatalf("expected one upgraded trend step, got %#v", window.Interface())
	}
	if runtimeReadStructIntField(t, window, "FlatCount") != 1 {
		t.Fatalf("expected one flat trend step, got %#v", window.Interface())
	}
	if runtimeReadStructIntField(t, window, "RecoveredCount") != 1 {
		t.Fatalf("expected one recovered trend step, got %#v", window.Interface())
	}
	if runtimeReadStructStringField(t, window, "LatestConclusion") != "recovered" {
		t.Fatalf("expected latest trend conclusion recovered, got %#v", window.Interface())
	}

	steps := reflect.Indirect(window).FieldByName("Steps")
	if steps.Len() != 3 {
		t.Fatalf("expected 3 trend steps, got %#v", window.Interface())
	}
	if runtimeReadStructStringField(t, steps.Index(0), "Conclusion") != "upgraded" {
		t.Fatalf("expected first trend step upgraded, got %#v", window.Interface())
	}
	if runtimeReadStructStringField(t, steps.Index(1), "Conclusion") != "flat" {
		t.Fatalf("expected second trend step flat, got %#v", window.Interface())
	}
	if runtimeReadStructStringField(t, steps.Index(2), "Conclusion") != "recovered" {
		t.Fatalf("expected last trend step recovered, got %#v", window.Interface())
	}
}

func runtimeStateSyncSnapshotPreset(t *testing.T, snapshot rt.StateSyncHealthSnapshot) string {
	t.Helper()

	value := reflect.ValueOf(snapshot)
	field := value.FieldByName("Preset")
	if !field.IsValid() || field.Kind() != reflect.String {
		t.Fatalf("expected state sync health snapshot to expose string preset field, got %+v", snapshot)
	}
	return field.String()
}

func runtimeStateSyncSnapshotVersion(t *testing.T, snapshot rt.StateSyncHealthSnapshot) string {
	t.Helper()

	value := reflect.ValueOf(snapshot)
	field := value.FieldByName("Version")
	if !field.IsValid() || field.Kind() != reflect.String {
		t.Fatalf("expected state sync health snapshot to expose string version field, got %+v", snapshot)
	}
	return field.String()
}

func runtimeReadStructStringField(t *testing.T, value reflect.Value, fieldName string) string {
	t.Helper()

	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	field := value.FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.String {
		t.Fatalf("expected %s to be a string field on %#v", fieldName, value.Interface())
	}
	return field.String()
}

func runtimeReadStructBoolField(t *testing.T, value reflect.Value, fieldName string) bool {
	t.Helper()

	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	field := value.FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.Bool {
		t.Fatalf("expected %s to be a bool field on %#v", fieldName, value.Interface())
	}
	return field.Bool()
}

func runtimeReadStructIntField(t *testing.T, value reflect.Value, fieldName string) int {
	t.Helper()

	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	field := value.FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.Int {
		t.Fatalf("expected %s to be an int field on %#v", fieldName, value.Interface())
	}
	return int(field.Int())
}

func runtimeReadStructSliceLen(t *testing.T, value reflect.Value, fieldName string) int {
	t.Helper()

	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	field := value.FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.Slice {
		t.Fatalf("expected %s to be a slice field on %#v", fieldName, value.Interface())
	}
	return field.Len()
}

func runtimeSetStateSyncHealthTrendWindowSize(t *testing.T, r *rt.Runtime, size int) {
	t.Helper()

	method := reflect.ValueOf(r).MethodByName("SetStateSyncHealthTrendWindowSize")
	if !method.IsValid() {
		t.Fatalf("expected runtime to expose SetStateSyncHealthTrendWindowSize")
	}
	method.Call([]reflect.Value{reflect.ValueOf(size)})
}

func runtimeCaptureStateSyncHealthTrend(t *testing.T, r *rt.Runtime, preset string) rt.StateSyncHealthSnapshot {
	t.Helper()

	method := reflect.ValueOf(r).MethodByName("CaptureStateSyncHealthTrend")
	if !method.IsValid() {
		t.Fatalf("expected runtime to expose CaptureStateSyncHealthTrend")
	}
	results := method.Call([]reflect.Value{reflect.ValueOf(preset)})
	if len(results) != 1 {
		t.Fatalf("expected capture trend method to return one result, got %d", len(results))
	}
	snapshot, ok := results[0].Interface().(rt.StateSyncHealthSnapshot)
	if !ok {
		t.Fatalf("expected capture trend method to return state sync health snapshot, got %T", results[0].Interface())
	}
	return snapshot
}

func runtimeStateSyncHealthTrendWindow(t *testing.T, r *rt.Runtime, preset string) reflect.Value {
	t.Helper()

	method := reflect.ValueOf(r).MethodByName("StateSyncHealthTrend")
	if !method.IsValid() {
		t.Fatalf("expected runtime to expose StateSyncHealthTrend")
	}
	results := method.Call([]reflect.Value{reflect.ValueOf(preset)})
	if len(results) != 1 {
		t.Fatalf("expected state sync health trend method to return one result, got %d", len(results))
	}
	return results[0]
}

func TestRuntimeReconnectAuthenticatedPlayerRestoresSameIdentity(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("auth-reconnect-scene", 10*time.Millisecond)
	zone := world.NewZone("auth-reconnect-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)
	r.SetAuthenticator(auth.NewStaticAuthenticator(map[string]auth.Identity{
		"token-hero": {PlayerID: "hero-auth"},
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	oldConn := connection.NewMemory("auth-reconnect-old")
	actor, err := r.ConnectAuthenticatedPlayer(context.Background(), oldConn, "token-hero", "auth-reconnect-zone", "auth-reconnect-scene")
	if err != nil {
		t.Fatalf("connect authenticated player: %v", err)
	}
	actor.Move(4, 3)
	actor.SetHealth(17)

	newConn := connection.NewMemory("auth-reconnect-new")
	snapshot, err := r.ReconnectAuthenticatedPlayer(context.Background(), newConn, "token-hero")
	if err != nil {
		t.Fatalf("reconnect authenticated player: %v", err)
	}
	if snapshot.SceneID != "auth-reconnect-scene" || snapshot.Snapshot == nil {
		t.Fatalf("expected reconnect snapshot for auth-reconnect-scene, got %+v", snapshot)
	}
	if !oldConn.Closed() {
		t.Fatalf("expected old connection to close after authenticated reconnect")
	}

	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"kind\":\"snapshot\"") || !strings.Contains(payloads, "hero-auth") {
		t.Fatalf("expected authenticated reconnect snapshot payload, got %s", payloads)
	}

	if _, err := r.ReconnectAuthenticatedPlayer(context.Background(), connection.NewMemory("bad-auth-reconnect"), "bad-token"); err == nil {
		t.Fatalf("expected invalid reconnect credential to fail")
	}
}

func TestRuntimeMatchmakeCreatesInstanceSceneAndTransfersPlayers(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("lobby", 10*time.Millisecond)
	template := world.NewScene("dungeon-template", 10*time.Millisecond)
	zone := world.NewZone("instance-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"inst-a", "inst-b", "inst-c"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "instance-zone", "lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}
	if _, err := r.Matchmaking().Enqueue("dungeon-queue", []string{"inst-a", "inst-b", "inst-c"}); err != nil {
		t.Fatalf("enqueue party: %v", err)
	}

	instance, matched, err := r.Matchmake("dungeon-queue", matchmaking.MatchProfile{
		ZoneID:          "instance-zone",
		SceneTemplateID: "dungeon-template",
		MinPlayers:      3,
		MaxPlayers:      5,
	})
	if err != nil {
		t.Fatalf("matchmake: %v", err)
	}
	if !matched {
		t.Fatalf("expected players to match into an instance")
	}
	if instance.SceneID == "" || instance.SceneID == "dungeon-template" {
		t.Fatalf("expected dedicated instance scene id, got %s", instance.SceneID)
	}
	if instance.Status != matchmaking.InstanceStatusActive {
		t.Fatalf("expected active instance status, got %s", instance.Status)
	}

	instanceScene := r.World().Scene("instance-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to be created in world")
	}
	if instanceScene.PlayerCount() != 3 {
		t.Fatalf("expected instance scene to hold 3 players, got %d", instanceScene.PlayerCount())
	}
	if lobby.PlayerCount() != 0 {
		t.Fatalf("expected lobby players to transfer out, got %d", lobby.PlayerCount())
	}

	playerCtx := r.Player("inst-a")
	if playerCtx == nil {
		t.Fatalf("expected player context after instance assignment")
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID != "instance-zone" || sceneID != instance.SceneID {
		t.Fatalf("expected player location instance-zone/%s, got %s/%s", instance.SceneID, zoneID, sceneID)
	}

	if err := r.MovePlayer("inst-a", 2, 1); err != nil {
		t.Fatalf("move player in instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	instanceActor := instanceScene.Actor("inst-a")
	if instanceActor == nil {
		t.Fatalf("expected player actor in instance scene")
	}
	x, y := instanceActor.Position()
	if x != 1 || y != 0 {
		t.Fatalf("expected moved actor position (1,0), got (%d,%d)", x, y)
	}
}

func TestRuntimeCreateInstanceDoesNotLeaveHalfProvisionedStateWhenPlayerMissing(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-create-rollback-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-create-rollback-template", 10*time.Millisecond)
	zone := world.NewZone("instance-create-rollback-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("instance-create-rollback-player"), "instance-create-rollback-player", "instance-create-rollback-zone", "instance-create-rollback-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if _, err := r.CreateInstance("instance-create-rollback-zone", "instance-create-rollback-template", []string{"instance-create-rollback-player", "instance-create-rollback-missing"}); err == nil {
		t.Fatalf("expected create instance to fail when one player context is missing")
	}

	playerCtx := r.Player("instance-create-rollback-player")
	if playerCtx == nil {
		t.Fatalf("expected connected player context to remain available")
	}
	if zoneID, sceneID := playerCtx.Location(); zoneID != "instance-create-rollback-zone" || sceneID != "instance-create-rollback-lobby" {
		t.Fatalf("expected player to stay in lobby after failed instance creation, got %s/%s", zoneID, sceneID)
	}
	if lobby.PlayerCount() != 1 {
		t.Fatalf("expected lobby to still contain the connected player, got %d", lobby.PlayerCount())
	}
	if instances := r.Matchmaking().ExportSnapshot().Instances; len(instances) != 0 {
		t.Fatalf("expected failed instance creation to leave no instance metadata, got %+v", instances)
	}
}

func TestRuntimeMatchmakeDoesNotLeaveProvisioningInstanceWhenMatchedPlayerMissing(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("matchmake-rollback-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmake-rollback-template", 10*time.Millisecond)
	zone := world.NewZone("matchmake-rollback-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("matchmake-rollback-player"), "matchmake-rollback-player", "matchmake-rollback-zone", "matchmake-rollback-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if _, err := r.Matchmaking().Enqueue("matchmake-rollback-queue", []string{"matchmake-rollback-player", "matchmake-rollback-missing"}); err != nil {
		t.Fatalf("enqueue queue ticket: %v", err)
	}

	if _, matched, err := r.Matchmake("matchmake-rollback-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmake-rollback-zone",
		SceneTemplateID: "matchmake-rollback-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	}); err == nil || matched {
		t.Fatalf("expected matchmake to fail provisioning when matched player context is missing, matched=%v err=%v", matched, err)
	}

	playerCtx := r.Player("matchmake-rollback-player")
	if playerCtx == nil {
		t.Fatalf("expected connected player context to remain available")
	}
	if zoneID, sceneID := playerCtx.Location(); zoneID != "matchmake-rollback-zone" || sceneID != "matchmake-rollback-lobby" {
		t.Fatalf("expected matched player to stay in lobby after failed provisioning, got %s/%s", zoneID, sceneID)
	}
	if instances := r.Matchmaking().ExportSnapshot().Instances; len(instances) != 0 {
		t.Fatalf("expected failed matchmake provisioning to leave no instance metadata, got %+v", instances)
	}
}

func TestRuntimeStartContextCancelStopsManagedInstanceScene(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("lifecycle-root-lobby", 10*time.Millisecond)
	template := world.NewScene("lifecycle-root-template", 10*time.Millisecond)
	zone := world.NewZone("lifecycle-root-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	defer cancel()
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("lifecycle-root-player"), "lifecycle-root-player", "lifecycle-root-zone", "lifecycle-root-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("lifecycle-root-zone", "lifecycle-root-template", []string{"lifecycle-root-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("lifecycle-root-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected managed instance scene")
	}

	time.Sleep(40 * time.Millisecond)
	before := instanceScene.TickCount()
	if before == 0 {
		t.Fatalf("expected managed instance scene to tick before root context cancellation")
	}

	cancel()

	time.Sleep(80 * time.Millisecond)
	afterCancel := instanceScene.TickCount()
	time.Sleep(50 * time.Millisecond)
	final := instanceScene.TickCount()
	if final != afterCancel {
		t.Fatalf("expected managed instance scene ticks to stop after root context cancellation, afterCancel=%d final=%d", afterCancel, final)
	}
}

func TestRuntimeStopRemainsSafeAfterStartContextCancel(t *testing.T) {
	r := rt.New()
	ctx, cancel := context.WithCancel(context.Background())
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}

	cancel()

	if err := r.Stop(context.Background()); err != nil {
		t.Fatalf("stop after start context cancel: %v", err)
	}
	if err := r.Stop(context.Background()); err != nil {
		t.Fatalf("second stop after start context cancel: %v", err)
	}
}

func TestRuntimeStartContextCancelDoesNotStopManuallyStartedScene(t *testing.T) {
	r := rt.New()
	runtimeCtx, runtimeCancel := context.WithCancel(context.Background())
	if err := r.Start(runtimeCtx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())

	sceneCtx, sceneCancel := context.WithCancel(context.Background())
	defer sceneCancel()
	scene := world.NewScene("manual-lifecycle-scene", 10*time.Millisecond)
	if err := scene.Start(sceneCtx); err != nil {
		t.Fatalf("start manual scene: %v", err)
	}

	time.Sleep(40 * time.Millisecond)
	before := scene.TickCount()
	if before == 0 {
		t.Fatalf("expected manual scene to tick before runtime root context cancellation")
	}

	runtimeCancel()

	time.Sleep(40 * time.Millisecond)
	after := scene.TickCount()
	if after <= before {
		t.Fatalf("expected manually started scene to remain independent, before=%d after=%d", before, after)
	}
}

func TestRuntimeCreatePartyInstanceTransfersWholeParty(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("party-lobby", 10*time.Millisecond)
	template := world.NewScene("party-dungeon-template", 10*time.Millisecond)
	zone := world.NewZone("party-instance-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"party-a", "party-b", "party-c", "party-outside"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "party-instance-zone", "party-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}
	party, err := r.Social().CreateParty("party-a", "party-b", "party-c")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}

	instance, err := r.CreatePartyInstance(party.ID, "party-instance-zone", "party-dungeon-template")
	if err != nil {
		t.Fatalf("create party instance: %v", err)
	}
	if instance.SceneID == "" || instance.SceneID == "party-dungeon-template" {
		t.Fatalf("expected dedicated scene id, got %s", instance.SceneID)
	}

	instanceScene := r.World().Scene("party-instance-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	if instanceScene.PlayerCount() != 3 {
		t.Fatalf("expected party instance scene to hold 3 party members, got %d", instanceScene.PlayerCount())
	}
	if lobby.PlayerCount() != 1 {
		t.Fatalf("expected lobby to keep only outsider, got %d", lobby.PlayerCount())
	}
	if zoneID, sceneID := r.Player("party-b").Location(); zoneID != "party-instance-zone" || sceneID != instance.SceneID {
		t.Fatalf("expected party member in instance scene, got %s/%s", zoneID, sceneID)
	}
	if zoneID, sceneID := r.Player("party-outside").Location(); zoneID != "party-instance-zone" || sceneID != "party-lobby" {
		t.Fatalf("expected outsider to remain in lobby, got %s/%s", zoneID, sceneID)
	}
}

func TestRuntimeTransferPartyMovesMembersOutTogether(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("party-return-lobby", 10*time.Millisecond)
	template := world.NewScene("party-return-template", 10*time.Millisecond)
	zone := world.NewZone("party-return-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"return-a", "return-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "party-return-zone", "party-return-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}
	party, err := r.Social().CreateParty("return-a", "return-b")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	instance, err := r.CreatePartyInstance(party.ID, "party-return-zone", "party-return-template")
	if err != nil {
		t.Fatalf("create party instance: %v", err)
	}

	transferred, err := r.TransferParty(party.ID, "party-return-zone", "party-return-lobby")
	if err != nil {
		t.Fatalf("transfer party back: %v", err)
	}
	if len(transferred) != 2 {
		t.Fatalf("expected 2 transferred party members, got %d", len(transferred))
	}

	instanceScene := r.World().Scene("party-return-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	if instanceScene.PlayerCount() != 0 {
		t.Fatalf("expected instance scene empty after party return, got %d", instanceScene.PlayerCount())
	}
	if lobby.PlayerCount() != 2 {
		t.Fatalf("expected lobby to receive full party back, got %d", lobby.PlayerCount())
	}
}

func TestRuntimeDisconnectInPartyInstanceKeepsSeatForReconnect(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("party-reconnect-lobby", 10*time.Millisecond)
	template := world.NewScene("party-reconnect-template", 10*time.Millisecond)
	zone := world.NewZone("party-reconnect-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("party-reconnect-a"), "party-reconnect-a", "party-reconnect-zone", "party-reconnect-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("party-reconnect-b"), "party-reconnect-b", "party-reconnect-zone", "party-reconnect-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	party, err := r.Social().CreateParty("party-reconnect-a", "party-reconnect-b")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	instance, err := r.CreatePartyInstance(party.ID, "party-reconnect-zone", "party-reconnect-template")
	if err != nil {
		t.Fatalf("create party instance: %v", err)
	}

	if err := r.MovePlayer("party-reconnect-a", 4, 1); err != nil {
		t.Fatalf("move player in instance: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	instanceScene := r.World().Scene("party-reconnect-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	instanceActor := instanceScene.Actor("party-reconnect-a")
	if instanceActor == nil {
		t.Fatalf("expected retained actor in instance scene")
	}
	instanceActor.SetHealth(21)
	beforeCount := instanceScene.PlayerCount()
	if err := r.DisconnectPlayer("party-reconnect-a"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}
	if instanceScene.PlayerCount() != beforeCount {
		t.Fatalf("expected disconnected player actor to stay in instance, before=%d after=%d", beforeCount, instanceScene.PlayerCount())
	}

	newConn := connection.NewMemory("party-reconnect-a-new")
	snapshot, err := r.ReconnectPlayer(newConn, "party-reconnect-a")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}
	if snapshot.SceneID != instance.SceneID || snapshot.Snapshot == nil {
		t.Fatalf("expected reconnect snapshot for instance scene, got %+v", snapshot)
	}
	if playerState := instanceScene.Actor("party-reconnect-a"); playerState == nil || playerState.Health() != 21 {
		t.Fatalf("expected retained instance actor health 21 after reconnect, got %+v", playerState)
	}
	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"kind\":\"snapshot\"") || !strings.Contains(payloads, instance.SceneID) {
		t.Fatalf("expected reconnect payload for retained instance, got %s", payloads)
	}
}

func TestRuntimeReconnectPlayerInInstanceKeepsRecoverableCombatStateAfterDisconnect(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-combat-reconnect-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-combat-reconnect-template", 10*time.Millisecond)
	zone := world.NewZone("instance-combat-reconnect-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	oldConn := connection.NewMemory("instance-combat-reconnect-old")
	if _, err := r.ConnectPlayer(oldConn, "instance-combat-reconnect-player", "instance-combat-reconnect-zone", "instance-combat-reconnect-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("instance-combat-reconnect-zone", "instance-combat-reconnect-template", []string{"instance-combat-reconnect-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("instance-combat-reconnect-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	monster := instanceScene.Enter(world.NewMonster("instance-combat-reconnect-slime", 0, 0, 72))
	if monster == nil {
		t.Fatalf("expected instance monster actor")
	}

	if err := r.Stats().Set("instance-combat-reconnect-player", "mana", stats.Value{Base: 24, Current: 24}); err != nil {
		t.Fatalf("set mana: %v", err)
	}
	if err := r.Skills().Learn("instance-combat-reconnect-player", "meteor", 1); err != nil {
		t.Fatalf("learn meteor: %v", err)
	}
	r.Skills().SetDefinition("meteor", skills.Definition{
		SkillID:  "meteor",
		ManaCost: 8,
		CastTime: 200 * time.Millisecond,
	})
	now := time.Now()
	r.Skills().StartCooldown("instance-combat-reconnect-player", "blink", now, 2*time.Second)
	if err := r.Buffs().Add("instance-combat-reconnect-player", buffs.Entry{
		BuffID:    "instance-combat-reconnect-root",
		Category:  buffs.CategoryControl,
		Control:   buffs.ControlRoot,
		ExpiresAt: time.Now().Add(3 * time.Second),
	}); err != nil {
		t.Fatalf("add root: %v", err)
	}
	if err := r.CastSkill("instance-combat-reconnect-player", "instance-combat-reconnect-slime", "meteor", 16); err != nil {
		t.Fatalf("cast meteor: %v", err)
	}
	r.Skills().StartSharedCooldown("instance-combat-reconnect-player", time.Now(), time.Second)
	time.Sleep(20 * time.Millisecond)

	if err := r.DisconnectPlayer("instance-combat-reconnect-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}

	newConn := connection.NewMemory("instance-combat-reconnect-new")
	snapshot, err := r.ReconnectPlayer(newConn, "instance-combat-reconnect-player")
	if err != nil {
		t.Fatalf("reconnect player: %v", err)
	}
	if snapshot.SceneID != instance.SceneID {
		t.Fatalf("expected reconnect snapshot for instance scene %s, got %s", instance.SceneID, snapshot.SceneID)
	}

	combat, ok := snapshot.PlayerState.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected reconnect snapshot to carry combat state, got %#v", snapshot.PlayerState)
	}
	if combat.Casting != nil {
		t.Fatalf("expected disconnect-based reconnect not to resume interrupted cast, got %+v", combat.Casting)
	}
	if combat.Stage != rt.CombatStageControlled {
		t.Fatalf("expected reconnect combat snapshot to stay controlled because root is recoverable, got %+v", combat)
	}
	if len(combat.Controls) != 1 || combat.Controls[0].Control != buffs.ControlRoot {
		t.Fatalf("expected reconnect combat snapshot to keep root control, got %+v", combat.Controls)
	}
	if combat.SharedCooldownReadyAt.IsZero() || !combat.SharedCooldownReadyAt.After(time.Now()) {
		t.Fatalf("expected reconnect combat snapshot to keep shared cooldown, got %+v", combat)
	}
	if !combat.SkillCooldownReadyAt["blink"].After(time.Now()) {
		t.Fatalf("expected reconnect combat snapshot to keep blink cooldown, got %+v", combat.SkillCooldownReadyAt)
	}
	// 断线清理会释放会话级战斗迁移记录：可恢复的战斗态来自 buffs/skills 服务，
	// 但“上一轮会话最后发生了什么迁移”属于单次会话诊断信息，不应跨会话保留。
	if combat.LastTransition != nil {
		t.Fatalf("expected disconnect cleanup not to carry stale combat transition, got %+v", combat.LastTransition)
	}

	decision, ok := r.LastStateSyncDecision("instance-combat-reconnect-player")
	if !ok {
		t.Fatalf("expected reconnect to update latest state sync decision view")
	}
	if decision.SceneID != instance.SceneID || decision.Decision.CorrectionVersion != snapshot.Version {
		t.Fatalf("expected reconnect decision to point at instance snapshot, got %+v", decision)
	}

	payloads := joinPayloads(newConn.Outbox())
	if !strings.Contains(payloads, "\"kind\":\"snapshot\"") || !strings.Contains(payloads, instance.SceneID) {
		t.Fatalf("expected reconnect payload for instance snapshot, got %s", payloads)
	}
	// 断线清理会释放会话级战斗迁移记录；场景事件回放里仍可能看到断线时的施法中断事件，
	// 但玩家态快照不应再携带上一轮会话的 lastTransition。
	if !strings.Contains(payloads, "\"playerState\"") || strings.Contains(payloads, "\"lastTransition\"") {
		t.Fatalf("expected reconnect payload to rebuild combat state without stale last transition, got %s", payloads)
	}
	if strings.Contains(payloads, "\"casting\":") {
		t.Fatalf("expected reconnect snapshot payload not to resume interrupted cast details, got %s", payloads)
	}
}

func TestRuntimeInstanceEncounterCompletesBossAndSettlesReward(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-template", 10*time.Millisecond)
	zone := world.NewZone("encounter-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"encounter-a", "encounter-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-zone", "encounter-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}
	instance, err := r.CreateInstance("encounter-zone", "encounter-template", []string{"encounter-a", "encounter-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}

	progress, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 2,
		BossID:     "boss-encounter-1",
	})
	if err != nil {
		t.Fatalf("start instance encounter: %v", err)
	}
	if progress.CurrentWave != 1 {
		t.Fatalf("expected first wave after start, got %+v", progress)
	}

	if _, err := r.AdvanceInstanceWave(instance.ID); err != nil {
		t.Fatalf("advance wave: %v", err)
	}

	progress, err = r.CompleteInstanceBoss(instance.ID, "boss-encounter-1", economy.Reward{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 80}},
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("complete instance boss: %v", err)
	}
	if progress.Status != instances.StatusVictory || !progress.BossDefeated {
		t.Fatalf("expected victory after boss completion, got %+v", progress)
	}
	if r.Economy().Balance("encounter-a", "gold") != 80 || r.Economy().Balance("encounter-b", "gold") != 80 {
		t.Fatalf("expected reward gold for both players, got a=%d b=%d", r.Economy().Balance("encounter-a", "gold"), r.Economy().Balance("encounter-b", "gold"))
	}
	if r.Inventory().Count("encounter-a", "potion") != 2 || r.Inventory().Count("encounter-b", "potion") != 2 {
		t.Fatalf("expected reward items for both players, got a=%d b=%d", r.Inventory().Count("encounter-a", "potion"), r.Inventory().Count("encounter-b", "potion"))
	}
}

func TestRuntimeInstanceEncounterScriptReceivesWaveAndBossHooks(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-script-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-script-template", 10*time.Millisecond)
	zone := world.NewZone("encounter-script-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	spy := &runtimeInstanceEncounterScriptSpy{}
	r.SetInstanceEncounterScript("encounter-script-template", spy.script())

	for _, playerID := range []string{"encounter-script-a", "encounter-script-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-script-zone", "encounter-script-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("encounter-script-zone", "encounter-script-template", []string{"encounter-script-a", "encounter-script-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    2,
		BossID:        "encounter-script-boss",
		CombatContext: "encounter_script_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.AdvanceInstanceWave(instance.ID); err != nil {
		t.Fatalf("advance wave: %v", err)
	}
	if _, err := r.CompleteInstanceBoss(instance.ID, "encounter-script-boss", economy.Reward{}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	calls, contexts := spy.snapshot()
	if !reflect.DeepEqual(calls, []string{"started", "wave_advanced", "boss_completed"}) {
		t.Fatalf("expected script hook order, got %+v", calls)
	}
	if len(contexts) != 3 {
		t.Fatalf("expected 3 hook contexts, got %d", len(contexts))
	}
	if contexts[0].Instance.ID != instance.ID || contexts[0].Progress.CurrentWave != 1 {
		t.Fatalf("expected start hook to receive first-wave progress, got %+v", contexts[0])
	}
	if contexts[1].Progress.CurrentWave != 2 || contexts[1].Progress.Status != instances.StatusActive {
		t.Fatalf("expected wave hook to receive advanced progress, got %+v", contexts[1].Progress)
	}
	if contexts[2].Progress.Status != instances.StatusVictory || !contexts[2].Progress.BossDefeated {
		t.Fatalf("expected boss hook to receive victory progress, got %+v", contexts[2].Progress)
	}
	if contexts[2].Progress.CombatContext != "encounter_script_context" {
		t.Fatalf("expected boss hook to inherit combat context, got %+v", contexts[2].Progress)
	}
}

func TestRuntimeInstanceEncounterScriptReceivesFailureAndCloseHooks(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-script-close-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-script-close-template", 10*time.Millisecond)
	zone := world.NewZone("encounter-script-close-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	spy := &runtimeInstanceEncounterScriptSpy{}
	r.SetInstanceEncounterScript("encounter-script-close-template", spy.script())

	for _, playerID := range []string{"encounter-script-close-a", "encounter-script-close-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-script-close-zone", "encounter-script-close-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("encounter-script-close-zone", "encounter-script-close-template", []string{"encounter-script-close-a", "encounter-script-close-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "encounter-script-close-boss",
		CombatContext: "encounter_script_close_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "party_wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}
	if _, err := r.CloseInstanceRoom(instance.ID, "encounter-script-close-zone", "encounter-script-close-lobby"); err != nil {
		t.Fatalf("close instance room: %v", err)
	}

	calls, contexts := spy.snapshot()
	if !reflect.DeepEqual(calls, []string{"started", "failed", "closing", "closed"}) {
		t.Fatalf("expected script hook order, got %+v", calls)
	}
	if len(contexts) != 4 {
		t.Fatalf("expected 4 hook contexts, got %d", len(contexts))
	}
	if contexts[1].Progress.Status != instances.StatusDefeat || contexts[1].Progress.FailureReason != "party_wipe" {
		t.Fatalf("expected failed hook to receive defeat progress, got %+v", contexts[1].Progress)
	}
	if contexts[2].Progress.Status != instances.StatusClosing || contexts[2].Progress.CloseResult == nil {
		t.Fatalf("expected closing hook to receive closing progress, got %+v", contexts[2].Progress)
	}
	if contexts[3].Progress.Status != instances.StatusClosed || contexts[3].Progress.CloseResult == nil {
		t.Fatalf("expected closed hook to receive closed progress, got %+v", contexts[3].Progress)
	}
	if contexts[3].Progress.CloseResult.CombatContext != "encounter_script_close_context" {
		t.Fatalf("expected closed hook to retain close combat context, got %+v", contexts[3].Progress.CloseResult)
	}
}

func TestRuntimeResetInstanceEncounterClearsProgressAndThreatTables(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-template", 10*time.Millisecond)
	zone := world.NewZone("encounter-reset-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"encounter-reset-a", "encounter-reset-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-reset-zone", "encounter-reset-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("encounter-reset-zone", "encounter-reset-template", []string{"encounter-reset-a", "encounter-reset-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if monster := instanceScene.Enter(world.NewMonster("encounter-reset-slime", 0, 0, 88)); monster == nil {
		t.Fatalf("expected encounter monster")
	}

	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    3,
		BossID:        "encounter-reset-boss",
		CombatContext: "encounter_reset_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.AdvanceInstanceWave(instance.ID); err != nil {
		t.Fatalf("advance wave: %v", err)
	}
	if err := r.AddThreat("encounter-reset-zone", instance.SceneID, "encounter-reset-slime", "encounter-reset-a", 11); err != nil {
		t.Fatalf("add threat: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "party_wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	progress, err := r.ResetInstanceEncounter(instance.ID)
	if err != nil {
		t.Fatalf("reset encounter: %v", err)
	}
	if progress.Status != instances.StatusActive || progress.CurrentWave != 1 {
		t.Fatalf("expected reset encounter to return to first active wave, got %+v", progress)
	}
	if progress.BossDefeated || progress.FailureReason != "" || progress.CloseResult != nil || progress.BossResult != nil {
		t.Fatalf("expected reset encounter to clear terminal fields, got %+v", progress)
	}
	if progress.CombatContext != "encounter_reset_context" || progress.TotalWaves != 3 || progress.BossID != "encounter-reset-boss" {
		t.Fatalf("expected reset encounter to preserve base config, got %+v", progress)
	}

	snapshot, err := r.ThreatSnapshot("encounter-reset-zone", instance.SceneID, "encounter-reset-slime")
	if err != nil {
		t.Fatalf("threat snapshot after reset: %v", err)
	}
	if len(snapshot) != 0 {
		t.Fatalf("expected reset encounter to clear threat tables, got %+v", snapshot)
	}
}

func TestRuntimeResetInstanceEncounterRestoresTemplateMonstersAndRemovesSummons(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-restore-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-restore-template", 10*time.Millisecond)
	if actor := template.Enter(world.NewMonster("encounter-reset-restore-boss", 5, 6, 280)); actor == nil {
		t.Fatalf("expected template boss actor")
	}
	zone := world.NewZone("encounter-reset-restore-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"encounter-reset-restore-a", "encounter-reset-restore-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-reset-restore-zone", "encounter-reset-restore-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("encounter-reset-restore-zone", "encounter-reset-restore-template", []string{"encounter-reset-restore-a", "encounter-reset-restore-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-restore-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	boss := instanceScene.Actor("encounter-reset-restore-boss")
	if boss == nil {
		t.Fatalf("expected cloned boss actor")
	}

	boss.SetPosition(21, 22)
	boss.SetHealth(17)
	boss.SetShield(13)
	boss.SetBarrier(9)
	if summon := instanceScene.Enter(world.NewMonster("encounter-reset-restore-summon", 1, 1, 30)); summon == nil {
		t.Fatalf("expected summon actor")
	}
	if err := r.AddThreat("encounter-reset-restore-zone", instance.SceneID, "encounter-reset-restore-boss", "encounter-reset-restore-a", 15); err != nil {
		t.Fatalf("add threat: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    2,
		BossID:        "encounter-reset-restore-boss",
		CombatContext: "encounter_reset_restore_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}

	boss = instanceScene.Actor("encounter-reset-restore-boss")
	if boss == nil {
		t.Fatalf("expected template boss after reset")
	}
	x, y := boss.Position()
	if x != 5 || y != 6 || boss.Health() != 280 || boss.MaxHealth() != 280 || !boss.Alive() {
		t.Fatalf("expected boss restored to template state, got pos=(%d,%d) hp=%d max=%d alive=%v", x, y, boss.Health(), boss.MaxHealth(), boss.Alive())
	}
	if boss.Shield() != 0 || boss.Barrier() != 0 {
		t.Fatalf("expected boss defensive layers reset, got shield=%d barrier=%d", boss.Shield(), boss.Barrier())
	}
	if instanceScene.Actor("encounter-reset-restore-summon") != nil {
		t.Fatalf("expected non-template summon removed on reset")
	}
}

func TestRuntimeResetInstanceEncounterTriggersResetScriptHook(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-script-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-script-template", 10*time.Millisecond)
	zone := world.NewZone("encounter-reset-script-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	spy := &runtimeInstanceEncounterScriptSpy{}
	r.SetInstanceEncounterScript("encounter-reset-script-template", spy.script())

	for _, playerID := range []string{"encounter-reset-script-a", "encounter-reset-script-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-reset-script-zone", "encounter-reset-script-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("encounter-reset-script-zone", "encounter-reset-script-template", []string{"encounter-reset-script-a", "encounter-reset-script-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    2,
		BossID:        "encounter-reset-script-boss",
		CombatContext: "encounter_reset_script_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}
	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}

	calls, contexts := spy.snapshot()
	if !reflect.DeepEqual(calls, []string{"started", "failed", "reset"}) {
		t.Fatalf("expected reset hook order, got %+v", calls)
	}
	if len(contexts) != 3 {
		t.Fatalf("expected 3 hook contexts, got %d", len(contexts))
	}
	if contexts[2].Progress.Status != instances.StatusActive || contexts[2].Progress.CurrentWave != 1 {
		t.Fatalf("expected reset hook to receive first active wave, got %+v", contexts[2].Progress)
	}
	if contexts[2].Progress.FailureReason != "" || contexts[2].Progress.CloseResult != nil {
		t.Fatalf("expected reset hook to receive cleared terminal state, got %+v", contexts[2].Progress)
	}
}

func TestRuntimeResetInstanceEncounterBroadcastsResetPayload(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-broadcast-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-broadcast-template", 10*time.Millisecond)
	zone := world.NewZone("encounter-reset-broadcast-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("encounter-reset-broadcast-a")
	connB := connection.NewMemory("encounter-reset-broadcast-b")
	if _, err := r.ConnectPlayer(connA, "encounter-reset-broadcast-a", "encounter-reset-broadcast-zone", "encounter-reset-broadcast-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "encounter-reset-broadcast-b", "encounter-reset-broadcast-zone", "encounter-reset-broadcast-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	instance, err := r.CreateInstance("encounter-reset-broadcast-zone", "encounter-reset-broadcast-template", []string{"encounter-reset-broadcast-a", "encounter-reset-broadcast-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    2,
		BossID:        "encounter-reset-broadcast-boss",
		CombatContext: "encounter_reset_broadcast_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	delivered, err := r.ResetInstanceEncounter(instance.ID)
	if err != nil {
		t.Fatalf("reset encounter: %v", err)
	}
	if delivered.Status != instances.StatusActive || delivered.CurrentWave != 1 {
		t.Fatalf("expected active first wave after reset, got %+v", delivered)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"instance.reset\"") || !strings.Contains(payloadsA, instance.ID) || !strings.Contains(payloadsA, "\"currentWave\":1") {
		t.Fatalf("expected reset payload for player a, got %s", payloadsA)
	}
	if !strings.Contains(payloadsA, "\"combatContext\":\"encounter_reset_broadcast_context\"") {
		t.Fatalf("expected reset payload to keep combat context, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"instance.reset\"") || !strings.Contains(payloadsB, "\"status\":\"active\"") {
		t.Fatalf("expected reset payload for player b, got %s", payloadsB)
	}
}

func TestRuntimeResetInstanceEncounterRepositionsPlayersToConfiguredSpawnPoints(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-player-reposition-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-player-reposition-template", 10*time.Millisecond)
	template.SetNavigationGrid(navigation.NewGridMap(20, 20, nil))
	template.SetPlayerSpawnPoints([]navigation.Coord{
		{X: 6, Y: 6},
		{X: 7, Y: 6},
	})
	zone := world.NewZone("encounter-reset-player-reposition-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"encounter-reset-player-reposition-a", "encounter-reset-player-reposition-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "encounter-reset-player-reposition-zone", "encounter-reset-player-reposition-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("encounter-reset-player-reposition-zone", "encounter-reset-player-reposition-template", []string{"encounter-reset-player-reposition-a", "encounter-reset-player-reposition-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-player-reposition-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "encounter-reset-player-reposition-boss",
		CombatContext: "encounter_reset_player_reposition_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	instanceScene.Actor("encounter-reset-player-reposition-a").SetPosition(15, 15)
	instanceScene.Actor("encounter-reset-player-reposition-b").SetPosition(16, 16)

	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}

	if x, y := instanceScene.Actor("encounter-reset-player-reposition-a").Position(); x != 6 || y != 6 {
		t.Fatalf("expected player a to return to first configured spawn point, got (%d,%d)", x, y)
	}
	if x, y := instanceScene.Actor("encounter-reset-player-reposition-b").Position(); x != 7 || y != 6 {
		t.Fatalf("expected player b to return to second configured spawn point, got (%d,%d)", x, y)
	}
	if x, y := instanceScene.Actor("encounter-reset-player-reposition-a").SpawnPosition(); x != 6 || y != 6 {
		t.Fatalf("expected player a spawn baseline to update to reset point, got (%d,%d)", x, y)
	}
	if x, y := instanceScene.Actor("encounter-reset-player-reposition-b").SpawnPosition(); x != 7 || y != 6 {
		t.Fatalf("expected player b spawn baseline to update to reset point, got (%d,%d)", x, y)
	}
}

func TestRuntimeResetInstanceEncounterRefreshesSpawnBaselineForLaterRevive(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-revive-baseline-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-revive-baseline-template", 10*time.Millisecond)
	template.SetNavigationGrid(navigation.NewGridMap(20, 20, nil))
	template.SetPlayerSpawnPoints([]navigation.Coord{{X: 9, Y: 4}})
	zone := world.NewZone("encounter-reset-revive-baseline-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("encounter-reset-revive-baseline-player"), "encounter-reset-revive-baseline-player", "encounter-reset-revive-baseline-zone", "encounter-reset-revive-baseline-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("encounter-reset-revive-baseline-zone", "encounter-reset-revive-baseline-template", []string{"encounter-reset-revive-baseline-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-revive-baseline-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "encounter-reset-revive-baseline-boss",
		CombatContext: "encounter_reset_revive_baseline_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	playerActor := instanceScene.Actor("encounter-reset-revive-baseline-player")
	playerActor.SetPosition(14, 14)
	playerActor.SetSpawnPosition(1, 1)

	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}

	playerActor = instanceScene.Actor("encounter-reset-revive-baseline-player")
	playerActor.SetHealth(0)
	playerActor.SetPosition(12, 12)
	if err := r.RevivePlayer("encounter-reset-revive-baseline-player"); err != nil {
		t.Fatalf("revive player: %v", err)
	}
	waitForRuntimeCondition(t, time.Second, func() bool {
		actor := instanceScene.Actor("encounter-reset-revive-baseline-player")
		if actor == nil || !actor.Alive() {
			return false
		}
		x, y := actor.Position()
		return x == 9 && y == 4
	})
}

func TestRuntimeResetInstanceEncounterUsesFixedPlacementPolicy(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-fixed-policy-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-fixed-policy-template", 10*time.Millisecond)
	template.SetNavigationGrid(navigation.NewGridMap(20, 20, nil))
	zone := world.NewZone("encounter-reset-fixed-policy-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)
	r.SetSceneInstanceResetPlayerPlacement("encounter-reset-fixed-policy-zone", "encounter-reset-fixed-policy-template", rt.InstanceResetPlayerPlacementPolicy{
		Mode: rt.InstanceResetPlayerPlacementFixed,
		X:    11,
		Y:    12,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("encounter-reset-fixed-policy-player"), "encounter-reset-fixed-policy-player", "encounter-reset-fixed-policy-zone", "encounter-reset-fixed-policy-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("encounter-reset-fixed-policy-zone", "encounter-reset-fixed-policy-template", []string{"encounter-reset-fixed-policy-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-fixed-policy-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "encounter-reset-fixed-policy-boss",
		CombatContext: "encounter_reset_fixed_policy_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	instanceScene.Actor("encounter-reset-fixed-policy-player").SetPosition(17, 18)

	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}

	if x, y := instanceScene.Actor("encounter-reset-fixed-policy-player").Position(); x != 11 || y != 12 {
		t.Fatalf("expected fixed reset placement policy to reposition player, got (%d,%d)", x, y)
	}
}

func TestRuntimeResetInstanceEncounterClearsPendingMoveToTask(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-moveto-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-moveto-template", 10*time.Millisecond)
	template.SetNavigationGrid(navigation.NewGridMap(30, 30, nil))
	template.SetPlayerSpawnPoints([]navigation.Coord{{X: 2, Y: 2}})
	zone := world.NewZone("encounter-reset-moveto-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("encounter-reset-moveto-player"), "encounter-reset-moveto-player", "encounter-reset-moveto-zone", "encounter-reset-moveto-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("encounter-reset-moveto-zone", "encounter-reset-moveto-template", []string{"encounter-reset-moveto-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-moveto-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "encounter-reset-moveto-boss",
		CombatContext: "encounter_reset_moveto_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	if err := r.MovePlayerTo("encounter-reset-moveto-player", 25, 25); err != nil {
		t.Fatalf("start move-to task: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	beforeResetX, beforeResetY := instanceScene.Actor("encounter-reset-moveto-player").Position()
	if beforeResetX == 2 && beforeResetY == 2 {
		t.Fatalf("expected player to start leaving spawn before reset, got (%d,%d)", beforeResetX, beforeResetY)
	}

	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}
	if x, y := instanceScene.Actor("encounter-reset-moveto-player").Position(); x != 2 || y != 2 {
		t.Fatalf("expected reset to return player to spawn before observing lingering move task, got (%d,%d)", x, y)
	}

	time.Sleep(220 * time.Millisecond)
	if x, y := instanceScene.Actor("encounter-reset-moveto-player").Position(); x != 2 || y != 2 {
		t.Fatalf("expected reset to clear lingering move-to task, got (%d,%d)", x, y)
	}
}

func TestRuntimeResetInstanceEncounterInterruptsActiveSkillCast(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("encounter-reset-cast-lobby", 10*time.Millisecond)
	template := world.NewScene("encounter-reset-cast-template", 10*time.Millisecond)
	template.SetNavigationGrid(navigation.NewGridMap(20, 20, nil))
	template.SetPlayerSpawnPoints([]navigation.Coord{{X: 4, Y: 4}})
	zone := world.NewZone("encounter-reset-cast-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	conn := connection.NewMemory("encounter-reset-cast-player")
	if _, err := r.ConnectPlayer(conn, "encounter-reset-cast-player", "encounter-reset-cast-zone", "encounter-reset-cast-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("encounter-reset-cast-zone", "encounter-reset-cast-template", []string{"encounter-reset-cast-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("encounter-reset-cast-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if monster := instanceScene.Enter(world.NewMonster("encounter-reset-cast-slime", 5, 4, 80)); monster == nil {
		t.Fatalf("expected test monster")
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "encounter-reset-cast-boss",
		CombatContext: "encounter_reset_cast_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	if err := r.Skills().Learn("encounter-reset-cast-player", "encounter-reset-cast-meteor", 1); err != nil {
		t.Fatalf("learn skill: %v", err)
	}
	r.Skills().SetDefinition("encounter-reset-cast-meteor", skills.Definition{
		SkillID:  "encounter-reset-cast-meteor",
		CastTime: 250 * time.Millisecond,
	})
	if err := r.CastSkill("encounter-reset-cast-player", "encounter-reset-cast-slime", "encounter-reset-cast-meteor", 16); err != nil {
		t.Fatalf("cast skill: %v", err)
	}

	waitForRuntimeCondition(t, 200*time.Millisecond, func() bool {
		return r.BuildCombatStateSnapshot("encounter-reset-cast-player").Casting != nil
	})

	if _, err := r.ResetInstanceEncounter(instance.ID); err != nil {
		t.Fatalf("reset encounter: %v", err)
	}

	snapshot := r.BuildCombatStateSnapshot("encounter-reset-cast-player")
	if snapshot.Casting != nil {
		t.Fatalf("expected reset to interrupt active cast, got %+v", snapshot.Casting)
	}
	if snapshot.LastTransition == nil || snapshot.LastTransition.Reason != "instance_reset" {
		t.Fatalf("expected reset interrupt to record instance_reset transition, got %+v", snapshot.LastTransition)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "instance_reset") || (!strings.Contains(payloads, "actor_cast_interrupted") && !strings.Contains(payloads, "combat_state_transition")) {
		t.Fatalf("expected reset to surface instance_reset cast interruption semantics, got %s", payloads)
	}
}

func TestRuntimeBroadcastsInstanceResultAndClosesRoom(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("room-close-lobby", 10*time.Millisecond)
	template := world.NewScene("room-close-template", 10*time.Millisecond)
	zone := world.NewZone("room-close-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("room-close-a")
	connB := connection.NewMemory("room-close-b")
	if _, err := r.ConnectPlayer(connA, "room-close-a", "room-close-zone", "room-close-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "room-close-b", "room-close-zone", "room-close-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("room-close-zone", "room-close-template", []string{"room-close-a", "room-close-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 1,
		BossID:     "boss-room-close",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBoss(instance.ID, "boss-room-close", economy.Reward{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 30}},
	}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	delivered, err := r.BroadcastInstanceResult(instance.ID)
	if err != nil {
		t.Fatalf("broadcast instance result: %v", err)
	}
	if delivered != 2 {
		t.Fatalf("expected result broadcast to deliver to 2 players, got %d", delivered)
	}

	progress, err := r.CloseInstanceRoom(instance.ID, "room-close-zone", "room-close-lobby")
	if err != nil {
		t.Fatalf("close instance room: %v", err)
	}
	if progress.Status != instances.StatusClosed {
		t.Fatalf("expected closed instance progress, got %+v", progress)
	}
	if r.World().Scene("room-close-zone", instance.SceneID) != nil {
		t.Fatalf("expected instance scene to be removed from world after close")
	}
	if zoneID, sceneID := r.Player("room-close-a").Location(); zoneID != "room-close-zone" || sceneID != "room-close-lobby" {
		t.Fatalf("expected player a back to lobby, got %s/%s", zoneID, sceneID)
	}
	if zoneID, sceneID := r.Player("room-close-b").Location(); zoneID != "room-close-zone" || sceneID != "room-close-lobby" {
		t.Fatalf("expected player b back to lobby, got %s/%s", zoneID, sceneID)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"instance.result\"") || !strings.Contains(payloadsA, "\"status\":\"victory\"") {
		t.Fatalf("expected result payload for player a, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"instance.result\"") || !strings.Contains(payloadsB, instance.ID) {
		t.Fatalf("expected result payload for player b, got %s", payloadsB)
	}
}

func TestRuntimeCloseInstanceRoomWithResultBroadcastsClosedPayload(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("room-close-result-lobby", 10*time.Millisecond)
	template := world.NewScene("room-close-result-template", 10*time.Millisecond)
	zone := world.NewZone("room-close-result-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("room-close-result-a")
	connB := connection.NewMemory("room-close-result-b")
	if _, err := r.ConnectPlayer(connA, "room-close-result-a", "room-close-result-zone", "room-close-result-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "room-close-result-b", "room-close-result-zone", "room-close-result-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("room-close-result-zone", "room-close-result-template", []string{"room-close-result-a", "room-close-result-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "boss-room-close-result",
		CombatContext: "boss_raid_close",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBoss(instance.ID, "boss-room-close-result", economy.Reward{}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	progress, err := r.CloseInstanceRoomWithResult(instance.ID, instances.CloseResult{
		Reason:        instances.CloseReasonCompleted,
		ReturnZoneID:  "room-close-result-zone",
		ReturnSceneID: "room-close-result-lobby",
	})
	if err != nil {
		t.Fatalf("close instance room with result: %v", err)
	}
	if progress.Status != instances.StatusClosed {
		t.Fatalf("expected closed progress, got %+v", progress)
	}
	if progress.CloseResult == nil || progress.CloseResult.Reason != instances.CloseReasonCompleted {
		t.Fatalf("expected structured close result, got %+v", progress.CloseResult)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"instance.closed\"") || !strings.Contains(payloadsA, "\"reason\":\"completed\"") || !strings.Contains(payloadsA, "\"returnSceneId\":\"room-close-result-lobby\"") {
		t.Fatalf("expected closed payload for player a, got %s", payloadsA)
	}
	if strings.Count(payloadsA, "\"combatContext\":\"boss_raid_close\"") < 2 {
		t.Fatalf("expected closed payload to expose top-level and nested combat context, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"instance.closed\"") || !strings.Contains(payloadsB, instance.ID) {
		t.Fatalf("expected closed payload for player b, got %s", payloadsB)
	}
}

func TestRuntimeFailInstanceEncounterBroadcastsDefeatResultAndFailedClose(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-fail-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-fail-template", 10*time.Millisecond)
	zone := world.NewZone("instance-fail-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("instance-fail-a")
	connB := connection.NewMemory("instance-fail-b")
	if _, err := r.ConnectPlayer(connA, "instance-fail-a", "instance-fail-zone", "instance-fail-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "instance-fail-b", "instance-fail-zone", "instance-fail-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("instance-fail-zone", "instance-fail-template", []string{"instance-fail-a", "instance-fail-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    2,
		BossID:        "instance-fail-boss",
		CombatContext: "instance_fail_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := r.FailInstanceEncounter(instance.ID, "party_wipe")
	if err != nil {
		t.Fatalf("fail instance encounter: %v", err)
	}
	if progress.Status != instances.StatusDefeat || progress.FailureReason != "party_wipe" {
		t.Fatalf("expected defeat progress with failure reason, got %+v", progress)
	}

	delivered, err := r.BroadcastInstanceResult(instance.ID)
	if err != nil {
		t.Fatalf("broadcast instance result: %v", err)
	}
	if delivered != 2 {
		t.Fatalf("expected defeat result to deliver to 2 players, got %d", delivered)
	}

	progress, err = r.CloseInstanceRoom(instance.ID, "instance-fail-zone", "instance-fail-lobby")
	if err != nil {
		t.Fatalf("close failed instance room: %v", err)
	}
	if progress.Status != instances.StatusClosed {
		t.Fatalf("expected failed instance to close, got %+v", progress)
	}
	if progress.CloseResult == nil || progress.CloseResult.Reason != instances.CloseReasonFailed {
		t.Fatalf("expected failed close reason, got %+v", progress.CloseResult)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"instance.result\"") || !strings.Contains(payloadsA, "\"status\":\"defeat\"") || !strings.Contains(payloadsA, "\"reason\":\"party_wipe\"") {
		t.Fatalf("expected defeat result payload for player a, got %s", payloadsA)
	}
	if !strings.Contains(payloadsA, "\"route\":\"instance.closed\"") || !strings.Contains(payloadsA, "\"reason\":\"failed\"") {
		t.Fatalf("expected failed close payload for player a, got %s", payloadsA)
	}
}

func TestRuntimeCloseInstanceRoomDoesNotPartiallyTransferPlayersWhenMetadataContainsMissingPlayer(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-close-rollback-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-close-rollback-template", 10*time.Millisecond)
	zone := world.NewZone("instance-close-rollback-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("instance-close-rollback-a"), "instance-close-rollback-a", "instance-close-rollback-zone", "instance-close-rollback-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("instance-close-rollback-b"), "instance-close-rollback-b", "instance-close-rollback-zone", "instance-close-rollback-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	instance, err := r.CreateInstance("instance-close-rollback-zone", "instance-close-rollback-template", []string{"instance-close-rollback-a", "instance-close-rollback-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "instance-close-rollback-boss",
		CombatContext: "instance_close_rollback_context",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}

	snapshot := r.Matchmaking().ExportSnapshot()
	for i := range snapshot.Instances {
		if snapshot.Instances[i].ID != instance.ID {
			continue
		}
		snapshot.Instances[i].PlayerIDs = []string{"instance-close-rollback-a", "instance-close-rollback-missing"}
	}
	if err := r.Matchmaking().ImportSnapshot(snapshot); err != nil {
		t.Fatalf("import tampered matchmaking snapshot: %v", err)
	}

	if _, err := r.CloseInstanceRoom(instance.ID, "instance-close-rollback-zone", "instance-close-rollback-lobby"); err == nil {
		t.Fatalf("expected close instance room to fail when metadata references missing player")
	}

	playerA := r.Player("instance-close-rollback-a")
	if playerA == nil {
		t.Fatalf("expected player a context")
	}
	if zoneID, sceneID := playerA.Location(); zoneID != "instance-close-rollback-zone" || sceneID != instance.SceneID {
		t.Fatalf("expected player a to remain in instance after failed close, got %s/%s", zoneID, sceneID)
	}
	if lobby.PlayerCount() != 0 {
		t.Fatalf("expected failed close not to partially return players to lobby, got %d", lobby.PlayerCount())
	}
	progress, ok := r.Instances().Snapshot(instance.ID)
	if !ok {
		t.Fatalf("expected instance progress snapshot after failed close")
	}
	if progress.Status != instances.StatusDefeat {
		t.Fatalf("expected failed close to keep defeat status, got %+v", progress)
	}
}

func TestRuntimeAbortInstanceRoomClosesActiveEncounterWithAbortedReason(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-abort-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-abort-template", 10*time.Millisecond)
	zone := world.NewZone("instance-abort-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("instance-abort-a")
	connB := connection.NewMemory("instance-abort-b")
	if _, err := r.ConnectPlayer(connA, "instance-abort-a", "instance-abort-zone", "instance-abort-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "instance-abort-b", "instance-abort-zone", "instance-abort-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("instance-abort-zone", "instance-abort-template", []string{"instance-abort-a", "instance-abort-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 1,
		BossID:     "instance-abort-boss",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := r.AbortInstanceRoom(instance.ID, "instance-abort-zone", "instance-abort-lobby", "gm_abort")
	if err != nil {
		t.Fatalf("abort instance room: %v", err)
	}
	if progress.Status != instances.StatusClosed {
		t.Fatalf("expected aborted room to close, got %+v", progress)
	}
	if progress.FailureReason != "gm_abort" {
		t.Fatalf("expected aborted room to preserve failure reason, got %+v", progress)
	}
	if progress.CloseResult == nil || progress.CloseResult.Reason != instances.CloseReasonAborted {
		t.Fatalf("expected aborted close reason, got %+v", progress.CloseResult)
	}
	if r.World().Scene("instance-abort-zone", instance.SceneID) != nil {
		t.Fatalf("expected aborted instance scene to be removed from world")
	}
	if zoneID, sceneID := r.Player("instance-abort-a").Location(); zoneID != "instance-abort-zone" || sceneID != "instance-abort-lobby" {
		t.Fatalf("expected player a back to abort lobby, got %s/%s", zoneID, sceneID)
	}
	if zoneID, sceneID := r.Player("instance-abort-b").Location(); zoneID != "instance-abort-zone" || sceneID != "instance-abort-lobby" {
		t.Fatalf("expected player b back to abort lobby, got %s/%s", zoneID, sceneID)
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"instance.closed\"") || !strings.Contains(payloadsA, "\"reason\":\"aborted\"") {
		t.Fatalf("expected aborted close payload for player a, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"instance.closed\"") || !strings.Contains(payloadsB, instance.ID) {
		t.Fatalf("expected aborted close payload for player b, got %s", payloadsB)
	}
}

func TestRuntimeCloseInstanceRoomClearsThreatTablesBeforeRemovingScene(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-threat-reset-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-threat-reset-template", 10*time.Millisecond)
	zone := world.NewZone("instance-threat-reset-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("instance-threat-reset-a")
	connB := connection.NewMemory("instance-threat-reset-b")
	if _, err := r.ConnectPlayer(connA, "instance-threat-reset-a", "instance-threat-reset-zone", "instance-threat-reset-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "instance-threat-reset-b", "instance-threat-reset-zone", "instance-threat-reset-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	instance, err := r.CreateInstance("instance-threat-reset-zone", "instance-threat-reset-template", []string{"instance-threat-reset-a", "instance-threat-reset-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.World().Scene("instance-threat-reset-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene to exist")
	}
	monster := instanceScene.Enter(world.NewMonster("instance-threat-reset-slime", 0, 0, 72))
	if monster == nil {
		t.Fatalf("expected instance monster actor")
	}
	if err := r.AddThreat("instance-threat-reset-zone", instance.SceneID, "instance-threat-reset-slime", "instance-threat-reset-a", 9); err != nil {
		t.Fatalf("add threat: %v", err)
	}

	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "instance-threat-reset-boss",
		CombatContext: "instance_threat_reset",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "reset_room"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}
	if _, err := r.CloseInstanceRoom(instance.ID, "instance-threat-reset-zone", "instance-threat-reset-lobby"); err != nil {
		t.Fatalf("close instance room: %v", err)
	}

	snapshot := instanceScene.ThreatSnapshot("instance-threat-reset-slime")
	if len(snapshot) != 0 {
		t.Fatalf("expected close instance room to clear retained scene threat snapshot, got %+v", snapshot)
	}
}

func TestRuntimeBroadcastsStructuredBossResult(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("boss-result-lobby", 10*time.Millisecond)
	template := world.NewScene("boss-result-template", 10*time.Millisecond)
	zone := world.NewZone("boss-result-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("boss-result-a")
	connB := connection.NewMemory("boss-result-b")
	if _, err := r.ConnectPlayer(connA, "boss-result-a", "boss-result-zone", "boss-result-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "boss-result-b", "boss-result-zone", "boss-result-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("boss-result-zone", "boss-result-template", []string{"boss-result-a", "boss-result-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves: 1,
		BossID:     "boss-result-1",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := r.CompleteInstanceBossWithResult(instance.ID, instances.BossResult{
		BossID:      "boss-result-1",
		FinisherID:  "boss-result-a",
		SkillID:     "meteor",
		Tags:        []string{"executed", "critical"},
		CompletedAt: time.Now(),
	}, economy.Reward{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 12}},
	})
	if err != nil {
		t.Fatalf("complete boss with result: %v", err)
	}
	if progress.BossResult == nil || progress.BossResult.FinisherID != "boss-result-a" {
		t.Fatalf("expected stored boss result, got %+v", progress.BossResult)
	}

	delivered, err := r.BroadcastInstanceResult(instance.ID)
	if err != nil {
		t.Fatalf("broadcast instance result: %v", err)
	}
	if delivered != 2 {
		t.Fatalf("expected result broadcast to 2 players, got %d", delivered)
	}

	payloads := joinPayloads(connA.Outbox())
	if !strings.Contains(payloads, "\"bossResult\":{\"bossId\":\"boss-result-1\"") || !strings.Contains(payloads, "\"finisherId\":\"boss-result-a\"") || !strings.Contains(payloads, "\"skillId\":\"meteor\"") {
		t.Fatalf("expected structured boss result payload, got %s", payloads)
	}
}

func TestRuntimeInstanceEncounterCombatContextUsesDedicatedFormulaProfile(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("boss-context-lobby", 10*time.Millisecond)
	template := world.NewScene("boss-context-template", 10*time.Millisecond)
	zone := world.NewZone("boss-context-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	r.SetCombatFormulaContextProfile("boss_raid", rt.CombatFormulaProfile{
		FinalDamageRateBonus: 100,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	conn := connection.NewMemory("boss-context-a")
	if _, err := r.ConnectPlayer(conn, "boss-context-a", "boss-context-zone", "boss-context-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	instance, err := r.CreateInstance("boss-context-zone", "boss-context-template", []string{"boss-context-a"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "boss-context-1",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	instanceScene := r.World().Scene("boss-context-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	monster := instanceScene.Enter(world.NewMonster("boss-context-target", 0, 0, 80))
	if monster == nil {
		t.Fatalf("expected monster target")
	}
	r.Social().SetRelation("boss-context-a", "boss-context-target", social.RelationHostile)

	if err := r.AttackActor("boss-context-a", "boss-context-target", 20); err != nil {
		t.Fatalf("attack boss target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := monster.Health(); health != 40 {
		t.Fatalf("expected boss combat context to double damage to 40, got health %d", health)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"damage\":40") || !strings.Contains(payloads, "\"formula\":{\"kind\":\"damage\"") {
		t.Fatalf("expected boss context attack payload, got %s", payloads)
	}
}

func TestRuntimeBroadcastsBossResultWithCombatContext(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("boss-context-result-lobby", 10*time.Millisecond)
	template := world.NewScene("boss-context-result-template", 10*time.Millisecond)
	zone := world.NewZone("boss-context-result-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	r.SetCombatFormulaContextProfile("boss_raid", rt.CombatFormulaProfile{
		FinalDamageRateBonus: 100,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	conn := connection.NewMemory("boss-context-result-a")
	if _, err := r.ConnectPlayer(conn, "boss-context-result-a", "boss-context-result-zone", "boss-context-result-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	instance, err := r.CreateInstance("boss-context-result-zone", "boss-context-result-template", []string{"boss-context-result-a"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "boss-context-result-1",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := r.CompleteInstanceBossWithResult(instance.ID, instances.BossResult{
		BossID:      "boss-context-result-1",
		FinisherID:  "boss-context-result-a",
		SkillID:     "meteor",
		CompletedAt: time.Now(),
	}, economy.Reward{})
	if err != nil {
		t.Fatalf("complete boss with result: %v", err)
	}
	if progress.BossResult == nil || progress.BossResult.CombatContext != "boss_raid" {
		t.Fatalf("expected stored boss result combat context, got %+v", progress.BossResult)
	}

	delivered, err := r.BroadcastInstanceResult(instance.ID)
	if err != nil {
		t.Fatalf("broadcast instance result: %v", err)
	}
	if delivered != 1 {
		t.Fatalf("expected result broadcast to 1 player, got %d", delivered)
	}

	payloads := joinPayloads(conn.Outbox())
	if strings.Count(payloads, "\"combatContext\":\"boss_raid\"") < 2 {
		t.Fatalf("expected instance result payload to expose top-level and nested combat context, got %s", payloads)
	}
}

func TestRuntimeBuildsInstanceLootContextFromCombatProgress(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("boss-loot-context-lobby", 10*time.Millisecond)
	template := world.NewScene("boss-loot-context-template", 10*time.Millisecond)
	zone := world.NewZone("boss-loot-context-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"boss-loot-context-a", "boss-loot-context-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "boss-loot-context-zone", "boss-loot-context-lobby"); err != nil {
			t.Fatalf("connect player %s: %v", playerID, err)
		}
	}
	instance, err := r.CreateInstance("boss-loot-context-zone", "boss-loot-context-template", []string{"boss-loot-context-a", "boss-loot-context-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    3,
		BossID:        "boss-loot-context-1",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.AdvanceInstanceWave(instance.ID); err != nil {
		t.Fatalf("advance instance wave 2: %v", err)
	}
	if _, err := r.AdvanceInstanceWave(instance.ID); err != nil {
		t.Fatalf("advance instance wave 3: %v", err)
	}
	if _, err := r.CompleteInstanceBossWithCombatTags(instance.ID, "boss-loot-context-1", economy.Reward{}, []world.CombatTag{
		world.CombatTagCritical,
		world.CombatTagExecuted,
	}); err != nil {
		t.Fatalf("complete boss with combat tags: %v", err)
	}

	lootContext, err := r.InstanceLootContext(instance.ID)
	if err != nil {
		t.Fatalf("build instance loot context: %v", err)
	}
	if lootContext.SourceType != "boss" || lootContext.SourceID != "boss-loot-context-1" {
		t.Fatalf("expected boss source info, got %+v", lootContext)
	}
	if lootContext.Stage != 3 {
		t.Fatalf("expected stage 3 loot context, got %+v", lootContext)
	}
	if lootContext.CombatContext != "boss_raid" {
		t.Fatalf("expected boss raid combat context, got %+v", lootContext)
	}
	if len(lootContext.CombatTags) != 2 || lootContext.CombatTags[0] != "critical" || lootContext.CombatTags[1] != "executed" {
		t.Fatalf("expected combat tags to flow into loot context, got %+v", lootContext)
	}
	if len(lootContext.EligiblePlayerIDs) != 2 {
		t.Fatalf("expected both instance players to be eligible, got %+v", lootContext)
	}
}

func TestRuntimeBuildsInstanceLootContextWithFinisherPriorityAndTags(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("boss-loot-priority-lobby", 10*time.Millisecond)
	template := world.NewScene("boss-loot-priority-template", 10*time.Millisecond)
	zone := world.NewZone("boss-loot-priority-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"boss-loot-priority-a", "boss-loot-priority-b", "boss-loot-priority-c"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "boss-loot-priority-zone", "boss-loot-priority-lobby"); err != nil {
			t.Fatalf("connect player %s: %v", playerID, err)
		}
	}
	instance, err := r.CreateInstance("boss-loot-priority-zone", "boss-loot-priority-template", []string{
		"boss-loot-priority-a",
		"boss-loot-priority-b",
		"boss-loot-priority-c",
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "boss-loot-priority-1",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBossWithResult(instance.ID, instances.BossResult{
		BossID:        "boss-loot-priority-1",
		FinisherID:    "boss-loot-priority-b",
		CombatContext: "boss_raid",
		Tags:          []string{"critical", "executed"},
	}, economy.Reward{}); err != nil {
		t.Fatalf("complete boss with result: %v", err)
	}

	lootContext, err := r.InstanceLootContext(instance.ID)
	if err != nil {
		t.Fatalf("build instance loot context: %v", err)
	}
	if lootContext.OwnerPlayerID != "boss-loot-priority-b" {
		t.Fatalf("expected finisher to become default loot owner, got %+v", lootContext)
	}
	if !slices.Equal(lootContext.PriorityPlayerIDs, []string{
		"boss-loot-priority-b",
		"boss-loot-priority-a",
		"boss-loot-priority-c",
	}) {
		t.Fatalf("expected finisher-first priority order, got %+v", lootContext.PriorityPlayerIDs)
	}
	if lootContext.Tags["instanceId"] != instance.ID ||
		lootContext.Tags["bossId"] != "boss-loot-priority-1" ||
		lootContext.Tags["instanceStatus"] != string(instances.StatusVictory) {
		t.Fatalf("expected reusable instance loot tags, got %+v", lootContext.Tags)
	}
}

func TestRuntimeResolveInstanceLootAllocationsUsesInstanceCombatContext(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-loot-alloc-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-loot-alloc-template", 10*time.Millisecond)
	zone := world.NewZone("instance-loot-alloc-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"instance-loot-alloc-a", "instance-loot-alloc-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "instance-loot-alloc-zone", "instance-loot-alloc-lobby"); err != nil {
			t.Fatalf("connect player %s: %v", playerID, err)
		}
	}
	instance, err := r.CreateInstance("instance-loot-alloc-zone", "instance-loot-alloc-template", []string{"instance-loot-alloc-a", "instance-loot-alloc-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "instance-loot-alloc-boss",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBossWithCombatTags(instance.ID, "instance-loot-alloc-boss", economy.Reward{}, []world.CombatTag{
		world.CombatTagCritical,
		world.CombatTagExecuted,
	}); err != nil {
		t.Fatalf("complete boss with combat tags: %v", err)
	}
	if err := r.Loot().Register(loot.Table{
		ID:    "instance-loot-alloc-table",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "raid-cache", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					CombatContexts:     []string{"boss_raid"},
					RequiredCombatTags: []string{"critical", "executed"},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register loot table: %v", err)
	}

	allocations, err := r.ResolveInstanceLootAllocations(instance.ID, "instance-loot-alloc-table", loot.Context{
		AllocationMode: loot.AllocationModeRoundRobinParty,
		PickupRule:     loot.PickupRuleBound,
	})
	if err != nil {
		t.Fatalf("resolve instance loot allocations: %v", err)
	}
	if len(allocations) != 1 {
		t.Fatalf("expected 1 loot allocation, got %d", len(allocations))
	}
	if allocations[0].PlayerID != "instance-loot-alloc-a" {
		t.Fatalf("expected first party member to receive bound loot, got %+v", allocations[0])
	}
	if len(allocations[0].Reward.Items) != 1 || allocations[0].Reward.Items[0].ItemID != "raid-cache" {
		t.Fatalf("expected raid cache reward, got %+v", allocations[0])
	}
}

func TestRuntimeResolveInstanceLootAllocationsUsesInstanceLootContextEnricher(t *testing.T) {
	r := rt.New()
	r.SetInstanceLootContextEnricher(func(instance matchmaking.Instance, progress instances.Progress) loot.Context {
		return loot.Context{
			AllocationMode: loot.AllocationModePriorityList,
			PickupRule:     loot.PickupRuleEligibleOnly,
			FirstClear:     true,
			ExtraRolls:     1,
			Tags: map[string]string{
				"tier": "mythic",
			},
		}
	})

	lobby := world.NewScene("instance-loot-enricher-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-loot-enricher-template", 10*time.Millisecond)
	zone := world.NewZone("instance-loot-enricher-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"instance-loot-enricher-a", "instance-loot-enricher-b", "instance-loot-enricher-c"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "instance-loot-enricher-zone", "instance-loot-enricher-lobby"); err != nil {
			t.Fatalf("connect player %s: %v", playerID, err)
		}
	}
	instance, err := r.CreateInstance("instance-loot-enricher-zone", "instance-loot-enricher-template", []string{
		"instance-loot-enricher-a",
		"instance-loot-enricher-b",
		"instance-loot-enricher-c",
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "instance-loot-enricher-boss",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBossWithResult(instance.ID, instances.BossResult{
		BossID:        "instance-loot-enricher-boss",
		FinisherID:    "instance-loot-enricher-b",
		CombatContext: "boss_raid",
		Tags:          []string{"critical", "executed"},
	}, economy.Reward{}); err != nil {
		t.Fatalf("complete boss with result: %v", err)
	}
	if err := r.Loot().Register(loot.Table{
		ID:    "instance-loot-enricher-table",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "raid-cache", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					CombatContexts:     []string{"boss_raid"},
					RequiredCombatTags: []string{"critical", "executed"},
					Tags: map[string]string{
						"tier": "mythic",
					},
				},
			},
		},
		Rules: []loot.Rule{
			{
				Type: loot.RuleTypeFirstClearBonus,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "first-clear-medal", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register loot table: %v", err)
	}

	allocations, err := r.ResolveInstanceLootAllocations(instance.ID, "instance-loot-enricher-table", loot.Context{})
	if err != nil {
		t.Fatalf("resolve instance loot allocations: %v", err)
	}
	if len(allocations) != 3 {
		t.Fatalf("expected base roll + extra roll + first-clear bonus allocations, got %+v", allocations)
	}
	if !slices.Equal([]string{allocations[0].PlayerID, allocations[1].PlayerID, allocations[2].PlayerID}, []string{
		"instance-loot-enricher-b",
		"instance-loot-enricher-a",
		"instance-loot-enricher-c",
	}) {
		t.Fatalf("expected finisher-first priority distribution, got %+v", allocations)
	}
	for index, allocation := range allocations {
		if allocation.PickupRule != loot.PickupRuleEligibleOnly {
			t.Fatalf("expected pickup rule from enricher, got %+v", allocation)
		}
		if !slices.Equal(allocation.EligiblePlayerIDs, []string{
			"instance-loot-enricher-a",
			"instance-loot-enricher-b",
			"instance-loot-enricher-c",
		}) {
			t.Fatalf("expected all instance players to stay eligible, got %+v", allocation)
		}
		if len(allocation.Reward.Items) != 1 {
			t.Fatalf("expected single-item reward, got %+v", allocation)
		}
		if index < 2 && allocation.Reward.Items[0].ItemID != "raid-cache" {
			t.Fatalf("expected mythic raid cache reward, got %+v", allocation)
		}
		if index == 2 && allocation.Reward.Items[0].ItemID != "first-clear-medal" {
			t.Fatalf("expected first-clear bonus reward, got %+v", allocation)
		}
	}
}

func TestRuntimeGrantInstanceLootAllocationsAppliesBoundReward(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-loot-grant-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-loot-grant-template", 10*time.Millisecond)
	zone := world.NewZone("instance-loot-grant-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("instance-loot-grant-a"), "instance-loot-grant-a", "instance-loot-grant-zone", "instance-loot-grant-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	instance, err := r.CreateInstance("instance-loot-grant-zone", "instance-loot-grant-template", []string{"instance-loot-grant-a"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "instance-loot-grant-boss",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBossWithCombatTags(instance.ID, "instance-loot-grant-boss", economy.Reward{}, []world.CombatTag{
		world.CombatTagCritical,
		world.CombatTagExecuted,
	}); err != nil {
		t.Fatalf("complete boss with combat tags: %v", err)
	}
	if err := r.Loot().Register(loot.Table{
		ID:    "instance-loot-grant-table",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 30}},
				},
				Conditions: loot.Conditions{
					CombatContexts:     []string{"boss_raid"},
					RequiredCombatTags: []string{"critical", "executed"},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register loot table: %v", err)
	}

	allocations, err := r.GrantInstanceLootAllocations(instance.ID, "instance-loot-grant-table", loot.Context{
		AllocationMode: loot.AllocationModeOwnerOnly,
		PickupRule:     loot.PickupRuleBound,
		OwnerPlayerID:  "instance-loot-grant-a",
	})
	if err != nil {
		t.Fatalf("grant instance loot allocations: %v", err)
	}
	if len(allocations) != 1 {
		t.Fatalf("expected 1 granted allocation, got %d", len(allocations))
	}
	if r.Economy().Balance("instance-loot-grant-a", "gold") != 30 {
		t.Fatalf("expected granted gold balance 30, got %d", r.Economy().Balance("instance-loot-grant-a", "gold"))
	}
}

func TestRuntimeSpawnSceneLootBroadcastsOwnedDrop(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("scene-loot-spawn", 10*time.Millisecond)
	zone := world.NewZone("scene-loot-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connA := connection.NewMemory("scene-loot-owner")
	connB := connection.NewMemory("scene-loot-observer")
	if _, err := r.ConnectPlayer(connA, "scene-loot-owner", "scene-loot-zone", "scene-loot-spawn"); err != nil {
		t.Fatalf("connect owner: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "scene-loot-observer", "scene-loot-zone", "scene-loot-spawn"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	drops, err := r.SpawnSceneLoot("scene-loot-zone", "scene-loot-spawn", []loot.Allocation{
		{
			PlayerID:          "scene-loot-owner",
			EligiblePlayerIDs: []string{"scene-loot-owner"},
			Reward: economy.Reward{
				Items: []inventory.ItemStack{{ItemID: "dragon-core", Quantity: 1}},
			},
			Mode:       loot.AllocationModeOwnerOnly,
			PickupRule: loot.PickupRuleOwnerOnly,
		},
	}, time.Minute)
	if err != nil {
		t.Fatalf("spawn scene loot: %v", err)
	}
	if len(drops) != 1 {
		t.Fatalf("expected 1 spawned drop, got %d", len(drops))
	}
	if drops[0].OwnerPlayerID != "scene-loot-owner" || drops[0].Status != loot.SceneDropStatusAvailable {
		t.Fatalf("expected available owned drop, got %+v", drops[0])
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"loot.spawned\"") || !strings.Contains(payloadsA, "\"ownerPlayerId\":\"scene-loot-owner\"") || !strings.Contains(payloadsA, drops[0].DropID) {
		t.Fatalf("expected spawned drop payload for owner, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"loot.spawned\"") || !strings.Contains(payloadsB, "\"eligiblePlayerIds\":[\"scene-loot-owner\"]") {
		t.Fatalf("expected spawned drop payload for observer, got %s", payloadsB)
	}
}

func TestRuntimePickupSceneLootGrantsRewardAndBroadcastsResult(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("scene-loot-pickup", 10*time.Millisecond)
	zone := world.NewZone("scene-loot-pickup-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connA := connection.NewMemory("scene-loot-pickup-a")
	connB := connection.NewMemory("scene-loot-pickup-b")
	if _, err := r.ConnectPlayer(connA, "scene-loot-pickup-a", "scene-loot-pickup-zone", "scene-loot-pickup"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "scene-loot-pickup-b", "scene-loot-pickup-zone", "scene-loot-pickup"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	drops, err := r.SpawnSceneLoot("scene-loot-pickup-zone", "scene-loot-pickup", []loot.Allocation{
		{
			PlayerID:          "scene-loot-pickup-a",
			EligiblePlayerIDs: []string{"scene-loot-pickup-a"},
			Reward: economy.Reward{
				Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 18}},
				Items:      []inventory.ItemStack{{ItemID: "raid-fragment", Quantity: 2}},
			},
			Mode:       loot.AllocationModeOwnerOnly,
			PickupRule: loot.PickupRuleOwnerOnly,
		},
	}, time.Minute)
	if err != nil {
		t.Fatalf("spawn scene loot: %v", err)
	}

	picked, err := r.PickupSceneLoot("scene-loot-pickup-a", drops[0].DropID)
	if err != nil {
		t.Fatalf("pickup scene loot: %v", err)
	}
	if picked.Status != loot.SceneDropStatusPicked || picked.PickedByPlayerID != "scene-loot-pickup-a" {
		t.Fatalf("expected picked status and picker id, got %+v", picked)
	}
	if r.Economy().Balance("scene-loot-pickup-a", "gold") != 18 {
		t.Fatalf("expected picked gold reward, got %d", r.Economy().Balance("scene-loot-pickup-a", "gold"))
	}
	if r.Inventory().Count("scene-loot-pickup-a", "raid-fragment") != 2 {
		t.Fatalf("expected picked item reward, got %d", r.Inventory().Count("scene-loot-pickup-a", "raid-fragment"))
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"loot.picked\"") || !strings.Contains(payloadsA, "\"pickedByPlayerId\":\"scene-loot-pickup-a\"") {
		t.Fatalf("expected picked payload for picker, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"loot.picked\"") || !strings.Contains(payloadsB, drops[0].DropID) {
		t.Fatalf("expected picked payload for observer, got %s", payloadsB)
	}
}

func TestRuntimeCollectExpiredSceneLootCallsRecoveryHandlerAndBroadcastsExpiry(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("scene-loot-expire", 10*time.Millisecond)
	zone := world.NewZone("scene-loot-expire-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	recovery := &runtimeSceneLootRecoveryStub{}
	r.SetSceneLootRecoveryHandler(recovery)

	conn := connection.NewMemory("scene-loot-expire-a")
	if _, err := r.ConnectPlayer(conn, "scene-loot-expire-a", "scene-loot-expire-zone", "scene-loot-expire"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	drops, err := r.SpawnSceneLoot("scene-loot-expire-zone", "scene-loot-expire", []loot.Allocation{
		{
			PlayerID:          "scene-loot-expire-a",
			EligiblePlayerIDs: []string{"scene-loot-expire-a"},
			Reward: economy.Reward{
				Items: []inventory.ItemStack{{ItemID: "mail-recover-token", Quantity: 1}},
			},
			Mode:       loot.AllocationModeOwnerOnly,
			PickupRule: loot.PickupRuleOwnerOnly,
		},
	}, time.Second)
	if err != nil {
		t.Fatalf("spawn scene loot: %v", err)
	}

	expired, err := r.CollectExpiredSceneLoot(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("collect expired scene loot: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 expired drop, got %d", len(expired))
	}
	if expired[0].Status != loot.SceneDropStatusExpired {
		t.Fatalf("expected expired drop status, got %+v", expired[0])
	}
	recovered := recovery.Drops()
	if len(recovered) != 1 || recovered[0].DropID != drops[0].DropID {
		t.Fatalf("expected recovery handler to capture expired drop, got %+v", recovered)
	}

	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"route\":\"loot.expired\"") || !strings.Contains(payloads, drops[0].DropID) {
		t.Fatalf("expected expired payload, got %s", payloads)
	}
}

func TestRuntimeSpawnInstanceSceneLootUsesLootTableAndBroadcastsDrop(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-scene-loot-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-scene-loot-template", 10*time.Millisecond)
	zone := world.NewZone("instance-scene-loot-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("instance-scene-loot-a")
	connB := connection.NewMemory("instance-scene-loot-b")
	if _, err := r.ConnectPlayer(connA, "instance-scene-loot-a", "instance-scene-loot-zone", "instance-scene-loot-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "instance-scene-loot-b", "instance-scene-loot-zone", "instance-scene-loot-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	instance, err := r.CreateInstance("instance-scene-loot-zone", "instance-scene-loot-template", []string{"instance-scene-loot-a", "instance-scene-loot-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    1,
		BossID:        "instance-scene-loot-boss",
		CombatContext: "boss_raid",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.CompleteInstanceBossWithCombatTags(instance.ID, "instance-scene-loot-boss", economy.Reward{}, []world.CombatTag{
		world.CombatTagCritical,
		world.CombatTagExecuted,
	}); err != nil {
		t.Fatalf("complete boss with combat tags: %v", err)
	}
	if err := r.Loot().Register(loot.Table{
		ID:    "instance-scene-loot-table",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "raid-chest", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					CombatContexts:     []string{"boss_raid"},
					RequiredCombatTags: []string{"critical", "executed"},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register loot table: %v", err)
	}

	drops, err := r.SpawnInstanceSceneLoot(instance.ID, "instance-scene-loot-table", loot.Context{
		AllocationMode: loot.AllocationModeRoundRobinParty,
		PickupRule:     loot.PickupRuleOwnerOnly,
	}, time.Minute)
	if err != nil {
		t.Fatalf("spawn instance scene loot: %v", err)
	}
	if len(drops) != 1 {
		t.Fatalf("expected 1 spawned instance drop, got %d", len(drops))
	}
	if drops[0].OwnerPlayerID != "instance-scene-loot-a" || len(drops[0].Reward.Items) != 1 || drops[0].Reward.Items[0].ItemID != "raid-chest" {
		t.Fatalf("expected round-robin owned raid chest drop, got %+v", drops[0])
	}

	payloadsA := joinPayloads(connA.Outbox())
	if !strings.Contains(payloadsA, "\"route\":\"loot.spawned\"") || !strings.Contains(payloadsA, "\"itemId\":\"raid-chest\"") {
		t.Fatalf("expected instance scene loot payload for player a, got %s", payloadsA)
	}
	payloadsB := joinPayloads(connB.Outbox())
	if !strings.Contains(payloadsB, "\"route\":\"loot.spawned\"") || !strings.Contains(payloadsB, drops[0].DropID) {
		t.Fatalf("expected instance scene loot payload for player b, got %s", payloadsB)
	}
}

func TestRuntimeCollectExpiredSceneLootMailRecoverySendsMailAndCurrencies(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("scene-loot-mail-expire", 10*time.Millisecond)
	zone := world.NewZone("scene-loot-mail-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("scene-loot-mail-a"), "scene-loot-mail-a", "scene-loot-mail-zone", "scene-loot-mail-expire"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	r.UseMailSceneLootRecovery()

	if _, err := r.SpawnSceneLoot("scene-loot-mail-zone", "scene-loot-mail-expire", []loot.Allocation{
		{
			PlayerID:          "scene-loot-mail-a",
			EligiblePlayerIDs: []string{"scene-loot-mail-a"},
			Reward: economy.Reward{
				Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 12}},
				Items:      []inventory.ItemStack{{ItemID: "mail-expire-core", Quantity: 1}},
			},
			Mode:       loot.AllocationModeOwnerOnly,
			PickupRule: loot.PickupRuleOwnerOnly,
		},
	}, time.Second); err != nil {
		t.Fatalf("spawn scene loot: %v", err)
	}

	expired, err := r.CollectExpiredSceneLoot(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("collect expired scene loot: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 expired drop, got %d", len(expired))
	}
	if r.Economy().Balance("scene-loot-mail-a", "gold") != 12 {
		t.Fatalf("expected expired currency reward to be recovered, got %d", r.Economy().Balance("scene-loot-mail-a", "gold"))
	}
	inbox := r.Mail().Inbox("scene-loot-mail-a")
	if len(inbox) != 1 {
		t.Fatalf("expected one recovery mail, got %+v", inbox)
	}
	if inbox[0].Subject == "" || len(inbox[0].Attachments) != 1 || inbox[0].Attachments[0].ItemID != "mail-expire-core" {
		t.Fatalf("expected recovery mail with item attachment, got %+v", inbox[0])
	}
}

func TestRuntimeChatDeliversSceneAndPartyMessagesToExpectedRecipients(t *testing.T) {
	r := rt.New()
	sceneA := world.NewScene("chat-a", 10*time.Millisecond)
	sceneB := world.NewScene("chat-b", 10*time.Millisecond)
	zone := world.NewZone("chat-zone")
	zone.AddScene(sceneA)
	zone.AddScene(sceneB)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sceneA.Start(ctx); err != nil {
		t.Fatalf("start scene a: %v", err)
	}
	if err := sceneB.Start(ctx); err != nil {
		t.Fatalf("start scene b: %v", err)
	}

	connA := connection.NewMemory("chat-a")
	connB := connection.NewMemory("chat-b")
	connC := connection.NewMemory("chat-c")
	if _, err := r.ConnectPlayer(connA, "chat-a", "chat-zone", "chat-a"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "chat-b", "chat-zone", "chat-a"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.ConnectPlayer(connC, "chat-c", "chat-zone", "chat-b"); err != nil {
		t.Fatalf("connect player c: %v", err)
	}

	party, err := r.Social().CreateParty("chat-a", "chat-c")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}

	if _, delivered, err := r.Chat().Scene("chat-zone", "chat-a", "chat-a", "scene hi"); err != nil {
		t.Fatalf("scene chat: %v", err)
	} else if delivered != 2 {
		t.Fatalf("expected scene chat delivery 2, got %d", delivered)
	}

	if _, delivered, err := r.Chat().Party(party.ID, "chat-a", "party hi"); err != nil {
		t.Fatalf("party chat: %v", err)
	} else if delivered != 2 {
		t.Fatalf("expected party chat delivery 2, got %d", delivered)
	}

	scenePayloadsA := joinPayloads(connA.Outbox())
	scenePayloadsB := joinPayloads(connB.Outbox())
	scenePayloadsC := joinPayloads(connC.Outbox())
	if !strings.Contains(scenePayloadsA, "\"kind\":\"scene\"") || !strings.Contains(scenePayloadsB, "\"kind\":\"scene\"") {
		t.Fatalf("expected same-scene players to receive scene chat, got A=%s B=%s", scenePayloadsA, scenePayloadsB)
	}
	if strings.Contains(scenePayloadsC, "\"kind\":\"scene\"") {
		t.Fatalf("expected other scene player not to receive scene chat, got %s", scenePayloadsC)
	}
	if !strings.Contains(scenePayloadsA, "\"kind\":\"party\"") || !strings.Contains(scenePayloadsC, "\"kind\":\"party\"") {
		t.Fatalf("expected party members to receive party chat, got A=%s C=%s", scenePayloadsA, scenePayloadsC)
	}
	if strings.Contains(scenePayloadsB, "\"kind\":\"party\"") {
		t.Fatalf("expected non-party player not to receive party chat, got %s", scenePayloadsB)
	}
}

func TestRuntimeCreatePartyBroadcastsUnifiedPartyUpdate(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("party-broadcast-create-scene", 10*time.Millisecond)
	zone := world.NewZone("party-broadcast-create-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connLeader := connection.NewMemory("party-broadcast-create-leader")
	connMember := connection.NewMemory("party-broadcast-create-member")
	if _, err := r.ConnectPlayer(connLeader, "party-broadcast-create-leader", "party-broadcast-create-zone", "party-broadcast-create-scene"); err != nil {
		t.Fatalf("connect leader: %v", err)
	}
	if _, err := r.ConnectPlayer(connMember, "party-broadcast-create-member", "party-broadcast-create-zone", "party-broadcast-create-scene"); err != nil {
		t.Fatalf("connect member: %v", err)
	}

	beforeLeader := len(connLeader.Outbox())
	beforeMember := len(connMember.Outbox())
	party, err := r.CreateParty("party-broadcast-create-leader", "party-broadcast-create-member")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}

	payloadsLeader := joinPayloads(connLeader.Outbox()[beforeLeader:])
	payloadsMember := joinPayloads(connMember.Outbox()[beforeMember:])
	if !strings.Contains(payloadsLeader, "\"route\":\"party.updated\"") || !strings.Contains(payloadsLeader, "\"action\":\"created\"") || !strings.Contains(payloadsLeader, party.ID) {
		t.Fatalf("expected leader to receive created party update, got %s", payloadsLeader)
	}
	if !strings.Contains(payloadsMember, "\"route\":\"party.updated\"") || !strings.Contains(payloadsMember, "\"action\":\"created\"") || !strings.Contains(payloadsMember, party.ID) {
		t.Fatalf("expected member to receive created party update, got %s", payloadsMember)
	}
}

func TestRuntimeMatchmakingLifecycleBroadcastsUnifiedUpdates(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("matchmaking-lifecycle-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-lifecycle-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-lifecycle-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-lifecycle-a")
	connB := connection.NewMemory("matchmaking-lifecycle-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-lifecycle-a", "matchmaking-lifecycle-zone", "matchmaking-lifecycle-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-lifecycle-b", "matchmaking-lifecycle-zone", "matchmaking-lifecycle-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	ticket, err := r.QueueMatch("arena-queue", "matchmaking-lifecycle-a", "matchmaking-lifecycle-b")
	if err != nil {
		t.Fatalf("queue match: %v", err)
	}
	if queued, ok := r.QueuedMatch("matchmaking-lifecycle-a"); !ok || queued.ID != ticket.ID {
		t.Fatalf("expected queued ticket for player a, got %+v ok=%v", queued, ok)
	}

	queuedPayloadsA := joinPayloads(connA.Outbox()[beforeA:])
	queuedPayloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(queuedPayloadsA, "\"route\":\"matchmaking.updated\"") || !strings.Contains(queuedPayloadsA, "\"action\":\"queued\"") || !strings.Contains(queuedPayloadsA, ticket.ID) {
		t.Fatalf("expected player a to receive queued matchmaking update, got %s", queuedPayloadsA)
	}
	if !strings.Contains(queuedPayloadsB, "\"route\":\"matchmaking.updated\"") || !strings.Contains(queuedPayloadsB, "\"action\":\"queued\"") || !strings.Contains(queuedPayloadsB, ticket.ID) {
		t.Fatalf("expected player b to receive queued matchmaking update, got %s", queuedPayloadsB)
	}

	beforeA = len(connA.Outbox())
	beforeB = len(connB.Outbox())
	cancelled, ok, err := r.CancelMatch("matchmaking-lifecycle-a")
	if err != nil {
		t.Fatalf("cancel match: %v", err)
	}
	if !ok {
		t.Fatalf("expected cancel match to remove queued ticket")
	}
	if cancelled.ID != ticket.ID {
		t.Fatalf("expected cancelled ticket %s, got %+v", ticket.ID, cancelled)
	}
	if _, ok := r.QueuedMatch("matchmaking-lifecycle-a"); ok {
		t.Fatalf("expected player a to have no queued ticket after cancel")
	}

	cancelledPayloadsA := joinPayloads(connA.Outbox()[beforeA:])
	cancelledPayloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(cancelledPayloadsA, "\"action\":\"cancelled\"") || !strings.Contains(cancelledPayloadsA, ticket.ID) {
		t.Fatalf("expected player a to receive cancelled matchmaking update, got %s", cancelledPayloadsA)
	}
	if !strings.Contains(cancelledPayloadsB, "\"action\":\"cancelled\"") || !strings.Contains(cancelledPayloadsB, ticket.ID) {
		t.Fatalf("expected player b to receive cancelled matchmaking update, got %s", cancelledPayloadsB)
	}

	beforeA = len(connA.Outbox())
	beforeB = len(connB.Outbox())
	if _, err := r.QueueMatch("arena-queue", "matchmaking-lifecycle-a", "matchmaking-lifecycle-b"); err != nil {
		t.Fatalf("requeue match: %v", err)
	}

	instance, matched, err := r.Matchmake("arena-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-lifecycle-zone",
		SceneTemplateID: "matchmaking-lifecycle-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake queued players: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to match into an instance")
	}

	matchedPayloadsA := joinPayloads(connA.Outbox()[beforeA:])
	matchedPayloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(matchedPayloadsA, "\"action\":\"matched\"") || !strings.Contains(matchedPayloadsA, instance.ID) {
		t.Fatalf("expected player a to receive matched update, got %s", matchedPayloadsA)
	}
	if !strings.Contains(matchedPayloadsB, "\"action\":\"matched\"") || !strings.Contains(matchedPayloadsB, instance.ID) {
		t.Fatalf("expected player b to receive matched update, got %s", matchedPayloadsB)
	}
}

func TestRuntimeExpireQueuedMatchesBroadcastsTimeoutUpdate(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("matchmaking-timeout-scene", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-timeout-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connA := connection.NewMemory("matchmaking-timeout-a")
	connB := connection.NewMemory("matchmaking-timeout-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-timeout-a", "matchmaking-timeout-zone", "matchmaking-timeout-scene"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-timeout-b", "matchmaking-timeout-zone", "matchmaking-timeout-scene"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}

	ticket, err := r.QueueMatch("matchmaking-timeout-queue", "matchmaking-timeout-a", "matchmaking-timeout-b")
	if err != nil {
		t.Fatalf("queue timeout match: %v", err)
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	expired, err := r.ExpireQueuedMatches(ticket.QueuedAt.Add(3*time.Minute), 2*time.Minute)
	if err != nil {
		t.Fatalf("expire queued matches: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != ticket.ID {
		t.Fatalf("expected expired ticket %s, got %+v", ticket.ID, expired)
	}
	if _, ok := r.QueuedMatch("matchmaking-timeout-a"); ok {
		t.Fatalf("expected player a to leave queue after timeout")
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"timed_out\"") || !strings.Contains(payloadsA, ticket.ID) {
		t.Fatalf("expected player a to receive timeout update, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"timed_out\"") || !strings.Contains(payloadsB, ticket.ID) {
		t.Fatalf("expected player b to receive timeout update, got %s", payloadsB)
	}
}

func TestRuntimeAutoExpireQueuedMatchesFromLoop(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(40*time.Millisecond, 10*time.Millisecond, 0)
	scene := world.NewScene("matchmaking-auto-timeout-scene", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-auto-timeout-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("matchmaking-auto-timeout-a")
	if _, err := r.ConnectPlayer(conn, "matchmaking-auto-timeout-a", "matchmaking-auto-timeout-zone", "matchmaking-auto-timeout-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	before := len(conn.Outbox())
	ticket, err := r.QueueMatch("matchmaking-auto-timeout-queue", "matchmaking-auto-timeout-a")
	if err != nil {
		t.Fatalf("queue match: %v", err)
	}

	time.Sleep(120 * time.Millisecond)
	if _, ok := r.QueuedMatch("matchmaking-auto-timeout-a"); ok {
		t.Fatalf("expected queued ticket to be auto-expired by loop")
	}

	payloads := joinPayloads(conn.Outbox()[before:])
	if !strings.Contains(payloads, ticket.ID) || !strings.Contains(payloads, "\"action\":\"timed_out\"") {
		t.Fatalf("expected auto-timeout broadcast, got %s", payloads)
	}
}

func TestRuntimeMatchmakeWithConfirmationWaitsForAllPlayers(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 0, 2*time.Minute)
	lobby := world.NewScene("matchmaking-confirm-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-confirm-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-confirm-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-confirm-a")
	connB := connection.NewMemory("matchmaking-confirm-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-confirm-a", "matchmaking-confirm-zone", "matchmaking-confirm-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-confirm-b", "matchmaking-confirm-zone", "matchmaking-confirm-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-confirm-queue", "matchmaking-confirm-a", "matchmaking-confirm-b"); err != nil {
		t.Fatalf("queue confirmation match: %v", err)
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-confirm-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-confirm-zone",
		SceneTemplateID: "matchmaking-confirm-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}
	if lobby.PlayerCount() != 2 {
		t.Fatalf("expected players to stay in lobby before all confirms, got %d", lobby.PlayerCount())
	}

	requestPayloadsA := joinPayloads(connA.Outbox()[beforeA:])
	requestPayloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(requestPayloadsA, "\"action\":\"confirmation_requested\"") || !strings.Contains(requestPayloadsA, instance.ID) {
		t.Fatalf("expected player a to receive confirmation request, got %s", requestPayloadsA)
	}
	if !strings.Contains(requestPayloadsB, "\"action\":\"confirmation_requested\"") || !strings.Contains(requestPayloadsB, instance.ID) {
		t.Fatalf("expected player b to receive confirmation request, got %s", requestPayloadsB)
	}

	beforeA = len(connA.Outbox())
	confirmedInstance, ready, err := r.ConfirmMatchEntry("matchmaking-confirm-a", instance.ID)
	if err != nil {
		t.Fatalf("confirm player a: %v", err)
	}
	if ready {
		t.Fatalf("expected first confirmation not to activate instance")
	}
	if confirmedInstance.ID != instance.ID {
		t.Fatalf("expected returned pending instance %s, got %+v", instance.ID, confirmedInstance)
	}
	if lobby.PlayerCount() != 2 {
		t.Fatalf("expected players to remain in lobby after partial confirm, got %d", lobby.PlayerCount())
	}

	progressPayloadsA := joinPayloads(connA.Outbox()[beforeA:])
	if !strings.Contains(progressPayloadsA, "\"action\":\"confirmation_progress\"") || !strings.Contains(progressPayloadsA, "\"actorPlayerId\":\"matchmaking-confirm-a\"") {
		t.Fatalf("expected player a to receive confirmation progress, got %s", progressPayloadsA)
	}

	beforeA = len(connA.Outbox())
	beforeB = len(connB.Outbox())
	activeInstance, ready, err := r.ConfirmMatchEntry("matchmaking-confirm-b", instance.ID)
	if err != nil {
		t.Fatalf("confirm player b: %v", err)
	}
	if !ready {
		t.Fatalf("expected all confirmations to activate instance")
	}
	if activeInstance.SceneID == "" {
		t.Fatalf("expected active instance to have scene id, got %+v", activeInstance)
	}
	if lobby.PlayerCount() != 0 {
		t.Fatalf("expected confirmed players to leave lobby, got %d", lobby.PlayerCount())
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"matched\"") || !strings.Contains(payloadsA, activeInstance.ID) {
		t.Fatalf("expected player a to receive matched update after all confirms, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"matched\"") || !strings.Contains(payloadsB, activeInstance.ID) {
		t.Fatalf("expected player b to receive matched update after all confirms, got %s", payloadsB)
	}
}

func TestRuntimePendingMatchConfirmationTimesOutFromLoop(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 10*time.Millisecond, 40*time.Millisecond)
	lobby := world.NewScene("matchmaking-confirm-timeout-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-confirm-timeout-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-confirm-timeout-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-confirm-timeout-a")
	connB := connection.NewMemory("matchmaking-confirm-timeout-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-confirm-timeout-a", "matchmaking-confirm-timeout-zone", "matchmaking-confirm-timeout-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-confirm-timeout-b", "matchmaking-confirm-timeout-zone", "matchmaking-confirm-timeout-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-confirm-timeout-queue", "matchmaking-confirm-timeout-a", "matchmaking-confirm-timeout-b"); err != nil {
		t.Fatalf("queue confirmation timeout match: %v", err)
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-confirm-timeout-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-confirm-timeout-zone",
		SceneTemplateID: "matchmaking-confirm-timeout-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}

	time.Sleep(120 * time.Millisecond)
	if _, ready, err := r.ConfirmMatchEntry("matchmaking-confirm-timeout-a", instance.ID); err == nil || ready {
		t.Fatalf("expected timed-out confirmation to be removed, got ready=%v err=%v", ready, err)
	}
	if lobby.PlayerCount() != 2 {
		t.Fatalf("expected timed-out confirmation players to stay in lobby, got %d", lobby.PlayerCount())
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"confirmation_timed_out\"") || !strings.Contains(payloadsA, instance.ID) {
		t.Fatalf("expected player a to receive confirmation timeout update, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"confirmation_timed_out\"") || !strings.Contains(payloadsB, instance.ID) {
		t.Fatalf("expected player b to receive confirmation timeout update, got %s", payloadsB)
	}
}

func TestRuntimePendingMatchConfirmationTimeoutCanRequeueWholeParty(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 10*time.Millisecond, 40*time.Millisecond)
	r.SetMatchConfirmationTimeoutRequeue(true, "")
	lobby := world.NewScene("matchmaking-confirm-timeout-requeue-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-confirm-timeout-requeue-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-confirm-timeout-requeue-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-confirm-timeout-requeue-a")
	connB := connection.NewMemory("matchmaking-confirm-timeout-requeue-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-confirm-timeout-requeue-a", "matchmaking-confirm-timeout-requeue-zone", "matchmaking-confirm-timeout-requeue-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-confirm-timeout-requeue-b", "matchmaking-confirm-timeout-requeue-zone", "matchmaking-confirm-timeout-requeue-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-confirm-timeout-requeue-queue", "matchmaking-confirm-timeout-requeue-a", "matchmaking-confirm-timeout-requeue-b"); err != nil {
		t.Fatalf("queue confirmation timeout requeue match: %v", err)
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-confirm-timeout-requeue-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-confirm-timeout-requeue-zone",
		SceneTemplateID: "matchmaking-confirm-timeout-requeue-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}

	time.Sleep(120 * time.Millisecond)
	queued, ok := r.QueuedMatch("matchmaking-confirm-timeout-requeue-a")
	if !ok {
		t.Fatalf("expected timed-out confirmation to requeue player a")
	}
	if queued.QueueID != "matchmaking-confirm-timeout-requeue-queue" || len(queued.PlayerIDs) != 2 {
		t.Fatalf("expected timed-out confirmation to requeue original whole party, got %+v", queued)
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"confirmation_timed_out\"") || !strings.Contains(payloadsA, "\"action\":\"requeued\"") || !strings.Contains(payloadsA, instance.ID) {
		t.Fatalf("expected player a to receive timeout and requeue updates, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"confirmation_timed_out\"") || !strings.Contains(payloadsB, "\"action\":\"requeued\"") || !strings.Contains(payloadsB, queued.ID) {
		t.Fatalf("expected player b to receive timeout and requeue updates, got %s", payloadsB)
	}
}

func TestRuntimePendingMatchConfirmationTimeoutCanRequeueToFallbackQueue(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 10*time.Millisecond, 40*time.Millisecond)
	r.SetMatchConfirmationTimeoutRequeue(true, "matchmaking-confirm-timeout-fallback")
	lobby := world.NewScene("matchmaking-confirm-timeout-fallback-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-confirm-timeout-fallback-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-confirm-timeout-fallback-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("matchmaking-confirm-timeout-fallback-a"), "matchmaking-confirm-timeout-fallback-a", "matchmaking-confirm-timeout-fallback-zone", "matchmaking-confirm-timeout-fallback-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("matchmaking-confirm-timeout-fallback-b"), "matchmaking-confirm-timeout-fallback-b", "matchmaking-confirm-timeout-fallback-zone", "matchmaking-confirm-timeout-fallback-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-confirm-timeout-source", "matchmaking-confirm-timeout-fallback-a", "matchmaking-confirm-timeout-fallback-b"); err != nil {
		t.Fatalf("queue confirmation timeout fallback match: %v", err)
	}

	if _, matched, err := r.MatchmakeWithConfirmation("matchmaking-confirm-timeout-source", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-confirm-timeout-fallback-zone",
		SceneTemplateID: "matchmaking-confirm-timeout-fallback-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	}); err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	} else if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}

	time.Sleep(120 * time.Millisecond)
	queued, ok := r.QueuedMatch("matchmaking-confirm-timeout-fallback-a")
	if !ok {
		t.Fatalf("expected timed-out confirmation to requeue player a into fallback queue")
	}
	if queued.QueueID != "matchmaking-confirm-timeout-fallback" {
		t.Fatalf("expected timed-out confirmation to requeue into fallback queue, got %+v", queued)
	}
}

func TestRuntimeRejectMatchEntryClosesPendingConfirmation(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 0, 2*time.Minute)
	lobby := world.NewScene("matchmaking-reject-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-reject-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-reject-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-reject-a")
	connB := connection.NewMemory("matchmaking-reject-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-reject-a", "matchmaking-reject-zone", "matchmaking-reject-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-reject-b", "matchmaking-reject-zone", "matchmaking-reject-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-reject-queue", "matchmaking-reject-a", "matchmaking-reject-b"); err != nil {
		t.Fatalf("queue reject match: %v", err)
	}

	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-reject-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-reject-zone",
		SceneTemplateID: "matchmaking-reject-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	requeuedTicket, requeued, err := r.RejectMatchEntry("matchmaking-reject-a", instance.ID, false)
	if err != nil {
		t.Fatalf("reject pending confirmation: %v", err)
	}
	if requeued {
		t.Fatalf("expected reject without requeue not to create ticket, got %+v", requeuedTicket)
	}
	if _, ready, err := r.ConfirmMatchEntry("matchmaking-reject-b", instance.ID); err == nil || ready {
		t.Fatalf("expected rejected confirmation to be removed, got ready=%v err=%v", ready, err)
	}
	if _, ok := r.QueuedMatch("matchmaking-reject-a"); ok {
		t.Fatalf("expected reject without requeue not to keep queued ticket")
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"confirmation_rejected\"") || !strings.Contains(payloadsA, "\"actorPlayerId\":\"matchmaking-reject-a\"") {
		t.Fatalf("expected player a to receive rejection update, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"confirmation_rejected\"") || !strings.Contains(payloadsB, instance.ID) {
		t.Fatalf("expected player b to receive rejection update, got %s", payloadsB)
	}
}

func TestRuntimeRejectMatchEntryCanRequeueWholeParty(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 0, 2*time.Minute)
	lobby := world.NewScene("matchmaking-requeue-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-requeue-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-requeue-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-requeue-a")
	connB := connection.NewMemory("matchmaking-requeue-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-requeue-a", "matchmaking-requeue-zone", "matchmaking-requeue-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-requeue-b", "matchmaking-requeue-zone", "matchmaking-requeue-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-requeue-queue", "matchmaking-requeue-a", "matchmaking-requeue-b"); err != nil {
		t.Fatalf("queue requeue match: %v", err)
	}

	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-requeue-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-requeue-zone",
		SceneTemplateID: "matchmaking-requeue-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	ticket, requeued, err := r.RejectMatchEntry("matchmaking-requeue-b", instance.ID, true)
	if err != nil {
		t.Fatalf("reject and requeue pending confirmation: %v", err)
	}
	if !requeued {
		t.Fatalf("expected reject with requeue to create a fresh queued ticket")
	}
	if ticket.QueueID != "matchmaking-requeue-queue" || len(ticket.PlayerIDs) != 2 {
		t.Fatalf("expected requeued ticket to keep original queue and party, got %+v", ticket)
	}
	if queued, ok := r.QueuedMatch("matchmaking-requeue-a"); !ok || queued.ID != ticket.ID {
		t.Fatalf("expected player a to own requeued ticket, got %+v ok=%v", queued, ok)
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"confirmation_rejected\"") || !strings.Contains(payloadsA, "\"action\":\"requeued\"") {
		t.Fatalf("expected player a to receive reject and requeue updates, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"confirmation_rejected\"") || !strings.Contains(payloadsB, "\"action\":\"requeued\"") {
		t.Fatalf("expected player b to receive reject and requeue updates, got %s", payloadsB)
	}
}

func TestRuntimeRejectMatchEntryCanRequeueWholePartyToFallbackQueue(t *testing.T) {
	r := rt.New()
	r.SetMatchmakingConfig(0, 0, 2*time.Minute)
	r.SetMatchConfirmationRejectRequeue(true, "matchmaking-reject-fallback")
	lobby := world.NewScene("matchmaking-reject-fallback-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-reject-fallback-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-reject-fallback-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	connA := connection.NewMemory("matchmaking-reject-fallback-a")
	connB := connection.NewMemory("matchmaking-reject-fallback-b")
	if _, err := r.ConnectPlayer(connA, "matchmaking-reject-fallback-a", "matchmaking-reject-fallback-zone", "matchmaking-reject-fallback-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "matchmaking-reject-fallback-b", "matchmaking-reject-fallback-zone", "matchmaking-reject-fallback-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-reject-source", "matchmaking-reject-fallback-a", "matchmaking-reject-fallback-b"); err != nil {
		t.Fatalf("queue reject fallback match: %v", err)
	}

	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())
	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-reject-source", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-reject-fallback-zone",
		SceneTemplateID: "matchmaking-reject-fallback-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to enter confirmation flow")
	}

	ticket, requeued, err := r.RejectMatchEntry("matchmaking-reject-fallback-b", instance.ID, true)
	if err != nil {
		t.Fatalf("reject and requeue pending confirmation: %v", err)
	}
	if !requeued {
		t.Fatalf("expected reject with fallback requeue to create a fresh queued ticket")
	}
	if ticket.QueueID != "matchmaking-reject-fallback" || len(ticket.PlayerIDs) != 2 {
		t.Fatalf("expected requeued ticket to use fallback queue and keep original party, got %+v", ticket)
	}
	if queued, ok := r.QueuedMatch("matchmaking-reject-fallback-a"); !ok || queued.ID != ticket.ID {
		t.Fatalf("expected player a to own fallback requeued ticket, got %+v ok=%v", queued, ok)
	}

	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsA, "\"action\":\"confirmation_rejected\"") || !strings.Contains(payloadsA, "\"action\":\"requeued\"") || !strings.Contains(payloadsA, "\"queueId\":\"matchmaking-reject-fallback\"") {
		t.Fatalf("expected player a to receive reject and fallback requeue updates, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"confirmation_rejected\"") || !strings.Contains(payloadsB, "\"action\":\"requeued\"") || !strings.Contains(payloadsB, "\"queueId\":\"matchmaking-reject-fallback\"") {
		t.Fatalf("expected player b to receive reject and fallback requeue updates, got %s", payloadsB)
	}
}

func TestRuntimePersistsMatchmakingSnapshotThroughRepository(t *testing.T) {
	r := rt.New()
	repo := &runtimeMatchmakingRepositoryStub{}
	r.SetMatchmakingRepository(repo)
	r.SetMatchmakingConfig(0, 0, 2*time.Minute)
	lobby := world.NewScene("matchmaking-persist-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-persist-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-persist-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.QueueMatch("matchmaking-persist-queue", "matchmaking-persist-a", "matchmaking-persist-b"); err != nil {
		t.Fatalf("queue match: %v", err)
	}
	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-persist-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-persist-zone",
		SceneTemplateID: "matchmaking-persist-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation: %v", err)
	}
	if !matched {
		t.Fatalf("expected confirmation match to match")
	}
	if _, ready, err := r.ConfirmMatchEntry("matchmaking-persist-a", instance.ID); err != nil || ready {
		t.Fatalf("expected partial confirm to persist pending state, got ready=%v err=%v", ready, err)
	}

	repo.mu.Lock()
	snapshot := cloneRuntimeMatchmakingSnapshot(repo.snapshot)
	saves := repo.saves
	repo.mu.Unlock()
	if saves == 0 {
		t.Fatalf("expected matchmaking repository to receive saves")
	}
	if len(snapshot.Service.Queues["matchmaking-persist-queue"]) != 0 {
		t.Fatalf("expected matched queue to be consumed in persisted snapshot, got %+v", snapshot.Service.Queues)
	}
	if len(snapshot.PendingConfirmations) != 1 {
		t.Fatalf("expected persisted snapshot to contain 1 pending confirmation, got %+v", snapshot.PendingConfirmations)
	}
	if snapshot.PendingConfirmations[0].Instance.ID != instance.ID || len(snapshot.PendingConfirmations[0].ConfirmedPlayerIDs) != 1 {
		t.Fatalf("expected persisted pending confirmation to track partial confirm, got %+v", snapshot.PendingConfirmations[0])
	}
}

func TestRuntimeMatchmakeWithConfirmationImmediatePathPersistsActivatedInstance(t *testing.T) {
	r := rt.New()
	repo := &runtimeMatchmakingRepositoryStub{}
	r.SetMatchmakingRepository(repo)
	r.SetMatchmakingConfig(0, 0, 0)
	lobby := world.NewScene("matchmaking-immediate-persist-lobby", 10*time.Millisecond)
	template := world.NewScene("matchmaking-immediate-persist-template", 10*time.Millisecond)
	zone := world.NewZone("matchmaking-immediate-persist-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("matchmaking-immediate-persist-a"), "matchmaking-immediate-persist-a", "matchmaking-immediate-persist-zone", "matchmaking-immediate-persist-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("matchmaking-immediate-persist-b"), "matchmaking-immediate-persist-b", "matchmaking-immediate-persist-zone", "matchmaking-immediate-persist-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := r.QueueMatch("matchmaking-immediate-persist-queue", "matchmaking-immediate-persist-a", "matchmaking-immediate-persist-b"); err != nil {
		t.Fatalf("queue match: %v", err)
	}

	instance, matched, err := r.MatchmakeWithConfirmation("matchmaking-immediate-persist-queue", matchmaking.MatchProfile{
		ZoneID:          "matchmaking-immediate-persist-zone",
		SceneTemplateID: "matchmaking-immediate-persist-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with immediate confirmation path: %v", err)
	}
	if !matched || instance.SceneID == "" || instance.Status != matchmaking.InstanceStatusActive {
		t.Fatalf("expected immediate confirmation path to activate instance, got %+v matched=%v", instance, matched)
	}

	repo.mu.Lock()
	snapshot := cloneRuntimeMatchmakingSnapshot(repo.snapshot)
	saves := repo.saves
	repo.mu.Unlock()
	if saves == 0 {
		t.Fatalf("expected immediate confirmation path to persist matchmaking snapshot")
	}
	if len(snapshot.PendingConfirmations) != 0 {
		t.Fatalf("expected immediate confirmation path to leave no pending confirmations, got %+v", snapshot.PendingConfirmations)
	}
	if len(snapshot.Service.Instances) != 1 || snapshot.Service.Instances[0].ID != instance.ID || snapshot.Service.Instances[0].SceneID == "" || snapshot.Service.Instances[0].Status != matchmaking.InstanceStatusActive {
		t.Fatalf("expected persisted snapshot to contain active instance, got %+v", snapshot.Service.Instances)
	}
}

func TestRuntimeCanMatchAcrossConfiguredQueueGroup(t *testing.T) {
	r := rt.New()
	r.SetMatchQueueGroup("runtime-arena-flex", "runtime-arena-bronze", "runtime-arena-silver")
	lobby := world.NewScene("runtime-cross-queue-lobby", 10*time.Millisecond)
	template := world.NewScene("runtime-cross-queue-template", 10*time.Millisecond)
	zone := world.NewZone("runtime-cross-queue-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}
	for _, playerID := range []string{"runtime-cross-a", "runtime-cross-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "runtime-cross-queue-zone", "runtime-cross-queue-lobby"); err != nil {
			t.Fatalf("connect grouped queue player %s: %v", playerID, err)
		}
	}

	if _, err := r.QueueMatch("runtime-arena-bronze", "runtime-cross-a"); err != nil {
		t.Fatalf("queue bronze player: %v", err)
	}
	if _, err := r.QueueMatch("runtime-arena-silver", "runtime-cross-b"); err != nil {
		t.Fatalf("queue silver player: %v", err)
	}

	instance, matched, err := r.Matchmake("runtime-arena-flex", matchmaking.MatchProfile{
		ZoneID:          "runtime-cross-queue-zone",
		SceneTemplateID: "runtime-cross-queue-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("match grouped runtime queues: %v", err)
	}
	if !matched {
		t.Fatalf("expected grouped runtime queues to match")
	}
	if instance.QueueID != "runtime-arena-flex" {
		t.Fatalf("expected grouped runtime match to use anchor queue, got %s", instance.QueueID)
	}
	if _, ok := r.QueuedMatch("runtime-cross-a"); ok {
		t.Fatalf("expected first grouped player queue ticket to be consumed")
	}
	if _, ok := r.QueuedMatch("runtime-cross-b"); ok {
		t.Fatalf("expected second grouped player queue ticket to be consumed")
	}
}

func TestRuntimeRestoresMatchmakingSnapshotOnStart(t *testing.T) {
	repo := &runtimeMatchmakingRepositoryStub{
		snapshot: rt.MatchmakingRuntimeSnapshot{
			Service: matchmaking.RepositorySnapshot{
				Instances: []matchmaking.Instance{
					{
						ID:              "restore-instance-1",
						QueueID:         "restore-queue",
						ZoneID:          "restore-zone",
						SceneTemplateID: "restore-template",
						PlayerIDs:       []string{"restore-a", "restore-b"},
						Status:          matchmaking.InstanceStatusProvisioning,
					},
				},
			},
			PendingConfirmations: []rt.PendingMatchConfirmationSnapshot{
				{
					Instance: matchmaking.Instance{
						ID:              "restore-instance-1",
						QueueID:         "restore-queue",
						ZoneID:          "restore-zone",
						SceneTemplateID: "restore-template",
						PlayerIDs:       []string{"restore-a", "restore-b"},
						Status:          matchmaking.InstanceStatusProvisioning,
					},
					ConfirmedPlayerIDs: []string{"restore-a"},
					DeadlineAt:         time.Now().Add(2 * time.Minute),
				},
			},
		},
	}

	r := rt.New()
	r.SetMatchmakingRepository(repo)
	r.SetMatchmakingConfig(0, 0, 2*time.Minute)
	lobby := world.NewScene("restore-lobby", 10*time.Millisecond)
	template := world.NewScene("restore-template", 10*time.Millisecond)
	zone := world.NewZone("restore-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := r.ConnectPlayer(connection.NewMemory("restore-a"), "restore-a", "restore-zone", "restore-lobby"); err != nil {
		t.Fatalf("reconnect restore-a: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("restore-b"), "restore-b", "restore-zone", "restore-lobby"); err != nil {
		t.Fatalf("reconnect restore-b: %v", err)
	}

	activeInstance, ready, err := r.ConfirmMatchEntry("restore-b", "restore-instance-1")
	if err != nil {
		t.Fatalf("confirm restored match entry: %v", err)
	}
	if !ready || activeInstance.SceneID == "" {
		t.Fatalf("expected restored pending confirmation to activate instance, got %+v ready=%v", activeInstance, ready)
	}

	repo.mu.Lock()
	loads := repo.loads
	repo.mu.Unlock()
	if loads == 0 {
		t.Fatalf("expected runtime start to load matchmaking snapshot from repository")
	}
}

func TestRuntimeStartCanRetryAfterMatchmakingRestoreFailure(t *testing.T) {
	repo := &runtimeMatchmakingRepositoryStub{
		loadErrs: []error{errors.New("restore failed")},
	}

	r := rt.New()
	r.SetMatchmakingRepository(repo)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := r.Start(ctx); err == nil || !strings.Contains(err.Error(), "restore failed") {
		t.Fatalf("expected first start to fail with restore error, got %v", err)
	}
	if err := r.Start(ctx); err != nil {
		t.Fatalf("expected second start retry to succeed, got %v", err)
	}
	defer r.Stop(context.Background())

	repo.mu.Lock()
	loads := repo.loads
	repo.mu.Unlock()
	if loads != 2 {
		t.Fatalf("expected start retry to reload matchmaking snapshot twice, got %d", loads)
	}
}

func TestRuntimePartyManagementBroadcastsUnifiedPartyUpdates(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("party-broadcast-manage-scene", 10*time.Millisecond)
	zone := world.NewZone("party-broadcast-manage-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connLeader := connection.NewMemory("party-broadcast-manage-leader")
	connA := connection.NewMemory("party-broadcast-manage-a")
	connB := connection.NewMemory("party-broadcast-manage-b")
	if _, err := r.ConnectPlayer(connLeader, "party-broadcast-manage-leader", "party-broadcast-manage-zone", "party-broadcast-manage-scene"); err != nil {
		t.Fatalf("connect leader: %v", err)
	}
	if _, err := r.ConnectPlayer(connA, "party-broadcast-manage-a", "party-broadcast-manage-zone", "party-broadcast-manage-scene"); err != nil {
		t.Fatalf("connect member a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "party-broadcast-manage-b", "party-broadcast-manage-zone", "party-broadcast-manage-scene"); err != nil {
		t.Fatalf("connect member b: %v", err)
	}

	party, err := r.CreateParty("party-broadcast-manage-leader", "party-broadcast-manage-a", "party-broadcast-manage-b")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}

	beforeLeader := len(connLeader.Outbox())
	beforeA := len(connA.Outbox())
	beforeB := len(connB.Outbox())

	if err := r.TransferPartyLeadership(party.ID, "party-broadcast-manage-leader", "party-broadcast-manage-a"); err != nil {
		t.Fatalf("transfer party leadership: %v", err)
	}
	if err := r.KickPartyMember(party.ID, "party-broadcast-manage-a", "party-broadcast-manage-b"); err != nil {
		t.Fatalf("kick party member: %v", err)
	}
	if err := r.LeaveParty("party-broadcast-manage-a"); err != nil {
		t.Fatalf("leave party: %v", err)
	}

	payloadsLeader := joinPayloads(connLeader.Outbox()[beforeLeader:])
	payloadsA := joinPayloads(connA.Outbox()[beforeA:])
	payloadsB := joinPayloads(connB.Outbox()[beforeB:])
	if !strings.Contains(payloadsLeader, "\"action\":\"leader_transferred\"") || !strings.Contains(payloadsLeader, "\"action\":\"member_left\"") {
		t.Fatalf("expected leader to receive transfer and leave updates, got %s", payloadsLeader)
	}
	if !strings.Contains(payloadsA, "\"action\":\"leader_transferred\"") || !strings.Contains(payloadsA, "\"action\":\"member_kicked\"") || !strings.Contains(payloadsA, "\"action\":\"member_left\"") {
		t.Fatalf("expected member a to receive transfer/kick/leave updates, got %s", payloadsA)
	}
	if !strings.Contains(payloadsB, "\"action\":\"member_kicked\"") || !strings.Contains(payloadsB, "\"targetPlayerId\":\"party-broadcast-manage-b\"") {
		t.Fatalf("expected kicked member to receive kick update, got %s", payloadsB)
	}
}

func TestRuntimeAddPartyMemberBroadcastsUnifiedPartyUpdate(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("party-broadcast-join-scene", 10*time.Millisecond)
	zone := world.NewZone("party-broadcast-join-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connLeader := connection.NewMemory("party-broadcast-join-leader")
	connMember := connection.NewMemory("party-broadcast-join-member")
	if _, err := r.ConnectPlayer(connLeader, "party-broadcast-join-leader", "party-broadcast-join-zone", "party-broadcast-join-scene"); err != nil {
		t.Fatalf("connect leader: %v", err)
	}
	if _, err := r.ConnectPlayer(connMember, "party-broadcast-join-member", "party-broadcast-join-zone", "party-broadcast-join-scene"); err != nil {
		t.Fatalf("connect member: %v", err)
	}

	party, err := r.CreateParty("party-broadcast-join-leader")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}

	beforeLeader := len(connLeader.Outbox())
	beforeMember := len(connMember.Outbox())
	if err := r.AddPartyMember(party.ID, "party-broadcast-join-member"); err != nil {
		t.Fatalf("add party member: %v", err)
	}

	payloadsLeader := joinPayloads(connLeader.Outbox()[beforeLeader:])
	payloadsMember := joinPayloads(connMember.Outbox()[beforeMember:])
	if !strings.Contains(payloadsLeader, "\"action\":\"member_joined\"") || !strings.Contains(payloadsLeader, "\"targetPlayerId\":\"party-broadcast-join-member\"") {
		t.Fatalf("expected leader to receive member-joined update, got %s", payloadsLeader)
	}
	if !strings.Contains(payloadsMember, "\"action\":\"member_joined\"") || !strings.Contains(payloadsMember, "\"targetPlayerId\":\"party-broadcast-join-member\"") {
		t.Fatalf("expected joined member to receive member-joined update, got %s", payloadsMember)
	}
}

func TestRuntimeGuildChatOnlyDeliversToGuildMembers(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("guild-scene", 10*time.Millisecond)
	zone := world.NewZone("guild-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	connA := connection.NewMemory("guild-a")
	connB := connection.NewMemory("guild-b")
	connC := connection.NewMemory("guild-c")
	if _, err := r.ConnectPlayer(connA, "guild-a", "guild-zone", "guild-scene"); err != nil {
		t.Fatalf("connect guild-a: %v", err)
	}
	if _, err := r.ConnectPlayer(connB, "guild-b", "guild-zone", "guild-scene"); err != nil {
		t.Fatalf("connect guild-b: %v", err)
	}
	if _, err := r.ConnectPlayer(connC, "guild-c", "guild-zone", "guild-scene"); err != nil {
		t.Fatalf("connect guild-c: %v", err)
	}

	guildInfo, err := r.Guild().Create("Guild One", "guild-a", "guild-b")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}

	if _, delivered, err := r.Chat().Guild(guildInfo.ID, "guild-a", "guild hi"); err != nil {
		t.Fatalf("guild chat: %v", err)
	} else if delivered != 2 {
		t.Fatalf("expected guild chat delivery 2, got %d", delivered)
	}

	payloadsA := joinPayloads(connA.Outbox())
	payloadsB := joinPayloads(connB.Outbox())
	payloadsC := joinPayloads(connC.Outbox())
	if !strings.Contains(payloadsA, "\"kind\":\"guild\"") || !strings.Contains(payloadsB, "\"kind\":\"guild\"") {
		t.Fatalf("expected guild members to receive guild chat, got A=%s B=%s", payloadsA, payloadsB)
	}
	if strings.Contains(payloadsC, "\"kind\":\"guild\"") {
		t.Fatalf("expected non-guild player not to receive guild chat, got %s", payloadsC)
	}
}

func TestRuntimeCanStartAndStopTwice(t *testing.T) {
	r := rt.New()

	for i := 0; i < 2; i++ {
		if err := r.Start(context.Background()); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("stop %d: %v", i, err)
		}
	}
}

func TestRuntimeObservabilityRecordsLogsAndMetrics(t *testing.T) {
	r := rt.New()
	r.SetHeartbeatConfig(40*time.Millisecond, 10*time.Millisecond)

	scene := world.NewScene("ops-scene", 10*time.Millisecond)
	zone := world.NewZone("ops-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	logger := &runtimeLogCollector{}
	r.SetLogger(logger)

	if err := r.GM().Register("echo", func(ctx context.Context, req gm.Request) (gm.Result, error) {
		return gm.Result{Message: req.Args["value"]}, nil
	}); err != nil {
		t.Fatalf("register gm: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("ops-player-conn")
	if _, err := r.ConnectPlayer(conn, "ops-player", "ops-zone", "ops-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if _, err := r.GM().Execute(context.Background(), gm.Request{
		Name: "echo",
		Args: map[string]string{"value": "ok"},
	}); err != nil {
		t.Fatalf("execute gm: %v", err)
	}

	time.Sleep(120 * time.Millisecond)

	metrics := r.Metrics().Snapshot()
	if metrics["connect_total"] != 1 {
		t.Fatalf("expected connect_total=1, got %d", metrics["connect_total"])
	}
	if metrics["gm_execute_total"] != 1 {
		t.Fatalf("expected gm_execute_total=1, got %d", metrics["gm_execute_total"])
	}
	if metrics["heartbeat_timeout_disconnect_total"] != 1 {
		t.Fatalf("expected heartbeat_timeout_disconnect_total=1, got %d", metrics["heartbeat_timeout_disconnect_total"])
	}

	events := logger.Events()
	if !containsLogEvent(events, "connect_player") {
		t.Fatalf("expected connect_player log, got %+v", events)
	}
	if !containsLogEvent(events, "gm_execute") {
		t.Fatalf("expected gm_execute log, got %+v", events)
	}
	if !containsLogEvent(events, "heartbeat_timeout_disconnect") {
		t.Fatalf("expected heartbeat timeout log, got %+v", events)
	}
}

func TestRuntimeAuditSinkRecordsKeyActions(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("audit-scene", 10*time.Millisecond)
	zone := world.NewZone("audit-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)
	r.SetAuthenticator(auth.NewStaticAuthenticator(map[string]auth.Identity{
		"audit-token": {PlayerID: "audit-player"},
	}))

	sink := &runtimeAuditCollector{}
	r.SetAuditSink(sink)

	if err := r.GM().Register("grant", func(ctx context.Context, req gm.Request) (gm.Result, error) {
		return gm.Result{Message: "granted"}, nil
	}); err != nil {
		t.Fatalf("register gm: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	if _, err := r.ConnectAuthenticatedPlayer(context.Background(), connection.NewMemory("audit-auth"), "audit-token", "audit-zone", "audit-scene"); err != nil {
		t.Fatalf("connect authenticated player: %v", err)
	}

	r.SetConflictPolicy(rt.RejectNewConnectionPolicy{})
	if _, err := r.ConnectPlayer(connection.NewMemory("audit-reject"), "audit-player", "audit-zone", "audit-scene"); err == nil {
		t.Fatalf("expected duplicate connect rejection")
	}

	if _, err := r.GM().Execute(context.Background(), gm.Request{Name: "grant"}); err != nil {
		t.Fatalf("execute gm: %v", err)
	}

	msg, err := r.Mail().SendToPlayer("audit-player", mail.Message{
		Subject: "audit",
		Body:    "claim",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 10},
		},
	})
	if err != nil {
		t.Fatalf("send mail: %v", err)
	}
	if _, err := r.Mail().ClaimAttachments("audit-player", msg.ID); err != nil {
		t.Fatalf("claim attachments: %v", err)
	}

	events := sink.Events()
	if !containsAuditEvent(events, "auth_connect") {
		t.Fatalf("expected auth_connect audit event, got %+v", events)
	}
	if !containsAuditEvent(events, "connection_conflict_reject") {
		t.Fatalf("expected connection_conflict_reject audit event, got %+v", events)
	}
	if !containsAuditEvent(events, "gm_execute") {
		t.Fatalf("expected gm_execute audit event, got %+v", events)
	}
	if !containsAuditEvent(events, "mail_claimed") {
		t.Fatalf("expected mail_claimed audit event, got %+v", events)
	}
}

func TestRuntimeDiagnosticsExposeSceneHotspots(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("diag-scene", 10*time.Millisecond)
	scene.SetAOIRadius(9)
	scene.SetEventWindowSize(3)
	zone := world.NewZone("diag-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	if _, err := r.ConnectPlayer(connection.NewMemory("diag-player"), "diag-player", "diag-zone", "diag-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	scene.Enter(world.NewMonster("diag-slime", 3, 4, 20))
	scene.EnqueueCommand("diag-player", world.MoveCommand{DX: 1, DY: 0})

	diagnostics := r.Diagnostics()
	if diagnostics.ConnectionCount != 1 {
		t.Fatalf("expected connection count 1, got %d", diagnostics.ConnectionCount)
	}
	if diagnostics.OnlinePlayerCount != 1 {
		t.Fatalf("expected online player count 1, got %d", diagnostics.OnlinePlayerCount)
	}
	if len(diagnostics.Zones) != 1 {
		t.Fatalf("expected one zone, got %d", len(diagnostics.Zones))
	}
	if diagnostics.Zones[0].ZoneID != "diag-zone" {
		t.Fatalf("expected diag-zone, got %s", diagnostics.Zones[0].ZoneID)
	}
	if len(diagnostics.Zones[0].Scenes) != 1 {
		t.Fatalf("expected one scene, got %d", len(diagnostics.Zones[0].Scenes))
	}

	sceneDiag := diagnostics.Zones[0].Scenes[0]
	if sceneDiag.SceneID != "diag-scene" {
		t.Fatalf("expected diag-scene, got %s", sceneDiag.SceneID)
	}
	if sceneDiag.PlayerCount != 1 || sceneDiag.ActorCount != 2 {
		t.Fatalf("expected player_count=1 actor_count=2, got %+v", sceneDiag)
	}
	if sceneDiag.PendingCommandCount != 1 {
		t.Fatalf("expected pending command count 1, got %d", sceneDiag.PendingCommandCount)
	}
	if sceneDiag.AOIRadius != 9 {
		t.Fatalf("expected aoi radius 9, got %d", sceneDiag.AOIRadius)
	}
	if sceneDiag.EventWindowSize != 3 {
		t.Fatalf("expected event window size 3, got %d", sceneDiag.EventWindowSize)
	}
	if sceneDiag.StoredEventCount == 0 {
		t.Fatalf("expected diagnostics to expose stored event count, got %+v", sceneDiag)
	}
	if sceneDiag.NewestEventVersion < sceneDiag.OldestEventVersion {
		t.Fatalf("expected newest event version >= oldest event version, got %+v", sceneDiag)
	}
	if sceneDiag.DroppedRealtimeEventCount != 0 {
		t.Fatalf("expected no dropped realtime events in hotspot diagnostics, got %+v", sceneDiag)
	}
}

type runtimeLogCollector struct {
	mu     sync.Mutex
	events []rt.LogEntry
}

func (c *runtimeLogCollector) Log(entry rt.LogEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, entry)
}

func (c *runtimeLogCollector) Events() []rt.LogEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]rt.LogEntry, len(c.events))
	copy(out, c.events)
	return out
}

type runtimeAuditCollector struct {
	mu     sync.Mutex
	events []rt.AuditEvent
}

func (c *runtimeAuditCollector) Record(event rt.AuditEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, event)
}

func (c *runtimeAuditCollector) Events() []rt.AuditEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]rt.AuditEvent, len(c.events))
	copy(out, c.events)
	return out
}

func containsLogEvent(events []rt.LogEntry, name string) bool {
	for _, event := range events {
		if event.Event == name {
			return true
		}
	}
	return false
}

func containsAuditEvent(events []rt.AuditEvent, name string) bool {
	for _, event := range events {
		if event.Type == name {
			return true
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func waitForRuntimeCondition(t *testing.T, timeout time.Duration, predicate func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func runtimeAssertJSONKeys(t *testing.T, payload map[string]any, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := payload[key]; !ok {
			t.Fatalf("expected json payload to contain key %q, got %+v", key, payload)
		}
	}
}

func runtimeAssertJSONEmptyArray(t *testing.T, payload map[string]any, key string) {
	t.Helper()
	value, ok := payload[key]
	if !ok {
		t.Fatalf("expected json payload to contain array key %q, got %+v", key, payload)
	}
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("expected json key %q to be an array, got %T (%+v)", key, value, value)
	}
	if len(items) != 0 {
		t.Fatalf("expected json key %q to be an empty array, got %+v", key, items)
	}
}

func runtimeAssertJSONStringValue(t *testing.T, payload map[string]any, key, expected string) {
	t.Helper()
	value, ok := payload[key]
	if !ok {
		t.Fatalf("expected json payload to contain string key %q, got %+v", key, payload)
	}
	actual, ok := value.(string)
	if !ok {
		t.Fatalf("expected json key %q to be a string, got %T (%+v)", key, value, value)
	}
	if actual != expected {
		t.Fatalf("expected json key %q to be %q, got %q", key, expected, actual)
	}
}

func newObserverSyncRuntime(t *testing.T, zoneID, sceneID string) (*rt.Runtime, *world.Scene) {
	t.Helper()

	r := rt.New()
	scene := world.NewScene(sceneID, 10*time.Millisecond)
	zone := world.NewZone(zoneID)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("stop runtime: %v", err)
		}
	})
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	return r, scene
}

func waitForObserverSync(t *testing.T, timeout time.Duration, predicate func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func joinPayloads(outbox [][]byte) string {
	parts := make([]string, 0, len(outbox))
	for _, payload := range outbox {
		parts = append(parts, string(payload))
	}
	return strings.Join(parts, "\n")
}

// TestNewWithRepositoriesWiresPersistentBusinessServices 验证运行时主入口可以直接接收
// 业务服务仓储：服务写入会落到注入仓储，新建运行时也能从同一仓储恢复状态。
func TestNewWithRepositoriesWiresPersistentBusinessServices(t *testing.T) {
	invRepo := &runtimeInventoryRepoStub{saved: map[string][]inventory.ItemStack{}}
	equipRepo := &runtimeEquipmentRepoStub{saved: map[string][]equipment.Entry{}}
	warehouseRepo := &runtimeWarehouseRepoStub{
		savedPlayer: map[string][]inventory.ItemStack{},
		savedShared: map[string][]inventory.ItemStack{},
	}
	repos := rt.Repositories{
		Inventory: invRepo,
		Equipment: equipRepo,
		Warehouse: warehouseRepo,
	}

	r := rt.NewWithRepositories(repos)
	if err := r.Inventory().Grant("hero-repo", "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}
	if len(invRepo.saved["hero-repo"]) != 1 {
		t.Fatalf("expected inventory grant to persist, got %+v", invRepo.saved["hero-repo"])
	}
	if err := r.Equipment().Equip("hero-repo", "weapon", "iron-sword"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}
	if len(equipRepo.saved["hero-repo"]) != 1 || equipRepo.saved["hero-repo"][0].ItemID != "iron-sword" {
		t.Fatalf("expected equipment to persist, got %+v", equipRepo.saved["hero-repo"])
	}

	if err := r.Inventory().Grant("hero-repo", "potion", 2); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	if err := r.Warehouse().Deposit("hero-repo", "potion", 1); err != nil {
		t.Fatalf("deposit potion: %v", err)
	}
	if len(warehouseRepo.savedPlayer["hero-repo"]) != 1 || warehouseRepo.savedPlayer["hero-repo"][0].Quantity != 1 {
		t.Fatalf("expected warehouse deposit to persist, got %+v", warehouseRepo.savedPlayer["hero-repo"])
	}

	restarted := rt.NewWithRepositories(repos)
	slot, ok := restarted.Equipment().Slot("hero-repo", "weapon")
	if !ok || slot.ItemID != "iron-sword" {
		t.Fatalf("expected equipment restored after restart, got %+v ok=%v", slot, ok)
	}
	if got := restarted.Warehouse().Count("hero-repo", "potion"); got != 1 {
		t.Fatalf("expected warehouse stock restored after restart, got %d", got)
	}
}

// TestPlayerSnapshotRestoresEquipmentAndWarehouseIntoServiceRepositories 验证重启恢复只走玩家整体快照
// 这一条路径：整体快照恢复后，内存状态与快照一致，服务级仓储也被写成同一份数据，
// 不会出现“聚合快照有装备、服务仓储却是另一套”的不一致。
func TestPlayerSnapshotRestoresEquipmentAndWarehouseIntoServiceRepositories(t *testing.T) {
	snapshotRepo := &runtimePlayerSnapshotRepositoryStub{snapshots: map[string]rt.PlayerSnapshot{}}
	playerID := "snapshot-unify-player"
	zoneID, sceneID := "snapshot-unify-zone", "snapshot-unify-scene"

	r1 := rt.New()
	zone1 := world.NewZone(zoneID)
	zone1.AddScene(world.NewScene(sceneID, 10*time.Millisecond))
	r1.World().AddZone(zone1)
	if _, err := r1.ConnectPlayer(connection.NewMemory("snapshot-unify-conn"), playerID, zoneID, sceneID); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	if err := r1.Inventory().Grant(playerID, "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}
	if err := r1.Equipment().Equip(playerID, "weapon", "iron-sword"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}
	if err := r1.Inventory().Grant(playerID, "potion", 3); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	if err := r1.Warehouse().Deposit(playerID, "potion", 2); err != nil {
		t.Fatalf("deposit potion: %v", err)
	}

	snapshot, err := r1.BuildPlayerSnapshot(playerID)
	if err != nil {
		t.Fatalf("build player snapshot: %v", err)
	}
	if len(snapshot.Equipment) != 1 || len(snapshot.Warehouse) != 1 {
		t.Fatalf("expected aggregate snapshot to carry equipment and warehouse, got %+v", snapshot)
	}
	if err := snapshotRepo.Save(playerID, snapshot); err != nil {
		t.Fatalf("save player snapshot: %v", err)
	}

	equipRepo := &runtimeEquipmentRepoStub{}
	warehouseRepo := &runtimeWarehouseRepoStub{}
	r2 := rt.NewWithRepositories(rt.Repositories{Equipment: equipRepo, Warehouse: warehouseRepo})
	r2.SetPlayerSnapshotRepository(snapshotRepo)
	zone2 := world.NewZone(zoneID)
	zone2.AddScene(world.NewScene(sceneID, 10*time.Millisecond))
	r2.World().AddZone(zone2)
	if _, err := r2.ConnectPlayer(connection.NewMemory("snapshot-unify-new"), playerID, zoneID, sceneID); err != nil {
		t.Fatalf("reload player from snapshot: %v", err)
	}

	if slot, ok := r2.Equipment().Slot(playerID, "weapon"); !ok || slot.ItemID != "iron-sword" {
		t.Fatalf("expected equipment restored from aggregate snapshot, got %+v ok=%v", slot, ok)
	}
	if got := r2.Warehouse().Count(playerID, "potion"); got != 2 {
		t.Fatalf("expected warehouse restored from aggregate snapshot, got %d", got)
	}

	if saved := equipRepo.saved[playerID]; len(saved) != 1 || saved[0].ItemID != "iron-sword" {
		t.Fatalf("expected service repository to match aggregate snapshot equipment, got %+v", saved)
	}
	savedWarehouse := warehouseRepo.savedPlayer[playerID]
	if len(savedWarehouse) != 1 || savedWarehouse[0].Quantity != 2 {
		t.Fatalf("expected service repository to match aggregate snapshot warehouse, got %+v", savedWarehouse)
	}
}

// runtimeInventoryRepoStub 是运行时注入测试用的背包仓储。
type runtimeInventoryRepoStub struct {
	saved map[string][]inventory.ItemStack
}

// Snapshot 返回玩家背包快照。
func (r *runtimeInventoryRepoStub) Snapshot(playerID string) ([]inventory.ItemStack, error) {
	return append([]inventory.ItemStack(nil), r.saved[playerID]...), nil
}

// SaveSnapshot 保存玩家背包快照。
func (r *runtimeInventoryRepoStub) SaveSnapshot(playerID string, snapshot []inventory.ItemStack) error {
	r.saved[playerID] = append([]inventory.ItemStack(nil), snapshot...)
	return nil
}

// runtimeEquipmentRepoStub 是运行时注入测试用的装备仓储，按玩家维护版本号。
type runtimeEquipmentRepoStub struct {
	mu       sync.Mutex
	saved    map[string][]equipment.Entry
	versions map[string]uint64
}

// SnapshotVersion 返回玩家装备栏快照与当前版本。
func (r *runtimeEquipmentRepoStub) SnapshotVersion(playerID string) ([]equipment.Entry, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]equipment.Entry(nil), r.saved[playerID]...), r.versions[playerID], nil
}

// SaveSnapshotVersioned 按版本前置条件保存玩家装备栏快照。
func (r *runtimeEquipmentRepoStub) SaveSnapshotVersioned(playerID string, entries []equipment.Entry, expectedVersion uint64) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.versions[playerID] != expectedVersion {
		return 0, equipment.ErrEquipmentVersionConflict
	}
	if r.saved == nil {
		r.saved = map[string][]equipment.Entry{}
	}
	r.saved[playerID] = append([]equipment.Entry(nil), entries...)
	if r.versions == nil {
		r.versions = map[string]uint64{}
	}
	nextVersion := expectedVersion + 1
	r.versions[playerID] = nextVersion
	return nextVersion, nil
}

// runtimeWarehouseRepoStub 是运行时注入测试用的仓库仓储，个人与共享仓库各自维护版本号。
type runtimeWarehouseRepoStub struct {
	mu             sync.Mutex
	savedPlayer    map[string][]inventory.ItemStack
	savedShared    map[string][]inventory.ItemStack
	playerVersions map[string]uint64
	sharedVersions map[string]uint64
}

// SnapshotVersion 返回玩家仓库快照与当前版本。
func (r *runtimeWarehouseRepoStub) SnapshotVersion(playerID string) ([]inventory.ItemStack, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]inventory.ItemStack(nil), r.savedPlayer[playerID]...), r.playerVersions[playerID], nil
}

// SaveSnapshotVersioned 按版本前置条件保存玩家仓库快照。
func (r *runtimeWarehouseRepoStub) SaveSnapshotVersioned(playerID string, items []inventory.ItemStack, expectedVersion uint64) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.playerVersions[playerID] != expectedVersion {
		return 0, warehouse.ErrWarehouseVersionConflict
	}
	if r.savedPlayer == nil {
		r.savedPlayer = map[string][]inventory.ItemStack{}
	}
	r.savedPlayer[playerID] = append([]inventory.ItemStack(nil), items...)
	if r.playerVersions == nil {
		r.playerVersions = map[string]uint64{}
	}
	nextVersion := expectedVersion + 1
	r.playerVersions[playerID] = nextVersion
	return nextVersion, nil
}

// SharedSnapshotVersion 返回共享仓库快照与当前版本。
func (r *runtimeWarehouseRepoStub) SharedSnapshotVersion(sharedID string) ([]inventory.ItemStack, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]inventory.ItemStack(nil), r.savedShared[sharedID]...), r.sharedVersions[sharedID], nil
}

// SaveSharedSnapshotVersioned 按版本前置条件保存共享仓库快照。
func (r *runtimeWarehouseRepoStub) SaveSharedSnapshotVersioned(sharedID string, items []inventory.ItemStack, expectedVersion uint64) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.sharedVersions[sharedID] != expectedVersion {
		return 0, warehouse.ErrWarehouseVersionConflict
	}
	if r.savedShared == nil {
		r.savedShared = map[string][]inventory.ItemStack{}
	}
	r.savedShared[sharedID] = append([]inventory.ItemStack(nil), items...)
	if r.sharedVersions == nil {
		r.sharedVersions = map[string]uint64{}
	}
	nextVersion := expectedVersion + 1
	r.sharedVersions[sharedID] = nextVersion
	return nextVersion, nil
}
