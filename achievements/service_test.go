package achievements_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/achievements"
)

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
