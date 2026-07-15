package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
)

// WSServer 是最薄的一层 WebSocket HTTP 服务封装。
type WSServer struct {
	mux    *http.ServeMux
	server *http.Server

	mu       sync.Mutex
	listener net.Listener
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

// Start 启动 WebSocket 服务，并在监听成功后立即返回。
// 传入上下文被取消时会触发正常关闭，不把 http.ErrServerClosed 暴露为运行时错误。
func (s *WSServer) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.listener != nil {
		s.mu.Unlock()
		return nil
	}
	listener, err := net.Listen("tcp", s.server.Addr)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.listener = listener
	s.mu.Unlock()

	go s.serve(listener)
	go func() {
		<-ctx.Done()
		_ = s.stopListener(ctx, listener)
	}()
	return nil
}

func (s *WSServer) serve(listener net.Listener) {
	// Start 为非阻塞 API，异步 Serve 的异常不能从 Start 返回；关闭后只负责回收状态。
	_ = s.server.Serve(listener)
	s.mu.Lock()
	if s.listener == listener {
		s.listener = nil
	}
	s.mu.Unlock()
}

// Stop 优雅停止 WebSocket 服务。重复调用安全。
func (s *WSServer) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	listener := s.listener
	s.mu.Unlock()
	if listener == nil {
		return nil
	}
	return s.stopListener(ctx, listener)
}

func (s *WSServer) stopListener(ctx context.Context, listener net.Listener) error {
	s.mu.Lock()
	if s.listener != listener {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	err := s.server.Shutdown(ctx)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	s.mu.Lock()
	if s.listener == listener {
		s.listener = nil
	}
	s.mu.Unlock()
	return err
}

// ListenAndServe 直接启动底层 HTTP 服务。
func (s *WSServer) ListenAndServe() error {
	return s.server.ListenAndServe()
}

// ListenAndServeTLS 以 TLS 方式启动底层 HTTP 服务。
func (s *WSServer) ListenAndServeTLS(certificate, key string) error {
	return s.server.ListenAndServeTLS(certificate, key)
}
