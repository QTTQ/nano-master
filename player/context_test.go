package player

import (
	"sync"
	"testing"

	"github.com/QTTQ/nano-master/connection"
)

func TestNewContext(t *testing.T) {
	ctx := NewContext("player-1")
	if ctx.ID() != "player-1" {
		t.Fatalf("ID() = %q, want %q", ctx.ID(), "player-1")
	}
	if ctx.Connection() != nil {
		t.Fatal("新上下文不应有绑定的连接")
	}
	if ctx.ConnectionID() != "" {
		t.Fatalf("新上下文 ConnectionID() = %q, 期望空字符串", ctx.ConnectionID())
	}
	zone, scene := ctx.Location()
	if zone != "" || scene != "" {
		t.Fatalf("新上下文 Location() = (%q, %q), 期望 (\"\", \"\")", zone, scene)
	}
}

func TestContextID(t *testing.T) {
	ctx := NewContext("player-42")
	if ctx.ID() != "player-42" {
		t.Fatalf("ID() = %q, want %q", ctx.ID(), "player-42")
	}
}

func TestBindConnection(t *testing.T) {
	ctx := NewContext("player-1")
	conn := connection.NewMemory("conn-1")
	ctx.BindConnection(conn)

	if ctx.Connection() == nil {
		t.Fatal("BindConnection 后 Connection() 不应为 nil")
	}
	if ctx.ConnectionID() != "conn-1" {
		t.Fatalf("ConnectionID() = %q, 期望 %q", ctx.ConnectionID(), "conn-1")
	}
}

func TestBindConnectionReplace(t *testing.T) {
	ctx := NewContext("player-1")
	ctx.BindConnection(connection.NewMemory("conn-1"))
	ctx.BindConnection(connection.NewMemory("conn-2"))

	if ctx.ConnectionID() != "conn-2" {
		t.Fatalf("替换连接后 ConnectionID() = %q, 期望 %q", ctx.ConnectionID(), "conn-2")
	}
}

func TestClearConnectionMatchingID(t *testing.T) {
	ctx := NewContext("player-1")
	conn := connection.NewMemory("conn-1")
	ctx.BindConnection(conn)

	if !ctx.ClearConnection("conn-1") {
		t.Fatal("ClearConnection 匹配 ID 应返回 true")
	}
	if ctx.Connection() != nil {
		t.Fatal("ClearConnection 后 Connection() 应为 nil")
	}
	if ctx.ConnectionID() != "" {
		t.Fatalf("ClearConnection 后 ConnectionID() = %q, 期望空字符串", ctx.ConnectionID())
	}
}

func TestClearConnectionNonMatchingID(t *testing.T) {
	ctx := NewContext("player-1")
	ctx.BindConnection(connection.NewMemory("conn-1"))

	if ctx.ClearConnection("wrong-id") {
		t.Fatal("ClearConnection 不匹配 ID 应返回 false")
	}
	if ctx.Connection() == nil {
		t.Fatal("ClearConnection 不匹配 ID 不应清除连接")
	}
}

func TestClearConnectionNoBound(t *testing.T) {
	ctx := NewContext("player-1")
	if ctx.ClearConnection("any-id") {
		t.Fatal("未绑定连接时 ClearConnection 应返回 false")
	}
}

func TestClearConnectionAfterReplace(t *testing.T) {
	ctx := NewContext("player-1")
	ctx.BindConnection(connection.NewMemory("conn-1"))
	ctx.BindConnection(connection.NewMemory("conn-2"))

	// 旧的连接ID不应再能清除
	if ctx.ClearConnection("conn-1") {
		t.Fatal("替换后旧连接 ID 不应再能清除绑定")
	}
	if ctx.ConnectionID() != "conn-2" {
		t.Fatalf("连接仍应为 conn-2, 实际 = %q", ctx.ConnectionID())
	}
}

func TestSetLocation(t *testing.T) {
	ctx := NewContext("player-1")
	ctx.SetLocation("zone-1", "scene-1")

	zone, scene := ctx.Location()
	if zone != "zone-1" {
		t.Fatalf("zone = %q, 期望 %q", zone, "zone-1")
	}
	if scene != "scene-1" {
		t.Fatalf("scene = %q, 期望 %q", scene, "scene-1")
	}
}

func TestSetLocationEmpty(t *testing.T) {
	ctx := NewContext("player-1")
	ctx.SetLocation("", "")
	zone, scene := ctx.Location()
	if zone != "" || scene != "" {
		t.Fatalf("Location() = (%q, %q), 期望 (\"\", \"\")", zone, scene)
	}
}

func TestSetLocationOverwrite(t *testing.T) {
	ctx := NewContext("player-1")
	ctx.SetLocation("zone-1", "scene-1")
	ctx.SetLocation("zone-2", "scene-2")

	zone, scene := ctx.Location()
	if zone != "zone-2" {
		t.Fatalf("zone = %q, 期望 %q", zone, "zone-2")
	}
	if scene != "scene-2" {
		t.Fatalf("scene = %q, 期望 %q", scene, "scene-2")
	}
}

func TestContextConcurrentSafe(t *testing.T) {
	ctx := NewContext("player-1")
	conn := connection.NewMemory("conn-1")

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			ctx.BindConnection(conn)
			ctx.Connection()
			ctx.ConnectionID()
			ctx.ClearConnection("conn-1")
			ctx.SetLocation("zone", "scene")
			ctx.Location()
		}(i)
	}
	wg.Wait()
}