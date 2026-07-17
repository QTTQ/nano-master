package loot

import (
	"errors"

	"github.com/QTTQ/nano-master/economy"
	"github.com/QTTQ/nano-master/inventory"
)

var (
	// ErrTableIDRequired 表示掉落表 ID 不能为空。
	ErrTableIDRequired = errors.New("loot table id is required")
	// ErrTableNotFound 表示掉落表不存在。
	ErrTableNotFound = errors.New("loot table not found")
	// ErrInvalidTable 表示掉落表配置不合法。
	ErrInvalidTable = errors.New("invalid loot table")
	// ErrRewardTargetRequired 表示发放掉落时玩家 ID 不能为空。
	ErrRewardTargetRequired = errors.New("reward target player id is required")
	// ErrNoEligibleEntries 表示给定上下文下没有任何可用掉落条目。
	ErrNoEligibleEntries = errors.New("no eligible loot entries")
)

// Context 表示一次掉落结算时的来源上下文。
// 它用于承载击杀来源、难度标签、玩法房间等通用信息，避免业务把条件判断散落在外面。
type Context struct {
	SourceType        string            `json:"sourceType,omitempty"`
	SourceID          string            `json:"sourceId,omitempty"`
	CombatContext     string            `json:"combatContext,omitempty"`
	CombatTags        []string          `json:"combatTags,omitempty"`
	Tags              map[string]string `json:"tags,omitempty"`
	OwnerPlayerID     string            `json:"ownerPlayerId,omitempty"`
	EligiblePlayerIDs []string          `json:"eligiblePlayerIds,omitempty"`
	// PriorityPlayerIDs 表示本次结算希望优先分配的玩家顺序。
	// 它适合承载队长优先、伤害排名或脚本计算出来的候选优先级，而不把规则写死到底层。
	PriorityPlayerIDs []string       `json:"priorityPlayerIds,omitempty"`
	AllocationMode    AllocationMode `json:"allocationMode,omitempty"`
	PickupRule        PickupRule     `json:"pickupRule,omitempty"`
	FirstClear        bool           `json:"firstClear,omitempty"`
	Stage             int            `json:"stage,omitempty"`
	// ExtraRolls 表示本次掉落在表基础抽取次数之外追加的抽取次数。
	// 它用于支持 Boss 阶段奖励、活动倍率或临时玩法加成，而不必复制整张掉落表。
	ExtraRolls int `json:"extraRolls,omitempty"`
}

// Conditions 表示一条掉落候选的触发条件。
// 当前先支持来源类型和标签匹配，后续可以继续扩展等级、首通、队伍规模等通用条件。
type Conditions struct {
	SourceTypes        []string          `json:"sourceTypes,omitempty"`
	SourceIDs          []string          `json:"sourceIds,omitempty"`
	CombatContexts     []string          `json:"combatContexts,omitempty"`
	RequiredCombatTags []string          `json:"requiredCombatTags,omitempty"`
	Tags               map[string]string `json:"tags,omitempty"`
	// MinStage 表示仅当上下文阶段不低于该值时条目才可参与抽取。
	MinStage int `json:"minStage,omitempty"`
	// MaxStage 表示仅当上下文阶段不高于该值时条目才可参与抽取。
	MaxStage int `json:"maxStage,omitempty"`
	// FirstClearOnly 表示条目只会在首通上下文中生效。
	FirstClearOnly bool `json:"firstClearOnly,omitempty"`
}

// AllocationMode 表示奖励分配方式。
type AllocationMode string

const (
	// AllocationModeOwnerOnly 表示全部奖励都归属给单个拥有者。
	AllocationModeOwnerOnly AllocationMode = "owner_only"
	// AllocationModeRoundRobinParty 表示奖励在候选玩家列表中按顺序轮转分配。
	AllocationModeRoundRobinParty AllocationMode = "round_robin_party"
	// AllocationModePriorityList 表示奖励按显式优先级列表依次分配，未列出的候选人顺延到后面。
	AllocationModePriorityList AllocationMode = "priority_list"
	// AllocationModeFree 表示奖励只生成归属结果，不立即发到任何玩家背包。
	AllocationModeFree AllocationMode = "free"
)

