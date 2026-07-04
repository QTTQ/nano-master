package sqlrepo_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/storage/sqlrepo"
	"github.com/QTTQ/nano-masterai/trade"
	_ "modernc.org/sqlite"
)

func TestPlayerSnapshotRepositorySavesLoadsAndChecksVersion(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewPlayerSnapshotRepository(db)
	if err != nil {
		t.Fatalf("new sql snapshot repo: %v", err)
	}

	saved, err := repo.SaveVersioned("hero-sql", rt.PlayerSnapshot{
		PlayerID: "hero-sql",
		ZoneID:   "zone-a",
		SceneID:  "scene-a",
		Health:   22,
	}, 0)
	if err != nil {
		t.Fatalf("save first snapshot: %v", err)
	}
	if saved.Version != 1 {
		t.Fatalf("expected saved version 1, got %d", saved.Version)
	}

	loaded, err := repo.Load("hero-sql")
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	if loaded.PlayerID != "hero-sql" || loaded.SceneID != "scene-a" || loaded.Version != 1 {
		t.Fatalf("unexpected loaded snapshot: %+v", loaded)
	}

	saved.Health = 30
	saved, err = repo.SaveVersioned("hero-sql", saved, 1)
	if err != nil {
		t.Fatalf("save second snapshot: %v", err)
	}
	if saved.Version != 2 {
		t.Fatalf("expected saved version 2, got %d", saved.Version)
	}

	if _, err := repo.SaveVersioned("hero-sql", saved, 1); err != rt.ErrPlayerSnapshotVersionConflict {
		t.Fatalf("expected version conflict, got %v", err)
	}
}

