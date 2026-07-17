package skills

import (
	"errors"
	"sync"
	"time"
)

var (
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
	// ErrSkillIDRequired 表示技能 ID 不能为空。
	ErrSkillIDRequired = errors.New("skill id is required")
	// ErrSkillNotLearned 表示技能尚未学习，不能装配到快捷栏。
	ErrSkillNotLearned = errors.New("skill not learned")
	// ErrInvalidSlot 表示快捷栏槽位不合法。
	ErrInvalidSlot = errors.New("invalid hotbar slot")
)

// TargetRelation 表示技能默认期望命中的关系类型。
// 这层只描述技能意图，不直接依赖具体世界或社交实现。
type TargetRelation string

const (
	// TargetRelationAny 表示交给运行时按默认战斗规则判断。
	TargetRelationAny TargetRelation = "any"
	// TargetRelationSelf 表示技能只能命中施法者自己。
	TargetRelationSelf TargetRelation = "self"
	// TargetRelationFriendly 表示技能只能命中友方目标。
	TargetRelationFriendly TargetRelation = "friendly"
	// TargetRelationHostile 表示技能只能命中敌对目标。
	TargetRelationHostile TargetRelation = "hostile"
)

// TargetKind 表示技能允许命中的 Actor 类别。
type TargetKind string

const (
	// TargetKindAny 表示不限制目标类别。
	TargetKindAny TargetKind = "any"
	// TargetKindPlayer 表示技能只能命中玩家目标。
	TargetKindPlayer TargetKind = "player"
	// TargetKindMonster 表示技能只能命中怪物目标。
	TargetKindMonster TargetKind = "monster"
)

// Definition 表示一个技能的基础释放定义。
// 这一层只保留通用释放元数据，具体公式和效果仍由运行时与战斗层决定。
type Definition struct {
	SkillID         string         `json:"skillId"`
	ManaCost        int            `json:"manaCost"`
	CastTime        time.Duration  `json:"castTime,omitempty"`
	ChannelTicks    int            `json:"channelTicks,omitempty"`
	ChannelInterval time.Duration  `json:"channelInterval,omitempty"`
	AllowMove       bool           `json:"allowMove,omitempty"`
	Cooldown        time.Duration  `json:"cooldown"`
	SharedCooldown  time.Duration  `json:"sharedCooldown"`
	TargetRelation  TargetRelation `json:"targetRelation,omitempty"`
	TargetKind      TargetKind     `json:"targetKind,omitempty"`
	AreaRadius      int            `json:"areaRadius,omitempty"`
	MaxTargets      int            `json:"maxTargets,omitempty"`
}

// Entry 表示一条技能学习记录。
type Entry struct {
	SkillID string `json:"skillId"`
	Level   int    `json:"level"`
}

// Profile 表示玩家技能面板快照。
type Profile struct {
	Learned map[string]Entry `json:"learned"`
	Hotbar  map[int]string   `json:"hotbar"`
}

// Repository 定义技能服务的仓储替换点。
type Repository interface {
	Profile(playerID string) (Profile, error)
	SaveProfile(playerID string, profile Profile) error
}

// Service 提供技能学习和快捷栏的通用内存实现。
// 它只承载“学会了什么、装在什么槽位”，不直接实现冷却、蓝耗和释放判定。
type Service struct {
	mu          sync.RWMutex
	profiles    map[string]Profile
	loaded      map[string]bool
	definitions map[string]Definition
	cooldowns   map[string]map[string]time.Time
	sharedCDs   map[string]time.Time
	repo        Repository
}

// New 创建技能服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的技能服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		profiles:    map[string]Profile{},
		loaded:      map[string]bool{},
		definitions: map[string]Definition{},
		cooldowns:   map[string]map[string]time.Time{},
		sharedCDs:   map[string]time.Time{},
		repo:        repo,
	}
}

// SetDefinition 设置一个技能的释放定义。
func (s *Service) SetDefinition(skillID string, definition Definition) {
	if skillID == "" {
		return
	}
	definition.SkillID = skillID
	s.mu.Lock()
	defer s.mu.Unlock()
	s.definitions[skillID] = definition
}

// Definition 返回指定技能的释放定义。
func (s *Service) Definition(skillID string) (Definition, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	definition, ok := s.definitions[skillID]
	return definition, ok
}