// PickupRule 表示奖励拾取规则。
type PickupRule string

const (
	// PickupRuleOwnerOnly 表示只有归属者本人可拾取。
	PickupRuleOwnerOnly PickupRule = "owner_only"
	// PickupRuleEligibleOnly 表示只有候选拾取池中的玩家可拾取。
	PickupRuleEligibleOnly PickupRule = "eligible_only"
	// PickupRuleBound 表示奖励一旦分配就直接绑定到对应玩家。
	PickupRuleBound PickupRule = "bound"
	// PickupRuleFree 表示场景内自由拾取。
	PickupRuleFree PickupRule = "free"
)

// Allocation 表示一次掉落结算后得到的一条分配结果。
// 它把“掉了什么”和“归谁/怎么拾取”合在一起，方便后续副本、场景和邮件系统复用。
type Allocation struct {
	PlayerID          string         `json:"playerId,omitempty"`
	EligiblePlayerIDs []string       `json:"eligiblePlayerIds,omitempty"`
	Reward            economy.Reward `json:"reward"`
	Mode              AllocationMode `json:"mode"`
	PickupRule        PickupRule     `json:"pickupRule"`
}

// RuleType 表示一条额外奖励规则的类别。
type RuleType string

const (
	// RuleTypeFirstClearBonus 表示首通时追加一次奖励。
	RuleTypeFirstClearBonus RuleType = "first_clear_bonus"
	// RuleTypeStageThresholdBonus 表示达到指定阶段阈值时追加奖励。
	RuleTypeStageThresholdBonus RuleType = "stage_threshold_bonus"
)

// Rule 表示一条附加奖励规则。
// 它用于承载掉落表之外的额外加发逻辑，避免首通和阶段奖励散落在业务层重复拼装。
type Rule struct {
	Type         RuleType       `json:"type"`
	StageAtLeast int            `json:"stageAtLeast,omitempty"`
	Reward       economy.Reward `json:"reward"`
}

// Entry 表示掉落表中的一条候选奖励。
type Entry struct {
	Weight     int            `json:"weight"`
	Reward     economy.Reward `json:"reward"`
	Conditions Conditions     `json:"conditions,omitempty"`
}

// Table 表示一张基础掉落表。
// 当前版本支持多次抽取和上下文过滤，后续可以继续扩展保底和更复杂的分配策略。
type Table struct {
	ID      string  `json:"id"`
	Rolls   int     `json:"rolls,omitempty"`
	Entries []Entry `json:"entries"`
	Rules   []Rule  `json:"rules,omitempty"`
}

// Picker 定义一次权重抽取器。
type Picker interface {
	Pick(totalWeight int) int
}

// FixedPicker 返回一个固定偏移的抽取器。
// 它主要用于测试和脚本化验证。
func FixedPicker(offset int) Picker {
	return fixedPicker(offset)
}

type fixedPicker int

// Pick 返回限制在有效权重范围内的固定抽取位置。
func (p fixedPicker) Pick(totalWeight int) int {
	if totalWeight <= 0 {
		return 0
	}
	offset := int(p)
	if offset < 0 {
		return 0
	}
	if offset >= totalWeight {
		return totalWeight - 1
	}
	return offset
}

// Service 提供掉落表注册、抽取和发放的通用实现。
// 它直接复用 economy.Reward，避免物品和货币结算路径重复分叉。
type Service struct {
	tables  map[string]Table
	picker  Picker
	economy *economy.Service
}

// New 创建掉落服务。
func New(economyService *economy.Service, picker Picker) *Service {
	if picker == nil {
		picker = FixedPicker(0)
	}
	return &Service{
		tables:  map[string]Table{},
		picker:  picker,
		economy: economyService,
	}
}

