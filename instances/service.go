package instances

import (
	"errors"
	"sync"
	"time"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
)

var (
	// ErrInstanceIDRequired 表示实例 ID 不能为空。
	ErrInstanceIDRequired = errors.New("instance id is required")
	// ErrInstanceNotFound 表示实例流程不存在。
	ErrInstanceNotFound = errors.New("instance progress not found")
	// ErrInvalidConfig 表示副本流程配置不合法。
	ErrInvalidConfig = errors.New("invalid instance config")
	// ErrBossNotReady 表示当前还未推进到可结算 Boss 的阶段。
	ErrBossNotReady = errors.New("boss is not ready")
	// ErrBossIDMismatch 表示击杀上报的 Boss 与当前流程不匹配。
	ErrBossIDMismatch = errors.New("boss id mismatch")
	// ErrInstanceNotTerminal 表示流程尚未进入可关闭的终态。
	ErrInstanceNotTerminal = errors.New("instance is not in terminal status")
	// ErrInstanceCloseNotStarted 表示流程还没有进入关闭中的中间态。
	ErrInstanceCloseNotStarted = errors.New("instance close has not started")
	// ErrInstanceResetNotAllowed 表示当前流程状态不允许直接重置。
	ErrInstanceResetNotAllowed = errors.New("instance reset is not allowed")
)

// Status 表示一个副本流程当前所处的阶段。
type Status string

const (
	// StatusActive 表示流程正在进行。
	StatusActive Status = "active"
	// StatusVictory 表示流程已经胜利结束。
	StatusVictory Status = "victory"
	// StatusDefeat 表示流程已经失败结束。
	StatusDefeat Status = "defeat"
	// StatusClosing 表示流程正在执行成员迁回、场景回收等关闭动作。
	StatusClosing Status = "closing"
	// StatusClosed 表示流程已经完成广播和房间关闭。
	StatusClosed Status = "closed"
)

// CloseReason 表示一次房间关闭的通用原因。
// 它不绑定具体玩法脚本，只提供上层可消费的结束语义。
type CloseReason string

const (
	// CloseReasonCompleted 表示房间按正常完成路径结束，例如副本通关。
	CloseReasonCompleted CloseReason = "completed"
	// CloseReasonFailed 表示房间按失败路径结束，例如团灭或防守失败。
	CloseReasonFailed CloseReason = "failed"
	// CloseReasonAborted 表示房间被中止或提前回收。
	CloseReasonAborted CloseReason = "aborted"
)

// Config 描述一次副本流程的最小配置。
type Config struct {
	TotalWaves    int    `json:"totalWaves"`
	BossID        string `json:"bossId,omitempty"`
	CombatContext string `json:"combatContext,omitempty"`
}

