package auction

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
)

var (
	// ErrListingNotFound 表示拍卖条目不存在。
	ErrListingNotFound = errors.New("auction listing not found")
	// ErrSellerIDRequired 表示卖家不能为空。
	ErrSellerIDRequired = errors.New("auction seller id is required")
	// ErrBuyerIDRequired 表示买家不能为空。
	ErrBuyerIDRequired = errors.New("auction buyer id is required")
	// ErrItemIDRequired 表示物品 ID 不能为空。
	ErrItemIDRequired = errors.New("auction item id is required")
	// ErrCurrencyIDRequired 表示货币 ID 不能为空。
	ErrCurrencyIDRequired = errors.New("auction currency id is required")
	// ErrListingClosed 表示拍卖条目已经结束。
	ErrListingClosed = errors.New("auction listing already closed")
	// ErrSellerMismatch 表示只有卖家本人可以取消条目。
	ErrSellerMismatch = errors.New("auction seller mismatch")
	// ErrBidTooLow 表示新的竞价没有超过当前有效报价。
	ErrBidTooLow = errors.New("auction bid is too low")
	// ErrSelfPurchase 表示卖家不能购买自己的拍卖条目。
	ErrSelfPurchase = errors.New("auction self purchase is not allowed")
	// ErrBidderMismatch 表示只有当前最高竞价者本人可以撤回竞价。
	ErrBidderMismatch = errors.New("auction bidder mismatch")
)

// Status 表示拍卖条目状态。
type Status string

const (
	// StatusListed 表示条目已上架。
	StatusListed Status = "listed"
	// StatusBidding 表示条目已经进入竞价阶段。
	StatusBidding Status = "bidding"
	// StatusSold 表示条目已售出。
	StatusSold Status = "sold"
	// StatusCancelled 表示条目已取消。
	StatusCancelled Status = "cancelled"
)

// Listing 表示一条拍卖行上架记录。
type Listing struct {
	ID              string `json:"id"`
	SellerID        string `json:"sellerId"`
	BuyerID         string `json:"buyerId,omitempty"`
	HighestBidderID string `json:"highestBidderId,omitempty"`
	// MarketID 表示该条目所属的市场范围或市场分区。
	// 当前先作为最小筛选骨架，后续可继续扩展为跨服市场、区域市场或专题市场。
	MarketID       string    `json:"marketId,omitempty"`
	ItemID         string    `json:"itemId"`
	Quantity       int       `json:"quantity"`
	CurrencyID     string    `json:"currencyId"`
	Price          int       `json:"price"`
	CurrentBid     int       `json:"currentBid,omitempty"`
	BidCount       int       `json:"bidCount,omitempty"`
	FeeAmount      int       `json:"feeAmount,omitempty"`
	SellerProceeds int       `json:"sellerProceeds,omitempty"`
	Status         Status    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
	ExpiresAt      time.Time `json:"expiresAt,omitempty"`
	ClosedAt       time.Time `json:"closedAt,omitempty"`
	// BidHistory 记录该条目仍然有效的最小竞价历史。
	// 当前用于支持“最高价撤回后恢复次高价”的运行时语义，不直接承诺完整审计存档。
	BidHistory []BidEntry `json:"bidHistory,omitempty"`
	// SaleResult 表示一次拍卖购买完成后的结构化成交结果。
	// 它把买家支付、税费和卖家净收益固定下来，便于幂等返回和后续审计。
	SaleResult *SaleResult `json:"saleResult,omitempty"`
	// AuditTags 表示这条关闭结果附带的治理标签。
	// 它让补偿、运营和人工巡检可以直接在统一关闭结果视图上挂高风险、需补偿等语义。
	AuditTags []string `json:"auditTags,omitempty"`
}

// BidEntry 表示一条最小竞价历史记录。
// Active=true 表示该出价仍然有效，可在更高报价撤回后重新成为当前最高价。
type BidEntry struct {
	BidderID  string    `json:"bidderId"`
	Amount    int       `json:"amount"`
	CreatedAt time.Time `json:"createdAt"`
	Active    bool      `json:"active"`
}

