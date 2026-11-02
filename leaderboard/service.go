// Package leaderboard 提供排行榜和排名服务。
//
// 它支持按分值排序的通用排行榜，适合等级、战力、金币等排行榜场景。
// 默认使用内存实现，也支持接入外部排序存储。
package leaderboard

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"
)

var (
	// ErrBoardIDRequired 表示排行榜 ID 不能为空。
	ErrBoardIDRequired = errors.New("board id is required")
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
)

// Entry 表示排行榜上的一条记录。
type Entry struct {
	PlayerID  string    `json:"playerId"`
	Score     int64     `json:"score"`
	UpdatedAt time.Time `json:"updatedAt"`
	Rank      int       `json:"rank"`
}

// Board 定义排行榜的排序和容量规则。
type Board struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Desc      bool   `json:"desc"`      // true 表示降序（高分在前），false 表示升序（低分在前）
	Capacity  int    `json:"capacity"`  // 排行榜最大容量，0 表示不限制
	AllowDup  bool   `json:"allowDup"`  // 是否允许同一玩家多次上榜
}

// Repository 定义排行榜服务的持久化替换点。
type Repository interface {
	// Snapshot 返回指定排行榜的快照。
	Snapshot(boardID string) ([]Entry, error)
	// SaveSnapshot 保存指定排行榜的快照。
	SaveSnapshot(boardID string, entries []Entry) error
}

// Service 提供排行榜的通用内存实现。
type Service struct {
	mu     sync.RWMutex
	boards map[string]Board
	// rankings[boardID] = sorted entries
	rankings map[string][]Entry
	loaded   map[string]bool
	repo     Repository
}

// New 创建排行榜服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的排行榜服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		boards:   map[string]Board{},
		rankings: map[string][]Entry{},
		loaded:   map[string]bool{},
		repo:     repo,
	}
}

// RegisterBoard 注册一个排行榜定义。
// 排行榜必须先注册才能使用，避免意外创建错误名称的排行榜。
func (s *Service) RegisterBoard(board Board) error {
	if board.ID == "" {
		return ErrBoardIDRequired
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boards[board.ID] = board
	return nil
}

// SetScore 设置或更新玩家在排行榜上的分值。
func (s *Service) SetScore(boardID, playerID string, score int64) (Entry, error) {
	if boardID == "" {
		return Entry{}, ErrBoardIDRequired
	}
	if playerID == "" {
		return Entry{}, ErrPlayerIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	board, ok := s.boards[boardID]
	if !ok {
		return Entry{}, errors.New("leaderboard board not found: " + boardID)
	}
	if err := s.ensureLoadedLocked(boardID); err != nil {
		return Entry{}, err
	}

	entries := s.rankings[boardID]
	now := time.Now()

	if board.AllowDup {
		// 允许重复：直接追加一条新记录
		entry := Entry{PlayerID: playerID, Score: score, UpdatedAt: now}
		entries = append(entries, entry)
	} else {
		// 不允许重复：更新已有记录或追加
		found := false
		for i, e := range entries {
			if e.PlayerID == playerID {
				entries[i].Score = score
				entries[i].UpdatedAt = now
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, Entry{PlayerID: playerID, Score: score, UpdatedAt: now})
		}
	}

	// 排序
	s.sortEntries(entries, board)
	// 截断
	if board.Capacity > 0 && len(entries) > board.Capacity {
		entries = entries[:board.Capacity]
	}
	// 更新排名
	for i := range entries {
		entries[i].Rank = i + 1
	}

	s.rankings[boardID] = entries
	if err := s.saveLocked(boardID); err != nil {
		return Entry{}, err
	}

	// 返回当前玩家的记录
	for _, e := range entries {
		if e.PlayerID == playerID {
			return e, nil
		}
	}
	return Entry{PlayerID: playerID, Score: score, Rank: len(entries) + 1}, nil
}

// GetRank 查询玩家在排行榜上的排名和分值。
func (s *Service) GetRank(boardID, playerID string) (Entry, error) {
	if boardID == "" {
		return Entry{}, ErrBoardIDRequired
	}
	if playerID == "" {
		return Entry{}, ErrPlayerIDRequired
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.ensureLoadedLocked(boardID); err != nil {
		return Entry{}, err
	}

	for _, e := range s.rankings[boardID] {
		if e.PlayerID == playerID {
			return e, nil
		}
	}
	return Entry{}, errors.New("leaderboard player not found")
}

// GetBoard 返回排行榜的快照。
func (s *Service) GetBoard(boardID string, limit int) (Board, []Entry, error) {
	if boardID == "" {
		return Board{}, nil, ErrBoardIDRequired
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	board, ok := s.boards[boardID]
	if !ok {
		return Board{}, nil, errors.New("leaderboard board not found: " + boardID)
	}
	if err := s.ensureLoadedLocked(boardID); err != nil {
		return Board{}, nil, err
	}

	entries := s.rankings[boardID]
	if limit > 0 && limit < len(entries) {
		entries = entries[:limit]
	}
	return board, cloneEntries(entries), nil
}

// RemovePlayer 从排行榜中移除玩家。
func (s *Service) RemovePlayer(boardID, playerID string) error {
	if boardID == "" {
		return ErrBoardIDRequired
	}
	if playerID == "" {
		return ErrPlayerIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(boardID); err != nil {
		return err
	}

	entries := s.rankings[boardID]
	filtered := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.PlayerID != playerID {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == len(entries) {
		return errors.New("leaderboard player not found")
	}

	// 更新排名
	for i := range filtered {
		filtered[i].Rank = i + 1
	}

	s.rankings[boardID] = filtered
	return s.saveLocked(boardID)
}

// ResetBoard 清空排行榜。
func (s *Service) ResetBoard(boardID string) error {
	if boardID == "" {
		return ErrBoardIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.rankings[boardID] = nil
	return s.saveLocked(boardID)
}

func (s *Service) sortEntries(entries []Entry, board Board) {
	if board.Desc {
		slices.SortFunc(entries, func(a, b Entry) int {
			if byScore := cmp.Compare(b.Score, a.Score); byScore != 0 {
				return byScore
			}
			return cmp.Compare(a.PlayerID, b.PlayerID)
		})
	} else {
		slices.SortFunc(entries, func(a, b Entry) int {
			if byScore := cmp.Compare(a.Score, b.Score); byScore != 0 {
				return byScore
			}
			return cmp.Compare(a.PlayerID, b.PlayerID)
		})
	}
}

func (s *Service) ensureLoadedLocked(boardID string) error {
	if s.loaded[boardID] {
		return nil
	}
	if s.repo == nil {
		s.rankings[boardID] = []Entry{}
		s.loaded[boardID] = true
		return nil
	}

	snapshot, err := s.repo.Snapshot(boardID)
	if err != nil {
		return err
	}
	s.rankings[boardID] = snapshot
	s.loaded[boardID] = true
	return nil
}

func (s *Service) saveLocked(boardID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveSnapshot(boardID, cloneEntries(s.rankings[boardID]))
}

func cloneEntries(entries []Entry) []Entry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]Entry, len(entries))
	copy(out, entries)
	return out
}