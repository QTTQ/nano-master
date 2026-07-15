package app

import (
	"context"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/achievements"
	"github.com/QTTQ/nano-master/auction"
	"github.com/QTTQ/nano-master/broadcast"
	"github.com/QTTQ/nano-master/buffs"
	"github.com/QTTQ/nano-master/chat"
	"github.com/QTTQ/nano-master/economy"
	"github.com/QTTQ/nano-master/equipment"
	"github.com/QTTQ/nano-master/gm"
	"github.com/QTTQ/nano-master/guild"
	"github.com/QTTQ/nano-master/instances"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/loot"
	"github.com/QTTQ/nano-master/mail"
	"github.com/QTTQ/nano-master/matchmaking"
	"github.com/QTTQ/nano-master/quests"
	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/social"
	"github.com/QTTQ/nano-master/stats"
	"github.com/QTTQ/nano-master/trade"
	"github.com/QTTQ/nano-master/warehouse"
	"github.com/QTTQ/nano-master/world"
)

// App 是 MMO 服务端进程的组合根。
type App struct {
	cfg         Config
	runtime     *rt.Runtime
	runtimeOnce sync.Once
}

// runtimeOrCreate 统一零值 App 的运行时初始化，避免并发调用创建多个实例。
func (a *App) runtimeOrCreate() *rt.Runtime {
	a.runtimeOnce.Do(func() {
		if a.runtime == nil {
			a.runtime = rt.New()
		}
	})
	return a.runtime
}

// New 创建应用实例。
func New(cfg Config) *App {
	return &App{
		cfg:     cfg,
		runtime: rt.New(),
	}
}

// Start 启动应用。
func (a *App) Start(ctx context.Context) error {
	return a.runtimeOrCreate().Start(ctx)
}

// Stop 停止应用。
func (a *App) Stop(ctx context.Context) error {
	if a.runtime == nil {
		return nil
	}
	return a.runtime.Stop(ctx)
}

// Done 返回应用停止信号。
func (a *App) Done() <-chan struct{} {
	if a.runtime == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return a.runtime.Done()
}

// Runtime 返回应用持有的运行时实例。
func (a *App) Runtime() *rt.Runtime {
	return a.runtimeOrCreate()
}

// Inventory 返回应用持有的背包服务。
func (a *App) Inventory() *inventory.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Inventory()
}

// Mail 返回应用持有的邮件服务。
func (a *App) Mail() *mail.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Mail()
}

// SendMail 向指定玩家直接投递一封邮件。
func (a *App) SendMail(playerID string, message mail.Message) (mail.Message, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SendMail(playerID, message)
}

// SendTemplateMail 向指定玩家投递一封模板邮件。
func (a *App) SendTemplateMail(playerID string, template mail.Template, data mail.TemplateData) (mail.Message, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SendTemplateMail(playerID, template, data)
}

// SendTemplateMailByID 按模板 ID 向指定玩家投递一封模板邮件。
func (a *App) SendTemplateMailByID(playerID, templateID string, data mail.TemplateData) (mail.Message, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SendTemplateMailByID(playerID, templateID, data)
}

// SendBatchMail 向多个玩家批量投递同一封邮件。
func (a *App) SendBatchMail(playerIDs []string, message mail.Message) ([]mail.Message, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SendBatchMail(playerIDs, message)
}

// Equipment 返回应用持有的装备栏服务。
func (a *App) Equipment() *equipment.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Equipment()
}

// EquipItem 根据物品绑定的模板自动推导槽位并完成穿戴。
func (a *App) EquipItem(playerID, itemID string) (equipment.Entry, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.EquipItem(playerID, itemID)
}

// ReplaceEquipment 把指定槽位中的旧装备替换成一件新装备。
func (a *App) ReplaceEquipment(playerID, slot, itemID string) (equipment.Entry, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ReplaceEquipment(playerID, slot, itemID)
}

// Warehouse 返回应用持有的仓库服务。
func (a *App) Warehouse() *warehouse.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Warehouse()
}

// Broadcast 返回应用持有的广播服务。
func (a *App) Broadcast() *broadcast.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Broadcast()
}