// Register 注册一张掉落表。
func (s *Service) Register(table Table) error {
	if table.ID == "" {
		return ErrTableIDRequired
	}
	if len(table.Entries) == 0 {
		return ErrInvalidTable
	}
	if table.Rolls <= 0 {
		table.Rolls = 1
	}
	totalWeight := 0
	for _, entry := range table.Entries {
		if entry.Weight <= 0 {
			return ErrInvalidTable
		}
		totalWeight += entry.Weight
	}
	if totalWeight <= 0 {
		return ErrInvalidTable
	}
	s.tables[table.ID] = cloneTable(table)
	return nil
}

// Roll 从指定掉落表中抽取一次奖励。
func (s *Service) Roll(tableID string) (economy.Reward, error) {
	rewards, err := s.RollWithContext(tableID, Context{})
	if err != nil {
		return economy.Reward{}, err
	}
	return rewards[0], nil
}

// RollWithContext 从指定掉落表中按上下文抽取一组奖励。
func (s *Service) RollWithContext(tableID string, ctx Context) ([]economy.Reward, error) {
	if tableID == "" {
		return nil, ErrTableIDRequired
	}
	table, ok := s.tables[tableID]
	if !ok {
		return nil, ErrTableNotFound
	}

	eligible := make([]Entry, 0, len(table.Entries))
	for _, entry := range table.Entries {
		if entry.Conditions.matches(ctx) {
			eligible = append(eligible, entry)
		}
	}
	if len(eligible) == 0 {
		return nil, ErrNoEligibleEntries
	}

	rolls := table.Rolls
	if rolls <= 0 {
		rolls = 1
	}
	if ctx.ExtraRolls > 0 {
		rolls += ctx.ExtraRolls
	}
	rewards := make([]economy.Reward, 0, rolls)
	for i := 0; i < rolls; i++ {
		totalWeight := 0
		for _, entry := range eligible {
			totalWeight += entry.Weight
		}
		if totalWeight <= 0 {
			return nil, ErrInvalidTable
		}

		offset := s.picker.Pick(totalWeight)
		cursor := 0
		for _, entry := range eligible {
			cursor += entry.Weight
			if offset < cursor {
				rewards = append(rewards, cloneReward(entry.Reward))
				break
			}
		}
	}
	rewards = append(rewards, resolveRuleRewards(table.Rules, ctx)...)
	return rewards, nil
}

// Grant 从指定掉落表抽取一次奖励并直接发给玩家。
func (s *Service) Grant(playerID, tableID string) (economy.Reward, error) {
	rewards, err := s.GrantWithContext(playerID, tableID, Context{})
	if err != nil {
		return economy.Reward{}, err
	}
	return rewards[0], nil
}

// GrantWithContext 从指定掉落表按上下文抽取奖励并直接发给玩家。
func (s *Service) GrantWithContext(playerID, tableID string, ctx Context) ([]economy.Reward, error) {
	if playerID == "" {
		return nil, ErrRewardTargetRequired
	}
	rewards, err := s.RollWithContext(tableID, ctx)
	if err != nil {
		return nil, err
	}
	if s.economy != nil {
		for _, reward := range rewards {
			if err := s.economy.ApplyReward(playerID, reward); err != nil {
				return nil, err
			}
		}
	}
	return rewards, nil
}

// ResolveAllocations 从指定掉落表按上下文抽取奖励并生成分配结果。
func (s *Service) ResolveAllocations(tableID string, ctx Context) ([]Allocation, error) {
	rewards, err := s.RollWithContext(tableID, ctx)
	if err != nil {
		return nil, err
	}

	mode := ctx.AllocationMode
	if mode == "" {
		mode = AllocationModeOwnerOnly
	}
	pickupRule := ctx.PickupRule
	if pickupRule == "" {
		pickupRule = PickupRuleBound
	}

	allocations := make([]Allocation, 0, len(rewards))
	eligiblePlayers := uniqueStrings(ctx.EligiblePlayerIDs)
	for index, reward := range rewards {
		playerID := resolveAllocationPlayer(index, ctx, mode)
		allocations = append(allocations, Allocation{
			PlayerID:          playerID,
			EligiblePlayerIDs: resolvePickupEligiblePlayers(playerID, eligiblePlayers, pickupRule),
			Reward:            cloneReward(reward),
			Mode:              mode,
			PickupRule:        pickupRule,
		})
	}
	return allocations, nil
}

