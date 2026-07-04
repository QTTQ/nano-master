package auction_test

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
)

type auctionListingStoreStub struct {
	saved []auction.Listing
}

func (s *auctionListingStoreStub) SaveClosedListing(listing auction.Listing) error {
	s.saved = append(s.saved, listing)
	return nil
}

type auctionAuditTagStrategyStub struct {
	tags []string
}

func (s auctionAuditTagStrategyStub) BuildAuditTags(auction.Listing) []string {
	return append([]string(nil), s.tags...)
}

func TestServiceListBuyCancelAndSnapshot(t *testing.T) {
	svc := auction.New()

	listing, err := svc.List(auction.Listing{
		SellerID:   "hero-a",
		ItemID:     "iron-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      88,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	if listing.Status != auction.StatusListed {
		t.Fatalf("expected listed status, got %+v", listing)
	}

	bought, err := svc.Buy(listing.ID, "hero-b")
	if err != nil {
		t.Fatalf("buy auction: %v", err)
	}
	if bought.Status != auction.StatusSold || bought.BuyerID != "hero-b" {
		t.Fatalf("expected sold listing, got %+v", bought)
	}

	cancelled, err := svc.List(auction.Listing{
		SellerID:   "hero-c",
		ItemID:     "apple",
		Quantity:   5,
		CurrencyID: "gold",
		Price:      10,
	})
	if err != nil {
		t.Fatalf("list second auction: %v", err)
	}
	cancelled, err = svc.Cancel(cancelled.ID, "hero-c")
	if err != nil {
		t.Fatalf("cancel auction: %v", err)
	}
	if cancelled.Status != auction.StatusCancelled {
		t.Fatalf("expected cancelled listing, got %+v", cancelled)
	}

	snapshot := svc.Snapshot()
	if len(snapshot) != 2 {
		t.Fatalf("expected 2 listings in snapshot, got %d", len(snapshot))
	}
}

func TestServiceListFreezesItemAndCancelRollsBack(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-a", "iron-sword", 1); err != nil {
		t.Fatalf("grant sword: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-a",
		ItemID:     "iron-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      88,
	})
	if err != nil {
		t.Fatalf("list auction with assets: %v", err)
	}
	if inv.Count("seller-a", "iron-sword") != 0 {
		t.Fatalf("expected sword frozen on list, got available %d", inv.Count("seller-a", "iron-sword"))
	}

	listing, err = svc.Cancel(listing.ID, "seller-a")
	if err != nil {
		t.Fatalf("cancel auction: %v", err)
	}
	if listing.Status != auction.StatusCancelled {
		t.Fatalf("expected cancelled listing, got %+v", listing)
	}
	if inv.Count("seller-a", "iron-sword") != 1 {
		t.Fatalf("expected sword rollback after cancel, got available %d", inv.Count("seller-a", "iron-sword"))
	}
}

func TestServiceBuySettlesSellerProceedsWithFee(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-b", "ruby", 2); err != nil {
		t.Fatalf("grant ruby: %v", err)
	}
	if err := eco.GrantCurrency("buyer-b", "gold", 200); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	svc.SetFeeRate(1000)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-b",
		ItemID:     "ruby",
		Quantity:   2,
		CurrencyID: "gold",
		Price:      150,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}

	listing, err = svc.Buy(listing.ID, "buyer-b")
	if err != nil {
		t.Fatalf("buy auction: %v", err)
	}
	if listing.Status != auction.StatusSold {
		t.Fatalf("expected sold listing, got %+v", listing)
	}
	if listing.FeeAmount != 15 || listing.SellerProceeds != 135 {
		t.Fatalf("expected fee 15 and proceeds 135, got %+v", listing)
	}
	if inv.Count("buyer-b", "ruby") != 2 {
		t.Fatalf("expected buyer receive 2 ruby, got %d", inv.Count("buyer-b", "ruby"))
	}
	if eco.Balance("buyer-b", "gold") != 50 {
		t.Fatalf("expected buyer gold 50 after purchase, got %d", eco.Balance("buyer-b", "gold"))
	}
	if eco.Balance("seller-b", "gold") != 135 {
		t.Fatalf("expected seller proceeds 135, got %d", eco.Balance("seller-b", "gold"))
	}
}

func TestServiceBuyStoresStructuredSaleResult(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-structured", "emerald", 1); err != nil {
		t.Fatalf("grant emerald: %v", err)
	}
	if err := eco.GrantCurrency("buyer-structured", "gold", 120); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	svc.SetFeeRate(500)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-structured",
		ItemID:     "emerald",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}

	listing, err = svc.Buy(listing.ID, "buyer-structured")
	if err != nil {
		t.Fatalf("buy auction: %v", err)
	}
	if listing.SaleResult == nil {
		t.Fatalf("expected structured sale result after buy")
	}
	if listing.SaleResult.BuyerID != "buyer-structured" || listing.SaleResult.SellerID != "seller-structured" {
		t.Fatalf("expected buyer/seller ids in sale result, got %+v", listing.SaleResult)
	}
	if listing.SaleResult.BuyerPayment != 100 || listing.SaleResult.FeeAmount != 5 || listing.SaleResult.SellerProceeds != 95 {
		t.Fatalf("expected payment=100 fee=5 proceeds=95, got %+v", listing.SaleResult)
	}
	if listing.SaleResult.CompletedAt.IsZero() {
		t.Fatalf("expected structured sale completion time")
	}
}