func TestPlayerSnapshotRepositoryWithinTxCommitsAggregateWrites(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewPlayerSnapshotRepository(db)
	if err != nil {
		t.Fatalf("new sql snapshot repo: %v", err)
	}

	err = repo.WithinTx(func(txRepo *sqlrepo.PlayerSnapshotRepository) error {
		if _, err := txRepo.SaveVersioned("hero-tx-a", rt.PlayerSnapshot{
			PlayerID: "hero-tx-a",
			ZoneID:   "zone-a",
			SceneID:  "scene-a",
			Health:   21,
		}, 0); err != nil {
			return err
		}
		if _, err := txRepo.SaveVersioned("hero-tx-b", rt.PlayerSnapshot{
			PlayerID: "hero-tx-b",
			ZoneID:   "zone-b",
			SceneID:  "scene-b",
			Health:   34,
		}, 0); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("within tx commit aggregate writes: %v", err)
	}

	loadedA, err := repo.Load("hero-tx-a")
	if err != nil {
		t.Fatalf("load hero-tx-a: %v", err)
	}
	loadedB, err := repo.Load("hero-tx-b")
	if err != nil {
		t.Fatalf("load hero-tx-b: %v", err)
	}
	if loadedA.Version != 1 || loadedA.SceneID != "scene-a" {
		t.Fatalf("expected committed snapshot A, got %+v", loadedA)
	}
	if loadedB.Version != 1 || loadedB.SceneID != "scene-b" {
		t.Fatalf("expected committed snapshot B, got %+v", loadedB)
	}
}

func TestPlayerSnapshotRepositoryWithinTxRollsBackOnError(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewPlayerSnapshotRepository(db)
	if err != nil {
		t.Fatalf("new sql snapshot repo: %v", err)
	}

	wantErr := errors.New("boom")
	err = repo.WithinTx(func(txRepo *sqlrepo.PlayerSnapshotRepository) error {
		if _, err := txRepo.SaveVersioned("hero-tx-rollback", rt.PlayerSnapshot{
			PlayerID: "hero-tx-rollback",
			ZoneID:   "zone-r",
			SceneID:  "scene-r",
			Health:   18,
		}, 0); err != nil {
			return err
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected rollback error %v, got %v", wantErr, err)
	}

	loaded, err := repo.Load("hero-tx-rollback")
	if err != nil {
		t.Fatalf("load rolled back snapshot: %v", err)
	}
	if loaded.PlayerID != "" || loaded.Version != 0 {
		t.Fatalf("expected rolled back snapshot absent, got %+v", loaded)
	}
}

func TestTradeArchiveRepositorySavesAndLoadsArchive(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewTradeArchiveRepository(db)
	if err != nil {
		t.Fatalf("new sql trade archive repo: %v", err)
	}

	original := trade.ArchiveRecord{
		SessionID:     "trade-sql-1",
		LeftPlayerID:  "hero-sql-a",
		RightPlayerID: "hero-sql-b",
		Status:        trade.StatusRejected,
		Rejection:     &trade.RejectionReason{Code: "manual_cancel", ByPlayerID: "hero-b"},
		Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected, ClosedAt: time.Unix(100, 0)},
	}
	if err := repo.SaveTradeArchive(original); err != nil {
		t.Fatalf("save trade archive: %v", err)
	}

	loaded, ok, err := repo.LoadTradeArchive(original.SessionID)
	if err != nil {
		t.Fatalf("load trade archive: %v", err)
	}
	if !ok {
		t.Fatalf("expected saved trade archive to exist")
	}
	if loaded.SessionID != original.SessionID || loaded.Status != trade.StatusRejected {
		t.Fatalf("unexpected loaded trade archive: %+v", loaded)
	}
	if loaded.LeftPlayerID != "hero-sql-a" || loaded.RightPlayerID != "hero-sql-b" {
		t.Fatalf("expected participant ids in loaded trade archive, got %+v", loaded)
	}
	if loaded.Rejection == nil || loaded.Rejection.Code != "manual_cancel" {
		t.Fatalf("expected structured rejection in loaded archive, got %+v", loaded)
	}
}

func TestTradeArchiveRepositoryQueriesByPlayerStatusAndWindow(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewTradeArchiveRepository(db)
	if err != nil {
		t.Fatalf("new sql trade archive repo: %v", err)
	}

	records := []trade.ArchiveRecord{
		{
			SessionID:     "trade-sql-a",
			LeftPlayerID:  "hero-sql-a",
			RightPlayerID: "hero-sql-b",
			Status:        trade.StatusCompleted,
			Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCompleted, ClosedAt: time.Unix(100, 0)},
			AuditTags:     []string{"manual_review"},
		},
		{
			SessionID:     "trade-sql-b",
			LeftPlayerID:  "hero-sql-c",
			RightPlayerID: "hero-sql-a",
			Status:        trade.StatusRejected,
			Rejection:     &trade.RejectionReason{Code: "inventory_full", ByPlayerID: "hero-sql-a"},
			Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected, ClosedAt: time.Unix(200, 0)},
			AuditTags:     []string{"needs_compensation"},
		},
		{
			SessionID:     "trade-sql-c",
			LeftPlayerID:  "hero-sql-a",
			RightPlayerID: "hero-sql-d",
			Status:        trade.StatusCompleted,
			Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCompleted, ClosedAt: time.Unix(300, 0)},
			AuditTags:     []string{"manual_review"},
		},
	}
	for _, record := range records {
		if err := repo.SaveTradeArchive(record); err != nil {
			t.Fatalf("save trade archive %s: %v", record.SessionID, err)
		}
	}

	window, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-sql-a",
		Status:   trade.StatusCompleted,
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("query trade archives: %v", err)
	}
	if window.Total != 2 || window.Offset != 0 || window.Limit != 1 || window.HasPrevious || !window.HasNext {
		t.Fatalf("expected sql trade archive query metadata, got %+v", window)
	}
	if len(window.Items) != 1 || window.Items[0].SessionID != "trade-sql-c" {
		t.Fatalf("expected latest completed sql archive for hero-sql-a, got %+v", window)
	}

	next, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-sql-a",
		Offset:   1,
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("query paged trade archives: %v", err)
	}
	if next.Total != 3 || next.Offset != 1 || next.Limit != 1 || !next.HasPrevious || !next.HasNext {
		t.Fatalf("expected paged sql trade archive metadata, got %+v", next)
	}
	if len(next.Items) != 1 || next.Items[0].SessionID != "trade-sql-b" {
		t.Fatalf("expected offset query to return second newest sql trade archive, got %+v", next)
	}

	filtered, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID:           "hero-sql-a",
		CloseReason:        trade.CloseReasonRejected,
		RejectionCode:      "inventory_full",
		RejectedByPlayerID: "hero-sql-a",
		AuditTag:           "needs_compensation",
		ClosedFrom:         time.Unix(150, 0),
		ClosedTo:           time.Unix(250, 0),
	})
	if err != nil {
		t.Fatalf("query filtered trade archives: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].SessionID != "trade-sql-b" {
		t.Fatalf("expected sql close reason and time range filter to return rejected archive, got %+v", filtered)
	}

	scanFirst, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-sql-a",
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("scan first sql trade archive page: %v", err)
	}
	if len(scanFirst.Items) != 1 || scanFirst.Items[0].SessionID != "trade-sql-c" || scanFirst.NextCursor == "" {
		t.Fatalf("expected first sql cursor page to return newest archive and next cursor, got %+v", scanFirst)
	}

	scanSecond, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-sql-a",
		Limit:    1,
		Cursor:   scanFirst.NextCursor,
	})
	if err != nil {
		t.Fatalf("scan second sql trade archive page: %v", err)
	}
	if len(scanSecond.Items) != 1 || scanSecond.Items[0].SessionID != "trade-sql-b" || scanSecond.NextCursor == "" {
		t.Fatalf("expected second sql cursor page to continue with middle archive, got %+v", scanSecond)
	}

	scanLast, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-sql-a",
		Limit:    1,
		Cursor:   scanSecond.NextCursor,
	})
	if err != nil {
		t.Fatalf("scan last sql trade archive page: %v", err)
	}
	if len(scanLast.Items) != 1 || scanLast.Items[0].SessionID != "trade-sql-a" || scanLast.NextCursor != "" || scanLast.HasNext {
		t.Fatalf("expected last sql cursor page to stop at oldest archive, got %+v", scanLast)
	}

	summary, err := repo.SummarizeTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-sql-a",
	})
	if err != nil {
		t.Fatalf("summarize sql trade archives: %v", err)
	}
	if summary.Total != 3 || summary.ByStatus[trade.StatusCompleted] != 2 || summary.ByCloseReason[trade.CloseReasonRejected] != 1 {
		t.Fatalf("expected sql trade archive summary counts, got %+v", summary)
	}
	if summary.ByRejectionCode["inventory_full"] != 1 {
		t.Fatalf("expected sql trade archive summary to include rejection code counts, got %+v", summary)
	}
	if summary.ByRejectedByPlayerID["hero-sql-a"] != 1 {
		t.Fatalf("expected sql trade archive summary to include rejector counts, got %+v", summary)
	}
	if summary.ByAuditTag["manual_review"] != 2 || summary.ByAuditTag["needs_compensation"] != 1 {
		t.Fatalf("expected sql trade archive summary to include audit tag counts, got %+v", summary)
	}
}

