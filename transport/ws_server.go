package transport

import (
	"context"
	"net/http"
)

// WSServer 是最薄的一层 WebSocket HTTP 服务封装。
type WSServer struct {
	mux    *http.ServeMux
	server *http.Server
}

// NewWSServer 创建 WebSocket 服务。
// 每个服务实例使用自己的 ServeMux，避免污染全局默认路由。
func NewWSServer(addr, path string, handler http.HandlerFunc) *WSServer {
	if handler == nil {
		handler = func(http.ResponseWriter, *http.Request) {}
	}
	mux := http.NewServeMux()
	mux.HandleFunc(path, handler)
	return &WSServer{
		mux: mux,
		server: &http.Server{
			Addr:    addr,
			Handler: mux,
		},
	}
}

// Handler 返回内部 HTTP Handler。
func (s *WSServer) Handler() http.Handler {
	return s.mux
}

// Start 启动 WebSocket 服务。
func (s *WSServer) Start(context.Context) error {
	return s.server.ListenAndServe()
}

// Stop 优雅停止 WebSocket 服务。
func (s *WSServer) Stop(ctx context.Context) error {
	return s.server.Shutdown(ctx)
}

// ListenAndServe 直接启动底层 HTTP 服务。
func (s *WSServer) ListenAndServe() error {
	return s.server.ListenAndServe()
}

// ListenAndServeTLS 以 TLS 方式启动底层 HTTP 服务。
func (s *WSServer) ListenAndServeTLS(certificate, key string) error {
	return s.server.ListenAndServeTLS(certificate, key)
}