func TestServiceRepeatBuyBySameBuyerIsIdempotent(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-repeat", "sapphire", 1); err != nil {
		t.Fatalf("grant sapphire: %v", err)
	}
	if err := eco.GrantCurrency("buyer-repeat", "gold", 80); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	svc.SetFeeRate(1000)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-repeat",
		ItemID:     "sapphire",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      50,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}

	sold, err := svc.Buy(listing.ID, "buyer-repeat")
	if err != nil {
		t.Fatalf("first buy: %v", err)
	}
	if sold.SaleResult == nil {
		t.Fatalf("expected structured result on first buy")
	}
	firstClosedAt := sold.ClosedAt
	firstCompletedAt := sold.SaleResult.CompletedAt

	repeated, err := svc.Buy(listing.ID, "buyer-repeat")
	if err != nil {
		t.Fatalf("repeat buy by same buyer should be idempotent: %v", err)
	}
	if repeated.SaleResult == nil {
		t.Fatalf("expected structured result on repeated buy")
	}
	if !repeated.ClosedAt.Equal(firstClosedAt) || !repeated.SaleResult.CompletedAt.Equal(firstCompletedAt) {
		t.Fatalf("expected repeated buy to return same closed timestamps")
	}
	if eco.Balance("buyer-repeat", "gold") != 30 {
		t.Fatalf("expected buyer gold deducted once, got %d", eco.Balance("buyer-repeat", "gold"))
	}
	if eco.Balance("seller-repeat", "gold") != 45 {
		t.Fatalf("expected seller proceeds granted once, got %d", eco.Balance("seller-repeat", "gold"))
	}
	if inv.Count("buyer-repeat", "sapphire") != 1 {
		t.Fatalf("expected buyer receive item once, got %d", inv.Count("buyer-repeat", "sapphire"))
	}
}

func TestServiceBidAndCloseExpiredSettlesHighestBidder(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-bid", "phoenix-feather", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-a", "gold", 200); err != nil {
		t.Fatalf("grant bidder-a gold: %v", err)
	}
	if err := eco.GrantCurrency("bidder-b", "gold", 220); err != nil {
		t.Fatalf("grant bidder-b gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	svc.SetFeeRate(1000)
	svc.SetListingTTL(time.Second)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-bid",
		ItemID:     "phoenix-feather",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list bidding auction: %v", err)
	}

	listing, err = svc.Bid(listing.ID, "bidder-a", 120)
	if err != nil {
		t.Fatalf("first bid: %v", err)
	}
	if listing.Status != auction.StatusBidding || listing.HighestBidderID != "bidder-a" || listing.CurrentBid != 120 {
		t.Fatalf("expected first highest bidder, got %+v", listing)
	}
	if eco.Balance("bidder-a", "gold") != 80 || eco.FrozenBalance("bidder-a", "gold") != 120 {
		t.Fatalf("expected bidder-a gold frozen after bid")
	}

	listing, err = svc.Bid(listing.ID, "bidder-b", 140)
	if err != nil {
		t.Fatalf("second bid: %v", err)
	}
	if listing.HighestBidderID != "bidder-b" || listing.CurrentBid != 140 {
		t.Fatalf("expected bidder-b highest bid, got %+v", listing)
	}
	if eco.Balance("bidder-a", "gold") != 200 || eco.FrozenBalance("bidder-a", "gold") != 0 {
		t.Fatalf("expected bidder-a frozen gold released after overbid")
	}

	expired, err := svc.CloseExpired(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("close expired auctions: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 closed listing, got %d", len(expired))
	}
	if expired[0].Status != auction.StatusSold || expired[0].BuyerID != "bidder-b" {
		t.Fatalf("expected sold listing to highest bidder, got %+v", expired[0])
	}
	if inv.Count("bidder-b", "phoenix-feather") != 1 {
		t.Fatalf("expected highest bidder to receive item, got %d", inv.Count("bidder-b", "phoenix-feather"))
	}
	if eco.Balance("bidder-b", "gold") != 80 {
		t.Fatalf("expected bidder-b gold after settlement 80, got %d", eco.Balance("bidder-b", "gold"))
	}
	if eco.Balance("seller-bid", "gold") != 126 {
		t.Fatalf("expected seller proceeds 126 after fee, got %d", eco.Balance("seller-bid", "gold"))
	}
}

