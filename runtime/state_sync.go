package runtime

import (
	"encoding/json"
	"errors"
	"hash"
	"hash/fnv"
	"sort"
	"strconv"
	"time"

	"github.com/QTTQ/nano-master/player"
	"github.com/QTTQ/nano-master/world"
)

// StateSyncMode 表示一次同步确认的处理模式。
// 它用于区分“无需动作”“命中事件回放”以及“降级到权威快照”这几类结果。
type StateSyncMode string

const (
	// StateSyncModeIdle 表示客户端版本已经与权威版本一致，本次无需额外同步动作。
	StateSyncModeIdle StateSyncMode = "idle"
	// StateSyncModeReplay 表示本次确认命中了事件回放窗口，服务器已回放缺失事件。
	StateSyncModeReplay StateSyncMode = "replay"
	// StateSyncModeSnapshot 表示本次确认直接走了权威快照纠偏。
	StateSyncModeSnapshot StateSyncMode = "snapshot"
)

// StateSyncReason 表示一次同步确认为什么会得到当前结果。
// 这层原因字段主要给网关、重连恢复和观测层直接消费，避免上层自己再推导一次。
type StateSyncReason string

const (
	// StateSyncReasonUpToDate 表示客户端版本已经追平权威状态，本次无需额外同步动作。
	StateSyncReasonUpToDate StateSyncReason = "up_to_date"
	// StateSyncReasonWindowHit 表示客户端版本缺口命中了回放窗口，本次优先走增量回放。
	StateSyncReasonWindowHit StateSyncReason = "window_hit"
	// StateSyncReasonWindowMiss 表示客户端版本缺口超出回放窗口，本次只能降级到权威快照。
	StateSyncReasonWindowMiss StateSyncReason = "window_miss"
	// StateSyncReasonForcedSnapshot 表示上层显式要求跳过回放，直接走权威快照。
	StateSyncReasonForcedSnapshot StateSyncReason = "forced_snapshot"
)

// StateSyncHealthRiskLevel 表示同步健康摘要的风险等级。
// 这层等级用于把底层计数直接收敛成更适合网关、GM 和排障层消费的风险视图。
type StateSyncHealthRiskLevel string

const (
	// StateSyncHealthRiskNormal 表示当前没有观察到值得关注的同步风险。
	StateSyncHealthRiskNormal StateSyncHealthRiskLevel = "normal"
	// StateSyncHealthRiskAttention 表示当前存在回放命中等需要关注的同步抖动信号。
	StateSyncHealthRiskAttention StateSyncHealthRiskLevel = "attention"
	// StateSyncHealthRiskWarning 表示当前已经出现窗口不足或快照纠偏，需要重点排查。
	StateSyncHealthRiskWarning StateSyncHealthRiskLevel = "warning"
	// StateSyncHealthRiskCritical 表示当前已经出现强制快照等高风险同步异常。
	StateSyncHealthRiskCritical StateSyncHealthRiskLevel = "critical"
)

// StateSyncWorldRiskConclusion 表示 world 级风险对比后的统一结论。
// 这层类型用于收敛对比结果的可选值，避免上层直接依赖裸字符串字面量。
type StateSyncWorldRiskConclusion string

const (
	// StateSyncWorldRiskConclusionUnchanged 表示 world 级风险等级和标签都没有变化。
	StateSyncWorldRiskConclusionUnchanged StateSyncWorldRiskConclusion = "unchanged"
	// StateSyncWorldRiskConclusionUpgraded 表示 world 级风险等级发生升级。
	StateSyncWorldRiskConclusionUpgraded StateSyncWorldRiskConclusion = "upgraded"
	// StateSyncWorldRiskConclusionDowngraded 表示 world 级风险等级发生降级。
	StateSyncWorldRiskConclusionDowngraded StateSyncWorldRiskConclusion = "downgraded"
	// StateSyncWorldRiskConclusionTagsChanged 表示 world 级风险等级未变，但标签集合发生了变化。
	StateSyncWorldRiskConclusionTagsChanged StateSyncWorldRiskConclusion = "tags_changed"
)

// StateSyncHealthScope 表示同步健康热点所属的对象范围。
type StateSyncHealthScope string

const (
	// StateSyncHealthScopePlayer 表示热点定位到单个玩家。
	StateSyncHealthScopePlayer StateSyncHealthScope = "player"
	// StateSyncHealthScopeScene 表示热点定位到单个场景。
	StateSyncHealthScopeScene StateSyncHealthScope = "scene"
	// StateSyncHealthScopeZone 表示热点定位到单个区域。
	StateSyncHealthScopeZone StateSyncHealthScope = "zone"
)

// StateSyncHealthSnapshotPreset 表示同步健康快照的轻量主题预设名。
// 这层预设主要用于给 GM、诊断工具和导出脚本提供几个常用视图，避免上层重复拼接 scope 与 limit。
type StateSyncHealthSnapshotPreset = string

const (
	// StateSyncHealthSnapshotPresetDefault 表示默认主题，优先给出场景级热点视图。
	StateSyncHealthSnapshotPresetDefault StateSyncHealthSnapshotPreset = "default"
	// StateSyncHealthSnapshotPresetPlayers 表示玩家级热点主题。
	StateSyncHealthSnapshotPresetPlayers StateSyncHealthSnapshotPreset = "players"
	// StateSyncHealthSnapshotPresetScenes 表示场景级热点主题。
	StateSyncHealthSnapshotPresetScenes StateSyncHealthSnapshotPreset = "scenes"
	// StateSyncHealthSnapshotPresetZones 表示区域级热点主题。
	StateSyncHealthSnapshotPresetZones StateSyncHealthSnapshotPreset = "zones"
	// StateSyncHealthSnapshotPresetCritical 表示只保留高风险热点的主题。
	StateSyncHealthSnapshotPresetCritical StateSyncHealthSnapshotPreset = "critical"
)

const defaultStateSyncHealthSnapshotPresetLimit = 10
const defaultStateSyncHealthTrendWindowSize = 6

// ConfirmStateSyncOptions 描述一次同步确认的可选策略。
// 当前只保留最小“强制快照”开关，方便网关或调试层在必要时主动跳过回放。
type ConfirmStateSyncOptions struct {
	ForceSnapshot bool `json:"forceSnapshot,omitempty"`
}

// ClientSyncCursor 表示客户端上报的最小同步游标。
// 它同时覆盖旧事件版本确认与新观察者帧确认，便于恢复链路优先尝试差量帧窗口回放。
type ClientSyncCursor struct {
	FrameVersion     uint64 `json:"frameVersion,omitempty"`
	EventVersion     uint64 `json:"eventVersion,omitempty"`
	InterestRevision uint64 `json:"interestRevision,omitempty"`
}

// StateSyncDecision 表示一次同步确认的结构化结果。
// 上层可以直接从这里读取本次确认到底是命中回放、还是降级为快照纠偏。
type StateSyncDecision struct {
	Mode                  StateSyncMode      `json:"mode"`
	Reason                StateSyncReason    `json:"reason"`
	AckedVersion          uint64             `json:"ackedVersion"`
	LastVersion           uint64             `json:"lastVersion"`
	ReplayCount           int                `json:"replayCount,omitempty"`
	Downgraded            bool               `json:"downgraded,omitempty"`
	ReplayedVersions      []uint64           `json:"replayedVersions,omitempty"`
	ReplayedFrameVersions []uint64           `json:"replayedFrameVersions,omitempty"`
	CorrectionVersion     uint64             `json:"correctionVersion,omitempty"`
	Envelope              world.SyncEnvelope `json:"envelope,omitempty"`
	ObserverFrame         *ObserverSyncFrame `json:"observerFrame,omitempty"`
}

// StateSyncCursor 表示服务器当前记录的玩家同步确认游标。
// 这层状态用于 MMO 常见的“客户端确认到哪个版本了”以及“最近一次纠偏回推到哪个版本”。
type StateSyncCursor struct {
	AckedVersion               uint64 `json:"ackedVersion"`
	LastReplayVersion          uint64 `json:"lastReplayVersion,omitempty"`
	LastReplayFrameVersion     uint64 `json:"lastReplayFrameVersion,omitempty"`
	LastSentFrameVersion       uint64 `json:"lastSentFrameVersion,omitempty"`
	LastCorrectionVersion      uint64 `json:"lastCorrectionVersion,omitempty"`
	LastClientFrameVersion     uint64 `json:"lastClientFrameVersion,omitempty"`
	LastClientEventVersion     uint64 `json:"lastClientEventVersion,omitempty"`
	LastClientInterestRevision uint64 `json:"lastClientInterestRevision,omitempty"`
}

// StateSyncDecisionSnapshot 表示玩家最近一次同步确认结果的诊断快照。
// 它用于给网关、GM 和排障流程直接查看“这个玩家最后一次状态同步到底发生了什么”。
type StateSyncDecisionSnapshot struct {
	PlayerID                     string            `json:"playerId"`
	ZoneID                       string            `json:"zoneId"`
	SceneID                      string            `json:"sceneId"`
	UpdatedAt                    time.Time         `json:"updatedAt"`
	ReviveProtectionObserved     bool              `json:"reviveProtectionObserved,omitempty"`
	SafeReviveActionLockObserved bool              `json:"safeReviveActionLockObserved,omitempty"`
	Decision                     StateSyncDecision `json:"decision"`
}

// StateSyncDecisionHealthSummary 表示单个玩家最近同步决策窗口的健康摘要。
// 它用于快速回答“这个玩家最近更常命中回放，还是更常退化到快照纠偏”。
type StateSyncDecisionHealthSummary struct {
	PlayerID                   string                     `json:"playerId"`
	WindowSize                 int                        `json:"windowSize"`
	TotalDecisions             int                        `json:"totalDecisions"`
	UpToDateCount              int                        `json:"upToDateCount"`
	WindowHitCount             int                        `json:"windowHitCount"`
	WindowMissCount            int                        `json:"windowMissCount"`
	ForcedSnapshotCount        int                        `json:"forcedSnapshotCount"`
	SnapshotCount              int                        `json:"snapshotCount"`
	DowngradedCount            int                        `json:"downgradedCount"`
	ReviveProtectionCount      int                        `json:"reviveProtectionCount,omitempty"`
	SafeReviveActionLockCount  int                        `json:"safeReviveActionLockCount,omitempty"`
	RiskLevel                  StateSyncHealthRiskLevel   `json:"riskLevel"`
	RiskTags                   []string                   `json:"riskTags,omitempty"`
	LatestDecision             *StateSyncDecisionSnapshot `json:"latestDecision,omitempty"`
	LatestReviveProtection     bool                       `json:"latestReviveProtection,omitempty"`
	LatestSafeReviveActionLock bool                       `json:"latestSafeReviveActionLock,omitempty"`
}

// StateSyncSceneHealthSummary 表示单个场景最近同步健康的热点摘要。
// 它用于快速查看某个场景里最近更常见的是回放命中，还是快照纠偏。
type StateSyncSceneHealthSummary struct {
	ZoneID                       string                   `json:"zoneId"`
	SceneID                      string                   `json:"sceneId"`
	WindowSize                   int                      `json:"windowSize"`
	PlayerCount                  int                      `json:"playerCount"`
	PlayersWithHistory           int                      `json:"playersWithHistory"`
	TotalDecisions               int                      `json:"totalDecisions"`
	UpToDateCount                int                      `json:"upToDateCount"`
	WindowHitCount               int                      `json:"windowHitCount"`
	WindowMissCount              int                      `json:"windowMissCount"`
	ForcedSnapshotCount          int                      `json:"forcedSnapshotCount"`
	SnapshotCount                int                      `json:"snapshotCount"`
	DowngradedCount              int                      `json:"downgradedCount"`
	ReviveProtectionCount        int                      `json:"reviveProtectionCount,omitempty"`
	ReviveProtectionObserved     bool                     `json:"reviveProtectionObserved,omitempty"`
	SafeReviveActionLockCount    int                      `json:"safeReviveActionLockCount,omitempty"`
	SafeReviveActionLockObserved bool                     `json:"safeReviveActionLockObserved,omitempty"`
	RiskLevel                    StateSyncHealthRiskLevel `json:"riskLevel"`
	RiskTags                     []string                 `json:"riskTags,omitempty"`
}

// StateSyncZoneHealthSummary 表示单个区域最近同步健康的汇总视图。
// 它用于快速查看某个 zone 下是否有多个场景同时出现同步抖动热点。
type StateSyncZoneHealthSummary struct {
	ZoneID                       string                   `json:"zoneId"`
	WindowSize                   int                      `json:"windowSize"`
	SceneCount                   int                      `json:"sceneCount"`
	ScenesWithHistory            int                      `json:"scenesWithHistory"`
	PlayerCount                  int                      `json:"playerCount"`
	PlayersWithHistory           int                      `json:"playersWithHistory"`
	TotalDecisions               int                      `json:"totalDecisions"`
	UpToDateCount                int                      `json:"upToDateCount"`
	WindowHitCount               int                      `json:"windowHitCount"`
	WindowMissCount              int                      `json:"windowMissCount"`
	ForcedSnapshotCount          int                      `json:"forcedSnapshotCount"`
	SnapshotCount                int                      `json:"snapshotCount"`
	DowngradedCount              int                      `json:"downgradedCount"`
	ReviveProtectionCount        int                      `json:"reviveProtectionCount,omitempty"`
	ReviveProtectionObserved     bool                     `json:"reviveProtectionObserved,omitempty"`
	SafeReviveActionLockCount    int                      `json:"safeReviveActionLockCount,omitempty"`
	SafeReviveActionLockObserved bool                     `json:"safeReviveActionLockObserved,omitempty"`
	RiskLevel                    StateSyncHealthRiskLevel `json:"riskLevel"`
	RiskTags                     []string                 `json:"riskTags,omitempty"`
}

