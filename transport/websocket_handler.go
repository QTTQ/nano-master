package transport

import (
	"context"
	"net/http"

	"github.com/coder/websocket"
)

// WebSocketSessionHandler 处理一条已经完成握手的 WebSocket 会话。
type WebSocketSessionHandler func(context.Context, *websocket.Conn)

// NewWebSocketHandler 创建可直接挂到 WSServer 或 http.ServeMux 的 WebSocket 处理器。
// 会话生命周期跟随 HTTP 请求上下文，适合 Godot WebSocketPeer 长连接。
func NewWebSocketHandler(handler WebSocketSessionHandler) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		conn, err := websocket.Accept(writer, request, nil)
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "session closed")
		if handler != nil {
			handler(request.Context(), conn)
		}
	}
}
