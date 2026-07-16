package game

import (
	"errors"
	"sync"
)

// Party 是面向小型多人玩法的轻量队伍，容量限制为 2–8 人。
type Party struct {
	mu       sync.RWMutex
	id       string
	leaderID string
	max      int
	members  []string
}

// NewParty 创建一支以 leaderID 为首位成员的队伍。
func NewParty(id, leaderID string, maxPlayers int) (*Party, error) {
	if id == "" || leaderID == "" {
		return nil, errors.New("party id and leader id are required")
	}
	if maxPlayers < 2 || maxPlayers > 8 {
		return nil, errors.New("party capacity must be between 2 and 8")
	}
	return &Party{id: id, leaderID: leaderID, max: maxPlayers, members: []string{leaderID}}, nil
}

// Add 添加一位唯一成员。
func (p *Party) Add(playerID string) error {
	if playerID == "" {
		return errors.New("party player id is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, memberID := range p.members {
		if memberID == playerID {
			return nil
		}
	}
	if len(p.members) >= p.max {
		return errors.New("party is full")
	}
	p.members = append(p.members, playerID)
	return nil
}

// Members 返回稳定成员副本。
func (p *Party) Members() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]string(nil), p.members...)
}

// ID 返回队伍稳定 ID，可作为共享副本的运行键。
func (p *Party) ID() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.id
}

// Has 返回指定玩家是否属于队伍。
func (p *Party) Has(playerID string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, memberID := range p.members {
		if memberID == playerID {
			return true
		}
	}
	return false
}

// LeaderID 返回队长玩家 ID。
func (p *Party) LeaderID() string { p.mu.RLock(); defer p.mu.RUnlock(); return p.leaderID }
