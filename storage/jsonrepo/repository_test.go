package jsonrepo_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/mail"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/skills"
	"github.com/QTTQ/nano-masterai/stats"
	"github.com/QTTQ/nano-masterai/storage/jsonrepo"
	"github.com/QTTQ/nano-masterai/trade"
)

func TestInventoryRepositorySavesAndLoadsSnapshot(t *testing.T) {
	repo := jsonrepo.NewInventoryRepository(filepath.Join(t.TempDir(), "inventory"))

	original := []inventory.ItemStack{
		{ItemID: "gold", Quantity: 100},
		{ItemID: "potion", Quantity: 3},
	}
	if err := repo.SaveSnapshot("hero-1", original); err != nil {
		t.Fatalf("save inventory snapshot: %v", err)
	}

	loaded, err := repo.Snapshot("hero-1")
	if err != nil {
		t.Fatalf("load inventory snapshot: %v", err)
	}
	if len(loaded) != 2 || loaded[0].ItemID != "gold" || loaded[1].Quantity != 3 {
		t.Fatalf("unexpected loaded inventory snapshot: %+v", loaded)
	}
}

func TestInventoryRepositorySaveVersionedIncrementsAndConflicts(t *testing.T) {
	repo := jsonrepo.NewInventoryRepository(filepath.Join(t.TempDir(), "inventory-versioned"))

	version, err := repo.SaveSnapshotVersioned("hero-version", []inventory.ItemStack{
		{ItemID: "gold", Quantity: 100},
	}, 0)
	if err != nil {
		t.Fatalf("save versioned inventory snapshot: %v", err)
	}
	if version != 1 {
		t.Fatalf("expected saved inventory version 1, got %d", version)
	}

	loaded, loadedVersion, err := repo.SnapshotVersion("hero-version")
	if err != nil {
		t.Fatalf("load versioned inventory snapshot: %v", err)
	}
	if loadedVersion != 1 {
		t.Fatalf("expected loaded inventory version 1, got %d", loadedVersion)
	}
	if len(loaded) != 1 || loaded[0].ItemID != "gold" || loaded[0].Quantity != 100 {
		t.Fatalf("unexpected versioned inventory snapshot: %+v", loaded)
	}

	version, err = repo.SaveSnapshotVersioned("hero-version", []inventory.ItemStack{
		{ItemID: "gold", Quantity: 120},
	}, 1)
	if err != nil {
		t.Fatalf("save second versioned inventory snapshot: %v", err)
	}
	if version != 2 {
		t.Fatalf("expected saved inventory version 2, got %d", version)
	}

	if _, err := repo.SaveSnapshotVersioned("hero-version", []inventory.ItemStack{
		{ItemID: "gold", Quantity: 150},
	}, 1); err != inventory.ErrInventoryVersionConflict {
		t.Fatalf("expected inventory version conflict, got %v", err)
	}
}

func TestMailRepositorySavesInboxAndTemplateCatalog(t *testing.T) {
	repo := jsonrepo.NewMailRepository(filepath.Join(t.TempDir(), "mail"))

	if err := repo.SaveInbox("hero-mail", []mail.Message{
		{
			ID:      "mail-1",
			Subject: "hello",
			Body:    "world",
			SentAt:  time.Unix(1, 0),
		},
	}); err != nil {
		t.Fatalf("save mail inbox: %v", err)
	}
	if err := repo.SaveTemplates([]mail.Template{
		{
			ID:              "welcome",
			SubjectTemplate: "hello {{name}}",
			BodyTemplate:    "gift {{count}}",
			Attachments: []inventory.ItemStack{
				{ItemID: "gold", Quantity: 10},
			},
		},
	}); err != nil {
		t.Fatalf("save mail templates: %v", err)
	}

	inbox, err := repo.Inbox("hero-mail")
	if err != nil {
		t.Fatalf("load mail inbox: %v", err)
	}
	if len(inbox) != 1 || inbox[0].ID != "mail-1" {
		t.Fatalf("unexpected loaded mail inbox: %+v", inbox)
	}

	templates, err := repo.LoadTemplates()
	if err != nil {
		t.Fatalf("load mail templates: %v", err)
	}
	if len(templates) != 1 || templates[0].ID != "welcome" || templates[0].Attachments[0].Quantity != 10 {
		t.Fatalf("unexpected loaded mail templates: %+v", templates)
	}
}

