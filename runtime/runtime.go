package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/achievements"
	"github.com/QTTQ/nano-master/auction"
	"github.com/QTTQ/nano-master/auth"
	"github.com/QTTQ/nano-master/broadcast"
	"github.com/QTTQ/nano-master/buffs"
	"github.com/QTTQ/nano-master/chat"
	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/economy"
	"github.com/QTTQ/nano-master/equipment"
	"github.com/QTTQ/nano-master/gateway"
	"github.com/QTTQ/nano-master/gm"
	"github.com/QTTQ/nano-master/guild"
	"github.com/QTTQ/nano-master/instances"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/loot"
	"github.com/QTTQ/nano-master/mail"
	"github.com/QTTQ/nano-master/matchmaking"
	"github.com/QTTQ/nano-master/player"
	"github.com/QTTQ/nano-master/quests"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/social"
	"github.com/QTTQ/nano-master/stats"
	"github.com/QTTQ/nano-master/trade"
	"github.com/QTTQ/nano-master/warehouse"
	"github.com/QTTQ/nano-master/world"
)

var (
	// ErrSkillNotReady 表示技能当前还在冷却中。
	ErrSkillNotReady = errors.New("skill is on cooldown")
	// ErrSkillCastInProgress 表示当前已有尚未完成的施法流程。
	ErrSkillCastInProgress = errors.New("skill cast is in progress")
	// ErrSkillManaNotEnough 表示当前法力不足以释放技能。
	ErrSkillManaNotEnough = errors.New("skill mana is not enough")
	// ErrSkillTargetNotAllowed 表示技能目标不满足服务器裁定条件。
	ErrSkillTargetNotAllowed = errors.New("skill target is not allowed")
	// ErrActionBlockedByControl 表示当前动作被控制效果阻断。
	ErrActionBlockedByControl = errors.New("action blocked by control")
	// ErrActionBlockedBySafeReviveLock 表示当前动作被安全区复活后的短暂行动锁阻断。
	ErrActionBlockedBySafeReviveLock = errors.New("action blocked by safe revive action lock")
	// ErrReviveNotReady 表示当前还未到允许复活的时间点。
	ErrReviveNotReady = errors.New("revive is on cooldown")
	// ErrInstanceReturnSceneRequired 表示关闭实例房间时必须指定回退场景。
	ErrInstanceReturnSceneRequired = errors.New("instance return scene is required")
)

// Runtime 是 MMO 服务端的核心运行时。
// 它负责管理网关、世界状态和场景事件分发。
type Runtime struct {
	mu                             sync.Mutex
	gateway                        *gateway.Gateway
	world                          *world.World
	inventory                      *inventory.Service
	mail                           *mail.Service
	equipment                      *equipment.Service
	warehouse                      *warehouse.Service
	broadcast                      *broadcast.Service
	chat                           *chat.Service
	social                         *social.Service
	stats                          *stats.Service
	skills                         *skills.Service
	buffs                          *buffs.Service
	quests                         *quests.Service
	achievements                   *achievements.Service
	economy                        *economy.Service
	loot                           *loot.Service
	trade                          *trade.Service
	auction                        *auction.Service
	guild                          *guild.Service
	gm                             *gm.Service
	matchmaking                    *matchmaking.Service
	instances                      *instances.Service
	instanceEncounterScriptMu      sync.RWMutex
	instanceEncounterScripts       map[string]InstanceEncounterScript
	instanceLootContextEnricher    InstanceLootContextEnricher
	playerSnapshots                PlayerSnapshotRepository
	matchmakingRepository          MatchmakingRepository
	authenticator                  auth.Authenticator
	conflictPolicy                 ConflictPolicy
	logger                         Logger
	metrics                        *Metrics
	auditSink                      AuditSink
	heartbeatTimeout               time.Duration
	heartbeatInterval              time.Duration
	matchmakingQueueTimeout        time.Duration
	matchmakingInterval            time.Duration
	matchConfirmationTimeout       time.Duration
	matchTimeoutRequeueEnabled     bool
	matchTimeoutRequeueQueueID     string
	matchRejectRequeueEnabled      bool
	matchRejectRequeueQueueID      string
	done                           chan struct{}
	started                        bool
	stopped                        bool
	stopOnce                       sync.Once
	scenePumps                     sync.Map
	sceneNavigationDrivers         sync.Map
	sceneBuffDrivers               sync.Map
	sceneSwarmCombatDrivers        sync.Map
	sceneCancels                   sync.Map
	heartbeats                     sync.Map
	moveTaskMu                     sync.Mutex
	moveTasks                      map[string]moveTask
	nextMoveTaskID                 uint64
	pendingMatchConfirmMu          sync.Mutex
	pendingMatchConfirmations      map[string]*pendingMatchConfirmation
	syncCursorMu                   sync.Mutex
	stateSyncCursors               map[string]StateSyncCursor
	stateSyncDecisionMu            sync.Mutex
	lastStateSyncDecisions         map[string]StateSyncDecisionSnapshot
	stateSyncDecisionHistories     map[string][]StateSyncDecisionSnapshot
	stateSyncDecisionHistorySize   int
	stateSyncHealthTrendMu         sync.Mutex
	stateSyncHealthTrendWindows    map[string][]StateSyncHealthSnapshot
	stateSyncHealthTrendWindowSize int
	sceneSyncConfigMu              sync.RWMutex
	sceneSyncConfig                SceneSyncConfig
	sceneSyncCollectors            sync.Map
	sceneReplayMu                  sync.Mutex
	sceneReplayWindows             map[string]sceneReplayWindow
	castMu                         sync.Mutex
	activeSkillCasts               map[string]*activeSkillCast
	combatStateMu                  sync.Mutex
	lastCombatTransitions          map[string]CombatStateTransition
	reviveDestinationMu            sync.RWMutex
	reviveDestinations             map[string]ReviveDestination
	sceneReviveDestinations        map[string]ReviveDestination
	instanceResetPlacementMu       sync.RWMutex
	sceneInstanceResetPlacements   map[string]InstanceResetPlayerPlacementPolicy
	reviveCooldownMu               sync.Mutex
	reviveCooldownUntil            map[string]time.Time
	reviveCooldownDuration         time.Duration
	reviveProtectionMu             sync.Mutex
	reviveProtectionUntil          map[string]time.Time
	reviveProtectionTimers         map[string]*time.Timer
	reviveProtectionDuration       time.Duration
	safeReviveActionLockMu         sync.Mutex
	safeReviveActionLockUntil      map[string]time.Time
	safeReviveActionLockTimers     map[string]*time.Timer
	safeReviveActionLockDuration   time.Duration
	pendingReviveKinds             map[string]ReviveDestinationKind
	sceneLootMu                    sync.RWMutex
	sceneLootDrops                 map[string]loot.SceneDrop
	sceneLootRecovery              SceneLootRecoveryHandler
	sceneLootSeq                   uint64
	instanceSceneBlueprints        instanceSceneBlueprintStore
	playerSnapshotVersions         sync.Map
	asyncSnapshotSaveQueue         *asyncSnapshotSaveQueue
	snapshotSaveCoordinator        PlayerSnapshotSaveCoordinator
	compensationTasks              CompensationTaskStore
	tradeArchives                  TradeArchiveRepository
	closedAuctionListings          ClosedAuctionListingRepository
	combatFormulaModifiers         []CombatFormulaModifier
	combatFormulaProfiles          CombatFormulaProfiles
	combatContextProfiles          map[string]CombatFormulaProfile
	sceneCombatProfiles            map[string]CombatFormulaProfile
	sceneCombatContexts            map[string]string
	sceneRootCtx                   context.Context
	sceneRootCancel                context.CancelFunc
}

type outboundEvent struct {
	Type    string      `json:"type"`
	Route   string      `json:"route,omitempty"`
	Payload interface{} `json:"payload"`
}

// InstanceLootContextEnricher 用于在实例默认掉落上下文之上追加业务语义。
// 它适合集中注入首通、额外抽取次数或特殊分配规则，避免业务层每次结算都手工拼装 loot.Context。
type InstanceLootContextEnricher func(instance matchmaking.Instance, progress instances.Progress) loot.Context

// Repositories 汇总运行时内建业务服务的仓储注入点。
// 所有字段都允许为空：为空时对应服务保持内存实现；需要持久化的业务在构造运行时时显式传入。
type Repositories struct {
	Inventory    inventory.Repository
	Mail         mail.Repository
	Equipment    equipment.Repository
	Warehouse    warehouse.Repository
	Social       social.Repository
	Stats        stats.Repository
	Skills       skills.Repository
	Buffs        buffs.Repository
	Quests       quests.Repository
	Achievements achievements.Repository
	Economy      economy.Repository
}

// New 创建一个全部使用内存实现的运行时实例。
func New() *Runtime {
	return NewWithRepositories(Repositories{})
}

// NewWithRepositories 按显式注入的业务服务仓储创建运行时。
// 运行时不会在这里做“仓储缺失就静默降级”的推断：传入什么仓储就装配什么实现，
// 未传仓储的服务使用默认内存实现。装备与仓库的仓储需要同时满足背包搬运的一致性语义。
func NewWithRepositories(repos Repositories) *Runtime {
	r := &Runtime{
		gateway: gateway.New(),
		world:   world.NewWorld(),
		metrics: NewMetrics(),
	}
	r.inventory = inventory.NewWithRepository(repos.Inventory)
	r.mail = mail.NewWithRepository(r.inventory, runtimeNotifier{runtime: r}, repos.Mail)
	r.equipment = equipment.NewWithRepository(r.inventory, repos.Equipment)
	r.warehouse = warehouse.NewWithRepository(r.inventory, repos.Warehouse)
	r.broadcast = broadcast.New(runtimeDispatcher{runtime: r})
	r.chat = chat.New(runtimeChatDispatcher{runtime: r})
	r.social = social.NewWithRepository(repos.Social)
	r.stats = stats.NewWithRepository(repos.Stats)
	r.skills = skills.NewWithRepository(repos.Skills)
	r.buffs = buffs.NewWithRepository(repos.Buffs)
	r.buffs.SetObserver(runtimeBuffObserver{runtime: r})
	r.quests = quests.NewWithRepository(repos.Quests)
	r.achievements = achievements.NewWithRepository(repos.Achievements)
	r.economy = economy.NewWithRepository(r.inventory, repos.Economy)
	r.loot = loot.New(r.economy, nil)
	r.trade = trade.NewWithAssets(r.inventory, r.economy)
	r.auction = auction.NewWithAssets(r.inventory, r.economy)
	r.guild = guild.New()
	r.gm = gm.New()
	r.gm.SetObserver(runtimeGMObserver{runtime: r})
	r.matchmaking = matchmaking.New()
	r.instances = instances.New()
	r.instanceEncounterScripts = map[string]InstanceEncounterScript{}
	r.conflictPolicy = ReplaceConnectionPolicy{}
	r.moveTasks = map[string]moveTask{}
	r.stateSyncCursors = map[string]StateSyncCursor{}
	r.lastStateSyncDecisions = map[string]StateSyncDecisionSnapshot{}
	r.stateSyncDecisionHistories = map[string][]StateSyncDecisionSnapshot{}
	r.stateSyncDecisionHistorySize = 8
	r.stateSyncHealthTrendWindows = map[string][]StateSyncHealthSnapshot{}
	r.stateSyncHealthTrendWindowSize = defaultStateSyncHealthTrendWindowSize
	r.sceneSyncConfig = normalizeSceneSyncConfig(SceneSyncConfig{})
	r.sceneReplayWindows = map[string]sceneReplayWindow{}
	r.activeSkillCasts = map[string]*activeSkillCast{}
	r.lastCombatTransitions = map[string]CombatStateTransition{}
	r.reviveDestinations = map[string]ReviveDestination{}
	r.sceneReviveDestinations = map[string]ReviveDestination{}
	r.sceneInstanceResetPlacements = map[string]InstanceResetPlayerPlacementPolicy{}
	r.reviveCooldownUntil = map[string]time.Time{}
	r.reviveCooldownDuration = 0
	r.reviveProtectionUntil = map[string]time.Time{}
	r.reviveProtectionTimers = map[string]*time.Timer{}
	r.reviveProtectionDuration = 3 * time.Second
	r.safeReviveActionLockUntil = map[string]time.Time{}
	r.safeReviveActionLockTimers = map[string]*time.Timer{}
	r.safeReviveActionLockDuration = time.Second
	r.pendingReviveKinds = map[string]ReviveDestinationKind{}
	r.sceneLootDrops = map[string]loot.SceneDrop{}
	r.instanceSceneBlueprints = newInstanceSceneBlueprintStore()
	r.combatContextProfiles = map[string]CombatFormulaProfile{}
	r.sceneCombatProfiles = map[string]CombatFormulaProfile{}
	r.sceneCombatContexts = map[string]string{}
	r.matchmakingQueueTimeout = 2 * time.Minute
	r.matchmakingInterval = 5 * time.Second
	r.matchConfirmationTimeout = 15 * time.Second
	r.matchTimeoutRequeueEnabled = false
	r.matchTimeoutRequeueQueueID = ""
	r.matchRejectRequeueEnabled = false
	r.matchRejectRequeueQueueID = ""
	r.pendingMatchConfirmations = map[string]*pendingMatchConfirmation{}
	return r
}

