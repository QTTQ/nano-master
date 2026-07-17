package buffs

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
	// ErrBuffIDRequired 表示 Buff ID 不能为空。
	ErrBuffIDRequired = errors.New("buff id is required")
)

// Category 表示一条效果的逻辑类别。
type Category string

const (
	// CategoryBuff 表示增益效果。
	CategoryBuff Category = "buff"
	// CategoryDebuff 表示减益效果。
	CategoryDebuff Category = "debuff"
	// CategoryControl 表示控制效果。
	CategoryControl Category = "control"
)

// ControlKind 表示控制效果的细分类型。
type ControlKind string

const (
	// ControlStun 表示眩晕，会阻断普攻与技能。
	ControlStun ControlKind = "stun"
	// ControlSilence 表示沉默，会阻断技能释放。
	ControlSilence ControlKind = "silence"
	// ControlRoot 表示定身，后续可用于移动阻断。
	ControlRoot ControlKind = "root"
)

// Entry 表示一条 Buff / 状态效果记录。
type Entry struct {
	BuffID         string         `json:"buffId"`
	SourceID       string         `json:"sourceId,omitempty"`
	Category       Category       `json:"category,omitempty"`
	Control        ControlKind    `json:"control,omitempty"`
	Stacks         int            `json:"stacks"`
	Priority       int            `json:"priority,omitempty"`
	Dispellable    bool           `json:"dispellable,omitempty"`
	Exclusive      string         `json:"exclusive,omitempty"`
	Shield         int            `json:"shield,omitempty"`
	Modifiers      map[string]int `json:"modifiers,omitempty"`
	PeriodicDamage int            `json:"periodicDamage,omitempty"`
	PeriodicHeal   int            `json:"periodicHeal,omitempty"`
	TickInterval   time.Duration  `json:"tickInterval,omitempty"`
	ExpiresAt      time.Time      `json:"expiresAt,omitempty"`
}

// DispelFilter 描述一次驱散操作要移除什么效果。
// 它保持为通用过滤器，避免把净化、驱魔、解控等具体技能名写到底层。
type DispelFilter struct {
	Category        Category    `json:"category,omitempty"`
	Control         ControlKind `json:"control,omitempty"`
	OnlyDispellable bool        `json:"onlyDispellable,omitempty"`
	MaxCount        int         `json:"maxCount,omitempty"`
}

// Repository 定义 Buff 服务的仓储替换点。
type Repository interface {
	Snapshot(playerID string) (map[string]Entry, error)
	SaveSnapshot(playerID string, snapshot map[string]Entry) error
}

// Observer 用于在 Buff 变化后通知外部运行时。
type Observer interface {
	OnBuffAdded(playerID string, entry Entry)
	OnBuffRemoved(playerID string, entry Entry)
}

// Service 提供 Buff / 状态效果的通用内存实现。
// 它负责记录“身上有什么效果”，不直接实现伤害跳字、眩晕或属性联动逻辑。
type Service struct {
	mu       sync.RWMutex
	buffs    map[string]map[string]Entry
	loaded   map[string]bool
	repo     Repository
	observer Observer
}

// New 创建 Buff 服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的 Buff 服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		buffs:  map[string]map[string]Entry{},
		loaded: map[string]bool{},
		repo:   repo,
	}
}

// SetObserver 设置 Buff 状态观察器。
func (s *Service) SetObserver(observer Observer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observer = observer
}

// Add 添加或覆盖一条 Buff。
func (s *Service) Add(playerID string, entry Entry) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if entry.BuffID == "" {
		return ErrBuffIDRequired
	}
	if entry.Stacks <= 0 {
		entry.Stacks = 1
	}
	entry.Modifiers = cloneModifiers(entry.Modifiers)

	s.mu.Lock()
	if err := s.ensureLoadedLocked(playerID); err != nil {
		s.mu.Unlock()
		return err
	}
	playerBuffs := s.ensurePlayerBuffsLocked(playerID)
	if !shouldApplyEntry(playerBuffs, entry) {
		s.mu.Unlock()
		return nil
	}
	clearExclusiveEntries(playerBuffs, entry)
	playerBuffs[entry.BuffID] = entry
	if err := s.saveLocked(playerID); err != nil {
		s.mu.Unlock()
		return err
	}
	observer := s.observer
	s.mu.Unlock()
	if observer != nil {
		observer.OnBuffAdded(playerID, entry)
	}
	return nil
}

// Remove 移除一条 Buff。
func (s *Service) Remove(playerID, buffID string) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if buffID == "" {
		return ErrBuffIDRequired
	}

	s.mu.Lock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		s.mu.Unlock()
		return err
	}
	playerBuffs := s.ensurePlayerBuffsLocked(playerID)
	entry, exists := playerBuffs[buffID]
	delete(playerBuffs, buffID)
	if err := s.saveLocked(playerID); err != nil {
		s.mu.Unlock()
		return err
	}
	observer := s.observer
	s.mu.Unlock()
	if observer != nil && exists {
		observer.OnBuffRemoved(playerID, entry)
	}
	return nil
}

