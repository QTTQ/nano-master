package buffs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/buffs"
)

type flakyBuffRepository struct{ calls int }

func (r *flakyBuffRepository) Snapshot(string) (map[string]buffs.Entry, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary load failure")
	}
	return map[string]buffs.Entry{"haste": {BuffID: "haste", Stacks: 2}}, nil
}

func (*flakyBuffRepository) SaveSnapshot(string, map[string]buffs.Entry) error { return nil }

func TestServiceRetriesRepositoryLoadAfterFailure(t *testing.T) {
	repo := &flakyBuffRepository{}
	svc := buffs.NewWithRepository(repo)
	if snapshot := svc.Snapshot("hero-retry"); len(snapshot) != 0 {
		t.Fatalf("failed load exposed snapshot: %+v", snapshot)
	}
	if snapshot := svc.Snapshot("hero-retry"); snapshot["haste"].Stacks != 2 {
		t.Fatalf("repository load was not retried: %+v", snapshot)
	}
}

func TestServiceAddRemoveAndSnapshotBuffs(t *testing.T) {
	svc := buffs.New()

	haste := buffs.Entry{
		BuffID:    "haste",
		SourceID:  "skill-haste",
		Stacks:    2,
		ExpiresAt: time.Now().Add(30 * time.Second),
	}
	if err := svc.Add("hero-1", haste); err != nil {
		t.Fatalf("add haste: %v", err)
	}
	if err := svc.Add("hero-1", buffs.Entry{BuffID: "shield", Stacks: 1}); err != nil {
		t.Fatalf("add shield: %v", err)
	}
	if err := svc.Remove("hero-1", "shield"); err != nil {
		t.Fatalf("remove shield: %v", err)
	}

	snapshot := svc.Snapshot("hero-1")
	if len(snapshot) != 1 {
		t.Fatalf("expected one buff after remove, got %d", len(snapshot))
	}
	if snapshot["haste"].Stacks != 2 || snapshot["haste"].SourceID != "skill-haste" {
		t.Fatalf("unexpected haste buff: %+v", snapshot["haste"])
	}
	if _, ok := snapshot["shield"]; ok {
		t.Fatalf("expected shield to be removed, got %+v", snapshot)
	}
}

func TestServiceDispelOnlyRemovesMatchingDispellableBuffs(t *testing.T) {
	svc := buffs.New()

	if err := svc.Add("hero-1", buffs.Entry{
		BuffID:      "stun-a",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlStun,
		Dispellable: true,
	}); err != nil {
		t.Fatalf("add stun: %v", err)
	}
	if err := svc.Add("hero-1", buffs.Entry{
		BuffID:      "poison-a",
		Category:    buffs.CategoryDebuff,
		Dispellable: true,
	}); err != nil {
		t.Fatalf("add poison: %v", err)
	}
	if err := svc.Add("hero-1", buffs.Entry{
		BuffID:      "boss-aura",
		Category:    buffs.CategoryControl,
		Control:     buffs.ControlStun,
		Dispellable: false,
		Exclusive:   "boss-control",
	}); err != nil {
		t.Fatalf("add boss aura: %v", err)
	}

	removed, err := svc.Dispel("hero-1", buffs.DispelFilter{
		Category:        buffs.CategoryControl,
		OnlyDispellable: true,
	})
	if err != nil {
		t.Fatalf("dispel control buffs: %v", err)
	}
	if len(removed) != 1 || removed[0].BuffID != "stun-a" {
		t.Fatalf("expected only stun-a to be dispelled, got %+v", removed)
	}

	snapshot := svc.Snapshot("hero-1")
	if _, ok := snapshot["stun-a"]; ok {
		t.Fatalf("expected stun-a to be removed")
	}
	if _, ok := snapshot["poison-a"]; !ok {
		t.Fatalf("expected poison-a to remain")
	}
	if _, ok := snapshot["boss-aura"]; !ok {
		t.Fatalf("expected boss-aura to remain")
	}
}

func TestServiceControlPriorityOnlyAllowsHigherPriorityReplacement(t *testing.T) {
	svc := buffs.New()

	if err := svc.Add("hero-1", buffs.Entry{
		BuffID:   "stun-elite",
		Category: buffs.CategoryControl,
		Control:  buffs.ControlStun,
		Priority: 20,
	}); err != nil {
		t.Fatalf("add elite stun: %v", err)
	}
	if err := svc.Add("hero-1", buffs.Entry{
		BuffID:   "stun-weak",
		Category: buffs.CategoryControl,
		Control:  buffs.ControlStun,
		Priority: 10,
	}); err != nil {
		t.Fatalf("add weak stun: %v", err)
	}

	snapshot := svc.Snapshot("hero-1")
	if len(snapshot) != 1 {
		t.Fatalf("expected only one stun in exclusive control group, got %d", len(snapshot))
	}
	if _, ok := snapshot["stun-elite"]; !ok {
		t.Fatalf("expected higher priority stun to remain, got %+v", snapshot)
	}
	if _, ok := snapshot["stun-weak"]; ok {
		t.Fatalf("expected lower priority stun not to replace elite stun")
	}

	if err := svc.Add("hero-1", buffs.Entry{
		BuffID:   "stun-boss",
		Category: buffs.CategoryControl,
		Control:  buffs.ControlStun,
		Priority: 30,
	}); err != nil {
		t.Fatalf("add boss stun: %v", err)
	}

	snapshot = svc.Snapshot("hero-1")
	if len(snapshot) != 1 {
		t.Fatalf("expected only one stun after higher priority replace, got %d", len(snapshot))
	}
	if _, ok := snapshot["stun-boss"]; !ok {
		t.Fatalf("expected highest priority stun to replace previous one, got %+v", snapshot)
	}
	if _, ok := snapshot["stun-elite"]; ok {
		t.Fatalf("expected previous stun to be replaced")
	}
}