func TestStatsRepositorySavesAndLoadsSnapshot(t *testing.T) {
	repo := jsonrepo.NewStatsRepository(filepath.Join(t.TempDir(), "stats"))

	original := map[string]stats.Value{
		"attack": {Base: 8, Current: 12},
		"mana":   {Base: 20, Current: 15},
	}
	if err := repo.SaveSnapshot("hero-1", original); err != nil {
		t.Fatalf("save stats snapshot: %v", err)
	}

	loaded, err := repo.Snapshot("hero-1")
	if err != nil {
		t.Fatalf("load stats snapshot: %v", err)
	}
	if loaded["attack"].Current != 12 || loaded["mana"].Base != 20 {
		t.Fatalf("unexpected loaded stats snapshot: %+v", loaded)
	}
}

func TestSkillsRepositorySavesAndLoadsProfile(t *testing.T) {
	repo := jsonrepo.NewSkillsRepository(filepath.Join(t.TempDir(), "skills"))

	original := skills.Profile{
		Learned: map[string]skills.Entry{
			"fireball": {SkillID: "fireball", Level: 2},
		},
		Hotbar: map[int]string{
			1: "fireball",
		},
	}
	if err := repo.SaveProfile("hero-1", original); err != nil {
		t.Fatalf("save skills profile: %v", err)
	}

	loaded, err := repo.Profile("hero-1")
	if err != nil {
		t.Fatalf("load skills profile: %v", err)
	}
	if loaded.Learned["fireball"].Level != 2 || loaded.Hotbar[1] != "fireball" {
		t.Fatalf("unexpected loaded skills profile: %+v", loaded)
	}
}

func TestPlayerSnapshotRepositorySaveVersionedIncrementsAndConflicts(t *testing.T) {
	repo := jsonrepo.NewPlayerSnapshotRepository(filepath.Join(t.TempDir(), "snapshots"))

	saved, err := repo.SaveVersioned("hero-version", rt.PlayerSnapshot{
		PlayerID: "hero-version",
		ZoneID:   "zone-1",
		SceneID:  "scene-1",
		Health:   20,
	}, 0)
	if err != nil {
		t.Fatalf("save versioned snapshot: %v", err)
	}
	if saved.Version != 1 {
		t.Fatalf("expected saved version 1, got %d", saved.Version)
	}

	saved, err = repo.SaveVersioned("hero-version", saved, 1)
	if err != nil {
		t.Fatalf("save second versioned snapshot: %v", err)
	}
	if saved.Version != 2 {
		t.Fatalf("expected saved version 2, got %d", saved.Version)
	}

	if _, err := repo.SaveVersioned("hero-version", saved, 1); err != rt.ErrPlayerSnapshotVersionConflict {
		t.Fatalf("expected version conflict, got %v", err)
	}
}

func TestTradeArchiveRepositorySavesAndLoadsArchive(t *testing.T) {
	repo := jsonrepo.NewTradeArchiveRepository(filepath.Join(t.TempDir(), "trade-archives"))

	original := trade.ArchiveRecord{
		SessionID:     "trade-archive-1",
		LeftPlayerID:  "trade-left-a",
		RightPlayerID: "trade-right-a",
		Status:        trade.StatusCompleted,
		Closure: &trade.ClosureSnapshot{
			Reason:     trade.CloseReasonCompleted,
			ClosedAt:   time.Unix(300, 0),
			LeftFrozen: trade.Offer{Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 2}}},
		},
		Settlement: &trade.Settlement{
			CompletedAt: time.Unix(300, 0),
			LeftToRight: trade.Offer{Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 2}}},
		},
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
	if loaded.SessionID != original.SessionID || loaded.Status != trade.StatusCompleted {
		t.Fatalf("unexpected loaded trade archive: %+v", loaded)
	}
	if loaded.LeftPlayerID != "trade-left-a" || loaded.RightPlayerID != "trade-right-a" {
		t.Fatalf("expected participant ids in loaded trade archive, got %+v", loaded)
	}
	if loaded.Settlement == nil || len(loaded.Settlement.LeftToRight.Items) != 1 {
		t.Fatalf("expected settlement in loaded trade archive, got %+v", loaded)
	}
}