// SaleResult 表示一次拍卖成交的结构化结果。
type SaleResult struct {
	SellerID       string    `json:"sellerId"`
	BuyerID        string    `json:"buyerId"`
	CurrencyID     string    `json:"currencyId"`
	BuyerPayment   int       `json:"buyerPayment"`
	FeeAmount      int       `json:"feeAmount"`
	SellerProceeds int       `json:"sellerProceeds"`
	CompletedAt    time.Time `json:"completedAt"`
}

// ClosedListingStore 定义拍卖关闭结果的最小持久化接口。
// 它让成交、取消和过期关闭后的条目结果可以交给外部仓储统一落盘。
type ClosedListingStore interface {
	SaveClosedListing(listing Listing) error
}

// AuditTagStrategy 定义拍卖关闭结果的自动打标策略。
// 它让框架可基于成交、取消、税费和竞价收尾语义自动生成治理标签，同时允许业务侧替换默认规则。
type AuditTagStrategy interface {
	BuildAuditTags(listing Listing) []string
}

// DefaultAuditTagStrategy 提供拍卖关闭结果的默认自动打标规则。
// 当前优先覆盖最常见的治理语义：完成、人工复核和税费结算。
type DefaultAuditTagStrategy struct{}

// BuildAuditTags 根据拍卖关闭结果生成默认治理标签。
func (DefaultAuditTagStrategy) BuildAuditTags(listing Listing) []string {
	tags := make([]string, 0, 3)
	switch listing.Status {
	case StatusSold:
		tags = append(tags, "completed")
	case StatusCancelled:
		tags = append(tags, "manual_review")
	}
	if listing.SaleResult != nil && listing.FeeAmount > 0 {
		tags = append(tags, "taxed")
	}
	return normalizeAuctionAuditTags(tags)
}

// Service 提供拍卖行条目的通用内存实现。
// 它当前只承载上架、购买和取消状态，不直接实现税费、竞价和真实结算。
type Service struct {
	mu               sync.RWMutex
	nextID           atomic.Uint64
	listings         map[string]Listing
	inv              *inventory.Service
	eco              *economy.Service
	closed           ClosedListingStore
	auditTagStrategy AuditTagStrategy
	feeBPS           int
	listingTTL       time.Duration
}

// SearchQuery 表示一次拍卖搜索条件。
// 当前支持卖家、最高竞价者、物品、市场范围、价格区间、状态与分页排序过滤。
type SearchQuery struct {
	SellerID  string    `json:"sellerId,omitempty"`
	BidderID  string    `json:"bidderId,omitempty"`
	MarketID  string    `json:"marketId,omitempty"`
	ItemID    string    `json:"itemId,omitempty"`
	Status    Status    `json:"status,omitempty"`
	Statuses  []Status  `json:"statuses,omitempty"`
	MinPrice  int       `json:"minPrice,omitempty"`
	MaxPrice  int       `json:"maxPrice,omitempty"`
	SortBy    SortBy    `json:"sortBy,omitempty"`
	SortOrder SortOrder `json:"sortOrder,omitempty"`
	Offset    int       `json:"offset,omitempty"`
	Limit     int       `json:"limit,omitempty"`
}

// SearchResult 表示一次拍卖分页查询结果。
// 它保留结果总数和窗口信息，方便网关或上层界面直接渲染分页状态。
type SearchResult struct {
	Items       []Listing `json:"items"`
	Total       int       `json:"total"`
	Offset      int       `json:"offset"`
	Limit       int       `json:"limit"`
	HasPrevious bool      `json:"hasPrevious"`
	HasNext     bool      `json:"hasNext"`
}

// BidSnapshot 表示一个条目的最小竞价快照。
// 它面向网关、日志和审计视图，直接暴露当前最高报价、仍然有效的竞价链路以及完整最小历史。
type BidSnapshot struct {
	ListingID       string     `json:"listingId"`
	HighestBidderID string     `json:"highestBidderId,omitempty"`
	CurrentBid      int        `json:"currentBid"`
	ActiveBids      []BidEntry `json:"activeBids,omitempty"`
	History         []BidEntry `json:"history,omitempty"`
}

