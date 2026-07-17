package quests_test

import (
	"errors"
	"testing"

	"github.com/QTTQ/nano-master/quests"
)

type flakyQuestRepository struct{ calls int }

func (r *flakyQuestRepository) Snapshot(string) (map[string]quests.Entry, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary load failure")
	}
	return map[string]quests.Entry{"quest-1": {QuestID: "quest-1", Status: quests.StatusAccepted, Target: 1}}, nil
}

func (*flakyQuestRepository) SaveSnapshot(string, map[string]quests.Entry) error { return nil }

func TestServiceRetriesRepositoryLoadAfterFailure(t *testing.T) {
	repo := &flakyQuestRepository{}
	svc := quests.NewWithRepository(repo)
	if snapshot := svc.Snapshot("hero-retry"); len(snapshot) != 0 {
		t.Fatalf("failed load exposed snapshot: %+v", snapshot)
	}
	if snapshot := svc.Snapshot("hero-retry"); snapshot["quest-1"].QuestID != "quest-1" {
		t.Fatalf("repository load was not retried: %+v", snapshot)
	}
}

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
