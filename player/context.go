package player

import (
	"sync"

	"github.com/QTTQ/nano-masterai/connection"
)

// Context 保存玩家跨场景、跨连接的稳定上下文。
type Context struct {
	id           string
	mu           sync.RWMutex
	conn         connection.Connection
	currentZone  string
	currentScene string
}

// NewContext 创建玩家上下文。
func NewContext(id string) *Context {
	return &Context{id: id}
}

// ID 返回玩家 ID。
func (p *Context) ID() string {
	return p.id
}

// BindConnection 绑定一个活动连接。
func (p *Context) BindConnection(conn connection.Connection) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conn = conn
}

// ClearConnection 在连接 ID 匹配时解除绑定。
func (p *Context) ClearConnection(connectionID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil || p.conn.ID() != connectionID {
		return false
	}
	p.conn = nil
	return true
}

// Connection 返回当前绑定连接。
func (p *Context) Connection() connection.Connection {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.conn
}

// ConnectionID 返回当前连接 ID。
func (p *Context) ConnectionID() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.conn == nil {
		return ""
	}
	return p.conn.ID()
}

// SetLocation 更新玩家当前位置。
func (p *Context) SetLocation(zoneID, sceneID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.currentZone = zoneID
	p.currentScene = sceneID
}

// Location 返回玩家当前位置。
func (p *Context) Location() (string, string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.currentZone, p.currentScene
}
