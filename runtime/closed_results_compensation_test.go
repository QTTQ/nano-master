package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/storage/jsonrepo"
	"github.com/QTTQ/nano-masterai/trade"
)

type runtimeTradeArchiveRepositoryStub struct {
	failSave error
	saved    map[string]trade.ArchiveRecord
}

func (s *runtimeTradeArchiveRepositoryStub) SaveTradeArchive(record trade.ArchiveRecord) error {
	if s.failSave != nil {
		return s.failSave
	}
	if s.saved == nil {
		s.saved = map[string]trade.ArchiveRecord{}
	}
	s.saved[record.SessionID] = record
	return nil
}

func (s *runtimeTradeArchiveRepositoryStub) LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error) {
	record, ok := s.saved[sessionID]
	return record, ok, nil
}

func (s *runtimeTradeArchiveRepositoryStub) QueryTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveQueryResult, error) {
	result := make([]trade.ArchiveRecord, 0, len(s.saved))
	for _, record := range s.saved {
		if query.PlayerID != "" && record.LeftPlayerID != query.PlayerID && record.RightPlayerID != query.PlayerID {
			continue
		}
		if query.Status != "" && record.Status != query.Status {
			continue
		}
		if query.RejectionCode != "" {
			if record.Rejection == nil || record.Rejection.Code != query.RejectionCode {
				continue
			}
		}
		if query.RejectedByPlayerID != "" {
			if record.Rejection == nil || record.Rejection.ByPlayerID != query.RejectedByPlayerID {
				continue
			}
		}
		if query.AuditTag != "" && !runtimeHasAuditTag(record.AuditTags, query.AuditTag) {
			continue
		}
		result = append(result, record)
	}
	limit := query.Limit
	if limit <= 0 {
		limit = len(result)
	}
	return rt.TradeArchiveQueryResult{Items: result, Total: len(result), Offset: query.Offset, Limit: limit}, nil
}

func (s *runtimeTradeArchiveRepositoryStub) SummarizeTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveSummary, error) {
	result, err := s.QueryTradeArchives(query)
	if err != nil {
		return rt.TradeArchiveSummary{}, err
	}
	summary := rt.TradeArchiveSummary{
		Total:                result.Total,
		ByStatus:             map[trade.Status]int{},
		ByCloseReason:        map[trade.CloseReason]int{},
		ByRejectionCode:      map[string]int{},
		ByRejectedByPlayerID: map[string]int{},
		ByAuditTag:           map[string]int{},
	}
	for _, record := range result.Items {
		summary.ByStatus[record.Status]++
		if record.Closure != nil {
			summary.ByCloseReason[record.Closure.Reason]++
		}
		if record.Rejection != nil && record.Rejection.Code != "" {
			summary.ByRejectionCode[record.Rejection.Code]++
		}
		if record.Rejection != nil && record.Rejection.ByPlayerID != "" {
			summary.ByRejectedByPlayerID[record.Rejection.ByPlayerID]++
		}
		for _, tag := range runtimeUniqueAuditTags(record.AuditTags) {
			summary.ByAuditTag[tag]++
		}
	}
	return summary, nil
}

type runtimeClosedAuctionListingRepositoryStub struct {
	failSave error
	saved    map[string]auction.Listing
}

func (s *runtimeClosedAuctionListingRepositoryStub) SaveClosedListing(listing auction.Listing) error {
	if s.failSave != nil {
		return s.failSave
	}
	if s.saved == nil {
		s.saved = map[string]auction.Listing{}
	}
	s.saved[listing.ID] = listing
	return nil
}

func (s *runtimeClosedAuctionListingRepositoryStub) LoadClosedListing(listingID string) (auction.Listing, bool, error) {
	listing, ok := s.saved[listingID]
	return listing, ok, nil
}

func (s *runtimeClosedAuctionListingRepositoryStub) QueryClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingQueryResult, error) {
	result := make([]auction.Listing, 0, len(s.saved))
	for _, listing := range s.saved {
		if query.SellerID != "" && listing.SellerID != query.SellerID {
			continue
		}
		if query.BuyerID != "" && listing.BuyerID != query.BuyerID {
			continue
		}
		if query.MarketID != "" && listing.MarketID != query.MarketID {
			continue
		}
		if query.Status != "" && listing.Status != query.Status {
			continue
		}
		if query.AuditTag != "" && !runtimeHasAuditTag(listing.AuditTags, query.AuditTag) {
			continue
		}
		result = append(result, listing)
	}
	limit := query.Limit
	if limit <= 0 {
		limit = len(result)
	}
	return rt.ClosedAuctionListingQueryResult{Items: result, Total: len(result), Offset: query.Offset, Limit: limit}, nil
}

func (s *runtimeClosedAuctionListingRepositoryStub) SummarizeClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingSummary, error) {
	result, err := s.QueryClosedListings(query)
	if err != nil {
		return rt.ClosedAuctionListingSummary{}, err
	}
	summary := rt.ClosedAuctionListingSummary{
		Total:      result.Total,
		ByStatus:   map[auction.Status]int{},
		ByAuditTag: map[string]int{},
	}
	for _, listing := range result.Items {
		summary.ByStatus[listing.Status]++
		for _, tag := range runtimeUniqueAuditTags(listing.AuditTags) {
			summary.ByAuditTag[tag]++
		}
	}
	return summary, nil
}

func runtimeHasAuditTag(tags []string, target string) bool {
	for _, tag := range tags {
		if tag == target {
			return true
		}
	}
	return false
}

func runtimeUniqueAuditTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

func TestRuntimeSummarizeClosedResultDashboardAggregatesTradeAndAuctionSummaries(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-dashboard-a": {
				SessionID:     "trade-dashboard-a",
				LeftPlayerID:  "dashboard-player",
				RightPlayerID: "other-player",
				Status:        trade.StatusCompleted,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCompleted},
				AuditTags:     []string{"manual_review", "needs_compensation"},
			},
			"trade-dashboard-b": {
				SessionID:     "trade-dashboard-b",
				LeftPlayerID:  "dashboard-player",
				RightPlayerID: "other-player-2",
				Status:        trade.StatusCancelled,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCancelled},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-dashboard-a": {
				ID:        "auction-dashboard-a",
				SellerID:  "dashboard-player",
				Status:    auction.StatusSold,
				AuditTags: []string{"manual_review"},
			},
			"auction-dashboard-b": {
				ID:        "auction-dashboard-b",
				SellerID:  "dashboard-player",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"needs_compensation"},
			},
		},
	}

	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	summary, err := r.SummarizeClosedResultDashboard(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{PlayerID: "dashboard-player"},
		Auction: rt.ClosedAuctionListingQuery{SellerID: "dashboard-player"},
	})
	if err != nil {
		t.Fatalf("summarize closed result dashboard: %v", err)
	}
	if summary.GeneratedAt.IsZero() {
		t.Fatalf("expected dashboard summary generated time, got %+v", summary)
	}
	if summary.Trade.Total != 2 || summary.Auction.Total != 2 || summary.TotalClosedResults != 4 {
		t.Fatalf("expected dashboard summary to aggregate totals 2/2/4, got %+v", summary)
	}
	if summary.Trade.ByStatus[trade.StatusCompleted] != 1 || summary.Trade.ByCloseReason[trade.CloseReasonCancelled] != 1 {
		t.Fatalf("expected dashboard summary to keep trade breakdown, got %+v", summary.Trade)
	}
	if summary.Auction.ByStatus[auction.StatusSold] != 1 || summary.Auction.ByStatus[auction.StatusCancelled] != 1 {
		t.Fatalf("expected dashboard summary to keep auction breakdown, got %+v", summary.Auction)
	}
	if summary.Trade.ByAuditTag["manual_review"] != 2 || summary.Auction.ByAuditTag["needs_compensation"] != 1 {
		t.Fatalf("expected dashboard summary to keep audit tag breakdown, got trade=%+v auction=%+v", summary.Trade, summary.Auction)
	}
	if summary.ByAuditTag["manual_review"] != 3 || summary.ByAuditTag["needs_compensation"] != 2 {
		t.Fatalf("expected dashboard summary to aggregate audit tags across tracks, got %+v", summary.ByAuditTag)
	}
}

func TestClosedResultDashboardSummaryMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultDashboardSummary{})
	if err != nil {
		t.Fatalf("marshal empty closed result dashboard summary: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"trade",
		"auction",
		"totalClosedResults",
		"total",
		"byStatus",
		"byCloseReason",
		"byRejectionCode",
		"byRejectedByPlayerId",
		"byAuditTag",
	} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected closed result dashboard summary json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"trade\":{\"total\":0,\"byStatus\":{},\"byCloseReason\":{},\"byRejectionCode\":{},\"byRejectedByPlayerId\":{},\"byAuditTag\":{}}") {
		t.Fatalf("expected empty dashboard trade summary to keep stable audit tag map, got %s", payload)
	}
	if !strings.Contains(payload, "\"auction\":{\"total\":0,\"byStatus\":{},\"byAuditTag\":{}}") {
		t.Fatalf("expected empty dashboard auction summary to keep stable empty maps, got %s", payload)
	}
	if !strings.Contains(payload, "\"totalClosedResults\":0") {
		t.Fatalf("expected empty dashboard summary to keep totalClosedResults, got %s", payload)
	}
	if !strings.Contains(payload, "\"byAuditTag\":{}") {
		t.Fatalf("expected empty dashboard summary to keep top-level audit tag map, got %s", payload)
	}
}

