package equipment

import (
	"errors"
	"sort"
	"sync"

	"github.com/QTTQ/nano-master/inventory"
)

var (
	// ErrInvalidSlot 表示装备槽位不合法。
	ErrInvalidSlot = errors.New("invalid slot")
	// ErrSlotOccupied 表示槽位已经有装备。
	ErrSlotOccupied = errors.New("slot already occupied")
	// ErrSlotEmpty 表示槽位当前没有装备。
	ErrSlotEmpty = errors.New("slot is empty")
	// ErrTemplateNotFound 表示装备模板不存在。
	ErrTemplateNotFound = errors.New("equipment template not found")
	// ErrEquipmentVersionConflict 表示装备栏保存在版本前置条件不成立时发生冲突。
	ErrEquipmentVersionConflict = errors.New("equipment version conflict")
)

// Entry 表示装备栏中的一个槽位状态。
// 当前骨架只保留槽位名和物品 ID，后续可以继续挂接强化等级、绑定状态和耐久等属性。
type Entry struct {
	Slot       string `json:"slot"`
	ItemID     string `json:"itemId"`
	TemplateID string `json:"templateId,omitempty"`
}

// Repository 定义装备栏服务的仓储替换点，读写都带版本号。
// 保存时以调用方加载到的版本作为前置条件，版本不一致说明同一个玩家装备栏已被其他写入方
// 先一步提交；实现方必须返回 ErrEquipmentVersionConflict，而不是静默覆盖对方结果。
// 只保存槽位与物品实例的对应关系，模板与物品属性修正属于策划配置，不进入玩家存档。
type Repository interface {
	SnapshotVersion(playerID string) ([]Entry, uint64, error)
	SaveSnapshotVersioned(playerID string, entries []Entry, expectedVersion uint64) (uint64, error)
}

// Service 提供玩家装备栏的通用内存实现。
// 它复用背包服务做物品进出，自己只维护“哪个槽位穿了什么”。
type Service struct {
	mu            sync.RWMutex
	slots         map[string]map[string]string
	itemStats     map[string]map[string]int
	templates     map[string]Template
	itemTemplates map[string]string
	loaded        map[string]bool
	versions      map[string]uint64
	inv           *inventory.Service
	repo          Repository
}

// New 创建装备栏服务。
func New(inv *inventory.Service) *Service {
	return NewWithRepository(inv, nil)
}

// NewWithRepository 创建带仓储挂点的装备栏服务。
// 仓储只影响玩家装备栏的加载与保存，槽位规则和背包搬运仍由本服务统一裁定。
func NewWithRepository(inv *inventory.Service, repo Repository) *Service {
	return &Service{
		slots:         map[string]map[string]string{},
		itemStats:     map[string]map[string]int{},
		templates:     map[string]Template{},
		itemTemplates: map[string]string{},
		loaded:        map[string]bool{},
		versions:      map[string]uint64{},
		inv:           inv,
		repo:          repo,
	}
}

// SetItemModifiers 设置某个装备物品提供的属性修正。
// 这里先使用运行时内存定义，后续可以替换成策划表或数据库配置。
func (s *Service) SetItemModifiers(itemID string, modifiers map[string]int) {
	if itemID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.itemStats[itemID] = cloneModifiers(modifiers)
}

// SetTemplate 设置一个装备模板。
// 模板用于承载“这类装备默认长什么样、默认给哪些属性”，让物品实例和策划模板分层。
func (s *Service) SetTemplate(template Template) {
	if template.TemplateID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	template.Modifiers = cloneModifiers(template.Modifiers)
	s.templates[template.TemplateID] = template
}

