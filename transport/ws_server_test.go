package transport

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestWSServerUsesPrivateServeMux(t *testing.T) {
	srv := NewWSServer(":0", "/ws", nil)
	if srv.Handler() == http.DefaultServeMux {
		t.Fatalf("expected websocket server to use private mux")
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
