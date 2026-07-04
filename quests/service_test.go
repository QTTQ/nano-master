package quests_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/quests"
)

func TestServiceAcceptAdvanceAndSnapshotQuests(t *testing.T) {
	svc := quests.New()

	if err := svc.Accept("hero-1", "main-001", 3); err != nil {
		t.Fatalf("accept quest: %v", err)
	}
	entry, err := svc.Advance("hero-1", "main-001", 2)
	if err != nil {
		t.Fatalf("advance quest first: %v", err)
	}
	if entry.Progress != 2 || entry.Status != quests.StatusAccepted {
		t.Fatalf("expected accepted progress 2, got %+v", entry)
	}

	entry, err = svc.Advance("hero-1", "main-001", 1)
	if err != nil {
		t.Fatalf("advance quest second: %v", err)
	}
	if entry.Progress != 3 || entry.Status != quests.StatusCompleted {
		t.Fatalf("expected completed progress 3, got %+v", entry)
	}

	snapshot := svc.Snapshot("hero-1")
	if snapshot["main-001"].Status != quests.StatusCompleted {
		t.Fatalf("expected completed quest in snapshot, got %+v", snapshot["main-001"])
	}
}
