package social

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrEmptyPlayerID 表示玩家 ID 不能为空。
	ErrEmptyPlayerID = errors.New("player id is required")
	// ErrPartyNotFound 表示队伍不存在。
	ErrPartyNotFound = errors.New("party not found")
	// ErrPartyMemberNotFound 表示指定玩家不是该队伍成员。
	ErrPartyMemberNotFound = errors.New("party member not found")
	// ErrPartyLeaderRequired 表示当前操作必须由队长执行。
	ErrPartyLeaderRequired = errors.New("party leader is required")
	// ErrPartyLeaderCannotBeKicked 表示不能通过踢人接口直接踢出队长。
	ErrPartyLeaderCannotBeKicked = errors.New("party leader cannot be kicked")
	// ErrPartyPlayerAlreadyInParty 表示目标玩家已经在某个队伍中。
	ErrPartyPlayerAlreadyInParty = errors.New("player is already in a party")
	// ErrPartyInviteNotFound 表示指定组队邀请不存在。
	ErrPartyInviteNotFound = errors.New("party invite not found")
	// ErrPartyInviteNotPending 表示指定组队邀请已经不是待确认状态。
	ErrPartyInviteNotPending = errors.New("party invite is not pending")
	// ErrPartyInviteTargetMismatch 表示当前玩家不是该邀请的目标玩家。
	ErrPartyInviteTargetMismatch = errors.New("party invite target mismatch")
	// ErrPartyInviteExpired 表示组队邀请已经过期，不能再被确认。
	ErrPartyInviteExpired = errors.New("party invite expired")
	// ErrPartyApplicationNotFound 表示指定入队申请不存在。
	ErrPartyApplicationNotFound = errors.New("party application not found")
	// ErrPartyApplicationNotPending 表示指定入队申请已经不是待确认状态。
	ErrPartyApplicationNotPending = errors.New("party application is not pending")
	// ErrPartyApplicationApplicantMismatch 表示当前玩家不是该申请的发起者。
	ErrPartyApplicationApplicantMismatch = errors.New("party application applicant mismatch")
	// ErrPartyApplicationRateLimited 表示同一玩家在限流窗口内重复申请同一队伍。
	ErrPartyApplicationRateLimited = errors.New("party application rate limited")
	// ErrFriendRequestNotFound 表示指定好友申请不存在。
	ErrFriendRequestNotFound = errors.New("friend request not found")
	// ErrFriendRequestNotPending 表示指定好友申请已经不是待确认状态。
	ErrFriendRequestNotPending = errors.New("friend request is not pending")
	// ErrFriendRequestTargetMismatch 表示当前玩家不是该好友申请的目标玩家。
	ErrFriendRequestTargetMismatch = errors.New("friend request target mismatch")
	// ErrFriendRequestBlocked 表示双方存在黑名单关系，好友申请被阻断。
	ErrFriendRequestBlocked = errors.New("friend request blocked")
	// ErrFriendNotFound 表示指定双方当前还不是好友关系。
	ErrFriendNotFound = errors.New("friend not found")
)

// RelationKind 表示两个对象之间的基础关系。
type RelationKind string

const (
	// RelationNeutral 表示默认中立关系。
	RelationNeutral RelationKind = "neutral"
	// RelationFriendly 表示友好关系。
	RelationFriendly RelationKind = "friendly"
	// RelationHostile 表示敌对关系。
	RelationHostile RelationKind = "hostile"
)

// Party 表示一个最小队伍模型。
type Party struct {
	ID       string   `json:"id"`
	LeaderID string   `json:"leaderId"`
	Members  []string `json:"members"`
}

// PartyInviteStatus 表示组队邀请当前所处的状态。
type PartyInviteStatus string

const (
	// PartyInviteStatusPending 表示邀请还在等待目标玩家确认。
	PartyInviteStatusPending PartyInviteStatus = "pending"
	// PartyInviteStatusAccepted 表示邀请已经被接受并完成入队。
	PartyInviteStatusAccepted PartyInviteStatus = "accepted"
	// PartyInviteStatusRejected 表示邀请已被目标玩家拒绝。
	PartyInviteStatusRejected PartyInviteStatus = "rejected"
	// PartyInviteStatusExpired 表示邀请超过可确认时间，已失效。
	PartyInviteStatusExpired PartyInviteStatus = "expired"
)

// PartyApplicationStatus 表示入队申请当前所处的状态。
type PartyApplicationStatus string

const (
	// PartyApplicationStatusPending 表示申请还在等待队长确认。
	PartyApplicationStatusPending PartyApplicationStatus = "pending"
	// PartyApplicationStatusAccepted 表示申请已通过并完成入队。
	PartyApplicationStatusAccepted PartyApplicationStatus = "accepted"
	// PartyApplicationStatusRejected 表示申请已被拒绝。
	PartyApplicationStatusRejected PartyApplicationStatus = "rejected"
)

// FriendRequestStatus 表示好友申请当前所处的状态。
type FriendRequestStatus string

const (
	// FriendRequestStatusPending 表示好友申请还在等待目标玩家确认。
	FriendRequestStatusPending FriendRequestStatus = "pending"
	// FriendRequestStatusAccepted 表示好友申请已经通过确认。
	FriendRequestStatusAccepted FriendRequestStatus = "accepted"
	// FriendRequestStatusRejected 表示好友申请已经被拒绝。
	FriendRequestStatusRejected FriendRequestStatus = "rejected"
)

