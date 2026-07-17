package economy_test

import (
	"errors"
	"testing"

	"github.com/QTTQ/nano-master/economy"
	"github.com/QTTQ/nano-master/inventory"
)

type flakyEconomyRepository struct{ calls int }

func (r *flakyEconomyRepository) Snapshot(string) (map[string]int, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary load failure")
	}
	return map[string]int{"gold": 7}, nil
}

func (*flakyEconomyRepository) SaveSnapshot(string, map[string]int) error { return nil }

func TestServiceRetriesRepositoryLoadAfterFailure(t *testing.T) {
	repo := &flakyEconomyRepository{}
	svc := economy.NewWithRepository(nil, repo)
	if snapshot := svc.Snapshot("hero-retry"); len(snapshot) != 0 {
		t.Fatalf("failed load exposed snapshot: %+v", snapshot)
	}
	if snapshot := svc.Snapshot("hero-retry"); snapshot["gold"] != 7 {
		t.Fatalf("repository load was not retried: %+v", snapshot)
	}
}

func TestServiceGrantCurrencyApplyRewardAndSnapshot(t *testing.T) {
	inv := inventory.New()
	svc := economy.New(inv)

	if err := svc.GrantCurrency("hero-1", "gold", 100); err != nil {
		t.Fatalf("grant currency: %v", err)
	}
	if err := svc.ApplyReward("hero-1", economy.Reward{
		Currencies: []economy.Currency{
			{CurrencyID: "gold", Amount: 25},
			{CurrencyID: "gem", Amount: 3},
		},
		Items: []inventory.ItemStack{
			{ItemID: "potion", Quantity: 2},
		},
	}); err != nil {
		t.Fatalf("apply reward: %v", err)
	}

	if balance := svc.Balance("hero-1", "gold"); balance != 125 {
		t.Fatalf("expected gold 125, got %d", balance)
	}
	if balance := svc.Balance("hero-1", "gem"); balance != 3 {
		t.Fatalf("expected gem 3, got %d", balance)
	}

	snapshot := svc.Snapshot("hero-1")
	if snapshot["gold"] != 125 || snapshot["gem"] != 3 {
		t.Fatalf("unexpected wallet snapshot: %+v", snapshot)
	}
	if count := inv.Count("hero-1", "potion"); count != 2 {
		t.Fatalf("expected potion count 2, got %d", count)
	}
}

func TestServiceCanFreezeReleaseAndConsumeFrozenCurrency(t *testing.T) {
	inv := inventory.New()
	svc := economy.New(inv)
	if err := svc.GrantCurrency("hero-freeze", "gold", 50); err != nil {
		t.Fatalf("grant gold: %v", err)
	}

	if err := svc.FreezeCurrency("hero-freeze", "gold", 20); err != nil {
		t.Fatalf("freeze gold: %v", err)
	}
	if got := svc.Balance("hero-freeze", "gold"); got != 30 {
		t.Fatalf("expected available gold 30 after freeze, got %d", got)
	}
	if got := svc.FrozenBalance("hero-freeze", "gold"); got != 20 {
		t.Fatalf("expected frozen gold 20, got %d", got)
	}

	if err := svc.ReleaseFrozenCurrency("hero-freeze", "gold", 5); err != nil {
		t.Fatalf("release frozen gold: %v", err)
	}
	if got := svc.Balance("hero-freeze", "gold"); got != 35 {
		t.Fatalf("expected available gold 35 after release, got %d", got)
	}
	if got := svc.FrozenBalance("hero-freeze", "gold"); got != 15 {
		t.Fatalf("expected frozen gold 15 after release, got %d", got)
	}

	if err := svc.ConsumeFrozenCurrency("hero-freeze", "gold", 15); err != nil {
		t.Fatalf("consume frozen gold: %v", err)
	}
	if got := svc.Balance("hero-freeze", "gold"); got != 35 {
		t.Fatalf("expected available gold 35 after consume frozen, got %d", got)
	}
	if got := svc.FrozenBalance("hero-freeze", "gold"); got != 0 {
		t.Fatalf("expected frozen gold 0 after consume, got %d", got)
	}
}
