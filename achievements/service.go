package achievements

import (
	"errors"
	"sync"
	"time"
)

var (
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
	// ErrAchievementIDRequired 表示成就 ID 不能为空。
	ErrAchievementIDRequired = errors.New("achievement id is required")
	// ErrAchievementNotFound 表示成就不存在。
	ErrAchievementNotFound = errors.New("achievement not found")
	// ErrAchievementNotCompleted 表示成就尚未完成，不能领奖。
	ErrAchievementNotCompleted = errors.New("achievement not completed")
)

// Entry 表示一条成就进度记录。
type Entry struct {
	AchievementID string    `json:"achievementId"`
	Progress      int       `json:"progress"`
	Target        int       `json:"target"`
	CompletedAt   time.Time `json:"completedAt,omitempty"`
	ClaimedAt     time.Time `json:"claimedAt,omitempty"`
}

// Repository 定义成就服务的仓储替换点。
type Repository interface {
	Snapshot(playerID string) (map[string]Entry, error)
	SaveSnapshot(playerID string, snapshot map[string]Entry) error
}

// Service 提供成就进度的通用内存实现。
// 它负责累计、完成和领奖状态，不直接实现成就文案、积分和奖励发放。
type Service struct {
	mu           sync.RWMutex
	achievements map[string]map[string]Entry
	loaded       map[string]bool
	repo         Repository
}

// New 创建成就服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的成就服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		achievements: map[string]map[string]Entry{},
		loaded:       map[string]bool{},
		repo:         repo,
	}
}

// Track 累计一条成就进度。
func (s *Service) Track(playerID, achievementID string, delta, target int) (Entry, error) {
	if playerID == "" {
		return Entry{}, ErrPlayerIDRequired
	}
	if achievementID == "" {
		return Entry{}, ErrAchievementIDRequired
	}
	if delta <= 0 {
		delta = 1
	}
	if target <= 0 {
		target = delta
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Entry{}, err
	}
	playerAchievements := s.ensurePlayerAchievementsLocked(playerID)
	entry := playerAchievements[achievementID]
	if entry.AchievementID == "" {
		entry.AchievementID = achievementID
		entry.Target = target
	}
	if entry.Target <= 0 {
		entry.Target = target
	}
	entry.Progress += delta
	if entry.Progress >= entry.Target {
		entry.Progress = entry.Target
		if entry.CompletedAt.IsZero() {
			entry.CompletedAt = time.Now()
		}
	}
	playerAchievements[achievementID] = entry
	if err := s.saveLocked(playerID); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Claim 领取一条已完成成就。
func (s *Service) Claim(playerID, achievementID string) (Entry, error) {
	if playerID == "" {
		return Entry{}, ErrPlayerIDRequired
	}
	if achievementID == "" {
		return Entry{}, ErrAchievementIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Entry{}, err
	}
	playerAchievements := s.ensurePlayerAchievementsLocked(playerID)
	entry, ok := playerAchievements[achievementID]
	if !ok {
		return Entry{}, ErrAchievementNotFound
	}
	if entry.CompletedAt.IsZero() {
		return Entry{}, ErrAchievementNotCompleted
	}
	if entry.ClaimedAt.IsZero() {
		entry.ClaimedAt = time.Now()
		playerAchievements[achievementID] = entry
		if err := s.saveLocked(playerID); err != nil {
			return Entry{}, err
		}
	}
	return entry, nil
}

// Snapshot 返回当前成就快照。
func (s *Service) Snapshot(playerID string) map[string]Entry {
	if playerID == "" {
		return map[string]Entry{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneSnapshot(s.achievements[playerID])
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.achievements[playerID] = map[string]Entry{}
		s.loaded[playerID] = true
		return nil
	}

	snapshot, err := s.repo.Snapshot(playerID)
	if err != nil {
		return err
	}
	s.achievements[playerID] = cloneSnapshot(snapshot)
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveSnapshot(playerID, cloneSnapshot(s.achievements[playerID]))
}

func (s *Service) ensurePlayerAchievementsLocked(playerID string) map[string]Entry {
	playerAchievements := s.achievements[playerID]
	if playerAchievements == nil {
		playerAchievements = map[string]Entry{}
		s.achievements[playerID] = playerAchievements
	}
	return playerAchievements
}

func cloneSnapshot(snapshot map[string]Entry) map[string]Entry {
	if len(snapshot) == 0 {
		return map[string]Entry{}
	}
	out := make(map[string]Entry, len(snapshot))
	for key, value := range snapshot {
		out[key] = value
	}
	return out
}
