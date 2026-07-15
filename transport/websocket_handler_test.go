package transport

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
)

func TestWebSocketHandlerAcceptsAndExchangesText(t *testing.T) {
	server := httptest.NewServer(NewWebSocketHandler(func(ctx context.Context, conn *websocket.Conn) {
		kind, data, err := conn.Read(ctx)
		if err == nil {
			_ = conn.Write(ctx, kind, data)
		}
	}))
	defer server.Close()

	conn, _, err := websocket.Dial(context.Background(), "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(context.Background(), websocket.MessageText, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.Read(context.Background())
	if err != nil || string(data) != "hello" {
		t.Fatalf("data=%q err=%v", data, err)
	}
}
