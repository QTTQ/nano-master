package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestManagedWebSocketHandlerRejectsConnectionWhenLimitReached(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		MaxConnections: 1,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		close(started)
		<-ctx.Done()
	}))
	defer server.Close()

	first, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.CloseNow()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("managed websocket handler did not start")
	}

	if _, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil); err == nil {
		t.Fatal("expected second connection to be rejected")
	}
}

func TestManagedWebSocketHandlerRejectsSecondConnectionFromSameIP(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		MaxConnectionsPerIP: 1,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		close(started)
		<-ctx.Done()
	}))
	defer server.Close()

	first, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.CloseNow()
	<-started
	if _, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil); err == nil {
		t.Fatal("expected same-IP connection to be rejected")
	}
}

func TestManagedWebSocketConnectionClosesAfterIdleTimeout(t *testing.T) {
	metrics := NewMetricsCollector()
	readDone := make(chan error, 1)
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		IdleTimeout: 20 * time.Millisecond,
		Metrics:     metrics,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		_, _, err := conn.Read(ctx)
		readDone <- err
	}))
	defer server.Close()

	conn, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	select {
	case <-readDone:
	case <-time.After(time.Second):
		t.Fatal("idle connection was not closed")
	}
	if metrics.Snapshot().Counters["transport_idle_timeout_total"] == 0 {
		t.Fatalf("metrics = %+v", metrics.Snapshot())
	}
}

func TestManagedWebSocketConnectionAppliesConnectionAndAccountRateLimits(t *testing.T) {
	readResults := make(chan error, 2)
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		MessagesPerSecond:        1,
		MessageBurst:             1,
		AccountMessagesPerSecond: 1,
		AccountMessageBurst:      1,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		conn.SetRateKey("hero")
		for i := 0; i < 2; i++ {
			_, _, err := conn.Read(ctx)
			readResults <- err
		}
	}))
	defer server.Close()

	conn, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	for i := 0; i < 2; i++ {
		if err := conn.Write(context.Background(), websocket.MessageText, []byte("input")); err != nil {
			t.Fatal(err)
		}
	}

	firstErr := <-readResults
	secondErr := <-readResults
	if firstErr != nil {
		t.Fatalf("first message should pass, got %v", firstErr)
	}
	if !errors.Is(secondErr, ErrMessageRateLimited) {
		t.Fatalf("second message error = %v, want ErrMessageRateLimited", secondErr)
	}
}

func TestManagedWebSocketConnectionSharesAccountRateLimitAcrossConnections(t *testing.T) {
	readResults := make(chan error, 2)
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		AccountMessagesPerSecond: 1,
		AccountMessageBurst:      1,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		conn.SetRateKey("same-account")
		_, _, err := conn.Read(ctx)
		readResults <- err
		<-ctx.Done()
	}))
	defer server.Close()

	first, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.CloseNow()
	second, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second.CloseNow()
	for _, conn := range []*websocket.Conn{first, second} {
		if err := conn.Write(context.Background(), websocket.MessageText, []byte("input")); err != nil {
			t.Fatal(err)
		}
	}
	firstErr := <-readResults
	secondErr := <-readResults
	if (firstErr == nil) == (secondErr == nil) {
		t.Fatalf("account limit results = %v, %v", firstErr, secondErr)
	}
	if firstErr != nil && !errors.Is(firstErr, ErrMessageRateLimited) {
		t.Fatalf("first error = %v", firstErr)
	}
	if secondErr != nil && !errors.Is(secondErr, ErrMessageRateLimited) {
		t.Fatalf("second error = %v", secondErr)
	}
}

func TestManagedWebSocketConnectionRecordsOutboundBackpressureAndWriteTimeout(t *testing.T) {
	metrics := NewMetricsCollector()
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		OutboundQueueSize: 1,
		WriteTimeout:      time.Nanosecond,
		Metrics:           metrics,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		payload := bytes.Repeat([]byte("x"), 8*1024*1024)
		_ = conn.Send(ctx, websocket.MessageText, payload)
		<-ctx.Done()
	}))
	defer server.Close()

	conn, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		snapshot := metrics.Snapshot()
		if snapshot.Counters["transport_write_timeout_total"] > 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("metrics = %+v", metrics.Snapshot())
}