// GrantResolvedAllocations 先生成分配结果，再把可以直接发放的奖励落到对应玩家。
func (s *Service) GrantResolvedAllocations(tableID string, ctx Context) ([]Allocation, error) {
	allocations, err := s.ResolveAllocations(tableID, ctx)
	if err != nil {
		return nil, err
	}
	if s.economy == nil {
		return allocations, nil
	}

	for _, allocation := range allocations {
		if allocation.PlayerID == "" {
			continue
		}
		if allocation.PickupRule != PickupRuleBound {
			continue
		}
		if err := s.economy.ApplyReward(allocation.PlayerID, allocation.Reward); err != nil {
			return nil, err
		}
	}
	return allocations, nil
}

func cloneTable(table Table) Table {
	out := Table{
		ID:      table.ID,
		Rolls:   table.Rolls,
		Entries: make([]Entry, 0, len(table.Entries)),
		Rules:   make([]Rule, 0, len(table.Rules)),
	}
	for _, entry := range table.Entries {
		out.Entries = append(out.Entries, Entry{
			Weight:     entry.Weight,
			Reward:     cloneReward(entry.Reward),
			Conditions: cloneConditions(entry.Conditions),
		})
	}
	for _, rule := range table.Rules {
		out.Rules = append(out.Rules, Rule{
			Type:         rule.Type,
			StageAtLeast: rule.StageAtLeast,
			Reward:       cloneReward(rule.Reward),
		})
	}
	return out
}

