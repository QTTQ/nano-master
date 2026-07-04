package main

import (
	"encoding/json"
	"errors"
	"sync"
)

var errSessionNotFound = errors.New("session not found")

// browserSessionView 是前端直接消费的最小会话信息。
type browserSessionView struct {
	SessionID string `json:"sessionId"`
	PlayerID  string `json:"playerId"`
}

type sessionHub struct {
	mu       sync.RWMutex
	sessions map[string]*browserSession
}

func newSessionHub() *sessionHub {
	return &sessionHub{
		sessions: map[string]*browserSession{},
	}
}

func (h *sessionHub) create(sessionID, playerID string) *browserSession {
	h.mu.Lock()
	defer h.mu.Unlock()

	session := &browserSession{
		SessionID: sessionID,
		PlayerID:  playerID,
	}
	h.sessions[sessionID] = session
	return session
}

func (h *sessionHub) session(sessionID string) (*browserSession, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	session := h.sessions[sessionID]
	if session == nil {
		return nil, errSessionNotFound
	}
	return session, nil
}

type browserSession struct {
	SessionID string
	PlayerID  string

	mu          sync.RWMutex
	eventBuffer [][]byte
	streams     map[chan []byte]struct{}
}

func (s *browserSession) connection() *browserConnection {
	return &browserConnection{
		id:      s.SessionID,
		session: s,
	}
}

func (s *browserSession) appendEvent(payload []byte) {
	s.mu.Lock()

	buf := make([]byte, len(payload))
	copy(buf, payload)
	s.eventBuffer = append(s.eventBuffer, buf)
	if len(s.eventBuffer) > 64 {
		s.eventBuffer = append([][]byte(nil), s.eventBuffer[len(s.eventBuffer)-64:]...)
	}
	streams := make([]chan []byte, 0, len(s.streams))
	for ch := range s.streams {
		streams = append(streams, ch)
	}
	s.mu.Unlock()

	for _, ch := range streams {
		select {
		case ch <- buf:
		default:
		}
	}
}

func (s *browserSession) events() [][]byte {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([][]byte, 0, len(s.eventBuffer))
	for _, payload := range s.eventBuffer {
		buf := make([]byte, len(payload))
		copy(buf, payload)
		out = append(out, buf)
	}
	return out
}

func (s *browserSession) eventsJSON() []jsonEvent {
	raw := s.events()
	out := make([]jsonEvent, 0, len(raw))
	for _, payload := range raw {
		var event jsonEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			continue
		}
		out = append(out, event)
	}
	return out
}

func (s *browserSession) view() browserSessionView {
	return browserSessionView{
		SessionID: s.SessionID,
		PlayerID:  s.PlayerID,
	}
}

func (s *browserSession) subscribe() (<-chan []byte, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.streams == nil {
		s.streams = map[chan []byte]struct{}{}
	}
	ch := make(chan []byte, 16)
	s.streams[ch] = struct{}{}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.streams, ch)
		close(ch)
	}
}

type jsonEvent struct {
	Type    string          `json:"type"`
	Route   string          `json:"route,omitempty"`
	Payload json.RawMessage `json:"payload"`
}