func TestClosedResultDashboardSummaryMarshalJSONKeepsStableNonEmptyContract(t *testing.T) {
	generatedAt := time.Date(2026, time.June, 26, 12, 30, 45, 0, time.UTC)
	data, err := json.Marshal(rt.ClosedResultDashboardSummary{
		GeneratedAt: generatedAt,
		Trade: rt.TradeArchiveSummary{
			Total: 3,
			ByStatus: map[trade.Status]int{
				trade.StatusCompleted: 2,
				trade.StatusCancelled: 1,
			},
			ByCloseReason: map[trade.CloseReason]int{
				trade.CloseReasonCompleted: 2,
				trade.CloseReasonCancelled: 1,
			},
			ByRejectionCode: map[string]int{
				"inventory_full": 1,
			},
			ByRejectedByPlayerID: map[string]int{
				"player-b": 1,
			},
			ByAuditTag: map[string]int{
				"manual_review": 2,
			},
		},
		Auction: rt.ClosedAuctionListingSummary{
			Total: 2,
			ByStatus: map[auction.Status]int{
				auction.StatusSold:      1,
				auction.StatusCancelled: 1,
			},
			ByAuditTag: map[string]int{
				"needs_compensation": 1,
			},
		},
		TotalClosedResults: 5,
		ByAuditTag: map[string]int{
			"manual_review":      2,
			"needs_compensation": 1,
		},
	})
	if err != nil {
		t.Fatalf("marshal non-empty closed result dashboard summary: %v", err)
	}

	payload := string(data)
	if !strings.Contains(payload, "\"generatedAt\":\"2026-06-26T12:30:45Z\"") ||
		!strings.Contains(payload, "\"totalClosedResults\":5") ||
		!strings.Contains(payload, "\"completed\":2") ||
		!strings.Contains(payload, "\"cancelled\":1") ||
		!strings.Contains(payload, "\"inventory_full\":1") ||
		!strings.Contains(payload, "\"player-b\":1") ||
		!strings.Contains(payload, "\"manual_review\":2") ||
		!strings.Contains(payload, "\"needs_compensation\":1") ||
		!strings.Contains(payload, "\"sold\":1") {
		t.Fatalf("expected non-empty dashboard summary json to keep stable nested summary fields, got %s", payload)
	}
}

func TestClosedResultDashboardProfileSummaryMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultDashboardProfileSummary{})
	if err != nil {
		t.Fatalf("marshal empty closed result dashboard profile summary: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"totalClosedResults",
		"dominantAuditTag",
		"dominantAuditTagCount",
		"topAuditTags",
	} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected dashboard profile summary json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"topAuditTags\":[]") {
		t.Fatalf("expected empty dashboard profile summary to keep empty topAuditTags array, got %s", payload)
	}
}

func TestClosedResultDashboardProfileSummaryMarshalJSONKeepsStableNonEmptyContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultDashboardProfileSummary{
		GeneratedAt:           time.Date(2026, time.June, 26, 16, 0, 0, 0, time.UTC),
		TotalClosedResults:    4,
		DominantAuditTag:      "manual_review",
		DominantAuditTagCount: 3,
		TopAuditTags: []rt.ClosedResultDashboardTagCount{
			{Tag: "manual_review", Count: 3},
			{Tag: "needs_compensation", Count: 1},
		},
	})
	if err != nil {
		t.Fatalf("marshal non-empty closed result dashboard profile summary: %v", err)
	}

	payload := string(data)
	if !strings.Contains(payload, "\"generatedAt\":\"2026-06-26T16:00:00Z\"") ||
		!strings.Contains(payload, "\"dominantAuditTag\":\"manual_review\"") ||
		!strings.Contains(payload, "\"dominantAuditTagCount\":3") ||
		!strings.Contains(payload, "\"tag\":\"needs_compensation\"") {
		t.Fatalf("expected non-empty dashboard profile summary to keep stable main theme fields, got %s", payload)
	}
}

func TestClosedResultTagBatchMutationSummaryMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchMutationSummary{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch mutation summary: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"addedTags",
		"removedTags",
		"tradeUpdated",
		"auctionUpdated",
		"totalUpdated",
		"tradeSessionIds",
		"auctionListingIds",
	} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected closed result tag batch mutation summary json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"addedTags\":[]") ||
		!strings.Contains(payload, "\"removedTags\":[]") ||
		!strings.Contains(payload, "\"tradeSessionIds\":[]") ||
		!strings.Contains(payload, "\"auctionListingIds\":[]") {
		t.Fatalf("expected empty closed result tag batch mutation summary to keep stable empty arrays, got %s", payload)
	}
}

func TestClosedResultTagBatchProfileSummaryMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchProfileSummary{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch profile summary: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"totalMutations",
		"totalUpdated",
		"tradeUpdated",
		"auctionUpdated",
		"dominantActionMode",
		"dominantActionTag",
		"dominantActionCount",
		"topActions",
		"alertThemes",
	} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected closed result tag batch profile summary json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"topActions\":[]") || !strings.Contains(payload, "\"alertThemes\":[]") {
		t.Fatalf("expected empty closed result tag batch profile summary to keep stable empty arrays, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendWindowMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendWindow{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend window: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"version",
		"totalProfiles",
		"baselineTotalUpdated",
		"latestTotalUpdated",
		"baselineDominantCount",
		"latestDominantCount",
		"conclusion",
		"alertThemes",
		"points",
	} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected closed result tag batch trend window json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"alertThemes\":[]") || !strings.Contains(payload, "\"points\":[]") {
		t.Fatalf("expected empty closed result tag batch trend window to keep stable empty arrays, got %s", payload)
	}
}

func TestRuntimeTradeArchiveSummarySupportsRejectionCodeFilteringAndAggregation(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-rejection-a": {
				SessionID:     "trade-rejection-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Rejection:     &trade.RejectionReason{Code: "inventory_full", ByPlayerID: "player-b"},
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review", "manual_review"},
			},
			"trade-rejection-b": {
				SessionID:     "trade-rejection-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusRejected,
				Rejection:     &trade.RejectionReason{Code: "inventory_full", ByPlayerID: "player-c"},
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"needs_compensation"},
			},
			"trade-rejection-c": {
				SessionID:     "trade-rejection-c",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-d",
				Status:        trade.StatusRejected,
				Rejection:     &trade.RejectionReason{Code: "manual_cancel", ByPlayerID: "player-c"},
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)

	filtered, err := r.QueryTradeArchives(rt.TradeArchiveQuery{
		PlayerID:      "player-a",
		Status:        trade.StatusRejected,
		RejectionCode: "inventory_full",
	})
	if err != nil {
		t.Fatalf("query trade archives by rejection code: %v", err)
	}
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected two rejected archives for inventory_full, got %+v", filtered)
	}

	summary, err := r.SummarizeTradeArchives(rt.TradeArchiveQuery{
		PlayerID: "player-a",
		Status:   trade.StatusRejected,
	})
	if err != nil {
		t.Fatalf("summarize rejected trade archives: %v", err)
	}
	if summary.Total != 3 || summary.ByRejectionCode["inventory_full"] != 2 || summary.ByRejectionCode["manual_cancel"] != 1 {
		t.Fatalf("expected rejected trade summary to include rejection code breakdown, got %+v", summary)
	}
	if summary.ByRejectedByPlayerID["player-c"] != 2 || summary.ByRejectedByPlayerID["player-b"] != 1 {
		t.Fatalf("expected rejected trade summary to include rejected-by-player breakdown, got %+v", summary)
	}
	if summary.ByAuditTag["manual_review"] != 2 || summary.ByAuditTag["needs_compensation"] != 1 {
		t.Fatalf("expected rejected trade summary to include audit tag breakdown, got %+v", summary)
	}
}

func TestRuntimeTradeArchiveSummarySupportsRejectorFilteringAndAggregation(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-rejector-a": {
				SessionID:     "trade-rejector-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Rejection:     &trade.RejectionReason{Code: "inventory_full", ByPlayerID: "player-b"},
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
			"trade-rejector-b": {
				SessionID:     "trade-rejector-b",
				LeftPlayerID:  "player-c",
				RightPlayerID: "player-d",
				Status:        trade.StatusRejected,
				Rejection:     &trade.RejectionReason{Code: "manual_cancel", ByPlayerID: "player-b"},
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"needs_compensation"},
			},
			"trade-rejector-c": {
				SessionID:     "trade-rejector-c",
				LeftPlayerID:  "player-e",
				RightPlayerID: "player-f",
				Status:        trade.StatusRejected,
				Rejection:     &trade.RejectionReason{Code: "offline", ByPlayerID: "player-f"},
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)

	filtered, err := r.QueryTradeArchives(rt.TradeArchiveQuery{
		Status:             trade.StatusRejected,
		RejectedByPlayerID: "player-b",
	})
	if err != nil {
		t.Fatalf("query trade archives by rejector: %v", err)
	}
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected two rejected archives for player-b, got %+v", filtered)
	}

	summary, err := r.SummarizeTradeArchives(rt.TradeArchiveQuery{
		Status: trade.StatusRejected,
	})
	if err != nil {
		t.Fatalf("summarize rejected trade archives by rejector: %v", err)
	}
	if summary.ByRejectedByPlayerID["player-b"] != 2 || summary.ByRejectedByPlayerID["player-f"] != 1 {
		t.Fatalf("expected rejected trade summary to include rejector counts, got %+v", summary)
	}
}

func TestRuntimeClosedResultQueriesSupportAuditTagFilteringAndDashboardAggregation(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-audit-a": {
				SessionID:     "trade-audit-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"needs_compensation"},
			},
			"trade-audit-b": {
				SessionID:     "trade-audit-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusCompleted,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCompleted},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-audit-a": {
				ID:        "auction-audit-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"needs_compensation"},
			},
			"auction-audit-b": {
				ID:        "auction-audit-b",
				SellerID:  "player-a",
				Status:    auction.StatusSold,
				AuditTags: []string{"manual_review"},
			},
		},
	}
	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	tradeWindow, err := r.QueryTradeArchives(rt.TradeArchiveQuery{AuditTag: "needs_compensation"})
	if err != nil {
		t.Fatalf("query trade archives by audit tag: %v", err)
	}
	if tradeWindow.Total != 1 || len(tradeWindow.Items) != 1 || tradeWindow.Items[0].SessionID != "trade-audit-a" {
		t.Fatalf("expected audit tag filtered trade archive, got %+v", tradeWindow)
	}

	auctionWindow, err := r.QueryClosedAuctionListings(rt.ClosedAuctionListingQuery{AuditTag: "needs_compensation"})
	if err != nil {
		t.Fatalf("query closed auction listings by audit tag: %v", err)
	}
	if auctionWindow.Total != 1 || len(auctionWindow.Items) != 1 || auctionWindow.Items[0].ID != "auction-audit-a" {
		t.Fatalf("expected audit tag filtered closed auction listing, got %+v", auctionWindow)
	}

	dashboard, err := r.SummarizeClosedResultDashboard(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{},
		Auction: rt.ClosedAuctionListingQuery{},
	})
	if err != nil {
		t.Fatalf("summarize dashboard audit tags: %v", err)
	}
	if dashboard.ByAuditTag["needs_compensation"] != 2 || dashboard.ByAuditTag["manual_review"] != 2 {
		t.Fatalf("expected dashboard audit tag aggregation across trade and auction, got %+v", dashboard.ByAuditTag)
	}
}

