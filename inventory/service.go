package inventory

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

var (
	// ErrInvalidQuantity 表示请求数量不合法。
	ErrInvalidQuantity = errors.New("invalid quantity")
	// ErrInvalidCapacity 表示背包容量配置不合法。
	ErrInvalidCapacity = errors.New("invalid capacity")
	// ErrInsufficientItems 表示背包内物品数量不足。
	ErrInsufficientItems = errors.New("insufficient items")
	// ErrInsufficientFrozenItems 表示冻结池中的物品数量不足。
	ErrInsufficientFrozenItems = errors.New("insufficient frozen items")
	// ErrInventoryCapacityExceeded 表示继续写入新堆叠会超出背包容量。
	ErrInventoryCapacityExceeded = errors.New("inventory capacity exceeded")
	// ErrStackNotFound 表示指定背包堆叠不存在。
	ErrStackNotFound = errors.New("inventory stack not found")
	// ErrInventoryVersionConflict 表示持久化层检测到背包版本冲突。
	// 这个错误通常意味着同一玩家背包已被其他写入方先一步提交，当前写入方需要重新加载后再重试。
	ErrInventoryVersionConflict = errors.New("inventory version conflict")
)

// ItemStack 表示一个物品堆叠。
// StackID 用于拆分、整理等格子级操作；普通业务只关心 ItemID/Quantity/Bound 即可。
type ItemStack struct {
	StackID  string `json:"stackId,omitempty"`
	ItemID   string `json:"itemId"`
	Quantity int    `json:"quantity"`
	Bound    bool   `json:"bound,omitempty"`
}

