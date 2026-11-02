// Command cluster 验证 nano 集群与分布式能力的完整链路。
//
// 它在本机同时启动：
//  1. 注册中心（Registry）：管理服务注册与发现
//  2. 场景服务器（Agent）：注册到注册中心，等待网关转发连接
//  3. 网关（Gateway）：接受客户端连接，按服务名路由到场景服务器
//
// 随后模拟客户端连接网关，验证握手、路由、数据转发是否正常。
//
// 使用方式：
//
//	go run ./examples/cluster
package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/QTTQ/nano-master/cluster"
)

const (
	gatewayAddr = "127.0.0.1:18080"
	sceneAddr   = "127.0.0.1:19001"
	serviceName = "scene"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("[MAIN] 验证失败: %v", err)
	}
	log.Println("[MAIN] 集群链路验证全部通过")
}

func run() error {
	// 1. 启动注册中心
	registry := cluster.NewRegistry(15 * time.Second)
	log.Println("[MAIN] 注册中心已启动")

	// 2. 启动场景服务器（Agent 注册到注册中心）
	sceneAgent := cluster.NewAgent(cluster.AgentConfig{
		ServiceID:        "scene-1",
		ServiceName:      serviceName,
		ServiceAddr:      sceneAddr,
		HeartbeatInterval: 2 * time.Second,
	}, registry)
	sceneAgent.SetHandler(handleSceneConn)
	agentErr := make(chan error, 1)
	go func() { agentErr <- sceneAgent.Start() }()
	log.Printf("[MAIN] 场景服务器已注册: %s @ %s", serviceName, sceneAddr)

	// 3. 启动网关
	gw := cluster.NewGateway(registry, cluster.GatewayConfig{
		ListenAddr: gatewayAddr,
	})
	gwErr := make(chan error, 1)
	go func() { gwErr <- gw.Start() }()
	log.Printf("[MAIN] 网关已启动: %s", gatewayAddr)

	// 等待服务就绪
	time.Sleep(300 * time.Millisecond)

	// 4. 验证注册中心发现
	discovered, err := registry.Discover(serviceName)
	if err != nil {
		return fmt.Errorf("注册中心发现失败: %w", err)
	}
	if discovered != sceneAddr {
		return fmt.Errorf("注册中心发现地址不匹配: 期望 %s, 实际 %s", sceneAddr, discovered)
	}
	log.Printf("[MAIN] 服务发现正常: %s -> %s", serviceName, discovered)

	// 5. 模拟客户端通过网关访问场景服务器
	if err := verifyRoundTrip(); err != nil {
		return err
	}

	// 6. 验证心跳：等待超过一个心跳周期后服务仍然在线
	time.Sleep(3 * time.Second)
	if _, err := registry.Discover(serviceName); err != nil {
		return fmt.Errorf("心跳保活失败: %w", err)
	}
	log.Println("[MAIN] 心跳保活正常")

	// 7. 优雅关闭
	sceneAgent.Stop()
	gw.Stop()

	select {
	case err := <-agentErr:
		if err != nil {
			log.Printf("[MAIN] 场景服务器退出: %v", err)
		}
	case err := <-gwErr:
		if err != nil {
			log.Printf("[MAIN] 网关退出: %v", err)
		}
	case <-time.After(2 * time.Second):
		log.Println("[MAIN] 服务已停止")
	}
	return nil
}

// handleSceneConn 处理场景服务器的连接：回显消息。
func handleSceneConn(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		msg := scanner.Text()
		reply := "echo:" + msg
		if _, err := conn.Write([]byte(reply + "\n")); err != nil {
			log.Printf("[SCENE] 回显失败: %v", err)
			return
		}
		log.Printf("[SCENE] 收到 %q，回显 %q", msg, reply)
	}
}

// verifyRoundTrip 模拟客户端连接网关，验证握手、路由和双向转发。
func verifyRoundTrip() error {
	conn, err := net.DialTimeout("tcp", gatewayAddr, 3*time.Second)
	if err != nil {
		return fmt.Errorf("连接网关失败: %w", err)
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	// 发送目标服务名作为握手包
	if _, err := conn.Write([]byte(serviceName + "\n")); err != nil {
		return fmt.Errorf("发送握手包失败: %w", err)
	}

	// 读取网关确认
	reader := bufio.NewReader(conn)
	ack, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("读取网关确认失败: %w", err)
	}
	log.Printf("[CLIENT] 网关握手确认: %s", trimNewline(ack))

	// 发送业务消息
	payload := "hello-cluster"
	if _, err := conn.Write([]byte(payload + "\n")); err != nil {
		return fmt.Errorf("发送业务消息失败: %w", err)
	}

	// 读取场景服务器回显
	reply, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("读取场景服务器回显失败: %w", err)
	}
	reply = trimNewline(reply)

	want := "echo:" + payload
	if reply != want {
		return fmt.Errorf("数据转发异常: 期望 %q, 实际 %q", want, reply)
	}
	log.Printf("[CLIENT] 数据转发正常: %q", reply)
	return nil
}

func trimNewline(s string) string {
	if len(s) > 0 && s[len(s)-1] == '\n' {
		s = s[:len(s)-1]
	}
	return s
}