type runtimeNotifier struct {
	runtime *Runtime
}

// NotifyPlayer 把通用服务侧的玩家通知桥接回运行时连接分发。
// 邮件、奖励或其他服务层事件都可以通过这条入口复用统一在线推送路径。
func (n runtimeNotifier) NotifyPlayer(playerID, eventType string, payload interface{}) error {
	if n.runtime == nil {
		return nil
	}
	if eventType == "mail_claimed" {
		n.runtime.metricInc("mail_claim_total")
		fields := map[string]string{}
		if data, ok := payload.(map[string]interface{}); ok {
			if mailID, ok := data["mailId"].(string); ok {
				fields["mailId"] = mailID
			}
		}
		n.runtime.logEvent(LogLevelInfo, "mail_claimed", playerID, "", "", "mail attachments claimed", fields)
		n.runtime.auditEvent("mail_claimed", playerID, "", "", fields)
	}
	return n.runtime.sendToPlayer(playerID, eventType, "", payload)
}

type runtimeDispatcher struct {
	runtime *Runtime
}

type runtimeChatDispatcher struct {
	runtime *Runtime
}

// SendToPlayer 把广播服务的单人消息路由到运行时在线连接。
func (d runtimeDispatcher) SendToPlayer(playerID, route string, payload interface{}) error {
	if d.runtime == nil {
		return nil
	}
	return d.runtime.sendToPlayer(playerID, "broadcast", route, payload)
}

// SendToScene 把广播服务的场景消息路由到当前场景在线玩家。
func (d runtimeDispatcher) SendToScene(zoneID, sceneID, route string, payload interface{}) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	return d.runtime.sendToPlayers(d.runtime.gateway.PlayersIn(zoneID, sceneID), "broadcast", route, payload)
}

// SendToZone 把广播服务的区域消息路由到当前区域在线玩家。
func (d runtimeDispatcher) SendToZone(zoneID, route string, payload interface{}) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	return d.runtime.sendToPlayers(d.runtime.gateway.PlayersInZone(zoneID), "broadcast", route, payload)
}

// SendToWorld 把广播服务的全服消息路由到全部在线玩家。
func (d runtimeDispatcher) SendToWorld(route string, payload interface{}) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	return d.runtime.sendToPlayers(d.runtime.gateway.Players(), "broadcast", route, payload)
}

// SendToPlayer 把聊天服务的私聊消息路由到指定在线玩家。
func (d runtimeChatDispatcher) SendToPlayer(targetID string, message chat.Message) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	if err := d.runtime.sendToPlayer(targetID, "chat_message", "", message); err != nil {
		return 0, err
	}
	return 1, nil
}

// SendToScene 把聊天服务的场景消息路由到场景在线玩家。
func (d runtimeChatDispatcher) SendToScene(zoneID, sceneID string, message chat.Message) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	return d.runtime.sendToPlayers(d.runtime.gateway.PlayersIn(zoneID, sceneID), "chat_message", "", message)
}

// SendToParty 把聊天服务的队伍消息路由到队伍在线成员。
func (d runtimeChatDispatcher) SendToParty(partyID string, message chat.Message) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	party, ok := d.runtime.social.Party(partyID)
	if !ok {
		return 0, nil
	}
	players := make([]*player.Context, 0, len(party.Members))
	for _, memberID := range party.Members {
		if ctx := d.runtime.gateway.Player(memberID); ctx != nil {
			players = append(players, ctx)
		}
	}
	return d.runtime.sendToPlayers(players, "chat_message", "", message)
}

// SendToGuild 把聊天服务的公会消息路由到公会在线成员。
func (d runtimeChatDispatcher) SendToGuild(guildID string, message chat.Message) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	g, ok := d.runtime.guild.Guild(guildID)
	if !ok {
		return 0, nil
	}
	players := make([]*player.Context, 0, len(g.Members))
	for _, member := range g.Members {
		if ctx := d.runtime.gateway.Player(member.PlayerID); ctx != nil {
			players = append(players, ctx)
		}
	}
	return d.runtime.sendToPlayers(players, "chat_message", "", message)
}

// SendToWorld 把聊天服务的世界消息路由到全部在线玩家。
func (d runtimeChatDispatcher) SendToWorld(message chat.Message) (int, error) {
	if d.runtime == nil {
		return 0, nil
	}
	return d.runtime.sendToPlayers(d.runtime.gateway.Players(), "chat_message", "", message)
}

// Start 启动运行时生命周期。
func (r *Runtime) Start(ctx context.Context) error {
	r.mu.Lock()
	if r.started && !r.stopped {
		r.mu.Unlock()
		return nil
	}

	r.done = make(chan struct{})
	r.stopOnce = sync.Once{}
	if r.sceneRootCancel != nil {
		r.sceneRootCancel()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// sceneRootCtx 表示运行时托管工作的根生命周期。
	// 心跳、匹配和通过运行时托管启动的实例场景都从这里继续派生，
	// 业务手动启动的场景仍保持自己的独立生命周期，不在这条边界内。
	r.sceneRootCtx, r.sceneRootCancel = context.WithCancel(ctx)
	r.started = true
	r.stopped = false
	r.mu.Unlock()

	if err := r.restoreMatchmakingState(); err != nil {
		r.mu.Lock()
		sceneRootCancel := r.sceneRootCancel
		r.done = nil
		r.sceneRootCtx = nil
		r.sceneRootCancel = nil
		r.started = false
		r.stopped = false
		r.stopOnce = sync.Once{}
		r.mu.Unlock()

		if sceneRootCancel != nil {
			sceneRootCancel()
		}
		return err
	}
	r.startAsyncSnapshotSaveQueue()
	r.startHeartbeatLoop()
	r.startMatchmakingLoop()
	return nil
}

// Stop 停止运行时。
func (r *Runtime) Stop(context.Context) error {
	r.mu.Lock()
	if !r.started || r.stopped {
		r.mu.Unlock()
		return nil
	}
	r.stopped = true
	done := r.done
	sceneRootCancel := r.sceneRootCancel
	r.sceneRootCancel = nil
	r.sceneRootCtx = nil
	r.mu.Unlock()

	r.interruptAllSkillCasts("shutdown")
	saveErr := r.saveAllPlayerSnapshots()
	saveErr = joinError(saveErr, r.stopAsyncSnapshotSaveQueue())

	r.stopOnce.Do(func() {
		if sceneRootCancel != nil {
			sceneRootCancel()
		}
		if done != nil {
			close(done)
		}
	})

	return saveErr
}

// Done 返回运行时停止信号。
func (r *Runtime) Done() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done
}

// Gateway 返回连接与玩家绑定中心。
func (r *Runtime) Gateway() *gateway.Gateway {
	return r.gateway
}

// World 返回世界状态根节点。
func (r *Runtime) World() *world.World {
	return r.world
}

// Inventory 返回背包服务。
func (r *Runtime) Inventory() *inventory.Service {
	return r.inventory
}

// Mail 返回邮件服务。
func (r *Runtime) Mail() *mail.Service {
	return r.mail
}

// Equipment 返回装备栏服务。
func (r *Runtime) Equipment() *equipment.Service {
	return r.equipment
}

// Warehouse 返回仓库服务。
func (r *Runtime) Warehouse() *warehouse.Service {
	return r.warehouse
}

// Broadcast 返回广播服务。
func (r *Runtime) Broadcast() *broadcast.Service {
	return r.broadcast
}

// Chat 返回聊天频道服务。
func (r *Runtime) Chat() *chat.Service {
	return r.chat
}

// Social 返回组队与关系服务。
func (r *Runtime) Social() *social.Service {
	return r.social
}

// Stats 返回角色属性服务。
func (r *Runtime) Stats() *stats.Service {
	return r.stats
}

// Skills 返回技能与快捷栏服务。
func (r *Runtime) Skills() *skills.Service {
	return r.skills
}

// Buffs 返回 Buff / 状态效果服务。
func (r *Runtime) Buffs() *buffs.Service {
	return r.buffs
}

// DispelBuffs 按过滤条件驱散玩家身上的效果。
// 这个入口给净化、驱魔、解控和规则脚本复用，避免业务层直接操作内部 map。
func (r *Runtime) DispelBuffs(playerID string, filter buffs.DispelFilter) ([]buffs.Entry, error) {
	return r.buffs.Dispel(playerID, filter)
}

// Quests 返回任务服务。
func (r *Runtime) Quests() *quests.Service {
	return r.quests
}

// Achievements 返回成就服务。
func (r *Runtime) Achievements() *achievements.Service {
	return r.achievements
}

// Economy 返回奖励与货币服务。
func (r *Runtime) Economy() *economy.Service {
	return r.economy
}

// Loot 返回掉落表与掉落结算服务。
func (r *Runtime) Loot() *loot.Service {
	return r.loot
}

// SetInstanceLootContextEnricher 设置实例掉落上下文富化器。
// 业务可以在这里统一补首通、加抽、活动标签或默认分配模式，而不必在每次调用时重复传 override。
func (r *Runtime) SetInstanceLootContextEnricher(enricher InstanceLootContextEnricher) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.instanceLootContextEnricher = enricher
}

// InstanceLootContextEnricher 返回当前运行时使用的实例掉落上下文富化器。
func (r *Runtime) InstanceLootContextEnricher() InstanceLootContextEnricher {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.instanceLootContextEnricher
}

// InstanceLootContext 返回一个实例当前可复用的掉落上下文。
// 这个入口把副本、Boss 和团战结果里分散的来源、阶段、成员与战斗标签收敛成统一掉落输入。
func (r *Runtime) InstanceLootContext(instanceID string) (loot.Context, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return loot.Context{}, matchmaking.ErrInstanceNotFound
	}
	progress, ok := r.instances.Snapshot(instanceID)
	if !ok {
		return loot.Context{}, instances.ErrInstanceNotFound
	}

	ctx := buildDefaultInstanceLootContext(instance, progress)
	if enricher := r.InstanceLootContextEnricher(); enricher != nil {
		ctx = mergeLootContexts(ctx, enricher(instance, progress))
	}
	return ctx, nil
}

// ResolveInstanceLootAllocations 按实例当前结果生成一组掉落分配。
// 这个入口把实例流程、战斗上下文和掉落分配收敛到运行时，避免业务层重复拼装中间上下文。
func (r *Runtime) ResolveInstanceLootAllocations(instanceID, tableID string, override loot.Context) ([]loot.Allocation, error) {
	base, err := r.InstanceLootContext(instanceID)
	if err != nil {
		return nil, err
	}
	return r.loot.ResolveAllocations(tableID, mergeLootContexts(base, override))
}