// Chat 返回应用持有的聊天频道服务。
func (a *App) Chat() *chat.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Chat()
}

// Social 返回应用持有的组队与关系服务。
func (a *App) Social() *social.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Social()
}

// CreateParty 创建一个基础队伍。
func (a *App) CreateParty(leaderID string, memberIDs ...string) (social.Party, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CreateParty(leaderID, memberIDs...)
}

// AddPartyMember 把一个成员加入现有队伍。
func (a *App) AddPartyMember(partyID, playerID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AddPartyMember(partyID, playerID)
}

// TransferPartyLeadership 把队伍队长身份转移给另一个现有成员。
func (a *App) TransferPartyLeadership(partyID, leaderID, newLeaderID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.TransferPartyLeadership(partyID, leaderID, newLeaderID)
}

// KickPartyMember 让队长把一个成员移出队伍。
func (a *App) KickPartyMember(partyID, leaderID, playerID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.KickPartyMember(partyID, leaderID, playerID)
}

// LeaveParty 让一个玩家主动离开自己当前所在的队伍。
func (a *App) LeaveParty(playerID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.LeaveParty(playerID)
}

// InviteToParty 由队长向目标玩家发起一条待确认的组队邀请。
func (a *App) InviteToParty(partyID, leaderID, targetPlayerID string) (social.PartyInvite, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.InviteToParty(partyID, leaderID, targetPlayerID)
}

// AcceptPartyInvite 由目标玩家接受一条组队邀请。
func (a *App) AcceptPartyInvite(inviteID, playerID string) (social.Party, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AcceptPartyInvite(inviteID, playerID)
}

// RejectPartyInvite 由目标玩家拒绝一条组队邀请。
func (a *App) RejectPartyInvite(inviteID, playerID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.RejectPartyInvite(inviteID, playerID)
}

// ApplyToParty 让玩家向指定队伍提交一条待确认的入队申请。
func (a *App) ApplyToParty(partyID, playerID string) (social.PartyApplication, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ApplyToParty(partyID, playerID)
}

// AcceptPartyApplication 由队长接受一条入队申请。
func (a *App) AcceptPartyApplication(applicationID, leaderID string) (social.Party, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AcceptPartyApplication(applicationID, leaderID)
}

// RejectPartyApplication 由队长拒绝一条入队申请。
func (a *App) RejectPartyApplication(applicationID, leaderID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.RejectPartyApplication(applicationID, leaderID)
}

// QueueMatch 把单人或队伍加入指定匹配队列。
func (a *App) QueueMatch(queueID string, playerIDs ...string) (matchmaking.Ticket, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueueMatch(queueID, playerIDs...)
}

// QueuedMatch 返回指定玩家当前所在的排队票据。
func (a *App) QueuedMatch(playerID string) (matchmaking.Ticket, bool) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueuedMatch(playerID)
}

// CancelMatch 取消指定玩家当前所在的排队票据。
func (a *App) CancelMatch(playerID string) (matchmaking.Ticket, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CancelMatch(playerID)
}

// ExpireQueuedMatches 清理等待超时的排队票据。
func (a *App) ExpireQueuedMatches(now time.Time, timeout time.Duration) ([]matchmaking.Ticket, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExpireQueuedMatches(now, timeout)
}

// MatchmakeWithConfirmation 从队列里挑出一组玩家并进入入场确认流。
func (a *App) MatchmakeWithConfirmation(queueID string, profile matchmaking.MatchProfile) (matchmaking.Instance, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.MatchmakeWithConfirmation(queueID, profile)
}

// ConfirmMatchEntry 确认一个玩家接受本次匹配结果。
func (a *App) ConfirmMatchEntry(playerID, instanceID string) (matchmaking.Instance, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ConfirmMatchEntry(playerID, instanceID)
}

// RejectMatchEntry 拒绝当前匹配结果，并按需把原整票重新排回原队列。
func (a *App) RejectMatchEntry(playerID, instanceID string, requeue bool) (matchmaking.Ticket, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.RejectMatchEntry(playerID, instanceID, requeue)
}

