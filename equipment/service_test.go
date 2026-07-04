package equipment_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/equipment"
	"github.com/QTTQ/nano-masterai/inventory"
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
