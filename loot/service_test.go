package loot_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/loot"
)

func TestServiceRollsTableAndGrantsReward(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(15))

	if err := svc.Register(loot.Table{
		ID: "slime-basic",
		Entries: []loot.Entry{
			{
				Weight: 10,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 5}},
				},
			},
			{
				Weight: 20,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 12}},
					Items:      []inventory.ItemStack{{ItemID: "slime-gel", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	reward, err := svc.Grant("hero-1", "slime-basic")
	if err != nil {
		t.Fatalf("grant loot: %v", err)
	}
	if len(reward.Currencies) != 1 || reward.Currencies[0].Amount != 12 {
		t.Fatalf("expected second reward currencies, got %+v", reward)
	}
	if eco.Balance("hero-1", "gold") != 12 {
		t.Fatalf("expected gold balance 12, got %d", eco.Balance("hero-1", "gold"))
	}
	if inv.Count("hero-1", "slime-gel") != 1 {
		t.Fatalf("expected slime-gel count 1, got %d", inv.Count("hero-1", "slime-gel"))
	}
}

func TestServiceRollWithContextFiltersEntries(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "boss-context",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "normal-chest", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					SourceTypes: []string{"monster"},
				},
			},
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "boss-relic", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					SourceTypes: []string{"boss"},
					Tags: map[string]string{
						"difficulty": "heroic",
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	rewards, err := svc.RollWithContext("boss-context", loot.Context{
		SourceType: "boss",
		Tags: map[string]string{
			"difficulty": "heroic",
		},
	})
	if err != nil {
		t.Fatalf("roll with context: %v", err)
	}
	if len(rewards) != 1 {
		t.Fatalf("expected exactly one reward, got %d", len(rewards))
	}
	if len(rewards[0].Items) != 1 || rewards[0].Items[0].ItemID != "boss-relic" {
		t.Fatalf("expected boss-relic reward, got %+v", rewards[0])
	}
}

func TestServiceGrantWithContextSupportsMultipleRolls(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "multi-roll",
		Rolls: 3,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 2}},
					Items:      []inventory.ItemStack{{ItemID: "wolf-fang", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	rewards, err := svc.GrantWithContext("hero-2", "multi-roll", loot.Context{
		SourceType: "monster",
	})
	if err != nil {
		t.Fatalf("grant with context: %v", err)
	}
	if len(rewards) != 3 {
		t.Fatalf("expected 3 rolled rewards, got %d", len(rewards))
	}
	if eco.Balance("hero-2", "gold") != 6 {
		t.Fatalf("expected gold balance 6, got %d", eco.Balance("hero-2", "gold"))
	}
	if inv.Count("hero-2", "wolf-fang") != 3 {
		t.Fatalf("expected wolf-fang count 3, got %d", inv.Count("hero-2", "wolf-fang"))
	}
}

func TestServiceResolveAllocationsSupportsOwnerOnlyAndRoundRobinParty(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "party-boss",
		Rolls: 3,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "party-token", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	ownerAllocations, err := svc.ResolveAllocations("party-boss", loot.Context{
		OwnerPlayerID:  "hero-owner",
		AllocationMode: loot.AllocationModeOwnerOnly,
		PickupRule:     loot.PickupRuleOwnerOnly,
	})
	if err != nil {
		t.Fatalf("resolve owner allocations: %v", err)
	}
	if len(ownerAllocations) != 3 {
		t.Fatalf("expected 3 owner allocations, got %d", len(ownerAllocations))
	}
	for _, allocation := range ownerAllocations {
		if allocation.PlayerID != "hero-owner" {
			t.Fatalf("expected owner allocation to hero-owner, got %+v", allocation)
		}
		if allocation.PickupRule != loot.PickupRuleOwnerOnly {
			t.Fatalf("expected owner-only pickup rule, got %+v", allocation)
		}
	}

	partyAllocations, err := svc.ResolveAllocations("party-boss", loot.Context{
		EligiblePlayerIDs: []string{"p1", "p2"},
		AllocationMode:    loot.AllocationModeRoundRobinParty,
		PickupRule:        loot.PickupRuleBound,
	})
	if err != nil {
		t.Fatalf("resolve party allocations: %v", err)
	}
	if len(partyAllocations) != 3 {
		t.Fatalf("expected 3 party allocations, got %d", len(partyAllocations))
	}
	if partyAllocations[0].PlayerID != "p1" || partyAllocations[1].PlayerID != "p2" || partyAllocations[2].PlayerID != "p1" {
		t.Fatalf("expected round-robin p1,p2,p1, got %+v", partyAllocations)
	}
}

func TestServiceGrantResolvedAllocationsSkipsFreePickupRewards(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "field-drop",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "open-drop", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	allocations, err := svc.GrantResolvedAllocations("field-drop", loot.Context{
		AllocationMode: loot.AllocationModeFree,
		PickupRule:     loot.PickupRuleFree,
	})
	if err != nil {
		t.Fatalf("grant resolved allocations: %v", err)
	}
	if len(allocations) != 1 {
		t.Fatalf("expected 1 free allocation, got %d", len(allocations))
	}
	if allocations[0].PlayerID != "" {
		t.Fatalf("expected free pickup allocation with empty owner, got %+v", allocations[0])
	}
	if inv.Count("anyone", "open-drop") != 0 {
		t.Fatalf("expected free pickup reward not to be granted immediately")
	}
}

func TestServiceRollWithContextAppliesFirstClearBonusOnlyOnce(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "first-clear-stage",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
				},
			},
		},
		Rules: []loot.Rule{
			{
				Type: loot.RuleTypeFirstClearBonus,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "first-clear-medal", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	firstRewards, err := svc.RollWithContext("first-clear-stage", loot.Context{
		OwnerPlayerID: "hero-3",
		FirstClear:    true,
	})
	if err != nil {
		t.Fatalf("roll first clear: %v", err)
	}
	if len(firstRewards) != 2 {
		t.Fatalf("expected base reward + first clear bonus, got %d", len(firstRewards))
	}

	normalRewards, err := svc.RollWithContext("first-clear-stage", loot.Context{
		OwnerPlayerID: "hero-3",
		FirstClear:    false,
	})
	if err != nil {
		t.Fatalf("roll normal clear: %v", err)
	}
	if len(normalRewards) != 1 {
		t.Fatalf("expected only base reward after first clear, got %d", len(normalRewards))
	}
	if len(normalRewards[0].Items) != 0 {
		t.Fatalf("expected no first clear medal in normal reward, got %+v", normalRewards[0])
	}
}

func TestServiceRollWithContextAppliesStageThresholdBonus(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "stage-threshold",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "boss-core", Quantity: 1}},
				},
			},
		},
		Rules: []loot.Rule{
			{
				Type:         loot.RuleTypeStageThresholdBonus,
				StageAtLeast: 3,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gem", Amount: 5}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	lowStageRewards, err := svc.RollWithContext("stage-threshold", loot.Context{
		Stage: 2,
	})
	if err != nil {
		t.Fatalf("roll low stage: %v", err)
	}
	if len(lowStageRewards) != 1 {
		t.Fatalf("expected only base reward under threshold, got %d", len(lowStageRewards))
	}

	highStageRewards, err := svc.RollWithContext("stage-threshold", loot.Context{
		Stage: 4,
	})
	if err != nil {
		t.Fatalf("roll high stage: %v", err)
	}
	if len(highStageRewards) != 2 {
		t.Fatalf("expected base reward + stage bonus, got %d", len(highStageRewards))
	}
	if len(highStageRewards[1].Currencies) != 1 || highStageRewards[1].Currencies[0].CurrencyID != "gem" {
		t.Fatalf("expected stage bonus gems, got %+v", highStageRewards[1])
	}
}

