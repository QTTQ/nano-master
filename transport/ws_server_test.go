package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestWSServerUsesPrivateServeMux(t *testing.T) {
	srv := NewWSServer(":0", "/ws", nil)
	if srv.Handler() == http.DefaultServeMux {
		t.Fatalf("expected websocket server to use private mux")
	}
}

func TestWSServerStopClosesActiveWebSocketAndWaitsForHandler(t *testing.T) {
	address := unusedTCPAddress(t)
	handlerStarted := make(chan struct{})
	handlerDone := make(chan struct{})
	server := NewWSServer(address, "/ws", NewManagedWebSocketHandler(WebSocketConfig{}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		close(handlerStarted)
		defer close(handlerDone)
		_, _, _ = conn.Read(ctx)
	}))
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.Dial(context.Background(), "ws://"+address+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("WebSocket handler did not start")
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handlerDone:
	case <-time.After(time.Second):
		t.Fatal("Stop left WebSocket handler running")
	}
}

func TestWSServerCanRestartAfterStop(t *testing.T) {
	address := unusedTCPAddress(t)
	server := NewWSServer(address, "/ws", NewManagedWebSocketHandler(WebSocketConfig{}, func(context.Context, *ManagedWebSocketConn) {}))
	for cycle := 0; cycle < 2; cycle++ {
		if err := server.Start(context.Background()); err != nil {
			t.Fatalf("start cycle %d: %v", cycle, err)
		}
		conn, _, err := websocket.Dial(context.Background(), "ws://"+address+"/ws", nil)
		if err != nil {
			t.Fatalf("dial cycle %d: %v", cycle, err)
		}
		conn.CloseNow()
		if err := server.Stop(context.Background()); err != nil {
			t.Fatalf("stop cycle %d: %v", cycle, err)
		}
	}
}

func TestWSServerManualStopCompletesStartCycle(t *testing.T) {
	server := NewWSServer(unusedTCPAddress(t), "/ws", nil)
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	server.mu.Lock()
	cycleDone := server.cycleDone
	server.mu.Unlock()
	if cycleDone == nil {
		t.Fatal("start cycle signal was not created")
	}
	if err := server.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cycleDone:
	case <-time.After(time.Second):
		t.Fatal("manual Stop left the Start context watcher running")
	}
}

func TestWSServerStopTimeoutKeepsLifecycleClosedUntilHandlerExits(t *testing.T) {
	address := unusedTCPAddress(t)
	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	server := NewWSServer(address, "/ws", NewManagedWebSocketHandler(WebSocketConfig{}, func(context.Context, *ManagedWebSocketConn) {
		close(handlerStarted)
		<-releaseHandler
	}))
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.Dial(context.Background(), "ws://"+address+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	<-handlerStarted
	stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := server.Stop(stopCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop timeout error = %v", err)
	}
	server.mu.Lock()
	stopping := server.stopping
	listener := server.listener
	server.mu.Unlock()
	if !stopping || listener == nil {
		t.Fatal("timed out server was exposed as restartable before handler exit")
	}
	close(releaseHandler)
	if err := server.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestWSServerStartReturnsImmediatelyAndContextCancellationStopsServer(t *testing.T) {
	address := unusedTCPAddress(t)
	server := NewWSServer(address, "/ws", nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan error, 1)
	go func() { started <- server.Start(ctx) }()
	select {
	case err := <-started:
		if err != nil {
			t.Fatalf("start WebSocket server: %v", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Start blocked instead of returning immediately")
	}

	waitForTCPListener(t, address)
	cancel()
	waitForTCPListenerToClose(t, address)
	if err := server.Stop(context.Background()); err != nil {
		t.Fatalf("repeated stop must be harmless: %v", err)
	}
}

func unusedTCPAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve TCP address: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("release TCP address: %v", err)
	}
	return address
}

func waitForTCPListener(t *testing.T, address string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		connection, err := net.DialTimeout("tcp", address, 20*time.Millisecond)
		if err == nil {
			_ = connection.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server did not listen on %s", address)
}

func waitForTCPListenerToClose(t *testing.T, address string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		connection, err := net.DialTimeout("tcp", address, 20*time.Millisecond)
		if err != nil {
			return
		}
		_ = connection.Close()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server still listens on %s", address)
}
