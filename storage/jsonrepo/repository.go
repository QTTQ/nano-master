package jsonrepo

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/auction"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/mail"
	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/stats"
	"github.com/QTTQ/nano-master/storage/idgen"
	"github.com/QTTQ/nano-master/trade"
)

// compensationIDAttempts 是生成补偿任务 ID 时的最大重试次数。
const compensationIDAttempts = 8

// InventoryRepository 提供基于 JSON 文件的背包仓储样板。
type InventoryRepository struct {
	store *fileStore
}

type inventoryDocument struct {
	Version uint64                `json:"version,omitempty"`
	Stacks  []inventory.ItemStack `json:"stacks,omitempty"`
}

// NewInventoryRepository 创建背包文件仓储。
func NewInventoryRepository(root string) *InventoryRepository {
	return &InventoryRepository{store: newFileStore(root)}
}

// Snapshot 读取一个玩家的背包快照。
func (r *InventoryRepository) Snapshot(playerID string) ([]inventory.ItemStack, error) {
	doc, err := r.loadDocument(playerID)
	if err != nil {
		return nil, err
	}
	if doc.Stacks == nil {
		return []inventory.ItemStack{}, nil
	}
	return cloneInventoryStacks(doc.Stacks), nil
}

// SaveSnapshot 保存一个玩家的背包快照。
func (r *InventoryRepository) SaveSnapshot(playerID string, snapshot []inventory.ItemStack) error {
	doc, err := r.loadDocument(playerID)
	if err != nil {
		return err
	}
	doc.Stacks = cloneInventoryStacks(snapshot)
	return r.store.save(playerID, doc)
}

// SnapshotVersion 读取一个玩家的背包快照和当前版本号。
// 如果底层文件还是旧的纯数组格式，这里会自动按版本 0 兼容读取。
func (r *InventoryRepository) SnapshotVersion(playerID string) ([]inventory.ItemStack, uint64, error) {
	doc, err := r.loadDocument(playerID)
	if err != nil {
		return nil, 0, err
	}
	if doc.Stacks == nil {
		return []inventory.ItemStack{}, doc.Version, nil
	}
	return cloneInventoryStacks(doc.Stacks), doc.Version, nil
}

// SaveSnapshotVersioned 按预期版本保存背包快照。
// 这个实现用于演示最小乐观锁边界，真实数据库仓储可在同一契约下替换为事务或 CAS 写入。
func (r *InventoryRepository) SaveSnapshotVersioned(playerID string, snapshot []inventory.ItemStack, expectedVersion uint64) (uint64, error) {
	doc, err := r.loadDocument(playerID)
	if err != nil {
		return 0, err
	}
	if doc.Version != expectedVersion {
		return doc.Version, inventory.ErrInventoryVersionConflict
	}
	doc.Version = expectedVersion + 1
	doc.Stacks = cloneInventoryStacks(snapshot)
	if err := r.store.save(playerID, doc); err != nil {
		return expectedVersion, err
	}
	return doc.Version, nil
}

func (r *InventoryRepository) loadDocument(playerID string) (inventoryDocument, error) {
	var doc inventoryDocument
	ok, err := r.store.loadInto(playerID, &doc)
	if err == nil {
		if !ok {
			return inventoryDocument{}, nil
		}
		if doc.Stacks == nil {
			doc.Stacks = []inventory.ItemStack{}
		}
		return doc, nil
	}

	var legacy []inventory.ItemStack
	ok, legacyErr := r.store.loadInto(playerID, &legacy)
	if legacyErr != nil {
		return inventoryDocument{}, err
	}
	if !ok {
		return inventoryDocument{}, nil
	}
	return inventoryDocument{
		Stacks: cloneInventoryStacks(legacy),
	}, nil
}

func cloneInventoryStacks(stacks []inventory.ItemStack) []inventory.ItemStack {
	out := make([]inventory.ItemStack, 0, len(stacks))
	out = append(out, stacks...)
	return out
}

// MailRepository 提供基于 JSON 文件的邮件仓储样板。
// 它同时管理玩家信箱和全局模板目录，便于本地开发时直接把邮件系统完整跑通。
type MailRepository struct {
	inboxStore    *fileStore
	templateStore *fileStore
}

