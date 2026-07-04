package sqlrepo

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/trade"
)

// TradeArchiveRepository 提供基于 database/sql 的交易关闭归档仓储样板。
// 它把统一归档视图按 session_id 落表，方便后续接入真实后台查询、补偿和审计链路。
type TradeArchiveRepository struct {
	db *sql.DB
}

// NewTradeArchiveRepository 创建一个 SQL 风格的交易归档仓储。
// 调用时会自动初始化所需表结构，方便直接拿来做本地样板或集成测试。
func NewTradeArchiveRepository(db *sql.DB) (*TradeArchiveRepository, error) {
	if db == nil {
		return nil, errors.New("sql db is required")
	}
	repo := &TradeArchiveRepository{db: db}
	if err := repo.init(); err != nil {
		return nil, err
	}
	return repo, nil
}

// SaveTradeArchive 保存一条交易归档记录。
func (r *TradeArchiveRepository) SaveTradeArchive(record trade.ArchiveRecord) error {
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
INSERT INTO trade_archives (session_id, archive_json)
VALUES (?, ?)
ON CONFLICT(session_id) DO UPDATE SET archive_json = excluded.archive_json
`, record.SessionID, payload)
	return err
}

// LoadTradeArchive 读取一条交易归档记录。
func (r *TradeArchiveRepository) LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error) {
	row := r.db.QueryRow(`
SELECT archive_json
FROM trade_archives
WHERE session_id = ?
`, sessionID)

	var payload []byte
	if err := row.Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return trade.ArchiveRecord{}, false, nil
		}
		return trade.ArchiveRecord{}, false, err
	}
	var record trade.ArchiveRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return trade.ArchiveRecord{}, false, err
	}
	return record, true, nil
}

// QueryTradeArchives 按玩家、状态和分页窗口查询交易归档。
// SQL 样板当前直接读取最小表并在进程内过滤，重点是先固定查询契约而不是提前耦合具体索引方言。
func (r *TradeArchiveRepository) QueryTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveQueryResult, error) {
	rows, err := r.db.Query(`
SELECT archive_json
FROM trade_archives
`)
	if err != nil {
		return rt.TradeArchiveQueryResult{}, err
	}
	defer rows.Close()

	out := make([]trade.ArchiveRecord, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return rt.TradeArchiveQueryResult{}, err
		}
		var record trade.ArchiveRecord
		if err := json.Unmarshal(payload, &record); err != nil {
			return rt.TradeArchiveQueryResult{}, err
		}
		if !matchesTradeArchiveQuery(record, query) {
			continue
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return rt.TradeArchiveQueryResult{}, err
	}
	sort.Slice(out, func(i, j int) bool {
		left := tradeArchiveSortTime(out[i])
		right := tradeArchiveSortTime(out[j])
		if !left.Equal(right) {
			return left.After(right)
		}
		return out[i].SessionID < out[j].SessionID
	})
	return buildTradeArchiveQueryResult(out, query), nil
}

// SummarizeTradeArchives 按查询条件汇总交易归档统计。
func (r *TradeArchiveRepository) SummarizeTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveSummary, error) {
	result, err := r.QueryTradeArchives(withoutTradeArchiveWindow(query))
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
		summary.ByCloseReason[tradeArchiveCloseReason(record)]++
		if record.Rejection != nil && record.Rejection.Code != "" {
			summary.ByRejectionCode[record.Rejection.Code]++
		}
		if record.Rejection != nil && record.Rejection.ByPlayerID != "" {
			summary.ByRejectedByPlayerID[record.Rejection.ByPlayerID]++
		}
		for _, tag := range uniqueClosedResultAuditTags(record.AuditTags) {
			summary.ByAuditTag[tag]++
		}
	}
	return summary, nil
}

func (r *TradeArchiveRepository) init() error {
	_, err := r.db.Exec(`
CREATE TABLE IF NOT EXISTS trade_archives (
	session_id TEXT PRIMARY KEY,
	archive_json BLOB NOT NULL
)
`)
	return err
}

// ClosedAuctionListingRepository 提供基于 database/sql 的拍卖关闭结果仓储样板。
// 它把成交、取消和过期关闭后的条目结果落表，方便后续接入真实市场后台和审计流程。
type ClosedAuctionListingRepository struct {
	db *sql.DB
}

// NewClosedAuctionListingRepository 创建一个 SQL 风格的拍卖关闭结果仓储。
// 调用时会自动初始化所需表结构，方便直接拿来做本地样板或集成测试。
func NewClosedAuctionListingRepository(db *sql.DB) (*ClosedAuctionListingRepository, error) {
	if db == nil {
		return nil, errors.New("sql db is required")
	}
	repo := &ClosedAuctionListingRepository{db: db}
	if err := repo.init(); err != nil {
		return nil, err
	}
	return repo, nil
}

// SaveClosedListing 保存一条已经关闭的拍卖条目。
func (r *ClosedAuctionListingRepository) SaveClosedListing(listing auction.Listing) error {
	payload, err := json.Marshal(listing)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
INSERT INTO closed_auction_listings (listing_id, listing_json)
VALUES (?, ?)
ON CONFLICT(listing_id) DO UPDATE SET listing_json = excluded.listing_json
`, listing.ID, payload)
	return err
}