// SetInstanceEncounterScript 为指定副本模板注册统一战斗脚本。
// 当 sceneTemplateID 为空时，这份脚本会作为默认脚本，服务所有未命中专属模板的实例。
func (a *App) SetInstanceEncounterScript(sceneTemplateID string, script rt.InstanceEncounterScript) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetInstanceEncounterScript(sceneTemplateID, script)
}

// DeleteInstanceEncounterScript 删除指定副本模板上的统一战斗脚本。
func (a *App) DeleteInstanceEncounterScript(sceneTemplateID string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.DeleteInstanceEncounterScript(sceneTemplateID)
}

// StartInstanceEncounter 为一个已经创建好的实例启动波次流程。
func (a *App) StartInstanceEncounter(instanceID string, cfg instances.Config) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.StartInstanceEncounter(instanceID, cfg)
}

// AdvanceInstanceWave 推进指定实例的一波进度。
func (a *App) AdvanceInstanceWave(instanceID string) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AdvanceInstanceWave(instanceID)
}

// CompleteInstanceBoss 结束指定实例的 Boss 阶段，并把结果奖励发给实例成员。
func (a *App) CompleteInstanceBoss(instanceID, bossID string, reward economy.Reward) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompleteInstanceBoss(instanceID, bossID, reward)
}

// CompleteInstanceBossWithResult 结束指定实例的 Boss 阶段，并记录结构化结算结果。
func (a *App) CompleteInstanceBossWithResult(instanceID string, result instances.BossResult, reward economy.Reward) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompleteInstanceBossWithResult(instanceID, result, reward)
}

// BroadcastInstanceResult 向实例内当前在线玩家广播一次标准结果载荷。
func (a *App) BroadcastInstanceResult(instanceID string) (int, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.BroadcastInstanceResult(instanceID)
}

// CloseInstanceRoom 关闭一个已经结束的实例房间，并把成员迁回目标场景。
func (a *App) CloseInstanceRoom(instanceID, zoneID, sceneID string) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CloseInstanceRoom(instanceID, zoneID, sceneID)
}

// CloseInstanceRoomWithResult 关闭一个已经结束的实例房间，并写入结构化关闭结果。
func (a *App) CloseInstanceRoomWithResult(instanceID string, result instances.CloseResult) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CloseInstanceRoomWithResult(instanceID, result)
}

// Stats 返回应用持有的角色属性服务。
func (a *App) Stats() *stats.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Stats()
}

// Skills 返回应用持有的技能与快捷栏服务。
func (a *App) Skills() *skills.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Skills()
}

// Buffs 返回应用持有的 Buff / 状态效果服务。
func (a *App) Buffs() *buffs.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Buffs()
}

// Quests 返回应用持有的任务服务。
func (a *App) Quests() *quests.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Quests()
}

// Achievements 返回应用持有的成就服务。
func (a *App) Achievements() *achievements.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Achievements()
}

// Economy 返回应用持有的奖励与货币服务。
func (a *App) Economy() *economy.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Economy()
}

// Loot 返回应用持有的掉落表与掉落结算服务。
func (a *App) Loot() *loot.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Loot()
}

// Trade 返回应用持有的玩家交易服务。
func (a *App) Trade() *trade.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Trade()
}

// Auction 返回应用持有的拍卖行服务。
func (a *App) Auction() *auction.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Auction()
}

// Guild 返回应用持有的公会服务。
func (a *App) Guild() *guild.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Guild()
}

// CreateGuild 创建一个基础公会。
func (a *App) CreateGuild(name, leaderID string, memberIDs ...string) (guild.Guild, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CreateGuild(name, leaderID, memberIDs...)
}

// AddGuildMember 把一个成员直接加入公会。
func (a *App) AddGuildMember(guildID, playerID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AddGuildMember(guildID, playerID)
}

// ApplyToGuild 让玩家提交一条待审批的入会申请。
func (a *App) ApplyToGuild(guildID, playerID string) (guild.Application, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ApplyToGuild(guildID, playerID)
}