func TestManagedWebSocketConnectionDropsWhenOutboundQueueStaysFull(t *testing.T) {
	metrics := NewMetricsCollector()
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		OutboundQueueSize: 1,
		WriteTimeout:      5 * time.Second,
		SlowClientTimeout: 10 * time.Millisecond,
		Metrics:           metrics,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		payload := bytes.Repeat([]byte("x"), 8*1024*1024)
		_ = conn.Send(ctx, websocket.MessageText, payload)
		_ = conn.Send(ctx, websocket.MessageText, payload)
		_ = conn.Send(ctx, websocket.MessageText, payload)
		<-ctx.Done()
	}))
	defer server.Close()

	conn, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if metrics.Snapshot().Counters["transport_outbound_dropped_total"] > 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("metrics = %+v", metrics.Snapshot())
}

func TestKeyedLimiterKeepsRateLimitStateBounded(t *testing.T) {
	limiter := newKeyedLimiter(1, 1, 2)
	for i := 0; i < 10; i++ {
		limiter.allow(fmt.Sprintf("key-%d", i))
	}
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if len(limiter.bucket) > 2 {
		t.Fatalf("rate limit keys = %d, want at most 2", len(limiter.bucket))
	}
}

func TestCircuitBreakerOpensAfterFailuresAndRecovers(t *testing.T) {
	breaker := NewCircuitBreaker(2, 20*time.Millisecond)
	if !breaker.Allow() {
		t.Fatal("new circuit should allow")
	}
	breaker.Failure()
	breaker.Failure()
	if breaker.Allow() {
		t.Fatal("circuit should open after threshold failures")
	}
	time.Sleep(30 * time.Millisecond)
	if !breaker.Allow() {
		t.Fatal("circuit should allow a probe after reset timeout")
	}
	breaker.Success()
}

func TestCircuitBreakerProbeConnectionDoesNotRemainHalfOpen(t *testing.T) {
	breaker := NewCircuitBreaker(1, 20*time.Millisecond)
	breaker.Failure()
	time.Sleep(30 * time.Millisecond)

	started := make(chan struct{}, 2)
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		CircuitBreaker: breaker,
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		started <- struct{}{}
		_, _, _ = conn.Read(ctx)
	}))
	defer server.Close()

	probe, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("probe connection did not start")
	}
	_ = probe.Close(websocket.StatusNormalClosure, "probe finished")

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		connection, _, dialErr := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
		if dialErr == nil {
			_ = connection.CloseNow()
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("circuit breaker remained half-open after probe connection closed")
}

func TestManagedWebSocketHandlerRunsConnectionAdmissionBeforeUpgrade(t *testing.T) {
	metrics := NewMetricsCollector()
	var called atomic.Bool
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		Metrics: metrics,
		Admission: func(request *http.Request) error {
			called.Store(request.RemoteAddr != "")
			return errors.New("blocked by game admission")
		},
	}, func(context.Context, *ManagedWebSocketConn) {
		t.Fatal("session handler must not run after admission rejection")
	}))
	defer server.Close()

	if _, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil); err == nil {
		t.Fatal("expected connection admission rejection")
	}
	if !called.Load() {
		t.Fatal("connection admission callback was not called")
	}
	if metrics.Snapshot().Counters["transport_admission_rejected_total"] != 1 {
		t.Fatalf("metrics = %+v", metrics.Snapshot())
	}
}

func TestManagedWebSocketHandlerAllowsConfiguredBrowserOrigin(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(NewManagedWebSocketHandler(WebSocketConfig{
		OriginPatterns: []string{"example.com"},
	}, func(ctx context.Context, conn *ManagedWebSocketConn) {
		close(started)
		_, _, _ = conn.Read(ctx)
	}))
	defer server.Close()

	origin := http.Header{"Origin": []string{"http://example.com"}}
	conn, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], &websocket.DialOptions{HTTPHeader: origin})
	if err != nil {
		t.Fatalf("configured browser origin should connect: %v", err)
	}
	defer conn.CloseNow()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("origin-allowed connection did not reach handler")
	}
}

func TestMetricsCollectorSupportsExternalSink(t *testing.T) {
	var mu sync.Mutex
	var names []string
	sink := MetricsSinkFunc(func(name string, value float64, kind MetricKind) {
		mu.Lock()
		defer mu.Unlock()
		names = append(names, name)
	})
	metrics := NewMetricsCollector(sink)
	metrics.Inc("transport_connections_accepted_total")
	metrics.Observe("transport_write_latency_seconds", 0.01)
	mu.Lock()
	defer mu.Unlock()
	if len(names) != 2 {
		t.Fatalf("external metric notifications = %v", names)
	}
}

func TestPrometheusHandlerExportsCollectedMetrics(t *testing.T) {
	metrics := NewMetricsCollector()
	metrics.Inc("transport_connections_accepted_total")
	recorder := httptest.NewRecorder()
	PrometheusHandler(metrics).ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	if recorder.Code != 200 {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "transport_connections_accepted_total 1") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}
