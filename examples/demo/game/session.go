package main

import (
	"sync"
	"time"
)

// Session 会话
type Session struct {
	PlayerID  string
	Token     string
	CreatedAt time.Time
	LastSeen  time.Time
}

// SessionManager 会话管理
type SessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*Session // token -> session
	players  map[string]string   // playerID -> token
}

// NewSessionManager 创建会话管理器
func NewSessionManager() *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*Session),
		players:  make(map[string]string),
	}
}

// CreateSession 为玩家创建新会话，返回token
func (sm *SessionManager) CreateSession(playerID string) string {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	// 如果已有 session，先移除
	if token, ok := sm.players[playerID]; ok {
		delete(sm.sessions, token)
	}
	token := playerID + "_" + time.Now().Format("150405.000")
	sm.sessions[token] = &Session{
		PlayerID:  playerID,
		Token:     token,
		CreatedAt: time.Now(),
		LastSeen:  time.Now(),
	}
	sm.players[playerID] = token
	return token
}

// GetPlayerID 通过token获取玩家ID
func (sm *SessionManager) GetPlayerID(token string) (string, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	s, ok := sm.sessions[token]
	if !ok {
		return "", false
	}
	return s.PlayerID, true
}

// Touch 更新会话最后活跃时间
func (sm *SessionManager) Touch(token string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if s, ok := sm.sessions[token]; ok {
		s.LastSeen = time.Now()
	}
}

// RemoveSession 按token移除会话
func (sm *SessionManager) RemoveSession(token string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if s, ok := sm.sessions[token]; ok {
		delete(sm.players, s.PlayerID)
		delete(sm.sessions, token)
	}
}

// RemovePlayer 按玩家ID移除会话
func (sm *SessionManager) RemovePlayer(playerID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if token, ok := sm.players[playerID]; ok {
		delete(sm.sessions, token)
		delete(sm.players, playerID)
	}
}