func TestClosedAuctionListingRepositorySavesAndLoadsListing(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewClosedAuctionListingRepository(db)
	if err != nil {
		t.Fatalf("new sql closed auction listing repo: %v", err)
	}

	original := auction.Listing{
		ID:         "auction-sql-1",
		SellerID:   "seller-sql",
		BuyerID:    "buyer-sql",
		ItemID:     "crystal",
		Quantity:   2,
		CurrencyID: "gold",
		Price:      120,
		Status:     auction.StatusSold,
		SaleResult: &auction.SaleResult{
			SellerID:       "seller-sql",
			BuyerID:        "buyer-sql",
			CurrencyID:     "gold",
			BuyerPayment:   120,
			SellerProceeds: 108,
		},
		ClosedAt: time.Unix(120, 0),
	}
	if err := repo.SaveClosedListing(original); err != nil {
		t.Fatalf("save closed listing: %v", err)
	}

	loaded, ok, err := repo.LoadClosedListing(original.ID)
	if err != nil {
		t.Fatalf("load closed listing: %v", err)
	}
	if !ok {
		t.Fatalf("expected saved closed listing to exist")
	}
	if loaded.ID != original.ID || loaded.Status != auction.StatusSold {
		t.Fatalf("unexpected loaded closed listing: %+v", loaded)
	}
	if loaded.SaleResult == nil || loaded.SaleResult.BuyerID != "buyer-sql" {
		t.Fatalf("expected sale result in loaded closed listing, got %+v", loaded)
	}
}