// BossResult 表示一次 Boss 结算的结构化结果。
// 它用于把最后一击、技能、结果标签和完成时间这类上层结算语义统一沉淀到实例流程中。
type BossResult struct {
	BossID        string    `json:"bossId,omitempty"`
	FinisherID    string    `json:"finisherId,omitempty"`
	SkillID       string    `json:"skillId,omitempty"`
	CombatContext string    `json:"combatContext,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
	CompletedAt   time.Time `json:"completedAt,omitempty"`
}

// CloseResult 表示一次房间关闭的结构化结果。
// 这一层用于统一描述关闭原因、回退目标以及受影响成员。
type CloseResult struct {
	Reason        CloseReason `json:"reason,omitempty"`
	ReturnZoneID  string      `json:"returnZoneId,omitempty"`
	ReturnSceneID string      `json:"returnSceneId,omitempty"`
	CombatContext string      `json:"combatContext,omitempty"`
	PlayerIDs     []string    `json:"playerIds,omitempty"`
	ClosedAt      time.Time   `json:"closedAt,omitempty"`
}

// Progress 表示一个副本实例当前的推进状态。
// 它只承载通用阶段信息，不承载具体副本脚本、刷怪表或 AI 细节。
type Progress struct {
	InstanceID     string         `json:"instanceId"`
	CurrentWave    int            `json:"currentWave"`
	TotalWaves     int            `json:"totalWaves"`
	BossID         string         `json:"bossId,omitempty"`
	CombatContext  string         `json:"combatContext,omitempty"`
	BossDefeated   bool           `json:"bossDefeated"`
	BossResultTags []string       `json:"bossResultTags,omitempty"`
	BossResult     *BossResult    `json:"bossResult,omitempty"`
	CloseResult    *CloseResult   `json:"closeResult,omitempty"`
	Status         Status         `json:"status"`
	Reward         economy.Reward `json:"reward,omitempty"`
	FailureReason  string         `json:"failureReason,omitempty"`
}

// Service 提供副本流程的内存状态机。
// 这一层只负责通用波次推进和结果状态，不直接耦合运行时迁图与掉落脚本。
type Service struct {
	mu       sync.RWMutex
	progress map[string]Progress
}

// New 创建副本流程服务。
func New() *Service {
	return &Service{
		progress: map[string]Progress{},
	}
}

// Start 为一个实例启动副本流程。
func (s *Service) Start(instanceID string, cfg Config) (Progress, error) {
	if instanceID == "" {
		return Progress{}, ErrInstanceIDRequired
	}
	if cfg.TotalWaves <= 0 {
		return Progress{}, ErrInvalidConfig
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	progress := Progress{
		InstanceID:    instanceID,
		CurrentWave:   1,
		TotalWaves:    cfg.TotalWaves,
		BossID:        cfg.BossID,
		CombatContext: cfg.CombatContext,
		Status:        StatusActive,
	}
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// AdvanceWave 推进到下一波。
func (s *Service) AdvanceWave(instanceID string) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, ErrInstanceNotFound
	}
	if progress.Status != StatusActive {
		return cloneProgress(progress), nil
	}
	if progress.CurrentWave < progress.TotalWaves {
		progress.CurrentWave++
	}
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// CompleteBoss 结束当前实例的 Boss 阶段，并写入结果奖励。
func (s *Service) CompleteBoss(instanceID, bossID string, reward economy.Reward) (Progress, error) {
	return s.CompleteBossWithResult(instanceID, BossResult{
		BossID: bossID,
	}, reward)
}

// CompleteBossWithTags 结束当前实例的 Boss 阶段，并记录本次结算的战斗结果标签。
// 这些标签供副本结果广播、Boss 统计或后续扩展逻辑消费。
func (s *Service) CompleteBossWithTags(instanceID, bossID string, reward economy.Reward, tags []string) (Progress, error) {
	return s.CompleteBossWithResult(instanceID, BossResult{
		BossID: bossID,
		Tags:   append([]string(nil), tags...),
	}, reward)
}

// CompleteBossWithResult 结束当前实例的 Boss 阶段，并记录结构化结算结果。
func (s *Service) CompleteBossWithResult(instanceID string, result BossResult, reward economy.Reward) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, ErrInstanceNotFound
	}
	if progress.Status != StatusActive {
		return cloneProgress(progress), nil
	}
	if progress.CurrentWave < progress.TotalWaves {
		return Progress{}, ErrBossNotReady
	}
	bossID := result.BossID
	if progress.BossID != "" && bossID != progress.BossID {
		return Progress{}, ErrBossIDMismatch
	}

	progress.BossDefeated = true
	progress.Status = StatusVictory
	progress.Reward = cloneReward(reward)
	if result.CompletedAt.IsZero() {
		result.CompletedAt = time.Now()
	}
	if result.CombatContext == "" {
		result.CombatContext = progress.CombatContext
	}
	progress.BossResultTags = append([]string(nil), result.Tags...)
	progress.BossResult = cloneBossResult(result)
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// Fail 把一个实例流程标记为失败。
func (s *Service) Fail(instanceID, reason string) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, ErrInstanceNotFound
	}
	if progress.Status != StatusActive {
		return cloneProgress(progress), nil
	}
	progress.Status = StatusDefeat
	progress.FailureReason = reason
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// Close 把一个已经结束的实例流程切换到关闭态。
// 这个阶段通常表示奖励已发放、结果已广播且房间准备回收。
func (s *Service) Close(instanceID string) (Progress, error) {
	if _, err := s.BeginClose(instanceID, CloseResult{}); err != nil {
		return Progress{}, err
	}
	return s.FinishClose(instanceID)
}

// BeginClose 把一个已经结束的实例流程切换到关闭中状态。
// 这个中间态用于承载“成员迁回、场景回收、关闭广播”这类需要分步完成的运行时动作。
func (s *Service) BeginClose(instanceID string, result CloseResult) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, ErrInstanceNotFound
	}
	switch progress.Status {
	case StatusVictory, StatusDefeat:
	case StatusClosing, StatusClosed:
		return cloneProgress(progress), nil
	default:
		return Progress{}, ErrInstanceNotTerminal
	}

	if result.ClosedAt.IsZero() {
		result.ClosedAt = time.Now()
	}
	// 关闭结果默认继承实例当前的战斗上下文，方便结算广播、战报和复盘系统直接消费。
	if result.CombatContext == "" {
		result.CombatContext = progress.CombatContext
	}
	progress.CloseResult = cloneCloseResult(result)
	progress.Status = StatusClosing
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// FinishClose 把一个关闭中的实例流程标记为最终关闭完成。
func (s *Service) FinishClose(instanceID string) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, ErrInstanceNotFound
	}
	switch progress.Status {
	case StatusClosed:
		return cloneProgress(progress), nil
	case StatusClosing:
	default:
		return Progress{}, ErrInstanceCloseNotStarted
	}

	progress.Status = StatusClosed
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// Reset 把一个实例流程重置回首波进行中状态。
// 它适合副本脱战恢复、波次重开和房间不销毁的原地重置场景。
func (s *Service) Reset(instanceID string) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, ErrInstanceNotFound
	}
	switch progress.Status {
	case StatusActive, StatusVictory, StatusDefeat:
	default:
		return Progress{}, ErrInstanceResetNotAllowed
	}

	progress.CurrentWave = 1
	progress.BossDefeated = false
	progress.BossResultTags = nil
	progress.BossResult = nil
	progress.CloseResult = nil
	progress.Status = StatusActive
	progress.Reward = economy.Reward{}
	progress.FailureReason = ""
	s.progress[instanceID] = progress
	return cloneProgress(progress), nil
}

// Snapshot 返回指定实例当前的流程快照。
func (s *Service) Snapshot(instanceID string) (Progress, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	progress, ok := s.progress[instanceID]
	if !ok {
		return Progress{}, false
	}
	return cloneProgress(progress), true
}

func cloneProgress(progress Progress) Progress {
	progress.Reward = cloneReward(progress.Reward)
	progress.BossResultTags = append([]string(nil), progress.BossResultTags...)
	progress.BossResult = cloneBossResult(progress.BossResult)
	progress.CloseResult = cloneCloseResult(progress.CloseResult)
	return progress
}

func cloneReward(reward economy.Reward) economy.Reward {
	reward.Currencies = append([]economy.Currency(nil), reward.Currencies...)
	reward.Items = append([]inventory.ItemStack(nil), reward.Items...)
	return reward
}

func cloneBossResult(result interface{}) *BossResult {
	switch v := result.(type) {
	case BossResult:
		copy := v
		copy.Tags = append([]string(nil), copy.Tags...)
		return &copy
	case *BossResult:
		if v == nil {
			return nil
		}
		copy := *v
		copy.Tags = append([]string(nil), copy.Tags...)
		return &copy
	default:
		return nil
	}
}

func cloneCloseResult(result interface{}) *CloseResult {
	switch v := result.(type) {
	case CloseResult:
		copy := v
		copy.PlayerIDs = append([]string(nil), copy.PlayerIDs...)
		return &copy
	case *CloseResult:
		if v == nil {
			return nil
		}
		copy := *v
		copy.PlayerIDs = append([]string(nil), copy.PlayerIDs...)
		return &copy
	default:
		return nil
	}
}
