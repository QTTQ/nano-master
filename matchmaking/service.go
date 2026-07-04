package matchmaking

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
	// ErrEmptyQueueID 表示匹配队列 ID 不能为空。
	ErrEmptyQueueID = errors.New("queue id is required")
	// ErrEmptyPlayerIDs 表示匹配请求中没有玩家。
	ErrEmptyPlayerIDs = errors.New("at least one player is required")
	// ErrPlayerAlreadyQueued 表示至少一个玩家已经在其他排队票据中。
	ErrPlayerAlreadyQueued = errors.New("player already queued")
	// ErrInvalidMatchProfile 表示匹配配置不合法。
	ErrInvalidMatchProfile = errors.New("invalid match profile")
	// ErrInstanceNotFound 表示副本实例不存在。
	ErrInstanceNotFound = errors.New("instance not found")
)

// InstanceStatus 表示副本实例当前阶段。
type InstanceStatus string

const (
	// InstanceStatusProvisioning 表示实例已分配但尚未完成场景落地。
	InstanceStatusProvisioning InstanceStatus = "provisioning"
	// InstanceStatusActive 表示实例已完成场景创建并可接收入场玩家。
	InstanceStatusActive InstanceStatus = "active"
)

// Ticket 表示一次匹配排队请求。
// 它既可以代表单人，也可以代表预组队伍。
type Ticket struct {
	ID        string    `json:"id"`
	QueueID   string    `json:"queueId"`
	PlayerIDs []string  `json:"playerIds"`
	QueuedAt  time.Time `json:"queuedAt"`
}

// MatchProfile 描述一个队列匹配需要满足的最小条件。
type MatchProfile struct {
	ZoneID          string `json:"zoneId"`
	SceneTemplateID string `json:"sceneTemplateId"`
	MinPlayers      int    `json:"minPlayers"`
	MaxPlayers      int    `json:"maxPlayers"`
}

// Instance 表示一个副本实例的元数据。
// 服务层只负责分配实例身份和成员列表，不负责真实场景生命周期。
type Instance struct {
	ID              string         `json:"id"`
	QueueID         string         `json:"queueId,omitempty"`
	ZoneID          string         `json:"zoneId"`
	SceneTemplateID string         `json:"sceneTemplateId"`
	SceneID         string         `json:"sceneId,omitempty"`
	PlayerIDs       []string       `json:"playerIds"`
	Status          InstanceStatus `json:"status"`
}

// RepositorySnapshot 表示匹配服务当前的最小可恢复快照。
// 它只覆盖队列票据和实例元数据，不包含运行时世界对象或在线连接状态。
type RepositorySnapshot struct {
	Queues    map[string][]Ticket `json:"queues,omitempty"`
	Instances []Instance          `json:"instances,omitempty"`
}

// Service 提供匹配队列和副本元数据的并发安全内存实现。
// 这一层不直接处理玩家迁图和真实场景创建，只负责把“谁应该进入哪个实例”整理出来。
type Service struct {
	mu             sync.RWMutex
	nextTicketID   atomic.Uint64
	nextInstanceID atomic.Uint64
	queues         map[string][]Ticket
	queueGroups    map[string][]string
	tickets        map[string]Ticket
	playerTickets  map[string]string
	instances      map[string]*Instance
}

// New 创建匹配服务。
func New() *Service {
	return &Service{
		queues:        map[string][]Ticket{},
		queueGroups:   map[string][]string{},
		tickets:       map[string]Ticket{},
		playerTickets: map[string]string{},
		instances:     map[string]*Instance{},
	}
}

// SetQueueGroup 为一个主队列配置可共同参与匹配的兼容队列集合。
// 默认会把主队列本身放在最前面，这样主队列自己的排队票据会优先被消费。
func (s *Service) SetQueueGroup(queueID string, compatibleQueueIDs ...string) {
	if queueID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ordered := []string{queueID}
	for _, candidate := range compatibleQueueIDs {
		if candidate == "" || slices.Contains(ordered, candidate) {
			continue
		}
		ordered = append(ordered, candidate)
	}
	s.queueGroups[queueID] = ordered
}