func TestClosedAuctionListingRepositoryQueriesBySellerStatusAndWindow(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewClosedAuctionListingRepository(db)
	if err != nil {
		t.Fatalf("new sql closed auction listing repo: %v", err)
	}

	listings := []auction.Listing{
		{
			ID:         "auction-sql-a",
			SellerID:   "seller-sql-a",
			BuyerID:    "buyer-sql-a",
			ItemID:     "ruby",
			Quantity:   1,
			CurrencyID: "gold",
			Price:      80,
			Status:     auction.StatusSold,
			ClosedAt:   time.Unix(100, 0),
			AuditTags:  []string{"manual_review"},
		},
		{
			ID:         "auction-sql-b",
			SellerID:   "seller-sql-a",
			ItemID:     "emerald",
			Quantity:   1,
			CurrencyID: "gold",
			Price:      90,
			Status:     auction.StatusCancelled,
			ClosedAt:   time.Unix(200, 0),
			AuditTags:  []string{"needs_compensation"},
		},
		{
			ID:         "auction-sql-c",
			SellerID:   "seller-sql-b",
			ItemID:     "sapphire",
			Quantity:   1,
			CurrencyID: "gold",
			Price:      120,
			Status:     auction.StatusSold,
			ClosedAt:   time.Unix(300, 0),
			AuditTags:  []string{"manual_review"},
		},
	}
	for _, listing := range listings {
		if err := repo.SaveClosedListing(listing); err != nil {
			t.Fatalf("save closed listing %s: %v", listing.ID, err)
		}
	}

	window, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-sql-a",
		Status:   auction.StatusSold,
	})
	if err != nil {
		t.Fatalf("query closed listings: %v", err)
	}
	if window.Total != 1 || window.Offset != 0 || window.Limit != 1 || window.HasPrevious || window.HasNext {
		t.Fatalf("expected sql closed listing query metadata, got %+v", window)
	}
	if len(window.Items) != 1 || window.Items[0].ID != "auction-sql-a" {
		t.Fatalf("expected seller/status query to return matching sql closed listing, got %+v", window)
	}

	next, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-sql-a",
		Offset:   1,
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("query paged closed listings: %v", err)
	}
	if next.Total != 2 || next.Offset != 1 || next.Limit != 1 || !next.HasPrevious || next.HasNext {
		t.Fatalf("expected paged sql closed listing metadata, got %+v", next)
	}
	if len(next.Items) != 1 || next.Items[0].ID != "auction-sql-a" {
		t.Fatalf("expected offset query to return second newest sql seller listing, got %+v", next)
	}

	filtered, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID:   "seller-sql-a",
		AuditTag:   "needs_compensation",
		ClosedFrom: time.Unix(150, 0),
		ClosedTo:   time.Unix(250, 0),
	})
	if err != nil {
		t.Fatalf("query filtered closed listings: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].ID != "auction-sql-b" {
		t.Fatalf("expected sql closed time range filter to return middle seller listing, got %+v", filtered)
	}

	scanFirst, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-sql-a",
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("scan first sql closed listing page: %v", err)
	}
	if len(scanFirst.Items) != 1 || scanFirst.Items[0].ID != "auction-sql-b" || scanFirst.NextCursor == "" {
		t.Fatalf("expected first sql cursor page to return newest seller listing and next cursor, got %+v", scanFirst)
	}

	scanSecond, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-sql-a",
		Limit:    1,
		Cursor:   scanFirst.NextCursor,
	})
	if err != nil {
		t.Fatalf("scan second sql closed listing page: %v", err)
	}
	if len(scanSecond.Items) != 1 || scanSecond.Items[0].ID != "auction-sql-a" || scanSecond.NextCursor != "" || scanSecond.HasNext {
		t.Fatalf("expected second sql cursor page to stop at oldest seller listing, got %+v", scanSecond)
	}

	summary, err := repo.SummarizeClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-sql-a",
	})
	if err != nil {
		t.Fatalf("summarize sql closed listings: %v", err)
	}
	if summary.Total != 2 || summary.ByStatus[auction.StatusCancelled] != 1 || summary.ByStatus[auction.StatusSold] != 1 {
		t.Fatalf("expected sql closed listing summary counts, got %+v", summary)
	}
	if summary.ByAuditTag["manual_review"] != 1 || summary.ByAuditTag["needs_compensation"] != 1 {
		t.Fatalf("expected sql closed listing summary to include audit tag counts, got %+v", summary)
	}
}