// PartyInvite 表示一条待确认的组队邀请。
// 该模型面向轻量队伍流，只保留发起者、目标、状态和时间信息，避免过早耦合复杂通知系统。
type PartyInvite struct {
	ID             string            `json:"id"`
	PartyID        string            `json:"partyId"`
	LeaderID       string            `json:"leaderId"`
	TargetPlayerID string            `json:"targetPlayerId"`
	Status         PartyInviteStatus `json:"status"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
	ExpiresAt      time.Time         `json:"expiresAt"`
}

// PartyApplication 表示一条玩家主动提交的入队申请。
// 申请和邀请分开建模，可以让业务层按不同入口展示待办，同时保持确认逻辑简单。
type PartyApplication struct {
	ID          string                 `json:"id"`
	PartyID     string                 `json:"partyId"`
	ApplicantID string                 `json:"applicantId"`
	Status      PartyApplicationStatus `json:"status"`
	CreatedAt   time.Time              `json:"createdAt"`
	UpdatedAt   time.Time              `json:"updatedAt"`
}

// FriendRequest 表示一条玩家之间的好友申请。
// 该模型只负责沉淀待办和确认结果，真正的展示、提醒和推荐逻辑由业务层按需扩展。
type FriendRequest struct {
	ID             string              `json:"id"`
	SourcePlayerID string              `json:"sourcePlayerId"`
	TargetPlayerID string              `json:"targetPlayerId"`
	Status         FriendRequestStatus `json:"status"`
	CreatedAt      time.Time           `json:"createdAt"`
	UpdatedAt      time.Time           `json:"updatedAt"`
}

// FriendProfile 表示好友列表里和目标玩家绑定的轻量备注信息。
// 备注和分组只保存在拥有者视角，不强制双向一致，这更符合大部分 MMO 社交面板的实际用法。
type FriendProfile struct {
	PlayerID string `json:"playerId"`
	Remark   string `json:"remark,omitempty"`
	Group    string `json:"group,omitempty"`
}

// FriendView 表示好友面板直接可用的一条视图数据。
// 它在备注与分组之外补上运行时在线态，避免上层每次都要自己把社交数据和在线表再做一次拼接。
type FriendView struct {
	PlayerID string `json:"playerId"`
	Remark   string `json:"remark,omitempty"`
	Group    string `json:"group,omitempty"`
	Online   bool   `json:"online"`
}

// RepositorySnapshot 表示社交服务可以整体落盘的一份快照。
type RepositorySnapshot struct {
	Parties           []Party                            `json:"parties"`
	PartyByPlayer     map[string]string                  `json:"partyByPlayer"`
	Relations         map[string]map[string]RelationKind `json:"relations"`
	PartyInvites      []PartyInvite                      `json:"partyInvites"`
	PartyApplications []PartyApplication                 `json:"partyApplications"`
	FriendRequests    []FriendRequest                    `json:"friendRequests"`
	FriendProfiles    map[string][]FriendProfile         `json:"friendProfiles"`
	Blacklists        map[string][]string                `json:"blacklists"`
}

// Repository 定义社交服务的仓储替换点。
type Repository interface {
	Snapshot() (RepositorySnapshot, error)
	SaveSnapshot(snapshot RepositorySnapshot) error
}

// Service 提供组队与关系的通用内存实现。
// 这一层负责共享模型、基础组队操作以及轻量邀请/申请确认流，不直接承载帮会权限或复杂匹配规则。
type Service struct {
	mu                sync.RWMutex
	nextPartyID       atomic.Uint64
	nextInviteID      atomic.Uint64
	nextApplicationID atomic.Uint64
	nextFriendReqID   atomic.Uint64
	parties           map[string]*Party
	partyByPlayer     map[string]string
	relations         map[string]map[string]RelationKind
	partyInvites      map[string]*PartyInvite
	partyApplications map[string]*PartyApplication
	friendRequests    map[string]*FriendRequest
	friendProfiles    map[string]map[string]FriendProfile
	blacklists        map[string]map[string]struct{}
	onlinePlayers     map[string]struct{}
	inviteTTL         time.Duration
	applyThrottle     time.Duration
	repo              Repository
	loaded            bool
}

// New 创建社交服务。
func New() *Service {
	return NewWithRepository(nil)
}

// NewWithRepository 创建带仓储挂点的社交服务。
func NewWithRepository(repo Repository) *Service {
	return &Service{
		parties:           map[string]*Party{},
		partyByPlayer:     map[string]string{},
		relations:         map[string]map[string]RelationKind{},
		partyInvites:      map[string]*PartyInvite{},
		partyApplications: map[string]*PartyApplication{},
		friendRequests:    map[string]*FriendRequest{},
		friendProfiles:    map[string]map[string]FriendProfile{},
		blacklists:        map[string]map[string]struct{}{},
		onlinePlayers:     map[string]struct{}{},
		inviteTTL:         30 * time.Minute,
		applyThrottle:     10 * time.Second,
		repo:              repo,
	}
}

// CreateParty 创建一个基础队伍。
func (s *Service) CreateParty(leaderID string, memberIDs ...string) (Party, error) {
	if leaderID == "" {
		return Party{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return Party{}, err
	}
	party := &Party{
		ID:       fmt.Sprintf("party-%d", s.nextPartyID.Add(1)),
		LeaderID: leaderID,
		Members:  []string{leaderID},
	}
	for _, memberID := range memberIDs {
		if memberID == "" || slices.Contains(party.Members, memberID) {
			continue
		}
		party.Members = append(party.Members, memberID)
	}
	s.parties[party.ID] = party
	for _, memberID := range party.Members {
		s.partyByPlayer[memberID] = party.ID
	}
	if err := s.saveLocked(); err != nil {
		return Party{}, err
	}
	return cloneParty(*party), nil
}

// Party 返回指定队伍快照。
func (s *Service) Party(partyID string) (Party, bool) {
	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		party := s.parties[partyID]
		s.mu.Unlock()
		if party == nil {
			return Party{}, false
		}
		return cloneParty(*party), true
	}
	defer s.mu.RUnlock()

	party := s.parties[partyID]
	if party == nil {
		return Party{}, false
	}
	return cloneParty(*party), true
}

// PartyOfPlayer 返回指定玩家当前所在队伍的快照。
// 这个入口适合运行时做队伍广播、整队迁移或成员离队处理时，先拿到当前队伍上下文。
func (s *Service) PartyOfPlayer(playerID string) (Party, bool) {
	if playerID == "" {
		return Party{}, false
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		partyID := s.partyByPlayer[playerID]
		party := s.parties[partyID]
		s.mu.Unlock()
		if party == nil {
			return Party{}, false
		}
		return cloneParty(*party), true
	}
	partyID := s.partyByPlayer[playerID]
	party := s.parties[partyID]
	s.mu.RUnlock()
	if party == nil {
		return Party{}, false
	}
	return cloneParty(*party), true
}

// PartyInvite 返回指定组队邀请的快照。
func (s *Service) PartyInvite(inviteID string) (PartyInvite, bool) {
	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		invite := s.partyInvites[inviteID]
		s.mu.Unlock()
		if invite == nil {
			return PartyInvite{}, false
		}
		return clonePartyInvite(*invite), true
	}
	invite := s.partyInvites[inviteID]
	s.mu.RUnlock()
	if invite == nil {
		return PartyInvite{}, false
	}
	return clonePartyInvite(*invite), true
}

// PartyApplication 返回指定入队申请的快照。
func (s *Service) PartyApplication(applicationID string) (PartyApplication, bool) {
	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		application := s.partyApplications[applicationID]
		s.mu.Unlock()
		if application == nil {
			return PartyApplication{}, false
		}
		return clonePartyApplication(*application), true
	}
	application := s.partyApplications[applicationID]
	s.mu.RUnlock()
	if application == nil {
		return PartyApplication{}, false
	}
	return clonePartyApplication(*application), true
}

// FriendRequest 返回指定好友申请的快照。
func (s *Service) FriendRequest(requestID string) (FriendRequest, bool) {
	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		request := s.friendRequests[requestID]
		s.mu.Unlock()
		if request == nil {
			return FriendRequest{}, false
		}
		return cloneFriendRequest(*request), true
	}
	request := s.friendRequests[requestID]
	s.mu.RUnlock()
	if request == nil {
		return FriendRequest{}, false
	}
	return cloneFriendRequest(*request), true
}

// AddMember 把一个成员加入队伍。
func (s *Service) AddMember(partyID, playerID string) error {
	if playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	party := s.parties[partyID]
	if party == nil {
		return ErrPartyNotFound
	}
	if err := s.addMemberLocked(partyID, playerID); err != nil {
		return err
	}
	return s.saveLocked()
}

// InviteToParty 由队长向目标玩家发起一条入队邀请。
// 这里不直接推在线消息，而是先把待确认状态落在服务层，方便业务层按自己的展示方式拉取待办。
func (s *Service) InviteToParty(partyID, leaderID, targetPlayerID string) (PartyInvite, error) {
	if leaderID == "" || targetPlayerID == "" {
		return PartyInvite{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return PartyInvite{}, err
	}
	party := s.parties[partyID]
	if party == nil {
		return PartyInvite{}, ErrPartyNotFound
	}
	if party.LeaderID != leaderID {
		return PartyInvite{}, ErrPartyLeaderRequired
	}
	if s.partyByPlayer[targetPlayerID] != "" {
		return PartyInvite{}, ErrPartyPlayerAlreadyInParty
	}

	now := time.Now()
	invite := &PartyInvite{
		ID:             fmt.Sprintf("party-invite-%d", s.nextInviteID.Add(1)),
		PartyID:        partyID,
		LeaderID:       leaderID,
		TargetPlayerID: targetPlayerID,
		Status:         PartyInviteStatusPending,
		CreatedAt:      now,
		UpdatedAt:      now,
		ExpiresAt:      now.Add(s.inviteTTL),
	}
	s.partyInvites[invite.ID] = invite
	if err := s.saveLocked(); err != nil {
		return PartyInvite{}, err
	}
	return clonePartyInvite(*invite), nil
}

// PendingInvites 返回指定玩家当前仍待确认的组队邀请。
func (s *Service) PendingInvites(playerID string) []PartyInvite {
	if playerID == "" {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked()
	s.expirePendingInvitesLocked(time.Now(), playerID)
	invites := s.pendingInvitesLocked(playerID)
	return invites
}

// AcceptPartyInvite 由目标玩家接受一条待确认的组队邀请，并完成入队。
func (s *Service) AcceptPartyInvite(inviteID, playerID string) (Party, error) {
	if playerID == "" {
		return Party{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return Party{}, err
	}
	invite := s.partyInvites[inviteID]
	if invite == nil {
		return Party{}, ErrPartyInviteNotFound
	}
	if invite.TargetPlayerID != playerID {
		return Party{}, ErrPartyInviteTargetMismatch
	}
	if invite.Status == PartyInviteStatusExpired {
		return Party{}, ErrPartyInviteExpired
	}
	if invite.Status != PartyInviteStatusPending {
		return Party{}, ErrPartyInviteNotPending
	}
	if s.expireInviteLocked(invite, time.Now()) {
		if err := s.saveLocked(); err != nil {
			return Party{}, err
		}
		return Party{}, ErrPartyInviteExpired
	}
	if err := s.addMemberLocked(invite.PartyID, playerID); err != nil {
		return Party{}, err
	}
	invite.Status = PartyInviteStatusAccepted
	invite.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return Party{}, err
	}
	party := s.parties[invite.PartyID]
	if party == nil {
		return Party{}, ErrPartyNotFound
	}
	return cloneParty(*party), nil
}

// RejectPartyInvite 由目标玩家拒绝一条待确认的组队邀请。
func (s *Service) RejectPartyInvite(inviteID, playerID string) error {
	if playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	invite := s.partyInvites[inviteID]
	if invite == nil {
		return ErrPartyInviteNotFound
	}
	if invite.TargetPlayerID != playerID {
		return ErrPartyInviteTargetMismatch
	}
	if invite.Status == PartyInviteStatusExpired {
		return ErrPartyInviteExpired
	}
	if invite.Status != PartyInviteStatusPending {
		return ErrPartyInviteNotPending
	}
	if s.expireInviteLocked(invite, time.Now()) {
		return s.saveLocked()
	}
	invite.Status = PartyInviteStatusRejected
	invite.UpdatedAt = time.Now()
	return s.saveLocked()
}

// ApplyToParty 让玩家主动提交一条入队申请，等待队长确认。
func (s *Service) ApplyToParty(partyID, applicantID string) (PartyApplication, error) {
	if applicantID == "" {
		return PartyApplication{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return PartyApplication{}, err
	}
	if s.parties[partyID] == nil {
		return PartyApplication{}, ErrPartyNotFound
	}
	if s.partyByPlayer[applicantID] != "" {
		return PartyApplication{}, ErrPartyPlayerAlreadyInParty
	}
	now := time.Now()
	if s.isPartyApplicationRateLimitedLocked(partyID, applicantID, now) {
		return PartyApplication{}, ErrPartyApplicationRateLimited
	}
	application := &PartyApplication{
		ID:          fmt.Sprintf("party-application-%d", s.nextApplicationID.Add(1)),
		PartyID:     partyID,
		ApplicantID: applicantID,
		Status:      PartyApplicationStatusPending,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.partyApplications[application.ID] = application
	if err := s.saveLocked(); err != nil {
		return PartyApplication{}, err
	}
	return clonePartyApplication(*application), nil
}

// PendingApplications 返回指定队伍当前仍待确认的入队申请。
func (s *Service) PendingApplications(partyID string) []PartyApplication {
	if partyID == "" {
		return nil
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		applications := s.pendingApplicationsLocked(partyID)
		s.mu.Unlock()
		return applications
	}
	applications := s.pendingApplicationsLocked(partyID)
	s.mu.RUnlock()
	return applications
}

// AcceptPartyApplication 由队长接受一条待确认的入队申请，并完成入队。
func (s *Service) AcceptPartyApplication(applicationID, leaderID string) (Party, error) {
	if leaderID == "" {
		return Party{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return Party{}, err
	}
	application := s.partyApplications[applicationID]
	if application == nil {
		return Party{}, ErrPartyApplicationNotFound
	}
	if application.Status != PartyApplicationStatusPending {
		return Party{}, ErrPartyApplicationNotPending
	}
	party := s.parties[application.PartyID]
	if party == nil {
		return Party{}, ErrPartyNotFound
	}
	if party.LeaderID != leaderID {
		return Party{}, ErrPartyLeaderRequired
	}
	if err := s.addMemberLocked(application.PartyID, application.ApplicantID); err != nil {
		return Party{}, err
	}
	application.Status = PartyApplicationStatusAccepted
	application.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return Party{}, err
	}
	party = s.parties[application.PartyID]
	if party == nil {
		return Party{}, ErrPartyNotFound
	}
	return cloneParty(*party), nil
}

// RejectPartyApplication 由队长拒绝一条待确认的入队申请。
func (s *Service) RejectPartyApplication(applicationID, leaderID string) error {
	if leaderID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	application := s.partyApplications[applicationID]
	if application == nil {
		return ErrPartyApplicationNotFound
	}
	if application.Status != PartyApplicationStatusPending {
		return ErrPartyApplicationNotPending
	}
	party := s.parties[application.PartyID]
	if party == nil {
		return ErrPartyNotFound
	}
	if party.LeaderID != leaderID {
		return ErrPartyLeaderRequired
	}
	application.Status = PartyApplicationStatusRejected
	application.UpdatedAt = time.Now()
	return s.saveLocked()
}

// RequestFriend 由一个玩家向另一个玩家发起好友申请。
func (s *Service) RequestFriend(sourcePlayerID, targetPlayerID string) (FriendRequest, error) {
	if sourcePlayerID == "" || targetPlayerID == "" {
		return FriendRequest{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return FriendRequest{}, err
	}
	if s.isBlockedEitherDirectionLocked(sourcePlayerID, targetPlayerID) {
		return FriendRequest{}, ErrFriendRequestBlocked
	}
	now := time.Now()
	request := &FriendRequest{
		ID:             fmt.Sprintf("friend-request-%d", s.nextFriendReqID.Add(1)),
		SourcePlayerID: sourcePlayerID,
		TargetPlayerID: targetPlayerID,
		Status:         FriendRequestStatusPending,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.friendRequests[request.ID] = request
	if err := s.saveLocked(); err != nil {
		return FriendRequest{}, err
	}
	return cloneFriendRequest(*request), nil
}

// PendingFriendRequests 返回指定玩家当前仍待确认的好友申请。
func (s *Service) PendingFriendRequests(playerID string) []FriendRequest {
	if playerID == "" {
		return nil
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		requests := s.pendingFriendRequestsLocked(playerID)
		s.mu.Unlock()
		return requests
	}
	requests := s.pendingFriendRequestsLocked(playerID)
	s.mu.RUnlock()
	return requests
}

// AcceptFriendRequest 由目标玩家接受一条好友申请，并建立双向友好关系。
func (s *Service) AcceptFriendRequest(requestID, playerID string) error {
	if playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	request := s.friendRequests[requestID]
	if request == nil {
		return ErrFriendRequestNotFound
	}
	if request.TargetPlayerID != playerID {
		return ErrFriendRequestTargetMismatch
	}
	if request.Status != FriendRequestStatusPending {
		return ErrFriendRequestNotPending
	}
	if s.isBlockedEitherDirectionLocked(request.SourcePlayerID, request.TargetPlayerID) {
		return ErrFriendRequestBlocked
	}
	request.Status = FriendRequestStatusAccepted
	request.UpdatedAt = time.Now()
	s.setRelationLocked(request.SourcePlayerID, request.TargetPlayerID, RelationFriendly)
	s.setRelationLocked(request.TargetPlayerID, request.SourcePlayerID, RelationFriendly)
	return s.saveLocked()
}

// RejectFriendRequest 由目标玩家拒绝一条好友申请。
func (s *Service) RejectFriendRequest(requestID, playerID string) error {
	if playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	request := s.friendRequests[requestID]
	if request == nil {
		return ErrFriendRequestNotFound
	}
	if request.TargetPlayerID != playerID {
		return ErrFriendRequestTargetMismatch
	}
	if request.Status != FriendRequestStatusPending {
		return ErrFriendRequestNotPending
	}
	request.Status = FriendRequestStatusRejected
	request.UpdatedAt = time.Now()
	return s.saveLocked()
}

// Friends 返回指定玩家当前的好友列表。
// 这里把“单向 friendly 且未被自己拉黑”视为可见好友，便于业务层直接拿来展示列表。
func (s *Service) Friends(playerID string) []string {
	if playerID == "" {
		return nil
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		friends := s.friendsLocked(playerID)
		s.mu.Unlock()
		return friends
	}
	friends := s.friendsLocked(playerID)
	s.mu.RUnlock()
	return friends
}

// FriendProfiles 返回指定玩家当前的好友备注与分组视图。
// 这个视图直接面向好友面板，业务层不需要再把好友列表和备注配置二次 join。
func (s *Service) FriendProfiles(playerID string) []FriendProfile {
	if playerID == "" {
		return nil
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		profiles := s.friendProfilesLocked(playerID)
		s.mu.Unlock()
		return profiles
	}
	profiles := s.friendProfilesLocked(playerID)
	s.mu.RUnlock()
	return profiles
}

// FriendViews 返回指定玩家当前的好友面板视图。
// 它在 FriendProfiles 的基础上补齐运行时在线态，适合直接喂给好友列表、邀请面板或社交悬浮窗。
func (s *Service) FriendViews(playerID string) []FriendView {
	if playerID == "" {
		return nil
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		views := s.friendViewsLocked(playerID)
		s.mu.Unlock()
		return views
	}
	views := s.friendViewsLocked(playerID)
	s.mu.RUnlock()
	return views
}

// SetPlayerOnline 标记一个玩家当前在线。
// 网关接入、断线重连恢复或跨服在线同步层都可以复用这个入口维护好友面板在线态。
func (s *Service) SetPlayerOnline(playerID string) {
	if playerID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.onlinePlayers[playerID] = struct{}{}
}

// SetPlayerOffline 标记一个玩家当前离线。
func (s *Service) SetPlayerOffline(playerID string) {
	if playerID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.onlinePlayers, playerID)
}

// IsPlayerOnline 返回一个玩家当前是否被标记为在线。
func (s *Service) IsPlayerOnline(playerID string) bool {
	if playerID == "" {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.onlinePlayers[playerID]
	return ok
}

// SetFriendProfile 设置某个好友在当前玩家视角下的备注和分组。
func (s *Service) SetFriendProfile(playerID, targetPlayerID, remark, group string) error {
	if playerID == "" || targetPlayerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	if !s.isFriendLocked(playerID, targetPlayerID) {
		return ErrFriendNotFound
	}
	targets, ok := s.friendProfiles[playerID]
	if !ok {
		targets = map[string]FriendProfile{}
		s.friendProfiles[playerID] = targets
	}
	targets[targetPlayerID] = FriendProfile{
		PlayerID: targetPlayerID,
		Remark:   remark,
		Group:    group,
	}
	return s.saveLocked()
}

// RemoveFriend 解除双方的好友关系，并清理双方备注信息。
func (s *Service) RemoveFriend(playerID, targetPlayerID string) error {
	if playerID == "" || targetPlayerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	if !s.isFriendLocked(playerID, targetPlayerID) {
		return ErrFriendNotFound
	}
	s.deleteRelationLocked(playerID, targetPlayerID)
	s.deleteRelationLocked(targetPlayerID, playerID)
	s.deleteFriendProfileLocked(playerID, targetPlayerID)
	s.deleteFriendProfileLocked(targetPlayerID, playerID)
	return s.saveLocked()
}

// BlockPlayer 把目标玩家加入自己的黑名单。
// 黑名单保持为独立模型，不复用敌对关系，避免把社交屏蔽和战斗敌对耦合在一起。
func (s *Service) BlockPlayer(playerID, targetPlayerID string) error {
	if playerID == "" || targetPlayerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	targets, ok := s.blacklists[playerID]
	if !ok {
		targets = map[string]struct{}{}
		s.blacklists[playerID] = targets
	}
	targets[targetPlayerID] = struct{}{}
	if s.isFriendLocked(playerID, targetPlayerID) {
		s.deleteRelationLocked(playerID, targetPlayerID)
		s.deleteRelationLocked(targetPlayerID, playerID)
		s.deleteFriendProfileLocked(playerID, targetPlayerID)
		s.deleteFriendProfileLocked(targetPlayerID, playerID)
	}
	s.rejectFriendRequestsForPairLocked(playerID, targetPlayerID)
	return s.saveLocked()
}

// UnblockPlayer 把目标玩家从自己的黑名单中移除。
func (s *Service) UnblockPlayer(playerID, targetPlayerID string) error {
	if playerID == "" || targetPlayerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	targets := s.blacklists[playerID]
	if len(targets) == 0 {
		return nil
	}
	delete(targets, targetPlayerID)
	if len(targets) == 0 {
		delete(s.blacklists, playerID)
	}
	return s.saveLocked()
}

// IsBlocked 返回指定目标是否在玩家的黑名单中。
func (s *Service) IsBlocked(playerID, targetPlayerID string) bool {
	if playerID == "" || targetPlayerID == "" {
		return false
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		blocked := s.isBlockedLocked(playerID, targetPlayerID)
		s.mu.Unlock()
		return blocked
	}
	blocked := s.isBlockedLocked(playerID, targetPlayerID)
	s.mu.RUnlock()
	return blocked
}

// Blacklist 返回指定玩家当前的黑名单列表。
func (s *Service) Blacklist(playerID string) []string {
	if playerID == "" {
		return nil
	}

	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		list := s.blacklistLocked(playerID)
		s.mu.Unlock()
		return list
	}
	list := s.blacklistLocked(playerID)
	s.mu.RUnlock()
	return list
}

// LeaveParty 让一个玩家主动离开自己当前所在的队伍。
// 如果离开的是队长，则会自动把队长转移给当前剩余成员中的第一位。
func (s *Service) LeaveParty(playerID string) error {
	if playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	partyID, ok := s.partyByPlayer[playerID]
	if !ok {
		return ErrPartyNotFound
	}
	return s.removeMemberLocked(partyID, playerID)
}

// KickPartyMember 让队长把一个成员移出队伍。
// 这里显式要求由队长发起，避免业务层在上面重复写一遍队长校验。
func (s *Service) KickPartyMember(partyID, leaderID, playerID string) error {
	if leaderID == "" || playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	party := s.parties[partyID]
	if party == nil {
		return ErrPartyNotFound
	}
	if party.LeaderID != leaderID {
		return ErrPartyLeaderRequired
	}
	if !slices.Contains(party.Members, playerID) {
		return ErrPartyMemberNotFound
	}
	if playerID == party.LeaderID {
		return ErrPartyLeaderCannotBeKicked
	}
	return s.removeMemberLocked(partyID, playerID)
}

// TransferPartyLeadership 把队伍队长身份转移给另一个现有成员。
// 这让组队房主切换、临时离队前移交和副本内队长接力都能走统一入口。
func (s *Service) TransferPartyLeadership(partyID, leaderID, newLeaderID string) error {
	if leaderID == "" || newLeaderID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	party := s.parties[partyID]
	if party == nil {
		return ErrPartyNotFound
	}
	if party.LeaderID != leaderID {
		return ErrPartyLeaderRequired
	}
	if !slices.Contains(party.Members, newLeaderID) {
		return ErrPartyMemberNotFound
	}
	party.LeaderID = newLeaderID
	return s.saveLocked()
}

// RemoveMember 把一个成员移出队伍。
func (s *Service) RemoveMember(partyID, playerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	return s.removeMemberLocked(partyID, playerID)
}

// SetRelation 设置两个对象之间的关系。
func (s *Service) SetRelation(sourceID, targetID string, relation RelationKind) {
	if sourceID == "" || targetID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked()
	s.setRelationLocked(sourceID, targetID, relation)
	_ = s.saveLocked()
}

// Relation 返回两个对象之间的关系。
func (s *Service) Relation(sourceID, targetID string) RelationKind {
	s.mu.RLock()
	if !s.loaded && s.repo != nil {
		s.mu.RUnlock()
		s.mu.Lock()
		_ = s.ensureLoadedLocked()
		targets := s.relations[sourceID]
		relation, ok := targets[targetID]
		s.mu.Unlock()
		if !ok {
			return RelationNeutral
		}
		return relation
	}
	defer s.mu.RUnlock()

	targets := s.relations[sourceID]
	relation, ok := targets[targetID]
	if !ok {
		return RelationNeutral
	}
	return relation
}

func cloneParty(party Party) Party {
	party.Members = append([]string(nil), party.Members...)
	return party
}

func clonePartyInvite(invite PartyInvite) PartyInvite {
	return invite
}

func clonePartyApplication(application PartyApplication) PartyApplication {
	return application
}

func cloneFriendRequest(request FriendRequest) FriendRequest {
	return request
}

func cloneFriendProfile(profile FriendProfile) FriendProfile {
	return profile
}

func (s *Service) pendingInvitesLocked(playerID string) []PartyInvite {
	invites := make([]PartyInvite, 0)
	for _, invite := range s.partyInvites {
		if invite == nil || invite.TargetPlayerID != playerID || invite.Status != PartyInviteStatusPending {
			continue
		}
		invites = append(invites, clonePartyInvite(*invite))
	}
	slices.SortFunc(invites, func(left, right PartyInvite) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return invites
}

// expirePendingInvitesLocked 懒清理指定玩家的待确认邀请。
// 这里采用访问时清理，而不是常驻后台扫描，能保持框架默认运行模型足够轻。
func (s *Service) expirePendingInvitesLocked(now time.Time, playerID string) {
	changed := false
	for _, invite := range s.partyInvites {
		if invite == nil || invite.TargetPlayerID != playerID {
			continue
		}
		if s.expireInviteLocked(invite, now) {
			changed = true
		}
	}
	if changed {
		_ = s.saveLocked()
	}
}

func (s *Service) pendingApplicationsLocked(partyID string) []PartyApplication {
	applications := make([]PartyApplication, 0)
	for _, application := range s.partyApplications {
		if application == nil || application.PartyID != partyID || application.Status != PartyApplicationStatusPending {
			continue
		}
		applications = append(applications, clonePartyApplication(*application))
	}
	slices.SortFunc(applications, func(left, right PartyApplication) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return applications
}

func (s *Service) pendingFriendRequestsLocked(playerID string) []FriendRequest {
	requests := make([]FriendRequest, 0)
	for _, request := range s.friendRequests {
		if request == nil || request.TargetPlayerID != playerID || request.Status != FriendRequestStatusPending {
			continue
		}
		requests = append(requests, cloneFriendRequest(*request))
	}
	slices.SortFunc(requests, func(left, right FriendRequest) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return requests
}

func (s *Service) isPartyApplicationRateLimitedLocked(partyID, applicantID string, now time.Time) bool {
	if s.applyThrottle <= 0 {
		return false
	}
	latest := time.Time{}
	for _, application := range s.partyApplications {
		if application == nil || application.PartyID != partyID || application.ApplicantID != applicantID {
			continue
		}
		candidate := application.UpdatedAt
		if candidate.IsZero() {
			candidate = application.CreatedAt
		}
		if candidate.After(latest) {
			latest = candidate
		}
	}
	return !latest.IsZero() && now.Sub(latest) < s.applyThrottle
}

func (s *Service) friendsLocked(playerID string) []string {
	targets := s.relations[playerID]
	if len(targets) == 0 {
		return nil
	}
	friends := make([]string, 0, len(targets))
	for targetID, relation := range targets {
		if relation != RelationFriendly || s.isBlockedLocked(playerID, targetID) {
			continue
		}
		friends = append(friends, targetID)
	}
	slices.Sort(friends)
	return friends
}

func (s *Service) friendProfilesLocked(playerID string) []FriendProfile {
	friends := s.friendsLocked(playerID)
	if len(friends) == 0 {
		return nil
	}
	profiles := make([]FriendProfile, 0, len(friends))
	saved := s.friendProfiles[playerID]
	for _, friendID := range friends {
		profile, ok := saved[friendID]
		if !ok {
			profile = FriendProfile{PlayerID: friendID}
		}
		profiles = append(profiles, cloneFriendProfile(profile))
	}
	return profiles
}

func (s *Service) friendViewsLocked(playerID string) []FriendView {
	profiles := s.friendProfilesLocked(playerID)
	if len(profiles) == 0 {
		return nil
	}
	views := make([]FriendView, 0, len(profiles))
	for _, profile := range profiles {
		_, online := s.onlinePlayers[profile.PlayerID]
		views = append(views, FriendView{
			PlayerID: profile.PlayerID,
			Remark:   profile.Remark,
			Group:    profile.Group,
			Online:   online,
		})
	}
	return views
}

func (s *Service) blacklistLocked(playerID string) []string {
	targets := s.blacklists[playerID]
	if len(targets) == 0 {
		return nil
	}
	list := make([]string, 0, len(targets))
	for targetID := range targets {
		list = append(list, targetID)
	}
	slices.Sort(list)
	return list
}

func (s *Service) rejectFriendRequestsForPairLocked(leftPlayerID, rightPlayerID string) {
	now := time.Now()
	for _, request := range s.friendRequests {
		if request == nil || request.Status != FriendRequestStatusPending {
			continue
		}
		if request.SourcePlayerID == leftPlayerID && request.TargetPlayerID == rightPlayerID {
			request.Status = FriendRequestStatusRejected
			request.UpdatedAt = now
			continue
		}
		if request.SourcePlayerID == rightPlayerID && request.TargetPlayerID == leftPlayerID {
			request.Status = FriendRequestStatusRejected
			request.UpdatedAt = now
		}
	}
}

func (s *Service) isBlockedLocked(playerID, targetPlayerID string) bool {
	targets := s.blacklists[playerID]
	if len(targets) == 0 {
		return false
	}
	_, ok := targets[targetPlayerID]
	return ok
}

func (s *Service) isBlockedEitherDirectionLocked(leftPlayerID, rightPlayerID string) bool {
	return s.isBlockedLocked(leftPlayerID, rightPlayerID) || s.isBlockedLocked(rightPlayerID, leftPlayerID)
}

func (s *Service) setRelationLocked(sourceID, targetID string, relation RelationKind) {
	targets, ok := s.relations[sourceID]
	if !ok {
		targets = map[string]RelationKind{}
		s.relations[sourceID] = targets
	}
	targets[targetID] = relation
}

func (s *Service) deleteRelationLocked(sourceID, targetID string) {
	targets := s.relations[sourceID]
	if len(targets) == 0 {
		return
	}
	delete(targets, targetID)
	if len(targets) == 0 {
		delete(s.relations, sourceID)
	}
}

func (s *Service) deleteFriendProfileLocked(playerID, targetPlayerID string) {
	targets := s.friendProfiles[playerID]
	if len(targets) == 0 {
		return
	}
	delete(targets, targetPlayerID)
	if len(targets) == 0 {
		delete(s.friendProfiles, playerID)
	}
}

func (s *Service) isFriendLocked(playerID, targetPlayerID string) bool {
	return s.relations[playerID][targetPlayerID] == RelationFriendly &&
		s.relations[targetPlayerID][playerID] == RelationFriendly
}

func (s *Service) expireInviteLocked(invite *PartyInvite, now time.Time) bool {
	if invite == nil || invite.Status != PartyInviteStatusPending {
		return false
	}
	expiredAt := s.inviteExpiredAtLocked(invite)
	if expiredAt.IsZero() || (!expiredAt.Before(now) && !expiredAt.Equal(now)) {
		return false
	}
	invite.Status = PartyInviteStatusExpired
	invite.UpdatedAt = now
	if invite.ExpiresAt.IsZero() {
		invite.ExpiresAt = now
	}
	return true
}

func (s *Service) inviteExpiredAtLocked(invite *PartyInvite) time.Time {
	if invite == nil {
		return time.Time{}
	}
	if !invite.ExpiresAt.IsZero() {
		return invite.ExpiresAt
	}
	if s.inviteTTL <= 0 {
		return time.Time{}
	}
	return invite.CreatedAt.Add(s.inviteTTL)
}

func (s *Service) addMemberLocked(partyID, playerID string) error {
	party := s.parties[partyID]
	if party == nil {
		return ErrPartyNotFound
	}
	if slices.Contains(party.Members, playerID) {
		return nil
	}
	party.Members = append(party.Members, playerID)
	s.partyByPlayer[playerID] = partyID
	return nil
}

func (s *Service) removeMemberLocked(partyID, playerID string) error {
	party := s.parties[partyID]
	if party == nil {
		return ErrPartyNotFound
	}
	index := slices.Index(party.Members, playerID)
	if index < 0 {
		return nil
	}
	party.Members = append(party.Members[:index], party.Members[index+1:]...)
	delete(s.partyByPlayer, playerID)
	if len(party.Members) == 0 {
		delete(s.parties, partyID)
		return s.saveLocked()
	}
	if party.LeaderID == playerID {
		party.LeaderID = party.Members[0]
	}
	return s.saveLocked()
}

func (s *Service) ensureLoadedLocked() error {
	if s.loaded {
		return nil
	}
	if s.repo == nil {
		s.loaded = true
		return nil
	}

	snapshot, err := s.repo.Snapshot()
	if err != nil {
		return err
	}
	s.parties = map[string]*Party{}
	s.partyInvites = map[string]*PartyInvite{}
	s.partyApplications = map[string]*PartyApplication{}
	s.friendRequests = map[string]*FriendRequest{}
	s.friendProfiles = map[string]map[string]FriendProfile{}
	for _, party := range snapshot.Parties {
		clone := cloneParty(party)
		s.parties[clone.ID] = &clone
	}
	for _, invite := range snapshot.PartyInvites {
		clone := clonePartyInvite(invite)
		s.partyInvites[clone.ID] = &clone
	}
	for _, application := range snapshot.PartyApplications {
		clone := clonePartyApplication(application)
		s.partyApplications[clone.ID] = &clone
	}
	for _, request := range snapshot.FriendRequests {
		clone := cloneFriendRequest(request)
		s.friendRequests[clone.ID] = &clone
	}
	s.partyByPlayer = cloneStringMap(snapshot.PartyByPlayer)
	s.relations = cloneRelations(snapshot.Relations)
	s.friendProfiles = cloneFriendProfiles(snapshot.FriendProfiles)
	s.blacklists = cloneBlacklists(snapshot.Blacklists)
	s.nextPartyID.Store(maxNumericSuffix(snapshot.Parties, func(party Party) string { return party.ID }, "party-"))
	s.nextInviteID.Store(maxNumericSuffix(snapshot.PartyInvites, func(invite PartyInvite) string { return invite.ID }, "party-invite-"))
	s.nextApplicationID.Store(maxNumericSuffix(snapshot.PartyApplications, func(application PartyApplication) string { return application.ID }, "party-application-"))
	s.nextFriendReqID.Store(maxNumericSuffix(snapshot.FriendRequests, func(request FriendRequest) string { return request.ID }, "friend-request-"))
	s.loaded = true
	return nil
}

func (s *Service) saveLocked() error {
	if s.repo == nil {
		return nil
	}

	parties := make([]Party, 0, len(s.parties))
	for _, party := range s.parties {
		if party == nil {
			continue
		}
		parties = append(parties, cloneParty(*party))
	}
	return s.repo.SaveSnapshot(RepositorySnapshot{
		Parties:           parties,
		PartyByPlayer:     cloneStringMap(s.partyByPlayer),
		Relations:         cloneRelations(s.relations),
		PartyInvites:      clonePartyInvites(s.partyInvites),
		PartyApplications: clonePartyApplications(s.partyApplications),
		FriendRequests:    cloneFriendRequests(s.friendRequests),
		FriendProfiles:    cloneFriendProfilesSnapshot(s.friendProfiles),
		Blacklists:        cloneBlacklistsSnapshot(s.blacklists),
	})
}

func clonePartyInvites(in map[string]*PartyInvite) []PartyInvite {
	out := make([]PartyInvite, 0, len(in))
	for _, invite := range in {
		if invite == nil {
			continue
		}
		out = append(out, clonePartyInvite(*invite))
	}
	slices.SortFunc(out, func(left, right PartyInvite) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return out
}

func clonePartyApplications(in map[string]*PartyApplication) []PartyApplication {
	out := make([]PartyApplication, 0, len(in))
	for _, application := range in {
		if application == nil {
			continue
		}
		out = append(out, clonePartyApplication(*application))
	}
	slices.SortFunc(out, func(left, right PartyApplication) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return out
}

func cloneFriendRequests(in map[string]*FriendRequest) []FriendRequest {
	out := make([]FriendRequest, 0, len(in))
	for _, request := range in {
		if request == nil {
			continue
		}
		out = append(out, cloneFriendRequest(*request))
	}
	slices.SortFunc(out, func(left, right FriendRequest) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return out
}

func cloneFriendProfiles(in map[string][]FriendProfile) map[string]map[string]FriendProfile {
	out := make(map[string]map[string]FriendProfile, len(in))
	for playerID, profiles := range in {
		clonedProfiles := make(map[string]FriendProfile, len(profiles))
		for _, profile := range profiles {
			if profile.PlayerID == "" {
				continue
			}
			clonedProfiles[profile.PlayerID] = cloneFriendProfile(profile)
		}
		out[playerID] = clonedProfiles
	}
	return out
}

func cloneFriendProfilesSnapshot(in map[string]map[string]FriendProfile) map[string][]FriendProfile {
	out := make(map[string][]FriendProfile, len(in))
	for playerID, targets := range in {
		profiles := make([]FriendProfile, 0, len(targets))
		for _, profile := range targets {
			profiles = append(profiles, cloneFriendProfile(profile))
		}
		slices.SortFunc(profiles, func(left, right FriendProfile) int {
			return strings.Compare(left.PlayerID, right.PlayerID)
		})
		out[playerID] = profiles
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func maxNumericSuffix[T any](items []T, id func(T) string, prefix string) uint64 {
	var maxValue uint64
	for _, item := range items {
		raw := id(item)
		suffix, ok := strings.CutPrefix(raw, prefix)
		if !ok {
			continue
		}
		value, err := strconv.ParseUint(suffix, 10, 64)
		if err != nil || value <= maxValue {
			continue
		}
		maxValue = value
	}
	return maxValue
}

func cloneRelations(in map[string]map[string]RelationKind) map[string]map[string]RelationKind {
	out := make(map[string]map[string]RelationKind, len(in))
	for sourceID, targets := range in {
		clonedTargets := make(map[string]RelationKind, len(targets))
		for targetID, relation := range targets {
			clonedTargets[targetID] = relation
		}
		out[sourceID] = clonedTargets
	}
	return out
}

func cloneBlacklists(in map[string][]string) map[string]map[string]struct{} {
	out := make(map[string]map[string]struct{}, len(in))
	for playerID, targets := range in {
		clonedTargets := make(map[string]struct{}, len(targets))
		for _, targetID := range targets {
			if targetID == "" {
				continue
			}
			clonedTargets[targetID] = struct{}{}
		}
		out[playerID] = clonedTargets
	}
	return out
}

func cloneBlacklistsSnapshot(in map[string]map[string]struct{}) map[string][]string {
	out := make(map[string][]string, len(in))
	for playerID, targets := range in {
		list := make([]string, 0, len(targets))
		for targetID := range targets {
			list = append(list, targetID)
		}
		slices.Sort(list)
		out[playerID] = list
	}
	return out
}
