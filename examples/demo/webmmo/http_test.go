package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/world"
)

type httpTestDemo struct {
	server *demoServer
	http   *httptest.Server
}

type connectedSession struct {
	session browserSessionView
	cookies []*http.Cookie
}

func newHTTPTestDemo(t *testing.T) *httpTestDemo {
	t.Helper()

	server := mustNewDemoServer(t)
	httpServer := httptest.NewServer(server.handler())
	t.Cleanup(httpServer.Close)
	return &httpTestDemo{
		server: server,
		http:   httpServer,
	}
}

func (d *httpTestDemo) mustConnect(t *testing.T) browserSessionView {
	t.Helper()

	return d.mustConnectWithCookies(t).session
}

func (d *httpTestDemo) mustConnectWithCookies(t *testing.T) connectedSession {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, d.http.URL+"/api/session/connect", nil)
	if err != nil {
		t.Fatalf("new connect request: %v", err)
	}
	resp, err := d.http.Client().Do(req)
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
	return connectedSession{
		session: payload.Session,
		cookies: resp.Cookies(),
	}
}

func (d *httpTestDemo) mustPostJSON(t *testing.T, path string, body interface{}, session browserSessionView) {
	t.Helper()

	buf, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, d.http.URL+path, bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("new post request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(sessionHeader, session.SessionID)

	resp, err := d.http.Client().Do(req)
	if err != nil {
		t.Fatalf("post request %s: %v", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("unexpected status for %s: %d", path, resp.StatusCode)
	}
}

func (d *httpTestDemo) postJSON(t *testing.T, path string, body interface{}, session browserSessionView) *http.Response {
	t.Helper()

	buf, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, d.http.URL+path, bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("new post request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(sessionHeader, session.SessionID)

	resp, err := d.http.Client().Do(req)
	if err != nil {
		t.Fatalf("post request %s: %v", path, err)
	}
	return resp
}

func (d *httpTestDemo) mustState(t *testing.T, session browserSessionView) demoState {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, d.http.URL+"/api/state", nil)
	if err != nil {
		t.Fatalf("new state request: %v", err)
	}
	req.Header.Set(sessionHeader, session.SessionID)

	resp, err := d.http.Client().Do(req)
	if err != nil {
		t.Fatalf("state request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected state status: %d", resp.StatusCode)
	}

	var state demoState
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		t.Fatalf("decode state response: %v", err)
	}
	return state
}

func (d *httpTestDemo) mustStreamFirstEvent(t *testing.T, session browserSessionView) string {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, d.http.URL+"/api/session/events", nil)
	if err != nil {
		t.Fatalf("new events request: %v", err)
	}
	req.Header.Set(sessionHeader, session.SessionID)

	resp, err := d.http.Client().Do(req)
	if err != nil {
		t.Fatalf("events request: %v", err)
	}
	t.Cleanup(func() {
		_ = resp.Body.Close()
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected events status: %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read events response: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
}

func (d *httpTestDemo) mustReadNextEventContaining(t *testing.T, session browserSessionView, pattern string, trigger func()) string {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, d.http.URL+"/api/session/events", nil)
	if err != nil {
		t.Fatalf("new events request: %v", err)
	}
	req.Header.Set(sessionHeader, session.SessionID)

	resp, err := d.http.Client().Do(req)
	if err != nil {
		t.Fatalf("events request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected events status: %d", resp.StatusCode)
	}

	if trigger != nil {
		trigger()
	}

	reader := bufio.NewReader(resp.Body)
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				continue
			}
			t.Fatalf("read events response: %v", err)
		}
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, pattern) {
			return strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	t.Fatalf("expected event containing %q", pattern)
	return ""
}

func (d *httpTestDemo) clearCurrentSceneMonsters(playerID string) error {
	playerCtx := d.server.runtime.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()
	scene := d.server.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	for _, actor := range scene.Snapshot().Actors {
		if actor.Kind != world.ActorKindMonster || !actor.Alive {
			continue
		}
		live := scene.Actor(actor.ActorID)
		if live != nil {
			live.SetHealth(0)
		}
	}
	return nil
}

func (d *httpTestDemo) killActor(playerID, actorID string) error {
	playerCtx := d.server.runtime.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()
	scene := d.server.runtime.World().Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	actor := scene.Actor(actorID)
	if actor == nil {
		return errors.New("actor not found")
	}
	actor.SetHealth(0)
	return nil
}

func (d *httpTestDemo) mustInstanceID(t *testing.T, session browserSessionView) string {
	t.Helper()

	state := d.mustState(t, session)
	if state.Instance == nil || state.Instance.InstanceID == "" {
		t.Fatalf("expected instance id, got %+v", state.Instance)
	}
	return state.Instance.InstanceID
}

func (d *httpTestDemo) forceInstanceVictory(playerID string) error {
	playerCtx := d.server.runtime.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()
	instance, progress, ok := d.server.instanceByScene(zoneID, sceneID)
	if !ok {
		return errors.New("instance not found")
	}
	if progress.CurrentWave < progress.TotalWaves {
		if err := d.clearCurrentSceneMonsters(playerID); err != nil {
			return err
		}
		if err := d.server.syncDemoInstanceProgress(playerID); err != nil {
			return err
		}
		progress, _ = d.server.runtime.Instances().Snapshot(instance.ID)
	}
	if progress.BossID == "" {
		return errors.New("boss id is empty")
	}
	if err := d.killActor(playerID, progress.BossID); err != nil {
		return err
	}
	if err := d.server.syncDemoInstanceProgress(playerID); err != nil {
		return err
	}
	return nil
}
