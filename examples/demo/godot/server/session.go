package main

import (
	"context"
	"sync"

	"github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/world"
)

type playerSession struct {
	mu                   sync.Mutex
	scene                *world.Scene
	drops                []godot.DropState
	inventory            map[string]int
	run                  *world.InstanceRun
	instanceGroupID      string
	generation           uint64
	activeCancel         context.CancelFunc
	acceptedSequence     uint64
	acknowledgedSequence uint64
}

// claim 把当前连接设为玩家唯一活跃连接，并取消此前仍在运行的连接。
func (s *playerSession) claim(parent context.Context) (context.Context, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeCancel != nil {
		s.activeCancel()
	}
	connectionContext, cancel := context.WithCancel(parent)
	s.generation++
	s.activeCancel = cancel
	return connectionContext, s.generation
}

// active 判断连接代次是否仍拥有该玩家会话。
func (s *playerSession) active(generation uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeCancel != nil && s.generation == generation
}

// release 只释放仍与指定代次匹配的连接，旧连接不能关闭后来者。
func (s *playerSession) release(generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != generation || s.activeCancel == nil {
		return
	}
	s.activeCancel()
	s.activeCancel = nil
}

// applyCommand 把连接所有权校验、序号校验和状态修改放在同一临界区。
// 新连接接管玩家时会等待正在提交的旧连接命令结束，接管完成后旧连接不能再写入。
func (s *playerSession) applyCommand(generation, sequence uint64, acknowledge bool, apply func(*playerSession) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeCancel == nil || s.generation != generation || sequence == 0 || sequence <= s.acceptedSequence {
		return false
	}
	if apply == nil || !apply(s) {
		return false
	}
	s.acceptedSequence = sequence
	if acknowledge && sequence > s.acknowledgedSequence {
		s.acknowledgedSequence = sequence
	}
	return true
}

// acknowledgeSequence 在服务端完成命令裁定后推进会话确认游标。
func (s *playerSession) acknowledgeSequence(generation, sequence uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeCancel == nil || s.generation != generation {
		return
	}
	if sequence > s.acknowledgedSequence {
		s.acknowledgedSequence = sequence
	}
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

func returnToField(state *playerSession, field *world.Scene, playerID string) bool {
	if state == nil || field == nil {
		return false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return returnToFieldLocked(state, field, playerID)
}

func returnToFieldLocked(state *playerSession, field *world.Scene, playerID string) bool {
	if state.run == nil || !state.run.Completed() {
		return false
	}
	state.scene.LeaveActor(playerID)
	state.scene = field
	state.run = nil
	state.instanceGroupID = ""
	state.drops = nil
	if field.Actor(playerID) == nil {
		field.Enter(world.PlayerEntity(playerID))
	}
	return true
}