func TestServiceRollWithContextFiltersEntriesBySourceIDStageAndFirstClear(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "source-detail",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "boss-common", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					SourceTypes: []string{"boss"},
					SourceIDs:   []string{"dragon-2"},
				},
			},
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "dragon-heroic-cache", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					SourceTypes:    []string{"boss"},
					SourceIDs:      []string{"dragon-1"},
					MinStage:       3,
					FirstClearOnly: true,
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	normalRewards, err := svc.RollWithContext("source-detail", loot.Context{
		SourceType: "boss",
		SourceID:   "dragon-2",
		Stage:      2,
		FirstClear: false,
	})
	if err != nil {
		t.Fatalf("roll normal source detail: %v", err)
	}
	if len(normalRewards) != 1 || len(normalRewards[0].Items) != 1 || normalRewards[0].Items[0].ItemID != "boss-common" {
		t.Fatalf("expected only common boss reward, got %+v", normalRewards)
	}

	heroicRewards, err := svc.RollWithContext("source-detail", loot.Context{
		SourceType: "boss",
		SourceID:   "dragon-1",
		Stage:      3,
		FirstClear: true,
	})
	if err != nil {
		t.Fatalf("roll heroic source detail: %v", err)
	}
	if len(heroicRewards) != 1 || len(heroicRewards[0].Items) != 1 || heroicRewards[0].Items[0].ItemID != "dragon-heroic-cache" {
		t.Fatalf("expected dragon heroic cache reward, got %+v", heroicRewards)
	}
}

func TestServiceRollWithContextSupportsExtraRollsFromContext(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "context-extra-rolls",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 3}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	rewards, err := svc.RollWithContext("context-extra-rolls", loot.Context{
		SourceType: "boss",
		ExtraRolls: 2,
	})
	if err != nil {
		t.Fatalf("roll with extra rolls: %v", err)
	}
	if len(rewards) != 3 {
		t.Fatalf("expected base roll + 2 extra rolls, got %d", len(rewards))
	}
	for _, reward := range rewards {
		if len(reward.Currencies) != 1 || reward.Currencies[0].Amount != 3 {
			t.Fatalf("expected each reward to keep original amount, got %+v", reward)
		}
	}
}

