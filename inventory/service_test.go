package inventory_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/inventory"
)

type inventoryStubRepository struct {
	snapshots map[string][]inventory.ItemStack
	saved     map[string][]inventory.ItemStack
}

type inventoryVersionedStubRepository struct {
	snapshot       []inventory.ItemStack
	version        uint64
	savedSnapshot  []inventory.ItemStack
	lastExpected   uint64
	conflictOnSave bool
}

func (r *inventoryStubRepository) Snapshot(playerID string) ([]inventory.ItemStack, error) {
	stacks := r.snapshots[playerID]
	out := make([]inventory.ItemStack, 0, len(stacks))
	for _, stack := range stacks {
		out = append(out, stack)
	}
	return out, nil
}

func (r *inventoryStubRepository) SaveSnapshot(playerID string, snapshot []inventory.ItemStack) error {
	if r.saved == nil {
		r.saved = map[string][]inventory.ItemStack{}
	}
	out := make([]inventory.ItemStack, 0, len(snapshot))
	for _, stack := range snapshot {
		out = append(out, stack)
	}
	r.saved[playerID] = out
	return nil
}

func (r *inventoryVersionedStubRepository) Snapshot(playerID string) ([]inventory.ItemStack, error) {
	out := make([]inventory.ItemStack, 0, len(r.snapshot))
	for _, stack := range r.snapshot {
		out = append(out, stack)
	}
	return out, nil
}

func (r *inventoryVersionedStubRepository) SaveSnapshot(playerID string, snapshot []inventory.ItemStack) error {
	out := make([]inventory.ItemStack, 0, len(snapshot))
	for _, stack := range snapshot {
		out = append(out, stack)
	}
	r.savedSnapshot = out
	return nil
}

func (r *inventoryVersionedStubRepository) SnapshotVersion(playerID string) ([]inventory.ItemStack, uint64, error) {
	out := make([]inventory.ItemStack, 0, len(r.snapshot))
	for _, stack := range r.snapshot {
		out = append(out, stack)
	}
	return out, r.version, nil
}

func (r *inventoryVersionedStubRepository) SaveSnapshotVersioned(playerID string, snapshot []inventory.ItemStack, expectedVersion uint64) (uint64, error) {
	r.lastExpected = expectedVersion
	if r.conflictOnSave {
		return r.version, inventory.ErrInventoryVersionConflict
	}
	out := make([]inventory.ItemStack, 0, len(snapshot))
	for _, stack := range snapshot {
		out = append(out, stack)
	}
	r.savedSnapshot = out
	r.version++
	return r.version, nil
}

func TestServiceGrantConsumeAndSnapshot(t *testing.T) {
	svc := inventory.New()

	if err := svc.Grant("hero-1", "potion", 3); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	if err := svc.Grant("hero-1", "gold", 100); err != nil {
		t.Fatalf("grant gold: %v", err)
	}
	if got := svc.Count("hero-1", "potion"); got != 3 {
		t.Fatalf("expected 3 potions, got %d", got)
	}

	if err := svc.Consume("hero-1", "potion", 2); err != nil {
		t.Fatalf("consume potion: %v", err)
	}
	if got := svc.Count("hero-1", "potion"); got != 1 {
		t.Fatalf("expected 1 potion, got %d", got)
	}

	snapshot := svc.Snapshot("hero-1")
	if len(snapshot) != 2 {
		t.Fatalf("expected 2 item stacks, got %d", len(snapshot))
	}
}

func TestServiceRejectsInsufficientItems(t *testing.T) {
	svc := inventory.New()
	if err := svc.Grant("hero-2", "stone", 1); err != nil {
		t.Fatalf("grant stone: %v", err)
	}

	if err := svc.Consume("hero-2", "stone", 2); err == nil {
		t.Fatalf("expected consume to fail when quantity is insufficient")
	}
}

func TestServiceCanLoadAndPersistSnapshotThroughRepository(t *testing.T) {
	repo := &inventoryStubRepository{
		snapshots: map[string][]inventory.ItemStack{
			"hero-repo": {
				{ItemID: "gold", Quantity: 9},
			},
		},
	}
	svc := inventory.NewWithRepository(repo)

	if got := svc.Count("hero-repo", "gold"); got != 9 {
		t.Fatalf("expected repository-backed gold count 9, got %d", got)
	}

	if err := svc.Grant("hero-repo", "gold", 1); err != nil {
		t.Fatalf("grant through repository-backed service: %v", err)
	}

	saved := repo.saved["hero-repo"]
	if len(saved) != 1 || saved[0].ItemID != "gold" || saved[0].Quantity != 10 {
		t.Fatalf("expected repository save with 10 gold, got %+v", saved)
	}
}