// NewMailRepository 创建邮件文件仓储。
func NewMailRepository(root string) *MailRepository {
	return &MailRepository{
		inboxStore:    newFileStore(filepath.Join(root, "inboxes")),
		templateStore: newFileStore(filepath.Join(root, "templates")),
	}
}

// Inbox 读取一个玩家的信箱快照。
func (r *MailRepository) Inbox(playerID string) ([]mail.Message, error) {
	var inbox []mail.Message
	if err := r.inboxStore.load(playerID, &inbox); err != nil {
		return nil, err
	}
	if inbox == nil {
		return []mail.Message{}, nil
	}
	return cloneMailMessages(inbox), nil
}

// SaveInbox 保存一个玩家的信箱快照。
func (r *MailRepository) SaveInbox(playerID string, inbox []mail.Message) error {
	return r.inboxStore.save(playerID, cloneMailMessages(inbox))
}

// LoadTemplates 读取全局邮件模板目录。
func (r *MailRepository) LoadTemplates() ([]mail.Template, error) {
	var templates []mail.Template
	if err := r.templateStore.load("catalog", &templates); err != nil {
		return nil, err
	}
	if templates == nil {
		return []mail.Template{}, nil
	}
	return cloneMailTemplates(templates), nil
}

// SaveTemplates 保存全局邮件模板目录。
func (r *MailRepository) SaveTemplates(templates []mail.Template) error {
	return r.templateStore.save("catalog", cloneMailTemplates(templates))
}

func cloneMailMessages(messages []mail.Message) []mail.Message {
	out := make([]mail.Message, 0, len(messages))
	for _, message := range messages {
		out = append(out, cloneMailMessage(message))
	}
	return out
}

func cloneMailMessage(message mail.Message) mail.Message {
	message.Attachments = cloneInventoryStacks(message.Attachments)
	return message
}

func cloneMailTemplates(templates []mail.Template) []mail.Template {
	out := make([]mail.Template, 0, len(templates))
	for _, template := range templates {
		out = append(out, cloneMailTemplate(template))
	}
	return out
}

func cloneMailTemplate(template mail.Template) mail.Template {
	template.Attachments = cloneInventoryStacks(template.Attachments)
	return template
}

// StatsRepository 提供基于 JSON 文件的属性仓储样板。
type StatsRepository struct {
	store *fileStore
}

// NewStatsRepository 创建属性文件仓储。
func NewStatsRepository(root string) *StatsRepository {
	return &StatsRepository{store: newFileStore(root)}
}

