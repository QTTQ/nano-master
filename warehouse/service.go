package warehouse

import (
	"errors"
	"sort"
	"sync"

	"github.com/QTTQ/nano-master/inventory"
)

var (
	// ErrInvalidQuantity 表示仓库存取数量不合法。
	ErrInvalidQuantity = errors.New("invalid quantity")
	// ErrInvalidCapacity 表示仓库容量配置不合法。
	ErrInvalidCapacity = errors.New("invalid capacity")
	// ErrInsufficientItems 表示仓库中的物品数量不足。
	ErrInsufficientItems = errors.New("insufficient items")
	// ErrWarehouseCapacityExceeded 表示继续存入新物品堆叠会超出仓库容量。
	ErrWarehouseCapacityExceeded = errors.New("warehouse capacity exceeded")
	// ErrInvalidSharedAccess 表示共享仓库权限配置参数不合法。
	ErrInvalidSharedAccess = errors.New("invalid shared warehouse access")
	// ErrSharedWarehouseAccessDenied 表示玩家没有共享仓库对应操作权限。
	ErrSharedWarehouseAccessDenied = errors.New("shared warehouse access denied")
	// ErrWarehouseVersionConflict 表示仓库保存在版本前置条件不成立时发生冲突。
	ErrWarehouseVersionConflict = errors.New("warehouse version conflict")
)

// SnapshotPage 表示仓库快照的一个分页窗口。
// 仓库当前仍以“物品堆叠集合”建模，因此分页的 total 表示当前堆叠种类数，而不是总数量。
type SnapshotPage struct {
	Items  []inventory.ItemStack `json:"items"`
	Total  int                   `json:"total"`
	Offset int                   `json:"offset"`
	Limit  int                   `json:"limit"`
}

// TransferEntry 表示一次批量存取中的单个物品请求。
// 这里故意只暴露物品 ID 和数量，保持调用面简单；绑定拆分仍沿用现有自动规划规则。
type TransferEntry struct {
	ItemID   string `json:"itemId"`
	Quantity int    `json:"quantity"`
}

// SharedAccess 表示一个玩家在某个共享仓库上的最小权限集。
// 这里只保留存入和取出两个基础动作，复杂职位或公会规则应由上层业务映射到这个结构。
type SharedAccess struct {
	Deposit  bool `json:"deposit"`
	Withdraw bool `json:"withdraw"`
}

// Repository 定义仓库服务的仓储替换点，个人仓库与共享仓库读写都带版本号。
// 保存时以调用方加载到的版本作为前置条件，版本不一致说明同一份仓库已被其他写入方先提交；
// 实现方必须返回 ErrWarehouseVersionConflict，而不是静默覆盖对方结果。
// 容量与共享仓库 ACL 属于启动期配置，不进入玩家存档；这里只持久化物品堆叠本身。
type Repository interface {
	SnapshotVersion(playerID string) ([]inventory.ItemStack, uint64, error)
	SaveSnapshotVersioned(playerID string, items []inventory.ItemStack, expectedVersion uint64) (uint64, error)
	SharedSnapshotVersion(sharedID string) ([]inventory.ItemStack, uint64, error)
	SaveSharedSnapshotVersioned(sharedID string, items []inventory.ItemStack, expectedVersion uint64) (uint64, error)
}

// Service 提供玩家仓库的通用内存实现。
// 它和背包分离，负责保存玩家长期存放的物品堆叠。
type Service struct {
	mu              sync.RWMutex
	stocks          map[string]map[string]int
	sharedStocks    map[string]map[string]int
	sharedAccess    map[string]map[string]SharedAccess
	playerCapacites map[string]int
	sharedCapacites map[string]int
	loadedPlayers   map[string]bool
	loadedShared    map[string]bool
	playerVersions  map[string]uint64
	sharedVersions  map[string]uint64
	inv             *inventory.Service
	repo            Repository
}

// New 创建仓库服务。
func New(inv *inventory.Service) *Service {
	return NewWithRepository(inv, nil)
}