func TestServiceVersionedRepositoryUsesExpectedVersionOnSave(t *testing.T) {
	repo := &inventoryVersionedStubRepository{
		snapshot: []inventory.ItemStack{
			{StackID: "stack-7", ItemID: "gold", Quantity: 9},
		},
		version: 7,
	}
	svc := inventory.NewWithRepository(repo)

	if got := svc.Count("hero-versioned", "gold"); got != 9 {
		t.Fatalf("expected repository-backed gold count 9, got %d", got)
	}
	if got := svc.Version("hero-versioned"); got != 7 {
		t.Fatalf("expected loaded inventory version 7, got %d", got)
	}
	if err := svc.Grant("hero-versioned", "gold", 1); err != nil {
		t.Fatalf("grant through versioned repository-backed service: %v", err)
	}
	if repo.lastExpected != 7 {
		t.Fatalf("expected optimistic save with version 7, got %d", repo.lastExpected)
	}
	if got := svc.Version("hero-versioned"); got != 8 {
		t.Fatalf("expected inventory version to advance to 8, got %d", got)
	}
}

func TestServiceVersionedRepositorySurfacesVersionConflict(t *testing.T) {
	repo := &inventoryVersionedStubRepository{
		snapshot: []inventory.ItemStack{
			{StackID: "stack-2", ItemID: "gold", Quantity: 9},
		},
		version:        2,
		conflictOnSave: true,
	}
	svc := inventory.NewWithRepository(repo)

	if err := svc.Grant("hero-version-conflict", "gold", 1); err != inventory.ErrInventoryVersionConflict {
		t.Fatalf("expected version conflict error, got %v", err)
	}
	if got := svc.Version("hero-version-conflict"); got != 2 {
		t.Fatalf("expected conflicted service version to stay at 2, got %d", got)
	}
}

func TestServiceCanFreezeReleaseAndConsumeFrozenItems(t *testing.T) {
	svc := inventory.New()
	if err := svc.Grant("hero-freeze", "potion", 3); err != nil {
		t.Fatalf("grant potion: %v", err)
	}

	if err := svc.Freeze("hero-freeze", "potion", 2); err != nil {
		t.Fatalf("freeze potion: %v", err)
	}
	if got := svc.Count("hero-freeze", "potion"); got != 1 {
		t.Fatalf("expected available potion 1 after freeze, got %d", got)
	}
	if got := svc.FrozenCount("hero-freeze", "potion"); got != 2 {
		t.Fatalf("expected frozen potion 2, got %d", got)
	}

	if err := svc.ReleaseFrozen("hero-freeze", "potion", 1); err != nil {
		t.Fatalf("release frozen potion: %v", err)
	}
	if got := svc.Count("hero-freeze", "potion"); got != 2 {
		t.Fatalf("expected available potion 2 after release, got %d", got)
	}
	if got := svc.FrozenCount("hero-freeze", "potion"); got != 1 {
		t.Fatalf("expected frozen potion 1 after release, got %d", got)
	}

	if err := svc.ConsumeFrozen("hero-freeze", "potion", 1); err != nil {
		t.Fatalf("consume frozen potion: %v", err)
	}
	if got := svc.Count("hero-freeze", "potion"); got != 2 {
		t.Fatalf("expected available potion 2 after consume frozen, got %d", got)
	}
	if got := svc.FrozenCount("hero-freeze", "potion"); got != 0 {
		t.Fatalf("expected frozen potion 0 after consume, got %d", got)
	}
}

func TestServiceCanTrackBoundAndUnboundStacksSeparately(t *testing.T) {
	svc := inventory.New()
	if err := svc.ApplyStacks("hero-bind", []inventory.ItemStack{
		{ItemID: "potion", Quantity: 2},
		{ItemID: "potion", Quantity: 3, Bound: true},
	}); err != nil {
		t.Fatalf("apply mixed potion stacks: %v", err)
	}

	if got := svc.Count("hero-bind", "potion"); got != 5 {
		t.Fatalf("expected total potion count 5, got %d", got)
	}
	if got := svc.BoundCount("hero-bind", "potion"); got != 3 {
		t.Fatalf("expected bound potion count 3, got %d", got)
	}
	if got := svc.UnboundCount("hero-bind", "potion"); got != 2 {
		t.Fatalf("expected unbound potion count 2, got %d", got)
	}

	snapshot := svc.Snapshot("hero-bind")
	if len(snapshot) != 2 {
		t.Fatalf("expected separate bound/unbound potion stacks, got %+v", snapshot)
	}
	if snapshot[0].ItemID != "potion" || snapshot[0].Bound || snapshot[0].Quantity != 2 {
		t.Fatalf("expected first stack to be unbound potion x2, got %+v", snapshot[0])
	}
	if snapshot[1].ItemID != "potion" || !snapshot[1].Bound || snapshot[1].Quantity != 3 {
		t.Fatalf("expected second stack to be bound potion x3, got %+v", snapshot[1])
	}
}