// GrantInstanceLootAllocations 按实例当前结果直接完成一次掉落发放。
// 它适合副本通关、Boss 击杀和团战结算这类“运行时直接驱动奖励”的通用场景。
func (r *Runtime) GrantInstanceLootAllocations(instanceID, tableID string, override loot.Context) ([]loot.Allocation, error) {
	base, err := r.InstanceLootContext(instanceID)
	if err != nil {
		return nil, err
	}
	return r.loot.GrantResolvedAllocations(tableID, mergeLootContexts(base, override))
}

// Trade 返回玩家交易服务。
func (r *Runtime) Trade() *trade.Service {
	return r.trade
}

// Auction 返回拍卖行服务。
func (r *Runtime) Auction() *auction.Service {
	return r.auction
}

// Guild 返回公会服务。
func (r *Runtime) Guild() *guild.Service {
	return r.guild
}

// GM 返回 GM 指令服务。
func (r *Runtime) GM() *gm.Service {
	return r.gm
}

// Matchmaking 返回副本与匹配服务。
func (r *Runtime) Matchmaking() *matchmaking.Service {
	return r.matchmaking
}

// Instances 返回副本流程状态机服务。
func (r *Runtime) Instances() *instances.Service {
	return r.instances
}

// SetPlayerSnapshotRepository 设置玩家快照仓储。
// 运行时会在登录时尝试恢复玩家聚合，并在断线或停服时保存快照。
func (r *Runtime) SetPlayerSnapshotRepository(repo PlayerSnapshotRepository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.playerSnapshots = repo
}

// PlayerSnapshotRepository 返回当前运行时使用的玩家快照仓储。
func (r *Runtime) PlayerSnapshotRepository() PlayerSnapshotRepository {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.playerSnapshots
}

// SetPlayerSnapshotSaveCoordinator 设置玩家快照保存编排器。
// 业务可以在这里接入跨节点任务日志、缓存索引或其他需要与权威快照一并提交的参与方。
func (r *Runtime) SetPlayerSnapshotSaveCoordinator(coordinator PlayerSnapshotSaveCoordinator) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshotSaveCoordinator = coordinator
}

// PlayerSnapshotSaveCoordinator 返回当前运行时使用的玩家快照保存编排器。
func (r *Runtime) PlayerSnapshotSaveCoordinator() PlayerSnapshotSaveCoordinator {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotSaveCoordinator
}

// SetCompensationTaskStore 设置补偿任务仓。
// 业务可以在这里接入数据库、消息队列或工作流系统，用来承载跨分片失败后的回放任务。
func (r *Runtime) SetCompensationTaskStore(store CompensationTaskStore) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.compensationTasks = store
}

// CompensationTaskStore 返回当前运行时使用的补偿任务仓。
func (r *Runtime) CompensationTaskStore() CompensationTaskStore {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.compensationTasks
}

// SetCombatFormulaModifiers 设置战斗公式修正挂点列表。
// 新列表会整体替换旧配置，方便业务按场景、玩法模式或测试环境装配不同修正链。
func (r *Runtime) SetCombatFormulaModifiers(modifiers ...CombatFormulaModifier) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.combatFormulaModifiers = append([]CombatFormulaModifier(nil), modifiers...)
}

// CombatFormulaModifiers 返回当前运行时持有的战斗公式修正挂点列表。
func (r *Runtime) CombatFormulaModifiers() []CombatFormulaModifier {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]CombatFormulaModifier(nil), r.combatFormulaModifiers...)
}

// SetCombatFormulaProfiles 设置默认/PVP/PVE 三套公式配置档。
// 这套入口用于把相同技能在不同战斗模式下的倍率差异收敛到统一配置模型里。
func (r *Runtime) SetCombatFormulaProfiles(profiles CombatFormulaProfiles) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.combatFormulaProfiles = profiles
}

// CombatFormulaProfiles 返回当前运行时持有的公式配置档快照。
func (r *Runtime) CombatFormulaProfiles() CombatFormulaProfiles {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.combatFormulaProfiles
}

// SetSceneCombatFormulaProfile 为指定区域/场景设置一条公式覆盖档。
// 这个入口优先级高于 PVP/PVE 默认档，适合 Boss 房间、副本或特殊地图。
func (r *Runtime) SetSceneCombatFormulaProfile(zoneID, sceneID string, profile CombatFormulaProfile) {
	if zoneID == "" || sceneID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sceneCombatProfiles[sceneCombatProfileKey(zoneID, sceneID)] = profile
}

// SceneCombatFormulaProfile 返回指定区域/场景的覆盖档。
func (r *Runtime) SceneCombatFormulaProfile(zoneID, sceneID string) (CombatFormulaProfile, bool) {
	if zoneID == "" || sceneID == "" {
		return CombatFormulaProfile{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	profile, ok := r.sceneCombatProfiles[sceneCombatProfileKey(zoneID, sceneID)]
	return profile, ok
}

// SetCombatFormulaContextProfile 注册一个命名战斗上下文档。
// 这个入口用于把 Boss、副本、团战或特殊地图的配置沉淀成可复用 profile。
func (r *Runtime) SetCombatFormulaContextProfile(contextID string, profile CombatFormulaProfile) {
	if contextID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.combatContextProfiles[contextID] = profile
}

// CombatFormulaContextProfile 返回一个命名战斗上下文档。
func (r *Runtime) CombatFormulaContextProfile(contextID string) (CombatFormulaProfile, bool) {
	if contextID == "" {
		return CombatFormulaProfile{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	profile, ok := r.combatContextProfiles[contextID]
	return profile, ok
}

// SetSceneCombatFormulaContext 为指定区域/场景设置战斗上下文名。
// 运行时会优先用它查询命名 profile，再回退到默认 PVP/PVE 逻辑。
func (r *Runtime) SetSceneCombatFormulaContext(zoneID, sceneID, contextID string) {
	if zoneID == "" || sceneID == "" || contextID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sceneCombatContexts[sceneCombatProfileKey(zoneID, sceneID)] = contextID
}

// SceneCombatFormulaContext 返回指定区域/场景当前绑定的战斗上下文名。
func (r *Runtime) SceneCombatFormulaContext(zoneID, sceneID string) (string, bool) {
	if zoneID == "" || sceneID == "" {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	contextID, ok := r.sceneCombatContexts[sceneCombatProfileKey(zoneID, sceneID)]
	return contextID, ok
}

// SetAuthenticator 设置运行时使用的鉴权器。
// 业务方可以在这里接入自己的账号、JWT 或平台登录验证实现。
func (r *Runtime) SetAuthenticator(authenticator auth.Authenticator) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.authenticator = authenticator
}

// Authenticator 返回当前运行时持有的鉴权器。
func (r *Runtime) Authenticator() auth.Authenticator {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.authenticator
}

// SetConflictPolicy 设置同玩家重复接入时的冲突策略。
func (r *Runtime) SetConflictPolicy(policy ConflictPolicy) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if policy == nil {
		policy = ReplaceConnectionPolicy{}
	}
	r.conflictPolicy = policy
}

// ConflictPolicy 返回当前运行时使用的冲突策略。
func (r *Runtime) ConflictPolicy() ConflictPolicy {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conflictPolicy
}

// ConnectPlayer 把一个连接绑定到玩家，并放入目标场景。
func (r *Runtime) ConnectPlayer(conn connection.Connection, playerID, zoneID, sceneID string) (*world.SceneActor, error) {
	if r.gateway.Player(playerID) == nil {
		if snapshot, loaded, err := r.tryLoadPlayerSnapshot(playerID); err != nil {
			return nil, err
		} else if loaded {
			zoneID = snapshot.ZoneID
			sceneID = snapshot.SceneID
		}
	}

	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return nil, errors.New("scene not found")
	}
	r.configureSceneCombat(scene)
	r.ensureScenePump(zoneID, sceneID, scene)

	if err := r.resolveConnectionConflict(context.Background(), playerID, conn); err != nil {
		return nil, err
	}

	playerCtx := r.gateway.BindPlayer(conn, playerID)
	r.RecordHeartbeat(playerID)
	currentZoneID, currentSceneID := playerCtx.Location()
	if currentZoneID == zoneID && currentSceneID == sceneID {
		if actor := scene.Actor(playerID); actor != nil {
			r.metricInc("connect_total")
			r.logEvent(LogLevelInfo, "connect_player", playerID, zoneID, sceneID, "player connected", map[string]string{
				"connectionId": conn.ID(),
			})
			return actor, nil
		}
	}
	playerCtx.SetLocation(zoneID, sceneID)
	actor := r.gateway.EnterScene(playerCtx, scene)
	r.metricInc("connect_total")
	r.logEvent(LogLevelInfo, "connect_player", playerID, zoneID, sceneID, "player connected", map[string]string{
		"connectionId": conn.ID(),
	})
	return actor, nil
}

// DisconnectPlayer 断开指定玩家的活动连接，并在可能时先保存一次玩家快照。
func (r *Runtime) DisconnectPlayer(playerID string) error {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}

	r.InterruptSkillCast(playerID, "disconnect")
	if err := r.savePlayerSnapshot(playerID); err != nil {
		return err
	}
	connectionID := playerCtx.ConnectionID()
	if connectionID == "" {
		r.heartbeats.Delete(playerID)
		r.clearPlayerRuntimeState(playerID, connectionID)
		return nil
	}
	if err := r.gateway.Disconnect(connectionID); err != nil {
		return err
	}
	r.heartbeats.Delete(playerID)
	// 断线后本轮会话的运行态不再可用：保留会让同一玩家反复重连时累积历史状态。
	r.clearPlayerRuntimeState(playerID, connectionID)
	return nil
}

// clearPlayerRuntimeState 释放所有按玩家存储的会话级运行时状态。
// 断线后这些状态不再有权威来源：导航任务、同步游标、决策历史、施法、战斗迁移、
// 复活冷却与保护期如果继续保留，既会让重连复用上一轮会话数据，也会让长跑进程按会话数增长。
// 复活落点（reviveDestinations）是业务配置，快照版本（playerSnapshotVersions）是全局单调序列，
// 二者都不随会话清理。
// connectionID 是本次断开的连接会话：[观察者收敛器]按它精确认领，
// 只回收属于这个连接实例的那一个，避免与重连并发时误删新会话刚建立的收敛器。
func (r *Runtime) clearPlayerRuntimeState(playerID, connectionID string) {
	if r == nil || playerID == "" {
		return
	}

	r.clearMoveTask(playerID)
	r.clearActiveSkillCast(playerID)

	r.combatStateMu.Lock()
	delete(r.lastCombatTransitions, playerID)
	r.combatStateMu.Unlock()

	r.syncCursorMu.Lock()
	delete(r.stateSyncCursors, playerID)
	r.syncCursorMu.Unlock()

	r.stateSyncDecisionMu.Lock()
	delete(r.lastStateSyncDecisions, playerID)
	delete(r.stateSyncDecisionHistories, playerID)
	r.stateSyncDecisionMu.Unlock()

	// 复活冷却没有独立定时器；保护期与安全区行动锁必须先停表再删除，
	// 否则到期回调会把已经离场的玩家重新写回运行时。
	r.clearReviveCooldown(playerID)
	r.clearReviveProtection(playerID)
	r.clearSafeReviveActionLock(playerID)
	r.clearPendingReviveDestinationKind(playerID)

	// 观察者收敛器持有单场景可见集与回放窗口，重连必须重新建立。
	r.deleteSceneSyncCollectorForConnection(playerID, connectionID)
}

// ConnectAuthenticatedPlayer 通过凭证完成鉴权后接入玩家。
// 这个入口把“鉴权”和“进入 MMO 运行时”串起来，但不规定底层鉴权实现。
func (r *Runtime) ConnectAuthenticatedPlayer(ctx context.Context, conn connection.Connection, credential, zoneID, sceneID string) (*world.SceneActor, error) {
	authenticator := r.Authenticator()
	if authenticator == nil {
		return nil, errors.New("authenticator is not configured")
	}
	identity, err := authenticator.Authenticate(ctx, credential)
	if err != nil {
		return nil, err
	}
	if identity.PlayerID == "" {
		return nil, auth.ErrInvalidCredential
	}
	actor, err := r.ConnectPlayer(conn, identity.PlayerID, zoneID, sceneID)
	if err != nil {
		return nil, err
	}
	r.metricInc("auth_connect_total")
	r.logEvent(LogLevelInfo, "auth_connect", identity.PlayerID, zoneID, sceneID, "authenticated player connected", nil)
	r.auditEvent("auth_connect", identity.PlayerID, zoneID, sceneID, nil)
	return actor, nil
}

// ReconnectPlayer 让已有玩家在保留当前场景状态的前提下切换到新连接。
// 这个入口不会重复创建场景 Actor，而是复用原有运行时状态并立即下发当前场景快照。
func (r *Runtime) ReconnectPlayer(conn connection.Connection, playerID string) (world.SyncEnvelope, error) {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return world.SyncEnvelope{}, errors.New("player not found")
	}

	zoneID, sceneID := playerCtx.Location()
	if zoneID == "" || sceneID == "" {
		return world.SyncEnvelope{}, errors.New("player scene not found")
	}

	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return world.SyncEnvelope{}, errors.New("scene not found")
	}
	r.configureSceneCombat(scene)
	if scene.Actor(playerID) == nil {
		return world.SyncEnvelope{}, errors.New("player actor not found")
	}
	r.ensureScenePump(zoneID, sceneID, scene)

	playerCtx = r.gateway.BindPlayer(conn, playerID)
	r.RecordHeartbeat(playerCtx.ID())
	snapshot, err := r.buildAuthoritativeStateSync(playerCtx.ID())
	if err != nil {
		return world.SyncEnvelope{}, err
	}
	if err := r.sendToPlayer(playerCtx.ID(), "state_sync", "", snapshot); err != nil {
		return world.SyncEnvelope{}, err
	}
	r.resetSceneSyncCollector(zoneID, sceneID, playerCtx.ID(), scene)
	cursor := r.StateSyncCursor(playerCtx.ID())
	// 重连本质上是服务器主动下发了一次权威快照，
	// 这里保留最近一次纠偏版本，方便后续同步诊断和恢复路径判断。
	cursor.LastCorrectionVersion = snapshot.Version
	r.setStateSyncCursor(playerCtx.ID(), cursor)
	reconnectDecision := StateSyncDecision{
		Mode:              StateSyncModeSnapshot,
		Reason:            StateSyncReasonForcedSnapshot,
		AckedVersion:      cursor.AckedVersion,
		LastVersion:       snapshot.Version,
		Downgraded:        true,
		CorrectionVersion: snapshot.Version,
		Envelope:          snapshot,
	}
	r.setLatestStateSyncDecisionView(StateSyncDecisionSnapshot{
		PlayerID:                     playerCtx.ID(),
		ZoneID:                       zoneID,
		SceneID:                      sceneID,
		UpdatedAt:                    time.Now(),
		ReviveProtectionObserved:     stateSyncDecisionHasReviveProtection(reconnectDecision),
		SafeReviveActionLockObserved: stateSyncDecisionHasSafeReviveActionLock(reconnectDecision),
		Decision:                     reconnectDecision,
	})
	r.recordStateSyncCorrectionObservation(
		playerCtx.ID(),
		zoneID,
		sceneID,
		reconnectDecision,
		stateSyncDecisionHasReviveProtection(reconnectDecision),
		stateSyncDecisionHasSafeReviveActionLock(reconnectDecision),
		"reconnect",
	)
	r.metricInc("reconnect_total")
	r.logEvent(LogLevelInfo, "reconnect_player", playerCtx.ID(), zoneID, sceneID, "player reconnected", map[string]string{
		"connectionId": conn.ID(),
	})
	return snapshot, nil
}

