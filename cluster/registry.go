// Package cluster 提供游戏服务器集群的最小实现。
//
// 它包含服务注册与发现、网关路由和健康检查，
// 支持将多台场景服务器组合成一个逻辑集群。
//
// 架构：
//
//	客户端 → Gateway → Registry → SceneServer-1
//	                         └──→ SceneServer-2
//	                         └──→ SceneServer-N
//
// Registry 维护活跃的服务列表，Gateway 根据路由规则转发连接。
//
// 使用方式（开发环境嵌入）：
//
//	registry := cluster.NewRegistry()
//	registry.Register("scene-1", ":9001", nil)
//
//	gw := cluster.NewGateway(registry, cluster.GatewayConfig{
//	    ListenAddr: ":8080",
//	})
//	go gw.Start()
package cluster

import (
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"time"
)

var (
	// ErrServiceNotFound 表示未找到对应服务。
	ErrServiceNotFound = errors.New("service not found")
	// ErrServiceUnavailable 表示服务当前不可用。
	ErrServiceUnavailable = errors.New("service unavailable")
)

// ServiceInfo 描述一个注册的服务实例。
type ServiceInfo struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Addr      string            `json:"addr"`
	Tags      map[string]string `json:"tags,omitempty"`
	Status    ServiceStatus     `json:"status"`
	StartedAt time.Time         `json:"startedAt"`
	LastHeart time.Time         `json:"lastHeart"`
}

// ServiceStatus 表示服务状态。
type ServiceStatus string

const (
	// StatusUp 表示服务在线。
	StatusUp ServiceStatus = "up"
	// StatusDown 表示服务离线。
	StatusDown ServiceStatus = "down"
	// StatusDrain 表示服务正在排空，不再接受新连接。
	StatusDrain ServiceStatus = "drain"
)

// Registry 提供服务注册与发现。
// 它支持嵌入到游戏进程中运行，也可以作为独立服务部署。
type Registry struct {
	mu          sync.RWMutex
	services    map[string]map[string]*ServiceInfo // serviceName -> id -> info
	heartbeat   time.Duration
	cleanupTick time.Duration
}

// NewRegistry 创建一个注册中心。
// heartbeat 是心跳超时时间，超过该时间未收到心跳的服务标记为离线。
func NewRegistry(heartbeat time.Duration) *Registry {
	if heartbeat <= 0 {
		heartbeat = 15 * time.Second
	}
	r := &Registry{
		services:    map[string]map[string]*ServiceInfo{},
		heartbeat:   heartbeat,
		cleanupTick: heartbeat * 3,
	}
	go r.cleanupLoop()
	return r
}

// Register 注册一个服务实例。
func (r *Registry) Register(id, name, addr string, tags map[string]string) error {
	if id == "" || name == "" || addr == "" {
		return errors.New("id, name, and addr are required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.services[name]; !ok {
		r.services[name] = map[string]*ServiceInfo{}
	}

	r.services[name][id] = &ServiceInfo{
		ID:        id,
		Name:      name,
		Addr:      addr,
		Tags:      tags,
		Status:    StatusUp,
		StartedAt: time.Now(),
		LastHeart: time.Now(),
	}
	return nil
}

// Deregister 注销一个服务实例。
func (r *Registry) Deregister(id, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if instances, ok := r.services[name]; ok {
		delete(instances, id)
		if len(instances) == 0 {
			delete(r.services, name)
		}
	}
}

// Heartbeat 更新服务心跳。
func (r *Registry) Heartbeat(id, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	instances, ok := r.services[name]
	if !ok {
		return ErrServiceNotFound
	}
	svc, ok := instances[id]
	if !ok {
		return ErrServiceNotFound
	}
	svc.LastHeart = time.Now()
	svc.Status = StatusUp
	return nil
}

// Discover 发现指定名称的健康服务实例。
// 返回的地址适合直接连接。
func (r *Registry) Discover(name string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	instances, ok := r.services[name]
	if !ok || len(instances) == 0 {
		return "", ErrServiceNotFound
	}

	// 收集健康的实例
	var healthy []*ServiceInfo
	for _, svc := range instances {
		if svc.Status == StatusUp && time.Since(svc.LastHeart) <= r.heartbeat {
			healthy = append(healthy, svc)
		}
	}
	if len(healthy) == 0 {
		return "", ErrServiceUnavailable
	}

	// 随机选择一个
	svc := healthy[rand.Intn(len(healthy))]
	return svc.Addr, nil
}

// Services 返回所有注册的服务快照。
func (r *Registry) Services() map[string][]ServiceInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(map[string][]ServiceInfo, len(r.services))
	for name, instances := range r.services {
		for _, svc := range instances {
			result[name] = append(result[name], *svc)
		}
	}
	return result
}

func (r *Registry) cleanupLoop() {
	ticker := time.NewTicker(r.cleanupTick)
	defer ticker.Stop()

	for range ticker.C {
		r.mu.Lock()
		for name, instances := range r.services {
			for id, svc := range instances {
				if time.Since(svc.LastHeart) > r.heartbeat*3 {
					svc.Status = StatusDown
					delete(instances, id)
					fmt.Printf("[CLUSTER] service %s/%s timed out, removed\n", name, id)
				}
			}
			if len(instances) == 0 {
				delete(r.services, name)
			}
		}
		r.mu.Unlock()
	}
}