func TestServiceFreezeOnlyConsumesUnboundStacks(t *testing.T) {
	svc := inventory.New()
	if err := svc.ApplyStacks("hero-freeze-bind", []inventory.ItemStack{
		{ItemID: "potion", Quantity: 1},
		{ItemID: "potion", Quantity: 2, Bound: true},
	}); err != nil {
		t.Fatalf("apply mixed potion stacks: %v", err)
	}

	if err := svc.Freeze("hero-freeze-bind", "potion", 1); err != nil {
		t.Fatalf("freeze unbound potion: %v", err)
	}
	if got := svc.UnboundCount("hero-freeze-bind", "potion"); got != 0 {
		t.Fatalf("expected unbound potion 0 after freeze, got %d", got)
	}
	if got := svc.BoundCount("hero-freeze-bind", "potion"); got != 2 {
		t.Fatalf("expected bound potion 2 to remain untouched, got %d", got)
	}
	if got := svc.FrozenCount("hero-freeze-bind", "potion"); got != 1 {
		t.Fatalf("expected frozen potion 1, got %d", got)
	}
	if err := svc.Freeze("hero-freeze-bind", "potion", 1); err != inventory.ErrInsufficientItems {
		t.Fatalf("expected freeze without tradable stock to fail, got %v", err)
	}
}

