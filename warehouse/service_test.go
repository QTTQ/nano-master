package warehouse_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/warehouse"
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

// TestServiceLoadsAndPersistsWarehouseThroughRepository 验证仓库可以显式注入仓储：
// 首次读取从仓储加载，存入后把新快照写回，并能在新实例上重新读到。
func TestServiceLoadsAndPersistsWarehouseThroughRepository(t *testing.T) {
	repo := &warehouseStubRepository{
		playerSnapshots: map[string][]inventory.ItemStack{
			"hero-repo": {{ItemID: "potion", Quantity: 3}},
		},
	}
	svc := warehouse.NewWithRepository(inventory.New(), repo)
	if got := svc.Count("hero-repo", "potion"); got != 3 {
		t.Fatalf("expected repository-backed warehouse potion 3, got %d", got)
	}

	inv := inventory.New()
	if err := inv.Grant("hero-repo", "potion", 1); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	persistent := warehouse.NewWithRepository(inv, repo)
	if err := persistent.Deposit("hero-repo", "potion", 1); err != nil {
		t.Fatalf("deposit potion: %v", err)
	}
	if saved := repo.savedPlayer["hero-repo"]; len(saved) != 1 || saved[0].ItemID != "potion" || saved[0].Quantity != 4 {
		t.Fatalf("expected repository save with potion x4, got %+v", saved)
	}

	reloaded := warehouse.NewWithRepository(inventory.New(), repo)
	if got := reloaded.Count("hero-repo", "potion"); got != 4 {
		t.Fatalf("expected reloaded warehouse potion 4, got %d", got)
	}
}

// TestServiceDepositRollsBackInventoryWhenRepositorySaveFails 验证仓库存入保存失败时，
// 已从背包扣掉的物品会退回背包，不会出现仓库和背包同时缺失物品的中间态。
func TestServiceDepositRollsBackInventoryWhenRepositorySaveFails(t *testing.T) {
	repo := &warehouseStubRepository{saveErr: errors.New("warehouse save failed")}
	inv := inventory.New()
	if err := inv.Grant("hero-deposit-fail", "potion", 2); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	svc := warehouse.NewWithRepository(inv, repo)

	if err := svc.Deposit("hero-deposit-fail", "potion", 2); err == nil {
		t.Fatal("expected deposit to surface repository save error")
	}
	if got := inv.Count("hero-deposit-fail", "potion"); got != 2 {
		t.Fatalf("expected potion rolled back into inventory, got %d", got)
	}
	if got := svc.Count("hero-deposit-fail", "potion"); got != 0 {
		t.Fatalf("expected warehouse stock rolled back to 0, got %d", got)
	}
}

// TestServiceWithdrawRestoresStockWhenRepositorySaveFails 验证仓库取出保存失败时，
// 仓库库存会恢复，背包也不会重复拿到物品。
func TestServiceWithdrawRestoresStockWhenRepositorySaveFails(t *testing.T) {
	repo := &warehouseStubRepository{
		playerSnapshots: map[string][]inventory.ItemStack{
			"hero-withdraw-fail": {{ItemID: "potion", Quantity: 3}},
		},
		saveErr: errors.New("warehouse save failed"),
	}
	inv := inventory.New()
	svc := warehouse.NewWithRepository(inv, repo)

	if err := svc.Withdraw("hero-withdraw-fail", "potion", 2); err == nil {
		t.Fatal("expected withdraw to surface repository save error")
	}
	if got := inv.Count("hero-withdraw-fail", "potion"); got != 0 {
		t.Fatalf("expected inventory to stay empty after rolled-back withdraw, got %d", got)
	}
	if got := svc.Count("hero-withdraw-fail", "potion"); got != 3 {
		t.Fatalf("expected warehouse stock restored to 3, got %d", got)
	}
}

