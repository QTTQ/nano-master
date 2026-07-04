package trade

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
)

var (
	// ErrPlayerIDRequired 表示交易玩家不能为空。
	ErrPlayerIDRequired = errors.New("trade player id is required")
	// ErrSessionNotFound 表示交易会话不存在。
	ErrSessionNotFound = errors.New("trade session not found")
	// ErrPlayerNotInSession 表示玩家不属于该交易会话。
	ErrPlayerNotInSession = errors.New("player not in trade session")
	// ErrTradeAlreadyClosed 表示交易已经结束，不能继续修改。
	ErrTradeAlreadyClosed = errors.New("trade session already closed")
)

// Status 表示交易会话状态。
type Status string

const (
	// StatusOpen 表示交易会话已创建，可继续出价和确认。
	StatusOpen Status = "open"
	// StatusCompleted 表示交易双方都已确认，进入完成态。
	StatusCompleted Status = "completed"
	// StatusCancelled 表示交易已取消。
	StatusCancelled Status = "cancelled"
	// StatusRejected 表示交易被一方显式拒绝。
	StatusRejected Status = "rejected"
	// StatusExpired 表示交易因超时自动关闭。
	StatusExpired Status = "expired"
)

// CloseReason 表示交易关闭的结构化原因。
type CloseReason string

const (
	// CloseReasonCompleted 表示交易正常完成结算。
	CloseReasonCompleted CloseReason = "completed"
	// CloseReasonCancelled 表示交易由任意一方主动取消。
	CloseReasonCancelled CloseReason = "cancelled"
	// CloseReasonRejected 表示交易被一方显式拒绝。
	CloseReasonRejected CloseReason = "rejected"
	// CloseReasonExpired 表示交易因超时被系统关闭。
	CloseReasonExpired CloseReason = "expired"
)

// Offer 表示交易一方当前提出的报价。
type Offer struct {
	Items      []inventory.ItemStack `json:"items,omitempty"`
	Currencies []economy.Currency    `json:"currencies,omitempty"`
}

// Settlement 表示一次交易真正完成后的结构化结算结果。
// 它把左右双方最终提交的交换内容和完成时间固定下来，便于幂等返回和后续审计。
type Settlement struct {
	LeftToRight Offer     `json:"leftToRight"`
	RightToLeft Offer     `json:"rightToLeft"`
	CompletedAt time.Time `json:"completedAt"`
}

// RejectionReason 表示一次交易被拒绝时的结构化原因。
// 它同时记录拒绝玩家、可读消息和时间，便于日志、运营排查和补偿回放直接复用。
type RejectionReason struct {
	Code       string    `json:"code"`
	Message    string    `json:"message,omitempty"`
	ByPlayerID string    `json:"byPlayerId"`
	RejectedAt time.Time `json:"rejectedAt"`
}

// ClosureSnapshot 表示一次交易关闭时的最小资产快照。
// 它记录关闭前仍被冻结的左右侧报价，便于审计系统直接看见“这次回滚了什么”。
type ClosureSnapshot struct {
	Reason      CloseReason `json:"reason"`
	ClosedAt    time.Time   `json:"closedAt"`
	LeftFrozen  Offer       `json:"leftFrozen"`
	RightFrozen Offer       `json:"rightFrozen"`
}

// ArchiveRecord 表示统一关闭结果归档视图。
// 它把交易会话的最终状态、关闭快照、拒绝原因和完成结算放到一个只读结果里，便于上层统一消费。
type ArchiveRecord struct {
	SessionID string `json:"sessionId"`
	// LeftPlayerID 表示归档左侧参与者。
	// 它让恢复、补偿和运营查询不必再回到实时 session 才能知道这条交易属于谁。
	LeftPlayerID string `json:"leftPlayerId"`
	// RightPlayerID 表示归档右侧参与者。
	RightPlayerID string           `json:"rightPlayerId"`
	Status        Status           `json:"status"`
	Rejection     *RejectionReason `json:"rejection,omitempty"`
	Closure       *ClosureSnapshot `json:"closure,omitempty"`
	Settlement    *Settlement      `json:"settlement,omitempty"`
	// AuditTags 表示这条关闭结果附带的治理标签。
	// 它让补偿、运营和人工巡检可以直接在统一归档视图上挂高风险、需补偿等语义。
	AuditTags []string `json:"auditTags,omitempty"`
}

