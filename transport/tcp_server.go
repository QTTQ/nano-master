package transport

import (
	"context"
	"errors"
	"net"
	"sync"
)

// TCPServer 是最薄的一层 TCP 接入封装。
// 它在关闭时同时中断监听和仍由服务端管理的连接，避免运行时退出后遗留连接 goroutine。
type TCPServer struct {
	addr    string
	handler func(net.Conn)

	mu        sync.Mutex
	listener  net.Listener
	conns     map[net.Conn]struct{}
	stopping  bool
	cycleDone chan struct{}
	handlers  sync.WaitGroup
}

// NewTCPServer 创建 TCP 服务。
func NewTCPServer(addr string, handler func(net.Conn)) *TCPServer {
	return &TCPServer{
		addr:    addr,
		handler: handler,
		conns:   make(map[net.Conn]struct{}),
	}
}

// Start 开始监听 TCP 连接。重复调用会复用已启动的服务。
func (s *TCPServer) Start(ctx context.Context) error {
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
	s.listener = listener
	cycleDone := make(chan struct{})
	s.cycleDone = cycleDone
	s.mu.Unlock()

	go s.accept(listener)
	go func() {
		select {
		case <-ctx.Done():
			_ = s.stopListener(context.Background(), listener)
		case <-cycleDone:
		}
	}()
	return nil
}

func (s *TCPServer) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}

		s.mu.Lock()
		if s.listener != listener {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		handler := s.handler
		if handler != nil {
			s.handlers.Add(1)
		}
		s.mu.Unlock()

		if handler == nil {
			s.removeConn(conn)
			_ = conn.Close()
			continue
		}
		go func() {
			defer s.handlers.Done()
			defer s.removeConn(conn)
			defer conn.Close()
			handler(conn)
		}()
	}
}

func (s *TCPServer) removeConn(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

// Stop 停止监听，并关闭正在由服务端处理的连接。重复调用安全。
func (s *TCPServer) Stop(ctx context.Context) error {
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

func (s *TCPServer) stopListener(ctx context.Context, listener net.Listener) error {
	s.mu.Lock()
	if s.listener != listener {
		s.mu.Unlock()
		return nil
	}
	s.stopping = true
	connections := make([]net.Conn, 0, len(s.conns))
	for conn := range s.conns {
		connections = append(connections, conn)
		delete(s.conns, conn)
	}
	s.mu.Unlock()

	err := listener.Close()
	for _, conn := range connections {
		_ = conn.Close()
	}
	if err != nil && !isClosedNetworkError(err) {
		return err
	}
	if err := waitGroupContext(ctx, &s.handlers); err != nil {
		return err
	}
	s.mu.Lock()
	if s.listener == listener {
		s.listener = nil
	}
	s.stopping = false
	s.finishCycleLocked()
	s.mu.Unlock()
	return nil
}

func (s *TCPServer) finishCycleLocked() {
	if s.cycleDone == nil {
		return
	}
	close(s.cycleDone)
	s.cycleDone = nil
}

func isClosedNetworkError(err error) bool {
	return errors.Is(err, net.ErrClosed)
}