// Dispel 按过滤条件移除一批效果，并返回被移除的条目。
func (s *Service) Dispel(playerID string, filter DispelFilter) ([]Entry, error) {
	if playerID == "" {
		return nil, ErrPlayerIDRequired
	}

	s.mu.Lock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	playerBuffs := s.ensurePlayerBuffsLocked(playerID)
	keys := make([]string, 0, len(playerBuffs))
	for key := range playerBuffs {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	removed := make([]Entry, 0)
	for _, key := range keys {
		entry := playerBuffs[key]
		if !matchesDispelFilter(entry, filter) {
			continue
		}
		removed = append(removed, entry)
		delete(playerBuffs, key)
		if filter.MaxCount > 0 && len(removed) >= filter.MaxCount {
			break
		}
	}
	if len(removed) == 0 {
		s.mu.Unlock()
		return []Entry{}, nil
	}
	if err := s.saveLocked(playerID); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	observer := s.observer
	s.mu.Unlock()
	if observer != nil {
		for _, entry := range removed {
			observer.OnBuffRemoved(playerID, entry)
		}
	}
	return removed, nil
}

// Snapshot 返回当前 Buff 快照。
func (s *Service) Snapshot(playerID string) map[string]Entry {
	if playerID == "" {
		return map[string]Entry{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneSnapshot(s.buffs[playerID])
}

// ModifierTotal 返回玩家当前 Buff 对指定属性提供的总修正值。
func (s *Service) ModifierTotal(playerID, statID string) int {
	if playerID == "" || statID == "" {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	total := 0
	for _, entry := range s.buffs[playerID] {
		total += entry.Modifiers[statID] * max(entry.Stacks, 1)
	}
	return total
}

// HasControl 返回玩家当前是否处于指定控制效果下。
// 过期效果会在查询时被忽略，避免逻辑阻断晚于效果本身失效。
func (s *Service) HasControl(playerID string, controls ...ControlKind) bool {
	if playerID == "" || len(controls) == 0 {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	now := time.Now()
	controlSet := make(map[ControlKind]struct{}, len(controls))
	for _, control := range controls {
		controlSet[control] = struct{}{}
	}
	for _, entry := range s.buffs[playerID] {
		if entry.Control == "" || isExpired(entry, now) {
			continue
		}
		if _, ok := controlSet[entry.Control]; ok {
			return true
		}
	}
	return false
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.buffs[playerID] = map[string]Entry{}
		s.loaded[playerID] = true
		return nil
	}

	snapshot, err := s.repo.Snapshot(playerID)
	if err != nil {
		return err
	}
	s.buffs[playerID] = cloneSnapshot(snapshot)
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveSnapshot(playerID, cloneSnapshot(s.buffs[playerID]))
}

func (s *Service) ensurePlayerBuffsLocked(playerID string) map[string]Entry {
	playerBuffs := s.buffs[playerID]
	if playerBuffs == nil {
		playerBuffs = map[string]Entry{}
		s.buffs[playerID] = playerBuffs
	}
	return playerBuffs
}

func cloneSnapshot(snapshot map[string]Entry) map[string]Entry {
	if len(snapshot) == 0 {
		return map[string]Entry{}
	}
	out := make(map[string]Entry, len(snapshot))
	for key, value := range snapshot {
		value.Modifiers = cloneModifiers(value.Modifiers)
		out[key] = value
	}
	return out
}

func cloneModifiers(modifiers map[string]int) map[string]int {
	if len(modifiers) == 0 {
		return map[string]int{}
	}
	out := make(map[string]int, len(modifiers))
	for key, value := range modifiers {
		out[key] = value
	}
	return out
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func shouldApplyEntry(playerBuffs map[string]Entry, entry Entry) bool {
	group := exclusiveGroup(entry)
	if group == "" {
		return true
	}
	for _, existing := range playerBuffs {
		if exclusiveGroup(existing) != group {
			continue
		}
		if existing.Priority > entry.Priority {
			return false
		}
	}
	return true
}

func clearExclusiveEntries(playerBuffs map[string]Entry, entry Entry) {
	group := exclusiveGroup(entry)
	if group == "" {
		return
	}
	for buffID, existing := range playerBuffs {
		if buffID == entry.BuffID {
			continue
		}
		if exclusiveGroup(existing) == group {
			delete(playerBuffs, buffID)
		}
	}
}

func exclusiveGroup(entry Entry) string {
	if entry.Exclusive != "" {
		return entry.Exclusive
	}
	if entry.Control != "" {
		return "control:" + string(entry.Control)
	}
	return ""
}

func matchesDispelFilter(entry Entry, filter DispelFilter) bool {
	if filter.OnlyDispellable && !entry.Dispellable {
		return false
	}
	if filter.Category != "" && entry.Category != filter.Category {
		return false
	}
	if filter.Control != "" && entry.Control != filter.Control {
		return false
	}
	return true
}

func isExpired(entry Entry, now time.Time) bool {
	return !entry.ExpiresAt.IsZero() && now.After(entry.ExpiresAt)
}