// Learn 学习一条技能。
func (s *Service) Learn(playerID, skillID string, level int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if skillID == "" {
		return ErrSkillIDRequired
	}
	if level <= 0 {
		level = 1
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	profile := s.ensureProfileLocked(playerID)
	profile.Learned[skillID] = Entry{
		SkillID: skillID,
		Level:   level,
	}
	s.profiles[playerID] = profile
	return s.saveLocked(playerID)
}

// Equip 把已学习技能装入一个快捷栏槽位。
func (s *Service) Equip(playerID string, slot int, skillID string) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if skillID == "" {
		return ErrSkillIDRequired
	}
	if slot <= 0 {
		return ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	profile := s.ensureProfileLocked(playerID)
	if _, ok := profile.Learned[skillID]; !ok {
		return ErrSkillNotLearned
	}
	profile.Hotbar[slot] = skillID
	s.profiles[playerID] = profile
	return s.saveLocked(playerID)
}

// Unequip 清空一个快捷栏槽位。
func (s *Service) Unequip(playerID string, slot int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if slot <= 0 {
		return ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	profile := s.ensureProfileLocked(playerID)
	delete(profile.Hotbar, slot)
	s.profiles[playerID] = profile
	return s.saveLocked(playerID)
}

// Snapshot 返回玩家当前技能面板快照。
func (s *Service) Snapshot(playerID string) Profile {
	if playerID == "" {
		return Profile{
			Learned: map[string]Entry{},
			Hotbar:  map[int]string{},
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneProfile(s.profiles[playerID])
}

// HasLearned 返回玩家是否已学习某个技能。
func (s *Service) HasLearned(playerID, skillID string) bool {
	if playerID == "" || skillID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	_, ok := s.profiles[playerID].Learned[skillID]
	return ok
}

// CooldownRemaining 返回技能剩余冷却时间。
func (s *Service) CooldownRemaining(playerID, skillID string, now time.Time) time.Duration {
	if playerID == "" || skillID == "" {
		return 0
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	readyAt := s.cooldowns[playerID][skillID]
	if readyAt.IsZero() || !readyAt.After(now) {
		return 0
	}
	return readyAt.Sub(now)
}

// StartCooldown 启动一次技能冷却。
func (s *Service) StartCooldown(playerID, skillID string, now time.Time, cooldown time.Duration) {
	if playerID == "" || skillID == "" || cooldown <= 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	playerCooldowns := s.cooldowns[playerID]
	if playerCooldowns == nil {
		playerCooldowns = map[string]time.Time{}
		s.cooldowns[playerID] = playerCooldowns
	}
	playerCooldowns[skillID] = now.Add(cooldown)
}

// SharedCooldownRemaining 返回玩家剩余的公共冷却时间。
// 这里先提供一个全局公共冷却骨架，后续如需分组冷却可以继续扩展键模型。
func (s *Service) SharedCooldownRemaining(playerID string, now time.Time) time.Duration {
	if playerID == "" {
		return 0
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	readyAt := s.sharedCDs[playerID]
	if readyAt.IsZero() || !readyAt.After(now) {
		return 0
	}
	return readyAt.Sub(now)
}

// StartSharedCooldown 启动一次公共冷却。
func (s *Service) StartSharedCooldown(playerID string, now time.Time, cooldown time.Duration) {
	if playerID == "" || cooldown <= 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sharedCDs[playerID] = now.Add(cooldown)
}

// CooldownSnapshot 返回玩家当前仍然有效的技能冷却快照。
// 这个结构可直接用于断线保存和跨进程恢复。
func (s *Service) CooldownSnapshot(playerID string) map[string]time.Time {
	if playerID == "" {
		return map[string]time.Time{}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	playerCooldowns := s.cooldowns[playerID]
	if len(playerCooldowns) == 0 {
		return map[string]time.Time{}
	}
	snapshot := make(map[string]time.Time, len(playerCooldowns))
	for skillID, readyAt := range playerCooldowns {
		if readyAt.After(now) {
			snapshot[skillID] = readyAt
		}
	}
	return snapshot
}

// SharedCooldownReadyAt 返回玩家当前公共冷却的结束时间。
// 如果公共冷却已经结束，则返回零值时间。
func (s *Service) SharedCooldownReadyAt(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	readyAt := s.sharedCDs[playerID]
	if !readyAt.After(time.Now()) {
		return time.Time{}
	}
	return readyAt
}

// RestoreCooldownSnapshot 用一次权威快照覆盖玩家当前冷却状态。
// 这个入口用于断线恢复和真实快照落盘后的重建。
func (s *Service) RestoreCooldownSnapshot(playerID string, skillCooldowns map[string]time.Time, sharedReadyAt time.Time) {
	if playerID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if len(skillCooldowns) == 0 {
		delete(s.cooldowns, playerID)
	} else {
		restored := make(map[string]time.Time, len(skillCooldowns))
		for skillID, readyAt := range skillCooldowns {
			if skillID == "" || !readyAt.After(now) {
				continue
			}
			restored[skillID] = readyAt
		}
		if len(restored) == 0 {
			delete(s.cooldowns, playerID)
		} else {
			s.cooldowns[playerID] = restored
		}
	}

	if sharedReadyAt.After(now) {
		s.sharedCDs[playerID] = sharedReadyAt
		return
	}
	delete(s.sharedCDs, playerID)
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.profiles[playerID] = Profile{
			Learned: map[string]Entry{},
			Hotbar:  map[int]string{},
		}
		s.loaded[playerID] = true
		return nil
	}

	profile, err := s.repo.Profile(playerID)
	if err != nil {
		return err
	}
	s.profiles[playerID] = cloneProfile(profile)
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveProfile(playerID, cloneProfile(s.profiles[playerID]))
}

func (s *Service) ensureProfileLocked(playerID string) Profile {
	profile, ok := s.profiles[playerID]
	if !ok {
		profile = Profile{
			Learned: map[string]Entry{},
			Hotbar:  map[int]string{},
		}
		s.profiles[playerID] = profile
	}
	if profile.Learned == nil {
		profile.Learned = map[string]Entry{}
	}
	if profile.Hotbar == nil {
		profile.Hotbar = map[int]string{}
	}
	return profile
}

func cloneProfile(profile Profile) Profile {
	out := Profile{
		Learned: make(map[string]Entry, len(profile.Learned)),
		Hotbar:  make(map[int]string, len(profile.Hotbar)),
	}
	for key, value := range profile.Learned {
		out.Learned[key] = value
	}
	for key, value := range profile.Hotbar {
		out.Hotbar[key] = value
	}
	return out
}