// ReconnectAuthenticatedPlayer 先基于凭证完成身份校验，再恢复在线玩家连接。
// 它把接入层鉴权和运行时重连串成一个统一入口，方便业务直接接 WebSocket/TCP 登录恢复流程。
func (r *Runtime) ReconnectAuthenticatedPlayer(ctx context.Context, conn connection.Connection, credential string) (world.SyncEnvelope, error) {
	authenticator := r.Authenticator()
	if authenticator == nil {
		return world.SyncEnvelope{}, errors.New("authenticator is not configured")
	}
	identity, err := authenticator.Authenticate(ctx, credential)
	if err != nil {
		return world.SyncEnvelope{}, err
	}
	if identity.PlayerID == "" {
		return world.SyncEnvelope{}, auth.ErrInvalidCredential
	}
	snapshot, err := r.ReconnectPlayer(conn, identity.PlayerID)
	if err != nil {
		return world.SyncEnvelope{}, err
	}
	r.metricInc("auth_reconnect_total")
	r.logEvent(LogLevelInfo, "auth_reconnect", identity.PlayerID, snapshot.ZoneID, snapshot.SceneID, "authenticated player reconnected", nil)
	r.auditEvent("auth_reconnect", identity.PlayerID, snapshot.ZoneID, snapshot.SceneID, nil)
	return snapshot, nil
}

// MovePlayer 向当前场景提交玩家移动命令。
func (r *Runtime) MovePlayer(playerID string, dx, dy int) error {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(playerID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	r.clearMoveTask(playerID)
	r.interruptSkillCastOnMove(playerID)
	// 旧 Runtime API 允许调用方传入任意方向量，这里只提取一个正交步长。
	// 真正的边界、阻挡和占位仍由 world Tick 裁定，避免兼容入口重新变成传送通道。
	if dx != 0 {
		dx = sign(dx)
		dy = 0
	} else if dy != 0 {
		dy = sign(dy)
	}
	return scene.EnqueueCommand(playerID, world.MoveCommand{DX: dx, DY: dy})
}

func sign(value int) int {
	if value < 0 {
		return -1
	}
	if value > 0 {
		return 1
	}
	return 0
}

// TransferPlayer 将玩家从当前场景迁移到另一个场景。
func (r *Runtime) TransferPlayer(playerID, zoneID, sceneID string) (*world.SceneActor, error) {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return nil, errors.New("player not found")
	}
	r.clearMoveTask(playerID)
	r.InterruptSkillCast(playerID, "transfer")

	targetScene := r.world.Scene(zoneID, sceneID)
	if targetScene == nil {
		return nil, errors.New("scene not found")
	}
	r.configureSceneCombat(targetScene)
	r.ensureScenePump(zoneID, sceneID, targetScene)

	currentZoneID, currentSceneID := playerCtx.Location()
	if currentZoneID == zoneID && currentSceneID == sceneID {
		return targetScene.Actor(playerID), nil
	}

	var transferredFrom *world.SceneActor
	if currentZoneID != "" && currentSceneID != "" {
		if currentScene := r.world.Scene(currentZoneID, currentSceneID); currentScene != nil {
			transferredFrom = currentScene.LeavePlayer(playerID)
		}
	}
	playerCtx.SetLocation(zoneID, sceneID)
	// 收敛器保存的是旧场景的可见集与回放窗口，换场景后必须丢弃，避免把旧场景对象误判为仍在视野内。
	r.deleteSceneSyncCollector(playerID)
	return targetScene.EnterTransferredPlayer(playerCtx, transferredFrom), nil
}

// CreateInstance 按模板场景创建一个新的副本场景，并把目标玩家迁移进去。
// 它是副本、脚本事件和预组队入场的统一最小入口。
func (r *Runtime) CreateInstance(zoneID, sceneTemplateID string, playerIDs []string) (matchmaking.Instance, error) {
	instance, err := r.matchmaking.CreateInstance(zoneID, sceneTemplateID, playerIDs)
	if err != nil {
		return matchmaking.Instance{}, err
	}
	provisioned, err := r.provisionInstance(instance)
	if err != nil {
		r.cleanupProvisioningFailure(instance)
		return matchmaking.Instance{}, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Instance{}, err
	}
	return provisioned, nil
}

// CreatePartyInstance 为一个现有队伍创建副本实例并整体迁入。
// 这个入口把“按队伍入场”收敛到运行时，方便副本、团战和房间玩法复用同一模型。
func (r *Runtime) CreatePartyInstance(partyID, zoneID, sceneTemplateID string) (matchmaking.Instance, error) {
	party, ok := r.social.Party(partyID)
	if !ok {
		return matchmaking.Instance{}, social.ErrPartyNotFound
	}
	return r.CreateInstance(zoneID, sceneTemplateID, party.Members)
}

// TransferParty 把一个整队玩家迁移到目标场景。
// 返回值是成功迁移的玩家 ID 列表，便于上层记录入场、退场和回城结果。
func (r *Runtime) TransferParty(partyID, zoneID, sceneID string) ([]string, error) {
	party, ok := r.social.Party(partyID)
	if !ok {
		return nil, social.ErrPartyNotFound
	}

	transferred := make([]string, 0, len(party.Members))
	for _, memberID := range party.Members {
		if _, err := r.TransferPlayer(memberID, zoneID, sceneID); err != nil {
			return transferred, err
		}
		transferred = append(transferred, memberID)
	}
	return transferred, nil
}

// StartInstanceEncounter 为一个已经创建好的实例启动波次流程。
func (r *Runtime) StartInstanceEncounter(instanceID string, cfg instances.Config) (instances.Progress, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return instances.Progress{}, matchmaking.ErrInstanceNotFound
	}
	progress, err := r.instances.Start(instanceID, cfg)
	if err != nil {
		return instances.Progress{}, err
	}
	if cfg.CombatContext != "" {
		r.SetSceneCombatFormulaContext(instance.ZoneID, instance.SceneID, cfg.CombatContext)
	}
	if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookStarted); err != nil {
		return progress, err
	}
	return progress, nil
}

// AdvanceInstanceWave 推进指定实例的一波进度。
func (r *Runtime) AdvanceInstanceWave(instanceID string) (instances.Progress, error) {
	progress, err := r.instances.AdvanceWave(instanceID)
	if err != nil {
		return instances.Progress{}, err
	}
	if instance, ok := r.matchmaking.Instance(instanceID); ok {
		if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookWaveAdvanced); err != nil {
			return progress, err
		}
	}
	return progress, nil
}

// FailInstanceEncounter 把一个进行中的实例战斗标记为失败。
// 这个入口用于团灭、守点失败或脚本判负这类需要先进入失败终态、再决定是否广播和关闭房间的场景。
func (r *Runtime) FailInstanceEncounter(instanceID, reason string) (instances.Progress, error) {
	progress, err := r.instances.Fail(instanceID, reason)
	if err != nil {
		return instances.Progress{}, err
	}
	if instance, ok := r.matchmaking.Instance(instanceID); ok {
		if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookFailed); err != nil {
			return progress, err
		}
	}
	return progress, nil
}

// ResetInstanceEncounter 把一个实例流程原地重置回首波进行中状态。
// 这个入口用于 Boss 脱战恢复、波次重开和副本房间不销毁的重置场景。
func (r *Runtime) ResetInstanceEncounter(instanceID string) (instances.Progress, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return instances.Progress{}, matchmaking.ErrInstanceNotFound
	}
	var (
		progress instances.Progress
		prepared preparedInstanceSceneBlueprint
		scene    = r.world.Scene(instance.ZoneID, instance.SceneID)
		err      error
	)
	if scene != nil {
		prepared, err = prepareInstanceSceneBlueprint(r.instanceSceneBlueprints.get(instanceID))
		if err != nil {
			return instances.Progress{}, err
		}
	}
	progress, err = r.instances.Reset(instanceID)
	if err != nil {
		return instances.Progress{}, err
	}
	if scene := r.world.Scene(instance.ZoneID, instance.SceneID); scene != nil {
		if err := applyPreparedInstanceSceneBlueprint(scene, prepared); err != nil {
			return instances.Progress{}, err
		}
		if err := r.ResetSceneThreats(instance.ZoneID, instance.SceneID); err != nil {
			return instances.Progress{}, err
		}
		r.resetInstancePlayersAfterEncounterReset(instance, scene)
	}
	if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookReset); err != nil {
		return progress, err
	}
	if err := r.broadcastInstanceReset(instance, progress); err != nil {
		return progress, err
	}
	return progress, nil
}