func TestServiceSearchFiltersBySellerAndItem(t *testing.T) {
	svc := auction.New()

	if _, err := svc.List(auction.Listing{
		SellerID:   "seller-search-a",
		ItemID:     "iron-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      88,
	}); err != nil {
		t.Fatalf("list iron-sword: %v", err)
	}
	if _, err := svc.List(auction.Listing{
		SellerID:   "seller-search-b",
		ItemID:     "ruby",
		Quantity:   2,
		CurrencyID: "gold",
		Price:      60,
	}); err != nil {
		t.Fatalf("list ruby: %v", err)
	}
	if _, err := svc.List(auction.Listing{
		SellerID:   "seller-search-a",
		ItemID:     "ruby",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      40,
	}); err != nil {
		t.Fatalf("list second ruby: %v", err)
	}

	bySeller, err := svc.Search(auction.SearchQuery{SellerID: "seller-search-a"})
	if err != nil {
		t.Fatalf("search by seller: %v", err)
	}
	if len(bySeller) != 2 {
		t.Fatalf("expected 2 seller-search-a listings, got %d", len(bySeller))
	}

	byItem, err := svc.Search(auction.SearchQuery{ItemID: "ruby"})
	if err != nil {
		t.Fatalf("search by item: %v", err)
	}
	if len(byItem) != 2 {
		t.Fatalf("expected 2 ruby listings, got %d", len(byItem))
	}
}

func TestServiceCloseExpiredWithoutBidsReturnsItemToSeller(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-expire", "ancient-map", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	svc.SetListingTTL(time.Second)
	_, err := svc.List(auction.Listing{
		SellerID:   "seller-expire",
		ItemID:     "ancient-map",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      40,
	})
	if err != nil {
		t.Fatalf("list expiring auction: %v", err)
	}
	if inv.Count("seller-expire", "ancient-map") != 0 {
		t.Fatalf("expected item frozen while listed")
	}

	expired, err := svc.CloseExpired(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("close expired auctions: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 expired listing, got %d", len(expired))
	}
	if expired[0].Status != auction.StatusCancelled {
		t.Fatalf("expected expired listing to flow back as cancelled, got %+v", expired[0])
	}
	if inv.Count("seller-expire", "ancient-map") != 1 {
		t.Fatalf("expected item returned to seller after flow back, got %d", inv.Count("seller-expire", "ancient-map"))
	}
}

func TestServiceSearchFiltersByMarketScope(t *testing.T) {
	svc := auction.New()

	if _, err := svc.List(auction.Listing{
		SellerID:   "seller-market-a",
		MarketID:   "world-1",
		ItemID:     "storm-gem",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      55,
	}); err != nil {
		t.Fatalf("list world-1 storm-gem: %v", err)
	}
	if _, err := svc.List(auction.Listing{
		SellerID:   "seller-market-b",
		MarketID:   "world-2",
		ItemID:     "storm-gem",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      65,
	}); err != nil {
		t.Fatalf("list world-2 storm-gem: %v", err)
	}

	filtered, err := svc.Search(auction.SearchQuery{
		MarketID: "world-1",
		ItemID:   "storm-gem",
	})
	if err != nil {
		t.Fatalf("search by market scope: %v", err)
	}
	if len(filtered) != 1 {
		t.Fatalf("expected 1 world-1 listing, got %d", len(filtered))
	}
	if filtered[0].SellerID != "seller-market-a" || filtered[0].MarketID != "world-1" {
		t.Fatalf("expected world-1 listing, got %+v", filtered[0])
	}
}

func TestServiceBuyPersistsClosedListingWhenSold(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-persist", "emerald", 1); err != nil {
		t.Fatalf("grant emerald: %v", err)
	}
	if err := eco.GrantCurrency("buyer-persist", "gold", 120); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	store := &auctionListingStoreStub{}
	setter, ok := any(svc).(interface {
		SetClosedListingStore(auction.ClosedListingStore)
	})
	if !ok {
		t.Fatalf("expected auction service to expose closed listing store setter")
	}
	setter.SetClosedListingStore(store)

	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-persist",
		ItemID:     "emerald",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	listing, err = svc.Buy(listing.ID, "buyer-persist")
	if err != nil {
		t.Fatalf("buy auction: %v", err)
	}
	if listing.Status != auction.StatusSold {
		t.Fatalf("expected sold listing, got %+v", listing)
	}
	if len(store.saved) != 1 {
		t.Fatalf("expected one persisted closed listing, got %d", len(store.saved))
	}
	if store.saved[0].ID != listing.ID || store.saved[0].Status != auction.StatusSold {
		t.Fatalf("expected persisted sold listing, got %+v", store.saved[0])
	}
	if store.saved[0].SaleResult == nil || store.saved[0].SaleResult.BuyerID != "buyer-persist" {
		t.Fatalf("expected persisted sale result, got %+v", store.saved[0])
	}
}