// LoadClosedListing 读取一条已经关闭的拍卖条目。
func (r *ClosedAuctionListingRepository) LoadClosedListing(listingID string) (auction.Listing, bool, error) {
	row := r.db.QueryRow(`
SELECT listing_json
FROM closed_auction_listings
WHERE listing_id = ?
`, listingID)

	var payload []byte
	if err := row.Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auction.Listing{}, false, nil
		}
		return auction.Listing{}, false, err
	}
	var listing auction.Listing
	if err := json.Unmarshal(payload, &listing); err != nil {
		return auction.Listing{}, false, err
	}
	return listing, true, nil
}

// QueryClosedListings 按卖家、买家、市场、状态和分页窗口查询拍卖关闭结果。
func (r *ClosedAuctionListingRepository) QueryClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingQueryResult, error) {
	rows, err := r.db.Query(`
SELECT listing_json
FROM closed_auction_listings
`)
	if err != nil {
		return rt.ClosedAuctionListingQueryResult{}, err
	}
	defer rows.Close()

	out := make([]auction.Listing, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return rt.ClosedAuctionListingQueryResult{}, err
		}
		var listing auction.Listing
		if err := json.Unmarshal(payload, &listing); err != nil {
			return rt.ClosedAuctionListingQueryResult{}, err
		}
		if !matchesClosedAuctionListingQuery(listing, query) {
			continue
		}
		out = append(out, listing)
	}
	if err := rows.Err(); err != nil {
		return rt.ClosedAuctionListingQueryResult{}, err
	}
	sort.Slice(out, func(i, j int) bool {
		left := closedAuctionListingSortTime(out[i])
		right := closedAuctionListingSortTime(out[j])
		if !left.Equal(right) {
			return left.After(right)
		}
		return out[i].ID < out[j].ID
	})
	return buildClosedAuctionListingQueryResult(out, query), nil
}

// SummarizeClosedListings 按查询条件汇总拍卖关闭结果统计。
func (r *ClosedAuctionListingRepository) SummarizeClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingSummary, error) {
	result, err := r.QueryClosedListings(withoutClosedAuctionListingWindow(query))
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
		for _, tag := range uniqueClosedResultAuditTags(listing.AuditTags) {
			summary.ByAuditTag[tag]++
		}
	}
	return summary, nil
}

func (r *ClosedAuctionListingRepository) init() error {
	_, err := r.db.Exec(`
CREATE TABLE IF NOT EXISTS closed_auction_listings (
	listing_id TEXT PRIMARY KEY,
	listing_json BLOB NOT NULL
)
`)
	return err
}