// StateSyncWorldHealthSummary 表示整个世界最近同步健康的总览视图。
// 它用于快速查看是否存在跨多个区域的同步抖动趋势。
type StateSyncWorldHealthSummary struct {
	WindowSize                   int                      `json:"windowSize"`
	ZoneCount                    int                      `json:"zoneCount"`
	ZonesWithHistory             int                      `json:"zonesWithHistory"`
	SceneCount                   int                      `json:"sceneCount"`
	ScenesWithHistory            int                      `json:"scenesWithHistory"`
	PlayerCount                  int                      `json:"playerCount"`
	PlayersWithHistory           int                      `json:"playersWithHistory"`
	TotalDecisions               int                      `json:"totalDecisions"`
	UpToDateCount                int                      `json:"upToDateCount"`
	WindowHitCount               int                      `json:"windowHitCount"`
	WindowMissCount              int                      `json:"windowMissCount"`
	ForcedSnapshotCount          int                      `json:"forcedSnapshotCount"`
	SnapshotCount                int                      `json:"snapshotCount"`
	DowngradedCount              int                      `json:"downgradedCount"`
	ReviveProtectionCount        int                      `json:"reviveProtectionCount,omitempty"`
	ReviveProtectionObserved     bool                     `json:"reviveProtectionObserved,omitempty"`
	SafeReviveActionLockCount    int                      `json:"safeReviveActionLockCount,omitempty"`
	SafeReviveActionLockObserved bool                     `json:"safeReviveActionLockObserved,omitempty"`
	RiskLevel                    StateSyncHealthRiskLevel `json:"riskLevel"`
	RiskTags                     []string                 `json:"riskTags,omitempty"`
}

// StateSyncHealthHotspot 表示一条可直接用于排障排序的同步热点记录。
type StateSyncHealthHotspot struct {
	Scope                        StateSyncHealthScope     `json:"scope"`
	PlayerID                     string                   `json:"playerId,omitempty"`
	ZoneID                       string                   `json:"zoneId,omitempty"`
	SceneID                      string                   `json:"sceneId,omitempty"`
	RiskLevel                    StateSyncHealthRiskLevel `json:"riskLevel"`
	RiskTags                     []string                 `json:"riskTags,omitempty"`
	TotalDecisions               int                      `json:"totalDecisions"`
	WindowHitCount               int                      `json:"windowHitCount"`
	WindowMissCount              int                      `json:"windowMissCount"`
	ForcedSnapshotCount          int                      `json:"forcedSnapshotCount"`
	DowngradedCount              int                      `json:"downgradedCount"`
	ReviveProtectionCount        int                      `json:"reviveProtectionCount,omitempty"`
	ReviveProtectionObserved     bool                     `json:"reviveProtectionObserved,omitempty"`
	SafeReviveActionLockCount    int                      `json:"safeReviveActionLockCount,omitempty"`
	SafeReviveActionLockObserved bool                     `json:"safeReviveActionLockObserved,omitempty"`
}

// StateSyncHealthSnapshot 表示一份可直接导出的同步健康诊断快照。
// 它把当前世界级汇总和热点列表收敛到同一个稳定对象里，方便外部工具直接消费。
type StateSyncHealthSnapshot struct {
	GeneratedAt time.Time                     `json:"generatedAt"`
	Preset      StateSyncHealthSnapshotPreset `json:"preset,omitempty"`
	Version     string                        `json:"version,omitempty"`
	Scope       StateSyncHealthScope          `json:"scope,omitempty"`
	Limit       int                           `json:"limit"`
	World       StateSyncWorldHealthSummary   `json:"world"`
	Hotspots    []StateSyncHealthHotspot      `json:"hotspots"`
}

// StateSyncHealthHotspotChange 表示同一条热点在两次快照之间的变化摘要。
// 这层结构只保留排障最常用的风险和计数变化，避免把快照对比做成复杂报表系统。
type StateSyncHealthHotspotChange struct {
	Scope                              StateSyncHealthScope     `json:"scope"`
	PlayerID                           string                   `json:"playerId,omitempty"`
	ZoneID                             string                   `json:"zoneId,omitempty"`
	SceneID                            string                   `json:"sceneId,omitempty"`
	BeforeRiskLevel                    StateSyncHealthRiskLevel `json:"beforeRiskLevel"`
	AfterRiskLevel                     StateSyncHealthRiskLevel `json:"afterRiskLevel"`
	BeforeTotalDecisions               int                      `json:"beforeTotalDecisions"`
	AfterTotalDecisions                int                      `json:"afterTotalDecisions"`
	BeforeWindowHitCount               int                      `json:"beforeWindowHitCount"`
	AfterWindowHitCount                int                      `json:"afterWindowHitCount"`
	BeforeWindowMissCount              int                      `json:"beforeWindowMissCount"`
	AfterWindowMissCount               int                      `json:"afterWindowMissCount"`
	BeforeForcedSnapshotCount          int                      `json:"beforeForcedSnapshotCount"`
	AfterForcedSnapshotCount           int                      `json:"afterForcedSnapshotCount"`
	BeforeDowngradedCount              int                      `json:"beforeDowngradedCount"`
	AfterDowngradedCount               int                      `json:"afterDowngradedCount"`
	BeforeReviveProtectionCount        int                      `json:"beforeReviveProtectionCount,omitempty"`
	AfterReviveProtectionCount         int                      `json:"afterReviveProtectionCount,omitempty"`
	BeforeReviveProtectionObserved     bool                     `json:"beforeReviveProtectionObserved,omitempty"`
	AfterReviveProtectionObserved      bool                     `json:"afterReviveProtectionObserved,omitempty"`
	BeforeSafeReviveActionLockCount    int                      `json:"beforeSafeReviveActionLockCount,omitempty"`
	AfterSafeReviveActionLockCount     int                      `json:"afterSafeReviveActionLockCount,omitempty"`
	BeforeSafeReviveActionLockObserved bool                     `json:"beforeSafeReviveActionLockObserved,omitempty"`
	AfterSafeReviveActionLockObserved  bool                     `json:"afterSafeReviveActionLockObserved,omitempty"`
}

// StateSyncHealthSnapshotComparison 表示两次同步健康快照之间的轻量差异摘要。
// 它用于回答“这两次导出的世界风险和热点分布有没有变化”，并保持稳定且易消费。
type StateSyncHealthSnapshotComparison struct {
	FromVersion                             string                         `json:"fromVersion,omitempty"`
	ToVersion                               string                         `json:"toVersion,omitempty"`
	BeforePreset                            StateSyncHealthSnapshotPreset  `json:"beforePreset,omitempty"`
	AfterPreset                             StateSyncHealthSnapshotPreset  `json:"afterPreset,omitempty"`
	BeforeScope                             StateSyncHealthScope           `json:"beforeScope,omitempty"`
	AfterScope                              StateSyncHealthScope           `json:"afterScope,omitempty"`
	BeforeLimit                             int                            `json:"beforeLimit"`
	AfterLimit                              int                            `json:"afterLimit"`
	BeforeWorldRisk                         StateSyncHealthRiskLevel       `json:"beforeWorldRisk"`
	AfterWorldRisk                          StateSyncHealthRiskLevel       `json:"afterWorldRisk"`
	WorldRiskConclusion                     StateSyncWorldRiskConclusion   `json:"worldRiskConclusion,omitempty"`
	BeforeWorldRiskTags                     []string                       `json:"beforeWorldRiskTags,omitempty"`
	AfterWorldRiskTags                      []string                       `json:"afterWorldRiskTags,omitempty"`
	AddedWorldRiskTags                      []string                       `json:"addedWorldRiskTags,omitempty"`
	RemovedWorldRiskTags                    []string                       `json:"removedWorldRiskTags,omitempty"`
	BeforeWorldReviveProtectionCount        int                            `json:"beforeWorldReviveProtectionCount,omitempty"`
	AfterWorldReviveProtectionCount         int                            `json:"afterWorldReviveProtectionCount,omitempty"`
	BeforeWorldReviveProtectionObserved     bool                           `json:"beforeWorldReviveProtectionObserved,omitempty"`
	AfterWorldReviveProtectionObserved      bool                           `json:"afterWorldReviveProtectionObserved,omitempty"`
	BeforeWorldSafeReviveActionLockCount    int                            `json:"beforeWorldSafeReviveActionLockCount,omitempty"`
	AfterWorldSafeReviveActionLockCount     int                            `json:"afterWorldSafeReviveActionLockCount,omitempty"`
	BeforeWorldSafeReviveActionLockObserved bool                           `json:"beforeWorldSafeReviveActionLockObserved,omitempty"`
	AfterWorldSafeReviveActionLockObserved  bool                           `json:"afterWorldSafeReviveActionLockObserved,omitempty"`
	BeforeHotspotCount                      int                            `json:"beforeHotspotCount"`
	AfterHotspotCount                       int                            `json:"afterHotspotCount"`
	Changed                                 bool                           `json:"changed"`
	AddedHotspots                           []StateSyncHealthHotspot       `json:"addedHotspots,omitempty"`
	RemovedHotspots                         []StateSyncHealthHotspot       `json:"removedHotspots,omitempty"`
	ChangedHotspots                         []StateSyncHealthHotspotChange `json:"changedHotspots,omitempty"`
}

// StateSyncHealthTrendConclusion 表示趋势窗口里相邻两次快照的基础走向。
// 它只回答最常见的问题: 风险是在升温、回落，还是整体保持平稳。
type StateSyncHealthTrendConclusion string

const (
	// StateSyncHealthTrendConclusionFlat 表示趋势窗口这一步没有出现风险等级升降。
	StateSyncHealthTrendConclusionFlat StateSyncHealthTrendConclusion = "flat"
	// StateSyncHealthTrendConclusionUpgraded 表示趋势窗口这一步的 world 风险等级发生升级。
	StateSyncHealthTrendConclusionUpgraded StateSyncHealthTrendConclusion = "upgraded"
	// StateSyncHealthTrendConclusionRecovered 表示趋势窗口这一步的 world 风险等级发生回落。
	StateSyncHealthTrendConclusionRecovered StateSyncHealthTrendConclusion = "recovered"
)

// StateSyncHealthTrendEntry 表示趋势窗口中的一条快照摘要。
// 它只保留排障连续观察最常用的元信息，避免趋势接口直接暴露整份热点快照。
type StateSyncHealthTrendEntry struct {
	Version       string                        `json:"version,omitempty"`
	GeneratedAt   time.Time                     `json:"generatedAt"`
	Preset        StateSyncHealthSnapshotPreset `json:"preset,omitempty"`
	Scope         StateSyncHealthScope          `json:"scope,omitempty"`
	Limit         int                           `json:"limit"`
	WorldRisk     StateSyncHealthRiskLevel      `json:"worldRisk"`
	WorldRiskTags []string                      `json:"worldRiskTags,omitempty"`
	HotspotCount  int                           `json:"hotspotCount"`
}

// StateSyncHealthTrendStep 表示趋势窗口里相邻两次快照之间的变化摘要。
// 这里复用已有快照对比结论，但把输出压缩到“这一步是否升温/回落/持平”的最小视角。
type StateSyncHealthTrendStep struct {
	FromVersion          string                         `json:"fromVersion,omitempty"`
	ToVersion            string                         `json:"toVersion,omitempty"`
	Conclusion           StateSyncHealthTrendConclusion `json:"conclusion,omitempty"`
	WorldRiskConclusion  StateSyncWorldRiskConclusion   `json:"worldRiskConclusion,omitempty"`
	BeforeWorldRisk      StateSyncHealthRiskLevel       `json:"beforeWorldRisk"`
	AfterWorldRisk       StateSyncHealthRiskLevel       `json:"afterWorldRisk"`
	BeforeHotspotCount   int                            `json:"beforeHotspotCount"`
	AfterHotspotCount    int                            `json:"afterHotspotCount"`
	AddedWorldRiskTags   []string                       `json:"addedWorldRiskTags,omitempty"`
	RemovedWorldRiskTags []string                       `json:"removedWorldRiskTags,omitempty"`
	Changed              bool                           `json:"changed"`
}

// StateSyncHealthTrendWindow 表示某个主题预设最近几次同步健康快照的趋势窗口。
// 它用于给 GM、诊断接口和脚本快速观察“最近是在恶化、恢复还是基本平稳”。
type StateSyncHealthTrendWindow struct {
	Preset           StateSyncHealthSnapshotPreset  `json:"preset,omitempty"`
	WindowSize       int                            `json:"windowSize"`
	Entries          []StateSyncHealthTrendEntry    `json:"entries,omitempty"`
	Steps            []StateSyncHealthTrendStep     `json:"steps,omitempty"`
	UpgradedCount    int                            `json:"upgradedCount"`
	RecoveredCount   int                            `json:"recoveredCount"`
	FlatCount        int                            `json:"flatCount"`
	LatestConclusion StateSyncHealthTrendConclusion `json:"latestConclusion,omitempty"`
}

