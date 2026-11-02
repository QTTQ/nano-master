package cluster

import (
	"testing"
	"time"
)

func TestRegisterAndDiscover(t *testing.T) {
	r := NewRegistry(time.Second)

	if err := r.Register("s1", "scene", ":9001", nil); err != nil {
		t.Fatalf("Register: %v", err)
	}

	addr, err := r.Discover("scene")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if addr != ":9001" {
		t.Fatalf("expected :9001, got %s", addr)
	}
}

func TestDiscoverNotFound(t *testing.T) {
	r := NewRegistry(time.Second)

	_, err := r.Discover("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent service")
	}
}

func TestDeregister(t *testing.T) {
	r := NewRegistry(time.Second)

	_ = r.Register("s1", "scene", ":9001", nil)
	r.Deregister("s1", "scene")

	_, err := r.Discover("scene")
	if err == nil {
		t.Fatal("expected error after deregister")
	}
}

func TestHeartbeat(t *testing.T) {
	r := NewRegistry(100 * time.Millisecond)

	_ = r.Register("s1", "scene", ":9001", nil)

	// 发送心跳
	if err := r.Heartbeat("s1", "scene"); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}

	// 等待心跳超时
	time.Sleep(200 * time.Millisecond)

	_, err := r.Discover("scene")
	if err == nil {
		t.Fatal("expected service to be unavailable after heartbeat timeout")
	}
}

func TestRegisterRequiresFields(t *testing.T) {
	r := NewRegistry(time.Second)

	if err := r.Register("", "scene", ":9001", nil); err == nil {
		t.Fatal("expected error for empty id")
	}
	if err := r.Register("s1", "", ":9001", nil); err == nil {
		t.Fatal("expected error for empty name")
	}
	if err := r.Register("s1", "scene", "", nil); err == nil {
		t.Fatal("expected error for empty addr")
	}
}

func TestDiscoverEmptyService(t *testing.T) {
	r := NewRegistry(time.Second)

	_, err := r.Discover("")
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestServices(t *testing.T) {
	r := NewRegistry(time.Second)

	_ = r.Register("s1", "scene", ":9001", map[string]string{"zone": "1"})
	_ = r.Register("s2", "scene", ":9002", nil)
	_ = r.Register("s3", "gateway", ":8080", nil)

	services := r.Services()
	if len(services) != 2 {
		t.Fatalf("expected 2 service types, got %d", len(services))
	}

	sceneServices := services["scene"]
	if len(sceneServices) != 2 {
		t.Fatalf("expected 2 scene services, got %d", len(sceneServices))
	}

	gatewayServices := services["gateway"]
	if len(gatewayServices) != 1 {
		t.Fatalf("expected 1 gateway service, got %d", len(gatewayServices))
	}
}

func TestHeartbeatUnknownService(t *testing.T) {
	r := NewRegistry(time.Second)

	err := r.Heartbeat("s1", "nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown service")
	}
}