func matchesTradeArchiveQuery(record trade.ArchiveRecord, query rt.TradeArchiveQuery) bool {
	if query.PlayerID != "" && record.LeftPlayerID != query.PlayerID && record.RightPlayerID != query.PlayerID {
		return false
	}
	if query.Status != "" && record.Status != query.Status {
		return false
	}
	if query.CloseReason != "" && tradeArchiveCloseReason(record) != query.CloseReason {
		return false
	}
	if query.RejectionCode != "" {
		if record.Rejection == nil || record.Rejection.Code != query.RejectionCode {
			return false
		}
	}
	if query.RejectedByPlayerID != "" {
		if record.Rejection == nil || record.Rejection.ByPlayerID != query.RejectedByPlayerID {
			return false
		}
	}
	if query.AuditTag != "" && !hasClosedResultAuditTag(record.AuditTags, query.AuditTag) {
		return false
	}
	closedAt := tradeArchiveSortTime(record)
	if !query.ClosedFrom.IsZero() && closedAt.Before(query.ClosedFrom) {
		return false
	}
	if !query.ClosedTo.IsZero() && closedAt.After(query.ClosedTo) {
		return false
	}
	return true
}

func matchesClosedAuctionListingQuery(listing auction.Listing, query rt.ClosedAuctionListingQuery) bool {
	if query.SellerID != "" && listing.SellerID != query.SellerID {
		return false
	}
	if query.BuyerID != "" && listing.BuyerID != query.BuyerID {
		return false
	}
	if query.MarketID != "" && listing.MarketID != query.MarketID {
		return false
	}
	if query.Status != "" && listing.Status != query.Status {
		return false
	}
	if query.AuditTag != "" && !hasClosedResultAuditTag(listing.AuditTags, query.AuditTag) {
		return false
	}
	closedAt := closedAuctionListingSortTime(listing)
	if !query.ClosedFrom.IsZero() && closedAt.Before(query.ClosedFrom) {
		return false
	}
	if !query.ClosedTo.IsZero() && closedAt.After(query.ClosedTo) {
		return false
	}
	return true
}

func tradeArchiveCloseReason(record trade.ArchiveRecord) trade.CloseReason {
	if record.Closure != nil && record.Closure.Reason != "" {
		return record.Closure.Reason
	}
	switch record.Status {
	case trade.StatusCompleted:
		return trade.CloseReasonCompleted
	case trade.StatusCancelled:
		return trade.CloseReasonCancelled
	case trade.StatusRejected:
		return trade.CloseReasonRejected
	case trade.StatusExpired:
		return trade.CloseReasonExpired
	default:
		return ""
	}
}

func tradeArchiveSortTime(record trade.ArchiveRecord) time.Time {
	switch {
	case record.Settlement != nil && !record.Settlement.CompletedAt.IsZero():
		return record.Settlement.CompletedAt
	case record.Closure != nil && !record.Closure.ClosedAt.IsZero():
		return record.Closure.ClosedAt
	case record.Rejection != nil && !record.Rejection.RejectedAt.IsZero():
		return record.Rejection.RejectedAt
	default:
		return time.Time{}
	}
}

func closedAuctionListingSortTime(listing auction.Listing) time.Time {
	if !listing.ClosedAt.IsZero() {
		return listing.ClosedAt
	}
	return listing.CreatedAt
}

func buildTradeArchiveQueryResult(records []trade.ArchiveRecord, query rt.TradeArchiveQuery) rt.TradeArchiveQueryResult {
	total := len(records)
	records = applyTradeArchiveCursor(records, query.Cursor)
	offset, limit, end := normalizeWindowBounds(len(records), query.Offset, query.Limit)
	items := sliceTradeArchiveItems(records, offset, end)
	nextCursor := ""
	if end < len(records) && len(items) > 0 {
		nextCursor = encodeClosedResultCursor(tradeArchiveSortTime(items[len(items)-1]), items[len(items)-1].SessionID)
	}
	return rt.TradeArchiveQueryResult{
		Items:       items,
		Total:       total,
		Offset:      offset,
		Limit:       limit,
		HasPrevious: query.Cursor != "" || offset > 0,
		HasNext:     end < len(records),
		NextCursor:  nextCursor,
	}
}

