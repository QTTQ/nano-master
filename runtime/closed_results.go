package runtime

import (
	"time"

	"github.com/QTTQ/nano-master/auction"
	"github.com/QTTQ/nano-master/trade"
)

// TradeArchiveRepository 保存并恢复交易关闭记录。
type TradeArchiveRepository interface {
	trade.ArchiveStore
	LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error)
}

// ClosedAuctionListingRepository 保存并恢复拍卖关闭记录。
type ClosedAuctionListingRepository interface {
	auction.ClosedListingStore
	LoadClosedListing(listingID string) (auction.Listing, bool, error)
}

// TradeArchiveQuery 是可选存储实现使用的交易归档查询条件。
type TradeArchiveQuery struct {
	PlayerID           string
	Status             trade.Status
	CloseReason        trade.CloseReason
	RejectionCode      string
	RejectedByPlayerID string
	AuditTag           string
	ClosedFrom         time.Time
	ClosedTo           time.Time
	Cursor             string
	Offset             int
	Limit              int
}

// TradeArchiveQueryResult 是交易归档分页结果。
type TradeArchiveQueryResult struct {
	Items       []trade.ArchiveRecord
	Total       int
	Offset      int
	Limit       int
	HasPrevious bool
	HasNext     bool
	NextCursor  string
}

// TradeArchiveSummary 是可选管理工具使用的交易归档摘要。
type TradeArchiveSummary struct {
	Total                int
	ByStatus             map[trade.Status]int
	ByCloseReason        map[trade.CloseReason]int
	ByRejectionCode      map[string]int
	ByRejectedByPlayerID map[string]int
	ByAuditTag           map[string]int
}

// ClosedAuctionListingQuery 是可选存储实现使用的拍卖归档查询条件。
type ClosedAuctionListingQuery struct {
	SellerID   string
	BuyerID    string
	MarketID   string
	Status     auction.Status
	AuditTag   string
	ClosedFrom time.Time
	ClosedTo   time.Time
	Cursor     string
	Offset     int
	Limit      int
}

// ClosedAuctionListingQueryResult 是拍卖归档分页结果。
type ClosedAuctionListingQueryResult struct {
	Items       []auction.Listing
	Total       int
	Offset      int
	Limit       int
	HasPrevious bool
	HasNext     bool
	NextCursor  string
}

// ClosedAuctionListingSummary 是可选管理工具使用的拍卖归档摘要。
type ClosedAuctionListingSummary struct {
	Total      int
	ByStatus   map[auction.Status]int
	ByAuditTag map[string]int
}

type runtimeTradeArchiveStore struct{ runtime *Runtime }

// SaveTradeArchive 把交易归档委托给 Runtime 配置的持久化仓储。
func (s runtimeTradeArchiveStore) SaveTradeArchive(record trade.ArchiveRecord) error {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.persistTradeArchive(record)
}

type runtimeClosedAuctionListingStore struct{ runtime *Runtime }

// SaveClosedListing 把已关闭拍卖挂单委托给 Runtime 的归档路径。
func (s runtimeClosedAuctionListingStore) SaveClosedListing(listing auction.Listing) error {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.persistClosedAuctionListing(listing)
}

// SetTradeArchiveRepository 设置可选交易归档仓储。
func (r *Runtime) SetTradeArchiveRepository(repo TradeArchiveRepository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tradeArchives = repo
	if r.trade == nil {
		return
	}
	if repo == nil {
		r.trade.SetArchiveStore(nil)
		return
	}
	r.trade.SetArchiveStore(runtimeTradeArchiveStore{runtime: r})
}

// TradeArchiveRepository 返回交易归档仓储。
func (r *Runtime) TradeArchiveRepository() TradeArchiveRepository {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tradeArchives
}

// SetClosedAuctionListingRepository 设置可选拍卖归档仓储。
func (r *Runtime) SetClosedAuctionListingRepository(repo ClosedAuctionListingRepository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closedAuctionListings = repo
	if r.auction == nil {
		return
	}
	if repo == nil {
		r.auction.SetClosedListingStore(nil)
		return
	}
	r.auction.SetClosedListingStore(runtimeClosedAuctionListingStore{runtime: r})
}

// ClosedAuctionListingRepository 返回拍卖归档仓储。
func (r *Runtime) ClosedAuctionListingRepository() ClosedAuctionListingRepository {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closedAuctionListings
}

func (r *Runtime) persistTradeArchive(record trade.ArchiveRecord) error {
	repo := r.TradeArchiveRepository()
	if repo == nil {
		return nil
	}
	if err := repo.SaveTradeArchive(record); err != nil {
		return joinErrors(err, r.recordTradeArchiveCompensationTask(record, err))
	}
	return nil
}

func (r *Runtime) persistClosedAuctionListing(listing auction.Listing) error {
	repo := r.ClosedAuctionListingRepository()
	if repo == nil {
		return nil
	}
	if err := repo.SaveClosedListing(listing); err != nil {
		return joinErrors(err, r.recordClosedAuctionListingCompensationTask(listing, err))
	}
	return nil
}