// StateSyncWorldRiskComparison 表示 world 级风险变化的精简对比结果。
// 这层结构只保留世界风险、风险标签和复活保护期相关字段，方便 GM、轮询器和缓存层直接消费。
type StateSyncWorldRiskComparison struct {
	FromVersion                             string                        `json:"fromVersion,omitempty"`
	ToVersion                               string                        `json:"toVersion,omitempty"`
	BeforePreset                            StateSyncHealthSnapshotPreset `json:"beforePreset,omitempty"`
	AfterPreset                             StateSyncHealthSnapshotPreset `json:"afterPreset,omitempty"`
	BeforeWorldRisk                         StateSyncHealthRiskLevel      `json:"beforeWorldRisk"`
	AfterWorldRisk                          StateSyncHealthRiskLevel      `json:"afterWorldRisk"`
	Conclusion                              StateSyncWorldRiskConclusion  `json:"conclusion,omitempty"`
	BeforeWorldRiskTags                     []string                      `json:"beforeWorldRiskTags,omitempty"`
	AfterWorldRiskTags                      []string                      `json:"afterWorldRiskTags,omitempty"`
	AddedWorldRiskTags                      []string                      `json:"addedWorldRiskTags,omitempty"`
	RemovedWorldRiskTags                    []string                      `json:"removedWorldRiskTags,omitempty"`
	BeforeWorldReviveProtectionCount        int                           `json:"beforeWorldReviveProtectionCount,omitempty"`
	AfterWorldReviveProtectionCount         int                           `json:"afterWorldReviveProtectionCount,omitempty"`
	BeforeWorldReviveProtectionObserved     bool                          `json:"beforeWorldReviveProtectionObserved,omitempty"`
	AfterWorldReviveProtectionObserved      bool                          `json:"afterWorldReviveProtectionObserved,omitempty"`
	BeforeWorldSafeReviveActionLockCount    int                           `json:"beforeWorldSafeReviveActionLockCount,omitempty"`
	AfterWorldSafeReviveActionLockCount     int                           `json:"afterWorldSafeReviveActionLockCount,omitempty"`
	BeforeWorldSafeReviveActionLockObserved bool                          `json:"beforeWorldSafeReviveActionLockObserved,omitempty"`
	AfterWorldSafeReviveActionLockObserved  bool                          `json:"afterWorldSafeReviveActionLockObserved,omitempty"`
	Changed                                 bool                          `json:"changed"`
}

// StateSyncWorldRiskSnapshot 表示 world 级同步风险的精简导出视图。
// 当外部只需要轮询世界风险、标签和复活保护期时，可直接使用这个结构，避免读取整份热点快照。
type StateSyncWorldRiskSnapshot struct {
	Version                      string                        `json:"version,omitempty"`
	GeneratedAt                  time.Time                     `json:"generatedAt"`
	Preset                       StateSyncHealthSnapshotPreset `json:"preset,omitempty"`
	Scope                        StateSyncHealthScope          `json:"scope,omitempty"`
	Limit                        int                           `json:"limit"`
	RiskLevel                    StateSyncHealthRiskLevel      `json:"riskLevel"`
	RiskTags                     []string                      `json:"riskTags,omitempty"`
	ReviveProtectionCount        int                           `json:"reviveProtectionCount,omitempty"`
	ReviveProtectionObserved     bool                          `json:"reviveProtectionObserved,omitempty"`
	SafeReviveActionLockCount    int                           `json:"safeReviveActionLockCount,omitempty"`
	SafeReviveActionLockObserved bool                          `json:"safeReviveActionLockObserved,omitempty"`
}

// MarshalJSON 固定 world 风险精简导出结构的 JSON 契约。
// 这里显式保留关键字段，即便字段为空也不会被省略，方便外部轮询脚本稳定消费。
func (snapshot StateSyncWorldRiskSnapshot) MarshalJSON() ([]byte, error) {
	type jsonSnapshot struct {
		Version                      string                        `json:"version"`
		GeneratedAt                  time.Time                     `json:"generatedAt"`
		Preset                       StateSyncHealthSnapshotPreset `json:"preset"`
		Scope                        StateSyncHealthScope          `json:"scope"`
		Limit                        int                           `json:"limit"`
		RiskLevel                    StateSyncHealthRiskLevel      `json:"riskLevel"`
		RiskTags                     []string                      `json:"riskTags"`
		ReviveProtectionCount        int                           `json:"reviveProtectionCount"`
		ReviveProtectionObserved     bool                          `json:"reviveProtectionObserved"`
		SafeReviveActionLockCount    int                           `json:"safeReviveActionLockCount"`
		SafeReviveActionLockObserved bool                          `json:"safeReviveActionLockObserved"`
	}
	return json.Marshal(jsonSnapshot{
		Version:                      snapshot.Version,
		GeneratedAt:                  snapshot.GeneratedAt,
		Preset:                       snapshot.Preset,
		Scope:                        snapshot.Scope,
		Limit:                        snapshot.Limit,
		RiskLevel:                    snapshot.RiskLevel,
		RiskTags:                     normalizeStateSyncJSONStrings(snapshot.RiskTags),
		ReviveProtectionCount:        snapshot.ReviveProtectionCount,
		ReviveProtectionObserved:     snapshot.ReviveProtectionObserved,
		SafeReviveActionLockCount:    snapshot.SafeReviveActionLockCount,
		SafeReviveActionLockObserved: snapshot.SafeReviveActionLockObserved,
	})
}

// MarshalJSON 固定 world 风险精简比较结构的 JSON 契约。
// 这里显式输出关键比较字段，并把标签切片规整为空数组，避免外部工具收到缺字段或 null。
func (comparison StateSyncWorldRiskComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		FromVersion                             string                        `json:"fromVersion"`
		ToVersion                               string                        `json:"toVersion"`
		BeforePreset                            StateSyncHealthSnapshotPreset `json:"beforePreset"`
		AfterPreset                             StateSyncHealthSnapshotPreset `json:"afterPreset"`
		BeforeWorldRisk                         StateSyncHealthRiskLevel      `json:"beforeWorldRisk"`
		AfterWorldRisk                          StateSyncHealthRiskLevel      `json:"afterWorldRisk"`
		Conclusion                              StateSyncWorldRiskConclusion  `json:"conclusion"`
		BeforeWorldRiskTags                     []string                      `json:"beforeWorldRiskTags"`
		AfterWorldRiskTags                      []string                      `json:"afterWorldRiskTags"`
		AddedWorldRiskTags                      []string                      `json:"addedWorldRiskTags"`
		RemovedWorldRiskTags                    []string                      `json:"removedWorldRiskTags"`
		BeforeWorldReviveProtectionCount        int                           `json:"beforeWorldReviveProtectionCount"`
		AfterWorldReviveProtectionCount         int                           `json:"afterWorldReviveProtectionCount"`
		BeforeWorldReviveProtectionObserved     bool                          `json:"beforeWorldReviveProtectionObserved"`
		AfterWorldReviveProtectionObserved      bool                          `json:"afterWorldReviveProtectionObserved"`
		BeforeWorldSafeReviveActionLockCount    int                           `json:"beforeWorldSafeReviveActionLockCount"`
		AfterWorldSafeReviveActionLockCount     int                           `json:"afterWorldSafeReviveActionLockCount"`
		BeforeWorldSafeReviveActionLockObserved bool                          `json:"beforeWorldSafeReviveActionLockObserved"`
		AfterWorldSafeReviveActionLockObserved  bool                          `json:"afterWorldSafeReviveActionLockObserved"`
		Changed                                 bool                          `json:"changed"`
	}
	return json.Marshal(jsonComparison{
		FromVersion:                             comparison.FromVersion,
		ToVersion:                               comparison.ToVersion,
		BeforePreset:                            comparison.BeforePreset,
		AfterPreset:                             comparison.AfterPreset,
		BeforeWorldRisk:                         comparison.BeforeWorldRisk,
		AfterWorldRisk:                          comparison.AfterWorldRisk,
		Conclusion:                              comparison.Conclusion,
		BeforeWorldRiskTags:                     normalizeStateSyncJSONStrings(comparison.BeforeWorldRiskTags),
		AfterWorldRiskTags:                      normalizeStateSyncJSONStrings(comparison.AfterWorldRiskTags),
		AddedWorldRiskTags:                      normalizeStateSyncJSONStrings(comparison.AddedWorldRiskTags),
		RemovedWorldRiskTags:                    normalizeStateSyncJSONStrings(comparison.RemovedWorldRiskTags),
		BeforeWorldReviveProtectionCount:        comparison.BeforeWorldReviveProtectionCount,
		AfterWorldReviveProtectionCount:         comparison.AfterWorldReviveProtectionCount,
		BeforeWorldReviveProtectionObserved:     comparison.BeforeWorldReviveProtectionObserved,
		AfterWorldReviveProtectionObserved:      comparison.AfterWorldReviveProtectionObserved,
		BeforeWorldSafeReviveActionLockCount:    comparison.BeforeWorldSafeReviveActionLockCount,
		AfterWorldSafeReviveActionLockCount:     comparison.AfterWorldSafeReviveActionLockCount,
		BeforeWorldSafeReviveActionLockObserved: comparison.BeforeWorldSafeReviveActionLockObserved,
		AfterWorldSafeReviveActionLockObserved:  comparison.AfterWorldSafeReviveActionLockObserved,
		Changed:                                 comparison.Changed,
	})
}

// normalizeStateSyncJSONStrings 确保导出到 JSON 的字符串切片不会退化成 null。
func normalizeStateSyncJSONStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string(nil), values...)
}

// StateSyncCursor 返回当前玩家的同步确认游标快照。
// 业务层可以用它观察客户端确认进度，或在网关层做简单诊断。
func (r *Runtime) StateSyncCursor(playerID string) StateSyncCursor {
	if playerID == "" {
		return StateSyncCursor{}
	}

	r.syncCursorMu.Lock()
	defer r.syncCursorMu.Unlock()
	return r.stateSyncCursors[playerID]
}

// LastStateSyncDecision 返回玩家最近一次同步确认结果快照。
// 当玩家还没有发生过同步确认时，第二个返回值会是 false。
func (r *Runtime) LastStateSyncDecision(playerID string) (StateSyncDecisionSnapshot, bool) {
	if playerID == "" {
		return StateSyncDecisionSnapshot{}, false
	}

	r.stateSyncDecisionMu.Lock()
	defer r.stateSyncDecisionMu.Unlock()

	snapshot, ok := r.lastStateSyncDecisions[playerID]
	if !ok {
		return StateSyncDecisionSnapshot{}, false
	}
	return cloneStateSyncDecisionSnapshot(snapshot), true
}

// StateSyncDecisionHistory 返回玩家最近几次同步确认结果快照。
// 返回结果按时间顺序排列，越靠后表示越新的同步决策。
func (r *Runtime) StateSyncDecisionHistory(playerID string) []StateSyncDecisionSnapshot {
	if playerID == "" {
		return nil
	}

	r.stateSyncDecisionMu.Lock()
	defer r.stateSyncDecisionMu.Unlock()

	history := r.stateSyncDecisionHistories[playerID]
	return cloneStateSyncDecisionSnapshots(history)
}

// StateSyncDecisionHealth 返回玩家最近同步决策窗口的健康摘要。
// 空历史会返回零值摘要，方便网关和排障层直接消费而不必先判断是否存在记录。
func (r *Runtime) StateSyncDecisionHealth(playerID string) StateSyncDecisionHealthSummary {
	summary := StateSyncDecisionHealthSummary{
		PlayerID:  playerID,
		RiskLevel: StateSyncHealthRiskNormal,
	}
	if playerID == "" {
		return summary
	}

	r.stateSyncDecisionMu.Lock()
	defer r.stateSyncDecisionMu.Unlock()

	summary.WindowSize = r.stateSyncDecisionHistorySize
	history := r.stateSyncDecisionHistories[playerID]
	summary.TotalDecisions = len(history)
	if len(history) == 0 {
		return summary
	}

	for i := range history {
		decision := history[i].Decision
		switch decision.Reason {
		case StateSyncReasonUpToDate:
			summary.UpToDateCount++
		case StateSyncReasonWindowHit:
			summary.WindowHitCount++
		case StateSyncReasonWindowMiss:
			summary.WindowMissCount++
		case StateSyncReasonForcedSnapshot:
			summary.ForcedSnapshotCount++
		}
		if decision.Mode == StateSyncModeSnapshot {
			summary.SnapshotCount++
		}
		if decision.Downgraded {
			summary.DowngradedCount++
		}
		if history[i].ReviveProtectionObserved {
			summary.ReviveProtectionCount++
		}
		if history[i].SafeReviveActionLockObserved {
			summary.SafeReviveActionLockCount++
		}
	}

	latest := cloneStateSyncDecisionSnapshot(history[len(history)-1])
	summary.LatestDecision = &latest
	summary.LatestReviveProtection = latest.ReviveProtectionObserved
	summary.LatestSafeReviveActionLock = latest.SafeReviveActionLockObserved
	summary.RiskLevel, summary.RiskTags = deriveStateSyncHealthRisk(summary.WindowHitCount, summary.WindowMissCount, summary.ForcedSnapshotCount, summary.DowngradedCount)
	return summary
}