func buildClosedAuctionListingQueryResult(listings []auction.Listing, query rt.ClosedAuctionListingQuery) rt.ClosedAuctionListingQueryResult {
	total := len(listings)
	listings = applyClosedAuctionListingCursor(listings, query.Cursor)
	offset, limit, end := normalizeWindowBounds(len(listings), query.Offset, query.Limit)
	items := sliceClosedAuctionListingItems(listings, offset, end)
	nextCursor := ""
	if end < len(listings) && len(items) > 0 {
		nextCursor = encodeClosedResultCursor(closedAuctionListingSortTime(items[len(items)-1]), items[len(items)-1].ID)
	}
	return rt.ClosedAuctionListingQueryResult{
		Items:       items,
		Total:       total,
		Offset:      offset,
		Limit:       limit,
		HasPrevious: query.Cursor != "" || offset > 0,
		HasNext:     end < len(listings),
		NextCursor:  nextCursor,
	}
}

func normalizeWindowBounds(total, offset, limit int) (int, int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	if limit <= 0 {
		limit = total - offset
	}
	if limit < 0 {
		limit = 0
	}
	end := offset + limit
	if end > total {
		end = total
	}
	if limit == 0 && total > offset {
		limit = end - offset
	}
	return offset, limit, end
}

func sliceTradeArchiveItems(records []trade.ArchiveRecord, offset, end int) []trade.ArchiveRecord {
	if offset >= len(records) || offset >= end {
		return nil
	}
	return records[offset:end]
}

func sliceClosedAuctionListingItems(listings []auction.Listing, offset, end int) []auction.Listing {
	if offset >= len(listings) || offset >= end {
		return nil
	}
	return listings[offset:end]
}

func applyTradeArchiveCursor(records []trade.ArchiveRecord, cursor string) []trade.ArchiveRecord {
	if cursor == "" {
		return records
	}
	cursorTime, cursorID, ok := decodeClosedResultCursor(cursor)
	if !ok {
		return records
	}
	for idx, record := range records {
		if tradeArchiveComesAfterCursor(record, cursorTime, cursorID) {
			return records[idx:]
		}
	}
	return nil
}

func applyClosedAuctionListingCursor(listings []auction.Listing, cursor string) []auction.Listing {
	if cursor == "" {
		return listings
	}
	cursorTime, cursorID, ok := decodeClosedResultCursor(cursor)
	if !ok {
		return listings
	}
	for idx, listing := range listings {
		if closedAuctionListingComesAfterCursor(listing, cursorTime, cursorID) {
			return listings[idx:]
		}
	}
	return nil
}

func tradeArchiveComesAfterCursor(record trade.ArchiveRecord, cursorTime time.Time, cursorID string) bool {
	recordTime := tradeArchiveSortTime(record)
	if recordTime.Before(cursorTime) {
		return true
	}
	if recordTime.After(cursorTime) {
		return false
	}
	return record.SessionID > cursorID
}

func closedAuctionListingComesAfterCursor(listing auction.Listing, cursorTime time.Time, cursorID string) bool {
	listingTime := closedAuctionListingSortTime(listing)
	if listingTime.Before(cursorTime) {
		return true
	}
	if listingTime.After(cursorTime) {
		return false
	}
	return listing.ID > cursorID
}

func encodeClosedResultCursor(ts time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(ts.UnixNano(), 10) + "|" + id))
}

func decodeClosedResultCursor(cursor string) (time.Time, string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", false
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", false
	}
	unixNano, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, "", false
	}
	return time.Unix(0, unixNano), parts[1], true
}

func withoutTradeArchiveWindow(query rt.TradeArchiveQuery) rt.TradeArchiveQuery {
	query.Cursor = ""
	query.Offset = 0
	query.Limit = 0
	return query
}

func withoutClosedAuctionListingWindow(query rt.ClosedAuctionListingQuery) rt.ClosedAuctionListingQuery {
	query.Cursor = ""
	query.Offset = 0
	query.Limit = 0
	return query
}

func hasClosedResultAuditTag(tags []string, target string) bool {
	for _, tag := range tags {
		if tag == target {
			return true
		}
	}
	return false
}

func uniqueClosedResultAuditTags(tags []string) []string {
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