// SortBy 表示拍卖查询的排序字段。
type SortBy string

const (
	// SortByCreatedAt 表示按创建时间排序。
	SortByCreatedAt SortBy = "created_at"
	// SortByPrice 表示按一口价排序。
	SortByPrice SortBy = "price"
	// SortByCurrentBid 表示按当前最高竞价排序。
	SortByCurrentBid SortBy = "current_bid"
)

// SortOrder 表示拍卖查询的排序方向。
type SortOrder string

const (
	// SortOrderAsc 表示升序。
	SortOrderAsc SortOrder = "asc"
	// SortOrderDesc 表示降序。
	SortOrderDesc SortOrder = "desc"
)

// New 创建拍卖行服务。
func New() *Service {
	return NewWithAssets(nil, nil)
}

// NewWithAssets 创建带真实资产结算能力的拍卖行服务。
// 当接入背包和货币服务后，上架会冻结卖家物品，购买会扣除买家货币并给卖家发放净收益。
func NewWithAssets(inv *inventory.Service, eco *economy.Service) *Service {
	return &Service{
		listings:         map[string]Listing{},
		inv:              inv,
		eco:              eco,
		auditTagStrategy: DefaultAuditTagStrategy{},
	}
}

// SetClosedListingStore 设置拍卖关闭结果仓储。
// 条目进入成交、取消或过期关闭态后，服务会把关闭结果交给该仓储做持久化。
func (s *Service) SetClosedListingStore(store ClosedListingStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = store
}

// SetAuditTagStrategy 设置拍卖关闭结果自动打标策略。
// 传入 nil 时会回退到默认策略，避免服务进入“完全不打标”的意外状态。
func (s *Service) SetAuditTagStrategy(strategy AuditTagStrategy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strategy == nil {
		s.auditTagStrategy = DefaultAuditTagStrategy{}
		return
	}
	s.auditTagStrategy = strategy
}

