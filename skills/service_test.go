package skills_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/skills"
)

func TestServiceLearnEquipUnequipAndSnapshot(t *testing.T) {
	svc := skills.New()

	if err := svc.Learn("hero-1", "fireball", 1); err != nil {
		t.Fatalf("learn fireball: %v", err)
	}
	if err := svc.Learn("hero-1", "dash", 2); err != nil {
		t.Fatalf("learn dash: %v", err)
	}
	if err := svc.Equip("hero-1", 1, "fireball"); err != nil {
		t.Fatalf("equip fireball: %v", err)
	}
	if err := svc.Equip("hero-1", 2, "dash"); err != nil {
		t.Fatalf("equip dash: %v", err)
	}
	if err := svc.Unequip("hero-1", 2); err != nil {
		t.Fatalf("unequip dash: %v", err)
	}

	snapshot := svc.Snapshot("hero-1")
	if len(snapshot.Learned) != 2 {
		t.Fatalf("expected 2 learned skills, got %d", len(snapshot.Learned))
	}
	if snapshot.Hotbar[1] != "fireball" {
		t.Fatalf("expected slot 1 fireball, got %s", snapshot.Hotbar[1])
	}
	if _, ok := snapshot.Hotbar[2]; ok {
		t.Fatalf("expected slot 2 to be unequipped, got %+v", snapshot.Hotbar)
	}
}
