package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"testing"
	"time"

	nano "github.com/QTTQ/nano-masterai"
	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/player"
	"github.com/QTTQ/nano-masterai/world"
	"github.com/QTTQ/nano-masterai/world/navigation"
)

func TestDemoConnectBuildsInitialState(t *testing.T) {
	demo := newTestDemo(t)

	session, state, err := demo.connectDemoPlayer()
	if err != nil {
		t.Fatalf("connect demo player: %v", err)
	}
	if session.PlayerID == "" {
		t.Fatal("expected player id")
	}
	if state.Scene.SceneID == "" {
		t.Fatal("expected current scene id")
	}
	if len(state.Scene.Actors) == 0 {
		t.Fatal("expected scene actors")
	}
}

func TestDemoReconnectPreservesPlayerAndBuffersEvents(t *testing.T) {
	demo := newTestDemo(t)

	session, _, err := demo.connectDemoPlayer()
	if err != nil {
		t.Fatalf("connect demo player: %v", err)
	}
	if err := demo.runtime.MovePlayer(session.PlayerID, 1, 0); err != nil {
		t.Fatalf("move player: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	before := demo.sessionEvents(session.SessionID)
	if len(before) == 0 {
		t.Fatal("expected buffered events before reconnect")
	}

	reconnected, state, err := demo.reconnectDemoPlayer(session.SessionID)
	if err != nil {
		t.Fatalf("reconnect demo player: %v", err)
	}
	if reconnected.PlayerID != session.PlayerID {
		t.Fatal("expected same player after reconnect")
	}
	if state.Scene.SceneID == "" {
		t.Fatal("expected scene after reconnect")
	}
}

func TestDemoHTTPActionsUpdateState(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/move", map[string]int{"dx": 1, "dy": 0}, session)
	demo.mustPostJSON(t, "/api/action/mail-reward", map[string]string{}, session)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	state := demo.mustState(t, session)
	if state.Scene.SceneID == demoSceneID {
		t.Fatal("expected player moved into instance scene")
	}
	if len(state.Inventory) == 0 && len(state.Mailbox) == 0 {
		t.Fatal("expected reward-related state")
	}
	if state.Diagnostics.ConnectionCount == 0 {
		t.Fatal("expected diagnostics snapshot")
	}
}

func TestDemoMoveToActionAdvancesPlayerToClickedTile(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	if err := demo.clearCurrentSceneMonsters(session.PlayerID); err != nil {
		t.Fatalf("clear monsters: %v", err)
	}
	demo.mustPostJSON(t, "/api/action/move-to", map[string]int{
		"x": 4,
		"y": 3,
	}, session)

	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		state := demo.mustState(t, session)
		self := findActor(state.Scene.Actors, session.PlayerID)
		if self == nil {
			t.Fatal("expected player actor")
		}
		if self.X == 4 && self.Y == 3 {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	state := demo.mustState(t, session)
	self := findActor(state.Scene.Actors, session.PlayerID)
	if self == nil {
		t.Fatal("expected player actor")
	}
	t.Fatalf("expected player to reach (4,3), got (%d,%d)", self.X, self.Y)
}

func TestDemoEventStreamReplaysBufferedRuntimeEvents(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	event := demo.mustStreamFirstEvent(t, session)
	if event == "" {
		t.Fatal("expected sse event payload")
	}
}

func TestDemoCanClaimMailAttachmentsFromRewardMail(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/mail-reward", map[string]string{}, session)

	before := demo.mustState(t, session)
	if len(before.Mailbox) == 0 {
		t.Fatal("expected reward mail to exist")
	}
	if hasItem(before.Inventory, "gem") {
		t.Fatal("expected gems to stay in mail before claim")
	}

	resp := demo.postJSON(t, "/api/action/claim-mail", map[string]string{
		"mailId": before.Mailbox[0].ID,
	}, session)
	defer resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("unexpected claim-mail status: %d", resp.StatusCode)
	}

	after := demo.mustState(t, session)
	if !hasItem(after.Inventory, "gem") {
		t.Fatal("expected claimed gems in inventory")
	}
	if after.Mailbox[0].ClaimedAt.IsZero() {
		t.Fatal("expected mail to be marked claimed")
	}
}

func TestDemoRespawnsMonsterAfterItDies(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/attack", map[string]string{}, session)
	demo.mustPostJSON(t, "/api/action/cast", map[string]string{}, session)
	demo.mustPostJSON(t, "/api/action/attack", map[string]string{}, session)

	time.Sleep(1300 * time.Millisecond)
	state := demo.mustState(t, session)
	if !hasAliveMonster(state) {
		t.Fatal("expected an alive monster after respawn window")
	}
}

func TestDemoPlayerCanReviveOutsideActiveInstance(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	if err := demo.killActor(session.PlayerID, session.PlayerID); err != nil {
		t.Fatalf("kill player: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	before := demo.mustState(t, session)
	if self := findActor(before.Scene.Actors, session.PlayerID); self == nil || self.Alive {
		t.Fatalf("expected dead player before revive, got %+v", self)
	}

	demo.mustPostJSON(t, "/api/action/revive", map[string]string{}, session)
	time.Sleep(80 * time.Millisecond)

	after := demo.mustState(t, session)
	self := findActor(after.Scene.Actors, session.PlayerID)
	if self == nil {
		t.Fatal("expected revived player actor in state")
	}
	if !self.Alive {
		t.Fatalf("expected player to revive, got %+v", self)
	}
	if self.Health <= 0 {
		t.Fatalf("expected revived player health > 0, got %+v", self)
	}
}

func TestDemoSecondSessionReceivesMoveEventQuickly(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session1 := demo.mustConnect(t)
	session2 := demo.mustConnect(t)

	event := demo.mustReadNextEventContaining(t, session2, "\"actorId\":\""+session1.PlayerID+"\"", func() {
		demo.mustPostJSON(t, "/api/action/move", map[string]int{"dx": 1, "dy": 0}, session1)
	})
	if event == "" {
		t.Fatal("expected streamed move event")
	}
}

func TestDemoMonsterDriverCanRouteAroundNavigationWall(t *testing.T) {
	scene := nano.NewScene("demo-monster-path", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, []navigation.Coord{
		{X: 1, Y: 0},
	}))

	driver := newDemoMonsterDriver(false)
	driver.spawns = []demoMonsterSpawn{
		{ID: "slime-test", X: 0, Y: 0, MaxHP: 20},
	}
	scene.AddDriver(driver)
	scene.AddDriver(world.NewNavigationChaseDriver(world.NavigationChaseDriverConfig{
		OwnerKind:   world.ActorKindMonster,
		TargetKind:  world.ActorKindPlayer,
		MaxDistance: 10,
	}))

	if monster := scene.Enter(nano.NewMonster("slime-test", 0, 0, 20)); monster == nil {
		t.Fatal("expected test monster")
	}
	player := scene.EnterPlayer(player.NewContext("demo-target"))
	player.SetPosition(2, 0)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	time.Sleep(160 * time.Millisecond)

	monster := scene.Actor("slime-test")
	if monster == nil {
		t.Fatal("expected monster actor")
	}
	x, y := monster.Position()
	if x == 0 && y == 0 {
		t.Fatalf("expected monster to route around wall, got (%d,%d)", x, y)
	}
	if x == 1 && y == 0 {
		t.Fatalf("expected wall at (1,0) to block direct chase, got (%d,%d)", x, y)
	}
}

func TestDemoReconnectReusesSessionCookieOnReload(t *testing.T) {
	demo := newHTTPTestDemo(t)

	first := demo.mustConnectWithCookies(t)
	if len(first.cookies) == 0 {
		t.Fatal("expected session cookie from first connect")
	}

	req, err := http.NewRequest(http.MethodPost, demo.http.URL+"/api/session/reconnect", nil)
	if err != nil {
		t.Fatalf("new reconnect request: %v", err)
	}
	for _, cookie := range first.cookies {
		req.AddCookie(cookie)
	}
	resp, err := demo.http.Client().Do(req)
	if err != nil {
		t.Fatalf("reconnect request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected reconnect status: %d", resp.StatusCode)
	}

	var payload connectResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode reconnect response: %v", err)
	}
	if payload.Session.SessionID != first.session.SessionID {
		t.Fatalf("expected same session id, got %s want %s", payload.Session.SessionID, first.session.SessionID)
	}
	if payload.Session.PlayerID != first.session.PlayerID {
		t.Fatalf("expected same player id, got %s want %s", payload.Session.PlayerID, first.session.PlayerID)
	}
}

func TestDemoConnectDoesNotReuseSharedSessionCookie(t *testing.T) {
	demo := newHTTPTestDemo(t)

	first := demo.mustConnectWithCookies(t)
	if len(first.cookies) == 0 {
		t.Fatal("expected session cookie from first connect")
	}

	req, err := http.NewRequest(http.MethodPost, demo.http.URL+"/api/session/connect", nil)
	if err != nil {
		t.Fatalf("new connect request: %v", err)
	}
	for _, cookie := range first.cookies {
		req.AddCookie(cookie)
	}
	resp, err := demo.http.Client().Do(req)
	if err != nil {
		t.Fatalf("connect request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected connect status: %d", resp.StatusCode)
	}

	var payload connectResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode connect response: %v", err)
	}
	if payload.Session.SessionID == first.session.SessionID {
		t.Fatalf("expected a new session id, got reused %s", payload.Session.SessionID)
	}
	if payload.Session.PlayerID == first.session.PlayerID {
		t.Fatalf("expected a new player id, got reused %s", payload.Session.PlayerID)
	}
}

func TestDemoStateIncludesInstanceProgressAfterEnteringInstance(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	state := demo.mustState(t, session)
	if state.Instance == nil {
		t.Fatal("expected instance summary after entering instance")
	}
	if state.Instance.InstanceID == "" {
		t.Fatal("expected instance id")
	}
	if state.Instance.Status != "active" {
		t.Fatalf("expected active instance status, got %s", state.Instance.Status)
	}
	if state.Instance.Objective == "" {
		t.Fatal("expected instance objective")
	}
}

func TestDemoInstanceAdvancesToBossAndCompletesVictory(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	if err := demo.clearCurrentSceneMonsters(session.PlayerID); err != nil {
		t.Fatalf("clear first wave monsters: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	mid := demo.mustState(t, session)
	if mid.Instance == nil || mid.Instance.CurrentWave != 2 {
		t.Fatalf("expected boss wave, got %+v", mid.Instance)
	}
	if mid.Instance.BossID == "" {
		t.Fatalf("expected boss id on boss wave, got %+v", mid.Instance)
	}

	if err := demo.killActor(session.PlayerID, mid.Instance.BossID); err != nil {
		t.Fatalf("kill boss: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	after := demo.mustState(t, session)
	if after.Instance == nil || after.Instance.Status != "victory" {
		t.Fatalf("expected instance victory, got %+v", after.Instance)
	}
	if after.Economy["gold"] < 300 {
		t.Fatalf("expected victory reward gold, got %d", after.Economy["gold"])
	}
}

func TestDemoInstanceResetAndLeaveFlow(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	instanceID := demo.mustInstanceID(t, session)
	if _, err := demo.server.runtime.FailInstanceEncounter(instanceID, "party_wipe"); err != nil {
		t.Fatalf("fail instance: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	failed := demo.mustState(t, session)
	if failed.Instance == nil || !failed.Instance.CanReset {
		t.Fatalf("expected resettable instance, got %+v", failed.Instance)
	}

	demo.mustPostJSON(t, "/api/action/instance/reset", map[string]string{}, session)
	reset := demo.mustState(t, session)
	if reset.Instance == nil || reset.Instance.CurrentWave != 1 {
		t.Fatalf("expected wave reset, got %+v", reset.Instance)
	}

	if err := demo.forceInstanceVictory(session.PlayerID); err != nil {
		t.Fatalf("force victory: %v", err)
	}
	demo.mustPostJSON(t, "/api/action/instance/leave", map[string]string{}, session)

	after := demo.mustState(t, session)
	if after.Player.SceneID != demoSceneID {
		t.Fatalf("expected return to field, got %s", after.Player.SceneID)
	}
	if after.Instance != nil {
		t.Fatalf("expected no active instance after leave, got %+v", after.Instance)
	}
}

func TestDemoSceneActorsAreSortedDeterministically(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	state := demo.mustState(t, session)

	ids := make([]string, 0, len(state.Scene.Actors))
	for _, actor := range state.Scene.Actors {
		ids = append(ids, actor.ActorID)
	}
	if !sort.StringsAreSorted(ids) {
		t.Fatalf("expected sorted actor ids, got %v", ids)
	}
}

func hasItem(items []inventory.ItemStack, itemID string) bool {
	for _, item := range items {
		if item.ItemID == itemID && item.Quantity > 0 {
			return true
		}
	}
	return false
}

func hasAliveMonster(state demoState) bool {
	for _, actor := range state.Scene.Actors {
		if actor.Kind == "monster" && actor.Alive {
			return true
		}
	}
	return false
}

func findActor(actors []world.ActorSnapshot, actorID string) *world.ActorSnapshot {
	for i := range actors {
		if actors[i].ActorID == actorID {
			return &actors[i]
		}
	}
	return nil
}
