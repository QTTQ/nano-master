package main

import (
	"sync"

	"github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/world"
)

type playerSession struct {
	scene     *world.Scene
	drops     []godot.DropState
	inventory map[string]int
}

type sessionStore struct {
	mu      sync.Mutex
	players map[string]*playerSession
}

func newSessionStore() *sessionStore { return &sessionStore{players: map[string]*playerSession{}} }

func (s *sessionStore) loadOrCreate(playerID string, field *world.Scene) *playerSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.players[playerID]; current != nil {
		return current
	}
	created := &playerSession{scene: field, inventory: map[string]int{}}
	s.players[playerID] = created
	return created
}