// TestServicePersistsSharedWarehouseThroughRepository 验证共享仓库与个人仓库一样会落盘，
// 避免共享资产只存在内存里、重启后丢失。
func TestServicePersistsSharedWarehouseThroughRepository(t *testing.T) {
	repo := &warehouseStubRepository{
		sharedSnapshots: map[string][]inventory.ItemStack{
			"guild-vault": {{ItemID: "apple", Quantity: 5}},
		},
	}
	inv := inventory.New()
	if err := inv.Grant("hero-shared", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	svc := warehouse.NewWithRepository(inv, repo)

	if got := svc.SharedCount("guild-vault", "apple"); got != 5 {
		t.Fatalf("expected repository-backed shared apple 5, got %d", got)
	}
	if err := svc.DepositShared("guild-vault", "hero-shared", "apple", 1); err != nil {
		t.Fatalf("deposit shared apple: %v", err)
	}
	if saved := repo.savedShared["guild-vault"]; len(saved) != 1 || saved[0].Quantity != 6 {
		t.Fatalf("expected repository shared save with apple x6, got %+v", saved)
	}
}

// TestServiceDepositRejectsVersionConflictFromConcurrentWriter 验证两个写入方基于同一版本修改个人仓库时，
// 后写入的一方会得到明确的版本冲突并回滚背包搬运，而不是静默覆盖对方已经提交的结果。
func TestServiceDepositRejectsVersionConflictFromConcurrentWriter(t *testing.T) {
	repo := &warehouseStubRepository{}
	inv := inventory.New()
	owner := warehouse.NewWithRepository(inv, repo)
	rival := warehouse.NewWithRepository(inv, repo)

	if err := inv.Grant("hero-conflict", "potion", 2); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	// 两个服务实例都先以版本 0 加载同一份仓库。
	if got := owner.Count("hero-conflict", "potion"); got != 0 {
		t.Fatalf("expected empty warehouse before deposit, got %d", got)
	}
	if got := rival.Count("hero-conflict", "potion"); got != 0 {
		t.Fatalf("expected empty warehouse before deposit, got %d", got)
	}

	if err := owner.Deposit("hero-conflict", "potion", 1); err != nil {
		t.Fatalf("owner deposit: %v", err)
	}

	err := rival.Deposit("hero-conflict", "potion", 1)
	if !errors.Is(err, warehouse.ErrWarehouseVersionConflict) {
		t.Fatalf("expected warehouse version conflict, got %v", err)
	}
	if got := inv.Count("hero-conflict", "potion"); got != 1 {
		t.Fatalf("expected conflicted deposit to keep inventory untouched, got %d", got)
	}
	if got := rival.Count("hero-conflict", "potion"); got != 0 {
		t.Fatalf("expected rival warehouse to stay empty after conflict, got %d", got)
	}
	saved := repo.savedPlayer["hero-conflict"]
	if len(saved) != 1 || saved[0].Quantity != 1 {
		t.Fatalf("expected repository to keep owner result, got %+v", saved)
	}
}

// TestServiceDepositSharedRejectsVersionConflictFromConcurrentWriter 验证共享仓库同样走版本前置条件，
// 竞争写入不会互相覆盖。
func TestServiceDepositSharedRejectsVersionConflictFromConcurrentWriter(t *testing.T) {
	repo := &warehouseStubRepository{}
	inv := inventory.New()
	owner := warehouse.NewWithRepository(inv, repo)
	rival := warehouse.NewWithRepository(inv, repo)

	if err := inv.Grant("hero-a", "apple", 1); err != nil {
		t.Fatalf("grant apple: %v", err)
	}
	if err := inv.Grant("hero-b", "berry", 1); err != nil {
		t.Fatalf("grant berry: %v", err)
	}
	if got := owner.SharedCount("guild-vault", "apple"); got != 0 {
		t.Fatalf("expected empty shared warehouse before deposit, got %d", got)
	}
	if got := rival.SharedCount("guild-vault", "apple"); got != 0 {
		t.Fatalf("expected empty shared warehouse before deposit, got %d", got)
	}

	if err := owner.DepositShared("guild-vault", "hero-a", "apple", 1); err != nil {
		t.Fatalf("owner shared deposit: %v", err)
	}

	err := rival.DepositShared("guild-vault", "hero-b", "berry", 1)
	if !errors.Is(err, warehouse.ErrWarehouseVersionConflict) {
		t.Fatalf("expected shared warehouse version conflict, got %v", err)
	}
	if got := inv.Count("hero-b", "berry"); got != 1 {
		t.Fatalf("expected conflicted shared deposit to keep inventory untouched, got %d", got)
	}
}

// TestServiceRestoreSnapshotReplacesWarehouseAndPersists 验证整体快照恢复会覆盖个人仓库，
// 并以仓储当前版本为基线写回，使聚合快照与服务级仓储保持同一份数据。
func TestServiceRestoreSnapshotReplacesWarehouseAndPersists(t *testing.T) {
	repo := &warehouseStubRepository{
		playerSnapshots: map[string][]inventory.ItemStack{
			"hero-restore": {{ItemID: "old-potion", Quantity: 1}},
		},
		playerVersions: map[string]uint64{"hero-restore": 2},
	}
	svc := warehouse.NewWithRepository(inventory.New(), repo)

	if err := svc.RestoreSnapshot("hero-restore", []inventory.ItemStack{
		{ItemID: "potion", Quantity: 3},
		{ItemID: "apple", Quantity: 1},
	}); err != nil {
		t.Fatalf("restore warehouse snapshot: %v", err)
	}

	if got := svc.Count("hero-restore", "potion"); got != 3 {
		t.Fatalf("expected restored potion stock 3, got %d", got)
	}
	if got := svc.Count("hero-restore", "old-potion"); got != 0 {
		t.Fatalf("expected stale stock to be replaced, got %d", got)
	}
	if got := repo.playerVersions["hero-restore"]; got != 3 {
		t.Fatalf("expected repository version to advance to 3, got %d", got)
	}
	if saved := repo.savedPlayer["hero-restore"]; len(saved) != 2 {
		t.Fatalf("expected restored warehouse to persist, got %+v", saved)
	}
}

// warehouseStubRepository 是仓库测试用的内存仓储，支持个人仓库、共享仓库与保存失败注入。
// 个人仓库与共享仓库各自维护版本号，期望版本落后时返回冲突，用于模拟两个写入方竞争同一份仓库。
type warehouseStubRepository struct {
	mu              sync.Mutex
	playerSnapshots map[string][]inventory.ItemStack
	sharedSnapshots map[string][]inventory.ItemStack
	savedPlayer     map[string][]inventory.ItemStack
	savedShared     map[string][]inventory.ItemStack
	playerVersions  map[string]uint64
	sharedVersions  map[string]uint64
	saveErr         error
}

// SnapshotVersion 返回指定玩家的仓库快照与当前版本。
func (r *warehouseStubRepository) SnapshotVersion(playerID string) ([]inventory.ItemStack, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return cloneWarehouseStacks(r.playerSnapshots[playerID]), r.playerVersions[playerID], nil
}

// SaveSnapshotVersioned 按版本前置条件保存玩家仓库快照。
func (r *warehouseStubRepository) SaveSnapshotVersioned(playerID string, items []inventory.ItemStack, expectedVersion uint64) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.saveErr != nil {
		return 0, r.saveErr
	}
	if r.playerVersions[playerID] != expectedVersion {
		return 0, warehouse.ErrWarehouseVersionConflict
	}
	if r.savedPlayer == nil {
		r.savedPlayer = map[string][]inventory.ItemStack{}
	}
	snapshot := cloneWarehouseStacks(items)
	r.savedPlayer[playerID] = snapshot
	if r.playerSnapshots == nil {
		r.playerSnapshots = map[string][]inventory.ItemStack{}
	}
	r.playerSnapshots[playerID] = snapshot
	if r.playerVersions == nil {
		r.playerVersions = map[string]uint64{}
	}
	nextVersion := expectedVersion + 1
	r.playerVersions[playerID] = nextVersion
	return nextVersion, nil
}