// StateSyncSceneHealth 返回场景内玩家最近同步决策窗口的聚合健康摘要。
// 没有玩家或玩家尚无同步历史时，也会返回稳定可读的零值统计。
func (r *Runtime) StateSyncSceneHealth(zoneID, sceneID string) StateSyncSceneHealthSummary {
	summary := StateSyncSceneHealthSummary{
		ZoneID:    zoneID,
		SceneID:   sceneID,
		RiskLevel: StateSyncHealthRiskNormal,
	}
	if zoneID == "" || sceneID == "" {
		return summary
	}

	r.stateSyncDecisionMu.Lock()
	summary.WindowSize = r.stateSyncDecisionHistorySize
	r.stateSyncDecisionMu.Unlock()

	players := r.gateway.PlayersIn(zoneID, sceneID)
	summary.PlayerCount = len(players)
	for _, playerCtx := range players {
		if playerCtx == nil {
			continue
		}
		health := r.StateSyncDecisionHealth(playerCtx.ID())
		if health.TotalDecisions == 0 {
			continue
		}
		summary.PlayersWithHistory++
		summary.TotalDecisions += health.TotalDecisions
		summary.UpToDateCount += health.UpToDateCount
		summary.WindowHitCount += health.WindowHitCount
		summary.WindowMissCount += health.WindowMissCount
		summary.ForcedSnapshotCount += health.ForcedSnapshotCount
		summary.SnapshotCount += health.SnapshotCount
		summary.DowngradedCount += health.DowngradedCount
		summary.ReviveProtectionCount += health.ReviveProtectionCount
		summary.SafeReviveActionLockCount += health.SafeReviveActionLockCount
		if health.LatestReviveProtection {
			summary.ReviveProtectionObserved = true
		}
		if health.LatestSafeReviveActionLock {
			summary.SafeReviveActionLockObserved = true
		}
	}
	summary.RiskLevel, summary.RiskTags = deriveStateSyncHealthRisk(summary.WindowHitCount, summary.WindowMissCount, summary.ForcedSnapshotCount, summary.DowngradedCount)
	return summary
}

// StateSyncZoneHealth 返回区域内所有场景最近同步健康的聚合汇总。
// 空区域或场景尚无同步历史时，也会返回稳定可读的零值统计。
func (r *Runtime) StateSyncZoneHealth(zoneID string) StateSyncZoneHealthSummary {
	summary := StateSyncZoneHealthSummary{
		ZoneID:    zoneID,
		RiskLevel: StateSyncHealthRiskNormal,
	}
	if zoneID == "" {
		return summary
	}

	r.stateSyncDecisionMu.Lock()
	summary.WindowSize = r.stateSyncDecisionHistorySize
	r.stateSyncDecisionMu.Unlock()

	zone := r.world.Zone(zoneID)
	if zone == nil {
		return summary
	}

	scenes := zone.Scenes()
	summary.SceneCount = len(scenes)
	for _, scene := range scenes {
		if scene == nil {
			continue
		}
		sceneSummary := r.StateSyncSceneHealth(zoneID, scene.ID())
		summary.PlayerCount += sceneSummary.PlayerCount
		if sceneSummary.TotalDecisions == 0 {
			continue
		}
		summary.ScenesWithHistory++
		summary.PlayersWithHistory += sceneSummary.PlayersWithHistory
		summary.TotalDecisions += sceneSummary.TotalDecisions
		summary.UpToDateCount += sceneSummary.UpToDateCount
		summary.WindowHitCount += sceneSummary.WindowHitCount
		summary.WindowMissCount += sceneSummary.WindowMissCount
		summary.ForcedSnapshotCount += sceneSummary.ForcedSnapshotCount
		summary.SnapshotCount += sceneSummary.SnapshotCount
		summary.DowngradedCount += sceneSummary.DowngradedCount
		summary.ReviveProtectionCount += sceneSummary.ReviveProtectionCount
		summary.SafeReviveActionLockCount += sceneSummary.SafeReviveActionLockCount
		if sceneSummary.ReviveProtectionObserved {
			summary.ReviveProtectionObserved = true
		}
		if sceneSummary.SafeReviveActionLockObserved {
			summary.SafeReviveActionLockObserved = true
		}
	}
	summary.RiskLevel, summary.RiskTags = deriveStateSyncHealthRisk(summary.WindowHitCount, summary.WindowMissCount, summary.ForcedSnapshotCount, summary.DowngradedCount)
	return summary
}

// StateSyncWorldHealth 返回整个世界最近同步健康的聚合总览。
// 空世界或区域尚无同步历史时，也会返回稳定可读的零值统计。
func (r *Runtime) StateSyncWorldHealth() StateSyncWorldHealthSummary {
	summary := StateSyncWorldHealthSummary{
		RiskLevel: StateSyncHealthRiskNormal,
	}

	r.stateSyncDecisionMu.Lock()
	summary.WindowSize = r.stateSyncDecisionHistorySize
	r.stateSyncDecisionMu.Unlock()

	zones := r.world.Zones()
	summary.ZoneCount = len(zones)
	for _, zone := range zones {
		if zone == nil {
			continue
		}
		zoneSummary := r.StateSyncZoneHealth(zone.ID())
		summary.SceneCount += zoneSummary.SceneCount
		summary.PlayerCount += zoneSummary.PlayerCount
		if zoneSummary.TotalDecisions == 0 {
			continue
		}
		summary.ZonesWithHistory++
		summary.ScenesWithHistory += zoneSummary.ScenesWithHistory
		summary.PlayersWithHistory += zoneSummary.PlayersWithHistory
		summary.TotalDecisions += zoneSummary.TotalDecisions
		summary.UpToDateCount += zoneSummary.UpToDateCount
		summary.WindowHitCount += zoneSummary.WindowHitCount
		summary.WindowMissCount += zoneSummary.WindowMissCount
		summary.ForcedSnapshotCount += zoneSummary.ForcedSnapshotCount
		summary.SnapshotCount += zoneSummary.SnapshotCount
		summary.DowngradedCount += zoneSummary.DowngradedCount
		summary.ReviveProtectionCount += zoneSummary.ReviveProtectionCount
		summary.SafeReviveActionLockCount += zoneSummary.SafeReviveActionLockCount
		if zoneSummary.ReviveProtectionObserved {
			summary.ReviveProtectionObserved = true
		}
		if zoneSummary.SafeReviveActionLockObserved {
			summary.SafeReviveActionLockObserved = true
		}
	}
	summary.RiskLevel, summary.RiskTags = deriveStateSyncHealthRisk(summary.WindowHitCount, summary.WindowMissCount, summary.ForcedSnapshotCount, summary.DowngradedCount)
	return summary
}

// StateSyncHealthHotspots 返回当前运行时最值得优先排查的同步热点列表。
// 结果会过滤掉正常等级，并按风险等级与异常强度从高到低排序。
func (r *Runtime) StateSyncHealthHotspots(limit int) []StateSyncHealthHotspot {
	return r.StateSyncHealthHotspotsByScope("", limit)
}

// StateSyncHealthHotspotsByScope 返回指定范围的同步热点列表。
// 传入空 scope 时表示不过滤范围，直接返回统一热点排行。
func (r *Runtime) StateSyncHealthHotspotsByScope(scope StateSyncHealthScope, limit int) []StateSyncHealthHotspot {
	if limit <= 0 {
		return nil
	}

	hotspots := make([]StateSyncHealthHotspot, 0)
	for _, playerCtx := range r.gateway.Players() {
		if playerCtx == nil {
			continue
		}
		summary := r.StateSyncDecisionHealth(playerCtx.ID())
		if summary.RiskLevel == StateSyncHealthRiskNormal || (scope != "" && scope != StateSyncHealthScopePlayer) {
			continue
		}
		zoneID, sceneID := playerCtx.Location()
		hotspots = append(hotspots, StateSyncHealthHotspot{
			Scope:                        StateSyncHealthScopePlayer,
			PlayerID:                     summary.PlayerID,
			ZoneID:                       zoneID,
			SceneID:                      sceneID,
			RiskLevel:                    summary.RiskLevel,
			RiskTags:                     append([]string(nil), summary.RiskTags...),
			TotalDecisions:               summary.TotalDecisions,
			WindowHitCount:               summary.WindowHitCount,
			WindowMissCount:              summary.WindowMissCount,
			ForcedSnapshotCount:          summary.ForcedSnapshotCount,
			DowngradedCount:              summary.DowngradedCount,
			ReviveProtectionCount:        summary.ReviveProtectionCount,
			ReviveProtectionObserved:     summary.LatestReviveProtection,
			SafeReviveActionLockCount:    summary.SafeReviveActionLockCount,
			SafeReviveActionLockObserved: summary.LatestSafeReviveActionLock,
		})
	}

	for _, zone := range r.world.Zones() {
		if zone == nil {
			continue
		}
		zoneSummary := r.StateSyncZoneHealth(zone.ID())
		if zoneSummary.RiskLevel != StateSyncHealthRiskNormal && (scope == "" || scope == StateSyncHealthScopeZone) {
			hotspots = append(hotspots, StateSyncHealthHotspot{
				Scope:                        StateSyncHealthScopeZone,
				ZoneID:                       zoneSummary.ZoneID,
				RiskLevel:                    zoneSummary.RiskLevel,
				RiskTags:                     append([]string(nil), zoneSummary.RiskTags...),
				TotalDecisions:               zoneSummary.TotalDecisions,
				WindowHitCount:               zoneSummary.WindowHitCount,
				WindowMissCount:              zoneSummary.WindowMissCount,
				ForcedSnapshotCount:          zoneSummary.ForcedSnapshotCount,
				DowngradedCount:              zoneSummary.DowngradedCount,
				ReviveProtectionCount:        zoneSummary.ReviveProtectionCount,
				ReviveProtectionObserved:     zoneSummary.ReviveProtectionObserved,
				SafeReviveActionLockCount:    zoneSummary.SafeReviveActionLockCount,
				SafeReviveActionLockObserved: zoneSummary.SafeReviveActionLockObserved,
			})
		}
		for _, scene := range zone.Scenes() {
			if scene == nil {
				continue
			}
			sceneSummary := r.StateSyncSceneHealth(zone.ID(), scene.ID())
			if sceneSummary.RiskLevel == StateSyncHealthRiskNormal || (scope != "" && scope != StateSyncHealthScopeScene) {
				continue
			}
			hotspots = append(hotspots, StateSyncHealthHotspot{
				Scope:                        StateSyncHealthScopeScene,
				ZoneID:                       sceneSummary.ZoneID,
				SceneID:                      sceneSummary.SceneID,
				RiskLevel:                    sceneSummary.RiskLevel,
				RiskTags:                     append([]string(nil), sceneSummary.RiskTags...),
				TotalDecisions:               sceneSummary.TotalDecisions,
				WindowHitCount:               sceneSummary.WindowHitCount,
				WindowMissCount:              sceneSummary.WindowMissCount,
				ForcedSnapshotCount:          sceneSummary.ForcedSnapshotCount,
				DowngradedCount:              sceneSummary.DowngradedCount,
				ReviveProtectionCount:        sceneSummary.ReviveProtectionCount,
				ReviveProtectionObserved:     sceneSummary.ReviveProtectionObserved,
				SafeReviveActionLockCount:    sceneSummary.SafeReviveActionLockCount,
				SafeReviveActionLockObserved: sceneSummary.SafeReviveActionLockObserved,
			})
		}
	}

	sort.Slice(hotspots, func(i, j int) bool {
		left, right := hotspots[i], hotspots[j]
		if rank := compareInt(stateSyncHealthRiskScore(left.RiskLevel), stateSyncHealthRiskScore(right.RiskLevel)); rank != 0 {
			return rank > 0
		}
		if rank := compareInt(left.ForcedSnapshotCount, right.ForcedSnapshotCount); rank != 0 {
			return rank > 0
		}
		if rank := compareInt(left.DowngradedCount, right.DowngradedCount); rank != 0 {
			return rank > 0
		}
		if rank := compareInt(left.WindowMissCount, right.WindowMissCount); rank != 0 {
			return rank > 0
		}
		if rank := compareInt(left.TotalDecisions, right.TotalDecisions); rank != 0 {
			return rank > 0
		}
		if rank := compareInt(stateSyncHealthScopeScore(left.Scope), stateSyncHealthScopeScore(right.Scope)); rank != 0 {
			return rank > 0
		}
		return stateSyncHotspotKey(left) < stateSyncHotspotKey(right)
	})

	if len(hotspots) > limit {
		hotspots = hotspots[:limit]
	}
	return hotspots
}

// ExportStateSyncHealthSnapshot 导出一份稳定的同步健康诊断快照。
// 这个入口用于把当前世界总览与热点列表打包给 GM、排障工具或外部导出流程直接消费。
func (r *Runtime) ExportStateSyncHealthSnapshot(scope StateSyncHealthScope, limit int) StateSyncHealthSnapshot {
	if limit < 0 {
		limit = 0
	}
	snapshot := StateSyncHealthSnapshot{
		GeneratedAt: time.Now(),
		Scope:       scope,
		Limit:       limit,
		World:       r.StateSyncWorldHealth(),
		Hotspots:    r.StateSyncHealthHotspotsByScope(scope, limit),
	}
	snapshot.Version = buildStateSyncHealthSnapshotVersion(snapshot)
	return snapshot
}

