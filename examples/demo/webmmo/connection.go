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

func (c *browserConnection) ID() string {
	return c.id
}

func (c *browserConnection) Send(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.session == nil {
		return nil
	}
	c.session.appendEvent(payload)
	return nil
}

func (c *browserConnection) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}