// SharedSnapshotVersion 返回指定共享仓库的快照与当前版本。
func (r *warehouseStubRepository) SharedSnapshotVersion(sharedID string) ([]inventory.ItemStack, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return cloneWarehouseStacks(r.sharedSnapshots[sharedID]), r.sharedVersions[sharedID], nil
}

// SaveSharedSnapshotVersioned 按版本前置条件保存共享仓库快照。
func (r *warehouseStubRepository) SaveSharedSnapshotVersioned(sharedID string, items []inventory.ItemStack, expectedVersion uint64) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.saveErr != nil {
		return 0, r.saveErr
	}
	if r.sharedVersions[sharedID] != expectedVersion {
		return 0, warehouse.ErrWarehouseVersionConflict
	}
	if r.savedShared == nil {
		r.savedShared = map[string][]inventory.ItemStack{}
	}
	snapshot := cloneWarehouseStacks(items)
	r.savedShared[sharedID] = snapshot
	if r.sharedSnapshots == nil {
		r.sharedSnapshots = map[string][]inventory.ItemStack{}
	}
	r.sharedSnapshots[sharedID] = snapshot
	if r.sharedVersions == nil {
		r.sharedVersions = map[string]uint64{}
	}
	nextVersion := expectedVersion + 1
	r.sharedVersions[sharedID] = nextVersion
	return nextVersion, nil
}

func cloneWarehouseStacks(source []inventory.ItemStack) []inventory.ItemStack {
	if len(source) == 0 {
		return nil
	}
	out := make([]inventory.ItemStack, len(source))
	copy(out, source)
	return out
}
