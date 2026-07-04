package guild

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrEmptyPlayerID 表示玩家 ID 不能为空。
	ErrEmptyPlayerID = errors.New("player id is required")
	// ErrEmptyGuildName 表示公会名称不能为空。
	ErrEmptyGuildName = errors.New("guild name is required")
	// ErrGuildNotFound 表示公会不存在。
	ErrGuildNotFound = errors.New("guild not found")
	// ErrInvalidRole 表示公会职位不合法。
	ErrInvalidRole = errors.New("invalid guild role")
	// ErrGuildPermissionDenied 表示当前成员没有执行该操作的基础权限。
	ErrGuildPermissionDenied = errors.New("guild permission denied")
	// ErrGuildPlayerAlreadyInGuild 表示目标玩家已经加入某个公会。
	ErrGuildPlayerAlreadyInGuild = errors.New("player is already in a guild")
	// ErrGuildApplicationNotFound 表示指定公会申请不存在。
	ErrGuildApplicationNotFound = errors.New("guild application not found")
	// ErrGuildApplicationNotPending 表示指定公会申请已经不是待审批状态。
	ErrGuildApplicationNotPending = errors.New("guild application is not pending")
)

// Role 表示公会成员的基础职位。
type Role string

const (
	// RoleLeader 表示会长。
	RoleLeader Role = "leader"
	// RoleOfficer 表示官员。
	RoleOfficer Role = "officer"
	// RoleMember 表示普通成员。
	RoleMember Role = "member"
)

// Member 表示公会内的一个成员条目。
type Member struct {
	PlayerID string `json:"playerId"`
	Role     Role   `json:"role"`
}

// MemberQuery 表示一次公会成员清单查询的轻量过滤条件。
type MemberQuery struct {
	Role Role `json:"role,omitempty"`
}

// ApplicationStatus 表示一条公会入会申请当前所处的状态。
type ApplicationStatus string

const (
	// ApplicationStatusPending 表示申请仍在等待审批。
	ApplicationStatusPending ApplicationStatus = "pending"
	// ApplicationStatusApproved 表示申请已经通过并完成入会。
	ApplicationStatusApproved ApplicationStatus = "approved"
	// ApplicationStatusRejected 表示申请已被拒绝。
	ApplicationStatusRejected ApplicationStatus = "rejected"
)