func TestRuntimeClosedResultAuditTagPresetQueriesReturnExpectedWindows(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-preset-a": {
				SessionID:     "trade-preset-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
			"trade-preset-b": {
				SessionID:     "trade-preset-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusExpired,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonExpired},
				AuditTags:     []string{"needs_compensation"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-preset-a": {
				ID:        "auction-preset-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"manual_review"},
			},
			"auction-preset-b": {
				ID:        "auction-preset-b",
				SellerID:  "player-a",
				Status:    auction.StatusSold,
				AuditTags: []string{"needs_compensation"},
			},
		},
	}
	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	manualReview, err := r.QueryClosedResultDashboardPreset(rt.ClosedResultDashboardPresetManualReview)
	if err != nil {
		t.Fatalf("query manual review preset: %v", err)
	}
	if manualReview.Trade.Total != 1 || manualReview.Auction.Total != 1 || manualReview.TotalClosedResults != 2 {
		t.Fatalf("expected manual review preset to keep only tagged windows, got %+v", manualReview)
	}

	needsCompensation, err := r.QueryClosedResultDashboardPreset(rt.ClosedResultDashboardPresetNeedsCompensation)
	if err != nil {
		t.Fatalf("query needs compensation preset: %v", err)
	}
	if needsCompensation.Trade.Total != 1 || needsCompensation.Auction.Total != 1 || needsCompensation.TotalClosedResults != 2 {
		t.Fatalf("expected needs compensation preset to keep only tagged windows, got %+v", needsCompensation)
	}
}

func TestRuntimeClosedResultDashboardProfileSummaryKeepsMainAuditThemes(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-profile-a": {
				SessionID:     "trade-profile-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
			"trade-profile-b": {
				SessionID:     "trade-profile-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusExpired,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonExpired},
				AuditTags:     []string{"needs_compensation"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-profile-a": {
				ID:        "auction-profile-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"manual_review"},
			},
			"auction-profile-b": {
				ID:        "auction-profile-b",
				SellerID:  "player-a",
				Status:    auction.StatusSold,
				AuditTags: []string{"manual_review", "taxed"},
			},
		},
	}
	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	profile, err := r.SummarizeClosedResultDashboardProfile(rt.ClosedResultDashboardQuery{})
	if err != nil {
		t.Fatalf("summarize dashboard profile: %v", err)
	}
	if profile.TotalClosedResults != 4 || profile.DominantAuditTag != "manual_review" || profile.DominantAuditTagCount != 3 {
		t.Fatalf("expected profile summary to expose dominant audit theme, got %+v", profile)
	}
	if len(profile.TopAuditTags) < 2 {
		t.Fatalf("expected profile summary to expose ranked audit tags, got %+v", profile)
	}
	if profile.TopAuditTags[0].Tag != "manual_review" || profile.TopAuditTags[0].Count != 3 {
		t.Fatalf("expected first ranked audit tag to be manual_review, got %+v", profile.TopAuditTags)
	}
	if profile.TopAuditTags[1].Tag != "needs_compensation" || profile.TopAuditTags[1].Count != 1 {
		t.Fatalf("expected second ranked audit tag to be needs_compensation, got %+v", profile.TopAuditTags)
	}
}