// CompleteInstanceBoss 结束指定实例的 Boss 阶段，并把结果奖励发给实例成员。
func (r *Runtime) CompleteInstanceBoss(instanceID, bossID string, reward economy.Reward) (instances.Progress, error) {
	return r.CompleteInstanceBossWithCombatTags(instanceID, bossID, reward, nil)
}

// CompleteInstanceBossWithResult 结束指定实例的 Boss 阶段，并记录结构化结算结果。
func (r *Runtime) CompleteInstanceBossWithResult(instanceID string, result instances.BossResult, reward economy.Reward) (instances.Progress, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return instances.Progress{}, matchmaking.ErrInstanceNotFound
	}
	if result.CombatContext == "" {
		if contextID, ok := r.SceneCombatFormulaContext(instance.ZoneID, instance.SceneID); ok {
			result.CombatContext = contextID
		}
	}
	progress, err := r.instances.CompleteBossWithResult(instanceID, result, reward)
	if err != nil {
		return instances.Progress{}, err
	}
	for _, playerID := range instance.PlayerIDs {
		if err := r.economy.ApplyReward(playerID, reward); err != nil {
			return instances.Progress{}, err
		}
	}
	if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookBossCompleted); err != nil {
		return progress, err
	}
	return progress, nil
}

// CompleteInstanceBossWithCombatTags 结束指定实例的 Boss 阶段，并把战斗结果标签一起写入实例结果。
func (r *Runtime) CompleteInstanceBossWithCombatTags(instanceID, bossID string, reward economy.Reward, tags []world.CombatTag) (instances.Progress, error) {
	return r.CompleteInstanceBossWithResult(instanceID, instances.BossResult{
		BossID: bossID,
		Tags:   combatTagsToStrings(tags),
	}, reward)
}

// BroadcastInstanceResult 向实例内当前在线玩家广播一次标准结果载荷。
// 这个入口把副本、团战和房间玩法的结束广播收敛到统一模型。
func (r *Runtime) BroadcastInstanceResult(instanceID string) (int, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return 0, matchmaking.ErrInstanceNotFound
	}
	progress, ok := r.instances.Snapshot(instanceID)
	if !ok {
		return 0, instances.ErrInstanceNotFound
	}
	return r.broadcast.Scene(instance.ZoneID, instance.SceneID, "instance.result", struct {
		InstanceID     string                 `json:"instanceId"`
		ZoneID         string                 `json:"zoneId"`
		SceneID        string                 `json:"sceneId"`
		CombatContext  string                 `json:"combatContext,omitempty"`
		Status         instances.Status       `json:"status"`
		BossID         string                 `json:"bossId,omitempty"`
		BossResultTags []string               `json:"bossResultTags,omitempty"`
		BossResult     *instances.BossResult  `json:"bossResult,omitempty"`
		CloseResult    *instances.CloseResult `json:"closeResult,omitempty"`
		Reward         economy.Reward         `json:"reward,omitempty"`
		Reason         string                 `json:"reason,omitempty"`
	}{
		InstanceID:     instance.ID,
		ZoneID:         instance.ZoneID,
		SceneID:        instance.SceneID,
		CombatContext:  instanceProgressCombatContext(progress),
		Status:         progress.Status,
		BossID:         progress.BossID,
		BossResultTags: append([]string(nil), progress.BossResultTags...),
		BossResult:     progress.BossResult,
		CloseResult:    progress.CloseResult,
		Reward:         progress.Reward,
		Reason:         progress.FailureReason,
	})
}

// CloseInstanceRoom 关闭一个已经结束的实例房间，并把成员迁回目标场景。
// 关闭顺序是：校验终态、迁回成员、停止托管场景、从世界移除场景、标记流程关闭。
func (r *Runtime) CloseInstanceRoom(instanceID, zoneID, sceneID string) (instances.Progress, error) {
	return r.CloseInstanceRoomWithResult(instanceID, instances.CloseResult{
		ReturnZoneID:  zoneID,
		ReturnSceneID: sceneID,
	})
}

// AbortInstanceRoom 中断一个实例房间，并把成员迁回目标场景。
// 这个入口适合 GM 回收、活动提前结束或脚本强制中止这类“不按胜负结算，但需要完整关闭房间”的场景。
func (r *Runtime) AbortInstanceRoom(instanceID, zoneID, sceneID, reason string) (instances.Progress, error) {
	if _, err := r.FailInstanceEncounter(instanceID, reason); err != nil {
		return instances.Progress{}, err
	}
	return r.CloseInstanceRoomWithResult(instanceID, instances.CloseResult{
		Reason:        instances.CloseReasonAborted,
		ReturnZoneID:  zoneID,
		ReturnSceneID: sceneID,
	})
}

// CloseInstanceRoomWithResult 关闭一个已经结束的实例房间，并写入结构化关闭结果。
// 这个入口让上层既能走简化关闭 API，也能在团战、副本或临时房间里补充明确的结束原因。
func (r *Runtime) CloseInstanceRoomWithResult(instanceID string, result instances.CloseResult) (instances.Progress, error) {
	instance, ok := r.matchmaking.Instance(instanceID)
	if !ok {
		return instances.Progress{}, matchmaking.ErrInstanceNotFound
	}
	progress, ok := r.instances.Snapshot(instanceID)
	if !ok {
		return instances.Progress{}, instances.ErrInstanceNotFound
	}
	var err error
	switch progress.Status {
	case instances.StatusVictory, instances.StatusDefeat, instances.StatusClosed:
	default:
		return instances.Progress{}, instances.ErrInstanceNotTerminal
	}

	if result.ReturnZoneID == "" {
		result.ReturnZoneID = instance.ZoneID
	}
	if result.ReturnSceneID == "" {
		return instances.Progress{}, ErrInstanceReturnSceneRequired
	}
	if result.Reason == "" {
		result.Reason = defaultInstanceCloseReason(progress)
	}
	if len(result.PlayerIDs) == 0 {
		result.PlayerIDs = append([]string(nil), instance.PlayerIDs...)
	}
	if r.world.Scene(result.ReturnZoneID, result.ReturnSceneID) == nil {
		return instances.Progress{}, errors.New("scene not found")
	}
	if err := r.ensureProvisionPlayersAvailable(instance.PlayerIDs); err != nil {
		return instances.Progress{}, err
	}

	progress, err = r.instances.BeginClose(instanceID, result)
	if err != nil {
		return instances.Progress{}, err
	}
	if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookClosing); err != nil {
		return progress, err
	}

	if r.world.Scene(instance.ZoneID, instance.SceneID) != nil {
		if err := r.ResetSceneThreats(instance.ZoneID, instance.SceneID); err != nil {
			return instances.Progress{}, err
		}
	}

	for _, playerID := range instance.PlayerIDs {
		if _, err := r.TransferPlayer(playerID, result.ReturnZoneID, result.ReturnSceneID); err != nil {
			return instances.Progress{}, err
		}
	}

	if zone := r.world.Zone(instance.ZoneID); zone != nil {
		if scene := zone.Scene(instance.SceneID); scene != nil {
			_ = scene
		}
	}
	r.cleanupInstanceSceneArtifacts(instance.ID, instance.ZoneID, instance.SceneID)

	progress, err = r.instances.FinishClose(instanceID)
	if err != nil {
		return instances.Progress{}, err
	}
	if err := r.runInstanceEncounterHook(instance, progress, instanceEncounterHookClosed); err != nil {
		return progress, err
	}
	if err := r.broadcastInstanceClosed(instance, progress); err != nil {
		return progress, err
	}
	return progress, nil
}

// Matchmake 从一个匹配队列中拉起实例，并把命中的玩家迁入新场景。
func (r *Runtime) Matchmake(queueID string, profile matchmaking.MatchProfile) (matchmaking.Instance, bool, error) {
	instance, matched, err := r.matchmaking.Match(queueID, profile)
	if err != nil || !matched {
		return instance, matched, err
	}
	provisioned, err := r.provisionInstance(instance)
	if err != nil {
		r.cleanupProvisioningFailure(instance)
		return matchmaking.Instance{}, false, err
	}
	if err := r.broadcastMatchedInstance(provisioned); err != nil {
		return matchmaking.Instance{}, false, err
	}
	if err := r.saveMatchmakingState(); err != nil {
		return matchmaking.Instance{}, false, err
	}
	return provisioned, true, nil
}

// Player 返回指定玩家的上下文。
func (r *Runtime) Player(playerID string) *player.Context {
	return r.gateway.Player(playerID)
}

