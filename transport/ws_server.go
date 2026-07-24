package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// WSServer 是最薄的一层 WebSocket HTTP 服务封装。
// 它额外追踪已升级连接和处理协程，确保停止后不会遗留会话。
type WSServer struct {
	addr string
	mux  *http.ServeMux

	mu        sync.Mutex
	server    *http.Server
	listener  net.Listener
	conns     map[net.Conn]struct{}
	stopping  bool
	cycleDone chan struct{}
	handlers  sync.WaitGroup
}

// NewWSServer 创建 WebSocket 服务。
// 每个服务实例使用自己的 ServeMux，避免污染全局默认路由。
func NewWSServer(addr, path string, handler http.HandlerFunc) *WSServer {
	if handler == nil {
		handler = func(http.ResponseWriter, *http.Request) {}
	}
	s := &WSServer{addr: addr, mux: http.NewServeMux(), conns: make(map[net.Conn]struct{})}
	s.mux.HandleFunc(path, func(writer http.ResponseWriter, request *http.Request) {
		s.mu.Lock()
		if s.stopping {
			s.mu.Unlock()
			http.Error(writer, "server stopping", http.StatusServiceUnavailable)
			return
		}
		s.handlers.Add(1)
		s.mu.Unlock()
		defer s.handlers.Done()
		handler(writer, request)
	})
	return s
}

// Handler 返回内部 HTTP Handler。
func (s *WSServer) Handler() http.Handler { return s.mux }

// Start 启动 WebSocket 服务，并在监听成功后立即返回。
// 每次启动都会创建新的 http.Server，因为 Shutdown 后的实例不可复用。
func (s *WSServer) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.listener != nil || s.stopping {
		s.mu.Unlock()
		return nil
	}
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	server := s.newHTTPServerLocked()
	s.server = server
	s.listener = listener
	cycleDone := make(chan struct{})
	s.cycleDone = cycleDone
	s.mu.Unlock()

	go s.serve(server, listener)
	go func() {
		select {
		case <-ctx.Done():
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.stopListener(stopCtx, server, listener)
		case <-cycleDone:
		}
	}()
	return nil
}

func (s *WSServer) newHTTPServerLocked() *http.Server {
	return &http.Server{
		Addr:      s.addr,
		Handler:   s.mux,
		ConnState: s.trackConnection,
	}
}

func (s *WSServer) trackConnection(conn net.Conn, state http.ConnState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch state {
	case http.StateNew, http.StateActive, http.StateIdle, http.StateHijacked:
		s.conns[conn] = struct{}{}
	case http.StateClosed:
		delete(s.conns, conn)
	}
}

func (s *WSServer) serve(server *http.Server, listener net.Listener) error {
	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) || isClosedNetworkError(err) {
		err = nil
	}
	s.mu.Lock()
	if s.server == server && s.listener == listener && !s.stopping {
		s.server = nil
		s.listener = nil
		s.finishCycleLocked()
	}
	s.mu.Unlock()
	return err
}

// Stop 优雅停止 WebSocket 服务。重复调用安全。
func (s *WSServer) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	server, listener := s.server, s.listener
	s.mu.Unlock()
	if server == nil || listener == nil {
		return nil
	}
	return s.stopListener(ctx, server, listener)
}

func (s *WSServer) stopListener(ctx context.Context, server *http.Server, listener net.Listener) error {
	s.mu.Lock()
	if s.server != server || s.listener != listener {
		s.mu.Unlock()
		return nil
	}
	s.stopping = true
	connections := make([]net.Conn, 0, len(s.conns))
	for conn := range s.conns {
		connections = append(connections, conn)
	}
	s.mu.Unlock()

	_ = listener.Close()
	for _, conn := range connections {
		_ = conn.Close()
	}
	err := server.Shutdown(ctx)
	if errors.Is(err, http.ErrServerClosed) || isClosedNetworkError(err) {
		err = nil
	}
	if waitErr := waitGroupContext(ctx, &s.handlers); err == nil {
		err = waitErr
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	if s.server == server && s.listener == listener {
		s.server = nil
		s.listener = nil
		s.stopping = false
		s.finishCycleLocked()
		for _, conn := range connections {
			delete(s.conns, conn)
		}
	}
	s.mu.Unlock()
	return err
}

func (s *WSServer) finishCycleLocked() {
	if s.cycleDone == nil {
		return
	}
	close(s.cycleDone)
	s.cycleDone = nil
}

// ListenAndServe 直接启动底层 HTTP 服务。
func (s *WSServer) ListenAndServe() error {
	return s.listenAndServeTLS("", "")
}

// ListenAndServeTLS 以 TLS 方式启动底层 HTTP 服务。
func (s *WSServer) ListenAndServeTLS(certificate, key string) error {
	return s.listenAndServeTLS(certificate, key)
}

func (s *WSServer) listenAndServeTLS(certificate, key string) error {
	s.mu.Lock()
	if s.listener != nil || s.stopping {
		s.mu.Unlock()
		return errors.New("websocket server already started")
	}
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	server := s.newHTTPServerLocked()
	s.server = server
	s.listener = listener
	s.mu.Unlock()
	if certificate != "" || key != "" {
		err = server.ServeTLS(listener, certificate, key)
	} else {
		err = server.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) || isClosedNetworkError(err) {
		return nil
	}
	return err
}