func TestRuntimeAddClosedResultAuditTagsMutatesCurrentQueryWindow(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-batch-a": {
				SessionID:     "trade-batch-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
			"trade-batch-b": {
				SessionID:     "trade-batch-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusCompleted,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonCompleted},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-batch-a": {
				ID:        "auction-batch-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"manual_review"},
			},
			"auction-batch-b": {
				ID:        "auction-batch-b",
				SellerID:  "player-z",
				Status:    auction.StatusSold,
				AuditTags: []string{"manual_review"},
			},
		},
	}

	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	summary, err := r.AddClosedResultAuditTags(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{PlayerID: "player-a", AuditTag: "manual_review"},
		Auction: rt.ClosedAuctionListingQuery{SellerID: "player-a", AuditTag: "manual_review"},
	}, []string{"needs_compensation", "manual_review", "", "needs_compensation"})
	if err != nil {
		t.Fatalf("add closed result audit tags: %v", err)
	}

	if summary.TradeUpdated != 1 || summary.AuctionUpdated != 1 || summary.TotalUpdated != 2 {
		t.Fatalf("expected tag batch add summary to report 1 trade + 1 auction update, got %+v", summary)
	}
	if !slices.Equal(summary.AddedTags, []string{"needs_compensation", "manual_review"}) {
		t.Fatalf("expected added tags to be normalized and stable, got %+v", summary.AddedTags)
	}
	tradeIDs := slices.Clone(summary.TradeSessionIDs)
	auctionIDs := slices.Clone(summary.AuctionListingIDs)
	slices.Sort(tradeIDs)
	slices.Sort(auctionIDs)
	if !slices.Equal(tradeIDs, []string{"trade-batch-a"}) || !slices.Equal(auctionIDs, []string{"auction-batch-a"}) {
		t.Fatalf("expected summary to report only query-window IDs, got trade=%+v auction=%+v", summary.TradeSessionIDs, summary.AuctionListingIDs)
	}

	if !slices.Equal(tradeRepo.saved["trade-batch-a"].AuditTags, []string{"manual_review", "needs_compensation"}) {
		t.Fatalf("expected trade archive to gain normalized audit tags, got %+v", tradeRepo.saved["trade-batch-a"].AuditTags)
	}
	if len(tradeRepo.saved["trade-batch-b"].AuditTags) != 0 {
		t.Fatalf("expected non-matching trade archive to stay untouched, got %+v", tradeRepo.saved["trade-batch-b"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-batch-a"].AuditTags, []string{"manual_review", "needs_compensation"}) {
		t.Fatalf("expected auction listing to gain normalized audit tags, got %+v", auctionRepo.saved["auction-batch-a"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-batch-b"].AuditTags, []string{"manual_review"}) {
		t.Fatalf("expected non-matching closed auction listing to stay untouched, got %+v", auctionRepo.saved["auction-batch-b"].AuditTags)
	}
}

func TestRuntimeRemoveClosedResultAuditTagsMutatesCurrentQueryWindow(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-remove-a": {
				SessionID:     "trade-remove-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusExpired,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonExpired},
				AuditTags:     []string{"manual_review", "needs_compensation", "taxed"},
			},
			"trade-remove-b": {
				SessionID:     "trade-remove-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-remove-a": {
				ID:        "auction-remove-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"manual_review", "needs_compensation"},
			},
			"auction-remove-b": {
				ID:        "auction-remove-b",
				SellerID:  "player-a",
				Status:    auction.StatusSold,
				AuditTags: []string{"taxed"},
			},
		},
	}

	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	summary, err := r.RemoveClosedResultAuditTags(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{PlayerID: "player-a", AuditTag: "needs_compensation"},
		Auction: rt.ClosedAuctionListingQuery{SellerID: "player-a", AuditTag: "needs_compensation"},
	}, []string{"needs_compensation", "", "needs_compensation"})
	if err != nil {
		t.Fatalf("remove closed result audit tags: %v", err)
	}

	if summary.TradeUpdated != 1 || summary.AuctionUpdated != 1 || summary.TotalUpdated != 2 {
		t.Fatalf("expected tag batch remove summary to report 1 trade + 1 auction update, got %+v", summary)
	}
	if !slices.Equal(summary.RemovedTags, []string{"needs_compensation"}) {
		t.Fatalf("expected removed tags to be normalized and stable, got %+v", summary.RemovedTags)
	}
	tradeIDs := slices.Clone(summary.TradeSessionIDs)
	auctionIDs := slices.Clone(summary.AuctionListingIDs)
	slices.Sort(tradeIDs)
	slices.Sort(auctionIDs)
	if !slices.Equal(tradeIDs, []string{"trade-remove-a"}) || !slices.Equal(auctionIDs, []string{"auction-remove-a"}) {
		t.Fatalf("expected summary to report only query-window IDs, got trade=%+v auction=%+v", summary.TradeSessionIDs, summary.AuctionListingIDs)
	}

	if !slices.Equal(tradeRepo.saved["trade-remove-a"].AuditTags, []string{"manual_review", "taxed"}) {
		t.Fatalf("expected trade archive to drop target audit tag only, got %+v", tradeRepo.saved["trade-remove-a"].AuditTags)
	}
	if !slices.Equal(tradeRepo.saved["trade-remove-b"].AuditTags, []string{"manual_review"}) {
		t.Fatalf("expected non-matching trade archive to stay untouched, got %+v", tradeRepo.saved["trade-remove-b"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-remove-a"].AuditTags, []string{"manual_review"}) {
		t.Fatalf("expected closed auction listing to drop target audit tag only, got %+v", auctionRepo.saved["auction-remove-a"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-remove-b"].AuditTags, []string{"taxed"}) {
		t.Fatalf("expected non-matching closed auction listing to stay untouched, got %+v", auctionRepo.saved["auction-remove-b"].AuditTags)
	}
}

func TestRuntimeApplyClosedResultAuditTagBatchPresetMapsToBatchAdd(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-preset-action-a": {
				SessionID:     "trade-preset-action-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-preset-action-a": {
				ID:        "auction-preset-action-a",
				SellerID:  "player-a",
				Status:    auction.StatusSold,
				AuditTags: []string{"manual_review"},
			},
		},
	}

	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	summary, err := r.ApplyClosedResultAuditTagBatchPreset(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{AuditTag: "manual_review"},
		Auction: rt.ClosedAuctionListingQuery{AuditTag: "manual_review"},
	}, rt.ClosedResultAuditTagBatchPresetNeedsCompensation)
	if err != nil {
		t.Fatalf("apply closed result audit tag batch preset: %v", err)
	}

	if summary.TotalUpdated != 2 || summary.TradeUpdated != 1 || summary.AuctionUpdated != 1 {
		t.Fatalf("expected preset action to map to two batch updates, got %+v", summary)
	}
	if !slices.Equal(summary.AddedTags, []string{"needs_compensation"}) {
		t.Fatalf("expected preset action to map to a stable tag list, got %+v", summary.AddedTags)
	}
	if !slices.Equal(tradeRepo.saved["trade-preset-action-a"].AuditTags, []string{"manual_review", "needs_compensation"}) {
		t.Fatalf("expected trade archive to receive preset tag, got %+v", tradeRepo.saved["trade-preset-action-a"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-preset-action-a"].AuditTags, []string{"manual_review", "needs_compensation"}) {
		t.Fatalf("expected closed auction listing to receive preset tag, got %+v", auctionRepo.saved["auction-preset-action-a"].AuditTags)
	}
}

func TestRuntimeApplyClosedResultAuditTagBatchPresetUnknownKeepsWindowUntouched(t *testing.T) {
	tradeRepo := &runtimeTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-preset-unknown-a": {
				SessionID:     "trade-preset-unknown-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
		},
	}
	auctionRepo := &runtimeClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-preset-unknown-a": {
				ID:        "auction-preset-unknown-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"manual_review"},
			},
		},
	}

	r := rt.New()
	r.SetTradeArchiveRepository(tradeRepo)
	r.SetClosedAuctionListingRepository(auctionRepo)

	summary, err := r.ApplyClosedResultAuditTagBatchPreset(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{AuditTag: "manual_review"},
		Auction: rt.ClosedAuctionListingQuery{AuditTag: "manual_review"},
	}, rt.ClosedResultAuditTagBatchPreset("unknown"))
	if err != nil {
		t.Fatalf("apply unknown closed result audit tag batch preset: %v", err)
	}

	if summary.TotalUpdated != 0 || summary.TradeUpdated != 0 || summary.AuctionUpdated != 0 || len(summary.AddedTags) != 0 {
		t.Fatalf("expected unknown preset to keep empty mutation summary, got %+v", summary)
	}
	if !slices.Equal(tradeRepo.saved["trade-preset-unknown-a"].AuditTags, []string{"manual_review"}) {
		t.Fatalf("expected trade archive to stay untouched on unknown preset, got %+v", tradeRepo.saved["trade-preset-unknown-a"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-preset-unknown-a"].AuditTags, []string{"manual_review"}) {
		t.Fatalf("expected closed auction listing to stay untouched on unknown preset, got %+v", auctionRepo.saved["auction-preset-unknown-a"].AuditTags)
	}
}

func TestRuntimeSummarizeClosedResultTagBatchProfileAggregatesHighFrequencyActions(t *testing.T) {
	r := rt.New()

	profile := r.SummarizeClosedResultTagBatchProfile([]rt.ClosedResultTagBatchMutationSummary{
		{
			GeneratedAt:       time.Date(2026, time.June, 26, 18, 0, 0, 0, time.UTC),
			AddedTags:         []string{"manual_review"},
			TradeUpdated:      1,
			AuctionUpdated:    0,
			TotalUpdated:      1,
			TradeSessionIDs:   []string{"trade-a"},
			AuctionListingIDs: []string{},
		},
		{
			GeneratedAt:       time.Date(2026, time.June, 26, 18, 1, 0, 0, time.UTC),
			AddedTags:         []string{"manual_review", "taxed"},
			TradeUpdated:      0,
			AuctionUpdated:    2,
			TotalUpdated:      2,
			TradeSessionIDs:   []string{},
			AuctionListingIDs: []string{"auction-a", "auction-b"},
		},
		{
			GeneratedAt:       time.Date(2026, time.June, 26, 18, 2, 0, 0, time.UTC),
			RemovedTags:       []string{"needs_compensation"},
			TradeUpdated:      1,
			AuctionUpdated:    1,
			TotalUpdated:      2,
			TradeSessionIDs:   []string{"trade-b"},
			AuctionListingIDs: []string{"auction-c"},
		},
	})

	if profile.GeneratedAt.IsZero() {
		t.Fatalf("expected batch profile summary generatedAt to be populated, got %+v", profile)
	}
	if profile.TotalMutations != 3 || profile.TotalUpdated != 5 || profile.TradeUpdated != 2 || profile.AuctionUpdated != 3 {
		t.Fatalf("expected batch profile summary to aggregate mutation and track totals, got %+v", profile)
	}
	if profile.DominantActionMode != rt.ClosedResultTagBatchActionModeAdd ||
		profile.DominantActionTag != "manual_review" ||
		profile.DominantActionCount != 3 {
		t.Fatalf("expected batch profile summary to expose dominant action, got %+v", profile)
	}
	if len(profile.TopActions) != 3 {
		t.Fatalf("expected batch profile summary to keep three ranked actions, got %+v", profile.TopActions)
	}
	if profile.TopActions[0] != (rt.ClosedResultTagBatchActionCount{
		Mode:  rt.ClosedResultTagBatchActionModeAdd,
		Tag:   "manual_review",
		Count: 3,
	}) {
		t.Fatalf("expected first ranked action to be add/manual_review, got %+v", profile.TopActions[0])
	}
	if profile.TopActions[1] != (rt.ClosedResultTagBatchActionCount{
		Mode:  rt.ClosedResultTagBatchActionModeAdd,
		Tag:   "taxed",
		Count: 2,
	}) {
		t.Fatalf("expected second ranked action to be add/taxed, got %+v", profile.TopActions[1])
	}
	if profile.TopActions[2] != (rt.ClosedResultTagBatchActionCount{
		Mode:  rt.ClosedResultTagBatchActionModeRemove,
		Tag:   "needs_compensation",
		Count: 2,
	}) {
		t.Fatalf("expected third ranked action to be remove/needs_compensation, got %+v", profile.TopActions[2])
	}
	if !slices.Equal(profile.AlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeManualReviewHotspot,
		rt.ClosedResultTagBatchAlertThemeAddWave,
		rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected batch profile summary to expose stable alert themes, got %+v", profile.AlertThemes)
	}
}

func TestRuntimeListClosedResultTagBatchLeaderboardReturnsHotspotActionOrder(t *testing.T) {
	r := rt.New()

	leaderboard := r.ListClosedResultTagBatchLeaderboard([]rt.ClosedResultTagBatchMutationSummary{
		{
			AddedTags:       []string{"manual_review"},
			TradeUpdated:    1,
			TotalUpdated:    1,
			TradeSessionIDs: []string{"trade-a"},
		},
		{
			AddedTags:         []string{"manual_review", "taxed"},
			AuctionUpdated:    2,
			TotalUpdated:      2,
			AuctionListingIDs: []string{"auction-a", "auction-b"},
		},
		{
			RemovedTags:       []string{"needs_compensation"},
			TradeUpdated:      1,
			AuctionUpdated:    1,
			TotalUpdated:      2,
			TradeSessionIDs:   []string{"trade-b"},
			AuctionListingIDs: []string{"auction-c"},
		},
	}, 2)

	if !slices.Equal(leaderboard, []rt.ClosedResultTagBatchActionCount{
		{Mode: rt.ClosedResultTagBatchActionModeAdd, Tag: "manual_review", Count: 3},
		{Mode: rt.ClosedResultTagBatchActionModeAdd, Tag: "taxed", Count: 2},
	}) {
		t.Fatalf("expected leaderboard to return top two hotspot actions in stable order, got %+v", leaderboard)
	}
}

func TestRuntimeSummarizeClosedResultTagBatchTrendWindowKeepsLatestStablePoints(t *testing.T) {
	r := rt.New()

	window := r.SummarizeClosedResultTagBatchTrendWindow([]rt.ClosedResultTagBatchProfileSummary{
		{
			GeneratedAt:         time.Date(2026, time.June, 26, 18, 0, 0, 0, time.UTC),
			TotalMutations:      1,
			TotalUpdated:        1,
			TradeUpdated:        1,
			DominantActionMode:  rt.ClosedResultTagBatchActionModeAdd,
			DominantActionTag:   "manual_review",
			DominantActionCount: 1,
			AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeManualReviewHotspot},
		},
		{
			GeneratedAt:         time.Date(2026, time.June, 26, 18, 5, 0, 0, time.UTC),
			TotalMutations:      2,
			TotalUpdated:        3,
			AuctionUpdated:      3,
			DominantActionMode:  rt.ClosedResultTagBatchActionModeAdd,
			DominantActionTag:   "taxed",
			DominantActionCount: 3,
			AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTaxedHotspot, rt.ClosedResultTagBatchAlertThemeAuctionPressure},
		},
		{
			GeneratedAt:         time.Date(2026, time.June, 26, 18, 10, 0, 0, time.UTC),
			TotalMutations:      3,
			TotalUpdated:        4,
			TradeUpdated:        2,
			AuctionUpdated:      2,
			DominantActionMode:  rt.ClosedResultTagBatchActionModeRemove,
			DominantActionTag:   "needs_compensation",
			DominantActionCount: 4,
			AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot},
		},
	}, 2)

	if window.GeneratedAt.IsZero() {
		t.Fatalf("expected trend window generatedAt to be populated, got %+v", window)
	}
	if window.TotalProfiles != 2 || len(window.Points) != 2 {
		t.Fatalf("expected trend window to keep latest two points, got %+v", window)
	}
	if window.Points[0].GeneratedAt != time.Date(2026, time.June, 26, 18, 5, 0, 0, time.UTC) ||
		window.Points[1].GeneratedAt != time.Date(2026, time.June, 26, 18, 10, 0, 0, time.UTC) {
		t.Fatalf("expected trend window to keep latest points in order, got %+v", window.Points)
	}
	if window.Points[0].DominantActionTag != "taxed" || window.Points[1].DominantActionTag != "needs_compensation" {
		t.Fatalf("expected trend window points to preserve dominant actions, got %+v", window.Points)
	}
}