func TestServiceSearchSortsByPriceDescending(t *testing.T) {
	svc := auction.New()

	for _, listing := range []auction.Listing{
		{SellerID: "seller-sort-a", ItemID: "moon-crystal", Quantity: 1, CurrencyID: "gold", Price: 45},
		{SellerID: "seller-sort-b", ItemID: "moon-crystal", Quantity: 1, CurrencyID: "gold", Price: 90},
		{SellerID: "seller-sort-c", ItemID: "moon-crystal", Quantity: 1, CurrencyID: "gold", Price: 60},
	} {
		if _, err := svc.List(listing); err != nil {
			t.Fatalf("list sorting fixture: %v", err)
		}
	}

	results, err := svc.Search(auction.SearchQuery{
		ItemID:    "moon-crystal",
		SortBy:    auction.SortByPrice,
		SortOrder: auction.SortOrderDesc,
	})
	if err != nil {
		t.Fatalf("search sorted by price desc: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 sorted results, got %d", len(results))
	}
	if results[0].Price != 90 || results[1].Price != 60 || results[2].Price != 45 {
		t.Fatalf("expected descending prices 90,60,45 got %+v", results)
	}
}

func TestServiceSearchSupportsOffsetAndLimitWindow(t *testing.T) {
	svc := auction.New()

	for _, listing := range []auction.Listing{
		{SellerID: "seller-page-a", ItemID: "sun-shard", Quantity: 1, CurrencyID: "gold", Price: 10},
		{SellerID: "seller-page-b", ItemID: "sun-shard", Quantity: 1, CurrencyID: "gold", Price: 20},
		{SellerID: "seller-page-c", ItemID: "sun-shard", Quantity: 1, CurrencyID: "gold", Price: 30},
		{SellerID: "seller-page-d", ItemID: "sun-shard", Quantity: 1, CurrencyID: "gold", Price: 40},
	} {
		if _, err := svc.List(listing); err != nil {
			t.Fatalf("list paging fixture: %v", err)
		}
	}

	results, err := svc.Search(auction.SearchQuery{
		ItemID: "sun-shard",
		SortBy: auction.SortByPrice,
		Limit:  2,
		Offset: 1,
	})
	if err != nil {
		t.Fatalf("search paged window: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 paged results, got %d", len(results))
	}
	if results[0].Price != 20 || results[1].Price != 30 {
		t.Fatalf("expected window prices 20,30 got %+v", results)
	}
}

func TestServiceSearchPageReturnsWindowMetadataAndTotal(t *testing.T) {
	svc := auction.New()

	for _, listing := range []auction.Listing{
		{SellerID: "seller-meta-a", ItemID: "star-fragment", Quantity: 1, CurrencyID: "gold", Price: 10},
		{SellerID: "seller-meta-b", ItemID: "star-fragment", Quantity: 1, CurrencyID: "gold", Price: 20},
		{SellerID: "seller-meta-c", ItemID: "star-fragment", Quantity: 1, CurrencyID: "gold", Price: 30},
		{SellerID: "seller-meta-d", ItemID: "star-fragment", Quantity: 1, CurrencyID: "gold", Price: 40},
	} {
		if _, err := svc.List(listing); err != nil {
			t.Fatalf("list metadata fixture: %v", err)
		}
	}

	page, err := svc.SearchPage(auction.SearchQuery{
		ItemID: "star-fragment",
		SortBy: auction.SortByPrice,
		Offset: 1,
		Limit:  2,
	})
	if err != nil {
		t.Fatalf("search page with metadata: %v", err)
	}
	if page.Total != 4 {
		t.Fatalf("expected total 4, got %d", page.Total)
	}
	if page.Offset != 1 || page.Limit != 2 {
		t.Fatalf("expected offset=1 limit=2, got %+v", page)
	}
	if !page.HasPrevious || !page.HasNext {
		t.Fatalf("expected both previous and next page flags, got %+v", page)
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected 2 page items, got %d", len(page.Items))
	}
	if page.Items[0].Price != 20 || page.Items[1].Price != 30 {
		t.Fatalf("expected page item prices 20,30 got %+v", page.Items)
	}
}

func TestServiceSearchPagePastEndStillReturnsTotalMetadata(t *testing.T) {
	svc := auction.New()

	for _, listing := range []auction.Listing{
		{SellerID: "seller-past-a", ItemID: "rift-core", Quantity: 1, CurrencyID: "gold", Price: 15},
		{SellerID: "seller-past-b", ItemID: "rift-core", Quantity: 1, CurrencyID: "gold", Price: 25},
	} {
		if _, err := svc.List(listing); err != nil {
			t.Fatalf("list past-end fixture: %v", err)
		}
	}

	page, err := svc.SearchPage(auction.SearchQuery{
		ItemID: "rift-core",
		SortBy: auction.SortByPrice,
		Offset: 5,
		Limit:  2,
	})
	if err != nil {
		t.Fatalf("search page past end: %v", err)
	}
	if page.Total != 2 {
		t.Fatalf("expected total 2, got %d", page.Total)
	}
	if page.Offset != 5 || page.Limit != 2 {
		t.Fatalf("expected offset=5 limit=2, got %+v", page)
	}
	if !page.HasPrevious {
		t.Fatalf("expected previous page flag for out-of-range window, got %+v", page)
	}
	if page.HasNext {
		t.Fatalf("expected no next page for out-of-range window, got %+v", page)
	}
	if len(page.Items) != 0 {
		t.Fatalf("expected no page items past end, got %d", len(page.Items))
	}
}