// SetFeeRate 设置拍卖手续费率，单位为基点。
// 例如 1000 表示 10%，500 表示 5%。
func (s *Service) SetFeeRate(feeBPS int) {
	if feeBPS < 0 {
		feeBPS = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feeBPS = feeBPS
}

// SetListingTTL 设置拍卖条目的默认有效期。
// 小于等于 0 表示不启用自动过期，由业务层自行决定何时关闭。
func (s *Service) SetListingTTL(ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listingTTL = ttl
}

// List 创建一条新的拍卖条目。
func (s *Service) List(listing Listing) (Listing, error) {
	if listing.SellerID == "" {
		return Listing{}, ErrSellerIDRequired
	}
	if listing.ItemID == "" {
		return Listing{}, ErrItemIDRequired
	}
	if listing.CurrencyID == "" {
		return Listing{}, ErrCurrencyIDRequired
	}
	if listing.Quantity <= 0 {
		listing.Quantity = 1
	}
	if listing.Price < 0 {
		listing.Price = 0
	}
	listing.AuditTags = normalizeAuctionAuditTags(listing.AuditTags)
	if s.inv != nil {
		if err := s.inv.Freeze(listing.SellerID, listing.ItemID, listing.Quantity); err != nil {
			return Listing{}, err
		}
	}
	listing.ID = fmt.Sprintf("auction-%d", s.nextID.Add(1))
	listing.Status = StatusListed
	listing.CreatedAt = time.Now()
	if s.listingTTL > 0 {
		listing.ExpiresAt = listing.CreatedAt.Add(s.listingTTL)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.listings[listing.ID] = listing
	return listing, nil
}

// SetAuditTags 设置一条拍卖记录的治理标签。
// 它既可在条目关闭前预先标记，也可在条目关闭后补打标签；若条目已关闭且配置了关闭仓储，会同步刷新关闭结果。
func (s *Service) SetAuditTags(listingID string, tags []string) (Listing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	listing, ok := s.listings[listingID]
	if !ok {
		return Listing{}, ErrListingNotFound
	}
	listing.AuditTags = normalizeAuctionAuditTags(tags)
	s.listings[listingID] = cloneListing(listing)
	if listing.Status == StatusSold || listing.Status == StatusCancelled {
		if err := s.persistClosedListingLocked(listing); err != nil {
			return cloneListing(listing), err
		}
	}
	return cloneListing(listing), nil
}

// Bid 为一条拍卖记录提交新的竞价。
// 这里采用“最高报价冻结、被超越后回退”的最小模型，先把竞价状态机立住。
func (s *Service) Bid(listingID, bidderID string, amount int) (Listing, error) {
	if bidderID == "" {
		return Listing{}, ErrBuyerIDRequired
	}
	if amount <= 0 {
		return Listing{}, ErrBidTooLow
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	listing, ok := s.listings[listingID]
	if !ok {
		return Listing{}, ErrListingNotFound
	}
	if listing.Status != StatusListed && listing.Status != StatusBidding {
		return Listing{}, ErrListingClosed
	}
	minBid := listing.Price
	if listing.CurrentBid > minBid {
		minBid = listing.CurrentBid
	}
	if amount <= minBid {
		return Listing{}, ErrBidTooLow
	}
	if s.eco != nil {
		if err := s.eco.FreezeCurrency(bidderID, listing.CurrencyID, amount); err != nil {
			return Listing{}, err
		}
		if listing.HighestBidderID != "" && listing.CurrentBid > 0 {
			if err := s.eco.ReleaseFrozenCurrency(listing.HighestBidderID, listing.CurrencyID, listing.CurrentBid); err != nil {
				_ = s.eco.ReleaseFrozenCurrency(bidderID, listing.CurrencyID, amount)
				return Listing{}, err
			}
		}
	}
	deactivateBidHistoryEntries(&listing, bidderID)
	listing.HighestBidderID = bidderID
	listing.CurrentBid = amount
	listing.BidCount++
	listing.Status = StatusBidding
	listing.BidHistory = append(listing.BidHistory, BidEntry{
		BidderID:  bidderID,
		Amount:    amount,
		CreatedAt: time.Now(),
		Active:    true,
	})
	s.listings[listingID] = cloneListing(listing)
	return cloneListing(listing), nil
}

// WithdrawBid 允许当前最高竞价者主动撤回自己的竞价。
// 若撤回后仍存在有效次高报价，则条目会恢复为 bidding，并重新把冻结资金挂回新的最高竞价者。
// 若已经没有任何有效报价，则条目恢复为可继续竞价的 listed 状态。
func (s *Service) WithdrawBid(listingID, bidderID string) (Listing, error) {
	if bidderID == "" {
		return Listing{}, ErrBuyerIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	listing, ok := s.listings[listingID]
	if !ok {
		return Listing{}, ErrListingNotFound
	}
	if listing.Status != StatusBidding {
		return Listing{}, ErrListingClosed
	}
	if listing.HighestBidderID != bidderID {
		return Listing{}, ErrBidderMismatch
	}
	markHighestBidWithdrawn(&listing, bidderID, listing.CurrentBid)
	previous, hasPrevious := selectHighestActiveBid(listing)
	if hasPrevious && s.eco != nil && previous.Amount > 0 {
		if err := s.eco.FreezeCurrency(previous.BidderID, listing.CurrencyID, previous.Amount); err != nil {
			restoreBidHistoryEntry(&listing, bidderID, listing.CurrentBid)
			return Listing{}, err
		}
	}
	if s.eco != nil && listing.CurrentBid > 0 {
		if err := s.eco.ReleaseFrozenCurrency(bidderID, listing.CurrencyID, listing.CurrentBid); err != nil {
			if hasPrevious && previous.Amount > 0 {
				_ = s.eco.ReleaseFrozenCurrency(previous.BidderID, listing.CurrencyID, previous.Amount)
			}
			restoreBidHistoryEntry(&listing, bidderID, listing.CurrentBid)
			return Listing{}, err
		}
	}
	if hasPrevious {
		listing.HighestBidderID = previous.BidderID
		listing.CurrentBid = previous.Amount
		listing.Status = StatusBidding
	} else {
		listing.HighestBidderID = ""
		listing.CurrentBid = 0
		listing.Status = StatusListed
	}
	s.listings[listingID] = cloneListing(listing)
	return cloneListing(listing), nil
}

// Buy 购买一条已上架的拍卖条目。
func (s *Service) Buy(listingID, buyerID string) (Listing, error) {
	if buyerID == "" {
		return Listing{}, ErrBuyerIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	listing, ok := s.listings[listingID]
	if !ok {
		return Listing{}, ErrListingNotFound
	}
	if listing.SellerID == buyerID {
		return Listing{}, ErrSelfPurchase
	}
	if listing.Status == StatusSold {
		if listing.BuyerID != buyerID {
			return Listing{}, ErrListingClosed
		}
		if err := s.persistClosedListingLocked(listing); err != nil {
			return cloneListing(listing), err
		}
		return cloneListing(listing), nil
	}
	if listing.Status != StatusListed {
		return Listing{}, ErrListingClosed
	}
	if s.eco != nil {
		if err := s.eco.FreezeCurrency(buyerID, listing.CurrencyID, listing.Price); err != nil {
			return Listing{}, err
		}
		if err := s.eco.ConsumeFrozenCurrency(buyerID, listing.CurrencyID, listing.Price); err != nil {
			_ = s.eco.ReleaseFrozenCurrency(buyerID, listing.CurrencyID, listing.Price)
			return Listing{}, err
		}
	}
	if s.inv != nil {
		if err := s.inv.ConsumeFrozen(listing.SellerID, listing.ItemID, listing.Quantity); err != nil {
			return Listing{}, err
		}
		if err := s.inv.Grant(buyerID, listing.ItemID, listing.Quantity); err != nil {
			return Listing{}, err
		}
	}
	feeAmount := listing.Price * s.feeBPS / 10000
	if feeAmount < 0 {
		feeAmount = 0
	}
	if feeAmount > listing.Price {
		feeAmount = listing.Price
	}
	sellerProceeds := listing.Price - feeAmount
	if s.eco != nil && sellerProceeds > 0 {
		if err := s.eco.GrantCurrency(listing.SellerID, listing.CurrencyID, sellerProceeds); err != nil {
			return Listing{}, err
		}
	}
	completedAt := time.Now()
	listing.BuyerID = buyerID
	listing.FeeAmount = feeAmount
	listing.SellerProceeds = sellerProceeds
	listing.Status = StatusSold
	listing.ClosedAt = completedAt
	listing.SaleResult = &SaleResult{
		SellerID:       listing.SellerID,
		BuyerID:        buyerID,
		CurrencyID:     listing.CurrencyID,
		BuyerPayment:   listing.Price,
		FeeAmount:      feeAmount,
		SellerProceeds: sellerProceeds,
		CompletedAt:    completedAt,
	}
	s.listings[listingID] = cloneListing(listing)
	if err := s.persistClosedListingLocked(listing); err != nil {
		return cloneListing(listing), err
	}
	return cloneListing(listing), nil
}

// Cancel 取消一条拍卖条目。
func (s *Service) Cancel(listingID, sellerID string) (Listing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	listing, ok := s.listings[listingID]
	if !ok {
		return Listing{}, ErrListingNotFound
	}
	if listing.SellerID != sellerID {
		return Listing{}, ErrSellerMismatch
	}
	if listing.Status != StatusListed {
		if listing.Status == StatusBidding && listing.HighestBidderID == "" {
			// no-op branch, keep below error path compact
		}
	}
	if listing.Status != StatusListed && listing.Status != StatusBidding {
		return Listing{}, ErrListingClosed
	}
	if s.eco != nil && listing.HighestBidderID != "" && listing.CurrentBid > 0 {
		if err := s.eco.ReleaseFrozenCurrency(listing.HighestBidderID, listing.CurrencyID, listing.CurrentBid); err != nil {
			return Listing{}, err
		}
	}
	if s.inv != nil {
		if err := s.inv.ReleaseFrozen(listing.SellerID, listing.ItemID, listing.Quantity); err != nil {
			return Listing{}, err
		}
	}
	listing.Status = StatusCancelled
	listing.ClosedAt = time.Now()
	s.listings[listingID] = cloneListing(listing)
	if err := s.persistClosedListingLocked(listing); err != nil {
		return cloneListing(listing), err
	}
	return cloneListing(listing), nil
}

// CloseExpired 关闭所有已经超过有效期的拍卖条目。
// 若存在最高报价，则按最高竞价成交；否则回退卖家冻结物品并结束条目。
func (s *Service) CloseExpired(now time.Time) ([]Listing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.IsZero() {
		now = time.Now()
	}
	closed := make([]Listing, 0)
	for listingID, listing := range s.listings {
		if listing.ExpiresAt.IsZero() || listing.ExpiresAt.After(now) {
			continue
		}
		if listing.Status != StatusListed && listing.Status != StatusBidding {
			continue
		}
		if listing.HighestBidderID == "" || listing.CurrentBid <= 0 {
			if s.inv != nil {
				if err := s.inv.ReleaseFrozen(listing.SellerID, listing.ItemID, listing.Quantity); err != nil {
					return nil, err
				}
			}
			listing.Status = StatusCancelled
			listing.ClosedAt = now
			s.listings[listingID] = cloneListing(listing)
			if err := s.persistClosedListingLocked(listing); err != nil {
				return nil, err
			}
			closed = append(closed, cloneListing(listing))
			continue
		}
		if err := s.closeExpiredBiddingLocked(&listing, now); err != nil {
			return nil, err
		}
		s.listings[listingID] = cloneListing(listing)
		if err := s.persistClosedListingLocked(listing); err != nil {
			return nil, err
		}
		closed = append(closed, cloneListing(listing))
	}
	sort.Slice(closed, func(i, j int) bool {
		return closed[i].ID < closed[j].ID
	})
	return closed, nil
}

// Search 按最小过滤条件搜索拍卖条目。
// 这里先走内存扫描，后续可替换成真正的索引或跨服查询实现。
func (s *Service) Search(query SearchQuery) ([]Listing, error) {
	page, err := s.SearchPage(query)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// SearchPage 按分页窗口返回拍卖条目和分页元数据。
// 它保留 Search 的过滤和排序语义，同时额外返回总数与翻页状态。
func (s *Service) SearchPage(query SearchQuery) (SearchResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Listing, 0, len(s.listings))
	for _, listing := range s.listings {
		if query.SellerID != "" && listing.SellerID != query.SellerID {
			continue
		}
		if query.BidderID != "" && listing.HighestBidderID != query.BidderID {
			continue
		}
		if query.MarketID != "" && listing.MarketID != query.MarketID {
			continue
		}
		if query.ItemID != "" && listing.ItemID != query.ItemID {
			continue
		}
		if query.Status != "" && listing.Status != query.Status {
			continue
		}
		if len(query.Statuses) > 0 && !containsAuctionStatus(query.Statuses, listing.Status) {
			continue
		}
		if query.MinPrice > 0 && listing.Price < query.MinPrice {
			continue
		}
		if query.MaxPrice > 0 && listing.Price > query.MaxPrice {
			continue
		}
		out = append(out, cloneListing(listing))
	}
	sortAuctionListings(out, query.SortBy, query.SortOrder)

	offset := query.Offset
	if offset < 0 {
		offset = 0
	}
	limit := query.Limit
	if limit < 0 {
		limit = 0
	}
	result := SearchResult{
		Items:       []Listing{},
		Total:       len(out),
		Offset:      offset,
		Limit:       limit,
		HasPrevious: offset > 0 && len(out) > 0,
	}
	if offset >= len(out) {
		return result, nil
	}
	window := out[offset:]
	if limit > 0 && limit < len(window) {
		window = window[:limit]
	}
	if limit <= 0 {
		result.Limit = len(window)
	}
	result.Items = window
	result.HasNext = offset+len(window) < len(out)
	return result, nil
}

func containsAuctionStatus(statuses []Status, status Status) bool {
	for _, candidate := range statuses {
		if candidate == status {
			return true
		}
	}
	return false
}

// Snapshot 返回当前所有拍卖条目快照。
func (s *Service) Snapshot() []Listing {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Listing, 0, len(s.listings))
	for _, listing := range s.listings {
		out = append(out, cloneListing(listing))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// BidSnapshot 返回某个拍卖条目的最小竞价快照。
// 当前快照既保留完整最小历史，也保留当前仍然有效的竞价链路，便于上层直接展示或记录。
func (s *Service) BidSnapshot(listingID string) (BidSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	listing, ok := s.listings[listingID]
	if !ok {
		return BidSnapshot{}, ErrListingNotFound
	}
	return buildBidSnapshot(listing), nil
}

func cloneListing(listing Listing) Listing {
	listing.BidHistory = cloneBidHistory(listing.BidHistory)
	listing.SaleResult = cloneSaleResult(listing.SaleResult)
	listing.AuditTags = cloneAuctionAuditTags(listing.AuditTags)
	return listing
}

func cloneAuctionAuditTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	cloned := make([]string, len(tags))
	copy(cloned, tags)
	return cloned
}

func normalizeAuctionAuditTags(tags []string) []string {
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
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeAuctionAuditTags(explicit, auto []string) []string {
	merged := make([]string, 0, len(explicit)+len(auto))
	merged = append(merged, explicit...)
	merged = append(merged, auto...)
	return normalizeAuctionAuditTags(merged)
}

func (s *Service) applyClosedListingAuditTagsLocked(listing Listing) Listing {
	strategy := s.auditTagStrategy
	if strategy == nil {
		strategy = DefaultAuditTagStrategy{}
	}
	listing.AuditTags = mergeAuctionAuditTags(listing.AuditTags, strategy.BuildAuditTags(listing))
	return listing
}

func (s *Service) persistClosedListingLocked(listing Listing) error {
	if s.closed == nil {
		return nil
	}
	return s.closed.SaveClosedListing(s.applyClosedListingAuditTagsLocked(cloneListing(listing)))
}

func cloneBidHistory(entries []BidEntry) []BidEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]BidEntry, len(entries))
	copy(out, entries)
	return out
}

func buildBidSnapshot(listing Listing) BidSnapshot {
	active := make([]BidEntry, 0, len(listing.BidHistory))
	for _, entry := range listing.BidHistory {
		if entry.Active {
			active = append(active, entry)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].Amount != active[j].Amount {
			return active[i].Amount > active[j].Amount
		}
		return active[i].CreatedAt.After(active[j].CreatedAt)
	})
	return BidSnapshot{
		ListingID:       listing.ID,
		HighestBidderID: listing.HighestBidderID,
		CurrentBid:      listing.CurrentBid,
		ActiveBids:      cloneBidHistory(active),
		History:         cloneBidHistory(listing.BidHistory),
	}
}

func (s *Service) closeExpiredBiddingLocked(listing *Listing, now time.Time) error {
	if listing == nil {
		return nil
	}
	if s.eco != nil {
		if err := s.eco.ConsumeFrozenCurrency(listing.HighestBidderID, listing.CurrencyID, listing.CurrentBid); err != nil {
			return err
		}
	}
	if s.inv != nil {
		if err := s.inv.ConsumeFrozen(listing.SellerID, listing.ItemID, listing.Quantity); err != nil {
			return err
		}
		if err := s.inv.Grant(listing.HighestBidderID, listing.ItemID, listing.Quantity); err != nil {
			return err
		}
	}
	feeAmount := listing.CurrentBid * s.feeBPS / 10000
	if feeAmount < 0 {
		feeAmount = 0
	}
	if feeAmount > listing.CurrentBid {
		feeAmount = listing.CurrentBid
	}
	sellerProceeds := listing.CurrentBid - feeAmount
	if s.eco != nil && sellerProceeds > 0 {
		if err := s.eco.GrantCurrency(listing.SellerID, listing.CurrencyID, sellerProceeds); err != nil {
			return err
		}
	}
	listing.BuyerID = listing.HighestBidderID
	listing.FeeAmount = feeAmount
	listing.SellerProceeds = sellerProceeds
	listing.Status = StatusSold
	listing.ClosedAt = now
	listing.SaleResult = &SaleResult{
		SellerID:       listing.SellerID,
		BuyerID:        listing.HighestBidderID,
		CurrencyID:     listing.CurrencyID,
		BuyerPayment:   listing.CurrentBid,
		FeeAmount:      feeAmount,
		SellerProceeds: sellerProceeds,
		CompletedAt:    now,
	}
	return nil
}

func sortAuctionListings(listings []Listing, sortBy SortBy, sortOrder SortOrder) {
	if len(listings) <= 1 {
		return
	}
	desc := sortOrder == SortOrderDesc
	sort.Slice(listings, func(i, j int) bool {
		left := listings[i]
		right := listings[j]
		switch sortBy {
		case SortByPrice:
			if left.Price != right.Price {
				if desc {
					return left.Price > right.Price
				}
				return left.Price < right.Price
			}
		case SortByCurrentBid:
			if left.CurrentBid != right.CurrentBid {
				if desc {
					return left.CurrentBid > right.CurrentBid
				}
				return left.CurrentBid < right.CurrentBid
			}
		case SortByCreatedAt, "":
			if !left.CreatedAt.Equal(right.CreatedAt) {
				if desc {
					return left.CreatedAt.After(right.CreatedAt)
				}
				return left.CreatedAt.Before(right.CreatedAt)
			}
		default:
			if !left.CreatedAt.Equal(right.CreatedAt) {
				if desc {
					return left.CreatedAt.After(right.CreatedAt)
				}
				return left.CreatedAt.Before(right.CreatedAt)
			}
		}
		return left.ID < right.ID
	})
}

func cloneSaleResult(result *SaleResult) *SaleResult {
	if result == nil {
		return nil
	}
	copy := *result
	return &copy
}

func deactivateBidHistoryEntries(listing *Listing, bidderID string) {
	if listing == nil || bidderID == "" {
		return
	}
	for i := range listing.BidHistory {
		if listing.BidHistory[i].BidderID == bidderID && listing.BidHistory[i].Active {
			listing.BidHistory[i].Active = false
		}
	}
}

func markHighestBidWithdrawn(listing *Listing, bidderID string, amount int) {
	if listing == nil {
		return
	}
	for i := len(listing.BidHistory) - 1; i >= 0; i-- {
		entry := &listing.BidHistory[i]
		if entry.BidderID == bidderID && entry.Amount == amount && entry.Active {
			entry.Active = false
			return
		}
	}
}

func restoreBidHistoryEntry(listing *Listing, bidderID string, amount int) {
	if listing == nil {
		return
	}
	for i := len(listing.BidHistory) - 1; i >= 0; i-- {
		entry := &listing.BidHistory[i]
		if entry.BidderID == bidderID && entry.Amount == amount && !entry.Active {
			entry.Active = true
			return
		}
	}
}

func selectHighestActiveBid(listing Listing) (BidEntry, bool) {
	var best BidEntry
	found := false
	for _, entry := range listing.BidHistory {
		if !entry.Active {
			continue
		}
		if !found || entry.Amount > best.Amount || (entry.Amount == best.Amount && entry.CreatedAt.After(best.CreatedAt)) {
			best = entry
			found = true
		}
	}
	return best, found
}
