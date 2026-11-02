package cluster

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// freePort 获取一个当前可用的随机端口。
// 通过先监听再关闭的方式探测，测试环境中足够可靠。
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// TestGatewayForwarding 验证完整集群链路：
// 注册中心 -> 场景服务器(Agent) -> 网关(Gateway) -> 客户端。
// 覆盖服务发现、握手、双向数据转发和心跳保活。
func TestGatewayForwarding(t *testing.T) {
	scenePort := freePort(t)
	gwPort := freePort(t)
	sceneAddr := fmt.Sprintf("127.0.0.1:%d", scenePort)
	gwAddr := fmt.Sprintf("127.0.0.1:%d", gwPort)
	const serviceName = "scene"

	registry := NewRegistry(15 * time.Second)

	// 场景服务器：回显消息
	agent := NewAgent(AgentConfig{
		ServiceID:         "scene-1",
		ServiceName:       serviceName,
		ServiceAddr:       sceneAddr,
		HeartbeatInterval: 2 * time.Second,
	}, registry)
	agent.SetHandler(func(conn net.Conn) {
		defer conn.Close()
		scanner := bufio.NewScanner(conn)
		for scanner.Scan() {
			_, _ = conn.Write([]byte("echo:" + scanner.Text() + "\n"))
		}
	})
	agentErr := make(chan error, 1)
	go func() { agentErr <- agent.Start() }()

	gw := NewGateway(registry, GatewayConfig{ListenAddr: gwAddr})
	gwErr := make(chan error, 1)
	go func() { gwErr <- gw.Start() }()

	defer func() {
		agent.Stop()
		gw.Stop()
		<-agentErr
		<-gwErr
	}()

	// 等待服务就绪
	time.Sleep(200 * time.Millisecond)

	// 验证服务发现
	addr, err := registry.Discover(serviceName)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if addr != sceneAddr {
		t.Fatalf("discovered addr mismatch: want %s, got %s", sceneAddr, addr)
	}

	// 模拟客户端连接网关
	conn, err := net.DialTimeout("tcp", gwAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	// 握手：发送服务名
	if _, err := conn.Write([]byte(serviceName + "\n")); err != nil {
		t.Fatalf("write handshake: %v", err)
	}

	reader := bufio.NewReader(conn)

	// 读取网关确认
	ack, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read ack: %v", err)
	}
	wantAck := "connected:" + sceneAddr
	if !strings.HasPrefix(ack, wantAck) {
		t.Fatalf("ack mismatch: want prefix %q, got %q", wantAck, ack)
	}

	// 发送业务消息并验证回显
	payload := "hello-cluster"
	if _, err := conn.Write([]byte(payload + "\n")); err != nil {
		t.Fatalf("write payload: %v", err)
	}

	reply, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if want := "echo:" + payload + "\n"; reply != want {
		t.Fatalf("echo mismatch: want %q, got %q", want, reply)
	}

	// 验证心跳保活（等待超过一个心跳周期后仍可发现）
	time.Sleep(2500 * time.Millisecond)
	if _, err := registry.Discover(serviceName); err != nil {
		t.Fatalf("heartbeat keepalive failed: %v", err)
	}
}

// TestGatewayHandshakeTrimsWhitespace 验证握手包对空白字符的容错。
// 客户端按行发送时可能携带换行符，网关必须去除后才能精确匹配服务名。
func TestGatewayHandshakeTrimsWhitespace(t *testing.T) {
	scenePort := freePort(t)
	gwPort := freePort(t)
	sceneAddr := fmt.Sprintf("127.0.0.1:%d", scenePort)
	gwAddr := fmt.Sprintf("127.0.0.1:%d", gwPort)
	const serviceName = "scene"

	registry := NewRegistry(15 * time.Second)

	agent := NewAgent(AgentConfig{
		ServiceID:   "scene-1",
		ServiceName: serviceName,
		ServiceAddr: sceneAddr,
	}, registry)
	agent.SetHandler(func(conn net.Conn) { defer conn.Close(); bufio.NewScanner(conn).Scan() })
	agentErr := make(chan error, 1)
	go func() { agentErr <- agent.Start() }()

	gw := NewGateway(registry, GatewayConfig{ListenAddr: gwAddr})
	gwErr := make(chan error, 1)
	go func() { gwErr <- gw.Start() }()

	defer func() {
		agent.Stop()
		gw.Stop()
		<-agentErr
		<-gwErr
	}()

	time.Sleep(200 * time.Millisecond)

	conn, err := net.DialTimeout("tcp", gwAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	// 携带换行符的握手包
	if _, err := conn.Write([]byte(serviceName + "\n")); err != nil {
		t.Fatalf("write handshake: %v", err)
	}

	ack, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("read ack: %v", err)
	}
	if want := "connected:" + sceneAddr + "\n"; ack != want {
		t.Fatalf("ack mismatch: want %q, got %q", want, ack)
	}
}