// ApproveGuildApplication 审批通过一条公会入会申请。
func (a *App) ApproveGuildApplication(applicationID, actorID string) (guild.Guild, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ApproveGuildApplication(applicationID, actorID)
}

// RejectGuildApplication 拒绝一条公会入会申请。
func (a *App) RejectGuildApplication(applicationID, actorID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.RejectGuildApplication(applicationID, actorID)
}

// SetGuildRoleByActor 按操作者身份调整指定成员的公会职位。
func (a *App) SetGuildRoleByActor(guildID, actorID, playerID string, role guild.Role) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SetGuildRoleByActor(guildID, actorID, playerID, role)
}

// GM 返回应用持有的 GM 指令服务。
func (a *App) GM() *gm.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.GM()
}

// SetLogger 设置应用运行时日志器。
func (a *App) SetLogger(logger rt.Logger) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetLogger(logger)
}

// Metrics 返回应用运行时指标集合。
func (a *App) Metrics() *rt.Metrics {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Metrics()
}

// SetAuditSink 设置应用运行时审计接收器。
func (a *App) SetAuditSink(sink rt.AuditSink) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetAuditSink(sink)
}

// Diagnostics 返回应用运行时排障快照。
func (a *App) Diagnostics() rt.RuntimeDiagnostics {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Diagnostics()
}

// CombatStateRecoveryPolicy 返回应用当前采用的战斗态恢复边界。
// 这个入口适合接入层、GM 和排障工具快速确认断线恢复会保留或清理哪些战斗瞬时态。
func (a *App) CombatStateRecoveryPolicy() rt.CombatStateRecoveryPolicy {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CombatStateRecoveryPolicy()
}

// CombatStageView 返回指定玩家当前的轻量战斗阶段视图。
// 这个入口适合业务层和 GM 工具直接读取当前阶段与最近一次迁移，而不必消费完整战斗快照。
func (a *App) CombatStageView(playerID string) rt.CombatStageView {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CombatStageView(playerID)
}

// SceneCombatStageViews 返回指定场景内所有在线玩家的轻量战斗阶段视图。
func (a *App) SceneCombatStageViews(zoneID, sceneID string) []rt.CombatStageView {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SceneCombatStageViews(zoneID, sceneID)
}

// SceneCombatSummary 返回指定场景最近战斗态的最小聚合摘要。
// 这个入口适合客户端观战、GM 排障和团战调试直接读取。
func (a *App) SceneCombatSummary(zoneID, sceneID string, limit int) (rt.SceneCombatSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SceneCombatSummary(zoneID, sceneID, limit)
}

// BuildCombatStateSnapshot 返回指定玩家当前的完整战斗快照。
// 这个入口适合重连同步、调试和测试直接读取控制态、施法态与冷却态。
func (a *App) BuildCombatStateSnapshot(playerID string) rt.CombatStateSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.BuildCombatStateSnapshot(playerID)
}

// RegisterCombatDebugGMCommands 注册最小战斗调试 GM 指令集。
// 这个入口让业务层可以直接启用“读玩家战斗态”和“读场景战斗摘要”两条常用排障命令。
func (a *App) RegisterCombatDebugGMCommands() error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.RegisterCombatDebugGMCommands()
}

// AddThreat 为指定场景中的仇恨持有者追加一份目标仇恨值。
func (a *App) AddThreat(zoneID, sceneID, ownerID, targetID string, amount int) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AddThreat(zoneID, sceneID, ownerID, targetID, amount)
}

// FailInstanceEncounter 把一个进行中的实例战斗标记为失败。
func (a *App) FailInstanceEncounter(instanceID, reason string) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.FailInstanceEncounter(instanceID, reason)
}

// ResetInstanceEncounter 把一个实例流程原地重置回首波进行中状态。
func (a *App) ResetInstanceEncounter(instanceID string) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ResetInstanceEncounter(instanceID)
}

// SetSceneInstanceResetPlayerPlacement 设置某个场景在副本重置时的玩家回位策略。
func (a *App) SetSceneInstanceResetPlayerPlacement(zoneID, sceneID string, policy rt.InstanceResetPlayerPlacementPolicy) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetSceneInstanceResetPlayerPlacement(zoneID, sceneID, policy)
}

