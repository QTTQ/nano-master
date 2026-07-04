package gateway

import (
	"errors"
	"sync"

	"github.com/QTTQ/nano-masterai/connection"
	"github.com/QTTQ/nano-masterai/player"
	"github.com/QTTQ/nano-masterai/world"
)

// Gateway 负责连接、玩家上下文与场景之间的接入绑定。
type Gateway struct {
	mu          sync.RWMutex
	connections map[string]connection.Connection
	players     map[string]*player.Context
}

// New 创建网关实例。
func New() *Gateway {
	return &Gateway{
		connections: map[string]connection.Connection{},
		players:     map[string]*player.Context{},
	}
}

// BindPlayer 将连接绑定到玩家。
// 如果玩家已经存在，则复用原有上下文并替换活动连接。
func (g *Gateway) BindPlayer(conn connection.Connection, playerID string) *player.Context {
	g.mu.Lock()
	defer g.mu.Unlock()

	ctx, ok := g.players[playerID]
	if !ok {
		ctx = player.NewContext(playerID)
		g.players[playerID] = ctx
	} else {
		oldConn := ctx.Connection()
		if oldConn != nil && oldConn.ID() != conn.ID() {
			delete(g.connections, oldConn.ID())
			_ = oldConn.Close()
		}
	}
	ctx.BindConnection(conn)
	g.connections[conn.ID()] = conn
	return ctx
}

// EnsurePlayer 确保网关内存在一个玩家上下文，即使当前没有活动连接。
func (g *Gateway) EnsurePlayer(playerID string) *player.Context {
	g.mu.Lock()
	defer g.mu.Unlock()

	ctx, ok := g.players[playerID]
	if !ok {
		ctx = player.NewContext(playerID)
		g.players[playerID] = ctx
	}
	return ctx
}

// EnterScene 让玩家进入目标场景。
func (g *Gateway) EnterScene(ctx *player.Context, scene *world.Scene) *world.SceneActor {
	return scene.EnterPlayer(ctx)
}

// Player 返回指定玩家上下文。
func (g *Gateway) Player(playerID string) *player.Context {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.players[playerID]
}

// Players 返回当前网关内的所有玩家快照。
func (g *Gateway) Players() []*player.Context {
	g.mu.RLock()
	defer g.mu.RUnlock()

	players := make([]*player.Context, 0, len(g.players))
	for _, ctx := range g.players {
		players = append(players, ctx)
	}
	return players
}

// PlayersIn 返回位于指定场景中的所有玩家。
func (g *Gateway) PlayersIn(zoneID, sceneID string) []*player.Context {
	g.mu.RLock()
	defer g.mu.RUnlock()

	players := make([]*player.Context, 0, len(g.players))
	for _, ctx := range g.players {
		currentZone, currentScene := ctx.Location()
		if currentZone == zoneID && currentScene == sceneID {
			players = append(players, ctx)
		}
	}
	return players
}

// PlayersInZone 返回位于指定区域中的所有玩家。
func (g *Gateway) PlayersInZone(zoneID string) []*player.Context {
	g.mu.RLock()
	defer g.mu.RUnlock()

	players := make([]*player.Context, 0, len(g.players))
	for _, ctx := range g.players {
		currentZone, _ := ctx.Location()
		if currentZone == zoneID {
			players = append(players, ctx)
		}
	}
	return players
}

// Disconnect 断开一个活动连接，并清理玩家绑定。
func (g *Gateway) Disconnect(connectionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.connections[connectionID]
	if !ok {
		return errors.New("connection not found")
	}
	delete(g.connections, connectionID)
	for _, ctx := range g.players {
		if ctx.ClearConnection(connectionID) {
			break
		}
	}
	return conn.Close()
}

// ConnectionCount 返回活动连接数量。
func (g *Gateway) ConnectionCount() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.connections)
}
