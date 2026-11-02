package rediscache

import (
	"testing"
	"time"

	rt "github.com/QTTQ/nano-master/runtime"
)

// memoryRepo 是一个内存中的 PlayerSnapshotRepository 实现。
type memoryRepo struct {
	data map[string]rt.PlayerSnapshot
}

func (m *memoryRepo) Load(playerID string) (rt.PlayerSnapshot, error) {
	snapshot, ok := m.data[playerID]
	if !ok {
		return rt.PlayerSnapshot{}, nil
	}
	return snapshot, nil
}

func (m *memoryRepo) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	if m.data == nil {
		m.data = make(map[string]rt.PlayerSnapshot)
	}
	m.data[playerID] = snapshot
	return nil
}

func TestCacheMiss(t *testing.T) {
	client := NewMemoryClient()
	repo := &memoryRepo{}

	cache := NewPlayerSnapshotCache(client, repo, time.Minute, nil)

	// 缓存未命中，回退到仓储
	snapshot, err := cache.Load("p1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if snapshot.PlayerID != "" {
		t.Fatalf("expected empty snapshot, got %+v", snapshot)
	}
}

func TestCacheHit(t *testing.T) {
	client := NewMemoryClient()
	repo := &memoryRepo{}

	// 先保存数据
	_ = repo.Save("p1", rt.PlayerSnapshot{
		PlayerID: "p1", ZoneID: "zone1", SceneID: "scene1", Health: 100,
	})

	cache := NewPlayerSnapshotCache(client, repo, time.Minute, nil)

	// 第一次加载会写入缓存
	snapshot, err := cache.Load("p1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if snapshot.PlayerID != "p1" || snapshot.Health != 100 {
		t.Fatalf("expected p1 health 100, got %+v", snapshot)
	}

	// 清空仓储，验证缓存命中
	repo.data = nil

	snapshot, err = cache.Load("p1")
	if err != nil {
		t.Fatalf("Load cached: %v", err)
	}
	if snapshot.PlayerID != "p1" {
		t.Fatalf("expected cached result, got empty")
	}
}

func TestCacheInvalidate(t *testing.T) {
	client := NewMemoryClient()
	repo := &memoryRepo{}

	_ = repo.Save("p1", rt.PlayerSnapshot{
		PlayerID: "p1", ZoneID: "zone1", SceneID: "scene1", Health: 100,
	})

	cache := NewPlayerSnapshotCache(client, repo, time.Minute, nil)

	// 填充缓存
	_, _ = cache.Load("p1")

	// 主动失效
	if err := cache.Invalidate("p1"); err != nil {
		t.Fatalf("Invalidate: %v", err)
	}

	// 清空仓储，此时缓存已失效，应返回空
	repo.data = nil

	snapshot, err := cache.Load("p1")
	if err != nil {
		t.Fatalf("Load after invalidate: %v", err)
	}
	if snapshot.PlayerID != "" {
		t.Fatalf("expected empty after cache invalidate, got %+v", snapshot)
	}
}

func TestMemoryClient(t *testing.T) {
	client := NewMemoryClient()

	val, err := client.Get(nil, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent key")
	}
	if val != "" {
		t.Fatalf("expected empty val, got %s", val)
	}

	if err := client.Set(nil, "key1", "value1", 0); err != nil {
		t.Fatalf("Set: %v", err)
	}

	val, err = client.Get(nil, "key1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if val != "value1" {
		t.Fatalf("expected value1, got %s", val)
	}

	if err := client.Del(nil, "key1"); err != nil {
		t.Fatalf("Del: %v", err)
	}

	_, err = client.Get(nil, "key1")
	if err == nil {
		t.Fatal("expected error after delete")
	}
}