// ClearSceneInstanceResetPlayerPlacement 清理某个场景在副本重置时的玩家回位策略。
func (a *App) ClearSceneInstanceResetPlayerPlacement(zoneID, sceneID string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.ClearSceneInstanceResetPlayerPlacement(zoneID, sceneID)
}

// SceneInstanceResetPlayerPlacement 返回某个场景当前配置的副本重置玩家回位策略。
func (a *App) SceneInstanceResetPlayerPlacement(zoneID, sceneID string) (rt.InstanceResetPlayerPlacementPolicy, bool) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SceneInstanceResetPlayerPlacement(zoneID, sceneID)
}

// AbortInstanceRoom 中断一个实例房间，并把成员迁回目标场景。
func (a *App) AbortInstanceRoom(instanceID, zoneID, sceneID, reason string) (instances.Progress, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AbortInstanceRoom(instanceID, zoneID, sceneID, reason)
}

// ThreatSnapshot 返回指定场景里某个仇恨持有者当前的仇恨快照。
func (a *App) ThreatSnapshot(zoneID, sceneID, ownerID string) (map[string]int, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ThreatSnapshot(zoneID, sceneID, ownerID)
}

// ClearThreat 清空指定场景里某个仇恨持有者的整张仇恨表。
func (a *App) ClearThreat(zoneID, sceneID, ownerID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ClearThreat(zoneID, sceneID, ownerID)
}

// ResetSceneThreats 清空指定场景内所有仇恨表。
func (a *App) ResetSceneThreats(zoneID, sceneID string) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ResetSceneThreats(zoneID, sceneID)
}

// HighestThreatTarget 返回指定场景里某个仇恨持有者当前的最高仇恨目标 ID。
func (a *App) HighestThreatTarget(zoneID, sceneID, ownerID string, kind world.ActorKind, maxDistance int) (string, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.HighestThreatTarget(zoneID, sceneID, ownerID, kind, maxDistance)
}

// SetScenePlayerCombatEnabled 设置指定场景是否允许玩家之间直接互相攻击。
func (a *App) SetScenePlayerCombatEnabled(zoneID, sceneID string, enabled bool) error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SetScenePlayerCombatEnabled(zoneID, sceneID, enabled)
}

// LastCombatStateTransition 返回指定玩家最近一次结构化战斗阶段迁移。
func (a *App) LastCombatStateTransition(playerID string) *rt.CombatStateTransition {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.LastCombatStateTransition(playerID)
}

// CombatRelation 返回当前运行时里攻击者与目标之间的战斗关系裁定结果。
func (a *App) CombatRelation(attackerID, targetID string) (rt.CombatRelationDecision, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CombatRelation(attackerID, targetID)
}

// ExportStateSyncWorldRisk 导出默认主题的 world 级同步风险快照。
func (a *App) ExportStateSyncWorldRisk() rt.StateSyncWorldRiskSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportStateSyncWorldRisk()
}

// ExportStateSyncWorldRiskPreset 导出指定主题的 world 级同步风险快照。
func (a *App) ExportStateSyncWorldRiskPreset(preset string) rt.StateSyncWorldRiskSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportStateSyncWorldRiskPreset(preset)
}

// SetStateSyncHealthTrendWindowSize 设置同步健康趋势窗口大小。
func (a *App) SetStateSyncHealthTrendWindowSize(size int) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetStateSyncHealthTrendWindowSize(size)
}

// CaptureStateSyncHealthTrend 导出并记录一次同步健康趋势快照。
func (a *App) CaptureStateSyncHealthTrend(preset string) rt.StateSyncHealthSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CaptureStateSyncHealthTrend(preset)
}

// StateSyncHealthTrend 返回指定主题预设最近几次同步健康快照的趋势窗口。
func (a *App) StateSyncHealthTrend(preset string) rt.StateSyncHealthTrendWindow {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.StateSyncHealthTrend(preset)
}