func (c Conditions) matches(ctx Context) bool {
	if len(c.SourceTypes) > 0 {
		matched := false
		for _, sourceType := range c.SourceTypes {
			if sourceType == ctx.SourceType {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(c.SourceIDs) > 0 {
		matched := false
		for _, sourceID := range c.SourceIDs {
			if sourceID == ctx.SourceID {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(c.CombatContexts) > 0 {
		matched := false
		for _, combatContext := range c.CombatContexts {
			if combatContext == ctx.CombatContext {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if !containsAllCombatTags(ctx.CombatTags, c.RequiredCombatTags) {
		return false
	}
	for key, expected := range c.Tags {
		if ctx.Tags[key] != expected {
			return false
		}
	}
	if c.MinStage > 0 && ctx.Stage < c.MinStage {
		return false
	}
	if c.MaxStage > 0 && ctx.Stage > c.MaxStage {
		return false
	}
	if c.FirstClearOnly && !ctx.FirstClear {
		return false
	}
	return true
}

func cloneConditions(conditions Conditions) Conditions {
	out := Conditions{
		SourceTypes:        make([]string, 0, len(conditions.SourceTypes)),
		SourceIDs:          make([]string, 0, len(conditions.SourceIDs)),
		CombatContexts:     make([]string, 0, len(conditions.CombatContexts)),
		RequiredCombatTags: make([]string, 0, len(conditions.RequiredCombatTags)),
		Tags:               map[string]string{},
		MinStage:           conditions.MinStage,
		MaxStage:           conditions.MaxStage,
		FirstClearOnly:     conditions.FirstClearOnly,
	}
	for _, sourceType := range conditions.SourceTypes {
		out.SourceTypes = append(out.SourceTypes, sourceType)
	}
	for _, sourceID := range conditions.SourceIDs {
		out.SourceIDs = append(out.SourceIDs, sourceID)
	}
	for _, combatContext := range conditions.CombatContexts {
		out.CombatContexts = append(out.CombatContexts, combatContext)
	}
	for _, combatTag := range conditions.RequiredCombatTags {
		out.RequiredCombatTags = append(out.RequiredCombatTags, combatTag)
	}
	for key, value := range conditions.Tags {
		out.Tags[key] = value
	}
	return out
}

func containsAllCombatTags(actual, required []string) bool {
	if len(required) == 0 {
		return true
	}
	if len(actual) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(actual))
	for _, tag := range actual {
		if tag == "" {
			continue
		}
		set[tag] = struct{}{}
	}
	for _, tag := range required {
		if tag == "" {
			continue
		}
		if _, ok := set[tag]; !ok {
			return false
		}
	}
	return true
}

func cloneReward(reward economy.Reward) economy.Reward {
	out := economy.Reward{
		Currencies: make([]economy.Currency, 0, len(reward.Currencies)),
		Items:      make([]inventory.ItemStack, 0, len(reward.Items)),
	}
	for _, currency := range reward.Currencies {
		out.Currencies = append(out.Currencies, currency)
	}
	for _, item := range reward.Items {
		out.Items = append(out.Items, item)
	}
	return out
}

func resolveRuleRewards(rules []Rule, ctx Context) []economy.Reward {
	if len(rules) == 0 {
		return nil
	}

	rewards := make([]economy.Reward, 0, len(rules))
	for _, rule := range rules {
		switch rule.Type {
		case RuleTypeFirstClearBonus:
			if ctx.FirstClear {
				rewards = append(rewards, cloneReward(rule.Reward))
			}
		case RuleTypeStageThresholdBonus:
			if ctx.Stage >= rule.StageAtLeast && rule.StageAtLeast > 0 {
				rewards = append(rewards, cloneReward(rule.Reward))
			}
		}
	}
	return rewards
}

func resolveAllocationPlayer(index int, ctx Context, mode AllocationMode) string {
	switch mode {
	case AllocationModeFree:
		return ""
	case AllocationModeRoundRobinParty:
		eligiblePlayers := uniqueStrings(ctx.EligiblePlayerIDs)
		if len(eligiblePlayers) == 0 {
			return resolveDefaultAllocationPlayer(ctx)
		}
		return eligiblePlayers[index%len(eligiblePlayers)]
	case AllocationModePriorityList:
		orderedPlayers := buildPriorityAllocationOrder(ctx)
		if len(orderedPlayers) == 0 {
			return resolveDefaultAllocationPlayer(ctx)
		}
		return orderedPlayers[index%len(orderedPlayers)]
	case AllocationModeOwnerOnly:
		fallthrough
	default:
		return resolveDefaultAllocationPlayer(ctx)
	}
}

func resolveDefaultAllocationPlayer(ctx Context) string {
	if ctx.OwnerPlayerID != "" {
		return ctx.OwnerPlayerID
	}
	eligiblePlayers := uniqueStrings(ctx.EligiblePlayerIDs)
	if len(eligiblePlayers) > 0 {
		return eligiblePlayers[0]
	}
	return ""
}

func buildPriorityAllocationOrder(ctx Context) []string {
	orderedPlayers := make([]string, 0, len(ctx.PriorityPlayerIDs)+len(ctx.EligiblePlayerIDs)+1)
	orderedPlayers = append(orderedPlayers, ctx.PriorityPlayerIDs...)
	orderedPlayers = append(orderedPlayers, ctx.EligiblePlayerIDs...)
	if ctx.OwnerPlayerID != "" {
		orderedPlayers = append(orderedPlayers, ctx.OwnerPlayerID)
	}
	return uniqueStrings(orderedPlayers)
}

func resolvePickupEligiblePlayers(playerID string, eligiblePlayerIDs []string, pickupRule PickupRule) []string {
	switch pickupRule {
	case PickupRuleEligibleOnly:
		if len(eligiblePlayerIDs) > 0 {
			return append([]string(nil), eligiblePlayerIDs...)
		}
		if playerID == "" {
			return nil
		}
		return []string{playerID}
	case PickupRuleOwnerOnly, PickupRuleBound:
		if playerID == "" {
			return nil
		}
		return []string{playerID}
	case PickupRuleFree:
		return nil
	default:
		if playerID == "" {
			return nil
		}
		return []string{playerID}
	}
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}
