package warehouse_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/warehouse"
)

func TestServiceDepositAndWithdrawUsesInventory(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-1", "potion", 5); err != nil {
		t.Fatalf("grant potion: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.Deposit("hero-1", "potion", 3); err != nil {
		t.Fatalf("deposit potion: %v", err)
	}

	if got := inv.Count("hero-1", "potion"); got != 2 {
		t.Fatalf("expected inventory potion count 2 after deposit, got %d", got)
	}
	if got := svc.Count("hero-1", "potion"); got != 3 {
		t.Fatalf("expected warehouse potion count 3 after deposit, got %d", got)
	}

	if err := svc.Withdraw("hero-1", "potion", 2); err != nil {
		t.Fatalf("withdraw potion: %v", err)
	}
	if got := inv.Count("hero-1", "potion"); got != 4 {
		t.Fatalf("expected inventory potion count 4 after withdraw, got %d", got)
	}
	if got := svc.Count("hero-1", "potion"); got != 1 {
		t.Fatalf("expected warehouse potion count 1 after withdraw, got %d", got)
	}
}

func TestServiceDepositRejectsNewStackWhenCapacityReached(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-2", "apple", 3); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-2", "berry", 3); err != nil {
		t.Fatalf("grant berry: %v", err)
	}
	if err := inv.Grant("hero-2", "crystal", 3); err != nil {
		t.Fatalf("grant crystal: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.SetPlayerCapacity("hero-2", 2); err != nil {
		t.Fatalf("set warehouse capacity: %v", err)
	}
	if err := svc.Deposit("hero-2", "apple", 1); err != nil {
		t.Fatalf("deposit apple: %v", err)
	}
	if err := svc.Deposit("hero-2", "berry", 1); err != nil {
		t.Fatalf("deposit berry: %v", err)
	}

	if err := svc.Deposit("hero-2", "crystal", 1); err != warehouse.ErrWarehouseCapacityExceeded {
		t.Fatalf("expected capacity overflow error, got %v", err)
	}
	if got := inv.Count("hero-2", "crystal"); got != 3 {
		t.Fatalf("expected crystal inventory count to stay 3 after rejected deposit, got %d", got)
	}
	if err := svc.Deposit("hero-2", "apple", 1); err != nil {
		t.Fatalf("expected existing stack deposit to still succeed at capacity, got %v", err)
	}
	if got := svc.Count("hero-2", "apple"); got != 2 {
		t.Fatalf("expected apple warehouse count 2 after existing stack deposit, got %d", got)
	}
}

func TestServiceSnapshotPageReturnsWindowMetadata(t *testing.T) {
	svc := warehouse.New(nil)
	if err := svc.Deposit("hero-3", "potion", 4); err != nil {
		t.Fatalf("deposit potion: %v", err)
	}
	if err := svc.Deposit("hero-3", "apple", 2); err != nil {
		t.Fatalf("deposit apple: %v", err)
	}
	if err := svc.Deposit("hero-3", "berry", 1); err != nil {
		t.Fatalf("deposit berry: %v", err)
	}

	page := svc.SnapshotPage("hero-3", 1, 2)
	if page.Total != 3 {
		t.Fatalf("expected total 3, got %d", page.Total)
	}
	if page.Offset != 1 || page.Limit != 2 {
		t.Fatalf("expected page metadata offset=1 limit=2, got %+v", page)
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected page item count 2, got %d", len(page.Items))
	}
	if page.Items[0].ItemID != "berry" || page.Items[1].ItemID != "potion" {
		t.Fatalf("expected sorted page window [berry potion], got %+v", page.Items)
	}
}

