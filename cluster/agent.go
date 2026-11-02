package cluster

import (
	"log"
	"net"
	"sync"
	"time"
)

// AgentConfig 定义集群代理的配置选项。
type AgentConfig struct {
	// ServiceID 服务实例唯一 ID。
	ServiceID string
	// ServiceName 服务名称，用于注册中心发现。
	ServiceName string
	// ServiceAddr 服务监听地址，供网关连接。
	ServiceAddr string
	// RegistryAddr 注册中心地址。
	RegistryAddr string
	// Tags 服务标签，用于路由。
	Tags map[string]string
	// HeartbeatInterval 心跳间隔。
	HeartbeatInterval time.Duration
}

// Agent 是场景服务器的集群代理。
// 它负责向注册中心注册、发送心跳、接受网关转发的连接。
type Agent struct {
	config   AgentConfig
	registry *Registry
	ln       net.Listener
	conns    sync.WaitGroup
	stopCh   chan struct{}
	handler  func(net.Conn)
}

// NewAgent 创建一个集群代理。
func NewAgent(config AgentConfig, registry *Registry) *Agent {
	if config.HeartbeatInterval <= 0 {
		config.HeartbeatInterval = 5 * time.Second
	}
	return &Agent{
		config:   config,
		registry: registry,
		stopCh:   make(chan struct{}),
	}
}

// SetHandler 设置连接处理函数。
// 当网关转发一个客户端连接时，会调用此函数。
func (a *Agent) SetHandler(handler func(net.Conn)) {
	a.handler = handler
}

// Start 启动代理，注册到注册中心并开始接受连接。
func (a *Agent) Start() error {
	// 注册到注册中心
	if err := a.registry.Register(a.config.ServiceID, a.config.ServiceName, a.config.ServiceAddr, a.config.Tags); err != nil {
		return err
	}
	log.Printf("[AGENT] registered %s/%s at %s", a.config.ServiceName, a.config.ServiceID, a.config.ServiceAddr)

	// 启动心跳
	go a.heartbeatLoop()

	// 启动服务监听
	ln, err := net.Listen("tcp", a.config.ServiceAddr)
	if err != nil {
		return err
	}
	a.ln = ln
	log.Printf("[AGENT] listening on %s", a.config.ServiceAddr)

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-a.stopCh:
				return nil
			default:
				continue
			}
		}

		a.conns.Add(1)
		go func() {
			defer a.conns.Done()
			if a.handler != nil {
				a.handler(conn)
			} else {
				conn.Close()
			}
		}()
	}
}

// Stop 优雅停止代理。
func (a *Agent) Stop() {
	close(a.stopCh)
	if a.ln != nil {
		_ = a.ln.Close()
	}
	a.registry.Deregister(a.config.ServiceID, a.config.ServiceName)
	a.conns.Wait()
	log.Printf("[AGENT] stopped %s/%s", a.config.ServiceName, a.config.ServiceID)
}

func (a *Agent) heartbeatLoop() {
	ticker := time.NewTicker(a.config.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			if err := a.registry.Heartbeat(a.config.ServiceID, a.config.ServiceName); err != nil {
				log.Printf("[AGENT] heartbeat error: %v", err)
			}
		}
	}
}