// ExportCombatAttackObservationRules 导出当前攻击观测规则表。
// 这个入口让业务层和 GM 工具不必依赖 runtime 内部实现，也能直接查看主语义优先级和原因类型映射。
func (a *App) ExportCombatAttackObservationRules() []rt.CombatAttackObservationRuleView {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportCombatAttackObservationRules()
}

// ValidateCombatAttackObservationRules 校验当前攻击观测规则表。
// 这个入口适合启动自检、测试守护或排障工具快速确认核心战斗观测规则没有分裂。
func (a *App) ValidateCombatAttackObservationRules() error {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ValidateCombatAttackObservationRules()
}

// ExportCombatAttackObservationRuleSnapshot 导出当前攻击观测规则快照。
// 这个入口适合缓存、持久化和规则版本审计场景直接消费。
func (a *App) ExportCombatAttackObservationRuleSnapshot() rt.CombatAttackObservationRuleSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportCombatAttackObservationRuleSnapshot()
}

// CompareCombatAttackObservationRuleSnapshots 比较两份攻击观测规则快照。
// 这个入口让外部工具可以直接判断规则表是否变化，而不必自行逐条对比。
func (a *App) CompareCombatAttackObservationRuleSnapshots(before, after rt.CombatAttackObservationRuleSnapshot) rt.CombatAttackObservationRuleSnapshotComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareCombatAttackObservationRuleSnapshots(before, after)
}

// ExportCombatAttackObservationRuleReport 导出聚合后的攻击观测规则报告。
// 这个入口让业务层和 GM 工具一次拿到当前快照、自检结果和与上一份快照的差异摘要。
func (a *App) ExportCombatAttackObservationRuleReport(previous rt.CombatAttackObservationRuleSnapshot) rt.CombatAttackObservationRuleReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportCombatAttackObservationRuleReport(previous)
}

// ExportCombatAttackObservationRuleReportSummary 导出攻击观测统一规则报告的轻量摘要简表。
// 这个入口适合轮询器、GM 面板和审计摘要直接读取版本、结论和变化计数。
func (a *App) ExportCombatAttackObservationRuleReportSummary(previous rt.CombatAttackObservationRuleSnapshot) rt.CombatAttackObservationRuleReportSummary {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportCombatAttackObservationRuleReportSummary(previous)
}

// SetPlayerReviveDestination 设置玩家当前使用的复活落点。
// 这个入口让业务层无需直接依赖 runtime 内部状态，也能把玩家切到墓地或安全区复活点。
func (a *App) SetPlayerReviveDestination(playerID string, destination rt.ReviveDestination) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetPlayerReviveDestination(playerID, destination)
}

// ClearPlayerReviveDestination 清理玩家当前配置的复活落点。
func (a *App) ClearPlayerReviveDestination(playerID string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.ClearPlayerReviveDestination(playerID)
}

// PlayerReviveDestination 返回玩家当前配置的复活落点。
func (a *App) PlayerReviveDestination(playerID string) (rt.ReviveDestination, bool) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.PlayerReviveDestination(playerID)
}

// SetSceneReviveDestination 设置某个场景的默认复活落点。
func (a *App) SetSceneReviveDestination(zoneID, sceneID string, destination rt.ReviveDestination) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.SetSceneReviveDestination(zoneID, sceneID, destination)
}

// ClearSceneReviveDestination 清理某个场景的默认复活落点。
func (a *App) ClearSceneReviveDestination(zoneID, sceneID string) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	a.runtime.ClearSceneReviveDestination(zoneID, sceneID)
}

// SceneReviveDestination 返回某个场景当前配置的默认复活落点。
func (a *App) SceneReviveDestination(zoneID, sceneID string) (rt.ReviveDestination, bool) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SceneReviveDestination(zoneID, sceneID)
}

// QueryCompensationTasks 返回当前补偿任务仓中符合条件的任务窗口。
// 这个入口让业务层可以直接按 shard、kind 和 status 读取待治理任务，而不必下沉到底层仓储实现。
func (a *App) QueryCompensationTasks(query rt.CompensationTaskQuery) []rt.CompensationTask {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryCompensationTasks(query)
}

