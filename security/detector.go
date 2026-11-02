// Package security 提供行为分析与反作弊检测能力。
//
// 它使用规则引擎检测异常行为，所有检测在服务端完成，
// 不依赖客户端上报数据的可信度。
//
// 使用方式：
//
//	detector := security.NewDetector()
//	detector.AddRule(security.SpeedLimitRule(10.0))
//	detector.AddRule(security.AttackFrequencyRule(5, time.Second))
//	detector.AddRule(security.GoldRateRule(1000, time.Minute))
//
//	// 在 Tick 中检查
//	for _, report := range detector.Check(playerID, action) {
//	    log.Printf("[ANTI-CHEAT] %s: %s", playerID, report.Reason)
//	}
package security

import (
	"fmt"
	"sync"
	"time"
)

// Rule 定义一条反作弊规则。
type Rule interface {
	// Name 返回规则名称，用于日志和告警。
	Name() string
	// Check 检查此次操作是否合规。返回 nil 表示通过。
	Check(playerID string, action Action) *Report
}

// Action 表示一次玩家操作。
type Action struct {
	Type      string    // 操作类型：move, attack, skill, pickup
	X, Y      float64   // 位置（移动用）
	TargetID  string    // 目标 ID（攻击用）
	Value     int64     // 数值（金币/经验变化用）
	Timestamp time.Time // 操作时间
}

// Report 表示一次检测结果。
type Report struct {
	PlayerID  string    `json:"playerId"`
	RuleName  string    `json:"ruleName"`
	Reason    string    `json:"reason"`
	Severity  Severity  `json:"severity"`
	Timestamp time.Time `json:"timestamp"`
}

// Severity 表示违规严重程度。
type Severity int

const (
	// SeverityLow 低风险，仅记录日志。
	SeverityLow Severity = iota
	// SeverityMedium 中风险，需要进一步观察。
	SeverityMedium
	// SeverityHigh 高风险，建议立即断开连接。
	SeverityHigh
)

// String 返回严重程度的可读名称。
func (s Severity) String() string {
	switch s {
	case SeverityLow:
		return "low"
	case SeverityMedium:
		return "medium"
	case SeverityHigh:
		return "high"
	default:
		return "unknown"
	}
}

// Detector 管理反作弊规则和检测。
type Detector struct {
	mu    sync.RWMutex
	rules []Rule
}

// NewDetector 创建一个反作弊检测器。
func NewDetector() *Detector {
	return &Detector{}
}

// AddRule 添加一条检测规则。
func (d *Detector) AddRule(rule Rule) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.rules = append(d.rules, rule)
}

// Check 对一次操作执行所有规则检测。
// 返回所有未通过的检测报告。
func (d *Detector) Check(playerID string, action Action) []Report {
	d.mu.RLock()
	rules := make([]Rule, len(d.rules))
	copy(rules, d.rules)
	d.mu.RUnlock()

	var reports []Report
	for _, rule := range rules {
		if report := rule.Check(playerID, action); report != nil {
			reports = append(reports, *report)
		}
	}
	return reports
}

// --- 内置规则 ---

// SpeedLimitRule 检测移动速度是否超过限制。
// maxSpeed 单位是 格/秒。
func SpeedLimitRule(maxSpeed float64) Rule {
	return &speedLimitRule{maxSpeed: maxSpeed, positions: map[string]positionRecord{}}
}

type positionRecord struct {
	x, y  float64
	time  time.Time
}

type speedLimitRule struct {
	mu        sync.Mutex
	maxSpeed  float64
	positions map[string]positionRecord
}

// Name 返回规则名称 "speed_limit"。
func (r *speedLimitRule) Name() string { return "speed_limit" }

