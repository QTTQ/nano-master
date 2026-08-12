package connection

import (
	"sync"
	"testing"
)

func TestNewMemory(t *testing.T) {
	m := NewMemory("test-conn")
	if m.ID() != "test-conn" {
		t.Fatalf("ID() = %q, want %q", m.ID(), "test-conn")
	}
	if m.Closed() {
		t.Fatal("新创建的连接不应处于已关闭状态")
	}
}

func TestMemoryID(t *testing.T) {
	m := NewMemory("conn-42")
	if m.ID() != "conn-42" {
		t.Fatalf("ID() = %q, want %q", m.ID(), "conn-42")
	}
}

func TestMemorySendAndOutbox(t *testing.T) {
	m := NewMemory("test-conn")
	msg1 := []byte("hello")
	msg2 := []byte("world")

	if err := m.Send(msg1); err != nil {
		t.Fatalf("Send 失败: %v", err)
	}
	if err := m.Send(msg2); err != nil {
		t.Fatalf("Send 失败: %v", err)
	}

	outbox := m.Outbox()
	if len(outbox) != 2 {
		t.Fatalf("Outbox 长度 = %d, 期望 2", len(outbox))
	}
	if string(outbox[0]) != "hello" {
		t.Fatalf("outbox[0] = %q, 期望 %q", outbox[0], "hello")
	}
	if string(outbox[1]) != "world" {
		t.Fatalf("outbox[1] = %q, 期望 %q", outbox[1], "world")
	}
}

func TestMemorySendAfterClose(t *testing.T) {
	m := NewMemory("test-conn")
	m.Close()
	if !m.Closed() {
		t.Fatal("Close 后 Closed() 应返回 true")
	}
	if err := m.Send([]byte("after-close")); err != nil {
		t.Fatalf("关闭后 Send 不应返回错误: %v", err)
	}
	if len(m.Outbox()) != 0 {
		t.Fatal("关闭后发送的消息不应出现在 Outbox 中")
	}
}

func TestMemoryCloseIdempotent(t *testing.T) {
	m := NewMemory("test-conn")
	m.Close()
	m.Close() // 再次关闭应无副作用
	if !m.Closed() {
		t.Fatal("多次 Close 后 Closed() 仍应返回 true")
	}
}

func TestMemoryOutboxIsolation(t *testing.T) {
	m := NewMemory("test-conn")
	original := []byte("original")
	m.Send(original)

	// 修改原始切片不应影响已发送的消息
	original[0] = 'X'
	outbox := m.Outbox()
	if string(outbox[0]) != "original" {
		t.Fatalf("Outbox 应保存原始切片副本: got %q, want %q", outbox[0], "original")
	}

	// 修改 Outbox 返回的切片不应影响连接内部状态
	outbox[0][0] = 'Y'
	second := m.Outbox()
	if second[0][0] != 'o' {
		t.Fatal("Outbox 返回的副本不应与内部状态共享内存")
	}
}

func TestMemoryConcurrentSafe(t *testing.T) {
	m := NewMemory("test-conn")
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			m.Send([]byte("msg"))
			m.Outbox()
			m.Closed()
		}(i)
	}
	wg.Wait()
	m.Close()
}

func TestMemoryEmptyOutbox(t *testing.T) {
	m := NewMemory("test-conn")
	outbox := m.Outbox()
	if len(outbox) != 0 {
		t.Fatalf("新连接的 Outbox 长度 = %d, 期望 0", len(outbox))
	}
}

func TestMemoryOutboxMultipleReads(t *testing.T) {
	m := NewMemory("test-conn")
	m.Send([]byte("msg1"))
	m.Send([]byte("msg2"))

	first := m.Outbox()
	second := m.Outbox()

	if len(first) != 2 || len(second) != 2 {
		t.Fatal("多次读取 Outbox 应返回相同长度")
	}
	if string(first[0]) != string(second[0]) {
		t.Fatal("多次读取 Outbox 应返回相同内容")
	}
}