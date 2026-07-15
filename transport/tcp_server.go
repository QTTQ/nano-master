package transport

import (
	"context"
	"net"
	"sync"
)

// TCPServer 是最薄的一层 TCP 接入封装。
// 它在关闭时同时中断监听和仍由服务端管理的连接，避免运行时退出后遗留连接 goroutine。
type TCPServer struct {
	addr    string
	handler func(net.Conn)

	mu       sync.Mutex
	listener net.Listener
	conns    map[net.Conn]struct{}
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
	if s.listener != nil {
		s.mu.Unlock()
		return nil
	}
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.listener = listener
	s.mu.Unlock()

	go s.accept(listener)
	go func() {
		<-ctx.Done()
		_ = s.stopListener(listener)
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
		s.mu.Unlock()

		if handler == nil {
			s.removeConn(conn)
			_ = conn.Close()
			continue
		}
		go func() {
			defer s.removeConn(conn)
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
func (s *TCPServer) Stop(context.Context) error {
	s.mu.Lock()
	listener := s.listener
	s.mu.Unlock()
	if listener == nil {
		return nil
	}
	return s.stopListener(listener)
}

func (s *TCPServer) stopListener(listener net.Listener) error {
	s.mu.Lock()
	if s.listener != listener {
		s.mu.Unlock()
		return nil
	}
	s.listener = nil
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
	return nil
}

func isClosedNetworkError(err error) bool {
	return err == net.ErrClosed
}