func TestTradeArchiveRepositoryQueriesByPlayerStatusAndWindow(t *testing.T) {
	repo := jsonrepo.NewTradeArchiveRepository(filepath.Join(t.TempDir(), "trade-archive-query"))

	records := []trade.ArchiveRecord{
		{
			SessionID:     "trade-archive-a",
			LeftPlayerID:  "hero-json-a",
			RightPlayerID: "hero-json-b",
			Status:        trade.StatusCompleted,
			Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCompleted, ClosedAt: time.Unix(100, 0)},
			AuditTags:     []string{"manual_review"},
		},
		{
			SessionID:     "trade-archive-b",
			LeftPlayerID:  "hero-json-a",
			RightPlayerID: "hero-json-c",
			Status:        trade.StatusRejected,
			Rejection:     &trade.RejectionReason{Code: "inventory_full", ByPlayerID: "hero-json-c"},
			Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected, ClosedAt: time.Unix(200, 0)},
			AuditTags:     []string{"needs_compensation"},
		},
		{
			SessionID:     "trade-archive-c",
			LeftPlayerID:  "hero-json-d",
			RightPlayerID: "hero-json-a",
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
		PlayerID: "hero-json-a",
		Status:   trade.StatusCompleted,
		Offset:   0,
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("query trade archives: %v", err)
	}
	if window.Total != 2 || window.Offset != 0 || window.Limit != 1 || window.HasPrevious || !window.HasNext {
		t.Fatalf("expected trade archive query metadata, got %+v", window)
	}
	if len(window.Items) != 1 || window.Items[0].SessionID != "trade-archive-c" {
		t.Fatalf("expected latest completed trade archive for hero-json-a, got %+v", window)
	}

	next, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-json-a",
		Offset:   1,
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("query paged trade archives: %v", err)
	}
	if next.Total != 3 || next.Offset != 1 || next.Limit != 1 || !next.HasPrevious || !next.HasNext {
		t.Fatalf("expected paged trade archive metadata, got %+v", next)
	}
	if len(next.Items) != 1 || next.Items[0].SessionID != "trade-archive-b" {
		t.Fatalf("expected offset query to return second newest trade archive, got %+v", next)
	}

	filtered, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID:           "hero-json-a",
		CloseReason:        trade.CloseReasonRejected,
		RejectionCode:      "inventory_full",
		RejectedByPlayerID: "hero-json-c",
		AuditTag:           "needs_compensation",
		ClosedFrom:         time.Unix(150, 0),
		ClosedTo:           time.Unix(250, 0),
	})
	if err != nil {
		t.Fatalf("query filtered trade archives: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].SessionID != "trade-archive-b" {
		t.Fatalf("expected close reason and time range filter to return rejected archive, got %+v", filtered)
	}

	scanFirst, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-json-a",
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("scan first trade archive page: %v", err)
	}
	if len(scanFirst.Items) != 1 || scanFirst.Items[0].SessionID != "trade-archive-c" || scanFirst.NextCursor == "" {
		t.Fatalf("expected first cursor page to return newest archive and next cursor, got %+v", scanFirst)
	}

	scanSecond, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-json-a",
		Limit:    1,
		Cursor:   scanFirst.NextCursor,
	})
	if err != nil {
		t.Fatalf("scan second trade archive page: %v", err)
	}
	if len(scanSecond.Items) != 1 || scanSecond.Items[0].SessionID != "trade-archive-b" || scanSecond.NextCursor == "" {
		t.Fatalf("expected second cursor page to continue with middle archive, got %+v", scanSecond)
	}

	scanLast, err := repo.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-json-a",
		Limit:    1,
		Cursor:   scanSecond.NextCursor,
	})
	if err != nil {
		t.Fatalf("scan last trade archive page: %v", err)
	}
	if len(scanLast.Items) != 1 || scanLast.Items[0].SessionID != "trade-archive-a" || scanLast.NextCursor != "" || scanLast.HasNext {
		t.Fatalf("expected last cursor page to stop at oldest archive, got %+v", scanLast)
	}

	summary, err := repo.SummarizeTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "hero-json-a",
	})
	if err != nil {
		t.Fatalf("summarize trade archives: %v", err)
	}
	if summary.Total != 3 || summary.ByStatus[trade.StatusCompleted] != 2 || summary.ByCloseReason[trade.CloseReasonRejected] != 1 {
		t.Fatalf("expected trade archive summary counts, got %+v", summary)
	}
	if summary.ByRejectionCode["inventory_full"] != 1 {
		t.Fatalf("expected trade archive summary to include rejection code counts, got %+v", summary)
	}
	if summary.ByRejectedByPlayerID["hero-json-c"] != 1 {
		t.Fatalf("expected trade archive summary to include rejector counts, got %+v", summary)
	}
	if summary.ByAuditTag["manual_review"] != 2 || summary.ByAuditTag["needs_compensation"] != 1 {
		t.Fatalf("expected trade archive summary to include audit tag counts, got %+v", summary)
	}
}

