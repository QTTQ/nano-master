package equipment_test

import (
	"errors"
	"testing"

	"github.com/QTTQ/nano-master/equipment"
	"github.com/QTTQ/nano-master/inventory"
)

func TestServiceEquipAndUnequipUsesInventory(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-1", "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}

	svc := equipment.New(inv)
	if err := svc.Equip("hero-1", "weapon", "iron-sword"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}

	if got := inv.Count("hero-1", "iron-sword"); got != 0 {
		t.Fatalf("expected inventory sword count 0 after equip, got %d", got)
	}
	slot, ok := svc.Slot("hero-1", "weapon")
	if !ok {
		t.Fatalf("expected weapon slot to be equipped")
	}
	if slot.ItemID != "iron-sword" {
		t.Fatalf("expected equipped item iron-sword, got %s", slot.ItemID)
	}

	removed, err := svc.Unequip("hero-1", "weapon")
	if err != nil {
		t.Fatalf("unequip sword: %v", err)
	}
	if removed.ItemID != "iron-sword" {
		t.Fatalf("expected removed item iron-sword, got %s", removed.ItemID)
	}
	if got := inv.Count("hero-1", "iron-sword"); got != 1 {
		t.Fatalf("expected inventory sword count 1 after unequip, got %d", got)
	}
	if _, ok := svc.Slot("hero-1", "weapon"); ok {
		t.Fatalf("expected empty weapon slot after unequip")
	}
}

func TestServiceModifierTotalIncludesTemplateAndItemModifiers(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-2", "bronze-sword-001", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}

	svc := equipment.New(inv)
	svc.SetTemplate(equipment.Template{
		TemplateID: "bronze-sword",
		Slot:       "weapon",
		Modifiers: map[string]int{
			"attack": 6,
		},
	})
	if err := svc.BindItemTemplate("bronze-sword-001", "bronze-sword"); err != nil {
		t.Fatalf("bind template: %v", err)
	}
	svc.SetItemModifiers("bronze-sword-001", map[string]int{
		"attack": 2,
	})
	if err := svc.Equip("hero-2", "weapon", "bronze-sword-001"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}

	if got := svc.ModifierTotal("hero-2", "attack"); got != 8 {
		t.Fatalf("expected template + item modifiers to total 8 attack, got %d", got)
	}

	slot, ok := svc.Slot("hero-2", "weapon")
	if !ok {
		t.Fatalf("expected equipped weapon slot")
	}
	if slot.TemplateID != "bronze-sword" {
		t.Fatalf("expected slot template bronze-sword, got %s", slot.TemplateID)
	}
}

func TestServiceEquipByItemUsesTemplateSlot(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-3", "leather-armor-001", 1); err != nil {
		t.Fatalf("grant armor: %v", err)
	}

	svc := equipment.New(inv)
	svc.SetTemplate(equipment.Template{
		TemplateID: "leather-armor",
		Slot:       "armor",
	})
	if err := svc.BindItemTemplate("leather-armor-001", "leather-armor"); err != nil {
		t.Fatalf("bind template: %v", err)
	}

	entry, err := svc.EquipByItem("hero-3", "leather-armor-001")
	if err != nil {
		t.Fatalf("equip by item: %v", err)
	}
	if entry.Slot != "armor" || entry.ItemID != "leather-armor-001" {
		t.Fatalf("expected template slot armor entry, got %+v", entry)
	}
	if got := inv.Count("hero-3", "leather-armor-001"); got != 0 {
		t.Fatalf("expected inventory armor count 0 after equip by item, got %d", got)
	}
}

func TestServiceReplaceEquipSwapsOldItemBackToInventory(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-4", "bronze-sword", 1); err != nil {
		t.Fatalf("grant bronze sword: %v", err)
	}
	if err := inv.Grant("hero-4", "silver-sword", 1); err != nil {
		t.Fatalf("grant silver sword: %v", err)
	}

	svc := equipment.New(inv)
	if err := svc.Equip("hero-4", "weapon", "bronze-sword"); err != nil {
		t.Fatalf("equip bronze sword: %v", err)
	}

	replaced, err := svc.Replace("hero-4", "weapon", "silver-sword")
	if err != nil {
		t.Fatalf("replace equip: %v", err)
	}
	if replaced.ItemID != "bronze-sword" || replaced.Slot != "weapon" {
		t.Fatalf("expected bronze sword to be replaced from weapon slot, got %+v", replaced)
	}
	if got := inv.Count("hero-4", "bronze-sword"); got != 1 {
		t.Fatalf("expected old item returned to inventory, got %d", got)
	}
	if got := inv.Count("hero-4", "silver-sword"); got != 0 {
		t.Fatalf("expected new item consumed from inventory, got %d", got)
	}
	slot, ok := svc.Slot("hero-4", "weapon")
	if !ok || slot.ItemID != "silver-sword" {
		t.Fatalf("expected weapon slot to hold silver sword after replace, got %+v ok=%v", slot, ok)
	}
}