func TestCompensationTaskStoreSavesLoadsAndListsDueTasks(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewCompensationTaskStore(db)
	if err != nil {
		t.Fatalf("new sql compensation store: %v", err)
	}

	created, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-comp-sql",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-comp-sql", ShardID: "sql-a"},
		},
		SnapshotSave: &rt.PlayerSnapshotSaveRequest{
			PlayerID: "hero-comp-sql",
			Snapshot: rt.PlayerSnapshot{
				PlayerID: "hero-comp-sql",
				ZoneID:   "zone-sql",
				SceneID:  "scene-sql",
				Health:   44,
			},
		},
		Metadata: map[string]string{"source": "sql-test"},
	})
	if err != nil {
		t.Fatalf("create compensation task: %v", err)
	}

	loaded, ok := repo.LoadCompensationTask(created.ID)
	if !ok {
		t.Fatalf("expected saved compensation task to exist")
	}
	if loaded.PlayerID != "hero-comp-sql" || loaded.SnapshotSave == nil || loaded.SnapshotSave.Snapshot.SceneID != "scene-sql" {
		t.Fatalf("unexpected loaded compensation task: %+v", loaded)
	}

	due := repo.ListDueCompensationTasks(10, time.Now().Add(time.Second))
	if len(due) != 1 || due[0].ID != created.ID {
		t.Fatalf("expected one due compensation task, got %+v", due)
	}
}

func TestCompensationTaskStoreQueriesByShardKindStatusAndLimit(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewCompensationTaskStore(db)
	if err != nil {
		t.Fatalf("new sql compensation store: %v", err)
	}

	createdA, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-comp-sql-a",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-comp-sql-a", ShardID: "sql-a"},
		},
		CreatedAt:     time.Unix(100, 0),
		NextAttemptAt: time.Unix(100, 0),
	})
	if err != nil {
		t.Fatalf("create task A: %v", err)
	}
	if _, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     "trade_close",
		PlayerID: "hero-comp-sql-b",
		Targets: []rt.CompensationTarget{
			{Kind: "trade", ID: "hero-comp-sql-b", ShardID: "sql-b"},
		},
		CreatedAt:     time.Unix(200, 0),
		NextAttemptAt: time.Unix(200, 0),
	}); err != nil {
		t.Fatalf("create task B: %v", err)
	}
	createdC, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-comp-sql-c",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-comp-sql-c", ShardID: "sql-a"},
		},
		CreatedAt:     time.Unix(300, 0),
		NextAttemptAt: time.Unix(300, 0),
	})
	if err != nil {
		t.Fatalf("create task C: %v", err)
	}
	if err := repo.MarkCompensationTaskCompleted(createdC.ID); err != nil {
		t.Fatalf("mark task C completed: %v", err)
	}

	shardTasks := repo.QueryCompensationTasks(rt.CompensationTaskQuery{
		ShardID: "sql-a",
		Status:  rt.CompensationTaskStatusPending,
		Limit:   1,
	})
	if len(shardTasks) != 1 || shardTasks[0].ID != createdA.ID {
		t.Fatalf("expected shard query to return first pending sql-a task, got %+v", shardTasks)
	}

	kindTasks := repo.QueryCompensationTasks(rt.CompensationTaskQuery{Kind: "trade_close"})
	if len(kindTasks) != 1 || kindTasks[0].PlayerID != "hero-comp-sql-b" {
		t.Fatalf("expected kind query to return trade_close task, got %+v", kindTasks)
	}

	completedTasks := repo.QueryCompensationTasks(rt.CompensationTaskQuery{
		ShardID: "sql-a",
		Status:  rt.CompensationTaskStatusCompleted,
	})
	if len(completedTasks) != 1 || completedTasks[0].ID != createdC.ID {
		t.Fatalf("expected completed query to return task C, got %+v", completedTasks)
	}
}