func TestServiceRollWithContextFiltersEntriesByCombatContextAndTags(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(1))

	if err := svc.Register(loot.Table{
		ID:    "combat-context-filter",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "normal-cache", Quantity: 1}},
				},
			},
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "critical-raid-cache", Quantity: 1}},
				},
				Conditions: loot.Conditions{
					CombatContexts:     []string{"boss_raid"},
					RequiredCombatTags: []string{"critical", "executed"},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	raidRewards, err := svc.RollWithContext("combat-context-filter", loot.Context{
		CombatContext: "boss_raid",
		CombatTags:    []string{"critical", "executed"},
	})
	if err != nil {
		t.Fatalf("roll combat context reward: %v", err)
	}
	if len(raidRewards) != 1 || len(raidRewards[0].Items) != 1 || raidRewards[0].Items[0].ItemID != "critical-raid-cache" {
		t.Fatalf("expected critical raid cache reward, got %+v", raidRewards)
	}

	normalRewards, err := svc.RollWithContext("combat-context-filter", loot.Context{
		CombatContext: "boss_raid",
		CombatTags:    []string{"critical"},
	})
	if err != nil {
		t.Fatalf("roll fallback combat reward: %v", err)
	}
	if len(normalRewards) != 1 || len(normalRewards[0].Items) != 1 || normalRewards[0].Items[0].ItemID != "normal-cache" {
		t.Fatalf("expected fallback reward without full combat tags, got %+v", normalRewards)
	}
}

func TestServiceResolveAllocationsSupportsPriorityListAndEligiblePickup(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "priority-party",
		Rolls: 3,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Items: []inventory.ItemStack{{ItemID: "raid-token", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	allocations, err := svc.ResolveAllocations("priority-party", loot.Context{
		EligiblePlayerIDs: []string{"tank", "healer", "dps"},
		PriorityPlayerIDs: []string{"healer", "tank"},
		AllocationMode:    loot.AllocationModePriorityList,
		PickupRule:        loot.PickupRuleEligibleOnly,
	})
	if err != nil {
		t.Fatalf("resolve priority allocations: %v", err)
	}
	if len(allocations) != 3 {
		t.Fatalf("expected 3 allocations, got %d", len(allocations))
	}
	if allocations[0].PlayerID != "healer" || allocations[1].PlayerID != "tank" || allocations[2].PlayerID != "dps" {
		t.Fatalf("expected priority order healer,tank,dps, got %+v", allocations)
	}
	for _, allocation := range allocations {
		if allocation.PickupRule != loot.PickupRuleEligibleOnly {
			t.Fatalf("expected eligible-only pickup rule, got %+v", allocation)
		}
		if len(allocation.EligiblePlayerIDs) != 3 {
			t.Fatalf("expected eligible pickup pool to be preserved, got %+v", allocation)
		}
	}
}

func TestServiceGrantResolvedAllocationsOnlyGrantsBoundRewards(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	svc := loot.New(eco, loot.FixedPicker(0))

	if err := svc.Register(loot.Table{
		ID:    "pickup-vs-bound",
		Rolls: 1,
		Entries: []loot.Entry{
			{
				Weight: 1,
				Reward: economy.Reward{
					Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 9}},
					Items:      []inventory.ItemStack{{ItemID: "boss-cache", Quantity: 1}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("register table: %v", err)
	}

	ownerOnlyAllocations, err := svc.GrantResolvedAllocations("pickup-vs-bound", loot.Context{
		OwnerPlayerID:  "hero-owner",
		AllocationMode: loot.AllocationModeOwnerOnly,
		PickupRule:     loot.PickupRuleOwnerOnly,
	})
	if err != nil {
		t.Fatalf("grant owner-only allocations: %v", err)
	}
	if len(ownerOnlyAllocations) != 1 || ownerOnlyAllocations[0].PlayerID != "hero-owner" {
		t.Fatalf("expected owner-only allocation metadata, got %+v", ownerOnlyAllocations)
	}
	if eco.Balance("hero-owner", "gold") != 0 || inv.Count("hero-owner", "boss-cache") != 0 {
		t.Fatalf("expected owner-only pickup reward not to be granted immediately")
	}

	boundAllocations, err := svc.GrantResolvedAllocations("pickup-vs-bound", loot.Context{
		OwnerPlayerID:  "hero-bound",
		AllocationMode: loot.AllocationModeOwnerOnly,
		PickupRule:     loot.PickupRuleBound,
	})
	if err != nil {
		t.Fatalf("grant bound allocations: %v", err)
	}
	if len(boundAllocations) != 1 || boundAllocations[0].PlayerID != "hero-bound" {
		t.Fatalf("expected bound allocation metadata, got %+v", boundAllocations)
	}
	if eco.Balance("hero-bound", "gold") != 9 || inv.Count("hero-bound", "boss-cache") != 1 {
		t.Fatalf("expected bound reward to be granted immediately")
	}
}