// ArchiveStore 定义交易关闭归档的最小持久化接口。
// 它让交易服务可以把完成、拒绝、取消和超时后的统一归档结果交给外部仓储落盘。
type ArchiveStore interface {
	SaveTradeArchive(record ArchiveRecord) error
}

// AuditTagStrategy 定义交易关闭结果的自动打标策略。
// 它让框架可以基于关闭状态、拒绝原因等结构化字段自动生成默认治理标签，同时允许业务侧替换规则。
type AuditTagStrategy interface {
	BuildAuditTags(record ArchiveRecord) []string
}

// DefaultAuditTagStrategy 提供交易关闭结果的默认自动打标规则。
// 当前优先覆盖最常见的治理语义：完成、取消、人工复核、需补偿和结构化拒绝原因代码。
type DefaultAuditTagStrategy struct{}

// BuildAuditTags 根据交易关闭结果生成默认治理标签。
func (DefaultAuditTagStrategy) BuildAuditTags(record ArchiveRecord) []string {
	tags := make([]string, 0, 3)
	switch record.Status {
	case StatusCompleted:
		tags = append(tags, "completed")
	case StatusCancelled:
		tags = append(tags, "cancelled")
	case StatusRejected:
		tags = append(tags, "manual_review")
	case StatusExpired:
		tags = append(tags, "needs_compensation")
	}
	if record.Rejection != nil && record.Rejection.Code != "" {
		tags = append(tags, "rejection_code:"+record.Rejection.Code)
	}
	return normalizeAuditTags(tags)
}

// Session 表示一次双边交易会话。
type Session struct {
	ID            string `json:"id"`
	LeftPlayerID  string `json:"leftPlayerId"`
	RightPlayerID string `json:"rightPlayerId"`
	LeftOffer     Offer  `json:"leftOffer"`
	RightOffer    Offer  `json:"rightOffer"`
	// LeftFrozenOffer 表示当前左侧玩家已经真实冻结住的报价快照。
	// 它用于让上层能够明确看到“当前锁住了什么”，便于交易审计和问题排查。
	LeftFrozenOffer Offer `json:"leftFrozenOffer"`
	// RightFrozenOffer 表示当前右侧玩家已经真实冻结住的报价快照。
	RightFrozenOffer   Offer     `json:"rightFrozenOffer"`
	LeftConfirmed      bool      `json:"leftConfirmed"`
	RightConfirmed     bool      `json:"rightConfirmed"`
	Status             Status    `json:"status"`
	CreatedAt          time.Time `json:"createdAt"`
	ExpiresAt          time.Time `json:"expiresAt,omitempty"`
	CompletedAt        time.Time `json:"completedAt,omitempty"`
	RejectedByPlayerID string    `json:"rejectedByPlayerId,omitempty"`
	// Rejection 表示显式拒绝时的结构化原因。
	Rejection *RejectionReason `json:"rejection,omitempty"`
	// Closure 表示关闭态最小资产快照。
	Closure *ClosureSnapshot `json:"closure,omitempty"`
	// Settlement 表示交易真正完成后的结构化提交结果。
	// 它在第二个确认成功后写入，后续重复确认直接返回同一份结果。
	Settlement *Settlement `json:"settlement,omitempty"`
	// AuditTags 表示这次交易关闭结果当前挂上的治理标签。
	// 它允许业务在关闭前后直接给会话打上需补偿、人工复核等标签，并复用到统一归档结果。
	AuditTags []string `json:"auditTags,omitempty"`
}

// Service 提供玩家交易会话的通用内存实现。
// 它当前只承载会话、报价和双边确认，不直接实现背包锁定与真实转移。
type Service struct {
	mu               sync.RWMutex
	nextID           atomic.Uint64
	sessions         map[string]Session
	inv              *inventory.Service
	eco              *economy.Service
	archive          ArchiveStore
	auditTagStrategy AuditTagStrategy
	sessionTTL       time.Duration
}

// New 创建交易服务。
func New() *Service {
	return NewWithAssets(nil, nil)
}

// NewWithAssets 创建带资产冻结能力的交易服务。
// 当传入背包和货币服务时，交易报价会真正冻结资产，并在取消或完成时回滚/提交。
func NewWithAssets(inv *inventory.Service, eco *economy.Service) *Service {
	return &Service{
		sessions:         map[string]Session{},
		inv:              inv,
		eco:              eco,
		auditTagStrategy: DefaultAuditTagStrategy{},
	}
}

