package transport

import (
	"net/http"
	"testing"
)

func TestWSServerUsesPrivateServeMux(t *testing.T) {
	srv := NewWSServer(":0", "/ws", nil)
	if srv.Handler() == http.DefaultServeMux {
		t.Fatalf("expected websocket server to use private mux")
	}
}
