package main

import "sync"

// browserConnection 把运行时的连接输出桥接到浏览器会话事件缓冲。
// Demo 先用内存缓冲承接，后续再把同一份缓冲复用给 SSE 输出。
type browserConnection struct {
	id      string
	session *browserSession

	mu     sync.Mutex
	closed bool
}

// ID 返回浏览器会话对应的演示连接 ID。
func (c *browserConnection) ID() string {
	return c.id
}

// Send 把运行时输出追加到浏览器会话的事件缓冲。
func (c *browserConnection) Send(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.session == nil {
		return nil
	}
	c.session.appendEvent(payload)
	return nil
}

// Close 标记演示连接已关闭，阻止后续输出进入会话缓冲。
func (c *browserConnection) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}