// SetArchiveStore 设置交易关闭归档仓储。
// 关闭态一旦写入完成，服务会把统一归档视图交给这个仓储做持久化。
func (s *Service) SetArchiveStore(store ArchiveStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.archive = store
}

// SetAuditTagStrategy 设置交易关闭结果自动打标策略。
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

// SetSessionTTL 设置交易会话默认超时时间。
// 小于等于 0 表示关闭自动超时，由上层显式决定何时回收。
func (s *Service) SetSessionTTL(ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionTTL = ttl
}

// Open 打开一个新的双边交易会话。
func (s *Service) Open(leftPlayerID, rightPlayerID string) (Session, error) {
	if leftPlayerID == "" || rightPlayerID == "" {
		return Session{}, ErrPlayerIDRequired
	}
	session := Session{
		ID:            fmt.Sprintf("trade-%d", s.nextID.Add(1)),
		LeftPlayerID:  leftPlayerID,
		RightPlayerID: rightPlayerID,
		LeftOffer:     Offer{},
		RightOffer:    Offer{},
		Status:        StatusOpen,
		CreatedAt:     time.Now(),
	}
	if s.sessionTTL > 0 {
		session.ExpiresAt = session.CreatedAt.Add(s.sessionTTL)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[session.ID] = cloneSession(session)
	return cloneSession(session), nil
}

// Offer 更新一方的当前报价。
func (s *Service) Offer(sessionID, playerID string, offer Offer) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.Status != StatusOpen {
		return Session{}, ErrTradeAlreadyClosed
	}
	switch playerID {
	case session.LeftPlayerID:
		if err := s.replaceOfferLocked(session.LeftPlayerID, session.LeftOffer, offer); err != nil {
			return Session{}, err
		}
		session.LeftOffer = cloneOffer(offer)
		session.LeftFrozenOffer = cloneOffer(offer)
		session.LeftConfirmed = false
		session.RightConfirmed = false
	case session.RightPlayerID:
		if err := s.replaceOfferLocked(session.RightPlayerID, session.RightOffer, offer); err != nil {
			return Session{}, err
		}
		session.RightOffer = cloneOffer(offer)
		session.RightFrozenOffer = cloneOffer(offer)
		session.LeftConfirmed = false
		session.RightConfirmed = false
	default:
		return Session{}, ErrPlayerNotInSession
	}
	s.sessions[sessionID] = cloneSession(session)
	return cloneSession(session), nil
}

// Confirm 标记一方已确认本轮交易。
func (s *Service) Confirm(sessionID, playerID string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.Status == StatusCompleted {
		if playerID != session.LeftPlayerID && playerID != session.RightPlayerID {
			return Session{}, ErrPlayerNotInSession
		}
		if err := s.persistArchiveLocked(session); err != nil {
			return cloneSession(session), err
		}
		return cloneSession(session), nil
	}
	if session.Status != StatusOpen {
		return Session{}, ErrTradeAlreadyClosed
	}
	switch playerID {
	case session.LeftPlayerID:
		session.LeftConfirmed = true
	case session.RightPlayerID:
		session.RightConfirmed = true
	default:
		return Session{}, ErrPlayerNotInSession
	}
	if session.LeftConfirmed && session.RightConfirmed {
		completedAt := time.Now()
		session.Closure = &ClosureSnapshot{
			Reason:      CloseReasonCompleted,
			ClosedAt:    completedAt,
			LeftFrozen:  cloneOffer(session.LeftFrozenOffer),
			RightFrozen: cloneOffer(session.RightFrozenOffer),
		}
		if err := s.completeLocked(&session); err != nil {
			return Session{}, err
		}
		session.Status = StatusCompleted
		session.CompletedAt = completedAt
		session.Settlement = &Settlement{
			LeftToRight: cloneOffer(session.LeftOffer),
			RightToLeft: cloneOffer(session.RightOffer),
			CompletedAt: completedAt,
		}
	}
	s.sessions[sessionID] = cloneSession(session)
	if session.Status == StatusCompleted {
		if err := s.persistArchiveLocked(session); err != nil {
			return cloneSession(session), err
		}
	}
	return cloneSession(session), nil
}