// GridSlot 表示背包格子视图中的一个位置。
// 它把格子下标和当前堆叠放在一起，便于前端或工具层直接渲染固定容量背包。
type GridSlot struct {
	Index    int    `json:"index"`
	StackID  string `json:"stackId,omitempty"`
	ItemID   string `json:"itemId,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
	Bound    bool   `json:"bound,omitempty"`
}

// Repository 定义背包服务的仓储替换点。
// 框架默认仍使用内存实现，但业务方可以在这里接入数据库或缓存层。
type Repository interface {
	Snapshot(playerID string) ([]ItemStack, error)
	SaveSnapshot(playerID string, snapshot []ItemStack) error
}

// VersionedRepository 定义带版本号的背包仓储接口。
// 业务方如果需要乐观锁或跨节点并发保护，可以实现这个接口；否则继续实现普通 Repository 即可。
type VersionedRepository interface {
	Repository
	SnapshotVersion(playerID string) ([]ItemStack, uint64, error)
	SaveSnapshotVersioned(playerID string, snapshot []ItemStack, expectedVersion uint64) (uint64, error)
}

// Service 提供玩家背包的通用内存实现。
// 它负责最基础的发放、扣减、查询与快照，不直接承载装备或经济规则。
type Service struct {
	mu               sync.RWMutex
	nextStackID      atomic.Uint64
	bags             map[string][]ItemStack
	frozen           map[string]map[string]int
	loaded           map[string]bool
	versions         map[string]uint64
	playerCapacities map[string]int
	repo             Repository
}

// New 创建背包服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的背包服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		bags:             map[string][]ItemStack{},
		frozen:           map[string]map[string]int{},
		loaded:           map[string]bool{},
		versions:         map[string]uint64{},
		playerCapacities: map[string]int{},
		repo:             repo,
	}
}

// Grant 向玩家背包发放物品。
func (s *Service) Grant(playerID, itemID string, quantity int) error {
	return s.grant(playerID, itemID, quantity, false, true)
}

// GrantBound 向玩家背包发放绑定物品。
// 绑定标记只表示这批物品默认不可参与需要可交易库存的流程，具体业务规则仍可在上层继续细化。
func (s *Service) GrantBound(playerID, itemID string, quantity int) error {
	return s.grant(playerID, itemID, quantity, true, true)
}

// SetPlayerCapacity 设置一个玩家背包可容纳的最大物品堆叠数。
// 当前容量按“堆叠”计算：同一物品的绑定与未绑定库存会视为两个独立堆叠。
func (s *Service) SetPlayerCapacity(playerID string, capacity int) error {
	if playerID == "" || capacity < 0 {
		return ErrInvalidCapacity
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.playerCapacities[playerID] = capacity
	return nil
}

// Capacity 返回玩家当前配置的背包容量。
// 返回 0 表示未设置上限，采用无限容量模式。
func (s *Service) Capacity(playerID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerCapacities[playerID]
}

// Version 返回玩家当前已加载的背包版本号。
// 普通内存模式或非版本化仓储默认返回 0；启用版本化仓储时会在加载和保存后自动推进。
func (s *Service) Version(playerID string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return s.versions[playerID]
}

// ApplyStacks 批量发放一组物品堆叠。
func (s *Service) ApplyStacks(playerID string, stacks []ItemStack) error {
	if playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	bag := cloneBag(s.ensureBagLocked(playerID))
	capacity := s.playerCapacities[playerID]
	for _, stack := range stacks {
		if stack.Quantity <= 0 || stack.ItemID == "" {
			return ErrInvalidQuantity
		}
		var err error
		bag, err = addToBag(bag, stack.ItemID, stack.Quantity, stack.Bound, capacity, true, stack.StackID, s.nextStackID.Add(1))
		if err != nil {
			return err
		}
	}
	s.bags[playerID] = normalizeBagOrder(bag)
	return s.saveLocked(playerID)
}

// Consume 从玩家背包扣减物品。
func (s *Service) Consume(playerID, itemID string, quantity int) error {
	if quantity <= 0 || itemID == "" || playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	bag := s.ensureBagLocked(playerID)
	if countByBinding(bag, itemID, true)+countByBinding(bag, itemID, false) < quantity {
		return ErrInsufficientItems
	}
	s.bags[playerID] = consumeFromBag(bag, itemID, quantity, []bool{true, false})
	return s.saveLocked(playerID)
}

// SplitStack 把一个堆叠拆成两个堆叠。
// 该入口面向拖拽拆分、分批交易和手动整理场景，因此显式使用 StackID 而不是 ItemID。
func (s *Service) SplitStack(playerID, stackID string, quantity int) (ItemStack, error) {
	if playerID == "" || stackID == "" || quantity <= 0 {
		return ItemStack{}, ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return ItemStack{}, err
	}
	bag := s.ensureBagLocked(playerID)
	index := indexOfStack(bag, stackID)
	if index < 0 {
		return ItemStack{}, ErrStackNotFound
	}
	if quantity >= bag[index].Quantity {
		return ItemStack{}, ErrInvalidQuantity
	}
	capacity := s.playerCapacities[playerID]
	if capacity > 0 && len(bag) >= capacity {
		return ItemStack{}, ErrInventoryCapacityExceeded
	}

	original := bag[index]
	bag[index].Quantity -= quantity
	split := ItemStack{
		StackID:  newStackID(s.nextStackID.Add(1)),
		ItemID:   original.ItemID,
		Quantity: quantity,
		Bound:    original.Bound,
	}
	bag = insertStackAt(bag, index+1, split)
	s.bags[playerID] = bag
	if err := s.saveLocked(playerID); err != nil {
		return ItemStack{}, err
	}
	return split, nil
}

// ArrangeStacks 按给定顺序整理背包堆叠。
// 未出现在 order 里的堆叠会保持原有相对顺序并追加在后面。
func (s *Service) ArrangeStacks(playerID string, order []string) error {
	if playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	bag := s.ensureBagLocked(playerID)
	if len(order) == 0 || len(bag) <= 1 {
		return nil
	}

	indices := make(map[string]int, len(bag))
	for index, stack := range bag {
		indices[stack.StackID] = index
	}
	seen := make(map[string]struct{}, len(order))
	reordered := make([]ItemStack, 0, len(bag))
	for _, stackID := range order {
		if stackID == "" {
			continue
		}
		if _, ok := seen[stackID]; ok {
			continue
		}
		index, ok := indices[stackID]
		if !ok {
			return ErrStackNotFound
		}
		seen[stackID] = struct{}{}
		reordered = append(reordered, cloneStack(bag[index]))
	}
	for _, stack := range bag {
		if _, ok := seen[stack.StackID]; ok {
			continue
		}
		reordered = append(reordered, cloneStack(stack))
	}
	s.bags[playerID] = reordered
	return s.saveLocked(playerID)
}

// CompactStacks 自动合并同类堆叠，并恢复为默认稳定顺序。
// 这个入口适合背包面板上的“一键整理”，避免业务层自己重复写合并逻辑。
func (s *Service) CompactStacks(playerID string) int {
	if playerID == "" {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	bag := s.ensureBagLocked(playerID)
	if len(bag) <= 1 {
		return 0
	}

	merged := make(map[string]ItemStack, len(bag))
	order := make([]string, 0, len(bag))
	for _, stack := range bag {
		key := stack.ItemID + "|" + strconv.FormatBool(stack.Bound)
		entry, ok := merged[key]
		if !ok {
			merged[key] = cloneStack(stack)
			order = append(order, key)
			continue
		}
		entry.Quantity += stack.Quantity
		merged[key] = entry
	}
	compacted := make([]ItemStack, 0, len(merged))
	for _, key := range order {
		compacted = append(compacted, merged[key])
	}
	compacted = normalizeBagOrder(compacted)
	removed := len(bag) - len(compacted)
	s.bags[playerID] = compacted
	_ = s.saveLocked(playerID)
	return removed
}

// Count 返回玩家指定物品数量。
func (s *Service) Count(playerID, itemID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return countByBinding(s.bags[playerID], itemID, false) + countByBinding(s.bags[playerID], itemID, true)
}

// BoundCount 返回玩家当前绑定库存中的指定物品数量。
func (s *Service) BoundCount(playerID, itemID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return countByBinding(s.bags[playerID], itemID, true)
}

// UnboundCount 返回玩家当前可交易库存中的指定物品数量。
func (s *Service) UnboundCount(playerID, itemID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return countByBinding(s.bags[playerID], itemID, false)
}

// FrozenCount 返回玩家当前被冻结的指定物品数量。
func (s *Service) FrozenCount(playerID, itemID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return s.frozen[playerID][itemID]
}

// Freeze 把一部分物品从可用背包转入冻结池。
// 交易、拍卖和邮件附件提取确认等场景可以先冻结，再决定最终提交或回滚。
func (s *Service) Freeze(playerID, itemID string, quantity int) error {
	if quantity <= 0 || itemID == "" || playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	bag := s.ensureBagLocked(playerID)
	if countByBinding(bag, itemID, false) < quantity {
		return ErrInsufficientItems
	}
	s.bags[playerID] = consumeFromBag(bag, itemID, quantity, []bool{false})
	frozen := s.ensureFrozenLocked(playerID)
	frozen[itemID] += quantity
	return s.saveLocked(playerID)
}

// ReleaseFrozen 把冻结池中的物品退回可用背包。
func (s *Service) ReleaseFrozen(playerID, itemID string, quantity int) error {
	if quantity <= 0 || itemID == "" || playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	frozen := s.ensureFrozenLocked(playerID)
	if frozen[itemID] < quantity {
		return ErrInsufficientFrozenItems
	}
	frozen[itemID] -= quantity
	if frozen[itemID] == 0 {
		delete(frozen, itemID)
	}
	bag := s.ensureBagLocked(playerID)
	updated, err := addToBag(bag, itemID, quantity, false, 0, false, "", s.nextStackID.Add(1))
	if err != nil {
		return err
	}
	s.bags[playerID] = normalizeBagOrder(updated)
	return s.saveLocked(playerID)
}

// ConsumeFrozen 从冻结池中正式扣除物品。
// 当交易或拍卖真正完成时，冻结池中的物品应通过这个入口提交消耗。
func (s *Service) ConsumeFrozen(playerID, itemID string, quantity int) error {
	if quantity <= 0 || itemID == "" || playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	frozen := s.ensureFrozenLocked(playerID)
	if frozen[itemID] < quantity {
		return ErrInsufficientFrozenItems
	}
	frozen[itemID] -= quantity
	if frozen[itemID] == 0 {
		delete(frozen, itemID)
	}
	return s.saveLocked(playerID)
}

// Snapshot 返回玩家当前背包快照。
// 返回值保持稳定顺序；在未做手动整理时会是默认排序结果，手动整理后会反映整理后的堆叠顺序。
func (s *Service) Snapshot(playerID string) []ItemStack {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneBag(s.bags[playerID])
}

// PagedSnapshot 返回背包快照的稳定分页切片。
// 分页结果沿用 Snapshot 的顺序，适合管理面板和超大背包的分段展示。
func (s *Service) PagedSnapshot(playerID string, page, pageSize int) []ItemStack {
	if page <= 0 || pageSize <= 0 {
		return nil
	}
	snapshot := s.Snapshot(playerID)
	start := (page - 1) * pageSize
	if start >= len(snapshot) {
		return nil
	}
	end := start + pageSize
	if end > len(snapshot) {
		end = len(snapshot)
	}
	out := make([]ItemStack, 0, end-start)
	out = append(out, snapshot[start:end]...)
	return out
}

// GridView 返回一个带空位的背包格子视图。
// 如果配置了容量，则结果长度至少等于容量；未配置容量时，只返回当前已有堆叠。
func (s *Service) GridView(playerID string) []GridSlot {
	snapshot := s.Snapshot(playerID)

	s.mu.RLock()
	capacity := s.playerCapacities[playerID]
	s.mu.RUnlock()

	size := len(snapshot)
	if capacity > size {
		size = capacity
	}
	grid := make([]GridSlot, size)
	for index := 0; index < size; index++ {
		grid[index].Index = index
		if index >= len(snapshot) {
			continue
		}
		grid[index].StackID = snapshot[index].StackID
		grid[index].ItemID = snapshot[index].ItemID
		grid[index].Quantity = snapshot[index].Quantity
		grid[index].Bound = snapshot[index].Bound
	}
	return grid
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.loaded[playerID] = true
		s.versions[playerID] = 0
		return nil
	}

	var (
		snapshot []ItemStack
		version  uint64
		err      error
	)
	if repo, ok := s.repo.(VersionedRepository); ok {
		snapshot, version, err = repo.SnapshotVersion(playerID)
	} else {
		snapshot, err = s.repo.Snapshot(playerID)
	}
	if err != nil {
		return err
	}
	bag := make([]ItemStack, 0, len(snapshot))
	for _, stack := range snapshot {
		if stack.ItemID == "" || stack.Quantity <= 0 {
			continue
		}
		if stack.StackID == "" {
			stack.StackID = newStackID(s.nextStackID.Add(1))
		} else {
			s.nextStackID.Store(maxUint64(s.nextStackID.Load(), parseStackSequence(stack.StackID)))
		}
		bag = append(bag, cloneStack(stack))
	}
	s.bags[playerID] = normalizeBagOrder(bag)
	s.versions[playerID] = version
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	snapshot := cloneBag(s.bags[playerID])
	if repo, ok := s.repo.(VersionedRepository); ok {
		nextVersion, err := repo.SaveSnapshotVersioned(playerID, snapshot, s.versions[playerID])
		if err != nil {
			return err
		}
		s.versions[playerID] = nextVersion
		return nil
	}
	return s.repo.SaveSnapshot(playerID, snapshot)
}

func (s *Service) ensureBagLocked(playerID string) []ItemStack {
	bag, ok := s.bags[playerID]
	if !ok {
		bag = []ItemStack{}
		s.bags[playerID] = bag
	}
	return bag
}

func (s *Service) ensureFrozenLocked(playerID string) map[string]int {
	frozen, ok := s.frozen[playerID]
	if !ok {
		frozen = map[string]int{}
		s.frozen[playerID] = frozen
	}
	return frozen
}

func (s *Service) grant(playerID, itemID string, quantity int, bound bool, enforceCapacity bool) error {
	if quantity <= 0 || itemID == "" || playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	bag := s.ensureBagLocked(playerID)
	capacity := 0
	if enforceCapacity {
		capacity = s.playerCapacities[playerID]
	}
	updated, err := addToBag(bag, itemID, quantity, bound, capacity, enforceCapacity, "", s.nextStackID.Add(1))
	if err != nil {
		return err
	}
	s.bags[playerID] = normalizeBagOrder(updated)
	return s.saveLocked(playerID)
}

func cloneBag(source []ItemStack) []ItemStack {
	out := make([]ItemStack, 0, len(source))
	for _, stack := range source {
		out = append(out, cloneStack(stack))
	}
	return out
}

func cloneStack(stack ItemStack) ItemStack {
	return stack
}

func countByBinding(bag []ItemStack, itemID string, bound bool) int {
	total := 0
	for _, stack := range bag {
		if stack.ItemID == itemID && stack.Bound == bound {
			total += stack.Quantity
		}
	}
	return total
}

func addToBag(bag []ItemStack, itemID string, quantity int, bound bool, capacity int, enforceCapacity bool, preferredStackID string, nextStackSeq uint64) ([]ItemStack, error) {
	for index := range bag {
		if bag[index].ItemID != itemID || bag[index].Bound != bound {
			continue
		}
		if preferredStackID != "" && bag[index].StackID != preferredStackID {
			continue
		}
		bag[index].Quantity += quantity
		return bag, nil
	}
	if enforceCapacity && capacity > 0 && len(bag) >= capacity {
		return nil, ErrInventoryCapacityExceeded
	}
	stackID := preferredStackID
	if stackID == "" {
		stackID = newStackID(nextStackSeq)
	}
	bag = append(bag, ItemStack{
		StackID:  stackID,
		ItemID:   itemID,
		Quantity: quantity,
		Bound:    bound,
	})
	return bag, nil
}

func consumeFromBag(bag []ItemStack, itemID string, quantity int, bindingOrder []bool) []ItemStack {
	remaining := quantity
	out := cloneBag(bag)
	for _, bound := range bindingOrder {
		for index := range out {
			if remaining <= 0 {
				return removeEmptyStacks(out)
			}
			if out[index].ItemID != itemID || out[index].Bound != bound {
				continue
			}
			taken := out[index].Quantity
			if taken > remaining {
				taken = remaining
			}
			out[index].Quantity -= taken
			remaining -= taken
		}
	}
	return removeEmptyStacks(out)
}

func removeEmptyStacks(bag []ItemStack) []ItemStack {
	out := bag[:0]
	for _, stack := range bag {
		if stack.Quantity <= 0 {
			continue
		}
		out = append(out, stack)
	}
	return out
}

func normalizeBagOrder(bag []ItemStack) []ItemStack {
	out := cloneBag(bag)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ItemID != out[j].ItemID {
			return out[i].ItemID < out[j].ItemID
		}
		if out[i].Bound != out[j].Bound {
			return !out[i].Bound && out[j].Bound
		}
		return out[i].StackID < out[j].StackID
	})
	return out
}

func indexOfStack(bag []ItemStack, stackID string) int {
	for index, stack := range bag {
		if stack.StackID == stackID {
			return index
		}
	}
	return -1
}

func insertStackAt(bag []ItemStack, index int, stack ItemStack) []ItemStack {
	if index < 0 {
		index = 0
	}
	if index >= len(bag) {
		return append(bag, stack)
	}
	bag = append(bag, ItemStack{})
	copy(bag[index+1:], bag[index:])
	bag[index] = stack
	return bag
}

func newStackID(sequence uint64) string {
	return fmt.Sprintf("stack-%d", sequence)
}

func parseStackSequence(stackID string) uint64 {
	suffix, ok := strings.CutPrefix(stackID, "stack-")
	if !ok {
		return 0
	}
	value, err := strconv.ParseUint(suffix, 10, 64)
	if err != nil {
		return 0
	}
	return value
}

func maxUint64(left, right uint64) uint64 {
	if left > right {
		return left
	}
	return right
}