func TestServiceSearchFiltersByHighestBidder(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-bidder-a", "ember-core", 1); err != nil {
		t.Fatalf("grant first fixture item: %v", err)
	}
	if err := inv.Grant("seller-bidder-b", "ember-core", 1); err != nil {
		t.Fatalf("grant second fixture item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-filter-a", "gold", 200); err != nil {
		t.Fatalf("grant bidder-filter-a gold: %v", err)
	}
	if err := eco.GrantCurrency("bidder-filter-b", "gold", 200); err != nil {
		t.Fatalf("grant bidder-filter-b gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	first, err := svc.List(auction.Listing{
		SellerID:   "seller-bidder-a",
		ItemID:     "ember-core",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      40,
	})
	if err != nil {
		t.Fatalf("list first bidding fixture: %v", err)
	}
	second, err := svc.List(auction.Listing{
		SellerID:   "seller-bidder-b",
		ItemID:     "ember-core",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      50,
	})
	if err != nil {
		t.Fatalf("list second bidding fixture: %v", err)
	}
	if _, err := svc.Bid(first.ID, "bidder-filter-a", 60); err != nil {
		t.Fatalf("bid on first listing: %v", err)
	}
	if _, err := svc.Bid(second.ID, "bidder-filter-b", 70); err != nil {
		t.Fatalf("bid on second listing: %v", err)
	}

	results, err := svc.Search(auction.SearchQuery{
		ItemID:   "ember-core",
		BidderID: "bidder-filter-b",
	})
	if err != nil {
		t.Fatalf("search by highest bidder: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 listing for bidder-filter-b, got %d", len(results))
	}
	if results[0].ID != second.ID || results[0].HighestBidderID != "bidder-filter-b" {
		t.Fatalf("expected second listing for bidder-filter-b, got %+v", results[0])
	}
}

func TestServiceBuyRejectsSellerSelfPurchase(t *testing.T) {
	svc := auction.New()

	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-self-buy",
		ItemID:     "ancient-key",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      99,
	})
	if err != nil {
		t.Fatalf("list self-buy fixture: %v", err)
	}

	if _, err := svc.Buy(listing.ID, "seller-self-buy"); !errors.Is(err, auction.ErrSelfPurchase) {
		t.Fatalf("expected ErrSelfPurchase, got %v", err)
	}
}

func TestServiceWithdrawBidReleasesFrozenCurrency(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-withdraw", "storm-seal", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-withdraw", "gold", 200); err != nil {
		t.Fatalf("grant bidder gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-withdraw",
		ItemID:     "storm-seal",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      60,
	})
	if err != nil {
		t.Fatalf("list withdraw fixture: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-withdraw", 90); err != nil {
		t.Fatalf("bid fixture: %v", err)
	}
	if eco.Balance("bidder-withdraw", "gold") != 110 || eco.FrozenBalance("bidder-withdraw", "gold") != 90 {
		t.Fatalf("expected bidder gold frozen after bid")
	}

	withdrawn, err := svc.WithdrawBid(listing.ID, "bidder-withdraw")
	if err != nil {
		t.Fatalf("withdraw bid: %v", err)
	}
	if withdrawn.Status != auction.StatusListed {
		t.Fatalf("expected listing status return to listed, got %+v", withdrawn)
	}
	if withdrawn.HighestBidderID != "" || withdrawn.CurrentBid != 0 {
		t.Fatalf("expected highest bidder and current bid cleared, got %+v", withdrawn)
	}
	if eco.Balance("bidder-withdraw", "gold") != 200 || eco.FrozenBalance("bidder-withdraw", "gold") != 0 {
		t.Fatalf("expected bidder frozen gold fully released after withdraw")
	}
}