func TestClosedAuctionListingRepositorySavesAndLoadsListing(t *testing.T) {
	repo := jsonrepo.NewClosedAuctionListingRepository(filepath.Join(t.TempDir(), "auction-closed"))

	original := auction.Listing{
		ID:         "auction-closed-1",
		SellerID:   "seller-json",
		BuyerID:    "buyer-json",
		ItemID:     "ruby",
		Quantity:   1,
		Status:     auction.StatusSold,
		CurrencyID: "gold",
		Price:      80,
		SaleResult: &auction.SaleResult{
			SellerID:       "seller-json",
			BuyerID:        "buyer-json",
			CurrencyID:     "gold",
			BuyerPayment:   80,
			SellerProceeds: 72,
		},
		ClosedAt: time.Unix(120, 0),
	}
	if err := repo.SaveClosedListing(original); err != nil {
		t.Fatalf("save closed auction listing: %v", err)
	}

	loaded, ok, err := repo.LoadClosedListing(original.ID)
	if err != nil {
		t.Fatalf("load closed auction listing: %v", err)
	}
	if !ok {
		t.Fatalf("expected saved closed listing to exist")
	}
	if loaded.ID != original.ID || loaded.Status != auction.StatusSold {
		t.Fatalf("unexpected loaded closed listing: %+v", loaded)
	}
	if loaded.SaleResult == nil || loaded.SaleResult.BuyerID != "buyer-json" {
		t.Fatalf("expected sale result in loaded closed listing, got %+v", loaded)
	}
}

func TestClosedAuctionListingRepositoryQueriesBySellerStatusAndWindow(t *testing.T) {
	repo := jsonrepo.NewClosedAuctionListingRepository(filepath.Join(t.TempDir(), "auction-closed-query"))

	listings := []auction.Listing{
		{
			ID:         "auction-json-a",
			SellerID:   "seller-json-a",
			BuyerID:    "buyer-json-a",
			ItemID:     "ruby",
			Quantity:   1,
			CurrencyID: "gold",
			Price:      80,
			Status:     auction.StatusSold,
			ClosedAt:   time.Unix(100, 0),
			AuditTags:  []string{"manual_review"},
		},
		{
			ID:         "auction-json-b",
			SellerID:   "seller-json-a",
			ItemID:     "emerald",
			Quantity:   1,
			CurrencyID: "gold",
			Price:      90,
			Status:     auction.StatusCancelled,
			ClosedAt:   time.Unix(200, 0),
			AuditTags:  []string{"needs_compensation"},
		},
		{
			ID:         "auction-json-c",
			SellerID:   "seller-json-b",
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
		SellerID: "seller-json-a",
		Status:   auction.StatusSold,
	})
	if err != nil {
		t.Fatalf("query closed listings: %v", err)
	}
	if window.Total != 1 || window.Offset != 0 || window.Limit != 1 || window.HasPrevious || window.HasNext {
		t.Fatalf("expected closed listing query metadata, got %+v", window)
	}
	if len(window.Items) != 1 || window.Items[0].ID != "auction-json-a" {
		t.Fatalf("expected seller/status query to return matching closed listing, got %+v", window)
	}

	next, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-json-a",
		Offset:   1,
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("query paged closed listings: %v", err)
	}
	if next.Total != 2 || next.Offset != 1 || next.Limit != 1 || !next.HasPrevious || next.HasNext {
		t.Fatalf("expected paged closed listing metadata, got %+v", next)
	}
	if len(next.Items) != 1 || next.Items[0].ID != "auction-json-a" {
		t.Fatalf("expected offset query to return second newest seller listing, got %+v", next)
	}

	filtered, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID:   "seller-json-a",
		AuditTag:   "needs_compensation",
		ClosedFrom: time.Unix(150, 0),
		ClosedTo:   time.Unix(250, 0),
	})
	if err != nil {
		t.Fatalf("query filtered closed listings: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].ID != "auction-json-b" {
		t.Fatalf("expected closed time range filter to return middle seller listing, got %+v", filtered)
	}

	scanFirst, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-json-a",
		Limit:    1,
	})
	if err != nil {
		t.Fatalf("scan first closed listing page: %v", err)
	}
	if len(scanFirst.Items) != 1 || scanFirst.Items[0].ID != "auction-json-b" || scanFirst.NextCursor == "" {
		t.Fatalf("expected first cursor page to return newest seller listing and next cursor, got %+v", scanFirst)
	}

	scanSecond, err := repo.QueryClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-json-a",
		Limit:    1,
		Cursor:   scanFirst.NextCursor,
	})
	if err != nil {
		t.Fatalf("scan second closed listing page: %v", err)
	}
	if len(scanSecond.Items) != 1 || scanSecond.Items[0].ID != "auction-json-a" || scanSecond.NextCursor != "" || scanSecond.HasNext {
		t.Fatalf("expected second cursor page to stop at oldest seller listing, got %+v", scanSecond)
	}

	summary, err := repo.SummarizeClosedListings(rt.ClosedAuctionListingQuery{
		SellerID: "seller-json-a",
	})
	if err != nil {
		t.Fatalf("summarize closed listings: %v", err)
	}
	if summary.Total != 2 || summary.ByStatus[auction.StatusCancelled] != 1 || summary.ByStatus[auction.StatusSold] != 1 {
		t.Fatalf("expected closed listing summary counts, got %+v", summary)
	}
	if summary.ByAuditTag["manual_review"] != 1 || summary.ByAuditTag["needs_compensation"] != 1 {
		t.Fatalf("expected closed listing summary to include audit tag counts, got %+v", summary)
	}
}

