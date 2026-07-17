package stats_test

import (
	"errors"
	"testing"

	"github.com/QTTQ/nano-master/stats"
)

type flakyStatsRepository struct{ calls int }

func (r *flakyStatsRepository) Snapshot(string) (map[string]stats.Value, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary load failure")
	}
	return map[string]stats.Value{"hp": {Base: 100, Current: 80}}, nil
}

func (*flakyStatsRepository) SaveSnapshot(string, map[string]stats.Value) error { return nil }

func TestServiceRetriesRepositoryLoadAfterFailure(t *testing.T) {
	repo := &flakyStatsRepository{}
	svc := stats.NewWithRepository(repo)
	if snapshot := svc.Snapshot("hero-retry"); len(snapshot) != 0 {
		t.Fatalf("failed load exposed snapshot: %+v", snapshot)
	}
	if snapshot := svc.Snapshot("hero-retry"); snapshot["hp"].Current != 80 {
		t.Fatalf("repository load was not retried: %+v", snapshot)
	}
}

func TestServiceSetAdjustAndSnapshot(t *testing.T) {
	svc := stats.New()

	if err := svc.Set("hero-1", "hp", stats.Value{Base: 100, Current: 100}); err != nil {
		t.Fatalf("set hp: %v", err)
	}
	if err := svc.Set("hero-1", "attack", stats.Value{Base: 12, Current: 12}); err != nil {
		t.Fatalf("set attack: %v", err)
	}

	hp, ok := svc.Get("hero-1", "hp")
	if !ok || hp.Base != 100 || hp.Current != 100 {
		t.Fatalf("expected hp base/current 100, got %+v ok=%v", hp, ok)
	}

	hp, err := svc.Adjust("hero-1", "hp", 0, -15)
	if err != nil {
		t.Fatalf("adjust hp: %v", err)
	}
	if hp.Base != 100 || hp.Current != 85 {
		t.Fatalf("expected hp base=100 current=85, got %+v", hp)
	}

	attack, err := svc.Adjust("hero-1", "attack", 3, 3)
	if err != nil {
		t.Fatalf("adjust attack: %v", err)
	}
	if attack.Base != 15 || attack.Current != 15 {
		t.Fatalf("expected attack base=current=15, got %+v", attack)
	}

	snapshot := svc.Snapshot("hero-1")
	if len(snapshot) != 2 {
		t.Fatalf("expected two stats in snapshot, got %d", len(snapshot))
	}
	if snapshot["hp"].Current != 85 || snapshot["attack"].Base != 15 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
}