// Enqueue 把单人或队伍加入指定匹配队列。
func (s *Service) Enqueue(queueID string, playerIDs []string) (Ticket, error) {
	if queueID == "" {
		return Ticket{}, ErrEmptyQueueID
	}
	players := uniquePlayers(playerIDs)
	if len(players) == 0 {
		return Ticket{}, ErrEmptyPlayerIDs
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, playerID := range players {
		if _, ok := s.playerTickets[playerID]; ok {
			return Ticket{}, ErrPlayerAlreadyQueued
		}
	}

	ticket := Ticket{
		ID:        fmt.Sprintf("ticket-%d", s.nextTicketID.Add(1)),
		QueueID:   queueID,
		PlayerIDs: players,
		QueuedAt:  time.Now().UTC(),
	}
	s.queues[queueID] = append(s.queues[queueID], ticket)
	s.tickets[ticket.ID] = cloneTicket(ticket)
	for _, playerID := range ticket.PlayerIDs {
		s.playerTickets[playerID] = ticket.ID
	}
	return cloneTicket(ticket), nil
}

// Match 尝试从一个匹配队列中拉起一个副本实例。
// 当前实现保持“整票匹配”，不会把同一张票据拆成多个实例。
func (s *Service) Match(queueID string, profile MatchProfile) (Instance, bool, error) {
	if queueID == "" {
		return Instance{}, false, ErrEmptyQueueID
	}
	if profile.MinPlayers <= 0 || profile.MaxPlayers < profile.MinPlayers || profile.ZoneID == "" || profile.SceneTemplateID == "" {
		return Instance{}, false, ErrInvalidMatchProfile
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	queueIDs := s.queueIDsLocked(queueID)
	matchedTickets := make([]Ticket, 0)
	matchedPlayers := make([]string, 0, profile.MaxPlayers)
	consumedTicketIDs := make(map[string]struct{})
	for _, sourceQueueID := range queueIDs {
		queue := s.queues[sourceQueueID]
		for _, ticket := range queue {
			if len(matchedPlayers)+len(ticket.PlayerIDs) > profile.MaxPlayers {
				break
			}
			matchedTickets = append(matchedTickets, ticket)
			matchedPlayers = append(matchedPlayers, ticket.PlayerIDs...)
			consumedTicketIDs[ticket.ID] = struct{}{}
			if len(matchedPlayers) >= profile.MinPlayers {
				break
			}
		}
		if len(matchedPlayers) >= profile.MinPlayers {
			break
		}
	}
	if len(matchedPlayers) < profile.MinPlayers {
		return Instance{}, false, nil
	}

	instance := s.createInstanceLocked(queueID, profile.ZoneID, profile.SceneTemplateID, matchedPlayers)
	for _, sourceQueueID := range queueIDs {
		queue := s.queues[sourceQueueID]
		kept := make([]Ticket, 0, len(queue))
		for _, ticket := range queue {
			if _, ok := consumedTicketIDs[ticket.ID]; ok {
				continue
			}
			kept = append(kept, ticket)
		}
		s.queues[sourceQueueID] = kept
	}
	for _, ticket := range matchedTickets {
		s.releaseTicketIndicesLocked(ticket)
	}
	return cloneInstance(*instance), true, nil
}

// CreateInstance 为预组队或脚本触发流程直接创建一个副本实例元数据。
func (s *Service) CreateInstance(zoneID, sceneTemplateID string, playerIDs []string) (Instance, error) {
	if zoneID == "" || sceneTemplateID == "" {
		return Instance{}, ErrInvalidMatchProfile
	}
	players := uniquePlayers(playerIDs)
	if len(players) == 0 {
		return Instance{}, ErrEmptyPlayerIDs
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	instance := s.createInstanceLocked("", zoneID, sceneTemplateID, players)
	return cloneInstance(*instance), nil
}

// ActivateInstance 标记一个实例已经拥有真实场景并可接收入场玩家。
func (s *Service) ActivateInstance(instanceID, sceneID string) (Instance, error) {
	if instanceID == "" || sceneID == "" {
		return Instance{}, ErrInstanceNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	instance := s.instances[instanceID]
	if instance == nil {
		return Instance{}, ErrInstanceNotFound
	}
	instance.SceneID = sceneID
	instance.Status = InstanceStatusActive
	return cloneInstance(*instance), nil
}

// Instance 返回指定副本实例的快照。
func (s *Service) Instance(instanceID string) (Instance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	instance := s.instances[instanceID]
	if instance == nil {
		return Instance{}, false
	}
	return cloneInstance(*instance), true
}

// RemoveInstance 删除一个尚未落地或已废弃的实例元数据。
// 它主要用于确认超时这类尚未真正创建场景的回收路径，避免实例索引长期残留。
func (s *Service) RemoveInstance(instanceID string) bool {
	if instanceID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.instances[instanceID]; !ok {
		return false
	}
	delete(s.instances, instanceID)
	return true
}

// ExportSnapshot 导出匹配服务当前快照。
// 业务可以把它交给仓储层落盘，用于重启后恢复排队票据和实例元数据。
func (s *Service) ExportSnapshot() RepositorySnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	queues := make(map[string][]Ticket, len(s.queues))
	for queueID, tickets := range s.queues {
		cloned := make([]Ticket, 0, len(tickets))
		for _, ticket := range tickets {
			cloned = append(cloned, cloneTicket(ticket))
		}
		queues[queueID] = cloned
	}
	instances := make([]Instance, 0, len(s.instances))
	for _, instance := range s.instances {
		if instance == nil {
			continue
		}
		instances = append(instances, cloneInstance(*instance))
	}
	slices.SortFunc(instances, func(a, b Instance) int {
		return strings.Compare(a.ID, b.ID)
	})
	return RepositorySnapshot{
		Queues:    queues,
		Instances: instances,
	}
}

// ImportSnapshot 用一份已保存的快照覆盖当前内存状态。
// 该入口主要服务于运行时启动恢复，默认假定调用方已经决定以快照内容作为当前权威来源。
func (s *Service) ImportSnapshot(snapshot RepositorySnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.queues = map[string][]Ticket{}
	s.queueGroups = map[string][]string{}
	s.tickets = map[string]Ticket{}
	s.playerTickets = map[string]string{}
	s.instances = map[string]*Instance{}
	s.nextTicketID.Store(0)
	s.nextInstanceID.Store(0)

	var maxTicketID uint64
	for queueID, tickets := range snapshot.Queues {
		cloned := make([]Ticket, 0, len(tickets))
		for _, ticket := range tickets {
			clonedTicket := cloneTicket(ticket)
			cloned = append(cloned, clonedTicket)
			s.tickets[clonedTicket.ID] = cloneTicket(clonedTicket)
			for _, playerID := range clonedTicket.PlayerIDs {
				s.playerTickets[playerID] = clonedTicket.ID
			}
			maxTicketID = max(maxTicketID, parseAutoID(clonedTicket.ID, "ticket-"))
		}
		s.queues[queueID] = cloned
	}
	var maxInstanceID uint64
	for _, instance := range snapshot.Instances {
		clonedInstance := cloneInstance(instance)
		s.instances[clonedInstance.ID] = &clonedInstance
		maxInstanceID = max(maxInstanceID, parseAutoID(clonedInstance.ID, "instance-"))
	}
	s.nextTicketID.Store(maxTicketID)
	s.nextInstanceID.Store(maxInstanceID)
	return nil
}

// TicketOfPlayer 返回一个玩家当前所在的排队票据快照。
// 这让上层可以直接查询“这个玩家现在排在哪个队列”，避免业务自己扫描全部队列。
func (s *Service) TicketOfPlayer(playerID string) (Ticket, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ticketID, ok := s.playerTickets[playerID]
	if !ok {
		return Ticket{}, false
	}
	ticket, ok := s.tickets[ticketID]
	if !ok {
		return Ticket{}, false
	}
	return cloneTicket(ticket), true
}

// CancelByPlayer 按玩家取消当前排队票据。
// MMO 里用户通常只知道“取消我的排队”，因此这里直接按玩家定位整张票据并整体移出队列。
func (s *Service) CancelByPlayer(playerID string) (Ticket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ticketID, ok := s.playerTickets[playerID]
	if !ok {
		return Ticket{}, false
	}
	ticket, ok := s.tickets[ticketID]
	if !ok {
		return Ticket{}, false
	}

	queue := s.queues[ticket.QueueID]
	filtered := make([]Ticket, 0, len(queue))
	for _, current := range queue {
		if current.ID == ticket.ID {
			continue
		}
		filtered = append(filtered, current)
	}
	if len(filtered) == 0 {
		delete(s.queues, ticket.QueueID)
	} else {
		s.queues[ticket.QueueID] = filtered
	}
	s.releaseTicketIndicesLocked(ticket)
	return cloneTicket(ticket), true
}

// ExpireTickets 清理已经等待超时的排队票据，并返回被移除的票据快照。
// 该入口不自带定时器，目的是让运行时或业务方按自己的 Tick / 定时任务模型显式推进超时清理。
func (s *Service) ExpireTickets(now time.Time, timeout time.Duration) []Ticket {
	if timeout <= 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	expired := make([]Ticket, 0)
	for queueID, queue := range s.queues {
		kept := make([]Ticket, 0, len(queue))
		for _, ticket := range queue {
			if now.Sub(ticket.QueuedAt) >= timeout {
				expired = append(expired, cloneTicket(ticket))
				s.releaseTicketIndicesLocked(ticket)
				continue
			}
			kept = append(kept, ticket)
		}
		if len(kept) == 0 {
			delete(s.queues, queueID)
			continue
		}
		s.queues[queueID] = kept
	}
	return expired
}

func (s *Service) createInstanceLocked(queueID, zoneID, sceneTemplateID string, playerIDs []string) *Instance {
	instance := &Instance{
		ID:              fmt.Sprintf("instance-%d", s.nextInstanceID.Add(1)),
		QueueID:         queueID,
		ZoneID:          zoneID,
		SceneTemplateID: sceneTemplateID,
		PlayerIDs:       append([]string(nil), playerIDs...),
		Status:          InstanceStatusProvisioning,
	}
	s.instances[instance.ID] = instance
	return instance
}

func (s *Service) queueIDsLocked(queueID string) []string {
	group := s.queueGroups[queueID]
	if len(group) == 0 {
		return []string{queueID}
	}
	return append([]string(nil), group...)
}

func (s *Service) releaseTicketIndicesLocked(ticket Ticket) {
	delete(s.tickets, ticket.ID)
	for _, playerID := range ticket.PlayerIDs {
		delete(s.playerTickets, playerID)
	}
}

func uniquePlayers(playerIDs []string) []string {
	players := make([]string, 0, len(playerIDs))
	for _, playerID := range playerIDs {
		if playerID == "" || slices.Contains(players, playerID) {
			continue
		}
		players = append(players, playerID)
	}
	return players
}

func cloneTicket(ticket Ticket) Ticket {
	ticket.PlayerIDs = append([]string(nil), ticket.PlayerIDs...)
	return ticket
}

func cloneInstance(instance Instance) Instance {
	instance.PlayerIDs = append([]string(nil), instance.PlayerIDs...)
	return instance
}

func parseAutoID(id, prefix string) uint64 {
	if !strings.HasPrefix(id, prefix) {
		return 0
	}
	value, err := strconv.ParseUint(strings.TrimPrefix(id, prefix), 10, 64)
	if err != nil {
		return 0
	}
	return value
}

func max(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