// ExportStateSyncHealthSnapshotPreset 按轻量主题预设导出同步健康快照。
// 这个入口让业务层优先按“玩家/场景/区域/高风险”几个常见视图直接取数，不必每次自己拼装参数。
func (r *Runtime) ExportStateSyncHealthSnapshotPreset(preset string) StateSyncHealthSnapshot {
	normalized, scope, limit, criticalOnly := normalizeStateSyncHealthSnapshotPreset(preset)
	snapshot := r.ExportStateSyncHealthSnapshot(scope, limit)
	snapshot.Preset = normalized
	if criticalOnly {
		filtered := make([]StateSyncHealthHotspot, 0, len(snapshot.Hotspots))
		for _, hotspot := range snapshot.Hotspots {
			if hotspot.RiskLevel != StateSyncHealthRiskCritical {
				continue
			}
			filtered = append(filtered, hotspot)
		}
		snapshot.Hotspots = filtered
	}
	snapshot.Version = buildStateSyncHealthSnapshotVersion(snapshot)
	return snapshot
}

// CompareStateSyncHealthSnapshots 比较两次同步健康快照之间的变化摘要。
// 业务层可以直接用它判断热点是新增、消失还是在同一对象上继续恶化，而不必自己逐项比对。
func (r *Runtime) CompareStateSyncHealthSnapshots(before, after StateSyncHealthSnapshot) StateSyncHealthSnapshotComparison {
	before = ensureStateSyncHealthSnapshotVersion(before)
	after = ensureStateSyncHealthSnapshotVersion(after)

	comparison := StateSyncHealthSnapshotComparison{
		FromVersion:                             before.Version,
		ToVersion:                               after.Version,
		BeforePreset:                            before.Preset,
		AfterPreset:                             after.Preset,
		BeforeScope:                             before.Scope,
		AfterScope:                              after.Scope,
		BeforeLimit:                             before.Limit,
		AfterLimit:                              after.Limit,
		BeforeWorldRisk:                         before.World.RiskLevel,
		AfterWorldRisk:                          after.World.RiskLevel,
		BeforeWorldRiskTags:                     append([]string(nil), before.World.RiskTags...),
		AfterWorldRiskTags:                      append([]string(nil), after.World.RiskTags...),
		BeforeWorldReviveProtectionCount:        before.World.ReviveProtectionCount,
		AfterWorldReviveProtectionCount:         after.World.ReviveProtectionCount,
		BeforeWorldReviveProtectionObserved:     before.World.ReviveProtectionObserved,
		AfterWorldReviveProtectionObserved:      after.World.ReviveProtectionObserved,
		BeforeWorldSafeReviveActionLockCount:    before.World.SafeReviveActionLockCount,
		AfterWorldSafeReviveActionLockCount:     after.World.SafeReviveActionLockCount,
		BeforeWorldSafeReviveActionLockObserved: before.World.SafeReviveActionLockObserved,
		AfterWorldSafeReviveActionLockObserved:  after.World.SafeReviveActionLockObserved,
		BeforeHotspotCount:                      len(before.Hotspots),
		AfterHotspotCount:                       len(after.Hotspots),
	}
	comparison.AddedWorldRiskTags, comparison.RemovedWorldRiskTags = diffStateSyncRiskTags(before.World.RiskTags, after.World.RiskTags)
	comparison.WorldRiskConclusion = deriveStateSyncWorldRiskConclusion(
		before.World.RiskLevel,
		after.World.RiskLevel,
		comparison.AddedWorldRiskTags,
		comparison.RemovedWorldRiskTags,
	)

	beforeByKey := make(map[string]StateSyncHealthHotspot, len(before.Hotspots))
	for _, hotspot := range before.Hotspots {
		beforeByKey[stateSyncHotspotKey(hotspot)] = hotspot
	}
	afterByKey := make(map[string]StateSyncHealthHotspot, len(after.Hotspots))
	for _, hotspot := range after.Hotspots {
		afterByKey[stateSyncHotspotKey(hotspot)] = hotspot
	}

	keys := make([]string, 0, len(beforeByKey)+len(afterByKey))
	seen := make(map[string]struct{}, len(beforeByKey)+len(afterByKey))
	for key := range beforeByKey {
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	for key := range afterByKey {
		if _, ok := seen[key]; ok {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		beforeHotspot, beforeOK := beforeByKey[key]
		afterHotspot, afterOK := afterByKey[key]
		switch {
		case beforeOK && !afterOK:
			comparison.RemovedHotspots = append(comparison.RemovedHotspots, beforeHotspot)
		case !beforeOK && afterOK:
			comparison.AddedHotspots = append(comparison.AddedHotspots, afterHotspot)
		case beforeOK && afterOK:
			if !stateSyncHotspotEquals(beforeHotspot, afterHotspot) {
				comparison.ChangedHotspots = append(comparison.ChangedHotspots, StateSyncHealthHotspotChange{
					Scope:                              afterHotspot.Scope,
					PlayerID:                           afterHotspot.PlayerID,
					ZoneID:                             afterHotspot.ZoneID,
					SceneID:                            afterHotspot.SceneID,
					BeforeRiskLevel:                    beforeHotspot.RiskLevel,
					AfterRiskLevel:                     afterHotspot.RiskLevel,
					BeforeTotalDecisions:               beforeHotspot.TotalDecisions,
					AfterTotalDecisions:                afterHotspot.TotalDecisions,
					BeforeWindowHitCount:               beforeHotspot.WindowHitCount,
					AfterWindowHitCount:                afterHotspot.WindowHitCount,
					BeforeWindowMissCount:              beforeHotspot.WindowMissCount,
					AfterWindowMissCount:               afterHotspot.WindowMissCount,
					BeforeForcedSnapshotCount:          beforeHotspot.ForcedSnapshotCount,
					AfterForcedSnapshotCount:           afterHotspot.ForcedSnapshotCount,
					BeforeDowngradedCount:              beforeHotspot.DowngradedCount,
					AfterDowngradedCount:               afterHotspot.DowngradedCount,
					BeforeReviveProtectionCount:        beforeHotspot.ReviveProtectionCount,
					AfterReviveProtectionCount:         afterHotspot.ReviveProtectionCount,
					BeforeReviveProtectionObserved:     beforeHotspot.ReviveProtectionObserved,
					AfterReviveProtectionObserved:      afterHotspot.ReviveProtectionObserved,
					BeforeSafeReviveActionLockCount:    beforeHotspot.SafeReviveActionLockCount,
					AfterSafeReviveActionLockCount:     afterHotspot.SafeReviveActionLockCount,
					BeforeSafeReviveActionLockObserved: beforeHotspot.SafeReviveActionLockObserved,
					AfterSafeReviveActionLockObserved:  afterHotspot.SafeReviveActionLockObserved,
				})
			}
		}
	}

	sortStateSyncHotspotsForExport(comparison.AddedHotspots)
	sortStateSyncHotspotsForExport(comparison.RemovedHotspots)
	sortStateSyncHotspotChangesForExport(comparison.ChangedHotspots)
	comparison.Changed = before.Version != after.Version ||
		len(comparison.AddedWorldRiskTags) > 0 ||
		len(comparison.RemovedWorldRiskTags) > 0 ||
		len(comparison.AddedHotspots) > 0 ||
		len(comparison.RemovedHotspots) > 0 ||
		len(comparison.ChangedHotspots) > 0
	return comparison
}

// CompareStateSyncWorldRisk 比较两次同步健康快照里的 world 级风险变化。
// 当上层只关心世界风险、风险标签和复活保护期时，可直接使用这个精简入口，避免消费整份热点 diff。
func (r *Runtime) CompareStateSyncWorldRisk(before, after StateSyncHealthSnapshot) StateSyncWorldRiskComparison {
	comparison := r.CompareStateSyncHealthSnapshots(before, after)
	return StateSyncWorldRiskComparison{
		FromVersion:                             comparison.FromVersion,
		ToVersion:                               comparison.ToVersion,
		BeforePreset:                            comparison.BeforePreset,
		AfterPreset:                             comparison.AfterPreset,
		BeforeWorldRisk:                         comparison.BeforeWorldRisk,
		AfterWorldRisk:                          comparison.AfterWorldRisk,
		Conclusion:                              comparison.WorldRiskConclusion,
		BeforeWorldRiskTags:                     append([]string(nil), comparison.BeforeWorldRiskTags...),
		AfterWorldRiskTags:                      append([]string(nil), comparison.AfterWorldRiskTags...),
		AddedWorldRiskTags:                      append([]string(nil), comparison.AddedWorldRiskTags...),
		RemovedWorldRiskTags:                    append([]string(nil), comparison.RemovedWorldRiskTags...),
		BeforeWorldReviveProtectionCount:        comparison.BeforeWorldReviveProtectionCount,
		AfterWorldReviveProtectionCount:         comparison.AfterWorldReviveProtectionCount,
		BeforeWorldReviveProtectionObserved:     comparison.BeforeWorldReviveProtectionObserved,
		AfterWorldReviveProtectionObserved:      comparison.AfterWorldReviveProtectionObserved,
		BeforeWorldSafeReviveActionLockCount:    comparison.BeforeWorldSafeReviveActionLockCount,
		AfterWorldSafeReviveActionLockCount:     comparison.AfterWorldSafeReviveActionLockCount,
		BeforeWorldSafeReviveActionLockObserved: comparison.BeforeWorldSafeReviveActionLockObserved,
		AfterWorldSafeReviveActionLockObserved:  comparison.AfterWorldSafeReviveActionLockObserved,
		Changed: comparison.BeforeWorldRisk != comparison.AfterWorldRisk ||
			comparison.BeforeWorldReviveProtectionCount != comparison.AfterWorldReviveProtectionCount ||
			comparison.BeforeWorldReviveProtectionObserved != comparison.AfterWorldReviveProtectionObserved ||
			comparison.BeforeWorldSafeReviveActionLockCount != comparison.AfterWorldSafeReviveActionLockCount ||
			comparison.BeforeWorldSafeReviveActionLockObserved != comparison.AfterWorldSafeReviveActionLockObserved ||
			len(comparison.AddedWorldRiskTags) > 0 ||
			len(comparison.RemovedWorldRiskTags) > 0,
	}
}

// ExportStateSyncWorldRisk 导出默认主题的 world 级同步风险快照。
// 这个入口适合只关心世界风险总览的监控和轮询场景。
func (r *Runtime) ExportStateSyncWorldRisk() StateSyncWorldRiskSnapshot {
	return r.ExportStateSyncWorldRiskPreset(StateSyncHealthSnapshotPresetDefault)
}

// ExportStateSyncWorldRiskPreset 导出指定主题下的 world 级同步风险快照。
// 它复用完整健康快照的 preset 归一化和版本语义，但只返回世界级字段，降低外部消费成本。
func (r *Runtime) ExportStateSyncWorldRiskPreset(preset string) StateSyncWorldRiskSnapshot {
	snapshot := r.ExportStateSyncHealthSnapshotPreset(preset)
	return StateSyncWorldRiskSnapshot{
		Version:                      snapshot.Version,
		GeneratedAt:                  snapshot.GeneratedAt,
		Preset:                       snapshot.Preset,
		Scope:                        snapshot.Scope,
		Limit:                        snapshot.Limit,
		RiskLevel:                    snapshot.World.RiskLevel,
		RiskTags:                     append([]string(nil), snapshot.World.RiskTags...),
		ReviveProtectionCount:        snapshot.World.ReviveProtectionCount,
		ReviveProtectionObserved:     snapshot.World.ReviveProtectionObserved,
		SafeReviveActionLockCount:    snapshot.World.SafeReviveActionLockCount,
		SafeReviveActionLockObserved: snapshot.World.SafeReviveActionLockObserved,
	}
}

// SetStateSyncHealthTrendWindowSize 设置同步健康趋势窗口大小。
// 当窗口缩小时，已有趋势快照会立即裁剪，只保留最近的记录，避免诊断视图无限增长。
func (r *Runtime) SetStateSyncHealthTrendWindowSize(size int) {
	if size < 1 {
		size = 1
	}

	r.stateSyncHealthTrendMu.Lock()
	defer r.stateSyncHealthTrendMu.Unlock()

	r.stateSyncHealthTrendWindowSize = size
	for preset, snapshots := range r.stateSyncHealthTrendWindows {
		r.stateSyncHealthTrendWindows[preset] = trimStateSyncHealthTrendSnapshots(snapshots, size)
	}
}

// CaptureStateSyncHealthTrend 导出并记录一次同步健康趋势快照。
// 这个入口把现有主题化快照导出接到固定窗口里，让上层无需自己管理最近几次快照。
func (r *Runtime) CaptureStateSyncHealthTrend(preset string) StateSyncHealthSnapshot {
	snapshot := r.ExportStateSyncHealthSnapshotPreset(preset)

	r.stateSyncHealthTrendMu.Lock()
	defer r.stateSyncHealthTrendMu.Unlock()

	normalized := snapshot.Preset
	history := append(r.stateSyncHealthTrendWindows[normalized], cloneStateSyncHealthSnapshot(snapshot))
	r.stateSyncHealthTrendWindows[normalized] = trimStateSyncHealthTrendSnapshots(history, r.stateSyncHealthTrendWindowSize)
	return snapshot
}

// StateSyncHealthTrend 返回指定主题预设最近几次同步健康快照的趋势窗口。
// 当窗口为空时也会返回稳定的零值摘要，方便脚本和管理面板直接消费。
func (r *Runtime) StateSyncHealthTrend(preset string) StateSyncHealthTrendWindow {
	normalized, _, _, _ := normalizeStateSyncHealthSnapshotPreset(preset)

	r.stateSyncHealthTrendMu.Lock()
	windowSize := r.stateSyncHealthTrendWindowSize
	snapshots := cloneStateSyncHealthSnapshots(r.stateSyncHealthTrendWindows[normalized])
	r.stateSyncHealthTrendMu.Unlock()

	window := StateSyncHealthTrendWindow{
		Preset:           normalized,
		WindowSize:       windowSize,
		LatestConclusion: StateSyncHealthTrendConclusionFlat,
		Entries:          make([]StateSyncHealthTrendEntry, 0, len(snapshots)),
	}
	if len(snapshots) == 0 {
		return window
	}

	for _, snapshot := range snapshots {
		window.Entries = append(window.Entries, StateSyncHealthTrendEntry{
			Version:       snapshot.Version,
			GeneratedAt:   snapshot.GeneratedAt,
			Preset:        snapshot.Preset,
			Scope:         snapshot.Scope,
			Limit:         snapshot.Limit,
			WorldRisk:     snapshot.World.RiskLevel,
			WorldRiskTags: append([]string(nil), snapshot.World.RiskTags...),
			HotspotCount:  len(snapshot.Hotspots),
		})
	}

	window.Steps = make([]StateSyncHealthTrendStep, 0, max(0, len(snapshots)-1))
	for i := 1; i < len(snapshots); i++ {
		comparison := r.CompareStateSyncHealthSnapshots(snapshots[i-1], snapshots[i])
		conclusion := deriveStateSyncHealthTrendConclusion(comparison)
		window.Steps = append(window.Steps, StateSyncHealthTrendStep{
			FromVersion:          comparison.FromVersion,
			ToVersion:            comparison.ToVersion,
			Conclusion:           conclusion,
			WorldRiskConclusion:  comparison.WorldRiskConclusion,
			BeforeWorldRisk:      comparison.BeforeWorldRisk,
			AfterWorldRisk:       comparison.AfterWorldRisk,
			BeforeHotspotCount:   comparison.BeforeHotspotCount,
			AfterHotspotCount:    comparison.AfterHotspotCount,
			AddedWorldRiskTags:   append([]string(nil), comparison.AddedWorldRiskTags...),
			RemovedWorldRiskTags: append([]string(nil), comparison.RemovedWorldRiskTags...),
			Changed:              comparison.Changed,
		})
		switch conclusion {
		case StateSyncHealthTrendConclusionUpgraded:
			window.UpgradedCount++
		case StateSyncHealthTrendConclusionRecovered:
			window.RecoveredCount++
		default:
			window.FlatCount++
		}
		window.LatestConclusion = conclusion
	}
	return window
}

// diffStateSyncRiskTags 计算 world 风险标签在两次快照之间的增减集合。
// 这里保留原有标签顺序，方便导出结果直接给 GM 或排障工具展示。
func diffStateSyncRiskTags(before, after []string) (added []string, removed []string) {
	beforeSet := make(map[string]struct{}, len(before))
	for _, tag := range before {
		beforeSet[tag] = struct{}{}
	}
	afterSet := make(map[string]struct{}, len(after))
	for _, tag := range after {
		afterSet[tag] = struct{}{}
		if _, ok := beforeSet[tag]; !ok {
			added = append(added, tag)
		}
	}
	for _, tag := range before {
		if _, ok := afterSet[tag]; !ok {
			removed = append(removed, tag)
		}
	}
	return added, removed
}

// deriveStateSyncWorldRiskConclusion 给 world 级风险变化生成统一结论。
// 这让上层无需自己再拼 risk level 和 risk tags，就能直接判断是升级、降级还是仅标签变化。
func deriveStateSyncWorldRiskConclusion(beforeLevel, afterLevel StateSyncHealthRiskLevel, addedTags, removedTags []string) StateSyncWorldRiskConclusion {
	beforeScore := stateSyncHealthRiskScore(beforeLevel)
	afterScore := stateSyncHealthRiskScore(afterLevel)
	switch {
	case afterScore > beforeScore:
		return StateSyncWorldRiskConclusionUpgraded
	case afterScore < beforeScore:
		return StateSyncWorldRiskConclusionDowngraded
	case len(addedTags) > 0 || len(removedTags) > 0:
		return StateSyncWorldRiskConclusionTagsChanged
	default:
		return StateSyncWorldRiskConclusionUnchanged
	}
}

// deriveStateSyncHealthTrendConclusion 把快照对比结果压缩成趋势窗口最需要的三类走向。
// 这里故意不把标签波动单独升级为第四种状态，避免默认趋势接口变成复杂报表系统。
func deriveStateSyncHealthTrendConclusion(comparison StateSyncHealthSnapshotComparison) StateSyncHealthTrendConclusion {
	switch comparison.WorldRiskConclusion {
	case StateSyncWorldRiskConclusionUpgraded:
		return StateSyncHealthTrendConclusionUpgraded
	case StateSyncWorldRiskConclusionDowngraded:
		return StateSyncHealthTrendConclusionRecovered
	default:
		return StateSyncHealthTrendConclusionFlat
	}
}

// SetStateSyncDecisionHistorySize 设置玩家同步决策历史窗口大小。
// 当窗口缩小时，已有历史会立即裁剪，只保留最近的记录。
func (r *Runtime) SetStateSyncDecisionHistorySize(size int) {
	if size < 1 {
		size = 1
	}

	r.stateSyncDecisionMu.Lock()
	defer r.stateSyncDecisionMu.Unlock()

	r.stateSyncDecisionHistorySize = size
	for playerID, history := range r.stateSyncDecisionHistories {
		r.stateSyncDecisionHistories[playerID] = trimStateSyncDecisionHistory(history, size)
	}
}

// SetSceneSyncConfig 设置观察者差量同步收敛器的运行参数。
// 这里统一覆盖后续新建或重置 collector 的默认配置，便于按项目类型调整兴趣层半径和压力阈值。
func (r *Runtime) SetSceneSyncConfig(config SceneSyncConfig) {
	if r == nil {
		return
	}
	r.sceneSyncConfigMu.Lock()
	defer r.sceneSyncConfigMu.Unlock()
	r.sceneSyncConfig = normalizeSceneSyncConfig(config)
}

// SceneSyncConfig 返回当前观察者差量同步收敛器正在使用的规范化配置副本。
// 调用方拿到的是值拷贝，避免外部直接修改 runtime 内部共享配置。
func (r *Runtime) SceneSyncConfig() SceneSyncConfig {
	if r == nil {
		return normalizeSceneSyncConfig(SceneSyncConfig{})
	}
	r.sceneSyncConfigMu.RLock()
	defer r.sceneSyncConfigMu.RUnlock()
	return r.sceneSyncConfig
}

// ConfirmStateSync 记录一次客户端同步确认。
// 当客户端版本与当前权威版本一致时，它只推进确认游标；当发现版本缺口或漂移时，会主动回推一份权威快照做纠偏。
func (r *Runtime) ConfirmStateSync(playerID string, clientVersion uint64) (world.SyncEnvelope, bool, error) {
	// 旧入口只携带事件版本，不应因后台观察者帧是否恰好生成而改变确认结果。
	// 需要帧回放的客户端使用 ConfirmStateSyncWithOptions 或 ConfirmStateSyncWithCursor。
	decision, err := r.confirmStateSync(playerID, ClientSyncCursor{EventVersion: clientVersion}, ConfirmStateSyncOptions{}, false)
	if err != nil {
		return world.SyncEnvelope{}, false, err
	}
	return decision.Envelope, decision.Mode == StateSyncModeSnapshot, nil
}

// ConfirmStateSyncWithCursor 记录一次带观察者差量帧游标的同步确认。
// 这个入口会优先命中观察者帧窗口回放；命不中时再退回旧事件回放或权威快照纠偏。
func (r *Runtime) ConfirmStateSyncWithCursor(playerID string, cursor ClientSyncCursor) (StateSyncDecision, error) {
	return r.confirmStateSync(playerID, cursor, ConfirmStateSyncOptions{}, true)
}

// ConfirmStateSyncWithOptions 记录一次带策略的客户端同步确认。
// 这个入口会返回结构化结果，便于网关、调试层和更细的恢复策略直接判断本次是回放还是快照降级。
func (r *Runtime) ConfirmStateSyncWithOptions(playerID string, clientVersion uint64, options ConfirmStateSyncOptions) (StateSyncDecision, error) {
	return r.confirmStateSync(playerID, ClientSyncCursor{EventVersion: clientVersion}, options, true)
}

func (r *Runtime) confirmStateSync(playerID string, clientCursor ClientSyncCursor, options ConfirmStateSyncOptions, preferObserverFrames bool) (StateSyncDecision, error) {
	if playerID == "" {
		return StateSyncDecision{}, errors.New("player id is required")
	}

	playerCtx, zoneID, sceneID, scene, err := r.resolveStateSyncScene(playerID)
	if err != nil {
		return StateSyncDecision{}, err
	}
	latestVersion := scene.SyncVersion()

	cursor := r.StateSyncCursor(playerID)
	cursor.AckedVersion = clientCursor.EventVersion
	cursor.LastClientEventVersion = clientCursor.EventVersion
	if preferObserverFrames {
		cursor.LastClientFrameVersion = clientCursor.FrameVersion
		cursor.LastClientInterestRevision = clientCursor.InterestRevision
	}
	decision := StateSyncDecision{
		Mode:         StateSyncModeIdle,
		Reason:       StateSyncReasonUpToDate,
		AckedVersion: clientCursor.EventVersion,
		LastVersion:  latestVersion,
	}

	if clientCursor.FrameVersion == 0 && clientCursor.InterestRevision == 0 && clientCursor.EventVersion == latestVersion {
		r.setStateSyncCursor(playerID, cursor)
		r.recordStateSyncDecision(playerID, zoneID, sceneID, decision)
		return decision, nil
	}

	forceObserverCorrection := false
	if !options.ForceSnapshot {
		if preferObserverFrames {
			collector := r.ensureSceneSyncCollector(zoneID, sceneID, playerID)
			if collector != nil {
				if collector.NeedsSnapshotCorrection() && collector.HasReplayFrames() {
					forceObserverCorrection = true
				}
				if clientCursor.InterestRevision != 0 && collector.HasReplayFrames() && clientCursor.InterestRevision != collector.InterestRevision() {
					forceObserverCorrection = true
				}
			}
			replayedFrames, ok, err := r.tryReplayObserverFrames(playerID, zoneID, sceneID, scene, clientCursor)
			if err != nil {
				return StateSyncDecision{}, err
			}
			if ok {
				decision.Mode = StateSyncModeReplay
				decision.Reason = StateSyncReasonWindowHit
				decision.ReplayCount = len(replayedFrames)
				decision.ReplayedFrameVersions = make([]uint64, 0, len(replayedFrames))
				for _, frame := range replayedFrames {
					cursor.LastReplayFrameVersion = frame.FrameVersion
					decision.ReplayedFrameVersions = append(decision.ReplayedFrameVersions, frame.FrameVersion)
					lastFrame := frame
					decision.ObserverFrame = &lastFrame
				}
				for idx := len(replayedFrames) - 1; idx >= 0; idx-- {
					if envelope := observerDecisionEnvelopeFromFrame(replayedFrames[idx]); envelope.Kind != "" {
						decision.Envelope = envelope
						break
					}
				}
				if decision.Envelope.Kind == "" && clientCursor.EventVersion < latestVersion {
					if recent, ok := scene.RecentEventsAfter(clientCursor.EventVersion, 0); ok {
						deliverable := make([]world.SceneEvent, 0, len(recent))
						for _, event := range recent {
							if !r.wasSceneReplayDeliveredToPlayer(zoneID, sceneID, event.Version, playerCtx.ID()) {
								continue
							}
							deliverable = append(deliverable, event)
						}
						if len(deliverable) > 0 {
							envelope := world.NewEventEnvelope(zoneID, sceneID, scene.TickCount(), deliverable[len(deliverable)-1])
							combatState := r.BuildCombatStateSnapshot(playerID)
							if !isEmptyCombatStateSnapshot(combatState) {
								envelope.PlayerState = combatState
							}
							decision.Envelope = envelope
						}
					}
				}
				r.setStateSyncCursor(playerID, cursor)
				r.recordStateSyncDecision(playerID, zoneID, sceneID, decision)
				return decision, nil
			}
		}
	}

	if !options.ForceSnapshot && !forceObserverCorrection {
		if events, ok := scene.RecentEventsAfter(clientCursor.EventVersion, 0); ok {
			deliverable := make([]world.SceneEvent, 0, len(events))
			for _, event := range events {
				if !r.wasSceneReplayDeliveredToPlayer(zoneID, sceneID, event.Version, playerCtx.ID()) {
					continue
				}
				deliverable = append(deliverable, event)
			}

			replayed := make([]uint64, 0, len(deliverable))
			combatState := r.BuildCombatStateSnapshot(playerID)
			attachPlayerState := !isEmptyCombatStateSnapshot(combatState)
			for idx, event := range deliverable {
				envelope := world.NewEventEnvelope(zoneID, sceneID, scene.TickCount(), event)
				// 回放最后一条事件时顺带附上玩家自己的战斗私有态，
				// 这样客户端即使没有触发整包快照纠偏，也能把施法条、控制态和冷却态一起追平。
				if attachPlayerState && idx == len(deliverable)-1 {
					envelope.PlayerState = combatState
				}
				if err := r.sendToPlayer(playerID, "state_sync", "", envelope); err != nil {
					return StateSyncDecision{}, err
				}
				cursor.LastReplayVersion = event.Version
				replayed = append(replayed, event.Version)
				decision.Envelope = envelope
			}
			r.setStateSyncCursor(playerID, cursor)
			decision.Reason = StateSyncReasonWindowHit
			decision.ReplayCount = len(replayed)
			if len(replayed) > 0 {
				decision.Mode = StateSyncModeReplay
				decision.ReplayedVersions = replayed
			}
			r.recordStateSyncDecision(playerID, zoneID, sceneID, decision)
			return decision, nil
		}
	}

	authoritative, err := r.buildAuthoritativeStateSync(playerID)
	if err != nil {
		return StateSyncDecision{}, err
	}

	useObserverCorrection := forceObserverCorrection || (preferObserverFrames && r.StateSyncCursor(playerID).LastSentFrameVersion > 0)
	if useObserverCorrection {
		frame, err := r.buildObserverSnapshotCorrection(zoneID, sceneID, playerID, scene)
		if err != nil {
			return StateSyncDecision{}, err
		}
		if err := r.sendToPlayer(playerID, "state_sync", "", frame); err != nil {
			return StateSyncDecision{}, err
		}
		decision.ObserverFrame = &frame
	} else if err := r.sendToPlayer(playerID, "state_sync", "", authoritative); err != nil {
		return StateSyncDecision{}, err
	}
	r.resetSceneSyncCollector(zoneID, sceneID, playerID, scene)
	cursor.LastCorrectionVersion = authoritative.Version
	r.setStateSyncCursor(playerID, cursor)
	decision.Mode = StateSyncModeSnapshot
	decision.Downgraded = true
	if options.ForceSnapshot {
		decision.Reason = StateSyncReasonForcedSnapshot
	} else {
		decision.Reason = StateSyncReasonWindowMiss
	}
	decision.CorrectionVersion = authoritative.Version
	decision.Envelope = authoritative
	r.recordStateSyncDecision(playerID, zoneID, sceneID, decision)
	return decision, nil
}

// tryReplayObserverFrames 尝试按观察者差量帧窗口回放缺失同步。
// 它只在客户端显式携带了帧游标时启用；一旦命中，就复用原有 state_sync 外层壳逐帧回推。
func (r *Runtime) tryReplayObserverFrames(playerID, zoneID, sceneID string, scene *world.Scene, clientCursor ClientSyncCursor) ([]ObserverSyncFrame, bool, error) {
	if playerID == "" || zoneID == "" || sceneID == "" || scene == nil {
		return nil, false, nil
	}
	collector := r.ensureSceneSyncCollector(zoneID, sceneID, playerID)
	if clientCursor.FrameVersion == 0 && clientCursor.InterestRevision == 0 {
		if collector == nil || !collector.HasReplayFrames() {
			return nil, false, nil
		}
	} else if clientCursor.FrameVersion == 0 && clientCursor.InterestRevision != 0 {
		return nil, false, nil
	}

	if collector == nil {
		return nil, false, nil
	}
	if collector.NeedsSnapshotCorrection() {
		return nil, false, nil
	}
	if clientCursor.InterestRevision != 0 && clientCursor.InterestRevision != collector.InterestRevision() {
		return nil, false, nil
	}

	frames, ok := collector.FramesAfter(clientCursor.FrameVersion)
	if !ok || len(frames) == 0 {
		return nil, false, nil
	}

	if clientCursor.FrameVersion == 0 && clientCursor.InterestRevision == 0 && clientCursor.EventVersion > 0 {
		filtered := make([]ObserverSyncFrame, 0, len(frames))
		for _, frame := range frames {
			if frame.SceneVersion > clientCursor.EventVersion {
				filtered = append(filtered, frame)
			}
		}
		frames = filtered
		if len(frames) == 0 {
			return nil, false, nil
		}
	}

	replayed := make([]ObserverSyncFrame, 0, len(frames))
	combatState := r.BuildCombatStateSnapshot(playerID)
	attachPlayerState := !isEmptyCombatStateSnapshot(combatState)
	for _, frame := range frames {
		replayFrame := frame
		replayFrame.SyncMode = ObserverSyncModeDeltaFrame
		if attachPlayerState && replayFrame.PlayerState == nil {
			replayFrame.PlayerState = combatState
		}
		if err := r.sendToPlayer(playerID, "state_sync", "", replayFrame); err != nil {
			return nil, false, err
		}
		replayed = append(replayed, replayFrame)
	}
	return replayed, true, nil
}

// ForceStateSyncCorrection 主动向玩家推送一次权威同步快照。
// 这个入口可用于客户端发现玩家私有状态漂移，或网关层想要强制做一次重同步时复用。
func (r *Runtime) ForceStateSyncCorrection(playerID string) (world.SyncEnvelope, error) {
	decision, err := r.ForceStateSyncCorrectionDetailed(playerID)
	if err != nil {
		return world.SyncEnvelope{}, err
	}
	return decision.Envelope, nil
}

// ForceStateSyncCorrectionDetailed 主动向玩家推送一次权威同步快照，并返回结构化结果。
// 它等价于显式跳过回放、直接快照纠偏，适合网关或调试层做强制降级。
func (r *Runtime) ForceStateSyncCorrectionDetailed(playerID string) (StateSyncDecision, error) {
	if playerID == "" {
		return StateSyncDecision{}, errors.New("player id is required")
	}
	return r.ConfirmStateSyncWithOptions(playerID, r.StateSyncCursor(playerID).AckedVersion, ConfirmStateSyncOptions{
		ForceSnapshot: true,
	})
}

func (r *Runtime) buildAuthoritativeStateSync(playerID string) (world.SyncEnvelope, error) {
	_, zoneID, _, scene, err := r.resolveStateSyncScene(playerID)
	if err != nil {
		return world.SyncEnvelope{}, err
	}

	envelope := world.NewSnapshotEnvelope(zoneID, scene.Snapshot())
	combatState := r.BuildCombatStateSnapshot(playerID)
	if !isEmptyCombatStateSnapshot(combatState) {
		envelope.PlayerState = combatState
	}
	return envelope, nil
}

func (r *Runtime) resolveStateSyncScene(playerID string) (*player.Context, string, string, *world.Scene, error) {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return nil, "", "", nil, errors.New("player not found")
	}

	zoneID, sceneID := playerCtx.Location()
	if zoneID == "" || sceneID == "" {
		return nil, "", "", nil, errors.New("player scene not found")
	}

	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return nil, "", "", nil, errors.New("scene not found")
	}
	r.configureSceneCombat(scene)
	r.ensureScenePump(zoneID, sceneID, scene)
	return playerCtx, zoneID, sceneID, scene, nil
}

