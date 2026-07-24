package transport

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"
)

func TestIsClosedNetworkErrorRecognizesWrappedClosedError(t *testing.T) {
	if !isClosedNetworkError(fmt.Errorf("listener already closed: %w", net.ErrClosed)) {
		t.Fatal("wrapped net.ErrClosed should be treated as a harmless close")
	}
}

func TestTCPServerContextCancellationStopsListenerAndActiveConnections(t *testing.T) {
	handlerStarted := make(chan struct{})
	var handlerStartOnce sync.Once
	server := NewTCPServer("127.0.0.1:0", func(conn net.Conn) {
		handlerStartOnce.Do(func() { close(handlerStarted) })
		defer conn.Close()
		buffer := make([]byte, 1)
		_, _ = conn.Read(buffer)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := server.Start(ctx); err != nil {
		t.Fatalf("start TCP server: %v", err)
	}
	address := server.listener.Addr().String()
	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatalf("dial TCP server: %v", err)
	}
	defer client.Close()
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("connection handler did not start")
	}

	cancel()
	deadline := time.Now().Add(time.Second)
	for {
		_ = client.SetReadDeadline(deadline)
		_, err = client.Read(make([]byte, 1))
		if err != nil {
			break
		}
	}
	if _, err := net.DialTimeout("tcp", address, 100*time.Millisecond); err == nil {
		t.Fatal("TCP listener still accepts connections after context cancellation")
	}
	if err := server.Stop(context.Background()); err != nil {
		t.Fatalf("repeated stop must be harmless: %v", err)
	}
}

func TestTCPServerAllowsNilHandlerAndRepeatedLifecycleCalls(t *testing.T) {
	server := NewTCPServer("127.0.0.1:0", nil)
	if err := server.Start(context.Background()); err != nil {
		t.Fatalf("start TCP server: %v", err)
	}
	if err := server.Start(context.Background()); err != nil {
		t.Fatalf("repeated start must be harmless: %v", err)
	}
	client, err := net.Dial("tcp", server.listener.Addr().String())
	if err != nil {
		t.Fatalf("dial TCP server: %v", err)
	}
	defer client.Close()
	if err := server.Stop(context.Background()); err != nil {
		t.Fatalf("stop TCP server: %v", err)
	}
	if err := server.Stop(context.Background()); err != nil {
		t.Fatalf("repeated stop must be harmless: %v", err)
	}
}

func TestTCPServerClosesConnectionWhenHandlerReturns(t *testing.T) {
	handled := make(chan struct{})
	server := NewTCPServer("127.0.0.1:0", func(net.Conn) { close(handled) })
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer server.Stop(context.Background())
	client, err := net.Dial("tcp", server.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	select {
	case <-handled:
	case <-time.After(time.Second):
		t.Fatal("TCP handler did not run")
	}
	if err := client.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Read(make([]byte, 1)); err == nil {
		t.Fatal("connection remained open after handler returned")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("connection timed out instead of closing after handler returned")
	}
}

func TestTCPServerManualStopCompletesStartCycle(t *testing.T) {
	server := NewTCPServer("127.0.0.1:0", nil)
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