func TestServiceRejectsNewStackWhenInventoryCapacityReached(t *testing.T) {
	svc := inventory.New()
	if err := svc.SetPlayerCapacity("hero-cap", 2); err != nil {
		t.Fatalf("set inventory capacity: %v", err)
	}
	if err := svc.Grant("hero-cap", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := svc.Grant("hero-cap", "berry", 1); err != nil {
		t.Fatalf("grant berry: %v", err)
	}
	if err := svc.Grant("hero-cap", "crystal", 1); err != inventory.ErrInventoryCapacityExceeded {
		t.Fatalf("expected third stack grant to fail with capacity error, got %v", err)
	}
	if err := svc.ApplyStacks("hero-cap", []inventory.ItemStack{{ItemID: "apple", Quantity: 1, Bound: true}}); err != inventory.ErrInventoryCapacityExceeded {
		t.Fatalf("expected bound split to count as new stack and fail at capacity, got %v", err)
	}
	if err := svc.Grant("hero-cap", "apple", 1); err != nil {
		t.Fatalf("expected existing unbound stack grant to succeed at capacity, got %v", err)
	}
}

func TestServicePagedSnapshotReturnsStableSlices(t *testing.T) {
	svc := inventory.New()
	if err := svc.ApplyStacks("hero-page", []inventory.ItemStack{
		{ItemID: "berry", Quantity: 2},
		{ItemID: "apple", Quantity: 1},
		{ItemID: "apple", Quantity: 3, Bound: true},
		{ItemID: "crystal", Quantity: 4},
	}); err != nil {
		t.Fatalf("apply paged stacks: %v", err)
	}

	page := svc.PagedSnapshot("hero-page", 1, 2)
	if len(page) != 2 {
		t.Fatalf("expected paged snapshot size 2, got %+v", page)
	}
	if page[0].ItemID != "apple" || page[0].Bound || page[1].ItemID != "apple" || !page[1].Bound {
		t.Fatalf("expected stable sorted first page, got %+v", page)
	}

	page = svc.PagedSnapshot("hero-page", 2, 2)
	if len(page) != 2 || page[0].ItemID != "berry" || page[1].ItemID != "crystal" {
		t.Fatalf("expected stable sorted second page, got %+v", page)
	}
}

func TestServiceGridViewIncludesEmptySlotsUntilCapacity(t *testing.T) {
	svc := inventory.New()
	if err := svc.SetPlayerCapacity("hero-grid", 4); err != nil {
		t.Fatalf("set player capacity: %v", err)
	}
	if err := svc.ApplyStacks("hero-grid", []inventory.ItemStack{
		{ItemID: "apple", Quantity: 1},
		{ItemID: "berry", Quantity: 2},
	}); err != nil {
		t.Fatalf("apply grid stacks: %v", err)
	}

	grid := svc.GridView("hero-grid")
	if len(grid) != 4 {
		t.Fatalf("expected grid to expose configured capacity, got %+v", grid)
	}
	if grid[0].Index != 0 || grid[0].ItemID != "apple" || grid[1].Index != 1 || grid[1].ItemID != "berry" {
		t.Fatalf("expected first slots to hold sorted stacks, got %+v", grid)
	}
	if grid[2].ItemID != "" || grid[3].ItemID != "" {
		t.Fatalf("expected remaining slots to stay empty, got %+v", grid)
	}
}

func TestServiceCanSplitSingleStackIntoTwoStacks(t *testing.T) {
	svc := inventory.New()
	if err := svc.Grant("hero-split", "potion", 5); err != nil {
		t.Fatalf("grant potion: %v", err)
	}

	before := svc.Snapshot("hero-split")
	if len(before) != 1 || before[0].StackID == "" {
		t.Fatalf("expected one identified stack before split, got %+v", before)
	}

	split, err := svc.SplitStack("hero-split", before[0].StackID, 2)
	if err != nil {
		t.Fatalf("split stack: %v", err)
	}
	if split.Quantity != 2 || split.ItemID != "potion" || split.StackID == before[0].StackID {
		t.Fatalf("expected split result to create a new potion stack x2, got %+v", split)
	}

	after := svc.Snapshot("hero-split")
	if len(after) != 2 {
		t.Fatalf("expected two stacks after split, got %+v", after)
	}
	if got := svc.Count("hero-split", "potion"); got != 5 {
		t.Fatalf("expected total potion count 5 after split, got %d", got)
	}
	if after[0].Quantity+after[1].Quantity != 5 {
		t.Fatalf("expected split stacks to preserve quantity, got %+v", after)
	}
}

func TestServiceCanArrangeStacksForGridView(t *testing.T) {
	svc := inventory.New()
	if err := svc.SetPlayerCapacity("hero-arrange", 4); err != nil {
		t.Fatalf("set player capacity: %v", err)
	}
	if err := svc.ApplyStacks("hero-arrange", []inventory.ItemStack{
		{ItemID: "apple", Quantity: 1},
		{ItemID: "berry", Quantity: 2},
		{ItemID: "crystal", Quantity: 3},
	}); err != nil {
		t.Fatalf("apply arrange stacks: %v", err)
	}

	snapshot := svc.Snapshot("hero-arrange")
	if len(snapshot) != 3 {
		t.Fatalf("expected three stacks before arrange, got %+v", snapshot)
	}

	if err := svc.ArrangeStacks("hero-arrange", []string{
		snapshot[2].StackID,
		snapshot[0].StackID,
		snapshot[1].StackID,
	}); err != nil {
		t.Fatalf("arrange stacks: %v", err)
	}

	grid := svc.GridView("hero-arrange")
	if len(grid) != 4 {
		t.Fatalf("expected grid size 4 after arrange, got %+v", grid)
	}
	if grid[0].ItemID != "crystal" || grid[1].ItemID != "apple" || grid[2].ItemID != "berry" {
		t.Fatalf("expected arranged stack order [crystal apple berry], got %+v", grid)
	}
}

func TestServiceCompactStacksMergesSameItemAndResortsGrid(t *testing.T) {
	svc := inventory.New()
	if err := svc.SetPlayerCapacity("hero-compact", 5); err != nil {
		t.Fatalf("set player capacity: %v", err)
	}
	if err := svc.Grant("hero-compact", "potion", 5); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	before := svc.Snapshot("hero-compact")
	if len(before) != 1 {
		t.Fatalf("expected one stack before split, got %+v", before)
	}
	if _, err := svc.SplitStack("hero-compact", before[0].StackID, 2); err != nil {
		t.Fatalf("split potion stack: %v", err)
	}
	if err := svc.Grant("hero-compact", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}

	if removed := svc.CompactStacks("hero-compact"); removed != 1 {
		t.Fatalf("expected one merged stack to be removed, got %d", removed)
	}
	after := svc.Snapshot("hero-compact")
	if len(after) != 2 {
		t.Fatalf("expected compacted snapshot to contain apple and potion, got %+v", after)
	}
	if after[0].ItemID != "apple" || after[1].ItemID != "potion" || after[1].Quantity != 5 {
		t.Fatalf("expected compacted sorted snapshot [apple potion x5], got %+v", after)
	}
}