// Application 表示一条待审批的公会入会申请。
// 该模型保持轻量，只记录入会审批所必需的信息，便于后续再挂接更复杂的通知或审计。
type Application struct {
	ID          string            `json:"id"`
	GuildID     string            `json:"guildId"`
	ApplicantID string            `json:"applicantId"`
	Status      ApplicationStatus `json:"status"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// Guild 表示一个最小公会模型。
type Guild struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Members []Member `json:"members"`
}

// LogAction 表示公会日志中的动作类型。
type LogAction string

const (
	// LogActionCreated 表示公会创建完成。
	LogActionCreated LogAction = "created"
	// LogActionMemberJoined 表示成员加入公会。
	LogActionMemberJoined LogAction = "member_joined"
	// LogActionMemberRemoved 表示成员被移出或离开公会。
	LogActionMemberRemoved LogAction = "member_removed"
	// LogActionRoleChanged 表示成员职位被调整。
	LogActionRoleChanged LogAction = "role_changed"
)

// LogEntry 表示一条公会基础日志。
// 这里先聚焦成员与职位的核心动作，方便后台、GM 和基础审计直接复用。
type LogEntry struct {
	GuildID        string    `json:"guildId"`
	Action         LogAction `json:"action"`
	ActorPlayerID  string    `json:"actorPlayerId,omitempty"`
	TargetPlayerID string    `json:"targetPlayerId,omitempty"`
	TargetRole     Role      `json:"targetRole,omitempty"`
	OccurredAt     time.Time `json:"occurredAt"`
}

// Service 提供公会的通用内存实现。
// 当前版本覆盖成员、职位、轻量申请流和基础权限校验，但不处理复杂权限矩阵和资金系统。
type Service struct {
	mu            sync.RWMutex
	nextGuildID   atomic.Uint64
	nextApplyID   atomic.Uint64
	guilds        map[string]*Guild
	guildByPlayer map[string]string
	applications  map[string]*Application
	logs          map[string][]LogEntry
}

// New 创建公会服务。
func New() *Service {
	return &Service{
		guilds:        map[string]*Guild{},
		guildByPlayer: map[string]string{},
		applications:  map[string]*Application{},
		logs:          map[string][]LogEntry{},
	}
}

// Create 创建一个基础公会。
func (s *Service) Create(name, leaderID string, memberIDs ...string) (Guild, error) {
	if name == "" {
		return Guild{}, ErrEmptyGuildName
	}
	if leaderID == "" {
		return Guild{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	g := &Guild{
		ID:   fmt.Sprintf("guild-%d", s.nextGuildID.Add(1)),
		Name: name,
		Members: []Member{
			{PlayerID: leaderID, Role: RoleLeader},
		},
	}
	for _, memberID := range memberIDs {
		if memberID == "" || containsMember(g.Members, memberID) {
			continue
		}
		g.Members = append(g.Members, Member{
			PlayerID: memberID,
			Role:     RoleMember,
		})
	}
	s.guilds[g.ID] = g
	for _, member := range g.Members {
		s.guildByPlayer[member.PlayerID] = g.ID
	}
	s.appendLogLocked(g.ID, LogEntry{
		GuildID:       g.ID,
		Action:        LogActionCreated,
		ActorPlayerID: leaderID,
		OccurredAt:    time.Now(),
	})
	return cloneGuild(*g), nil
}

// Guild 返回指定公会快照。
func (s *Service) Guild(guildID string) (Guild, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	g := s.guilds[guildID]
	if g == nil {
		return Guild{}, false
	}
	return cloneGuild(*g), true
}

// GuildOfPlayer 返回指定玩家当前所在公会的快照。
// 这个入口适合关系裁定、聊天路由和基础排障直接按玩家反查公会归属。
func (s *Service) GuildOfPlayer(playerID string) (Guild, bool) {
	if playerID == "" {
		return Guild{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	guildID := s.guildByPlayer[playerID]
	if guildID == "" {
		return Guild{}, false
	}
	g := s.guilds[guildID]
	if g == nil {
		return Guild{}, false
	}
	return cloneGuild(*g), true
}

// AddMember 把一个成员加入公会。
func (s *Service) AddMember(guildID, playerID string) error {
	if playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.guilds[guildID]
	if g == nil {
		return ErrGuildNotFound
	}
	if err := s.addMemberLocked(guildID, playerID); err != nil {
		return err
	}
	return nil
}

// ListMembers 返回按条件过滤后的成员清单。
// 该视图保持稳定顺序，便于成员面板和后台工具直接展示。
func (s *Service) ListMembers(guildID string, query MemberQuery) []Member {
	s.mu.RLock()
	defer s.mu.RUnlock()

	g := s.guilds[guildID]
	if g == nil {
		return nil
	}
	members := make([]Member, 0, len(g.Members))
	for _, member := range g.Members {
		if query.Role != "" && member.Role != query.Role {
			continue
		}
		members = append(members, member)
	}
	return members
}

// Apply 提交一条待审批的公会入会申请。
func (s *Service) Apply(guildID, applicantID string) (Application, error) {
	if applicantID == "" {
		return Application{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.guilds[guildID] == nil {
		return Application{}, ErrGuildNotFound
	}
	if s.guildByPlayer[applicantID] != "" {
		return Application{}, ErrGuildPlayerAlreadyInGuild
	}
	now := time.Now()
	application := &Application{
		ID:          fmt.Sprintf("guild-application-%d", s.nextApplyID.Add(1)),
		GuildID:     guildID,
		ApplicantID: applicantID,
		Status:      ApplicationStatusPending,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.applications[application.ID] = application
	return cloneApplication(*application), nil
}

// PendingApplications 返回指定公会当前仍待审批的申请列表。
func (s *Service) PendingApplications(guildID string) []Application {
	if guildID == "" {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	applications := make([]Application, 0)
	for _, application := range s.applications {
		if application == nil || application.GuildID != guildID || application.Status != ApplicationStatusPending {
			continue
		}
		applications = append(applications, cloneApplication(*application))
	}
	slices.SortFunc(applications, func(left, right Application) int {
		return left.CreatedAt.Compare(right.CreatedAt)
	})
	return applications
}

// ApproveApplication 审批通过一条待处理的入会申请。
// 基础权限规则采用轻量模型：会长和官员可审批，普通成员不可审批。
func (s *Service) ApproveApplication(applicationID, actorID string) (Guild, error) {
	if actorID == "" {
		return Guild{}, ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	application := s.applications[applicationID]
	if application == nil {
		return Guild{}, ErrGuildApplicationNotFound
	}
	if application.Status != ApplicationStatusPending {
		return Guild{}, ErrGuildApplicationNotPending
	}
	if !s.canManageApplicationsLocked(application.GuildID, actorID) {
		return Guild{}, ErrGuildPermissionDenied
	}
	if err := s.addMemberLocked(application.GuildID, application.ApplicantID); err != nil {
		return Guild{}, err
	}
	application.Status = ApplicationStatusApproved
	application.UpdatedAt = time.Now()
	g := s.guilds[application.GuildID]
	if g == nil {
		return Guild{}, ErrGuildNotFound
	}
	return cloneGuild(*g), nil
}

// RejectApplication 拒绝一条待处理的入会申请。
func (s *Service) RejectApplication(applicationID, actorID string) error {
	if actorID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	application := s.applications[applicationID]
	if application == nil {
		return ErrGuildApplicationNotFound
	}
	if application.Status != ApplicationStatusPending {
		return ErrGuildApplicationNotPending
	}
	if !s.canManageApplicationsLocked(application.GuildID, actorID) {
		return ErrGuildPermissionDenied
	}
	application.Status = ApplicationStatusRejected
	application.UpdatedAt = time.Now()
	return nil
}

// RemoveMember 把一个成员移出公会。
func (s *Service) RemoveMember(guildID, playerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.guilds[guildID]
	if g == nil {
		return ErrGuildNotFound
	}
	index := slices.IndexFunc(g.Members, func(member Member) bool {
		return member.PlayerID == playerID
	})
	if index < 0 {
		return nil
	}
	removed := g.Members[index]
	g.Members = append(g.Members[:index], g.Members[index+1:]...)
	delete(s.guildByPlayer, playerID)
	s.appendLogLocked(guildID, LogEntry{
		GuildID:        guildID,
		Action:         LogActionMemberRemoved,
		TargetPlayerID: removed.PlayerID,
		TargetRole:     removed.Role,
		OccurredAt:     time.Now(),
	})
	if len(g.Members) == 0 {
		delete(s.guilds, guildID)
		return nil
	}
	if !containsRole(g.Members, RoleLeader) {
		g.Members[0].Role = RoleLeader
	}
	return nil
}

// SetRole 设置一个成员的公会职位。
func (s *Service) SetRole(guildID, playerID string, role Role) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.setRoleLocked(guildID, playerID, role)
}

// SetRoleByActor 以“操作者 + 目标成员”的形式设置公会职位。
// 这里先实现最基础的权限规则：只有会长可以调整成员职位，避免业务层重复写会长校验。
func (s *Service) SetRoleByActor(guildID, actorID, playerID string, role Role) error {
	if actorID == "" || playerID == "" {
		return ErrEmptyPlayerID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.isLeaderLocked(guildID, actorID) {
		return ErrGuildPermissionDenied
	}
	return s.setRoleByActorLocked(guildID, actorID, playerID, role)
}

// Logs 返回指定公会的最新日志。
// 日志结果按“最新优先”输出，方便后台工具直接查看最近成员变更。
func (s *Service) Logs(guildID string, limit int) []LogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries := s.logs[guildID]
	if len(entries) == 0 {
		return nil
	}
	size := len(entries)
	if limit > 0 && limit < size {
		size = limit
	}
	out := make([]LogEntry, 0, size)
	for index := len(entries) - 1; index >= 0 && len(out) < size; index-- {
		out = append(out, entries[index])
	}
	return out
}

func (s *Service) addMemberLocked(guildID, playerID string) error {
	g := s.guilds[guildID]
	if g == nil {
		return ErrGuildNotFound
	}
	if containsMember(g.Members, playerID) {
		return nil
	}
	if s.guildByPlayer[playerID] != "" {
		return ErrGuildPlayerAlreadyInGuild
	}
	g.Members = append(g.Members, Member{
		PlayerID: playerID,
		Role:     RoleMember,
	})
	s.guildByPlayer[playerID] = guildID
	s.appendLogLocked(guildID, LogEntry{
		GuildID:        guildID,
		Action:         LogActionMemberJoined,
		TargetPlayerID: playerID,
		TargetRole:     RoleMember,
		OccurredAt:     time.Now(),
	})
	return nil
}

func (s *Service) setRoleLocked(guildID, playerID string, role Role) error {
	if role != RoleLeader && role != RoleOfficer && role != RoleMember {
		return ErrInvalidRole
	}
	g := s.guilds[guildID]
	if g == nil {
		return ErrGuildNotFound
	}
	for i := range g.Members {
		if g.Members[i].PlayerID != playerID {
			continue
		}
		if role == RoleLeader {
			for j := range g.Members {
				if g.Members[j].Role == RoleLeader {
					g.Members[j].Role = RoleOfficer
				}
			}
		}
		g.Members[i].Role = role
		s.appendLogLocked(guildID, LogEntry{
			GuildID:        guildID,
			Action:         LogActionRoleChanged,
			TargetPlayerID: playerID,
			TargetRole:     role,
			OccurredAt:     time.Now(),
		})
		return nil
	}
	return nil
}

func (s *Service) setRoleByActorLocked(guildID, actorID, playerID string, role Role) error {
	if err := s.setRoleLocked(guildID, playerID, role); err != nil {
		return err
	}
	entries := s.logs[guildID]
	if len(entries) == 0 {
		return nil
	}
	entries[len(entries)-1].ActorPlayerID = actorID
	s.logs[guildID] = entries
	return nil
}

func (s *Service) canManageApplicationsLocked(guildID, actorID string) bool {
	role, ok := s.roleOfLocked(guildID, actorID)
	if !ok {
		return false
	}
	return role == RoleLeader || role == RoleOfficer
}

func (s *Service) isLeaderLocked(guildID, actorID string) bool {
	role, ok := s.roleOfLocked(guildID, actorID)
	return ok && role == RoleLeader
}

func (s *Service) roleOfLocked(guildID, playerID string) (Role, bool) {
	g := s.guilds[guildID]
	if g == nil {
		return "", false
	}
	for _, member := range g.Members {
		if member.PlayerID == playerID {
			return member.Role, true
		}
	}
	return "", false
}

func containsMember(members []Member, playerID string) bool {
	for _, member := range members {
		if member.PlayerID == playerID {
			return true
		}
	}
	return false
}

func containsRole(members []Member, role Role) bool {
	for _, member := range members {
		if member.Role == role {
			return true
		}
	}
	return false
}

func cloneGuild(g Guild) Guild {
	g.Members = append([]Member(nil), g.Members...)
	return g
}

func cloneApplication(application Application) Application {
	return application
}

func (s *Service) appendLogLocked(guildID string, entry LogEntry) {
	s.logs[guildID] = append(s.logs[guildID], entry)
}
