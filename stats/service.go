package stats

import (
	"errors"
	"sync"
)

var (
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
	// ErrStatIDRequired 表示属性 ID 不能为空。
	ErrStatIDRequired = errors.New("stat id is required")
	// ErrStatNotFound 表示属性不存在。
	ErrStatNotFound = errors.New("stat not found")
)

// Value 表示一条角色属性。
// Base 表示基础值，Current 表示当前值，后续可继续接入装备、Buff 和临时修正。
type Value struct {
	Base    int `json:"base"`
	Current int `json:"current"`
}

// Repository 定义属性服务的仓储替换点。
type Repository interface {
	Snapshot(playerID string) (map[string]Value, error)
	SaveSnapshot(playerID string, snapshot map[string]Value) error
}

// Service 提供角色属性的通用内存实现。
// 它负责基础值和当前值的读写，不直接内置职业、升级或公式策划。
type Service struct {
	mu     sync.RWMutex
	values map[string]map[string]Value
	loaded map[string]bool
	repo   Repository
}

// New 创建属性服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的属性服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		values: map[string]map[string]Value{},
		loaded: map[string]bool{},
		repo:   repo,
	}
}

// Set 设置一条属性值。
func (s *Service) Set(playerID, statID string, value Value) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if statID == "" {
		return ErrStatIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	playerStats := s.ensurePlayerStatsLocked(playerID)
	playerStats[statID] = normalizeValue(value)
	return s.saveLocked(playerID)
}

// Get 返回一条属性值。
func (s *Service) Get(playerID, statID string) (Value, bool) {
	if playerID == "" || statID == "" {
		return Value{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Value{}, false
	}
	value, ok := s.values[playerID][statID]
	return value, ok
}

// Adjust 对一条属性做增量修改。
func (s *Service) Adjust(playerID, statID string, baseDelta, currentDelta int) (Value, error) {
	if playerID == "" {
		return Value{}, ErrPlayerIDRequired
	}
	if statID == "" {
		return Value{}, ErrStatIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Value{}, err
	}
	playerStats := s.ensurePlayerStatsLocked(playerID)
	value, ok := playerStats[statID]
	if !ok {
		return Value{}, ErrStatNotFound
	}
	value.Base += baseDelta
	value.Current += currentDelta
	value = normalizeValue(value)
	playerStats[statID] = value
	if err := s.saveLocked(playerID); err != nil {
		return Value{}, err
	}
	return value, nil
}

// Snapshot 返回玩家当前属性快照。
func (s *Service) Snapshot(playerID string) map[string]Value {
	if playerID == "" {
		return map[string]Value{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneSnapshot(s.values[playerID])
}

// Current 返回玩家某条属性的当前值。
func (s *Service) Current(playerID, statID string) int {
	value, ok := s.Get(playerID, statID)
	if !ok {
		return 0
	}
	return value.Current
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.values[playerID] = map[string]Value{}
		s.loaded[playerID] = true
		return nil
	}

	snapshot, err := s.repo.Snapshot(playerID)
	if err != nil {
		return err
	}
	s.values[playerID] = cloneSnapshot(snapshot)
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveSnapshot(playerID, cloneSnapshot(s.values[playerID]))
}

func (s *Service) ensurePlayerStatsLocked(playerID string) map[string]Value {
	playerStats := s.values[playerID]
	if playerStats == nil {
		playerStats = map[string]Value{}
		s.values[playerID] = playerStats
	}
	return playerStats
}

func normalizeValue(value Value) Value {
	if value.Base < 0 {
		value.Base = 0
	}
	if value.Current < 0 {
		value.Current = 0
	}
	return value
}

func cloneSnapshot(snapshot map[string]Value) map[string]Value {
	if len(snapshot) == 0 {
		return map[string]Value{}
	}
	out := make(map[string]Value, len(snapshot))
	for key, value := range snapshot {
		out[key] = value
	}
	return out
}