// LoadTradeArchive 从当前交易归档仓储读取一条关闭记录。
func (a *App) LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.LoadTradeArchive(sessionID)
}

// QueryTradeArchives 返回当前交易归档仓储中符合条件的关闭记录窗口。
func (a *App) QueryTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveQueryResult, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryTradeArchives(query)
}

// SummarizeTradeArchives 返回当前交易归档查询条件下的摘要统计。
func (a *App) SummarizeTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SummarizeTradeArchives(query)
}

// LoadClosedAuctionListing 从当前拍卖关闭结果仓储读取一条关闭条目。
func (a *App) LoadClosedAuctionListing(listingID string) (auction.Listing, bool, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.LoadClosedAuctionListing(listingID)
}

// QueryClosedAuctionListings 返回当前拍卖关闭结果仓储中符合条件的关闭条目窗口。
func (a *App) QueryClosedAuctionListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingQueryResult, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedAuctionListings(query)
}

// SummarizeClosedAuctionListings 返回当前拍卖关闭结果查询条件下的摘要统计。
func (a *App) SummarizeClosedAuctionListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SummarizeClosedAuctionListings(query)
}

// SummarizeClosedResultDashboard 返回交易/拍卖关闭结果的统一巡检看板摘要。
func (a *App) SummarizeClosedResultDashboard(query rt.ClosedResultDashboardQuery) (rt.ClosedResultDashboardSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SummarizeClosedResultDashboard(query)
}

// QueryClosedResultDashboardPreset 按轻量主题预设返回统一关闭结果巡检看板。
func (a *App) QueryClosedResultDashboardPreset(preset rt.ClosedResultDashboardPreset) (rt.ClosedResultDashboardSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultDashboardPreset(preset)
}

// SummarizeClosedResultDashboardProfile 返回统一关闭结果治理画像摘要。
func (a *App) SummarizeClosedResultDashboardProfile(query rt.ClosedResultDashboardQuery) (rt.ClosedResultDashboardProfileSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SummarizeClosedResultDashboardProfile(query)
}

// AddClosedResultAuditTags 按查询窗口批量追加关闭结果标签。
func (a *App) AddClosedResultAuditTags(query rt.ClosedResultDashboardQuery, tags []string) (rt.ClosedResultTagBatchMutationSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.AddClosedResultAuditTags(query, tags)
}

// RemoveClosedResultAuditTags 按查询窗口批量移除关闭结果标签。
func (a *App) RemoveClosedResultAuditTags(query rt.ClosedResultDashboardQuery, tags []string) (rt.ClosedResultTagBatchMutationSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.RemoveClosedResultAuditTags(query, tags)
}

// ApplyClosedResultAuditTagBatchPreset 按预设动作批量治理关闭结果标签。
func (a *App) ApplyClosedResultAuditTagBatchPreset(query rt.ClosedResultDashboardQuery, preset rt.ClosedResultAuditTagBatchPreset) (rt.ClosedResultTagBatchMutationSummary, error) {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ApplyClosedResultAuditTagBatchPreset(query, preset)
}

// SummarizeClosedResultTagBatchProfile 返回关闭结果批量治理画像摘要。
func (a *App) SummarizeClosedResultTagBatchProfile(summaries []rt.ClosedResultTagBatchMutationSummary) rt.ClosedResultTagBatchProfileSummary {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SummarizeClosedResultTagBatchProfile(summaries)
}

// ListClosedResultTagBatchLeaderboard 返回关闭结果批量治理热点动作排行榜。
func (a *App) ListClosedResultTagBatchLeaderboard(summaries []rt.ClosedResultTagBatchMutationSummary, limit int) []rt.ClosedResultTagBatchActionCount {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ListClosedResultTagBatchLeaderboard(summaries, limit)
}

// SummarizeClosedResultTagBatchTrendWindow 返回关闭结果批量治理趋势窗口。
func (a *App) SummarizeClosedResultTagBatchTrendWindow(profiles []rt.ClosedResultTagBatchProfileSummary, limit int) rt.ClosedResultTagBatchTrendWindow {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.SummarizeClosedResultTagBatchTrendWindow(profiles, limit)
}