func TestServiceCanPreserveBoundStacksAcrossDepositAndWithdraw(t *testing.T) {
	inv := inventory.New()
	if err := inv.GrantBound("hero-4", "soul-stone", 2); err != nil {
		t.Fatalf("grant bound soul-stone: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.Deposit("hero-4", "soul-stone", 1); err != nil {
		t.Fatalf("deposit bound soul-stone: %v", err)
	}

	snapshot := svc.Snapshot("hero-4")
	if len(snapshot) != 1 || !snapshot[0].Bound || snapshot[0].Quantity != 1 {
		t.Fatalf("expected warehouse to preserve bound stack, got %+v", snapshot)
	}

	if err := svc.Withdraw("hero-4", "soul-stone", 1); err != nil {
		t.Fatalf("withdraw bound soul-stone: %v", err)
	}
	if got := inv.BoundCount("hero-4", "soul-stone"); got != 2 {
		t.Fatalf("expected withdrawn soul-stone to stay bound in inventory, got %d", got)
	}
}

func TestServiceDepositManyAndWithdrawManyMoveMultipleItems(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-batch", "apple", 3); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-batch", "berry", 4); err != nil {
		t.Fatalf("grant berry: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.DepositMany("hero-batch", []warehouse.TransferEntry{
		{ItemID: "apple", Quantity: 2},
		{ItemID: "berry", Quantity: 1},
	}); err != nil {
		t.Fatalf("deposit many: %v", err)
	}
	if got := svc.Count("hero-batch", "apple"); got != 2 {
		t.Fatalf("expected apple warehouse count 2 after deposit many, got %d", got)
	}
	if got := svc.Count("hero-batch", "berry"); got != 1 {
		t.Fatalf("expected berry warehouse count 1 after deposit many, got %d", got)
	}
	if got := inv.Count("hero-batch", "apple"); got != 1 {
		t.Fatalf("expected apple inventory count 1 after deposit many, got %d", got)
	}

	if err := svc.WithdrawMany("hero-batch", []warehouse.TransferEntry{
		{ItemID: "apple", Quantity: 1},
		{ItemID: "berry", Quantity: 1},
	}); err != nil {
		t.Fatalf("withdraw many: %v", err)
	}
	if got := svc.Count("hero-batch", "apple"); got != 1 {
		t.Fatalf("expected apple warehouse count 1 after withdraw many, got %d", got)
	}
	if got := svc.Count("hero-batch", "berry"); got != 0 {
		t.Fatalf("expected berry warehouse count 0 after withdraw many, got %d", got)
	}
	if got := inv.Count("hero-batch", "berry"); got != 4 {
		t.Fatalf("expected berry inventory count 4 after withdraw many, got %d", got)
	}
}

func TestServiceDepositManyRollsBackWhenWarehouseCapacityFails(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-capacity", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-capacity", "berry", 1); err != nil {
		t.Fatalf("grant berry: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.SetPlayerCapacity("hero-capacity", 1); err != nil {
		t.Fatalf("set warehouse capacity: %v", err)
	}
	if err := svc.DepositMany("hero-capacity", []warehouse.TransferEntry{
		{ItemID: "apple", Quantity: 1},
		{ItemID: "berry", Quantity: 1},
	}); err != warehouse.ErrWarehouseCapacityExceeded {
		t.Fatalf("expected warehouse capacity failure, got %v", err)
	}
	if got := inv.Count("hero-capacity", "apple"); got != 1 {
		t.Fatalf("expected apple inventory count rollback after failed deposit many, got %d", got)
	}
	if got := svc.Count("hero-capacity", "apple"); got != 0 {
		t.Fatalf("expected no warehouse apple after failed deposit many, got %d", got)
	}
}

func TestServiceWithdrawManyRollsBackWhenInventoryCapacityFails(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-withdraw", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-withdraw", "berry", 1); err != nil {
		t.Fatalf("grant berry: %v", err)
	}
	svc := warehouse.New(inv)
	if err := svc.Deposit("hero-withdraw", "apple", 1); err != nil {
		t.Fatalf("deposit apple: %v", err)
	}
	if err := svc.Deposit("hero-withdraw", "berry", 1); err != nil {
		t.Fatalf("deposit berry: %v", err)
	}
	if err := inv.SetPlayerCapacity("hero-withdraw", 1); err != nil {
		t.Fatalf("set inventory capacity: %v", err)
	}
	if err := inv.Grant("hero-withdraw", "coin", 1); err != nil {
		t.Fatalf("grant coin: %v", err)
	}

	if err := svc.WithdrawMany("hero-withdraw", []warehouse.TransferEntry{
		{ItemID: "apple", Quantity: 1},
		{ItemID: "berry", Quantity: 1},
	}); err != inventory.ErrInventoryCapacityExceeded {
		t.Fatalf("expected inventory capacity failure, got %v", err)
	}
	if got := svc.Count("hero-withdraw", "apple"); got != 1 {
		t.Fatalf("expected apple warehouse count rollback after failed withdraw many, got %d", got)
	}
	if got := inv.Count("hero-withdraw", "coin"); got != 1 {
		t.Fatalf("expected inventory coin count unchanged after failed withdraw many, got %d", got)
	}
}