// AttackActor 向攻击者当前场景提交一次攻击命令。
// 目标既可以是玩家，也可以是怪物或其他可受击 Actor。
func (r *Runtime) AttackActor(attackerID, targetID string, damage int) error {
	playerCtx := r.gateway.Player(attackerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(attackerID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	if r.hasActiveSkillCast(attackerID) {
		return ErrSkillCastInProgress
	}
	if r.buffs.HasControl(attackerID, buffs.ControlStun) {
		return ErrActionBlockedByControl
	}
	if !r.canAttack(scene, attackerID, targetID) {
		return errors.New("attack not allowed")
	}
	r.clearMoveTask(attackerID)
	r.breakReviveProtection(attackerID, "attack", targetID, "")
	return scene.EnqueueAttack(attackerID, world.AttackCommand{
		TargetID: targetID,
		Kind:     world.CombatActionBasic,
		Damage:   damage,
	})
}

// CastSkill 向攻击者当前场景提交一次技能攻击命令。
func (r *Runtime) CastSkill(attackerID, targetID, skillID string, damage int) error {
	playerCtx := r.gateway.Player(attackerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(attackerID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	if r.hasActiveSkillCast(attackerID) {
		return ErrSkillCastInProgress
	}
	if r.buffs.HasControl(attackerID, buffs.ControlStun, buffs.ControlSilence) {
		return ErrActionBlockedByControl
	}
	r.clearMoveTask(attackerID)
	now := time.Now()
	targetIDs := []string{targetID}
	if definition, ok := r.skills.Definition(skillID); ok {
		if !r.skills.HasLearned(attackerID, skillID) {
			return skills.ErrSkillNotLearned
		}
		if remaining := r.skills.CooldownRemaining(attackerID, skillID, now); remaining > 0 {
			return ErrSkillNotReady
		}
		if remaining := r.skills.SharedCooldownRemaining(attackerID, now); remaining > 0 {
			return ErrSkillNotReady
		}
		resolvedTargets, err := r.resolveSkillTargets(scene, attackerID, targetID, definition)
		if err != nil {
			return err
		}
		targetIDs = resolvedTargets
		if definition.CastTime > 0 || definition.ChannelTicks > 1 {
			if definition.ManaCost > 0 {
				mana := r.stats.Current(attackerID, "mana")
				if mana < definition.ManaCost {
					return ErrSkillManaNotEnough
				}
			}
			if err := r.startSkillCast(scene, &activeSkillCast{
				playerID:        attackerID,
				zoneID:          zoneID,
				sceneID:         sceneID,
				targetID:        targetID,
				targetIDs:       append([]string(nil), targetIDs...),
				skillID:         skillID,
				damage:          damage,
				manaCost:        definition.ManaCost,
				channelTicks:    definition.ChannelTicks,
				channelTotal:    definition.ChannelTicks,
				channelInterval: definition.ChannelInterval,
				allowMove:       definition.AllowMove,
				cooldown:        definition.Cooldown,
				sharedCooldown:  definition.SharedCooldown,
			}, definition.CastTime); err != nil {
				return err
			}
			r.breakReviveProtection(attackerID, "skill", targetID, skillID)
			return nil
		}
		if definition.ManaCost > 0 {
			mana := r.stats.Current(attackerID, "mana")
			if mana < definition.ManaCost {
				return ErrSkillManaNotEnough
			}
			if _, err := r.stats.Adjust(attackerID, "mana", 0, -definition.ManaCost); err != nil {
				return err
			}
		}
		r.skills.StartCooldown(attackerID, skillID, now, definition.Cooldown)
		r.skills.StartSharedCooldown(attackerID, now, definition.SharedCooldown)
	}
	r.breakReviveProtection(attackerID, "skill", targetID, skillID)
	for _, resolvedTargetID := range targetIDs {
		if err := scene.EnqueueAttack(attackerID, world.AttackCommand{
			TargetID: resolvedTargetID,
			Kind:     world.CombatActionSkill,
			SkillID:  skillID,
			Damage:   damage,
		}); err != nil {
			return err
		}
	}
	return nil
}

// HealActor 向施法者当前场景提交一次治疗命令。
func (r *Runtime) HealActor(casterID, targetID string, amount int) error {
	playerCtx := r.gateway.Player(casterID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(casterID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	amount, formula := r.resolveHealingAmount(scene, casterID, targetID, amount)
	return scene.EnqueueHeal(casterID, world.HealCommand{
		TargetID: targetID,
		Amount:   amount,
		Formula:  formula,
	})
}

func (r *Runtime) resolveHealingAmount(scene *world.Scene, casterID, targetID string, amount int) (int, *world.CombatFormulaSnapshot) {
	if r == nil {
		return clampNonNegative(amount), nil
	}

	casterOwnerID := casterID
	targetOwnerID := targetID
	var casterActor *world.SceneActor
	var targetActor *world.SceneActor
	if scene != nil {
		casterActor = scene.Actor(casterID)
		targetActor = scene.Actor(targetID)
		if casterActor != nil {
			casterOwnerID = combatStatOwnerID(casterActor)
		}
		if targetActor != nil {
			targetOwnerID = combatStatOwnerID(targetActor)
		}
	}

	buckets := CombatFormulaBuckets{
		Base:                   amount,
		SourceFlatBonus:        r.healPower(casterOwnerID),
		SourcePercentBonus:     r.healPowerRate(casterOwnerID),
		TargetPercentReduction: r.healReduceRate(targetOwnerID),
		FinalPercentBonus:      r.finalHealRate(casterOwnerID),
		TargetTakenPercent:     r.healTakenRate(targetOwnerID),
	}
	applyHealingProfileToBuckets(r.resolveCombatFormulaProfile(scene, casterActor, targetActor), &buckets)
	r.modifyHealingBuckets(scene, casterActor, targetActor, &buckets)
	breakdown := ResolveCombatFormulaBuckets(buckets)
	snapshot := buildCombatFormulaSnapshot("healing", breakdown)
	return breakdown.Final, &snapshot
}

// ApplyShield 向施法者当前场景提交一次护盾命令。
func (r *Runtime) ApplyShield(casterID, targetID string, amount int) error {
	playerCtx := r.gateway.Player(casterID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(casterID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	return scene.EnqueueShield(casterID, world.ShieldCommand{
		TargetID: targetID,
		Layer:    world.ShieldLayerNormal,
		Amount:   amount,
	})
}

// ApplyBarrier 向施法者当前场景提交一次优先屏障命令。
// 屏障会先于普通护盾吸收非穿透伤害，用于表达更高优先级的护盾层。
func (r *Runtime) ApplyBarrier(casterID, targetID string, amount int) error {
	playerCtx := r.gateway.Player(casterID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(casterID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	return scene.EnqueueShield(casterID, world.ShieldCommand{
		TargetID: targetID,
		Layer:    world.ShieldLayerBarrier,
		Amount:   amount,
	})
}

// AttackPlayer 兼容玩家发起攻击的语义入口。
// 当前实现已经支持攻击任意 Actor，因此这里直接复用 AttackActor。
func (r *Runtime) AttackPlayer(attackerID, targetID string, damage int) error {
	return r.AttackActor(attackerID, targetID, damage)
}

// RevivePlayer 向玩家当前场景提交一次复活命令。
// 当前实现会先检查复活冷却，再按玩家级/场景级复活策略选择落点，并在真正复活时接续保护期与安全区行动锁。
func (r *Runtime) RevivePlayer(playerID string) error {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if until := r.ReviveCooldownUntil(playerID); !until.IsZero() {
		return ErrReviveNotReady
	}
	zoneID, sceneID := playerCtx.Location()
	destination, hasDestination := r.resolveReviveDestination(playerID, zoneID, sceneID)
	if hasDestination {
		if destination.ZoneID != "" {
			zoneID = destination.ZoneID
		}
		if destination.SceneID != "" {
			sceneID = destination.SceneID
		}
	}
	var actor *world.SceneActor
	var err error
	if currentZoneID, currentSceneID := playerCtx.Location(); currentZoneID != zoneID || currentSceneID != sceneID {
		actor, err = r.TransferPlayer(playerID, zoneID, sceneID)
		if err != nil {
			return err
		}
	}
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	if actor == nil {
		actor = scene.Actor(playerID)
	}
	if actor == nil {
		return errors.New("player actor not found")
	}
	if hasDestination {
		actor.SetSpawnPosition(destination.X, destination.Y)
		actor.SetPosition(destination.X, destination.Y)
	}
	r.setPendingReviveDestinationKind(playerID, destination.Kind)
	return scene.EnqueueRevive(playerID)
}

// canAttack 用于做运行时级别的基础攻击关系判断。
// 它复用统一战斗关系裁定，避免攻击、技能和后续战斗规则各自散落一套判断。
func (r *Runtime) canAttack(scene *world.Scene, attackerID, targetID string) bool {
	return r.combatRelationInScene(scene, attackerID, targetID).Allowed
}

// resolveSkillTargets 根据技能定义解析一次施法最终命中的目标列表。
// 当前规则保持克制：主目标必须合法，范围技能再围绕主目标补充额外合法目标。
func (r *Runtime) resolveSkillTargets(scene *world.Scene, attackerID, targetID string, definition skills.Definition) ([]string, error) {
	target := scene.Actor(targetID)
	if !r.isSkillTargetAllowed(scene, attackerID, target, definition) {
		return nil, ErrSkillTargetNotAllowed
	}
	if definition.AreaRadius <= 0 {
		return []string{targetID}, nil
	}

	snapshot := scene.Snapshot()
	primary := findActorSnapshot(snapshot, targetID)
	if primary == nil {
		return nil, ErrSkillTargetNotAllowed
	}

	type candidate struct {
		id       string
		distance int
	}
	candidates := make([]candidate, 0, len(snapshot.Actors))
	for i := range snapshot.Actors {
		actor := snapshot.Actors[i]
		if !actor.Alive {
			continue
		}
		dx := primary.X - actor.X
		dy := primary.Y - actor.Y
		distance := dx*dx + dy*dy
		if distance > definition.AreaRadius*definition.AreaRadius {
			continue
		}
		targetActor := scene.Actor(actor.ActorID)
		if !r.isSkillTargetAllowed(scene, attackerID, targetActor, definition) {
			continue
		}
		candidates = append(candidates, candidate{
			id:       actor.ActorID,
			distance: distance,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].distance == candidates[j].distance {
			return candidates[i].id < candidates[j].id
		}
		return candidates[i].distance < candidates[j].distance
	})

	limit := definition.MaxTargets
	if limit <= 0 || limit > len(candidates) {
		limit = len(candidates)
	}
	targetIDs := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		targetIDs = append(targetIDs, candidates[i].id)
	}
	if len(targetIDs) == 0 {
		return nil, ErrSkillTargetNotAllowed
	}
	return targetIDs, nil
}

// isSkillTargetAllowed 统一收敛技能目标的基础合法性裁定。
// 这里故意只做通用规则，避免把具体玩法数值或脚本条件塞进底层运行时。
func (r *Runtime) isSkillTargetAllowed(scene *world.Scene, attackerID string, target *world.SceneActor, definition skills.Definition) bool {
	if scene == nil || target == nil || !target.Alive() {
		return false
	}

	switch definition.TargetKind {
	case "", skills.TargetKindAny:
	case skills.TargetKindPlayer:
		if target.Kind() != world.ActorKindPlayer {
			return false
		}
	case skills.TargetKindMonster:
		if target.Kind() != world.ActorKindMonster {
			return false
		}
	default:
		return false
	}

	switch definition.TargetRelation {
	case "", skills.TargetRelationAny:
		return r.canAttack(scene, attackerID, target.ID())
	case skills.TargetRelationSelf:
		return attackerID == target.ID()
	case skills.TargetRelationFriendly:
		if attackerID == target.ID() {
			return true
		}
		return r.social.Relation(attackerID, target.ID()) == social.RelationFriendly
	case skills.TargetRelationHostile:
		return r.social.Relation(attackerID, target.ID()) == social.RelationHostile
	default:
		return false
	}
}

func findActorSnapshot(snapshot world.SceneSnapshot, actorID string) *world.ActorSnapshot {
	for i := range snapshot.Actors {
		if snapshot.Actors[i].ActorID == actorID {
			return &snapshot.Actors[i]
		}
	}
	return nil
}

// ensureScenePump 确保每个场景只会注册一个事件泵。
func (r *Runtime) ensureScenePump(zoneID, sceneID string, scene *world.Scene) {
	if scene == nil {
		return
	}
	if _, loaded := r.scenePumps.LoadOrStore(scene, struct{}{}); loaded {
		return
	}
	go func() {
		for event := range scene.Events() {
			r.dispatchSceneEvent(zoneID, sceneID, scene, event)
		}
	}()
}

// dispatchSceneEvent 将场景事件转换为连接输出。
// 这里统一按观察者收敛差量帧；只有 collector 明确失去回放窗口覆盖时，
// 才直接回退到权威快照纠偏，避免把已经不可靠的 delta 继续外发给客户端。
func (r *Runtime) dispatchSceneEvent(zoneID, sceneID string, scene *world.Scene, event world.SceneEvent) {
	r.handleCombatStateSceneEvent(zoneID, sceneID, event.Event)
	r.handleNavigationSceneEvent(zoneID, sceneID, event.Event)
	legacyEnvelope := world.NewEventEnvelope(zoneID, sceneID, scene.TickCount(), event)
	delivered := make([]string, 0, 8)
	players := r.gateway.PlayersIn(zoneID, sceneID)
	// 同一次事件派发内所有观察者共享同一份场景视图：
	// 既避免按玩家重复复制和排序整个场景，也让本次派发中各观察者基于同一个场景快照出帧。
	var syncView world.SceneSyncView
	if len(players) > 0 {
		syncView = scene.SyncView()
	}
	for _, target := range players {
		conn := target.Connection()
		if conn == nil {
			continue
		}
		visible := scene.CanObserve(target.ID(), event.Event)
		if visible {
			if err := r.sendToPlayer(target.ID(), "state_sync", "", legacyEnvelope); err != nil {
				continue
			}
			delivered = append(delivered, target.ID())
			r.recordSceneReplayDeliveryForPlayer(zoneID, sceneID, scene, event.Version, target.ID())
		}

		collector := r.ensureSceneSyncCollector(zoneID, sceneID, target.ID())
		// 派发与断线可能并发：本轮按旧玩家快照建好的收敛器，可能刚好落在断线删除之后。
		// 这里以连接为权威做二次校验，玩家已离场就只回收本次持有的那一个收敛器，
		// 避免在途派发补建出没有归属的孤儿实例，同时不误删重连生成的新收敛器。
		if playerCtx := r.gateway.Player(target.ID()); playerCtx == nil || playerCtx.Connection() == nil {
			r.deleteSceneSyncCollectorIfCurrent(target.ID(), collector)
			continue
		}
		frame, ok := collector.BuildFrame(scene, syncView)
		if !ok {
			if collector.NeedsSnapshotCorrection() {
				if r.hasObserverFrameWindow(zoneID, sceneID, target.ID()) {
					correction, err := r.buildObserverSnapshotCorrection(zoneID, sceneID, target.ID(), scene)
					if err != nil {
						continue
					}
					if err := r.sendToPlayer(target.ID(), "state_sync", "", correction); err != nil {
						continue
					}
				} else {
					snapshot, err := r.buildAuthoritativeStateSync(target.ID())
					if err != nil {
						continue
					}
					if err := r.sendToPlayer(target.ID(), "state_sync", "", snapshot); err != nil {
						continue
					}
				}
				r.resetSceneSyncCollector(zoneID, sceneID, target.ID(), scene)
			}
			continue
		}
		if err := r.sendToPlayer(target.ID(), "state_sync", "", frame); err != nil {
			continue
		}
		cursor := r.StateSyncCursor(target.ID())
		cursor.LastSentFrameVersion = frame.FrameVersion
		r.setStateSyncCursor(target.ID(), cursor)
	}
	r.recordSceneReplayDelivery(zoneID, sceneID, scene, event.Version, delivered)
}

func (r *Runtime) marshalOutbound(eventType, route string, payload interface{}) ([]byte, error) {
	return json.Marshal(outboundEvent{
		Type:    eventType,
		Route:   route,
		Payload: payload,
	})
}

func (r *Runtime) sendToPlayer(playerID, eventType, route string, payload interface{}) error {
	target := r.gateway.Player(playerID)
	if target == nil {
		return nil
	}
	conn := target.Connection()
	if conn == nil {
		return nil
	}
	buf, err := r.marshalOutbound(eventType, route, payload)
	if err != nil {
		return err
	}
	return conn.Send(buf)
}

func (r *Runtime) sendToPlayers(players []*player.Context, eventType, route string, payload interface{}) (int, error) {
	buf, err := r.marshalOutbound(eventType, route, payload)
	if err != nil {
		return 0, err
	}

	delivered := 0
	for _, target := range players {
		if target == nil {
			continue
		}
		conn := target.Connection()
		if conn == nil {
			continue
		}
		if err := conn.Send(buf); err != nil {
			return delivered, err
		}
		delivered++
	}
	return delivered, nil
}

// SceneSnapshot 返回指定场景的统一版本化快照。
func (r *Runtime) SceneSnapshot(zoneID, sceneID string) (world.SceneSnapshot, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return world.SceneSnapshot{}, errors.New("scene not found")
	}
	return scene.Snapshot(), nil
}

// SetScenePlayerCombatEnabled 设置指定场景是否允许玩家之间直接互相攻击。
// 这个入口适合把主城、安全区和准备区这类“默认禁 PVP”场景统一挂到运行时配置里。
func (r *Runtime) SetScenePlayerCombatEnabled(zoneID, sceneID string, enabled bool) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	scene.SetPlayerCombatEnabled(enabled)
	return nil
}

// AddThreat 为指定场景中的仇恨持有者追加一份目标仇恨值。
// 这个入口适合怪物 AI、脚本嘲讽和副本逻辑直接使用，避免业务层自己下沉到 Scene 内部。
func (r *Runtime) AddThreat(zoneID, sceneID, ownerID, targetID string, amount int) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	scene.AddThreat(ownerID, targetID, amount)
	return nil
}

// ThreatSnapshot 返回指定场景里某个仇恨持有者当前的仇恨快照。
// 返回值会复制底层状态，方便上层直接做调试、AI 观察和脚本判断。
func (r *Runtime) ThreatSnapshot(zoneID, sceneID, ownerID string) (map[string]int, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return nil, errors.New("scene not found")
	}
	return scene.ThreatSnapshot(ownerID), nil
}

// ClearThreat 清空指定场景里某个仇恨持有者的整张仇恨表。
// 这个入口适合怪物脱战、Boss 洗仇恨和技能脚本显式重置目标选择。
func (r *Runtime) ClearThreat(zoneID, sceneID, ownerID string) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	scene.ClearThreat(ownerID)
	return nil
}

// ResetSceneThreats 清空指定场景内所有仇恨表。
// 这个入口适合副本重置、房间关闭和整场战斗中断时统一清场。
func (r *Runtime) ResetSceneThreats(zoneID, sceneID string) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	scene.ClearAllThreats()
	return nil
}

// HighestThreatTarget 返回指定场景里某个仇恨持有者当前的最高仇恨目标 ID。
// 如果当前没有满足类别和距离约束的目标，则返回空字符串。
func (r *Runtime) HighestThreatTarget(zoneID, sceneID, ownerID string, kind world.ActorKind, maxDistance int) (string, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return "", errors.New("scene not found")
	}
	target := scene.FindHighestThreatActor(ownerID, kind, maxDistance)
	if target == nil {
		return "", nil
	}
	return target.ID(), nil
}

func (r *Runtime) configureSceneCombat(scene *world.Scene) {
	if scene == nil {
		return
	}
	scene.SetDamageCalculator(runtimeDamageCalculator{runtime: r})
	r.ensureSceneBuffDriver(scene)
}

func (r *Runtime) resolveConnectionConflict(ctx context.Context, playerID string, incoming connection.Connection) error {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return nil
	}
	current := playerCtx.Connection()
	if current == nil || incoming == nil || current.ID() == incoming.ID() {
		return nil
	}

	policy := r.ConflictPolicy()
	if policy == nil {
		policy = ReplaceConnectionPolicy{}
	}
	decision, err := policy.Resolve(ctx, ConnectionConflict{
		PlayerID:     playerID,
		CurrentConn:  current,
		IncomingConn: incoming,
	})
	if err != nil {
		return err
	}
	switch decision {
	case ConflictDecisionReplace:
		r.metricInc("conflict_replace_total")
		r.logEvent(LogLevelWarn, "connection_conflict_replace", playerID, "", "", "replaced old connection", map[string]string{
			"currentConnectionId":  current.ID(),
			"incomingConnectionId": incoming.ID(),
		})
		r.auditEvent("connection_conflict_replace", playerID, "", "", map[string]string{
			"currentConnectionId":  current.ID(),
			"incomingConnectionId": incoming.ID(),
		})
		return r.gateway.Disconnect(current.ID())
	case ConflictDecisionReject:
		r.metricInc("conflict_reject_total")
		r.logEvent(LogLevelWarn, "connection_conflict_reject", playerID, "", "", "rejected incoming connection", map[string]string{
			"currentConnectionId":  current.ID(),
			"incomingConnectionId": incoming.ID(),
		})
		r.auditEvent("connection_conflict_reject", playerID, "", "", map[string]string{
			"currentConnectionId":  current.ID(),
			"incomingConnectionId": incoming.ID(),
		})
		return ErrConnectionConflictRejected
	default:
		r.metricInc("conflict_reject_total")
		return ErrConnectionConflictRejected
	}
}

func (r *Runtime) provisionInstance(instance matchmaking.Instance) (matchmaking.Instance, error) {
	if err := r.ensureProvisionPlayersAvailable(instance.PlayerIDs); err != nil {
		return matchmaking.Instance{}, err
	}
	zone := r.world.Zone(instance.ZoneID)
	if zone == nil {
		return matchmaking.Instance{}, errors.New("zone not found")
	}
	template := zone.Scene(instance.SceneTemplateID)
	if template == nil {
		return matchmaking.Instance{}, errors.New("scene template not found")
	}

	sceneID := fmt.Sprintf("%s-%s", instance.SceneTemplateID, instance.ID)
	instanceScene := world.NewScene(sceneID, template.TickInterval())
	// 副本实例需要继承模板场景的静态导航图，才能保证玩家 MoveTo、怪物寻路和重置回位都沿同一份权威格子定义运行。
	// 但没有配置导航图的模板不能硬塞一张 0x0 空图，否则普通移动会被误判为全部不可走。
	if grid := template.NavigationGrid(); grid.Width > 0 && grid.Height > 0 {
		instanceScene.SetNavigationGrid(grid)
	}
	instanceScene.SetPlayerSpawnPoints(template.PlayerSpawnPoints())
	blueprint := buildInstanceSceneBlueprint(template)
	if err := attachInstanceSceneBlueprint(zone, instanceScene, blueprint); err != nil {
		return matchmaking.Instance{}, err
	}
	r.instanceSceneBlueprints.set(instance.ID, blueprint)
	// 副本实例默认继承模板场景的复活策略，避免每个实例都重复配置墓地或安全区落点。
	r.inheritSceneReviveDestination(instance.ZoneID, instance.SceneTemplateID, sceneID)
	// 副本实例默认继承模板场景的重置回位策略，避免业务每次实例化都重新设置一次。
	r.inheritSceneInstanceResetPlayerPlacement(instance.ZoneID, instance.SceneTemplateID, sceneID)
	r.ensureScenePump(instance.ZoneID, sceneID, instanceScene)
	if err := r.startManagedScene(instanceScene); err != nil {
		return matchmaking.Instance{}, err
	}

	for _, playerID := range instance.PlayerIDs {
		if _, err := r.TransferPlayer(playerID, instance.ZoneID, sceneID); err != nil {
			return matchmaking.Instance{}, err
		}
	}
	return r.matchmaking.ActivateInstance(instance.ID, sceneID)
}

func (r *Runtime) ensureProvisionPlayersAvailable(playerIDs []string) error {
	for _, playerID := range playerIDs {
		if r.Player(playerID) == nil {
			return errors.New("player not found")
		}
	}
	return nil
}

func (r *Runtime) cleanupProvisioningFailure(instance matchmaking.Instance) {
	if instance.ID == "" {
		return
	}
	sceneID := fmt.Sprintf("%s-%s", instance.SceneTemplateID, instance.ID)
	r.cleanupInstanceSceneArtifacts(instance.ID, instance.ZoneID, sceneID)
	_ = r.matchmaking.RemoveInstance(instance.ID)
}

func (r *Runtime) cleanupInstanceSceneArtifacts(instanceID, zoneID, sceneID string) {
	if zone := r.world.Zone(zoneID); zone != nil {
		if scene := zone.Scene(sceneID); scene != nil {
			if cancel, ok := r.sceneCancels.Load(scene); ok {
				if stop, ok := cancel.(context.CancelFunc); ok && stop != nil {
					stop()
				}
				r.sceneCancels.Delete(scene)
			}
			r.scenePumps.Delete(scene)
			r.sceneNavigationDrivers.Delete(scene)
			r.sceneBuffDrivers.Delete(scene)
			r.sceneSwarmCombatDrivers.Delete(scene)
		}
		zone.RemoveScene(sceneID)
	}
	r.instanceSceneBlueprints.delete(instanceID)
	r.clearSceneCombatFormulaBindings(zoneID, sceneID)
	r.ClearSceneReviveDestination(zoneID, sceneID)
	r.ClearSceneInstanceResetPlayerPlacement(zoneID, sceneID)
	// 场景销毁后该场景内玩家的观察者收敛器同步释放，避免跟随已删除场景长期驻留。
	r.deleteSceneSyncCollectorsForScene(zoneID, sceneID)

	r.sceneReplayMu.Lock()
	delete(r.sceneReplayWindows, sceneReplayKey(zoneID, sceneID))
	r.sceneReplayMu.Unlock()
}

func attachInstanceSceneBlueprint(zone *world.Zone, scene *world.Scene, blueprint instanceSceneBlueprint) error {
	if zone == nil || scene == nil {
		return errors.New("instance scene attach target is nil")
	}
	prepared, err := prepareInstanceSceneBlueprint(blueprint)
	if err != nil {
		return err
	}
	zone.AddScene(scene)
	if err := applyPreparedInstanceSceneBlueprint(scene, prepared); err != nil {
		zone.RemoveScene(scene.ID())
		return err
	}
	return nil
}

func (r *Runtime) broadcastInstanceClosed(instance matchmaking.Instance, progress instances.Progress) error {
	payload := struct {
		InstanceID    string                 `json:"instanceId"`
		ZoneID        string                 `json:"zoneId"`
		SceneID       string                 `json:"sceneId"`
		CombatContext string                 `json:"combatContext,omitempty"`
		Status        instances.Status       `json:"status"`
		CloseResult   *instances.CloseResult `json:"closeResult,omitempty"`
	}{
		InstanceID:    instance.ID,
		ZoneID:        instance.ZoneID,
		SceneID:       instance.SceneID,
		CombatContext: instanceProgressCombatContext(progress),
		Status:        progress.Status,
		CloseResult:   progress.CloseResult,
	}
	for _, playerID := range instance.PlayerIDs {
		if err := r.sendToPlayer(playerID, "broadcast", "instance.closed", payload); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) broadcastInstanceReset(instance matchmaking.Instance, progress instances.Progress) error {
	_, err := r.broadcast.Scene(instance.ZoneID, instance.SceneID, "instance.reset", struct {
		InstanceID    string           `json:"instanceId"`
		ZoneID        string           `json:"zoneId"`
		SceneID       string           `json:"sceneId"`
		CombatContext string           `json:"combatContext,omitempty"`
		Status        instances.Status `json:"status"`
		CurrentWave   int              `json:"currentWave"`
		TotalWaves    int              `json:"totalWaves"`
		BossID        string           `json:"bossId,omitempty"`
	}{
		InstanceID:    instance.ID,
		ZoneID:        instance.ZoneID,
		SceneID:       instance.SceneID,
		CombatContext: progress.CombatContext,
		Status:        progress.Status,
		CurrentWave:   progress.CurrentWave,
		TotalWaves:    progress.TotalWaves,
		BossID:        progress.BossID,
	})
	return err
}

func defaultInstanceCloseReason(progress instances.Progress) instances.CloseReason {
	if progress.CloseResult != nil && progress.CloseResult.Reason != "" {
		return progress.CloseResult.Reason
	}
	switch progress.Status {
	case instances.StatusDefeat:
		return instances.CloseReasonFailed
	case instances.StatusVictory:
		return instances.CloseReasonCompleted
	default:
		return instances.CloseReasonAborted
	}
}

func (r *Runtime) resolveCombatFormulaProfile(scene *world.Scene, attacker, target *world.SceneActor) CombatFormulaProfile {
	if r == nil {
		return CombatFormulaProfile{}
	}
	profiles := r.CombatFormulaProfiles()
	profile := profiles.Default

	if zoneID, sceneID, ok := r.resolveCombatSceneContext(scene, attacker, target); ok {
		if sceneProfile, ok := r.SceneCombatFormulaProfile(zoneID, sceneID); ok {
			return mergeCombatFormulaProfiles(profile, sceneProfile)
		}
		if contextID, ok := r.SceneCombatFormulaContext(zoneID, sceneID); ok {
			if contextProfile, ok := r.CombatFormulaContextProfile(contextID); ok {
				return mergeCombatFormulaProfiles(profile, contextProfile)
			}
		}
	}

	switch combatFormulaContextForActors(attacker, target) {
	case CombatFormulaContextPVP:
		return mergeCombatFormulaProfiles(profile, profiles.PVP)
	case CombatFormulaContextPVE:
		return mergeCombatFormulaProfiles(profile, profiles.PVE)
	default:
		return profile
	}
}

func (r *Runtime) resolveCombatSceneContext(scene *world.Scene, attacker, target *world.SceneActor) (string, string, bool) {
	sceneID := ""
	if scene != nil {
		sceneID = scene.ID()
	}
	if attacker != nil && attacker.Player() != nil {
		zoneID, actorSceneID := attacker.Player().Location()
		if zoneID != "" && (sceneID == "" || actorSceneID == sceneID) {
			if sceneID == "" {
				sceneID = actorSceneID
			}
			return zoneID, sceneID, true
		}
	}
	if target != nil && target.Player() != nil {
		zoneID, actorSceneID := target.Player().Location()
		if zoneID != "" && (sceneID == "" || actorSceneID == sceneID) {
			if sceneID == "" {
				sceneID = actorSceneID
			}
			return zoneID, sceneID, true
		}
	}
	if sceneID == "" || r.world == nil {
		return "", "", false
	}
	for _, zone := range r.world.Zones() {
		if zone == nil || zone.Scene(sceneID) != scene {
			continue
		}
		return zone.ID(), sceneID, true
	}
	return "", "", false
}

func combatFormulaContextForActors(attacker, target *world.SceneActor) string {
	if attacker != nil && attacker.Kind() == world.ActorKindPlayer && target != nil && target.Kind() == world.ActorKindPlayer {
		return CombatFormulaContextPVP
	}
	if attacker != nil || target != nil {
		return CombatFormulaContextPVE
	}
	return CombatFormulaContextDefault
}

func mergeCombatFormulaProfiles(base CombatFormulaProfile, override CombatFormulaProfile) CombatFormulaProfile {
	base.FinalDamageRateBonus += override.FinalDamageRateBonus
	base.DamageTakenRateBonus += override.DamageTakenRateBonus
	base.DamageReduceRateBonus += override.DamageReduceRateBonus
	base.FinalHealRateBonus += override.FinalHealRateBonus
	base.HealTakenRateBonus += override.HealTakenRateBonus
	base.HealReduceRateBonus += override.HealReduceRateBonus
	return base
}

func sceneCombatProfileKey(zoneID, sceneID string) string {
	return zoneID + "/" + sceneID
}

func (r *Runtime) clearSceneCombatFormulaBindings(zoneID, sceneID string) {
	if zoneID == "" || sceneID == "" {
		return
	}
	key := sceneCombatProfileKey(zoneID, sceneID)
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sceneCombatProfiles, key)
	delete(r.sceneCombatContexts, key)
}

func combatTagsToStrings(tags []world.CombatTag) []string {
	if len(tags) == 0 {
		return nil
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag == "" {
			continue
		}
		out = append(out, string(tag))
	}
	return out
}

// instanceProgressCombatContext 返回实例结果链路当前可复用的战斗上下文。
// 它优先使用更贴近最终结果的结构化字段，避免上层消费者再去推断应该读哪一层。
func instanceProgressCombatContext(progress instances.Progress) string {
	if progress.CloseResult != nil && progress.CloseResult.CombatContext != "" {
		return progress.CloseResult.CombatContext
	}
	if progress.BossResult != nil && progress.BossResult.CombatContext != "" {
		return progress.BossResult.CombatContext
	}
	return progress.CombatContext
}

// buildDefaultInstanceLootContext 把实例元数据和流程结果收敛成默认掉落上下文。
// 默认语义优先覆盖 MMO 高频场景：击杀者归属、队伍优先顺序，以及实例/房间级结构化标签。
func buildDefaultInstanceLootContext(instance matchmaking.Instance, progress instances.Progress) loot.Context {
	ownerPlayerID := instanceLootOwnerPlayerID(progress)
	ctx := loot.Context{
		SourceType:        "instance",
		SourceID:          instance.ID,
		CombatContext:     instanceProgressCombatContext(progress),
		CombatTags:        append([]string(nil), progress.BossResultTags...),
		Tags:              buildDefaultInstanceLootTags(instance, progress),
		OwnerPlayerID:     ownerPlayerID,
		EligiblePlayerIDs: append([]string(nil), instance.PlayerIDs...),
		PriorityPlayerIDs: buildInstanceLootPriorityPlayerIDs(instance.PlayerIDs, ownerPlayerID),
		Stage:             progress.CurrentWave,
	}
	if progress.BossID != "" {
		ctx.SourceType = "boss"
		ctx.SourceID = progress.BossID
	}
	return ctx
}

// mergeLootContexts 把实例默认掉落上下文与调用方补充参数合并成最终输入。
// 规则是“实例结果提供默认值，调用方只覆盖自己关心的字段”，这样 API 保持简单且不丢通用语义。
func mergeLootContexts(base, override loot.Context) loot.Context {
	out := loot.Context{
		SourceType:        base.SourceType,
		SourceID:          base.SourceID,
		CombatContext:     base.CombatContext,
		CombatTags:        append([]string(nil), base.CombatTags...),
		Tags:              cloneStringMap(base.Tags),
		OwnerPlayerID:     base.OwnerPlayerID,
		EligiblePlayerIDs: append([]string(nil), base.EligiblePlayerIDs...),
		PriorityPlayerIDs: append([]string(nil), base.PriorityPlayerIDs...),
		AllocationMode:    base.AllocationMode,
		PickupRule:        base.PickupRule,
		FirstClear:        base.FirstClear,
		Stage:             base.Stage,
		ExtraRolls:        base.ExtraRolls,
	}
	if override.SourceType != "" {
		out.SourceType = override.SourceType
	}
	if override.SourceID != "" {
		out.SourceID = override.SourceID
	}
	if override.CombatContext != "" {
		out.CombatContext = override.CombatContext
	}
	if len(override.CombatTags) > 0 {
		out.CombatTags = append([]string(nil), override.CombatTags...)
	}
	if len(override.Tags) > 0 {
		if out.Tags == nil {
			out.Tags = map[string]string{}
		}
		for key, value := range override.Tags {
			out.Tags[key] = value
		}
	}
	if override.OwnerPlayerID != "" {
		out.OwnerPlayerID = override.OwnerPlayerID
	}
	if len(override.EligiblePlayerIDs) > 0 {
		out.EligiblePlayerIDs = append([]string(nil), override.EligiblePlayerIDs...)
	}
	if len(override.PriorityPlayerIDs) > 0 {
		out.PriorityPlayerIDs = append([]string(nil), override.PriorityPlayerIDs...)
	}
	if override.AllocationMode != "" {
		out.AllocationMode = override.AllocationMode
	}
	if override.PickupRule != "" {
		out.PickupRule = override.PickupRule
	}
	if override.FirstClear {
		out.FirstClear = true
	}
	if override.Stage > 0 {
		out.Stage = override.Stage
	}
	if override.ExtraRolls != 0 {
		out.ExtraRolls = override.ExtraRolls
	}
	return out
}

func instanceLootOwnerPlayerID(progress instances.Progress) string {
	if progress.BossResult != nil && progress.BossResult.FinisherID != "" {
		return progress.BossResult.FinisherID
	}
	return ""
}

func buildDefaultInstanceLootTags(instance matchmaking.Instance, progress instances.Progress) map[string]string {
	tags := map[string]string{
		"instanceId":     instance.ID,
		"instanceStatus": string(progress.Status),
		"zoneId":         instance.ZoneID,
	}
	if instance.SceneID != "" {
		tags["sceneId"] = instance.SceneID
	}
	if progress.BossID != "" {
		tags["bossId"] = progress.BossID
	}
	if progress.CloseResult != nil && progress.CloseResult.Reason != "" {
		tags["closeReason"] = string(progress.CloseResult.Reason)
	}
	return tags
}

func buildInstanceLootPriorityPlayerIDs(playerIDs []string, ownerPlayerID string) []string {
	ordered := make([]string, 0, len(playerIDs)+1)
	if ownerPlayerID != "" {
		ordered = append(ordered, ownerPlayerID)
	}
	ordered = append(ordered, playerIDs...)
	return uniqueRuntimeStrings(ordered)
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

func uniqueRuntimeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	if len(unique) == 0 {
		return nil
	}
	return unique
}

func (r *Runtime) startManagedScene(scene *world.Scene) error {
	if scene == nil {
		return nil
	}

	r.mu.Lock()
	sceneCtx := r.sceneRootCtx
	started := r.started && !r.stopped
	r.mu.Unlock()

	if !started || sceneCtx == nil {
		return nil
	}
	childCtx, cancel := context.WithCancel(sceneCtx)
	if err := scene.Start(childCtx); err != nil {
		cancel()
		return err
	}
	r.sceneCancels.Store(scene, cancel)
	return nil
}