func (r *Runtime) setStateSyncCursor(playerID string, cursor StateSyncCursor) {
	if playerID == "" {
		return
	}

	r.syncCursorMu.Lock()
	defer r.syncCursorMu.Unlock()
	r.stateSyncCursors[playerID] = cursor
}

// recordStateSyncDecision 统一记录一次成功的同步确认结果。
// 这里集中补指标、日志和审计，避免网关重连、AOI 回放和快照纠偏分别散落埋点逻辑。
func (r *Runtime) recordStateSyncDecision(playerID, zoneID, sceneID string, decision StateSyncDecision) {
	reviveProtectionObserved := stateSyncDecisionHasReviveProtection(decision)
	safeReviveActionLockObserved := stateSyncDecisionHasSafeReviveActionLock(decision)
	r.setLastStateSyncDecision(StateSyncDecisionSnapshot{
		PlayerID:                     playerID,
		ZoneID:                       zoneID,
		SceneID:                      sceneID,
		UpdatedAt:                    time.Now(),
		ReviveProtectionObserved:     reviveProtectionObserved,
		SafeReviveActionLockObserved: safeReviveActionLockObserved,
		Decision:                     cloneStateSyncDecision(decision),
	})

	r.metricInc("state_sync_confirm_total")
	switch decision.Mode {
	case StateSyncModeIdle:
		r.metricInc("state_sync_confirm_mode_idle_total")
	case StateSyncModeReplay:
		r.metricInc("state_sync_confirm_mode_replay_total")
	case StateSyncModeSnapshot:
		r.metricInc("state_sync_confirm_mode_snapshot_total")
	}

	switch decision.Reason {
	case StateSyncReasonUpToDate:
		r.metricInc("state_sync_confirm_reason_up_to_date_total")
	case StateSyncReasonWindowHit:
		r.metricInc("state_sync_confirm_reason_window_hit_total")
	case StateSyncReasonWindowMiss:
		r.metricInc("state_sync_confirm_reason_window_miss_total")
	case StateSyncReasonForcedSnapshot:
		r.metricInc("state_sync_confirm_reason_forced_snapshot_total")
	}

	if !decision.Downgraded {
		return
	}

	r.recordStateSyncCorrectionObservation(playerID, zoneID, sceneID, decision, reviveProtectionObserved, safeReviveActionLockObserved, "confirm")
}