// Cancel 取消一个开放中的交易会话，并把已冻结的资产退回给原持有者。
func (s *Service) Cancel(sessionID, playerID string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.Status != StatusOpen {
		return Session{}, ErrTradeAlreadyClosed
	}
	if playerID != session.LeftPlayerID && playerID != session.RightPlayerID {
		return Session{}, ErrPlayerNotInSession
	}
	closedAt := time.Now()
	session.Closure = &ClosureSnapshot{
		Reason:      CloseReasonCancelled,
		ClosedAt:    closedAt,
		LeftFrozen:  cloneOffer(session.LeftFrozenOffer),
		RightFrozen: cloneOffer(session.RightFrozenOffer),
	}
	if err := s.releaseOfferLocked(session.LeftPlayerID, session.LeftOffer); err != nil {
		return Session{}, err
	}
	if err := s.releaseOfferLocked(session.RightPlayerID, session.RightOffer); err != nil {
		return Session{}, err
	}
	session.LeftFrozenOffer = Offer{}
	session.RightFrozenOffer = Offer{}
	session.Status = StatusCancelled
	s.sessions[sessionID] = cloneSession(session)
	if err := s.persistArchiveLocked(session); err != nil {
		return cloneSession(session), err
	}
	return cloneSession(session), nil
}

// Reject 拒绝一个开放中的交易会话，并把已冻结资产退回给原持有者。
func (s *Service) Reject(sessionID, playerID string) (Session, error) {
	return s.RejectWithReason(sessionID, playerID, RejectionReason{
		Code: "rejected_by_player",
	})
}

// RejectWithReason 拒绝一个开放中的交易会话，并记录结构化拒绝原因。
func (s *Service) RejectWithReason(sessionID, playerID string, reason RejectionReason) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.Status != StatusOpen {
		return Session{}, ErrTradeAlreadyClosed
	}
	if playerID != session.LeftPlayerID && playerID != session.RightPlayerID {
		return Session{}, ErrPlayerNotInSession
	}
	rejectedAt := time.Now()
	if reason.Code == "" {
		reason.Code = "rejected_by_player"
	}
	reason.ByPlayerID = playerID
	reason.RejectedAt = rejectedAt
	session.Rejection = cloneRejectionReason(&reason)
	session.Closure = &ClosureSnapshot{
		Reason:      CloseReasonRejected,
		ClosedAt:    rejectedAt,
		LeftFrozen:  cloneOffer(session.LeftFrozenOffer),
		RightFrozen: cloneOffer(session.RightFrozenOffer),
	}
	if err := s.releaseOfferLocked(session.LeftPlayerID, session.LeftOffer); err != nil {
		return Session{}, err
	}
	if err := s.releaseOfferLocked(session.RightPlayerID, session.RightOffer); err != nil {
		return Session{}, err
	}
	session.LeftFrozenOffer = Offer{}
	session.RightFrozenOffer = Offer{}
	session.Status = StatusRejected
	session.RejectedByPlayerID = playerID
	s.sessions[sessionID] = cloneSession(session)
	if err := s.persistArchiveLocked(session); err != nil {
		return cloneSession(session), err
	}
	return cloneSession(session), nil
}

// CloseExpired 批量关闭已经超过超时时间的交易会话。
// 这个入口用于停服清理、后台巡检或运行时定期回收，确保冻结资产不会长期悬挂。
func (s *Service) CloseExpired(now time.Time) ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.IsZero() {
		now = time.Now()
	}
	expired := make([]Session, 0)
	for sessionID, session := range s.sessions {
		if session.Status != StatusOpen || session.ExpiresAt.IsZero() || session.ExpiresAt.After(now) {
			continue
		}
		session.Closure = &ClosureSnapshot{
			Reason:      CloseReasonExpired,
			ClosedAt:    now,
			LeftFrozen:  cloneOffer(session.LeftFrozenOffer),
			RightFrozen: cloneOffer(session.RightFrozenOffer),
		}
		if err := s.releaseOfferLocked(session.LeftPlayerID, session.LeftOffer); err != nil {
			return nil, err
		}
		if err := s.releaseOfferLocked(session.RightPlayerID, session.RightOffer); err != nil {
			return nil, err
		}
		session.LeftFrozenOffer = Offer{}
		session.RightFrozenOffer = Offer{}
		session.Status = StatusExpired
		s.sessions[sessionID] = cloneSession(session)
		if err := s.persistArchiveLocked(session); err != nil {
			return nil, err
		}
		expired = append(expired, cloneSession(session))
	}
	return expired, nil
}