func TestCompensationTaskStoreSavesLoadsAndListsDueTasks(t *testing.T) {
	repo := jsonrepo.NewCompensationTaskStore(filepath.Join(t.TempDir(), "compensation"))

	created, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-comp-json",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-comp-json", ShardID: "json-a"},
		},
		SnapshotSave: &rt.PlayerSnapshotSaveRequest{
			PlayerID: "hero-comp-json",
			Snapshot: rt.PlayerSnapshot{
				PlayerID: "hero-comp-json",
				ZoneID:   "zone-json",
				SceneID:  "scene-json",
				Health:   33,
			},
		},
		Metadata: map[string]string{"source": "json-test"},
	})
	if err != nil {
		t.Fatalf("create compensation task: %v", err)
	}

	loaded, ok := repo.LoadCompensationTask(created.ID)
	if !ok {
		t.Fatalf("expected saved compensation task to exist")
	}
	if loaded.PlayerID != "hero-comp-json" || loaded.SnapshotSave == nil || loaded.SnapshotSave.Snapshot.SceneID != "scene-json" {
		t.Fatalf("unexpected loaded compensation task: %+v", loaded)
	}

	due := repo.ListDueCompensationTasks(10, time.Now().Add(time.Second))
	if len(due) != 1 || due[0].ID != created.ID {
		t.Fatalf("expected one due compensation task, got %+v", due)
	}
}

func TestCompensationTaskStoreQueriesByShardKindStatusAndLimit(t *testing.T) {
	repo := jsonrepo.NewCompensationTaskStore(filepath.Join(t.TempDir(), "compensation-query"))

	createdA, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-comp-json-a",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-comp-json-a", ShardID: "json-a"},
		},
		CreatedAt:     time.Unix(100, 0),
		NextAttemptAt: time.Unix(100, 0),
	})
	if err != nil {
		t.Fatalf("create task A: %v", err)
	}
	if _, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     "trade_close",
		PlayerID: "hero-comp-json-b",
		Targets: []rt.CompensationTarget{
			{Kind: "trade", ID: "hero-comp-json-b", ShardID: "json-b"},
		},
		CreatedAt:     time.Unix(200, 0),
		NextAttemptAt: time.Unix(200, 0),
	}); err != nil {
		t.Fatalf("create task B: %v", err)
	}
	createdC, err := repo.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-comp-json-c",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-comp-json-c", ShardID: "json-a"},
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
		ShardID: "json-a",
		Status:  rt.CompensationTaskStatusPending,
		Limit:   1,
	})
	if len(shardTasks) != 1 || shardTasks[0].ID != createdA.ID {
		t.Fatalf("expected shard query to return first pending json-a task, got %+v", shardTasks)
	}

	kindTasks := repo.QueryCompensationTasks(rt.CompensationTaskQuery{Kind: "trade_close"})
	if len(kindTasks) != 1 || kindTasks[0].PlayerID != "hero-comp-json-b" {
		t.Fatalf("expected kind query to return trade_close task, got %+v", kindTasks)
	}

	completedTasks := repo.QueryCompensationTasks(rt.CompensationTaskQuery{
		ShardID: "json-a",
		Status:  rt.CompensationTaskStatusCompleted,
	})
	if len(completedTasks) != 1 || completedTasks[0].ID != createdC.ID {
		t.Fatalf("expected completed query to return task C, got %+v", completedTasks)
	}
}