// NewWithRepository 创建带仓储挂点的仓库服务。
// 仓储只影响个人仓库与共享仓库的物品加载和保存，存取规则与背包搬运仍由本服务统一裁定。
func NewWithRepository(inv *inventory.Service, repo Repository) *Service {
	return &Service{
		stocks:          map[string]map[string]int{},
		sharedStocks:    map[string]map[string]int{},
		sharedAccess:    map[string]map[string]SharedAccess{},
		playerCapacites: map[string]int{},
		sharedCapacites: map[string]int{},
		loadedPlayers:   map[string]bool{},
		loadedShared:    map[string]bool{},
		playerVersions:  map[string]uint64{},
		sharedVersions:  map[string]uint64{},
		inv:             inv,
		repo:            repo,
	}
}

// SetPlayerCapacity 设置一个玩家仓库可容纳的最大物品堆叠种类数。
// 当前规则只限制“新堆叠”的数量，不限制单个堆叠内的物品数量，因此适合作为通用框架的基础容量模型。
func (s *Service) SetPlayerCapacity(playerID string, capacity int) error {
	if playerID == "" || capacity < 0 {
		return ErrInvalidCapacity
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.playerCapacites[playerID] = capacity
	return nil
}

// Capacity 返回一个玩家当前配置的仓库容量。
// 返回 0 表示未设置上限，采用无限容量模式。
func (s *Service) Capacity(playerID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerCapacites[playerID]
}

// SetSharedCapacity 设置一个共享仓库可容纳的最大物品堆叠种类数。
func (s *Service) SetSharedCapacity(sharedID string, capacity int) error {
	if sharedID == "" || capacity < 0 {
		return ErrInvalidCapacity
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sharedCapacites[sharedID] = capacity
	return nil
}

// SetSharedAccess 设置一个玩家在指定共享仓库上的基础权限。
// 当某个共享仓库存在至少一条权限记录时，该仓库会切换为“显式授权”模式；未授权玩家会被拒绝。
func (s *Service) SetSharedAccess(sharedID, playerID string, access SharedAccess) error {
	if sharedID == "" || playerID == "" {
		return ErrInvalidSharedAccess
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	accesses := s.ensureSharedAccessLocked(sharedID)
	if !access.Deposit && !access.Withdraw {
		delete(accesses, playerID)
		if len(accesses) == 0 {
			delete(s.sharedAccess, sharedID)
		}
		return nil
	}
	accesses[playerID] = access
	return nil
}

// SharedAccess 返回一个玩家在指定共享仓库上的当前权限视图。
// 如果目标仓库还没有启用 ACL，这里会返回零值，表示仍处于开放模式而不是显式拒绝。
func (s *Service) SharedAccess(sharedID, playerID string) SharedAccess {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.sharedAccess[sharedID][playerID]
}

// Deposit 把背包中的物品存入仓库。
func (s *Service) Deposit(playerID, itemID string, quantity int) error {
	if playerID == "" || itemID == "" || quantity <= 0 {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensurePlayerLoadedLocked(playerID); err != nil {
		return err
	}
	stock := s.ensureStockLocked(playerID)
	movedStacks := []inventory.ItemStack{{ItemID: itemID, Quantity: quantity}}

	if s.inv != nil {
		before := s.inv.Snapshot(playerID)
		movedStacks = planStackMovement(snapshotToCountMap(before), itemID, quantity)
		if len(movedStacks) == 0 {
			return ErrInsufficientItems
		}
		if err := ensureWarehouseCapacity(stock, movedStacks, s.playerCapacites[playerID]); err != nil {
			return err
		}
		if err := s.inv.Consume(playerID, itemID, quantity); err != nil {
			return err
		}
	} else {
		if err := ensureWarehouseCapacity(stock, movedStacks, s.playerCapacites[playerID]); err != nil {
			return err
		}
	}
	for _, stack := range movedStacks {
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
	if err := s.savePlayerLocked(playerID); err != nil {
		// 保存失败时撤回仓库入库，并把已消耗的背包物品原样退回，保证背包与仓库总资产一致。
		removeFromStock(stock, movedStacks)
		if s.inv != nil {
			_ = s.inv.ApplyStacks(playerID, movedStacks)
		}
		return err
	}
	return nil
}

// DepositMany 把多组物品从背包一次性存入仓库。
// 这个入口会先完成整批规划，再落实际变更，避免半成功半失败导致的物品流转不一致。
func (s *Service) DepositMany(playerID string, entries []TransferEntry) error {
	if playerID == "" || !validTransferEntries(entries) {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensurePlayerLoadedLocked(playerID); err != nil {
		return err
	}
	stock := s.ensureStockLocked(playerID)
	plans, err := s.planDepositLocked(playerID, stock, entries)
	if err != nil {
		return err
	}
	movedStacks := flattenPlannedTransfers(plans)
	for _, stack := range movedStacks {
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
	if err := s.savePlayerLocked(playerID); err != nil {
		removeFromStock(stock, movedStacks)
		if s.inv != nil {
			_ = s.inv.ApplyStacks(playerID, movedStacks)
		}
		return err
	}
	return nil
}

// Withdraw 把仓库中的物品取回背包。
func (s *Service) Withdraw(playerID, itemID string, quantity int) error {
	if playerID == "" || itemID == "" || quantity <= 0 {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensurePlayerLoadedLocked(playerID); err != nil {
		return err
	}
	stock := s.ensureStockLocked(playerID)
	planned := planStackMovement(stockToCountMap(stock), itemID, quantity)
	if stackQuantity(planned) < quantity {
		return ErrInsufficientItems
	}
	removeFromStock(stock, planned)
	if s.inv != nil {
		if err := s.inv.ApplyStacks(playerID, planned); err != nil {
			restoreToStock(stock, planned)
			return err
		}
	}
	if err := s.savePlayerLocked(playerID); err != nil {
		// 保存失败时先把背包刚收到的物品收回，再把仓库库存恢复，避免物品被复制。
		if s.inv != nil {
			for _, stack := range planned {
				_ = s.inv.Consume(playerID, stack.ItemID, stack.Quantity)
			}
		}
		restoreToStock(stock, planned)
		return err
	}
	return nil
}

// DepositShared 把玩家背包中的物品存入一个共享仓库。
// 共享仓库本身不承载权限判断，只负责基础物品流转，权限由业务层或上层服务控制。
func (s *Service) DepositShared(sharedID, playerID, itemID string, quantity int) error {
	if sharedID == "" || playerID == "" || itemID == "" || quantity <= 0 {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.canAccessSharedLocked(sharedID, playerID, true) {
		return ErrSharedWarehouseAccessDenied
	}
	if err := s.ensureSharedLoadedLocked(sharedID); err != nil {
		return err
	}
	stock := s.ensureSharedStockLocked(sharedID)
	movedStacks, err := s.depositIntoStockLocked(stock, s.sharedCapacites[sharedID], playerID, itemID, quantity)
	if err != nil {
		return err
	}
	if err := s.saveSharedLocked(sharedID); err != nil {
		removeFromStock(stock, movedStacks)
		if s.inv != nil {
			_ = s.inv.ApplyStacks(playerID, movedStacks)
		}
		return err
	}
	return nil
}

// WithdrawShared 把共享仓库中的物品取回到指定玩家背包。
func (s *Service) WithdrawShared(sharedID, playerID, itemID string, quantity int) error {
	if sharedID == "" || playerID == "" || itemID == "" || quantity <= 0 {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.canAccessSharedLocked(sharedID, playerID, false) {
		return ErrSharedWarehouseAccessDenied
	}
	if err := s.ensureSharedLoadedLocked(sharedID); err != nil {
		return err
	}
	stock := s.ensureSharedStockLocked(sharedID)
	planned, err := s.withdrawFromStockLocked(stock, playerID, itemID, quantity)
	if err != nil {
		return err
	}
	if err := s.saveSharedLocked(sharedID); err != nil {
		if s.inv != nil {
			for _, stack := range planned {
				_ = s.inv.Consume(playerID, stack.ItemID, stack.Quantity)
			}
		}
		restoreToStock(stock, planned)
		return err
	}
	return nil
}

// WithdrawMany 把多组物品从仓库一次性取回背包。
func (s *Service) WithdrawMany(playerID string, entries []TransferEntry) error {
	if playerID == "" || !validTransferEntries(entries) {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensurePlayerLoadedLocked(playerID); err != nil {
		return err
	}
	stock := s.ensureStockLocked(playerID)
	plans, err := planBatchMovement(stockToCountMap(stock), entries)
	if err != nil {
		return err
	}
	stacks := flattenPlannedTransfers(plans)
	removeFromStock(stock, stacks)
	if s.inv != nil {
		if err := s.inv.ApplyStacks(playerID, stacks); err != nil {
			restoreToStock(stock, stacks)
			return err
		}
	}
	if err := s.savePlayerLocked(playerID); err != nil {
		if s.inv != nil {
			for _, stack := range stacks {
				_ = s.inv.Consume(playerID, stack.ItemID, stack.Quantity)
			}
		}
		restoreToStock(stock, stacks)
		return err
	}
	return nil
}

// Count 返回仓库中指定物品的数量。
func (s *Service) Count(playerID, itemID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensurePlayerLoadedLocked(playerID)
	stock := s.stocks[playerID]
	return stock[stockKey(itemID, false)] + stock[stockKey(itemID, true)]
}

// Snapshot 返回仓库当前快照。
func (s *Service) Snapshot(playerID string) []inventory.ItemStack {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensurePlayerLoadedLocked(playerID)
	return snapshotFromStock(s.stocks[playerID])
}

// RestoreSnapshot 用玩家整体快照覆盖个人仓库，并把同一份状态写回服务级仓储。
// 登录恢复以玩家整体快照为权威来源；写入时以仓储当前版本为基线，
// 若在此期间有其他写入方先提交，这里会返回版本冲突而不是静默覆盖。
// 共享仓库不属于单个玩家快照，因此不在这个入口内处理。
func (s *Service) RestoreSnapshot(playerID string, items []inventory.ItemStack) error {
	if playerID == "" {
		return ErrInvalidQuantity
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	stock := map[string]int{}
	for _, stack := range items {
		if stack.ItemID == "" || stack.Quantity <= 0 {
			continue
		}
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
	s.stocks[playerID] = stock
	s.loadedPlayers[playerID] = true

	if s.repo == nil {
		s.playerVersions[playerID] = 0
		return nil
	}
	_, version, err := s.repo.SnapshotVersion(playerID)
	if err != nil {
		return err
	}
	s.playerVersions[playerID] = version
	return s.savePlayerLocked(playerID)
}

// SharedSnapshot 返回共享仓库当前快照。
func (s *Service) SharedSnapshot(sharedID string) []inventory.ItemStack {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureSharedLoadedLocked(sharedID)
	return snapshotFromStock(s.sharedStocks[sharedID])
}

// SharedCount 返回共享仓库中指定物品的数量。
func (s *Service) SharedCount(sharedID, itemID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureSharedLoadedLocked(sharedID)
	stock := s.sharedStocks[sharedID]
	return stock[stockKey(itemID, false)] + stock[stockKey(itemID, true)]
}

// SnapshotPage 返回仓库当前快照的一个分页窗口。
// 它复用稳定排序后的快照结果，保证分页输出在测试、调试和管理界面里都可预测。
func (s *Service) SnapshotPage(playerID string, offset, limit int) SnapshotPage {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensurePlayerLoadedLocked(playerID)
	items := snapshotFromStock(s.stocks[playerID])
	total := len(items)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	if limit <= 0 || offset+limit > total {
		limit = total - offset
	}
	window := append([]inventory.ItemStack(nil), items[offset:offset+limit]...)
	return SnapshotPage{
		Items:  window,
		Total:  total,
		Offset: offset,
		Limit:  limit,
	}
}

func (s *Service) ensureStockLocked(playerID string) map[string]int {
	stock, ok := s.stocks[playerID]
	if !ok {
		stock = map[string]int{}
		s.stocks[playerID] = stock
	}
	return stock
}

func (s *Service) ensureSharedStockLocked(sharedID string) map[string]int {
	stock, ok := s.sharedStocks[sharedID]
	if !ok {
		stock = map[string]int{}
		s.sharedStocks[sharedID] = stock
	}
	return stock
}

func (s *Service) ensureSharedAccessLocked(sharedID string) map[string]SharedAccess {
	accesses, ok := s.sharedAccess[sharedID]
	if !ok {
		accesses = map[string]SharedAccess{}
		s.sharedAccess[sharedID] = accesses
	}
	return accesses
}

func (s *Service) canAccessSharedLocked(sharedID, playerID string, deposit bool) bool {
	accesses := s.sharedAccess[sharedID]
	if len(accesses) == 0 {
		return true
	}
	access, ok := accesses[playerID]
	if !ok {
		return false
	}
	if deposit {
		return access.Deposit
	}
	return access.Withdraw
}

func (s *Service) depositIntoStockLocked(stock map[string]int, capacity int, playerID, itemID string, quantity int) ([]inventory.ItemStack, error) {
	movedStacks := []inventory.ItemStack{{ItemID: itemID, Quantity: quantity}}
	if s.inv != nil {
		before := s.inv.Snapshot(playerID)
		movedStacks = planStackMovement(snapshotToCountMap(before), itemID, quantity)
		if len(movedStacks) == 0 {
			return nil, ErrInsufficientItems
		}
		if err := ensureWarehouseCapacity(stock, movedStacks, capacity); err != nil {
			return nil, err
		}
		if err := s.inv.Consume(playerID, itemID, quantity); err != nil {
			return nil, err
		}
	} else {
		if err := ensureWarehouseCapacity(stock, movedStacks, capacity); err != nil {
			return nil, err
		}
	}
	for _, stack := range movedStacks {
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
	return movedStacks, nil
}

func (s *Service) withdrawFromStockLocked(stock map[string]int, playerID, itemID string, quantity int) ([]inventory.ItemStack, error) {
	planned := planStackMovement(stockToCountMap(stock), itemID, quantity)
	if stackQuantity(planned) < quantity {
		return nil, ErrInsufficientItems
	}
	removeFromStock(stock, planned)
	if s.inv != nil {
		if err := s.inv.ApplyStacks(playerID, planned); err != nil {
			restoreToStock(stock, planned)
			return nil, err
		}
	}
	return planned, nil
}

// ensurePlayerLoadedLocked 确保个人仓库已经从仓储加载过，并记录当前版本基线。
// 只有显式注入仓储时才读取；读取失败直接返回，避免把加载失败当成“空仓库”。
func (s *Service) ensurePlayerLoadedLocked(playerID string) error {
	if s.loadedPlayers[playerID] {
		return nil
	}
	if s.repo == nil {
		s.loadedPlayers[playerID] = true
		s.playerVersions[playerID] = 0
		return nil
	}
	items, version, err := s.repo.SnapshotVersion(playerID)
	if err != nil {
		return err
	}
	stock := s.ensureStockLocked(playerID)
	for _, stack := range items {
		if stack.ItemID == "" || stack.Quantity <= 0 {
			continue
		}
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
	s.playerVersions[playerID] = version
	s.loadedPlayers[playerID] = true
	return nil
}

// ensureSharedLoadedLocked 确保共享仓库已经从仓储加载过，并记录当前版本基线。
func (s *Service) ensureSharedLoadedLocked(sharedID string) error {
	if s.loadedShared[sharedID] {
		return nil
	}
	if s.repo == nil {
		s.loadedShared[sharedID] = true
		s.sharedVersions[sharedID] = 0
		return nil
	}
	items, version, err := s.repo.SharedSnapshotVersion(sharedID)
	if err != nil {
		return err
	}
	stock := s.ensureSharedStockLocked(sharedID)
	for _, stack := range items {
		if stack.ItemID == "" || stack.Quantity <= 0 {
			continue
		}
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
	s.sharedVersions[sharedID] = version
	s.loadedShared[sharedID] = true
	return nil
}

// savePlayerLocked 把玩家当前仓库按版本前置条件写回仓储。
// 版本冲突会原样返回给调用方，由上层回滚库存与背包搬运后决定是否重新加载。
func (s *Service) savePlayerLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	nextVersion, err := s.repo.SaveSnapshotVersioned(playerID, snapshotFromStock(s.stocks[playerID]), s.playerVersions[playerID])
	if err != nil {
		return err
	}
	s.playerVersions[playerID] = nextVersion
	return nil
}

// saveSharedLocked 把共享仓库当前内容按版本前置条件写回仓储。
func (s *Service) saveSharedLocked(sharedID string) error {
	if s.repo == nil {
		return nil
	}
	nextVersion, err := s.repo.SaveSharedSnapshotVersioned(sharedID, snapshotFromStock(s.sharedStocks[sharedID]), s.sharedVersions[sharedID])
	if err != nil {
		return err
	}
	s.sharedVersions[sharedID] = nextVersion
	return nil
}

func (s *Service) planDepositLocked(playerID string, stock map[string]int, entries []TransferEntry) ([]plannedTransfer, error) {
	if s.inv == nil {
		plans := make([]plannedTransfer, 0, len(entries))
		for _, entry := range entries {
			plans = append(plans, plannedTransfer{
				entry:  entry,
				stacks: []inventory.ItemStack{{ItemID: entry.ItemID, Quantity: entry.Quantity}},
			})
		}
		if err := ensureWarehouseCapacity(stock, flattenPlannedTransfers(plans), s.playerCapacites[playerID]); err != nil {
			return nil, err
		}
		return plans, nil
	}

	before := s.inv.Snapshot(playerID)
	plans, err := planBatchMovement(snapshotToCountMap(before), entries)
	if err != nil {
		return nil, err
	}
	if err := ensureWarehouseCapacity(stock, flattenPlannedTransfers(plans), s.playerCapacites[playerID]); err != nil {
		return nil, err
	}

	consumed := make([]plannedTransfer, 0, len(plans))
	for _, plan := range plans {
		if err := s.inv.Consume(playerID, plan.entry.ItemID, plan.entry.Quantity); err != nil {
			_ = s.inv.ApplyStacks(playerID, flattenPlannedTransfers(consumed))
			return nil, err
		}
		consumed = append(consumed, plan)
	}
	return plans, nil
}

func snapshotFromStock(stock map[string]int) []inventory.ItemStack {
	items := make([]inventory.ItemStack, 0, len(stock))
	for key, quantity := range stock {
		itemID, bound := parseStockKey(key)
		items = append(items, inventory.ItemStack{
			ItemID:   itemID,
			Quantity: quantity,
			Bound:    bound,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ItemID != items[j].ItemID {
			return items[i].ItemID < items[j].ItemID
		}
		return !items[i].Bound && items[j].Bound
	})
	return items
}

func ensureWarehouseCapacity(stock map[string]int, movedStacks []inventory.ItemStack, capacity int) error {
	if capacity <= 0 {
		return nil
	}
	additions := make(map[string]struct{}, len(movedStacks))
	for _, stack := range movedStacks {
		key := stockKey(stack.ItemID, stack.Bound)
		if stock[key] > 0 {
			continue
		}
		additions[key] = struct{}{}
	}
	if len(stock)+len(additions) > capacity {
		return ErrWarehouseCapacityExceeded
	}
	return nil
}

func addToStock(stock map[string]int, itemID string, quantity int, bound bool) {
	stock[stockKey(itemID, bound)] += quantity
}

func removeFromStock(stock map[string]int, stacks []inventory.ItemStack) {
	for _, stack := range stacks {
		key := stockKey(stack.ItemID, stack.Bound)
		current := stock[key] - stack.Quantity
		if current <= 0 {
			delete(stock, key)
			continue
		}
		stock[key] = current
	}
}

func restoreToStock(stock map[string]int, stacks []inventory.ItemStack) {
	for _, stack := range stacks {
		addToStock(stock, stack.ItemID, stack.Quantity, stack.Bound)
	}
}

func stockToCountMap(stock map[string]int) map[string]stackCounts {
	counts := make(map[string]stackCounts)
	for key, quantity := range stock {
		itemID, bound := parseStockKey(key)
		entry := counts[itemID]
		if bound {
			entry.bound += quantity
		} else {
			entry.unbound += quantity
		}
		counts[itemID] = entry
	}
	return counts
}

func snapshotToCountMap(snapshot []inventory.ItemStack) map[string]stackCounts {
	counts := make(map[string]stackCounts)
	for _, stack := range snapshot {
		entry := counts[stack.ItemID]
		if stack.Bound {
			entry.bound += stack.Quantity
		} else {
			entry.unbound += stack.Quantity
		}
		counts[stack.ItemID] = entry
	}
	return counts
}

type stackCounts struct {
	bound   int
	unbound int
}

type plannedTransfer struct {
	entry  TransferEntry
	stacks []inventory.ItemStack
}

func planStackMovement(counts map[string]stackCounts, itemID string, quantity int) []inventory.ItemStack {
	entry := counts[itemID]
	if entry.bound+entry.unbound < quantity {
		return nil
	}

	out := make([]inventory.ItemStack, 0, 2)
	remaining := quantity
	if entry.bound > 0 {
		taken := entry.bound
		if taken > remaining {
			taken = remaining
		}
		out = append(out, inventory.ItemStack{ItemID: itemID, Quantity: taken, Bound: true})
		remaining -= taken
	}
	if remaining > 0 && entry.unbound > 0 {
		taken := entry.unbound
		if taken > remaining {
			taken = remaining
		}
		out = append(out, inventory.ItemStack{ItemID: itemID, Quantity: taken})
	}
	return out
}

func planBatchMovement(counts map[string]stackCounts, entries []TransferEntry) ([]plannedTransfer, error) {
	working := cloneStackCounts(counts)
	plans := make([]plannedTransfer, 0, len(entries))
	for _, entry := range entries {
		stacks := planStackMovement(working, entry.ItemID, entry.Quantity)
		if stackQuantity(stacks) < entry.Quantity {
			return nil, ErrInsufficientItems
		}
		consumePlannedMovement(working, stacks)
		plans = append(plans, plannedTransfer{
			entry:  entry,
			stacks: stacks,
		})
	}
	return plans, nil
}

func flattenPlannedTransfers(plans []plannedTransfer) []inventory.ItemStack {
	total := 0
	for _, plan := range plans {
		total += len(plan.stacks)
	}
	out := make([]inventory.ItemStack, 0, total)
	for _, plan := range plans {
		out = append(out, plan.stacks...)
	}
	return out
}

func cloneStackCounts(in map[string]stackCounts) map[string]stackCounts {
	out := make(map[string]stackCounts, len(in))
	for itemID, counts := range in {
		out[itemID] = counts
	}
	return out
}

func consumePlannedMovement(counts map[string]stackCounts, stacks []inventory.ItemStack) {
	for _, stack := range stacks {
		entry := counts[stack.ItemID]
		if stack.Bound {
			entry.bound -= stack.Quantity
		} else {
			entry.unbound -= stack.Quantity
		}
		counts[stack.ItemID] = entry
	}
}

func stackQuantity(stacks []inventory.ItemStack) int {
	total := 0
	for _, stack := range stacks {
		total += stack.Quantity
	}
	return total
}

func validTransferEntries(entries []TransferEntry) bool {
	if len(entries) == 0 {
		return false
	}
	for _, entry := range entries {
		if entry.ItemID == "" || entry.Quantity <= 0 {
			return false
		}
	}
	return true
}

func stockKey(itemID string, bound bool) string {
	if bound {
		return itemID + "#bound"
	}
	return itemID + "#free"
}

func parseStockKey(key string) (string, bool) {
	if len(key) >= len("#bound") && key[len(key)-len("#bound"):] == "#bound" {
		return key[:len(key)-len("#bound")], true
	}
	if len(key) >= len("#free") && key[len(key)-len("#free"):] == "#free" {
		return key[:len(key)-len("#free")], false
	}
	return key, false
}