// Archive 返回一条交易会话的统一关闭结果归档视图。
// 该视图不会暴露可变引用，适合直接交给日志、补偿或后台查询层使用。
func (s *Service) Archive(sessionID string) (ArchiveRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return ArchiveRecord{}, ErrSessionNotFound
	}
	return s.buildArchiveRecordLocked(session), nil
}

// SetAuditTags 设置一条交易会话的治理标签。
// 它既可在关闭前预先标记，也可在关闭后补打标签；若会话已关闭且配置了归档仓储，会同步刷新归档结果。
func (s *Service) SetAuditTags(sessionID string, tags []string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	session.AuditTags = normalizeAuditTags(tags)
	s.sessions[sessionID] = cloneSession(session)
	if session.Status != StatusOpen {
		if err := s.persistArchiveLocked(session); err != nil {
			return cloneSession(session), err
		}
	}
	return cloneSession(session), nil
}

func (s *Service) buildArchiveRecordLocked(session Session) ArchiveRecord {
	record := ArchiveRecord{
		SessionID:     session.ID,
		LeftPlayerID:  session.LeftPlayerID,
		RightPlayerID: session.RightPlayerID,
		Status:        session.Status,
		Rejection:     cloneRejectionReason(session.Rejection),
		Closure:       cloneClosureSnapshot(session.Closure),
		Settlement:    cloneSettlement(session.Settlement),
		AuditTags:     cloneAuditTags(session.AuditTags),
	}
	return s.applyArchiveAuditTagsLocked(record)
}

func (s *Service) applyArchiveAuditTagsLocked(record ArchiveRecord) ArchiveRecord {
	auto := s.deriveAuditTagsLocked(record)
	record.AuditTags = mergeAuditTags(record.AuditTags, auto)
	return record
}

func (s *Service) deriveAuditTagsLocked(record ArchiveRecord) []string {
	strategy := s.auditTagStrategy
	if strategy == nil {
		strategy = DefaultAuditTagStrategy{}
	}
	return normalizeAuditTags(strategy.BuildAuditTags(record))
}

func cloneSession(session Session) Session {
	session.LeftOffer = cloneOffer(session.LeftOffer)
	session.RightOffer = cloneOffer(session.RightOffer)
	session.LeftFrozenOffer = cloneOffer(session.LeftFrozenOffer)
	session.RightFrozenOffer = cloneOffer(session.RightFrozenOffer)
	session.Rejection = cloneRejectionReason(session.Rejection)
	session.Closure = cloneClosureSnapshot(session.Closure)
	session.Settlement = cloneSettlement(session.Settlement)
	session.AuditTags = cloneAuditTags(session.AuditTags)
	return session
}

func cloneOffer(offer Offer) Offer {
	out := Offer{
		Items:      make([]inventory.ItemStack, 0, len(offer.Items)),
		Currencies: make([]economy.Currency, 0, len(offer.Currencies)),
	}
	for _, item := range offer.Items {
		out.Items = append(out.Items, item)
	}
	for _, currency := range offer.Currencies {
		out.Currencies = append(out.Currencies, currency)
	}
	return out
}

func cloneSettlement(settlement *Settlement) *Settlement {
	if settlement == nil {
		return nil
	}
	copy := *settlement
	copy.LeftToRight = cloneOffer(copy.LeftToRight)
	copy.RightToLeft = cloneOffer(copy.RightToLeft)
	return &copy
}

func cloneAuditTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	cloned := make([]string, len(tags))
	copy(cloned, tags)
	return cloned
}

