package main

import (
	"github.com/QTTQ/nano-master/achievements"
	"github.com/QTTQ/nano-master/buffs"
	"github.com/QTTQ/nano-master/instances"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/mail"
	"github.com/QTTQ/nano-master/quests"
	"github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/stats"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
)

// demoPlayerView 汇总前端最常用的玩家定位信息，避免前端自己再从多个结构里拼装当前位置。
type demoPlayerView struct {
	PlayerID string `json:"playerId"`
	ZoneID   string `json:"zoneId"`
	SceneID  string `json:"sceneId"`
}

// demoInstanceView 汇总当前玩家所在副本的最小玩法状态。
// 前端据此渲染副本 HUD，而不需要自己猜当前波次、目标和可执行动作。
type demoInstanceView struct {
	InstanceID      string           `json:"instanceId"`
	SceneTemplateID string           `json:"sceneTemplateId"`
	SceneID         string           `json:"sceneId"`
	Status          instances.Status `json:"status"`
	CurrentWave     int              `json:"currentWave"`
	TotalWaves      int              `json:"totalWaves"`
	BossID          string           `json:"bossId,omitempty"`
	Objective       string           `json:"objective"`
	RewardPreview   []string         `json:"rewardPreview,omitempty"`
	CanReset        bool             `json:"canReset"`
	CanLeave        bool             `json:"canLeave"`
}

// demoMapView 把场景权威导航网格整理成前端可直接使用的地图视图。
// 前端据此完成固定比例投影、右键落点换算和障碍渲染，避免再用演员包围盒猜地图边界。
type demoMapView struct {
	Width   int                 `json:"width"`
	Height  int                 `json:"height"`
	Blocked []navigation.Coord  `json:"blocked,omitempty"`
}

// demoState 是演示页消费的统一状态视图。
// 它把场景快照和服务层快照收敛到同一个结构，方便前端直接渲染，不再到处拼接口。
type demoState struct {
	Session      browserSessionView            `json:"session"`
	Player       demoPlayerView                `json:"player"`
	Scene        world.SceneSnapshot           `json:"scene"`
	Map          *demoMapView                  `json:"map,omitempty"`
	Combat       runtime.CombatStateSnapshot   `json:"combat"`
	Instance     *demoInstanceView             `json:"instance,omitempty"`
	Inventory    []inventory.ItemStack         `json:"inventory"`
	Mailbox      []mail.Message                `json:"mailbox"`
	Stats        map[string]stats.Value        `json:"stats"`
	Skills       skills.Profile                `json:"skills"`
	Buffs        map[string]buffs.Entry        `json:"buffs"`
	Economy      map[string]int                `json:"economy"`
	Quests       map[string]quests.Entry       `json:"quests"`
	Achievements map[string]achievements.Entry `json:"achievements"`
	Diagnostics  runtime.RuntimeDiagnostics    `json:"diagnostics"`
	Events       []jsonEvent                   `json:"events"`
}