// Snapshot 读取一个玩家的属性快照。
func (r *StatsRepository) Snapshot(playerID string) (map[string]stats.Value, error) {
	snapshot := map[string]stats.Value{}
	if err := r.store.load(playerID, &snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// SaveSnapshot 保存一个玩家的属性快照。
func (r *StatsRepository) SaveSnapshot(playerID string, snapshot map[string]stats.Value) error {
	return r.store.save(playerID, snapshot)
}

// SkillsRepository 提供基于 JSON 文件的技能仓储样板。
type SkillsRepository struct {
	store *fileStore
}

// NewSkillsRepository 创建技能文件仓储。
func NewSkillsRepository(root string) *SkillsRepository {
	return &SkillsRepository{store: newFileStore(root)}
}

// Profile 读取一个玩家的技能面板快照。
func (r *SkillsRepository) Profile(playerID string) (skills.Profile, error) {
	profile := skills.Profile{
		Learned: map[string]skills.Entry{},
		Hotbar:  map[int]string{},
	}
	if err := r.store.load(playerID, &profile); err != nil {
		return skills.Profile{}, err
	}
	if profile.Learned == nil {
		profile.Learned = map[string]skills.Entry{}
	}
	if profile.Hotbar == nil {
		profile.Hotbar = map[int]string{}
	}
	return profile, nil
}

// SaveProfile 保存一个玩家的技能面板快照。
func (r *SkillsRepository) SaveProfile(playerID string, profile skills.Profile) error {
	return r.store.save(playerID, profile)
}

// PlayerSnapshotRepository 提供基于 JSON 文件的玩家快照仓储样板。
type PlayerSnapshotRepository struct {
	store *fileStore
}

// NewPlayerSnapshotRepository 创建玩家快照文件仓储。
func NewPlayerSnapshotRepository(root string) *PlayerSnapshotRepository {
	return &PlayerSnapshotRepository{store: newFileStore(root)}
}

// Load 读取一个玩家快照。
func (r *PlayerSnapshotRepository) Load(playerID string) (rt.PlayerSnapshot, error) {
	var snapshot rt.PlayerSnapshot
	if err := r.store.load(playerID, &snapshot); err != nil {
		return rt.PlayerSnapshot{}, err
	}
	return snapshot, nil
}

// Save 保存一个玩家快照。
func (r *PlayerSnapshotRepository) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	return r.store.save(playerID, snapshot)
}

// SaveVersioned 按预期版本保存一个玩家快照。
// 这是 JSON 样板上的最小乐观锁实现，用于展示真实数据库仓储需要提供的版本冲突边界。
func (r *PlayerSnapshotRepository) SaveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64) (rt.PlayerSnapshot, error) {
	current, err := r.Load(playerID)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}
	if current.Version != expectedVersion {
		return rt.PlayerSnapshot{}, rt.ErrPlayerSnapshotVersionConflict
	}
	snapshot.Version = expectedVersion + 1
	if err := r.Save(playerID, snapshot); err != nil {
		return rt.PlayerSnapshot{}, err
	}
	return snapshot, nil
}

// TradeArchiveRepository 提供基于 JSON 文件的交易关闭归档仓储样板。
// 它用于把交易完成、拒绝、取消和超时后的统一归档结果直接落成文件，方便本地调试与最小持久化接入。
type TradeArchiveRepository struct {
	store *fileStore
}

// NewTradeArchiveRepository 创建交易归档文件仓储。
func NewTradeArchiveRepository(root string) *TradeArchiveRepository {
	return &TradeArchiveRepository{store: newFileStore(root)}
}

// SaveTradeArchive 保存一条交易归档记录。
func (r *TradeArchiveRepository) SaveTradeArchive(record trade.ArchiveRecord) error {
	return r.store.save(record.SessionID, record)
}

// LoadTradeArchive 读取一条交易归档记录。
func (r *TradeArchiveRepository) LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error) {
	var record trade.ArchiveRecord
	ok, err := r.store.loadInto(sessionID, &record)
	if err != nil || !ok {
		return trade.ArchiveRecord{}, ok, err
	}
	return record, true, nil
}

