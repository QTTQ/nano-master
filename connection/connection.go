package connection

import "sync"

// Connection 定义运行时依赖的最小连接能力。
type Connection interface {
	ID() string
	Send([]byte) error
	Close() error
}

// Memory 是一个内存连接实现，主要用于测试和本地演示。
type Memory struct {
	id     string
	mu     sync.Mutex
	closed bool
	outbox [][]byte
}

// NewMemory 创建内存连接。
func NewMemory(id string) *Memory {
	return &Memory{id: id}
}

// ID 返回连接 ID。
func (c *Memory) ID() string {
	return c.id
}

// Send 复制并保存输出消息，避免外部切片复用污染已发送数据。
func (c *Memory) Send(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	buf := make([]byte, len(payload))
	copy(buf, payload)
	c.outbox = append(c.outbox, buf)
	return nil
}

// Close 关闭连接。
func (c *Memory) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

// Closed 返回连接是否已关闭。
func (c *Memory) Closed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// Outbox 返回当前已发送消息的只读副本。
func (c *Memory) Outbox() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([][]byte, 0, len(c.outbox))
	for _, msg := range c.outbox {
		buf := make([]byte, len(msg))
		copy(buf, msg)
		out = append(out, buf)
	}
	return out
}