func TestServiceSharedWarehouseCanDepositAndWithdrawAcrossPlayers(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-a", "apple", 3); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-b", "berry", 2); err != nil {
		t.Fatalf("grant berry: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.DepositShared("guild-vault", "hero-a", "apple", 2); err != nil {
		t.Fatalf("deposit shared apple: %v", err)
	}
	if err := svc.DepositShared("guild-vault", "hero-b", "berry", 1); err != nil {
		t.Fatalf("deposit shared berry: %v", err)
	}

	snapshot := svc.SharedSnapshot("guild-vault")
	if len(snapshot) != 2 {
		t.Fatalf("expected two shared stacks, got %+v", snapshot)
	}
	if got := svc.SharedCount("guild-vault", "apple"); got != 2 {
		t.Fatalf("expected shared apple count 2, got %d", got)
	}

	if err := svc.WithdrawShared("guild-vault", "hero-b", "apple", 1); err != nil {
		t.Fatalf("withdraw shared apple: %v", err)
	}
	if got := inv.Count("hero-b", "apple"); got != 1 {
		t.Fatalf("expected hero-b to receive apple from shared warehouse, got %d", got)
	}
	if got := svc.SharedCount("guild-vault", "apple"); got != 1 {
		t.Fatalf("expected shared apple count 1 after withdraw, got %d", got)
	}
}

func TestServiceSharedWarehouseRespectsSharedCapacity(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-cap-shared", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-cap-shared", "berry", 1); err != nil {
		t.Fatalf("grant berry: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.SetSharedCapacity("guild-vault", 1); err != nil {
		t.Fatalf("set shared capacity: %v", err)
	}
	if err := svc.DepositShared("guild-vault", "hero-cap-shared", "apple", 1); err != nil {
		t.Fatalf("deposit shared apple: %v", err)
	}
	if err := svc.DepositShared("guild-vault", "hero-cap-shared", "berry", 1); err != warehouse.ErrWarehouseCapacityExceeded {
		t.Fatalf("expected shared warehouse capacity error, got %v", err)
	}
}

func TestServiceSharedWarehouseCanEnforcePerPlayerAccess(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-owner", "apple", 2); err != nil {
		t.Fatalf("grant owner apple: %v", err)
	}
	if err := inv.Grant("hero-member", "berry", 1); err != nil {
		t.Fatalf("grant member berry: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.SetSharedAccess("guild-vault", "hero-owner", warehouse.SharedAccess{
		Deposit:  true,
		Withdraw: true,
	}); err != nil {
		t.Fatalf("set owner shared access: %v", err)
	}
	if err := svc.SetSharedAccess("guild-vault", "hero-member", warehouse.SharedAccess{
		Deposit: true,
	}); err != nil {
		t.Fatalf("set member shared access: %v", err)
	}

	if err := svc.DepositShared("guild-vault", "hero-owner", "apple", 1); err != nil {
		t.Fatalf("owner deposit shared apple: %v", err)
	}
	if err := svc.DepositShared("guild-vault", "hero-member", "berry", 1); err != nil {
		t.Fatalf("member deposit shared berry: %v", err)
	}
	if err := svc.WithdrawShared("guild-vault", "hero-member", "apple", 1); err != warehouse.ErrSharedWarehouseAccessDenied {
		t.Fatalf("expected member withdraw denial, got %v", err)
	}
	if err := svc.WithdrawShared("guild-vault", "hero-owner", "berry", 1); err != nil {
		t.Fatalf("owner withdraw shared berry: %v", err)
	}
	if got := inv.Count("hero-owner", "berry"); got != 1 {
		t.Fatalf("expected owner to receive berry after authorized withdraw, got %d", got)
	}
}

func TestServiceSharedWarehouseDeniesUnknownPlayerWhenAclExists(t *testing.T) {
	inv := inventory.New()
	if err := inv.Grant("hero-owner", "apple", 1); err != nil {
		t.Fatalf("grant owner apple: %v", err)
	}
	if err := inv.Grant("hero-stranger", "berry", 1); err != nil {
		t.Fatalf("grant stranger berry: %v", err)
	}

	svc := warehouse.New(inv)
	if err := svc.SetSharedAccess("guild-vault", "hero-owner", warehouse.SharedAccess{
		Deposit:  true,
		Withdraw: true,
	}); err != nil {
		t.Fatalf("set owner shared access: %v", err)
	}

	if err := svc.DepositShared("guild-vault", "hero-stranger", "berry", 1); err != warehouse.ErrSharedWarehouseAccessDenied {
		t.Fatalf("expected stranger deposit denial, got %v", err)
	}
	if err := svc.DepositShared("guild-vault", "hero-owner", "apple", 1); err != nil {
		t.Fatalf("owner deposit shared apple: %v", err)
	}
	if err := svc.WithdrawShared("guild-vault", "hero-stranger", "apple", 1); err != warehouse.ErrSharedWarehouseAccessDenied {
		t.Fatalf("expected stranger withdraw denial, got %v", err)
	}
}