// QueryTradeArchives 按玩家、状态和分页窗口查询交易归档。
// JSON 样板当前直接扫目录并在进程内过滤，重点是先固定查询契约，而不是提前绑定索引实现。
func (r *TradeArchiveRepository) QueryTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveQueryResult, error) {
	entries, err := os.ReadDir(r.store.root)
	if err != nil {
		if os.IsNotExist(err) {
			return rt.TradeArchiveQueryResult{}, nil
		}
		return rt.TradeArchiveQueryResult{}, err
	}

	out := make([]trade.ArchiveRecord, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var record trade.ArchiveRecord
		ok, err := r.store.loadInto(strings.TrimSuffix(entry.Name(), ".json"), &record)
		if err != nil || !ok || !matchesTradeArchiveQuery(record, query) {
			continue
		}
		out = append(out, record)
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

// ClosedAuctionListingRepository 提供基于 JSON 文件的拍卖关闭结果仓储样板。
// 它用于把成交、取消和过期关闭后的条目结果稳定写入文件，方便外部后台或补偿流程读取。
type ClosedAuctionListingRepository struct {
	store *fileStore
}

// NewClosedAuctionListingRepository 创建拍卖关闭结果文件仓储。
func NewClosedAuctionListingRepository(root string) *ClosedAuctionListingRepository {
	return &ClosedAuctionListingRepository{store: newFileStore(root)}
}

// SaveClosedListing 保存一条已经关闭的拍卖条目。
func (r *ClosedAuctionListingRepository) SaveClosedListing(listing auction.Listing) error {
	return r.store.save(listing.ID, listing)
}

// LoadClosedListing 读取一条已经关闭的拍卖条目。
func (r *ClosedAuctionListingRepository) LoadClosedListing(listingID string) (auction.Listing, bool, error) {
	var listing auction.Listing
	ok, err := r.store.loadInto(listingID, &listing)
	if err != nil || !ok {
		return auction.Listing{}, ok, err
	}
	return listing, true, nil
}

// QueryClosedListings 按卖家、买家、市场、状态和分页窗口查询拍卖关闭结果。
func (r *ClosedAuctionListingRepository) QueryClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingQueryResult, error) {
	entries, err := os.ReadDir(r.store.root)
	if err != nil {
		if os.IsNotExist(err) {
			return rt.ClosedAuctionListingQueryResult{}, nil
		}
		return rt.ClosedAuctionListingQueryResult{}, err
	}

	out := make([]auction.Listing, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var listing auction.Listing
		ok, err := r.store.loadInto(strings.TrimSuffix(entry.Name(), ".json"), &listing)
		if err != nil || !ok || !matchesClosedAuctionListingQuery(listing, query) {
			continue
		}
		out = append(out, listing)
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

// CompensationTaskStore 提供基于 JSON 文件的补偿任务仓储样板。
// 它把每条补偿任务单独落成文件，方便本地调试、跨进程恢复和最小真实回放接入。
type CompensationTaskStore struct {
	mu   sync.Mutex
	root string
}

// NewCompensationTaskStore 创建补偿任务文件仓储。
func NewCompensationTaskStore(root string) *CompensationTaskStore {
	return &CompensationTaskStore{root: root}
}

// CreateCompensationTask 创建一条补偿任务。
func (s *CompensationTaskStore) CreateCompensationTask(task rt.CompensationTask) (rt.CompensationTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	task = normalizeCompensationTask(task, now)
	if task.ID == "" {
		// 补偿任务承载玩家资产补偿，ID 碰撞会让新任务按文件名静默覆盖旧任务，
		// 因此生成后必须确认尚未被占用；idgen 已保证进程内不重复，这里只做落盘前的兜底。
		for attempt := 0; attempt < compensationIDAttempts; attempt++ {
			candidate := idgen.New("comp")
			if _, exists, err := s.loadLocked(candidate); err == nil && !exists {
				task.ID = candidate
				break
			}
		}
		if task.ID == "" {
			return rt.CompensationTask{}, errors.New("compensation task id generation exhausted")
		}
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return rt.CompensationTask{}, err
	}
	if err := s.saveLocked(task); err != nil {
		return rt.CompensationTask{}, err
	}
	return task, nil
}

// LoadCompensationTask 按任务 ID 读取一条补偿任务。
func (s *CompensationTaskStore) LoadCompensationTask(taskID string) (rt.CompensationTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok, err := s.loadLocked(taskID)
	if err != nil {
		return rt.CompensationTask{}, false
	}
	return task, ok
}

// ListDueCompensationTasks 列出当前到期可回放的补偿任务。
func (s *CompensationTaskStore) ListDueCompensationTasks(limit int, now time.Time) []rt.CompensationTask {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return nil
	}
	out := make([]rt.CompensationTask, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		taskID := strings.TrimSuffix(entry.Name(), ".json")
		task, ok, err := s.loadLocked(taskID)
		if err != nil || !ok {
			continue
		}
		if task.Status == rt.CompensationTaskStatusCompleted {
			continue
		}
		if !task.NextAttemptAt.IsZero() && task.NextAttemptAt.After(now) {
			continue
		}
		out = append(out, task)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// QueryCompensationTasks 按条件筛选补偿任务。
// JSON 样板当前直接扫目录并在进程内过滤，重点是先固定查询契约而不是提前绑定具体索引实现。
func (s *CompensationTaskStore) QueryCompensationTasks(query rt.CompensationTaskQuery) []rt.CompensationTask {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return nil
	}

	out := make([]rt.CompensationTask, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		taskID := strings.TrimSuffix(entry.Name(), ".json")
		task, ok, err := s.loadLocked(taskID)
		if err != nil || !ok || !matchesCompensationQuery(task, query) {
			continue
		}
		out = append(out, task)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if query.Offset > 0 {
		if query.Offset >= len(out) {
			return nil
		}
		out = out[query.Offset:]
	}
	if query.Limit > 0 && len(out) > query.Limit {
		out = out[:query.Limit]
	}
	return out
}

// MarkCompensationTaskCompleted 把一条补偿任务标记为成功完成。
func (s *CompensationTaskStore) MarkCompensationTaskCompleted(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok, err := s.loadLocked(taskID)
	if err != nil {
		return err
	}
	if !ok {
		return rt.ErrCompensationTaskNotFound
	}
	task.Status = rt.CompensationTaskStatusCompleted
	task.UpdatedAt = time.Now()
	task.NextAttemptAt = time.Time{}
	return s.saveLocked(task)
}

// MarkCompensationTaskFailed 记录一次补偿任务失败，并把任务重新留在待回放状态。
func (s *CompensationTaskStore) MarkCompensationTaskFailed(taskID string, lastError string, nextAttemptAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok, err := s.loadLocked(taskID)
	if err != nil {
		return err
	}
	if !ok {
		return rt.ErrCompensationTaskNotFound
	}
	task.Status = rt.CompensationTaskStatusPending
	task.Attempt++
	task.LastError = lastError
	task.UpdatedAt = time.Now()
	if nextAttemptAt.IsZero() {
		nextAttemptAt = task.UpdatedAt
	}
	task.NextAttemptAt = nextAttemptAt
	return s.saveLocked(task)
}

func (s *CompensationTaskStore) saveLocked(task rt.CompensationTask) error {
	buf, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.root, task.ID+".json"), buf, 0o644)
}

func (s *CompensationTaskStore) loadLocked(taskID string) (rt.CompensationTask, bool, error) {
	buf, err := os.ReadFile(filepath.Join(s.root, taskID+".json"))
	if os.IsNotExist(err) {
		return rt.CompensationTask{}, false, nil
	}
	if err != nil {
		return rt.CompensationTask{}, false, err
	}
	var task rt.CompensationTask
	if err := json.Unmarshal(buf, &task); err != nil {
		return rt.CompensationTask{}, false, err
	}
	return task, true, nil
}

func normalizeCompensationTask(task rt.CompensationTask, now time.Time) rt.CompensationTask {
	if task.Status == "" {
		task.Status = rt.CompensationTaskStatusPending
	}
	if task.Attempt <= 0 {
		task.Attempt = 1
	}
	if task.NextAttemptAt.IsZero() {
		task.NextAttemptAt = now
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	return task
}

func matchesCompensationQuery(task rt.CompensationTask, query rt.CompensationTaskQuery) bool {
	if query.Kind != "" && task.Kind != query.Kind {
		return false
	}
	if query.Status != "" && task.Status != query.Status {
		return false
	}
	if query.ShardID != "" {
		for _, target := range task.Targets {
			if target.ShardID == query.ShardID {
				return true
			}
		}
		return false
	}
	return true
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
	start := 0
	for idx, record := range records {
		if tradeArchiveComesAfterCursor(record, cursorTime, cursorID) {
			start = idx
			return records[start:]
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
	start := 0
	for idx, listing := range listings {
		if closedAuctionListingComesAfterCursor(listing, cursorTime, cursorID) {
			start = idx
			return listings[start:]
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
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d|%s", ts.UnixNano(), id)))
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

type fileStore struct {
	mu   sync.Mutex
	root string
}

func newFileStore(root string) *fileStore {
	return &fileStore{root: root}
}

func (s *fileStore) save(playerID string, payload interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return err
	}
	buf, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path(playerID), buf, 0o644)
}

func (s *fileStore) load(playerID string, target interface{}) error {
	_, err := s.loadInto(playerID, target)
	return err
}

func (s *fileStore) loadInto(playerID string, target interface{}) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	buf, err := os.ReadFile(s.path(playerID))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(buf, target)
}

func (s *fileStore) path(playerID string) string {
	return filepath.Join(s.root, playerID+".json")
}