func (r *Runtime) recordStateSyncCorrectionObservation(playerID, zoneID, sceneID string, decision StateSyncDecision, reviveProtectionObserved, safeReviveActionLockObserved bool, trigger string) {
	if !decision.Downgraded {
		return
	}

	r.metricInc("state_sync_correction_total")
	switch trigger {
	case "reconnect":
		r.metricInc("state_sync_correction_reconnect_total")
	case "confirm":
		r.metricInc("state_sync_correction_confirm_total")
	}
	if reviveProtectionObserved {
		r.metricInc("state_sync_correction_revive_protection_total")
	}
	if safeReviveActionLockObserved {
		r.metricInc("state_sync_correction_safe_revive_action_lock_total")
	}
	fields := map[string]string{
		"mode":                         string(decision.Mode),
		"reason":                       string(decision.Reason),
		"ackedVersion":                 strconv.FormatUint(decision.AckedVersion, 10),
		"lastVersion":                  strconv.FormatUint(decision.LastVersion, 10),
		"correctionVersion":            strconv.FormatUint(decision.CorrectionVersion, 10),
		"trigger":                      trigger,
		"reviveProtectionObserved":     strconv.FormatBool(reviveProtectionObserved),
		"safeReviveActionLockObserved": strconv.FormatBool(safeReviveActionLockObserved),
	}
	r.logEvent(LogLevelWarn, "state_sync_correction", playerID, zoneID, sceneID, "authoritative state sync correction pushed", fields)
	r.auditEvent("state_sync_correction", playerID, zoneID, sceneID, fields)
}

func stateSyncDecisionHasReviveProtection(decision StateSyncDecision) bool {
	combat, ok := decision.Envelope.PlayerState.(CombatStateSnapshot)
	if !ok {
		return false
	}
	return !combat.ReviveProtectedUntil.IsZero()
}

// stateSyncDecisionHasSafeReviveActionLock 判断这次同步决策里的玩家战斗快照是否仍带安全区复活行动锁。
// 这层判断用于把“快照里看得到行动锁”统一收敛到决策观测、指标和审计上。
func stateSyncDecisionHasSafeReviveActionLock(decision StateSyncDecision) bool {
	combat, ok := decision.Envelope.PlayerState.(CombatStateSnapshot)
	if !ok {
		return false
	}
	return !combat.SafeReviveActionLockedUntil.IsZero()
}

func (r *Runtime) setLastStateSyncDecision(snapshot StateSyncDecisionSnapshot) {
	if snapshot.PlayerID == "" {
		return
	}

	r.stateSyncDecisionMu.Lock()
	defer r.stateSyncDecisionMu.Unlock()
	cloned := cloneStateSyncDecisionSnapshot(snapshot)
	r.lastStateSyncDecisions[snapshot.PlayerID] = cloned
	history := append(r.stateSyncDecisionHistories[snapshot.PlayerID], cloned)
	r.stateSyncDecisionHistories[snapshot.PlayerID] = trimStateSyncDecisionHistory(history, r.stateSyncDecisionHistorySize)
}

// setLatestStateSyncDecisionView 仅更新“最近一次同步决策视图”，不写入确认历史窗口。
// 这个入口用于重连这类服务器主动恢复路径，避免把正常恢复误记成客户端状态漂移历史。
func (r *Runtime) setLatestStateSyncDecisionView(snapshot StateSyncDecisionSnapshot) {
	if snapshot.PlayerID == "" {
		return
	}

	r.stateSyncDecisionMu.Lock()
	defer r.stateSyncDecisionMu.Unlock()
	r.lastStateSyncDecisions[snapshot.PlayerID] = cloneStateSyncDecisionSnapshot(snapshot)
}

func cloneStateSyncDecisionSnapshot(snapshot StateSyncDecisionSnapshot) StateSyncDecisionSnapshot {
	snapshot.Decision = cloneStateSyncDecision(snapshot.Decision)
	return snapshot
}

func cloneStateSyncDecisionSnapshots(snapshots []StateSyncDecisionSnapshot) []StateSyncDecisionSnapshot {
	if len(snapshots) == 0 {
		return nil
	}

	cloned := make([]StateSyncDecisionSnapshot, len(snapshots))
	for i := range snapshots {
		cloned[i] = cloneStateSyncDecisionSnapshot(snapshots[i])
	}
	return cloned
}

