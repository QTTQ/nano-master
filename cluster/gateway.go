package cluster

import (
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// GatewayConfig 定义网关的配置选项。
type GatewayConfig struct {
	// ListenAddr 网关监听地址，格式 "host:port"。
	ListenAddr string
	// ServiceName 网关注册的服务名称。
	ServiceName string
	// ReadTimeout 读取超时。
	ReadTimeout time.Duration
	// WriteTimeout 写入超时。
	WriteTimeout time.Duration
	// MaxConnections 最大连接数。
	MaxConnections int
}

// DefaultGatewayConfig 返回默认网关配置。
func DefaultGatewayConfig() GatewayConfig {
	return GatewayConfig{
		ListenAddr:     ":8080",
		ServiceName:    "gateway",
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   10 * time.Second,
		MaxConnections: 1000,
	}
}

// Gateway 是集群的入口网关。
// 它接受客户端连接，根据路由规则转发到对应的场景服务器。
type Gateway struct {
	config   GatewayConfig
	registry *Registry
	ln       net.Listener
	conns    sync.WaitGroup
	stopCh   chan struct{}
}

// NewGateway 创建一个新的网关实例。
func NewGateway(registry *Registry, config GatewayConfig) *Gateway {
	if config.ListenAddr == "" {
		config.ListenAddr = ":8080"
	}
	if config.ReadTimeout <= 0 {
		config.ReadTimeout = 30 * time.Second
	}
	if config.WriteTimeout <= 0 {
		config.WriteTimeout = 10 * time.Second
	}
	if config.MaxConnections <= 0 {
		config.MaxConnections = 1000
	}
	return &Gateway{
		config:   config,
		registry: registry,
		stopCh:   make(chan struct{}),
	}
}

// Start 启动网关，开始接受客户端连接。
func (g *Gateway) Start() error {
	ln, err := net.Listen("tcp", g.config.ListenAddr)
	if err != nil {
		return fmt.Errorf("gateway listen: %w", err)
	}
	g.ln = ln
	log.Printf("[GATEWAY] listening on %s", g.config.ListenAddr)

	var connCount int
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-g.stopCh:
				return nil
			default:
				log.Printf("[GATEWAY] accept error: %v", err)
				continue
			}
		}

		connCount++
		if connCount > g.config.MaxConnections {
			_ = conn.Close()
			log.Printf("[GATEWAY] max connections reached, rejected")
			continue
		}

		g.conns.Add(1)
		go g.handleConn(conn)
	}
}

// Stop 优雅关闭网关。
func (g *Gateway) Stop() {
	close(g.stopCh)
	if g.ln != nil {
		_ = g.ln.Close()
	}
	g.conns.Wait()
	log.Printf("[GATEWAY] stopped")
}

func (g *Gateway) handleConn(conn net.Conn) {
	defer g.conns.Done()
	defer conn.Close()

	// 读取客户端握手包
	buf := make([]byte, 1024)
	_ = conn.SetReadDeadline(time.Now().Add(g.config.ReadTimeout))
	n, err := conn.Read(buf)
	if err != nil {
		return
	}

	// 解析握手包：目标服务名
	// 客户端可能携带换行等空白字符，统一去除避免精确匹配失败
	targetService := strings.TrimSpace(string(buf[:n]))
	if targetService == "" {
		return
	}

	// 通过注册中心发现目标服务
	targetAddr, err := g.registry.Discover(targetService)
	if err != nil {
		log.Printf("[GATEWAY] discover %s: %v", targetService, err)
		_, _ = conn.Write([]byte("service unavailable\n"))
		return
	}

	// 连接到目标服务
	target, err := net.DialTimeout("tcp", targetAddr, 5*time.Second)
	if err != nil {
		log.Printf("[GATEWAY] connect to %s (%s): %v", targetService, targetAddr, err)
		_, _ = conn.Write([]byte("backend unavailable\n"))
		return
	}
	defer target.Close()

	// 回复客户端连接成功
	_, _ = conn.Write([]byte("connected:" + targetAddr + "\n"))

	// 双向转发
	// 任一侧断开时立即关闭对端连接，避免另一方向的转发协程
	// 长时间阻塞在读超时上，保证连接能及时回收。
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(g.config.ReadTimeout))
			n, err := conn.Read(buf)
			if err != nil {
				_ = target.Close()
				return
			}
			_ = target.SetWriteDeadline(time.Now().Add(g.config.WriteTimeout))
			if _, err := target.Write(buf[:n]); err != nil {
				_ = conn.Close()
				return
			}
		}
	}()

	go func() {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			_ = target.SetReadDeadline(time.Now().Add(g.config.ReadTimeout))
			n, err := target.Read(buf)
			if err != nil {
				_ = conn.Close()
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(g.config.WriteTimeout))
			if _, err := conn.Write(buf[:n]); err != nil {
				_ = target.Close()
				return
			}
		}
	}()

	wg.Wait()
}