// TestServiceLoadsAndPersistsEquipmentThroughRepository 验证装备栏可以显式注入仓储：
// 首次读取会从仓储加载，卸下装备后会把新状态写回仓储。
func TestServiceLoadsAndPersistsEquipmentThroughRepository(t *testing.T) {
	repo := &equipmentStubRepository{
		snapshots: map[string][]equipment.Entry{
			"hero-repo": {{Slot: "weapon", ItemID: "iron-sword"}},
		},
	}
	inv := inventory.New()
	svc := equipment.NewWithRepository(inv, repo)

	slot, ok := svc.Slot("hero-repo", "weapon")
	if !ok || slot.ItemID != "iron-sword" {
		t.Fatalf("expected repository-backed weapon slot, got %+v ok=%v", slot, ok)
	}

	if _, err := svc.Unequip("hero-repo", "weapon"); err != nil {
		t.Fatalf("unequip repository-backed item: %v", err)
	}
	if got := inv.Count("hero-repo", "iron-sword"); got != 1 {
		t.Fatalf("expected unequipped item returned to inventory, got %d", got)
	}
	if saved := repo.saved["hero-repo"]; len(saved) != 0 {
		t.Fatalf("expected repository to persist empty equipment after unequip, got %+v", saved)
	}
}

// TestServiceEquipRollsBackInventoryWhenRepositorySaveFails 验证持久化失败时，
// 已经被消耗的装备会退回背包，避免出现“物品消失但装备栏也没穿上”的中间态。
func TestServiceEquipRollsBackInventoryWhenRepositorySaveFails(t *testing.T) {
	repo := &equipmentStubRepository{saveErr: errors.New("equipment save failed")}
	inv := inventory.New()
	if err := inv.Grant("hero-save-fail", "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}
	svc := equipment.NewWithRepository(inv, repo)

	if err := svc.Equip("hero-save-fail", "weapon", "iron-sword"); err == nil {
		t.Fatal("expected equip to surface repository save error")
	}
	if got := inv.Count("hero-save-fail", "iron-sword"); got != 1 {
		t.Fatalf("expected sword to be rolled back into inventory, got %d", got)
	}
	if _, ok := svc.Slot("hero-save-fail", "weapon"); ok {
		t.Fatal("expected weapon slot to stay empty after failed save")
	}
}

// TestServiceUnequipKeepsSlotWhenRepositorySaveFails 验证卸下装备保存失败时，
// 槽位状态会恢复，背包不会额外获得一次物品。
func TestServiceUnequipKeepsSlotWhenRepositorySaveFails(t *testing.T) {
	repo := &equipmentStubRepository{}
	inv := inventory.New()
	if err := inv.Grant("hero-unequip-fail", "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}
	svc := equipment.NewWithRepository(inv, repo)
	if err := svc.Equip("hero-unequip-fail", "weapon", "iron-sword"); err != nil {
		t.Fatalf("equip sword: %v", err)
	}

	repo.saveErr = errors.New("equipment save failed")
	if _, err := svc.Unequip("hero-unequip-fail", "weapon"); err == nil {
		t.Fatal("expected unequip to surface repository save error")
	}
	if got := inv.Count("hero-unequip-fail", "iron-sword"); got != 0 {
		t.Fatalf("expected inventory to stay empty after rolled-back unequip, got %d", got)
	}
	if _, ok := svc.Slot("hero-unequip-fail", "weapon"); !ok {
		t.Fatal("expected weapon slot to be restored after failed save")
	}
}

// equipmentStubRepository 是装备栏测试用的内存仓储，支持注入保存失败。
type equipmentStubRepository struct {
	snapshots map[string][]equipment.Entry
	saved     map[string][]equipment.Entry
	saveErr   error
}

// Snapshot 返回指定玩家的装备栏快照。
func (r *equipmentStubRepository) Snapshot(playerID string) ([]equipment.Entry, error) {
	return cloneEquipmentEntries(r.snapshots[playerID]), nil
}

// SaveSnapshot 保存指定玩家的装备栏快照。
func (r *equipmentStubRepository) SaveSnapshot(playerID string, entries []equipment.Entry) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	if r.saved == nil {
		r.saved = map[string][]equipment.Entry{}
	}
	snapshot := cloneEquipmentEntries(entries)
	r.saved[playerID] = snapshot
	if r.snapshots == nil {
		r.snapshots = map[string][]equipment.Entry{}
	}
	r.snapshots[playerID] = snapshot
	return nil
}

func cloneEquipmentEntries(source []equipment.Entry) []equipment.Entry {
	if len(source) == 0 {
		return nil
	}
	out := make([]equipment.Entry, len(source))
	copy(out, source)
	return out
}
