package achievements_test

import (
	"errors"
	"testing"

	"github.com/QTTQ/nano-master/achievements"
)

type flakyAchievementRepository struct{ calls int }

func (r *flakyAchievementRepository) Snapshot(string) (map[string]achievements.Entry, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary load failure")
	}
	return map[string]achievements.Entry{"kill-1": {AchievementID: "kill-1", Progress: 1, Target: 1}}, nil
}

func (*flakyAchievementRepository) SaveSnapshot(string, map[string]achievements.Entry) error {
	return nil
}

func TestServiceRetriesRepositoryLoadAfterFailure(t *testing.T) {
	repo := &flakyAchievementRepository{}
	svc := achievements.NewWithRepository(repo)
	if snapshot := svc.Snapshot("hero-retry"); len(snapshot) != 0 {
		t.Fatalf("failed load exposed snapshot: %+v", snapshot)
	}
	if snapshot := svc.Snapshot("hero-retry"); snapshot["kill-1"].Progress != 1 {
		t.Fatalf("repository load was not retried: %+v", snapshot)
	}
}

func TestServiceTrackClaimAndSnapshotAchievements(t *testing.T) {
	svc := achievements.New()

	entry, err := svc.Track("hero-1", "kill-100", 40, 100)
	if err != nil {
		t.Fatalf("track achievement first: %v", err)
	}
	if entry.Progress != 40 || !entry.CompletedAt.IsZero() {
		t.Fatalf("expected progress 40 incomplete, got %+v", entry)
	}

	entry, err = svc.Track("hero-1", "kill-100", 60, 100)
	if err != nil {
		t.Fatalf("track achievement second: %v", err)
	}
	if entry.Progress != 100 || entry.CompletedAt.IsZero() {
		t.Fatalf("expected completed achievement, got %+v", entry)
	}

	entry, err = svc.Claim("hero-1", "kill-100")
	if err != nil {
		t.Fatalf("claim achievement: %v", err)
	}
	if entry.ClaimedAt.IsZero() {
		t.Fatalf("expected claimed time, got %+v", entry)
	}

	snapshot := svc.Snapshot("hero-1")
	if snapshot["kill-100"].ClaimedAt.IsZero() {
		t.Fatalf("expected claimed achievement in snapshot, got %+v", snapshot["kill-100"])
	}
}