func normalizeAuditTags(tags []string) []string {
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

func mergeAuditTags(explicit, auto []string) []string {
	merged := make([]string, 0, len(explicit)+len(auto))
	merged = append(merged, explicit...)
	merged = append(merged, auto...)
	return normalizeAuditTags(merged)
}

func cloneRejectionReason(reason *RejectionReason) *RejectionReason {
	if reason == nil {
		return nil
	}
	copy := *reason
	return &copy
}

func cloneClosureSnapshot(closure *ClosureSnapshot) *ClosureSnapshot {
	if closure == nil {
		return nil
	}
	copy := *closure
	copy.LeftFrozen = cloneOffer(copy.LeftFrozen)
	copy.RightFrozen = cloneOffer(copy.RightFrozen)
	return &copy
}

func (s *Service) persistArchiveLocked(session Session) error {
	if s.archive == nil {
		return nil
	}
	return s.archive.SaveTradeArchive(s.buildArchiveRecordLocked(session))
}

func (s *Service) replaceOfferLocked(playerID string, current Offer, next Offer) error {
	if err := s.releaseOfferLocked(playerID, current); err != nil {
		return err
	}
	if err := s.freezeOfferLocked(playerID, next); err != nil {
		_ = s.freezeOfferLocked(playerID, current)
		return err
	}
	return nil
}

func (s *Service) freezeOfferLocked(playerID string, offer Offer) error {
	frozenItems := make([]inventory.ItemStack, 0, len(offer.Items))
	frozenCurrencies := make([]economy.Currency, 0, len(offer.Currencies))

	for _, item := range offer.Items {
		if s.inv == nil || item.Quantity <= 0 || item.ItemID == "" {
			continue
		}
		if err := s.inv.Freeze(playerID, item.ItemID, item.Quantity); err != nil {
			for _, rollback := range frozenItems {
				_ = s.inv.ReleaseFrozen(playerID, rollback.ItemID, rollback.Quantity)
			}
			for _, rollback := range frozenCurrencies {
				_ = s.eco.ReleaseFrozenCurrency(playerID, rollback.CurrencyID, rollback.Amount)
			}
			return err
		}
		frozenItems = append(frozenItems, item)
	}
	for _, currency := range offer.Currencies {
		if s.eco == nil || currency.Amount <= 0 || currency.CurrencyID == "" {
			continue
		}
		if err := s.eco.FreezeCurrency(playerID, currency.CurrencyID, currency.Amount); err != nil {
			for _, rollback := range frozenItems {
				_ = s.inv.ReleaseFrozen(playerID, rollback.ItemID, rollback.Quantity)
			}
			for _, rollback := range frozenCurrencies {
				_ = s.eco.ReleaseFrozenCurrency(playerID, rollback.CurrencyID, rollback.Amount)
			}
			return err
		}
		frozenCurrencies = append(frozenCurrencies, currency)
	}
	return nil
}

func (s *Service) releaseOfferLocked(playerID string, offer Offer) error {
	for _, item := range offer.Items {
		if s.inv == nil || item.Quantity <= 0 || item.ItemID == "" {
			continue
		}
		if err := s.inv.ReleaseFrozen(playerID, item.ItemID, item.Quantity); err != nil {
			return err
		}
	}
	for _, currency := range offer.Currencies {
		if s.eco == nil || currency.Amount <= 0 || currency.CurrencyID == "" {
			continue
		}
		if err := s.eco.ReleaseFrozenCurrency(playerID, currency.CurrencyID, currency.Amount); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) completeLocked(session *Session) error {
	if session == nil {
		return nil
	}
	if err := s.consumeOfferLocked(session.LeftPlayerID, session.LeftOffer); err != nil {
		return err
	}
	if err := s.consumeOfferLocked(session.RightPlayerID, session.RightOffer); err != nil {
		return err
	}
	if err := s.grantOfferLocked(session.LeftPlayerID, session.RightOffer); err != nil {
		return err
	}
	if err := s.grantOfferLocked(session.RightPlayerID, session.LeftOffer); err != nil {
		return err
	}
	session.LeftFrozenOffer = Offer{}
	session.RightFrozenOffer = Offer{}
	return nil
}

func (s *Service) consumeOfferLocked(playerID string, offer Offer) error {
	for _, item := range offer.Items {
		if s.inv == nil || item.Quantity <= 0 || item.ItemID == "" {
			continue
		}
		if err := s.inv.ConsumeFrozen(playerID, item.ItemID, item.Quantity); err != nil {
			return err
		}
	}
	for _, currency := range offer.Currencies {
		if s.eco == nil || currency.Amount <= 0 || currency.CurrencyID == "" {
			continue
		}
		if err := s.eco.ConsumeFrozenCurrency(playerID, currency.CurrencyID, currency.Amount); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) grantOfferLocked(playerID string, offer Offer) error {
	for _, item := range offer.Items {
		if s.inv == nil || item.Quantity <= 0 || item.ItemID == "" {
			continue
		}
		if err := s.inv.Grant(playerID, item.ItemID, item.Quantity); err != nil {
			return err
		}
	}
	for _, currency := range offer.Currencies {
		if s.eco == nil || currency.Amount <= 0 || currency.CurrencyID == "" {
			continue
		}
		if err := s.eco.GrantCurrency(playerID, currency.CurrencyID, currency.Amount); err != nil {
			return err
		}
	}
	return nil
}