// CompareClosedResultTagBatchTrendWindows 返回两段关闭结果批量治理趋势窗口的对比摘要。
func (a *App) CompareClosedResultTagBatchTrendWindows(before, after rt.ClosedResultTagBatchTrendWindow) rt.ClosedResultTagBatchTrendComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendWindows(before, after)
}

// BuildClosedResultTagBatchTrendDigest 返回关闭结果批量治理趋势摘要简表。
func (a *App) BuildClosedResultTagBatchTrendDigest(before, after rt.ClosedResultTagBatchTrendWindow) rt.ClosedResultTagBatchTrendDigest {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.BuildClosedResultTagBatchTrendDigest(before, after)
}

// BuildClosedResultTagBatchTrendDigestList 返回关闭结果批量治理趋势摘要简表列表。
func (a *App) BuildClosedResultTagBatchTrendDigestList(pairs []rt.ClosedResultTagBatchTrendDigestWindowPair) rt.ClosedResultTagBatchTrendDigestList {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.BuildClosedResultTagBatchTrendDigestList(pairs)
}

// FilterClosedResultTagBatchTrendDigestList 返回按条件过滤后的关闭结果批量治理趋势摘要简表列表。
func (a *App) FilterClosedResultTagBatchTrendDigestList(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery) rt.ClosedResultTagBatchTrendDigestList {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.FilterClosedResultTagBatchTrendDigestList(source, query)
}

// ExportClosedResultTagBatchTrendDigestListPollSnapshot 返回关闭结果批量治理趋势摘要简表列表的轻量轮询快照。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollSnapshot(source rt.ClosedResultTagBatchTrendDigestList) rt.ClosedResultTagBatchTrendDigestListPollSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollSnapshot(source)
}

// QueryClosedResultTagBatchTrendDigestListPollSnapshot 返回按条件查询后的关闭结果批量治理趋势摘要简表列表轮询快照。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollSnapshot(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery) rt.ClosedResultTagBatchTrendDigestListPollSnapshot {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
}

// QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表轮询快照对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, before rt.ClosedResultTagBatchTrendDigestListPollSnapshot) rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(source, query, before)
}

// CompareClosedResultTagBatchTrendDigestListPollSnapshots 比较两份关闭结果批量治理趋势摘要简表列表轮询快照。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after rt.ClosedResultTagBatchTrendDigestListPollSnapshot) rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after)
}

// ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion 返回关闭结果批量治理趋势摘要简表列表轮询快照的轻量刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after rt.ClosedResultTagBatchTrendDigestListPollSnapshot) rt.ClosedResultTagBatchTrendDigestListPollRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表轮询刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, before rt.ClosedResultTagBatchTrendDigestListPollSnapshot) rt.ClosedResultTagBatchTrendDigestListPollRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(source, query, before)
}

// QueryClosedResultTagBatchTrendDigestListPollReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一轮询报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, before rt.ClosedResultTagBatchTrendDigestListPollSnapshot) rt.ClosedResultTagBatchTrendDigestListPollReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, before)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一轮询报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一轮询报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source, query, beforeSnapshot, beforeReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一轮询报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一轮询报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(before, after)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告的版本变化。
func (a *App) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本对比结果。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
func (a *App) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一轮询报告版本对比刷新建议报告。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion 返回按条件查询后的关闭结果批量治理趋势摘要简表列表统一轮询报告版本刷新建议。
func (a *App) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(source rt.ClosedResultTagBatchTrendDigestList, query rt.ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot rt.ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport rt.ClosedResultTagBatchTrendDigestListPollReport) rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport)
}

// CompareStateSyncWorldRisk 比较两次同步健康快照里的 world 级风险变化。
func (a *App) CompareStateSyncWorldRisk(before, after rt.StateSyncHealthSnapshot) rt.StateSyncWorldRiskComparison {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.CompareStateSyncWorldRisk(before, after)
}

// Matchmaking 返回应用持有的副本与匹配服务。
func (a *App) Matchmaking() *matchmaking.Service {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime.Matchmaking()
}
