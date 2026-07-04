package transport

import (
	"context"
	"net"
)

// TCPServer 是最薄的一层 TCP 接入封装。
type TCPServer struct {
	addr     string
	listener net.Listener
	handler  func(net.Conn)
}

// NewTCPServer 创建 TCP 服务。
func NewTCPServer(addr string, handler func(net.Conn)) *TCPServer {
	return &TCPServer{
		addr:    addr,
		handler: handler,
	}
}

// Start 开始监听 TCP 连接。
func (s *TCPServer) Start(context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	s.listener = ln
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handler(conn)
		}
	}()
	return nil
}

// Stop 停止监听。
func (s *TCPServer) Stop(context.Context) error {
	if s.listener == nil {
		return nil
	}
	return s.listener.Close()
}