// Check 检测玩家移动速度是否超过限制。
func (r *speedLimitRule) Check(playerID string, action Action) *Report {
	if action.Type != "move" {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	prev, ok := r.positions[playerID]
	if !ok {
		r.positions[playerID] = positionRecord{x: action.X, y: action.Y, time: action.Timestamp}
		return nil
	}

	dt := action.Timestamp.Sub(prev.time).Seconds()
	if dt <= 0 {
		return nil
	}

	dx := action.X - prev.x
	dy := action.Y - prev.y
	dist := sqrt(dx*dx + dy*dy)
	speed := dist / dt

	r.positions[playerID] = positionRecord{x: action.X, y: action.Y, time: action.Timestamp}

	if speed > r.maxSpeed*1.5 {
		return &Report{
			RuleName: r.Name(),
			Reason:   "移动速度异常: " + formatFloat(speed) + " 格/秒",
			Severity: SeverityMedium,
		}
	}
	if speed > r.maxSpeed*2.5 {
		return &Report{
			RuleName: r.Name(),
			Reason:   "移动速度严重超标: " + formatFloat(speed) + " 格/秒",
			Severity: SeverityHigh,
		}
	}
	return nil
}

// AttackFrequencyRule 检测攻击频率是否超过限制。
// maxAttacks 是 duration 时间内的最大允许攻击次数。
func AttackFrequencyRule(maxAttacks int, duration time.Duration) Rule {
	return &attackFrequencyRule{
		maxAttacks: maxAttacks,
		duration:   duration,
		records:    map[string][]time.Time{},
	}
}

type attackFrequencyRule struct {
	mu         sync.Mutex
	maxAttacks int
	duration   time.Duration
	records    map[string][]time.Time
}

// Name 返回规则名称 "attack_frequency"。
func (r *attackFrequencyRule) Name() string { return "attack_frequency" }

// Check 检测玩家攻击频率是否超过限制。
func (r *attackFrequencyRule) Check(playerID string, action Action) *Report {
	if action.Type != "attack" && action.Type != "skill" {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	records := r.records[playerID]
	now := action.Timestamp

	// 清理过期记录
	cutoff := now.Add(-r.duration)
	var valid []time.Time
	for _, t := range records {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}

	// 检查是否超过限制
	if len(valid) >= r.maxAttacks {
		return &Report{
			RuleName: r.Name(),
			Reason:   "攻击频率异常: " + itoa(len(valid)+1) + " 次/" + r.duration.String(),
			Severity: SeverityMedium,
		}
	}

	valid = append(valid, now)
	r.records[playerID] = valid
	return nil
}

// GoldRateRule 检测金币/经验获取速率是否异常。
// maxGain 是 duration 时间内的最大允许获取量。
// 使用方式：security.GoldRateRule(1000, time.Minute)
func GoldRateRule(maxGain int64, duration time.Duration) Rule {
	return &gainRateRule{
		maxGain:  maxGain,
		duration: duration,
		records:  map[string][]gainRecord{},
	}
}

type gainRecord struct {
	amount int64
	time   time.Time
}

type gainRateRule struct {
	mu       sync.Mutex
	maxGain  int64
	duration time.Duration
	records  map[string][]gainRecord
}

// Name 返回规则名称 "gain_rate"。
func (r *gainRateRule) Name() string { return "gain_rate" }

// Check 检测玩家金币/经验获取速率是否异常。
func (r *gainRateRule) Check(playerID string, action Action) *Report {
	if action.Type != "pickup" && action.Value <= 0 {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	records := r.records[playerID]
	now := action.Timestamp

	// 清理过期记录
	cutoff := now.Add(-r.duration)
	var valid []gainRecord
	total := int64(0)
	for _, rec := range records {
		if rec.time.After(cutoff) {
			valid = append(valid, rec)
			total += rec.amount
		}
	}

	valid = append(valid, gainRecord{amount: action.Value, time: now})
	total += action.Value
	r.records[playerID] = valid

	if total > r.maxGain {
		return &Report{
			RuleName: r.Name(),
			Reason:   "获得速率异常: " + formatInt64(total) + " / " + r.duration.String(),
			Severity: SeverityMedium,
		}
	}
	return nil
}

// 工具函数
func sqrt(x float64) float64 {
	// 简单的牛顿迭代平方根
	if x <= 0 {
		return 0
	}
	z := x / 2
	for i := 0; i < 10; i++ {
		z = z - (z*z-x)/(2*z)
	}
	return z
}

func formatFloat(f float64) string {
	return fmt.Sprintf("%.2f", f)
}

func formatInt64(n int64) string {
	return fmt.Sprintf("%d", n)
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}