func TestServiceWithdrawBidRemovesHighestBidderFromSearchView(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-view-a", "moon-ticket", 1); err != nil {
		t.Fatalf("grant first seller item: %v", err)
	}
	if err := inv.Grant("seller-view-b", "moon-ticket", 1); err != nil {
		t.Fatalf("grant second seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-view", "gold", 300); err != nil {
		t.Fatalf("grant bidder gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	first, err := svc.List(auction.Listing{
		SellerID:   "seller-view-a",
		ItemID:     "moon-ticket",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      40,
	})
	if err != nil {
		t.Fatalf("list first view fixture: %v", err)
	}
	second, err := svc.List(auction.Listing{
		SellerID:   "seller-view-b",
		ItemID:     "moon-ticket",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      45,
	})
	if err != nil {
		t.Fatalf("list second view fixture: %v", err)
	}
	if _, err := svc.Bid(first.ID, "bidder-view", 55); err != nil {
		t.Fatalf("bid first listing: %v", err)
	}
	if _, err := svc.Bid(second.ID, "bidder-view", 65); err != nil {
		t.Fatalf("bid second listing: %v", err)
	}

	results, err := svc.Search(auction.SearchQuery{BidderID: "bidder-view", ItemID: "moon-ticket"})
	if err != nil {
		t.Fatalf("search before withdraw: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected highest bidder search to show both listings before withdraw, got %+v", results)
	}

	if _, err := svc.WithdrawBid(second.ID, "bidder-view"); err != nil {
		t.Fatalf("withdraw second listing bid: %v", err)
	}

	results, err = svc.Search(auction.SearchQuery{BidderID: "bidder-view", ItemID: "moon-ticket"})
	if err != nil {
		t.Fatalf("search after withdraw: %v", err)
	}
	if len(results) != 1 || results[0].ID != first.ID {
		t.Fatalf("expected only first listing remain in highest bidder view after withdraw, got %+v", results)
	}
}