func cloneStateSyncDecision(decision StateSyncDecision) StateSyncDecision {
	if len(decision.ReplayedVersions) > 0 {
		decision.ReplayedVersions = append([]uint64(nil), decision.ReplayedVersions...)
	}
	if len(decision.ReplayedFrameVersions) > 0 {
		decision.ReplayedFrameVersions = append([]uint64(nil), decision.ReplayedFrameVersions...)
	}
	if decision.ObserverFrame != nil {
		cloned := *decision.ObserverFrame
		if len(cloned.Enter) > 0 {
			cloned.Enter = append([]ObserverObjectView(nil), cloned.Enter...)
		}
		if len(cloned.Leave) > 0 {
			cloned.Leave = append([]ObserverObjectLeave(nil), cloned.Leave...)
		}
		if len(cloned.Updates) > 0 {
			cloned.Updates = append([]ObserverObjectView(nil), cloned.Updates...)
		}
		if len(cloned.Events) > 0 {
			cloned.Events = append([]ObserverEventView(nil), cloned.Events...)
		}
		if cloned.Snapshot != nil {
			snapshot := *cloned.Snapshot
			if len(snapshot.Actors) > 0 {
				snapshot.Actors = append([]world.ActorSnapshot(nil), snapshot.Actors...)
			}
			cloned.Snapshot = &snapshot
		}
		decision.ObserverFrame = &cloned
	}
	return decision
}

func trimStateSyncDecisionHistory(history []StateSyncDecisionSnapshot, size int) []StateSyncDecisionSnapshot {
	if size < 1 {
		size = 1
	}
	if len(history) <= size {
		return cloneStateSyncDecisionSnapshots(history)
	}
	return cloneStateSyncDecisionSnapshots(history[len(history)-size:])
}

func trimStateSyncHealthTrendSnapshots(history []StateSyncHealthSnapshot, size int) []StateSyncHealthSnapshot {
	if size < 1 {
		size = 1
	}
	if len(history) <= size {
		return cloneStateSyncHealthSnapshots(history)
	}
	return cloneStateSyncHealthSnapshots(history[len(history)-size:])
}

func deriveStateSyncHealthRisk(windowHitCount, windowMissCount, forcedSnapshotCount, downgradedCount int) (StateSyncHealthRiskLevel, []string) {
	tags := make([]string, 0, 4)
	if windowHitCount > 0 {
		tags = append(tags, "window_hit")
	}
	if windowMissCount > 0 {
		tags = append(tags, "window_miss")
	}
	if forcedSnapshotCount > 0 {
		tags = append(tags, "forced_snapshot")
	}
	if downgradedCount > 0 {
		tags = append(tags, "downgrade")
	}

	switch {
	case forcedSnapshotCount > 0:
		return StateSyncHealthRiskCritical, tags
	case windowMissCount > 0 || downgradedCount > 0:
		return StateSyncHealthRiskWarning, tags
	case windowHitCount > 0:
		return StateSyncHealthRiskAttention, tags
	default:
		return StateSyncHealthRiskNormal, nil
	}
}

func normalizeStateSyncHealthSnapshotPreset(preset string) (StateSyncHealthSnapshotPreset, StateSyncHealthScope, int, bool) {
	switch preset {
	case StateSyncHealthSnapshotPresetPlayers:
		return StateSyncHealthSnapshotPresetPlayers, StateSyncHealthScopePlayer, defaultStateSyncHealthSnapshotPresetLimit, false
	case StateSyncHealthSnapshotPresetScenes:
		return StateSyncHealthSnapshotPresetScenes, StateSyncHealthScopeScene, defaultStateSyncHealthSnapshotPresetLimit, false
	case StateSyncHealthSnapshotPresetZones:
		return StateSyncHealthSnapshotPresetZones, StateSyncHealthScopeZone, defaultStateSyncHealthSnapshotPresetLimit, false
	case StateSyncHealthSnapshotPresetCritical:
		return StateSyncHealthSnapshotPresetCritical, "", defaultStateSyncHealthSnapshotPresetLimit, true
	case StateSyncHealthSnapshotPresetDefault, "":
		return StateSyncHealthSnapshotPresetDefault, StateSyncHealthScopeScene, defaultStateSyncHealthSnapshotPresetLimit, false
	default:
		return StateSyncHealthSnapshotPresetDefault, StateSyncHealthScopeScene, defaultStateSyncHealthSnapshotPresetLimit, false
	}
}

func ensureStateSyncHealthSnapshotVersion(snapshot StateSyncHealthSnapshot) StateSyncHealthSnapshot {
	if snapshot.Version == "" {
		snapshot.Version = buildStateSyncHealthSnapshotVersion(snapshot)
	}
	return snapshot
}

func cloneStateSyncHealthSnapshot(snapshot StateSyncHealthSnapshot) StateSyncHealthSnapshot {
	cloned := snapshot
	cloned.World.RiskTags = append([]string(nil), snapshot.World.RiskTags...)
	cloned.Hotspots = cloneStateSyncHealthHotspots(snapshot.Hotspots)
	return cloned
}

func cloneStateSyncHealthSnapshots(snapshots []StateSyncHealthSnapshot) []StateSyncHealthSnapshot {
	if len(snapshots) == 0 {
		return nil
	}
	cloned := make([]StateSyncHealthSnapshot, 0, len(snapshots))
	for _, snapshot := range snapshots {
		cloned = append(cloned, cloneStateSyncHealthSnapshot(snapshot))
	}
	return cloned
}

func cloneStateSyncHealthHotspots(hotspots []StateSyncHealthHotspot) []StateSyncHealthHotspot {
	if len(hotspots) == 0 {
		return nil
	}
	cloned := make([]StateSyncHealthHotspot, 0, len(hotspots))
	for _, hotspot := range hotspots {
		hotspotClone := hotspot
		hotspotClone.RiskTags = append([]string(nil), hotspot.RiskTags...)
		cloned = append(cloned, hotspotClone)
	}
	return cloned
}

func buildStateSyncHealthSnapshotVersion(snapshot StateSyncHealthSnapshot) string {
	hasher := fnv.New64a()
	writeStateSyncSnapshotHashString(hasher, snapshot.Preset)
	writeStateSyncSnapshotHashString(hasher, string(snapshot.Scope))
	writeStateSyncSnapshotHashInt(hasher, snapshot.Limit)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.WindowSize)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.ZoneCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.ZonesWithHistory)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.SceneCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.ScenesWithHistory)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.PlayerCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.PlayersWithHistory)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.TotalDecisions)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.UpToDateCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.WindowHitCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.WindowMissCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.ForcedSnapshotCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.SnapshotCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.DowngradedCount)
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.ReviveProtectionCount)
	if snapshot.World.ReviveProtectionObserved {
		writeStateSyncSnapshotHashString(hasher, "world_revive_protection_observed")
	}
	writeStateSyncSnapshotHashInt(hasher, snapshot.World.SafeReviveActionLockCount)
	if snapshot.World.SafeReviveActionLockObserved {
		writeStateSyncSnapshotHashString(hasher, "world_safe_revive_action_lock_observed")
	}
	writeStateSyncSnapshotHashString(hasher, string(snapshot.World.RiskLevel))
	for _, tag := range snapshot.World.RiskTags {
		writeStateSyncSnapshotHashString(hasher, tag)
	}
	writeStateSyncSnapshotHashInt(hasher, len(snapshot.Hotspots))
	for _, hotspot := range snapshot.Hotspots {
		writeStateSyncSnapshotHashString(hasher, string(hotspot.Scope))
		writeStateSyncSnapshotHashString(hasher, hotspot.PlayerID)
		writeStateSyncSnapshotHashString(hasher, hotspot.ZoneID)
		writeStateSyncSnapshotHashString(hasher, hotspot.SceneID)
		writeStateSyncSnapshotHashString(hasher, string(hotspot.RiskLevel))
		writeStateSyncSnapshotHashInt(hasher, hotspot.TotalDecisions)
		writeStateSyncSnapshotHashInt(hasher, hotspot.WindowHitCount)
		writeStateSyncSnapshotHashInt(hasher, hotspot.WindowMissCount)
		writeStateSyncSnapshotHashInt(hasher, hotspot.ForcedSnapshotCount)
		writeStateSyncSnapshotHashInt(hasher, hotspot.DowngradedCount)
		writeStateSyncSnapshotHashInt(hasher, hotspot.ReviveProtectionCount)
		if hotspot.ReviveProtectionObserved {
			writeStateSyncSnapshotHashString(hasher, "revive_protection_observed")
		}
		writeStateSyncSnapshotHashInt(hasher, hotspot.SafeReviveActionLockCount)
		if hotspot.SafeReviveActionLockObserved {
			writeStateSyncSnapshotHashString(hasher, "safe_revive_action_lock_observed")
		}
		for _, tag := range hotspot.RiskTags {
			writeStateSyncSnapshotHashString(hasher, tag)
		}
	}
	return strconv.FormatUint(hasher.Sum64(), 16)
}

func writeStateSyncSnapshotHashString(hasher hash.Hash64, value string) {
	_, _ = hasher.Write([]byte(value))
	_, _ = hasher.Write([]byte{0})
}

func writeStateSyncSnapshotHashInt(hasher hash.Hash64, value int) {
	writeStateSyncSnapshotHashString(hasher, strconv.Itoa(value))
}

func stateSyncHealthRiskScore(level StateSyncHealthRiskLevel) int {
	switch level {
	case StateSyncHealthRiskCritical:
		return 4
	case StateSyncHealthRiskWarning:
		return 3
	case StateSyncHealthRiskAttention:
		return 2
	default:
		return 1
	}
}

func stateSyncHealthScopeScore(scope StateSyncHealthScope) int {
	switch scope {
	case StateSyncHealthScopePlayer:
		return 3
	case StateSyncHealthScopeScene:
		return 2
	case StateSyncHealthScopeZone:
		return 1
	default:
		return 0
	}
}

func compareInt(left, right int) int {
	switch {
	case left > right:
		return 1
	case left < right:
		return -1
	default:
		return 0
	}
}

func stateSyncHotspotKey(hotspot StateSyncHealthHotspot) string {
	return string(hotspot.Scope) + "|" + hotspot.ZoneID + "|" + hotspot.SceneID + "|" + hotspot.PlayerID
}

func stateSyncHotspotEquals(left, right StateSyncHealthHotspot) bool {
	if left.Scope != right.Scope ||
		left.PlayerID != right.PlayerID ||
		left.ZoneID != right.ZoneID ||
		left.SceneID != right.SceneID ||
		left.RiskLevel != right.RiskLevel ||
		left.TotalDecisions != right.TotalDecisions ||
		left.WindowHitCount != right.WindowHitCount ||
		left.WindowMissCount != right.WindowMissCount ||
		left.ForcedSnapshotCount != right.ForcedSnapshotCount ||
		left.DowngradedCount != right.DowngradedCount ||
		left.ReviveProtectionCount != right.ReviveProtectionCount ||
		left.ReviveProtectionObserved != right.ReviveProtectionObserved ||
		left.SafeReviveActionLockCount != right.SafeReviveActionLockCount ||
		left.SafeReviveActionLockObserved != right.SafeReviveActionLockObserved ||
		len(left.RiskTags) != len(right.RiskTags) {
		return false
	}
	for i := range left.RiskTags {
		if left.RiskTags[i] != right.RiskTags[i] {
			return false
		}
	}
	return true
}

func sortStateSyncHotspotsForExport(hotspots []StateSyncHealthHotspot) {
	sort.Slice(hotspots, func(i, j int) bool {
		left := hotspots[i]
		right := hotspots[j]
		if diff := compareInt(stateSyncHealthRiskScore(left.RiskLevel), stateSyncHealthRiskScore(right.RiskLevel)); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.ForcedSnapshotCount, right.ForcedSnapshotCount); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.DowngradedCount, right.DowngradedCount); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.WindowMissCount, right.WindowMissCount); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.TotalDecisions, right.TotalDecisions); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(stateSyncHealthScopeScore(left.Scope), stateSyncHealthScopeScore(right.Scope)); diff != 0 {
			return diff > 0
		}
		return stateSyncHotspotKey(left) < stateSyncHotspotKey(right)
	})
}

func sortStateSyncHotspotChangesForExport(changes []StateSyncHealthHotspotChange) {
	sort.Slice(changes, func(i, j int) bool {
		left := changes[i]
		right := changes[j]
		if diff := compareInt(stateSyncHealthRiskScore(left.AfterRiskLevel), stateSyncHealthRiskScore(right.AfterRiskLevel)); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.AfterForcedSnapshotCount, right.AfterForcedSnapshotCount); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.AfterDowngradedCount, right.AfterDowngradedCount); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.AfterWindowMissCount, right.AfterWindowMissCount); diff != 0 {
			return diff > 0
		}
		if diff := compareInt(left.AfterTotalDecisions, right.AfterTotalDecisions); diff != 0 {
			return diff > 0
		}
		return string(left.Scope)+"|"+left.ZoneID+"|"+left.SceneID+"|"+left.PlayerID <
			string(right.Scope)+"|"+right.ZoneID+"|"+right.SceneID+"|"+right.PlayerID
	})
}