func TestRuntimeClosedResultTagBatchTrendWindowConclusionsCoverUpgradeDowngradeAndUnchanged(t *testing.T) {
	r := rt.New()

	upgraded := r.SummarizeClosedResultTagBatchTrendWindow([]rt.ClosedResultTagBatchProfileSummary{
		{GeneratedAt: time.Date(2026, time.June, 26, 19, 0, 0, 0, time.UTC), TotalUpdated: 2, DominantActionCount: 1},
		{GeneratedAt: time.Date(2026, time.June, 26, 19, 5, 0, 0, time.UTC), TotalUpdated: 5, DominantActionCount: 3},
	}, 0)
	if upgraded.Conclusion != rt.ClosedResultTagBatchTrendConclusionUpgraded {
		t.Fatalf("expected upgraded trend conclusion, got %+v", upgraded)
	}

	downgraded := r.SummarizeClosedResultTagBatchTrendWindow([]rt.ClosedResultTagBatchProfileSummary{
		{GeneratedAt: time.Date(2026, time.June, 26, 19, 10, 0, 0, time.UTC), TotalUpdated: 5, DominantActionCount: 3},
		{GeneratedAt: time.Date(2026, time.June, 26, 19, 15, 0, 0, time.UTC), TotalUpdated: 2, DominantActionCount: 1},
	}, 0)
	if downgraded.Conclusion != rt.ClosedResultTagBatchTrendConclusionDowngraded {
		t.Fatalf("expected downgraded trend conclusion, got %+v", downgraded)
	}

	unchanged := r.SummarizeClosedResultTagBatchTrendWindow([]rt.ClosedResultTagBatchProfileSummary{
		{GeneratedAt: time.Date(2026, time.June, 26, 19, 20, 0, 0, time.UTC), TotalUpdated: 4, DominantActionCount: 2},
		{GeneratedAt: time.Date(2026, time.June, 26, 19, 25, 0, 0, time.UTC), TotalUpdated: 4, DominantActionCount: 2},
	}, 0)
	if unchanged.Conclusion != rt.ClosedResultTagBatchTrendConclusionUnchanged {
		t.Fatalf("expected unchanged trend conclusion, got %+v", unchanged)
	}
}

func TestRuntimeClosedResultTagBatchTrendWindowExportsStableAlertThemesAndVersion(t *testing.T) {
	r := rt.New()

	profiles := []rt.ClosedResultTagBatchProfileSummary{
		{
			GeneratedAt:         time.Date(2026, time.June, 26, 20, 0, 0, 0, time.UTC),
			TotalUpdated:        3,
			DominantActionMode:  rt.ClosedResultTagBatchActionModeAdd,
			DominantActionTag:   "manual_review",
			DominantActionCount: 2,
			AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
				rt.ClosedResultTagBatchAlertThemeManualReviewHotspot,
				rt.ClosedResultTagBatchAlertThemeAddWave,
			},
		},
		{
			GeneratedAt:         time.Date(2026, time.June, 26, 20, 5, 0, 0, time.UTC),
			TotalUpdated:        9,
			TradeUpdated:        2,
			AuctionUpdated:      7,
			DominantActionMode:  rt.ClosedResultTagBatchActionModeRemove,
			DominantActionTag:   "needs_compensation",
			DominantActionCount: 4,
			AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
				rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
				rt.ClosedResultTagBatchAlertThemeRemoveWave,
				rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
			},
		},
	}

	first := r.SummarizeClosedResultTagBatchTrendWindow(profiles, 0)
	second := r.SummarizeClosedResultTagBatchTrendWindow(profiles, 0)

	if first.Version == "" || first.Version != second.Version {
		t.Fatalf("expected identical trend windows to keep stable non-empty version, got first=%+v second=%+v", first, second)
	}
	if !slices.Equal(first.AlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
		rt.ClosedResultTagBatchAlertThemeRemoveWave,
		rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected trend window to expose stable trend alert themes, got %+v", first.AlertThemes)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendWindowsSummarizesRefreshRecommendation(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendWindow{
		Version:             "before-version",
		LatestTotalUpdated:  3,
		LatestDominantCount: 2,
		Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
		AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
	}
	after := rt.ClosedResultTagBatchTrendWindow{
		Version:             "after-version",
		LatestTotalUpdated:  9,
		LatestDominantCount: 4,
		Conclusion:          rt.ClosedResultTagBatchTrendConclusionUpgraded,
		AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}

	comparison := r.CompareClosedResultTagBatchTrendWindows(before, after)
	if comparison.GeneratedAt.IsZero() {
		t.Fatalf("expected trend comparison generatedAt to be populated, got %+v", comparison)
	}
	if comparison.BeforeVersion != "before-version" || comparison.AfterVersion != "after-version" {
		t.Fatalf("expected trend comparison to keep before/after versions, got %+v", comparison)
	}
	if !comparison.Changed || !comparison.RefreshSuggested || comparison.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected trend comparison to require refresh on upgraded window, got %+v", comparison)
	}
	if comparison.LatestTotalUpdatedDelta != 6 || comparison.LatestDominantCountDelta != 2 {
		t.Fatalf("expected trend comparison to keep delta fields, got %+v", comparison)
	}
	if !slices.Equal(comparison.AddedAlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected trend comparison to keep added alert themes, got %+v", comparison.AddedAlertThemes)
	}
	if !slices.Equal(comparison.RemovedAlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
	}) {
		t.Fatalf("expected trend comparison to keep removed alert themes, got %+v", comparison.RemovedAlertThemes)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendWindowsNoRefreshWhenVersionMatches(t *testing.T) {
	r := rt.New()

	window := rt.ClosedResultTagBatchTrendWindow{
		Version:             "same-version",
		LatestTotalUpdated:  5,
		LatestDominantCount: 3,
		Conclusion:          rt.ClosedResultTagBatchTrendConclusionUpgraded,
		AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
	}

	comparison := r.CompareClosedResultTagBatchTrendWindows(window, window)
	if comparison.Changed || comparison.RefreshSuggested || comparison.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected same-version trend comparison to require no refresh, got %+v", comparison)
	}
}

func TestClosedResultTagBatchTrendDigestMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigest{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"version",
		"trendConclusion",
		"refreshConclusion",
		"latestTotalUpdated",
		"latestDominantCount",
		"alertThemes",
		"addedAlertThemes",
		"removedAlertThemes",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"alertThemes":[]`) ||
		!strings.Contains(payload, `"addedAlertThemes":[]`) ||
		!strings.Contains(payload, `"removedAlertThemes":[]`) {
		t.Fatalf("expected trend digest json to keep stable empty arrays, got %s", payload)
	}
}

func TestRuntimeBuildClosedResultTagBatchTrendDigestSummarizesRefreshAndThemes(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendWindow{
		Version:             "before-version",
		LatestTotalUpdated:  3,
		LatestDominantCount: 2,
		Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
		AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
	}
	after := rt.ClosedResultTagBatchTrendWindow{
		Version:             "after-version",
		LatestTotalUpdated:  9,
		LatestDominantCount: 4,
		Conclusion:          rt.ClosedResultTagBatchTrendConclusionUpgraded,
		AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}

	digest := r.BuildClosedResultTagBatchTrendDigest(before, after)
	if digest.GeneratedAt.IsZero() {
		t.Fatalf("expected trend digest generatedAt to be populated, got %+v", digest)
	}
	if digest.Version != "after-version" ||
		digest.TrendConclusion != rt.ClosedResultTagBatchTrendConclusionUpgraded ||
		digest.RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected trend digest to expose latest version and upgraded refresh conclusion, got %+v", digest)
	}
	if digest.LatestTotalUpdated != 9 || digest.LatestDominantCount != 4 {
		t.Fatalf("expected trend digest to expose latest counters, got %+v", digest)
	}
	if !slices.Equal(digest.AlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected trend digest to keep latest alert themes, got %+v", digest.AlertThemes)
	}
	if !slices.Equal(digest.AddedAlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected trend digest to expose added alert themes, got %+v", digest.AddedAlertThemes)
	}
	if !slices.Equal(digest.RemovedAlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
	}) {
		t.Fatalf("expected trend digest to expose removed alert themes, got %+v", digest.RemovedAlertThemes)
	}
}

func TestRuntimeBuildClosedResultTagBatchTrendDigestKeepsNoRefreshForSameVersion(t *testing.T) {
	r := rt.New()

	window := rt.ClosedResultTagBatchTrendWindow{
		Version:             "same-version",
		LatestTotalUpdated:  5,
		LatestDominantCount: 3,
		Conclusion:          rt.ClosedResultTagBatchTrendConclusionUpgraded,
		AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
	}

	digest := r.BuildClosedResultTagBatchTrendDigest(window, window)
	if digest.Version != "same-version" ||
		digest.TrendConclusion != rt.ClosedResultTagBatchTrendConclusionUpgraded ||
		digest.RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected same-version digest to require no refresh, got %+v", digest)
	}
	if len(digest.AddedAlertThemes) != 0 || len(digest.RemovedAlertThemes) != 0 {
		t.Fatalf("expected same-version digest to keep empty delta themes, got %+v", digest)
	}
}

func TestClosedResultTagBatchTrendDigestListMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestList{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"total",
		"items",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"items":[]`) {
		t.Fatalf("expected trend digest list json to keep stable empty items, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollSnapshotMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollSnapshot{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll snapshot: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"generatedAt",
		"total",
		"firstVersion",
		"firstRefreshConclusion",
		"byRefreshConclusion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll snapshot json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"byRefreshConclusion":{}`) {
		t.Fatalf("expected trend digest list poll snapshot json to keep stable empty counts, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollSnapshotComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll snapshot comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeTotal",
		"afterTotal",
		"beforeFirstVersion",
		"afterFirstVersion",
		"beforeByRefreshConclusion",
		"afterByRefreshConclusion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll snapshot comparison json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"beforeByRefreshConclusion":{}`) || !strings.Contains(payload, `"afterByRefreshConclusion":{}`) {
		t.Fatalf("expected trend digest list poll snapshot comparison json to keep stable empty counts, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeTotal",
		"afterTotal",
		"beforeFirstVersion",
		"afterFirstVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"snapshot",
		"comparison",
		"suggestion",
		"byRefreshConclusion",
		"beforeByRefreshConclusion",
		"afterByRefreshConclusion",
		"refreshSuggested",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report json to keep stable nested suggestion conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"conclusion",
		"beforeVersion",
		"afterVersion",
		"versionChanged",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison json to contain field %q, got %s", field, payload)
		}
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"refreshSuggested",
		"conclusion",
		"comparisonConclusion",
		"beforeVersion",
		"afterVersion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to contain field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, `"conclusion":"no_refresh_needed"`) {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion json to keep stable default conclusion, got %s", payload)
	}
}

func TestClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{})
	if err != nil {
		t.Fatalf("marshal empty closed result tag batch trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"version",
		"comparison",
		"suggestion",
	} {
		if !strings.Contains(payload, `"`+field+`"`) {
			t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report json to contain field %q, got %s", field, payload)
		}
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollSnapshot(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}

	snapshot := r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(source)
	if snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected trend digest list poll snapshot to expose generated time, got %+v", snapshot)
	}
	if snapshot.Total != 4 || snapshot.FirstVersion != "alpha" || snapshot.FirstRefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected trend digest list poll snapshot to expose total and first item summary, got %+v", snapshot)
	}
	if snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 2 ||
		snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended] != 1 ||
		snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded] != 1 {
		t.Fatalf("expected trend digest list poll snapshot to expose refresh conclusion distribution, got %+v", snapshot.ByRefreshConclusion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollSnapshotAfterFilter(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 5, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "delta",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	snapshot := r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(filtered)
	if snapshot.Total != 1 || snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected filtered trend digest list poll snapshot to keep total and first version, got %+v", snapshot)
	}
	if snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 1 {
		t.Fatalf("expected filtered trend digest list poll snapshot to expose filtered refresh distribution, got %+v", snapshot.ByRefreshConclusion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollSnapshot(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 7, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}

	snapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	if snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected queried trend digest list poll snapshot to expose generated time, got %+v", snapshot)
	}
	if snapshot.Total != 1 || snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected queried trend digest list poll snapshot to preserve filtered summary, got %+v", snapshot)
	}
	if snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 1 {
		t.Fatalf("expected queried trend digest list poll snapshot to expose filtered refresh distribution, got %+v", snapshot.ByRefreshConclusion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollSnapshotWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 8, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	snapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	})
	if snapshot.Total != 2 || snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected queried trend digest list poll snapshot limit to preserve first matching items, got %+v", snapshot)
	}
	if snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 2 {
		t.Fatalf("expected queried trend digest list poll snapshot limit to expose limited refresh distribution, got %+v", snapshot.ByRefreshConclusion)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollSnapshots(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  3,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 2,
			rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded: 1,
		},
	}
	after := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  4,
		FirstVersion:           "beta",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired:    1,
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 2,
			rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded:    1,
		},
	}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after)
	if !comparison.Changed || comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged {
		t.Fatalf("expected trend digest list poll snapshot comparison to expose mixed change conclusion, got %+v", comparison)
	}
	if !comparison.TotalChanged || !comparison.FirstVersionChanged || !comparison.FirstRefreshConclusionChanged || !comparison.RefreshDistributionChanged {
		t.Fatalf("expected trend digest list poll snapshot comparison to expose all change flags, got %+v", comparison)
	}
	if comparison.BeforeTotal != 3 || comparison.AfterTotal != 4 || comparison.BeforeFirstVersion != "alpha" || comparison.AfterFirstVersion != "beta" {
		t.Fatalf("expected trend digest list poll snapshot comparison to expose before/after summaries, got %+v", comparison)
	}
	if comparison.AfterByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended] != 2 {
		t.Fatalf("expected trend digest list poll snapshot comparison to expose after refresh conclusion distribution, got %+v", comparison.AfterByRefreshConclusion)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollSnapshotsAfterFilter(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 10, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeFiltered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	afterFiltered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})

	beforeSnapshot := r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(beforeFiltered)
	afterSnapshot := r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(afterFiltered)
	comparison := r.CompareClosedResultTagBatchTrendDigestListPollSnapshots(beforeSnapshot, afterSnapshot)
	if !comparison.Changed || !comparison.TotalChanged || !comparison.FirstVersionChanged && !comparison.RefreshDistributionChanged {
		t.Fatalf("expected filtered trend digest list poll snapshot comparison to expose filtered changes, got %+v", comparison)
	}
	if comparison.Conclusion == rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionUnchanged {
		t.Fatalf("expected filtered trend digest list poll snapshot comparison conclusion to be changed, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 11, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  2,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 1,
			rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded: 1,
		},
	}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, before)
	if !comparison.Changed || !comparison.TotalChanged || !comparison.RefreshDistributionChanged {
		t.Fatalf("expected queried trend digest list poll snapshot comparison to expose filtered changes, got %+v", comparison)
	}
	if comparison.BeforeFirstVersion != "alpha" || comparison.AfterFirstVersion != "alpha" {
		t.Fatalf("expected queried trend digest list poll snapshot comparison to preserve first version summary, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollSnapshotComparisonWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 12, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	if !comparison.Changed || !comparison.TotalChanged || !comparison.FirstVersionChanged || !comparison.FirstRefreshConclusionChanged {
		t.Fatalf("expected queried limited trend digest list poll snapshot comparison to expose baseline diff, got %+v", comparison)
	}
	if comparison.BeforeFirstVersion != "legacy" || comparison.AfterFirstVersion != "alpha" {
		t.Fatalf("expected queried limited trend digest list poll snapshot comparison to expose baseline and limited first version, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  2,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 2,
		},
	}
	after := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  3,
		FirstVersion:           "beta",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired:    1,
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 2,
		},
	}

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after)
	if !suggestion.Changed || !suggestion.RefreshSuggested || suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected trend digest list poll refresh suggestion to require refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged {
		t.Fatalf("expected trend digest list poll refresh suggestion to keep comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeFirstVersion != "alpha" || suggestion.AfterFirstVersion != "beta" {
		t.Fatalf("expected trend digest list poll refresh suggestion to expose first version summary, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollRefreshSuggestionAfterFilter(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 15, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeFiltered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	afterFiltered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})

	beforeSnapshot := r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(beforeFiltered)
	afterSnapshot := r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(afterFiltered)
	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(beforeSnapshot, afterSnapshot)
	if !suggestion.Changed || !suggestion.RefreshSuggested || suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected filtered trend digest list poll refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.BeforeFirstVersion != "alpha" || suggestion.AfterFirstVersion != "alpha" {
		t.Fatalf("expected filtered trend digest list poll refresh suggestion to preserve same first version summary, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 16, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  2,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 1,
			rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded: 1,
		},
	}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, before)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.BeforeFirstVersion != "alpha" || suggestion.AfterFirstVersion != "alpha" {
		t.Fatalf("expected queried trend digest list poll refresh suggestion to preserve first version summary, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollRefreshSuggestionWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 17, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried limited trend digest list poll refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected queried limited trend digest list poll refresh suggestion to require refresh, got %+v", suggestion)
	}
	if suggestion.BeforeFirstVersion != "legacy" || suggestion.AfterFirstVersion != "alpha" {
		t.Fatalf("expected queried limited trend digest list poll refresh suggestion to expose baseline and limited first version, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 18, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  2,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 1,
			rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded: 1,
		},
	}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, before)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report to expose stable version, got %+v", report)
	}
	if report.Snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected queried trend digest list poll report to expose snapshot timestamp, got %+v", report)
	}
	if report.Snapshot.Total != 2 || report.Snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected queried trend digest list poll report to expose filtered snapshot, got %+v", report.Snapshot)
	}
	if !report.Comparison.Changed || !report.Comparison.RefreshDistributionChanged {
		t.Fatalf("expected queried trend digest list poll report to expose filtered comparison, got %+v", report.Comparison)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested || report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report to expose refresh suggestion, got %+v", report.Suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 19, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	if report.Snapshot.Total != 2 || report.Snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected queried limited trend digest list poll report to expose limited snapshot, got %+v", report.Snapshot)
	}
	if !report.Comparison.FirstVersionChanged || !report.Comparison.FirstRefreshConclusionChanged || !report.Comparison.TotalChanged {
		t.Fatalf("expected queried limited trend digest list poll report to expose limited comparison diff, got %+v", report.Comparison)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected queried limited trend digest list poll report to require refresh, got %+v", report.Suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionStableForSameInput(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 20, 0, time.UTC),
		Total:       3,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}

	first := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, before)
	second := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, before)
	if first.Version == "" || first.Version != second.Version {
		t.Fatalf("expected queried trend digest list poll report version to stay stable for same input, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionChangesWithQuery(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 21, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	first := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	second := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, before)
	if first.Version == second.Version {
		t.Fatalf("expected queried trend digest list poll report version to change when query changes, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionsAfterQueryChange(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 22, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	first := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	second := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot)

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersions(first, second)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version comparison to expose query-driven changes, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(comparison)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison)
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report to keep comparison change state, got %+v", report)
	}
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionStableForSameInput(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison)
	if first.Version == "" || first.Version != second.Version {
		t.Fatalf("expected exported trend digest list poll report version refresh report version to stay stable for same input, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 23, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionComparisonWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 24, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version comparison to expose version change, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 25, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh suggestion to expose version changed comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestionWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 26, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried limited trend digest list poll report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried limited trend digest list poll report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 27, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report to expose comparison change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 28, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report to expose version change, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionStableForSameInput(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 29, 0, time.UTC),
		Total:       3,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}

	first := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	second := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	if first.Version == "" || first.Version != second.Version {
		t.Fatalf("expected queried trend digest list poll report version refresh report version to stay stable for same input, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionChangesWithQuery(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 30, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}

	first := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)
	second := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if first.Version == second.Version {
		t.Fatalf("expected queried trend digest list poll report version refresh report version to change when query changes, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 37, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 38, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report version comparison to expose version change, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 39, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh suggestion to expose version changed comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 40, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 41, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 42, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 43, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 44, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report from empty comparison to expose stable version, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 45, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 46, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 46, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 47, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
		),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
			beforeRefreshRefreshRefreshReport,
		),
	)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 48, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 49, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
		),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
			beforeRefreshRefreshRefreshReport,
		),
	)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report from empty comparison to expose stable version, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 50, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 51, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
		),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
			beforeRefreshRefreshRefreshReport,
		),
	)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 52, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 53, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 54, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 55, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report from empty comparison to expose stable version, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 56, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose changed comparison, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 57, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 58, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 59, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 1, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected empty trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report comparison to keep stable version, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 2, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 3, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 4, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 5, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 6, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 7, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected empty trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report comparison to keep stable version, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 8, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 9, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeCompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionsWhenUnchanged(t *testing.T) {
	r := rt.New()

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 10, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 11, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 12, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 13, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected empty trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report comparison to keep stable version, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 14, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 15, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged queried trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report not to request refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(comparison)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh suggestion to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh suggestion to expose before/after versions, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestionWhenUnchanged(t *testing.T) {
	r := rt.New()

	suggestion := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh suggestion not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh suggestion to keep no refresh needed, got %+v", suggestion)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison)
	if report.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	r := rt.New()

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison)
	second := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected trend digest list poll report version refresh report version refresh report to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestRuntimeExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportWhenUnchanged(t *testing.T) {
	r := rt.New()

	report := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged trend digest list poll report version refresh report version refresh report to keep no refresh needed, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 35, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 36, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)

	report := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh report to recommend refresh, got %+v", report)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 33, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version refresh suggestion to expose version changed comparison conclusion, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestionWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 34, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)

	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh suggestion to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version refresh suggestion to recommend refresh, got %+v", suggestion)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 31, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version comparison to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried trend digest list poll report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected queried trend digest list poll report version refresh report version comparison to expose before/after versions, got %+v", comparison)
	}
}

func TestRuntimeQueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonWithLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 32, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)

	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version comparison to expose version change, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected queried limited trend digest list poll report version refresh report version comparison to expose version changed conclusion, got %+v", comparison)
	}
}

func TestRuntimeBuildClosedResultTagBatchTrendDigestListKeepsInputOrder(t *testing.T) {
	r := rt.New()

	list := r.BuildClosedResultTagBatchTrendDigestList([]rt.ClosedResultTagBatchTrendDigestWindowPair{
		{
			Before: rt.ClosedResultTagBatchTrendWindow{
				Version:             "alpha-before",
				LatestTotalUpdated:  2,
				LatestDominantCount: 1,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			After: rt.ClosedResultTagBatchTrendWindow{
				Version:             "alpha-after",
				LatestTotalUpdated:  5,
				LatestDominantCount: 3,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUpgraded,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
		},
		{
			Before: rt.ClosedResultTagBatchTrendWindow{
				Version:             "beta-same",
				LatestTotalUpdated:  4,
				LatestDominantCount: 2,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			After: rt.ClosedResultTagBatchTrendWindow{
				Version:             "beta-same",
				LatestTotalUpdated:  4,
				LatestDominantCount: 2,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
		},
	})
	if list.GeneratedAt.IsZero() || list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("expected trend digest list to expose generatedAt and total, got %+v", list)
	}
	if list.Items[0].Version != "alpha-after" || list.Items[1].Version != "beta-same" {
		t.Fatalf("expected trend digest list to keep input order, got %+v", list.Items)
	}
	if list.Items[0].RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected first digest to require refresh, got %+v", list.Items[0])
	}
	if list.Items[1].RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected second digest to keep no-refresh conclusion, got %+v", list.Items[1])
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRefreshConclusionAndLimit(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 30, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		Limit:             1,
	})
	if filtered.GeneratedAt.IsZero() {
		t.Fatalf("expected filtered digest list generatedAt to be populated, got %+v", filtered)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected filtered digest list to keep one required item, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" ||
		filtered.Items[0].RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected filtered digest list to keep first matching item in order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListReturnsAllWhenQueryEmpty(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 31, 0, 0, time.UTC),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected empty query to keep all items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "beta" {
		t.Fatalf("expected empty query to preserve order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByAlertThemeKeepsOrder(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 32, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:          "alpha",
				AlertThemes:      []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:     "beta",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:     "gamma",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
			},
			{
				Version:     "delta",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected theme-filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "gamma" {
		t.Fatalf("expected theme-filtered digest list to preserve input order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRefreshConclusionAndAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 33, 0, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "epsilon",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertTheme:        rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected combo-filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "delta" {
		t.Fatalf("expected combo-filtered digest list to preserve matching order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListAppliesLimitAfterComboFilter(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 34, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes:       []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertTheme:        rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		Limit:             1,
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected combo-filtered digest list to honor limit after filtering, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" {
		t.Fatalf("expected combo-filtered digest list to keep first matching item after limit, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByAddedAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 35, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:          "alpha",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:          "beta",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version: "gamma",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "delta",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AddedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected added-theme filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "gamma" {
		t.Fatalf("expected added-theme filtered digest list to preserve input order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRemovedAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 36, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:            "alpha",
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			{
				Version:            "beta",
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version: "gamma",
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "delta",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RemovedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected removed-theme filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "gamma" {
		t.Fatalf("expected removed-theme filtered digest list to preserve input order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRefreshConclusionAndAddedAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 37, 0, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AddedAlertTheme:   rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected combo added-theme filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "delta" {
		t.Fatalf("expected combo added-theme filtered digest list to preserve input order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRefreshConclusionAndRemovedAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 38, 0, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:            "alpha",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			{
				Version:            "beta",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:            "gamma",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			{
				Version:            "delta",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		RemovedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected combo removed-theme filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" || filtered.Items[1].Version != "delta" {
		t.Fatalf("expected combo removed-theme filtered digest list to preserve input order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByAllAlertThemes(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 38, 30, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version: "alpha",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version: "beta",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "gamma",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "delta",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected all-alert-themes filtered digest list to keep two items, got %+v", filtered)
	}
	if filtered.Items[0].Version != "beta" || filtered.Items[1].Version != "gamma" {
		t.Fatalf("expected all-alert-themes filtered digest list to preserve input order, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByAllAddedAndRemovedAlertThemes(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 38, 45, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version: "alpha",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
				},
			},
			{
				Version: "beta",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
				},
			},
			{
				Version: "gamma",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "delta",
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AddedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		RemovedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
			rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		},
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected all-added-and-removed-themes filtered digest list to keep one item, got %+v", filtered)
	}
	if filtered.Items[0].Version != "gamma" {
		t.Fatalf("expected all-added-and-removed-themes filtered digest list to keep gamma, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRefreshConclusionAndAllAlertThemes(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 38, 50, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected refresh-conclusion and all-alert-themes filtered digest list to keep one item, got %+v", filtered)
	}
	if filtered.Items[0].Version != "gamma" {
		t.Fatalf("expected refresh-conclusion and all-alert-themes filtered digest list to keep gamma, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListByRefreshConclusionAndAllAddedAndRemovedAlertThemes(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 38, 55, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AddedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		RemovedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
			rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		},
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected refresh-conclusion and all-added-and-removed-themes filtered digest list to keep one item, got %+v", filtered)
	}
	if filtered.Items[0].Version != "gamma" {
		t.Fatalf("expected refresh-conclusion and all-added-and-removed-themes filtered digest list to keep gamma, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListAppliesLimitAfterRefreshConclusionAndAllAlertThemes(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 39, 0, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 1,
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected refresh-conclusion and all-alert-themes filtered digest list to honor limit, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" {
		t.Fatalf("expected refresh-conclusion and all-alert-themes filtered digest list to keep first matching item after limit, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListAppliesLimitAfterRefreshConclusionAndAllAddedAndRemovedAlertThemes(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 39, 5, 0, time.UTC),
		Total:       5,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
					rt.ClosedResultTagBatchAlertThemeTradePressure,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "epsilon",
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AddedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		RemovedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
			rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		},
		Limit: 1,
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected refresh-conclusion and all-added-and-removed-themes filtered digest list to honor limit, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" {
		t.Fatalf("expected refresh-conclusion and all-added-and-removed-themes filtered digest list to keep first matching item after limit, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListAppliesLimitAfterRefreshConclusionAndAddedAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 39, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AddedAlertThemes:  []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded},
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AddedAlertTheme:   rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		Limit:             1,
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected combo added-theme filtered digest list to honor limit, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" {
		t.Fatalf("expected combo added-theme filtered digest list to keep first matching item after limit, got %+v", filtered.Items)
	}
}

func TestRuntimeFilterClosedResultTagBatchTrendDigestListAppliesLimitAfterRefreshConclusionAndRemovedAlertTheme(t *testing.T) {
	r := rt.New()

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Date(2026, time.June, 26, 21, 40, 0, 0, time.UTC),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:            "alpha",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			{
				Version:            "beta",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			{
				Version:            "gamma",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeAuctionPressure},
			},
			{
				Version:            "delta",
				RefreshConclusion:  rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
		},
	}

	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		RemovedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
		Limit:             1,
	})
	if filtered.Total != 1 || len(filtered.Items) != 1 {
		t.Fatalf("expected combo removed-theme filtered digest list to honor limit, got %+v", filtered)
	}
	if filtered.Items[0].Version != "alpha" {
		t.Fatalf("expected combo removed-theme filtered digest list to keep first matching item after limit, got %+v", filtered.Items)
	}
}

func TestRuntimeLoadsTradeArchiveAcrossProcessFromJSONRepository(t *testing.T) {
	root := t.TempDir()
	repoA := jsonrepo.NewTradeArchiveRepository(filepath.Join(root, "trade-archives"))
	r1 := rt.New()
	r1.SetTradeArchiveRepository(repoA)

	inv := r1.Inventory()
	eco := r1.Economy()
	if err := inv.Grant("trade-restore-left", "potion", 2); err != nil {
		t.Fatalf("grant left potions: %v", err)
	}
	if err := eco.GrantCurrency("trade-restore-right", "gold", 30); err != nil {
		t.Fatalf("grant right gold: %v", err)
	}

	session, err := r1.Trade().Open("trade-restore-left", "trade-restore-right")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := r1.Trade().Offer(session.ID, "trade-restore-left", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
	}); err != nil {
		t.Fatalf("offer left: %v", err)
	}
	if _, err := r1.Trade().Offer(session.ID, "trade-restore-right", trade.Offer{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 15}},
	}); err != nil {
		t.Fatalf("offer right: %v", err)
	}
	if _, err := r1.Trade().Confirm(session.ID, "trade-restore-left"); err != nil {
		t.Fatalf("confirm left: %v", err)
	}
	completed, err := r1.Trade().Confirm(session.ID, "trade-restore-right")
	if err != nil {
		t.Fatalf("confirm right: %v", err)
	}
	if completed.Status != trade.StatusCompleted {
		t.Fatalf("expected completed trade, got %+v", completed)
	}

	r2 := rt.New()
	r2.SetTradeArchiveRepository(jsonrepo.NewTradeArchiveRepository(filepath.Join(root, "trade-archives")))
	archive, ok, err := r2.LoadTradeArchive(session.ID)
	if err != nil {
		t.Fatalf("load trade archive from restored runtime: %v", err)
	}
	if !ok {
		t.Fatalf("expected restored runtime to load trade archive")
	}
	if archive.Status != trade.StatusCompleted || archive.Settlement == nil {
		t.Fatalf("expected completed archive with settlement, got %+v", archive)
	}
	if len(archive.Settlement.LeftToRight.Items) != 1 || archive.Settlement.RightToLeft.Currencies[0].Amount != 15 {
		t.Fatalf("expected restored settlement payload, got %+v", archive.Settlement)
	}
}

func TestRuntimeLoadsClosedAuctionListingAcrossProcessFromJSONRepository(t *testing.T) {
	root := t.TempDir()
	repoA := jsonrepo.NewClosedAuctionListingRepository(filepath.Join(root, "auction-closed"))
	r1 := rt.New()
	r1.SetClosedAuctionListingRepository(repoA)

	inv := r1.Inventory()
	eco := r1.Economy()
	if err := inv.Grant("auction-restore-seller", "emerald", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("auction-restore-buyer", "gold", 120); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	listing, err := r1.Auction().List(auction.Listing{
		SellerID:   "auction-restore-seller",
		ItemID:     "emerald",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	sold, err := r1.Auction().Buy(listing.ID, "auction-restore-buyer")
	if err != nil {
		t.Fatalf("buy auction: %v", err)
	}
	if sold.Status != auction.StatusSold {
		t.Fatalf("expected sold listing, got %+v", sold)
	}

	r2 := rt.New()
	r2.SetClosedAuctionListingRepository(jsonrepo.NewClosedAuctionListingRepository(filepath.Join(root, "auction-closed")))
	closed, ok, err := r2.LoadClosedAuctionListing(listing.ID)
	if err != nil {
		t.Fatalf("load closed auction listing from restored runtime: %v", err)
	}
	if !ok {
		t.Fatalf("expected restored runtime to load closed auction listing")
	}
	if closed.Status != auction.StatusSold || closed.SaleResult == nil {
		t.Fatalf("expected sold closed listing with sale result, got %+v", closed)
	}
	if closed.SaleResult.BuyerID != "auction-restore-buyer" || closed.SaleResult.BuyerPayment != 100 {
		t.Fatalf("expected restored sale result, got %+v", closed.SaleResult)
	}
}

func TestRuntimeTradeArchiveSaveFailureCreatesReplayableCompensationTask(t *testing.T) {
	store := rt.NewMemoryCompensationTaskStore()
	failingRepo := &runtimeTradeArchiveRepositoryStub{failSave: errors.New("archive store temporarily unavailable")}

	r := rt.New()
	r.SetCompensationTaskStore(store)
	r.SetTradeArchiveRepository(failingRepo)

	inv := r.Inventory()
	eco := r.Economy()
	if err := inv.Grant("trade-comp-left", "potion", 1); err != nil {
		t.Fatalf("grant left item: %v", err)
	}
	if err := eco.GrantCurrency("trade-comp-right", "gold", 20); err != nil {
		t.Fatalf("grant right gold: %v", err)
	}

	session, err := r.Trade().Open("trade-comp-left", "trade-comp-right")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := r.Trade().Offer(session.ID, "trade-comp-left", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer left: %v", err)
	}
	if _, err := r.Trade().Offer(session.ID, "trade-comp-right", trade.Offer{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	}); err != nil {
		t.Fatalf("offer right: %v", err)
	}
	if _, err := r.Trade().Confirm(session.ID, "trade-comp-left"); err != nil {
		t.Fatalf("confirm left: %v", err)
	}
	if _, err := r.Trade().Confirm(session.ID, "trade-comp-right"); err == nil {
		t.Fatalf("expected archive save failure to surface from confirm")
	}

	tasks := r.QueryCompensationTasks(rt.CompensationTaskQuery{
		Kind:  rt.CompensationTaskKindTradeArchiveSave,
		Limit: 10,
	})
	if len(tasks) != 1 {
		t.Fatalf("expected one trade archive compensation task, got %+v", tasks)
	}
	if tasks[0].TradeArchive == nil || tasks[0].TradeArchive.SessionID != session.ID {
		t.Fatalf("expected compensation task to carry trade archive payload, got %+v", tasks[0])
	}

	successRepo := &runtimeTradeArchiveRepositoryStub{}
	r.SetTradeArchiveRepository(successRepo)
	result, err := r.ReplayPendingCompensationTasks(context.Background(), 10)
	if err != nil {
		t.Fatalf("replay trade archive compensation tasks: %v", err)
	}
	if result.Attempted != 1 || result.Succeeded != 1 || result.Failed != 0 {
		t.Fatalf("expected one successful replay, got %+v", result)
	}
	archive, ok, err := successRepo.LoadTradeArchive(session.ID)
	if err != nil {
		t.Fatalf("load replayed archive: %v", err)
	}
	if !ok || archive.Status != trade.StatusCompleted || archive.Settlement == nil {
		t.Fatalf("expected replayed trade archive persisted, got %+v", archive)
	}
}

func TestRuntimeClosedAuctionListingSaveFailureCreatesReplayableCompensationTask(t *testing.T) {
	store := rt.NewMemoryCompensationTaskStore()
	failingRepo := &runtimeClosedAuctionListingRepositoryStub{failSave: errors.New("closed listing store temporarily unavailable")}

	r := rt.New()
	r.SetCompensationTaskStore(store)
	r.SetClosedAuctionListingRepository(failingRepo)

	inv := r.Inventory()
	eco := r.Economy()
	if err := inv.Grant("auction-comp-seller", "ruby", 1); err != nil {
		t.Fatalf("grant seller item: %v", err)
	}
	if err := eco.GrantCurrency("auction-comp-buyer", "gold", 120); err != nil {
		t.Fatalf("grant buyer gold: %v", err)
	}

	listing, err := r.Auction().List(auction.Listing{
		SellerID:   "auction-comp-seller",
		ItemID:     "ruby",
		Quantity:   1,
		CurrencyID: "gold",
		Price:      100,
	})
	if err != nil {
		t.Fatalf("list auction: %v", err)
	}
	if _, err := r.Auction().Buy(listing.ID, "auction-comp-buyer"); err == nil {
		t.Fatalf("expected closed auction listing save failure to surface from buy")
	}

	tasks := r.QueryCompensationTasks(rt.CompensationTaskQuery{
		Kind:  rt.CompensationTaskKindClosedAuctionListingSave,
		Limit: 10,
	})
	if len(tasks) != 1 {
		t.Fatalf("expected one closed auction listing compensation task, got %+v", tasks)
	}
	if tasks[0].ClosedListing == nil || tasks[0].ClosedListing.ID != listing.ID {
		t.Fatalf("expected compensation task to carry closed listing payload, got %+v", tasks[0])
	}

	successRepo := &runtimeClosedAuctionListingRepositoryStub{}
	r.SetClosedAuctionListingRepository(successRepo)
	result, err := r.ReplayPendingCompensationTasks(context.Background(), 10)
	if err != nil {
		t.Fatalf("replay closed auction listing compensation tasks: %v", err)
	}
	if result.Attempted != 1 || result.Succeeded != 1 || result.Failed != 0 {
		t.Fatalf("expected one successful replay, got %+v", result)
	}
	closed, ok, err := successRepo.LoadClosedListing(listing.ID)
	if err != nil {
		t.Fatalf("load replayed closed listing: %v", err)
	}
	if !ok || closed.Status != auction.StatusSold || closed.SaleResult == nil {
		t.Fatalf("expected replayed closed listing persisted, got %+v", closed)
	}
}