// BindItemTemplate 把一个物品实例绑定到指定装备模板。
// 这样运行时既能识别物品实例，也能把模板化属性聚合接入战斗公式。
func (s *Service) BindItemTemplate(itemID, templateID string) error {
	if itemID == "" || templateID == "" {
		return ErrTemplateNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.templates[templateID]; !ok {
		return ErrTemplateNotFound
	}
	s.itemTemplates[itemID] = templateID
	return nil
}

// Equip 把背包中的一个物品穿到指定槽位。
// 当前骨架每个槽位只允许放一个物品，不做自动换装。
func (s *Service) Equip(playerID, slot, itemID string) error {
	if playerID == "" || slot == "" || itemID == "" {
		return ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	if err := s.equipLocked(playerID, slot, itemID); err != nil {
		return err
	}
	if err := s.saveLocked(playerID); err != nil {
		// 持久化失败时回滚槽位和背包，避免装备被扣掉却没有真正穿上。
		delete(s.ensureSlotsLocked(playerID), slot)
		if s.inv != nil {
			_ = s.inv.Grant(playerID, itemID, 1)
		}
		return err
	}
	return nil
}

// EquipByItem 根据物品绑定的模板自动推导槽位并完成穿戴。
// 这让业务方在已经做了模板绑定的前提下，不用再重复传一次槽位字符串。
func (s *Service) EquipByItem(playerID, itemID string) (Entry, error) {
	if playerID == "" || itemID == "" {
		return Entry{}, ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Entry{}, err
	}
	template, ok := s.itemTemplateLocked(itemID)
	if !ok || template.Slot == "" {
		return Entry{}, ErrTemplateNotFound
	}
	if err := s.equipLocked(playerID, template.Slot, itemID); err != nil {
		return Entry{}, err
	}
	if err := s.saveLocked(playerID); err != nil {
		delete(s.ensureSlotsLocked(playerID), template.Slot)
		if s.inv != nil {
			_ = s.inv.Grant(playerID, itemID, 1)
		}
		return Entry{}, err
	}
	return Entry{Slot: template.Slot, ItemID: itemID, TemplateID: s.itemTemplates[itemID]}, nil
}

// Replace 把指定槽位中的旧装备替换成一件新装备。
// 替换流程会先返还旧装备，再尝试穿上新装备；如果新装备穿戴失败，会把旧装备恢复回槽位。
func (s *Service) Replace(playerID, slot, itemID string) (Entry, error) {
	if playerID == "" || slot == "" || itemID == "" {
		return Entry{}, ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Entry{}, err
	}
	playerSlots := s.ensureSlotsLocked(playerID)
	oldItemID := playerSlots[slot]
	if oldItemID == "" {
		return Entry{}, ErrSlotEmpty
	}
	if template, ok := s.itemTemplateLocked(itemID); ok && template.Slot != "" && template.Slot != slot {
		return Entry{}, ErrInvalidSlot
	}

	delete(playerSlots, slot)
	if s.inv != nil {
		if err := s.inv.Grant(playerID, oldItemID, 1); err != nil {
			playerSlots[slot] = oldItemID
			return Entry{}, err
		}
	}
	if err := s.equipLocked(playerID, slot, itemID); err != nil {
		if s.inv != nil {
			_ = s.inv.Consume(playerID, oldItemID, 1)
		}
		playerSlots[slot] = oldItemID
		return Entry{}, err
	}
	if err := s.saveLocked(playerID); err != nil {
		// 保存失败时把槽位恢复到旧装备，并反向搬运背包物品，保持装备与背包总资产一致。
		playerSlots[slot] = oldItemID
		if s.inv != nil {
			_ = s.inv.Grant(playerID, itemID, 1)
			_ = s.inv.Consume(playerID, oldItemID, 1)
		}
		return Entry{}, err
	}
	return Entry{Slot: slot, ItemID: oldItemID, TemplateID: s.itemTemplates[oldItemID]}, nil
}

// Unequip 把指定槽位中的装备卸下并返还背包。
func (s *Service) Unequip(playerID, slot string) (Entry, error) {
	if playerID == "" || slot == "" {
		return Entry{}, ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return Entry{}, err
	}
	playerSlots := s.ensureSlotsLocked(playerID)
	itemID := playerSlots[slot]
	if itemID == "" {
		return Entry{}, ErrSlotEmpty
	}
	delete(playerSlots, slot)
	if s.inv != nil {
		if err := s.inv.Grant(playerID, itemID, 1); err != nil {
			playerSlots[slot] = itemID
			return Entry{}, err
		}
	}
	if err := s.saveLocked(playerID); err != nil {
		// 保存失败时收回已退回背包的装备并恢复槽位，避免同一件装备同时出现在两处。
		if s.inv != nil {
			_ = s.inv.Consume(playerID, itemID, 1)
		}
		playerSlots[slot] = itemID
		return Entry{}, err
	}
	return Entry{Slot: slot, ItemID: itemID}, nil
}

// Slot 返回指定槽位的装备状态。
func (s *Service) Slot(playerID, slot string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	itemID := s.slots[playerID][slot]
	if itemID == "" {
		return Entry{}, false
	}
	return Entry{Slot: slot, ItemID: itemID, TemplateID: s.itemTemplates[itemID]}, true
}

// Snapshot 返回玩家装备栏快照。
func (s *Service) Snapshot(playerID string) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return s.snapshotLocked(playerID)
}

// RestoreSnapshot 用玩家整体快照覆盖装备栏，并把同一份状态写回服务级仓储。
// 登录恢复以玩家整体快照为权威来源；写入时以仓储当前版本为基线，
// 若在此期间有其他写入方先提交，这里会返回版本冲突而不是静默覆盖。
func (s *Service) RestoreSnapshot(playerID string, entries []Entry) error {
	if playerID == "" {
		return ErrInvalidSlot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	playerSlots := map[string]string{}
	for _, entry := range entries {
		if entry.Slot == "" || entry.ItemID == "" {
			continue
		}
		playerSlots[entry.Slot] = entry.ItemID
	}
	s.slots[playerID] = playerSlots
	s.loaded[playerID] = true

	if s.repo == nil {
		s.versions[playerID] = 0
		return nil
	}
	_, version, err := s.repo.SnapshotVersion(playerID)
	if err != nil {
		return err
	}
	s.versions[playerID] = version
	return s.saveLocked(playerID)
}

// ModifierTotal 返回玩家当前已穿戴装备对指定属性提供的总修正值。
func (s *Service) ModifierTotal(playerID, statID string) int {
	if playerID == "" || statID == "" {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	total := 0
	for _, itemID := range s.slots[playerID] {
		if itemID == "" {
			continue
		}
		total += s.itemStats[itemID][statID]
		if templateID := s.itemTemplates[itemID]; templateID != "" {
			total += s.templates[templateID].Modifiers[statID]
		}
	}
	return total
}

// snapshotLocked 按槽位排序生成当前装备栏快照。
func (s *Service) snapshotLocked(playerID string) []Entry {
	playerSlots := s.slots[playerID]
	entries := make([]Entry, 0, len(playerSlots))
	for slot, itemID := range playerSlots {
		if itemID == "" {
			continue
		}
		entries = append(entries, Entry{
			Slot:       slot,
			ItemID:     itemID,
			TemplateID: s.itemTemplates[itemID],
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Slot < entries[j].Slot
	})
	return entries
}

// ensureLoadedLocked 确保玩家装备栏已经从仓储加载过，并记录当前版本基线。
// 只有显式注入仓储时才读取；读取失败直接返回，避免把加载失败当成“空装备栏”。
func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.loaded[playerID] = true
		s.versions[playerID] = 0
		return nil
	}
	entries, version, err := s.repo.SnapshotVersion(playerID)
	if err != nil {
		return err
	}
	playerSlots := s.ensureSlotsLocked(playerID)
	for _, entry := range entries {
		if entry.Slot == "" || entry.ItemID == "" {
			continue
		}
		playerSlots[entry.Slot] = entry.ItemID
	}
	s.versions[playerID] = version
	s.loaded[playerID] = true
	return nil
}

// saveLocked 把玩家当前装备栏按版本前置条件写回仓储。
// 版本冲突会原样返回给调用方，由上层回滚槽位与背包搬运后决定是否重新加载。
func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	nextVersion, err := s.repo.SaveSnapshotVersioned(playerID, s.snapshotLocked(playerID), s.versions[playerID])
	if err != nil {
		return err
	}
	s.versions[playerID] = nextVersion
	return nil
}

func (s *Service) itemTemplateLocked(itemID string) (Template, bool) {
	templateID := s.itemTemplates[itemID]
	if templateID == "" {
		return Template{}, false
	}
	template, ok := s.templates[templateID]
	return template, ok
}

func (s *Service) equipLocked(playerID, slot, itemID string) error {
	playerSlots := s.ensureSlotsLocked(playerID)
	if playerSlots[slot] != "" {
		return ErrSlotOccupied
	}
	if template, ok := s.itemTemplateLocked(itemID); ok && template.Slot != "" && template.Slot != slot {
		return ErrInvalidSlot
	}
	if s.inv != nil {
		if err := s.inv.Consume(playerID, itemID, 1); err != nil {
			return err
		}
	}
	playerSlots[slot] = itemID
	return nil
}

func (s *Service) ensureSlotsLocked(playerID string) map[string]string {
	playerSlots, ok := s.slots[playerID]
	if !ok {
		playerSlots = map[string]string{}
		s.slots[playerID] = playerSlots
	}
	return playerSlots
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