func TestServiceWithdrawBidRestoresPreviousHighestBid(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-restore", "sun-emblem", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-restore-a", "gold", 200); err != nil {
		t.Fatalf("grant bidder-restore-a gold: %v", err)
	}
	if err := eco.GrantCurrency("bidder-restore-b", "gold", 220); err != nil {
		t.Fatalf("grant bidder-restore-b gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-restore",
		ItemID:     "sun-emblem",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list restore fixture: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-restore-a", 120); err != nil {
		t.Fatalf("first bid: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-restore-b", 140); err != nil {
		t.Fatalf("second bid: %v", err)
	}

	withdrawn, err := svc.WithdrawBid(listing.ID, "bidder-restore-b")
	if err != nil {
		t.Fatalf("withdraw highest bid: %v", err)
	}
	if withdrawn.Status != auction.StatusBidding {
		t.Fatalf("expected listing remain bidding after restoring second highest, got %+v", withdrawn)
	}
	if withdrawn.HighestBidderID != "bidder-restore-a" || withdrawn.CurrentBid != 120 {
		t.Fatalf("expected previous highest bid restored, got %+v", withdrawn)
	}
}

func TestServiceWithdrawBidRestoresFrozenCurrencyToPreviousHighestBidder(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-freeze-restore", "star-badge", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-freeze-a", "gold", 200); err != nil {
		t.Fatalf("grant bidder-freeze-a gold: %v", err)
	}
	if err := eco.GrantCurrency("bidder-freeze-b", "gold", 220); err != nil {
		t.Fatalf("grant bidder-freeze-b gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-freeze-restore",
		ItemID:     "star-badge",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list freeze restore fixture: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-freeze-a", 120); err != nil {
		t.Fatalf("first bid: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-freeze-b", 140); err != nil {
		t.Fatalf("second bid: %v", err)
	}
	if eco.Balance("bidder-freeze-a", "gold") != 200 || eco.FrozenBalance("bidder-freeze-a", "gold") != 0 {
		t.Fatalf("expected first bidder funds released after overbid")
	}

	if _, err := svc.WithdrawBid(listing.ID, "bidder-freeze-b"); err != nil {
		t.Fatalf("withdraw highest bid: %v", err)
	}
	if eco.Balance("bidder-freeze-b", "gold") != 220 || eco.FrozenBalance("bidder-freeze-b", "gold") != 0 {
		t.Fatalf("expected withdrawn highest bidder funds released, got balance=%d frozen=%d",
			eco.Balance("bidder-freeze-b", "gold"), eco.FrozenBalance("bidder-freeze-b", "gold"))
	}
	if eco.Balance("bidder-freeze-a", "gold") != 80 || eco.FrozenBalance("bidder-freeze-a", "gold") != 120 {
		t.Fatalf("expected previous highest bidder funds re-frozen after restore, got balance=%d frozen=%d",
			eco.Balance("bidder-freeze-a", "gold"), eco.FrozenBalance("bidder-freeze-a", "gold"))
	}
}

func TestServiceCloseExpiredSettlesRestoredPreviousHighestBid(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-expire-restore", "aurora-token", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-expire-a", "gold", 200); err != nil {
		t.Fatalf("grant bidder-expire-a gold: %v", err)
	}
	if err := eco.GrantCurrency("bidder-expire-b", "gold", 220); err != nil {
		t.Fatalf("grant bidder-expire-b gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	svc.SetListingTTL(time.Second)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-expire-restore",
		ItemID:     "aurora-token",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list expire restore fixture: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-expire-a", 120); err != nil {
		t.Fatalf("first bid: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-expire-b", 140); err != nil {
		t.Fatalf("second bid: %v", err)
	}
	if _, err := svc.WithdrawBid(listing.ID, "bidder-expire-b"); err != nil {
		t.Fatalf("withdraw highest bid: %v", err)
	}

	expired, err := svc.CloseExpired(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("close expired after restore: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 closed listing, got %d", len(expired))
	}
	if expired[0].Status != auction.StatusSold || expired[0].BuyerID != "bidder-expire-a" || expired[0].CurrentBid != 120 {
		t.Fatalf("expected restored previous highest bidder settlement, got %+v", expired[0])
	}
	if inv.Count("bidder-expire-a", "aurora-token") != 1 {
		t.Fatalf("expected restored highest bidder receive item, got %d", inv.Count("bidder-expire-a", "aurora-token"))
	}
	if eco.Balance("bidder-expire-a", "gold") != 80 || eco.FrozenBalance("bidder-expire-a", "gold") != 0 {
		t.Fatalf("expected restored highest bidder gold consumed on settle, got balance=%d frozen=%d",
			eco.Balance("bidder-expire-a", "gold"), eco.FrozenBalance("bidder-expire-a", "gold"))
	}
}

func TestServiceBidSnapshotShowsRestoredActiveBidChain(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-snapshot", "nebula-stamp", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("bidder-snapshot-a", "gold", 200); err != nil {
		t.Fatalf("grant bidder-snapshot-a gold: %v", err)
	}
	if err := eco.GrantCurrency("bidder-snapshot-b", "gold", 220); err != nil {
		t.Fatalf("grant bidder-snapshot-b gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-snapshot",
		ItemID:     "nebula-stamp",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list snapshot fixture: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-snapshot-a", 120); err != nil {
		t.Fatalf("first bid: %v", err)
	}
	if _, err := svc.Bid(listing.ID, "bidder-snapshot-b", 140); err != nil {
		t.Fatalf("second bid: %v", err)
	}
	if _, err := svc.WithdrawBid(listing.ID, "bidder-snapshot-b"); err != nil {
		t.Fatalf("withdraw highest bid: %v", err)
	}

	snapshot, err := svc.BidSnapshot(listing.ID)
	if err != nil {
		t.Fatalf("bid snapshot: %v", err)
	}
	if snapshot.ListingID != listing.ID || snapshot.HighestBidderID != "bidder-snapshot-a" || snapshot.CurrentBid != 120 {
		t.Fatalf("expected restored highest bid summary in snapshot, got %+v", snapshot)
	}
	if len(snapshot.ActiveBids) != 1 || snapshot.ActiveBids[0].BidderID != "bidder-snapshot-a" || snapshot.ActiveBids[0].Amount != 120 {
		t.Fatalf("expected one active restored bid in snapshot, got %+v", snapshot.ActiveBids)
	}
	if len(snapshot.History) != 2 {
		t.Fatalf("expected two history entries in snapshot, got %+v", snapshot.History)
	}
	if snapshot.History[1].BidderID != "bidder-snapshot-b" || snapshot.History[1].Active {
		t.Fatalf("expected withdrawn highest bid remain in history as inactive, got %+v", snapshot.History[1])
	}
}

func TestServiceSearchFiltersByPriceRange(t *testing.T) {
	svc := auction.New()

	for _, listing := range []auction.Listing{
		{SellerID: "seller-range-a", ItemID: "void-stone", Quantity: 1, CurrencyID: "gold", Price: 15},
		{SellerID: "seller-range-b", ItemID: "void-stone", Quantity: 1, CurrencyID: "gold", Price: 35},
		{SellerID: "seller-range-c", ItemID: "void-stone", Quantity: 1, CurrencyID: "gold", Price: 55},
	} {
		if _, err := svc.List(listing); err != nil {
			t.Fatalf("list range fixture: %v", err)
		}
	}

	results, err := svc.Search(auction.SearchQuery{
		ItemID:   "void-stone",
		MinPrice: 20,
		MaxPrice: 40,
		SortBy:   auction.SortByPrice,
	})
	if err != nil {
		t.Fatalf("search by price range: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 listing in price range, got %d", len(results))
	}
	if results[0].Price != 35 {
		t.Fatalf("expected price 35 listing, got %+v", results[0])
	}
}

func TestServiceSetAuditTagsPersistsIntoClosedListingStore(t *testing.T) {
	store := &auctionListingStoreStub{}
	svc := auction.New()
	svc.SetClosedListingStore(store)

	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-audit",
		ItemID:     "audit-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      45,
	})
	if err != nil {
		t.Fatalf("list audit fixture: %v", err)
	}
	if _, err := svc.Cancel(listing.ID, "seller-audit"); err != nil {
		t.Fatalf("cancel audit fixture: %v", err)
	}

	tagged, err := svc.SetAuditTags(listing.ID, []string{"manual_review", "", "manual_review", "needs_compensation"})
	if err != nil {
		t.Fatalf("set listing audit tags: %v", err)
	}
	if len(tagged.AuditTags) != 2 || tagged.AuditTags[0] != "manual_review" || tagged.AuditTags[1] != "needs_compensation" {
		t.Fatalf("expected normalized listing audit tags, got %+v", tagged.AuditTags)
	}
	if len(store.saved) == 0 {
		t.Fatalf("expected closed listing store writes after tagging closed listing")
	}
	last := store.saved[len(store.saved)-1]
	if len(last.AuditTags) != 2 || last.AuditTags[0] != "manual_review" || last.AuditTags[1] != "needs_compensation" {
		t.Fatalf("expected closed listing store refresh to carry audit tags, got %+v", last.AuditTags)
	}
}

func TestServiceClosedListingAppliesDefaultAuditTagStrategy(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-auto", "audit-blade", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("buyer-auto", "gold", 100); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	store := &auctionListingStoreStub{}
	svc := auction.NewWithAssets(inv, eco)
	svc.SetClosedListingStore(store)
	svc.SetFeeRate(1000)

	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-auto",
		ItemID:     "audit-blade",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      50,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	if _, err := svc.Buy(listing.ID, "buyer-auto"); err != nil {
		t.Fatalf("buy auction: %v", err)
	}

	last := store.saved[len(store.saved)-1]
	for _, tag := range []string{"completed", "taxed"} {
		found := false
		for _, candidate := range last.AuditTags {
			if candidate == tag {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected persisted closed listing to include auto tag %q, got %+v", tag, last.AuditTags)
		}
	}
}

func TestServiceSetAuditTagStrategyOverridesDefaultAuctionRules(t *testing.T) {
	store := &auctionListingStoreStub{}
	svc := auction.New()
	svc.SetClosedListingStore(store)
	svc.SetAuditTagStrategy(auctionAuditTagStrategyStub{tags: []string{"custom_auction_tag"}})

	listing, err := svc.List(auction.Listing{
		SellerID:   "seller-custom",
		ItemID:     "audit-orb",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      20,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	if _, err := svc.Cancel(listing.ID, "seller-custom"); err != nil {
		t.Fatalf("cancel auction: %v", err)
	}

	last := store.saved[len(store.saved)-1]
	if len(last.AuditTags) != 1 || last.AuditTags[0] != "custom_auction_tag" {
		t.Fatalf("expected custom auction audit tag strategy to replace default tags, got %+v", last.AuditTags)
	}
}

func TestServiceSearchFiltersByMultipleStatuses(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("seller-status-a", "status-sword", 1); err != nil {
		t.Fatalf("grant seller-status-a item: %v", err)
	}
	if err := inv.Grant("seller-status-b", "status-sword", 1); err != nil {
		t.Fatalf("grant seller-status-b item: %v", err)
	}
	if err := inv.Grant("seller-status-c", "status-sword", 1); err != nil {
		t.Fatalf("grant seller-status-c item: %v", err)
	}
	if err := eco.GrantCurrency("buyer-status", "gold", 200); err != nil {
		t.Fatalf("grant buyer-status gold: %v", err)
	}

	svc := auction.NewWithAssets(inv, eco)
	listed, err := svc.List(auction.Listing{
		SellerID:   "seller-status-a",
		ItemID:     "status-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      30,
	})
	if err != nil {
		t.Fatalf("list listed fixture: %v", err)
	}
	bidding, err := svc.List(auction.Listing{
		SellerID:   "seller-status-b",
		ItemID:     "status-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      40,
	})
	if err != nil {
		t.Fatalf("list bidding fixture: %v", err)
	}
	if _, err := svc.Bid(bidding.ID, "buyer-status", 50); err != nil {
		t.Fatalf("bid bidding fixture: %v", err)
	}
	cancelled, err := svc.List(auction.Listing{
		SellerID:   "seller-status-c",
		ItemID:     "status-sword",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      60,
	})
	if err != nil {
		t.Fatalf("list cancelled fixture: %v", err)
	}
	if _, err := svc.Cancel(cancelled.ID, "seller-status-c"); err != nil {
		t.Fatalf("cancel cancelled fixture: %v", err)
	}

	results, err := svc.Search(auction.SearchQuery{
		ItemID:   "status-sword",
		Statuses: []auction.Status{auction.StatusListed, auction.StatusBidding},
		SortBy:   auction.SortByPrice,
	})
	if err != nil {
		t.Fatalf("search by multiple statuses: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 active status listings, got %d", len(results))
	}
	if results[0].ID != listed.ID || results[1].ID != bidding.ID {
		t.Fatalf("expected listed and bidding results, got %+v", results)
	}
}
