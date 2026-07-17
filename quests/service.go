package quests

import (
	"errors"
	"sync"
	"time"
)

var (
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
	// ErrQuestIDRequired 表示任务 ID 不能为空。
	ErrQuestIDRequired = errors.New("quest id is required")
	// ErrQuestNotFound 表示任务不存在。
	ErrQuestNotFound = errors.New("quest not found")
)

// Status 表示任务当前状态。
type Status string

const (
	// StatusAccepted 表示任务已接取但尚未完成。
	StatusAccepted Status = "accepted"
	// StatusCompleted 表示任务目标已经达成。
	StatusCompleted Status = "completed"
)

// Entry 表示一条任务状态记录。
type Entry struct {
	QuestID     string    `json:"questId"`
	Status      Status    `json:"status"`
	Progress    int       `json:"progress"`
	Target      int       `json:"target"`
	AcceptedAt  time.Time `json:"acceptedAt"`
	CompletedAt time.Time `json:"completedAt,omitempty"`
}

// Repository 定义任务服务的仓储替换点。
type Repository interface {
	Snapshot(playerID string) (map[string]Entry, error)
	SaveSnapshot(playerID string, snapshot map[string]Entry) error
}

// Service 提供任务状态的通用内存实现。
// 它只负责状态流转，不直接实现剧情脚本、条件判定和奖励发放。
type Service struct {
	mu     sync.RWMutex
	quests map[string]map[string]Entry
	loaded map[string]bool
	repo   Repository
}

// New 创建任务服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的任务服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		quests: map[string]map[string]Entry{},
		loaded: map[string]bool{},
		repo:   repo,
	}
}

// Accept 接取一条任务。
func (s *Service) Accept(playerID, questID string, target int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if questID == "" {
		return ErrQuestIDRequired
	}
	if target <= 0 {
		target = 1
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	playerQuests := s.ensurePlayerQuestsLocked(playerID)
	playerQuests[questID] = Entry{
		QuestID:    questID,
		Status:     StatusAccepted,
		Target:     target,
		AcceptedAt: time.Now(),
	}
	return s.saveLocked(playerID)
}

// Advance 推进一条任务进度。
func (s *Service) Advance(playerID, questID string, delta int) (Entry, error) {
	if playerID == "" {
		return Entry{}, ErrPlayerIDRequired
	}
	if questID == "" {
		return Entry{}, ErrQuestIDRequired
	}
	if delta <= 0 {
		delta = 1
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Entry{}, err
	}
	playerQuests := s.ensurePlayerQuestsLocked(playerID)
	entry, ok := playerQuests[questID]
	if !ok {
		return Entry{}, ErrQuestNotFound
	}
	if entry.Status == StatusCompleted {
		return entry, nil
	}
	entry.Progress += delta
	if entry.Progress >= entry.Target {
		entry.Progress = entry.Target
		entry.Status = StatusCompleted
		if entry.CompletedAt.IsZero() {
			entry.CompletedAt = time.Now()
		}
	}
	playerQuests[questID] = entry
	if err := s.saveLocked(playerID); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Snapshot 返回当前任务快照。
func (s *Service) Snapshot(playerID string) map[string]Entry {
	if playerID == "" {
		return map[string]Entry{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneSnapshot(s.quests[playerID])
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.quests[playerID] = map[string]Entry{}
		s.loaded[playerID] = true
		return nil
	}

	snapshot, err := s.repo.Snapshot(playerID)
	if err != nil {
		return err
	}
	s.quests[playerID] = cloneSnapshot(snapshot)
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveSnapshot(playerID, cloneSnapshot(s.quests[playerID]))
}

func (s *Service) ensurePlayerQuestsLocked(playerID string) map[string]Entry {
	playerQuests := s.quests[playerID]
	if playerQuests == nil {
		playerQuests = map[string]Entry{}
		s.quests[playerID] = playerQuests
	}
	return playerQuests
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
