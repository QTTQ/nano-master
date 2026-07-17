# 使用 Nano 开发游戏

本页面向真正要制作游戏的人，说明一个功能应该写在哪里，以及如何从内容包逐步完成地图、怪物、战斗、掉落、组队和副本。

## 1. 推荐项目结构

```text
my-game/
├── client/                 # Godot 项目
│   ├── project.godot
│   ├── scenes/
│   └── scripts/
├── server/
│   ├── main.go             # 进程启动和网络装配
│   ├── session.go          # 登录、重连、命令路由
│   └── content.json        # 地图、怪物、技能、掉落和副本
└── go.mod
```

不要把怪物血量、技能伤害、掉落物和副本波次直接写进 Go。Go 只实现通用规则，具体内容放在 JSON。

## 2. 开发顺序

推荐每次按这个顺序推进：

1. 在 `content.json` 定义地图和规则。
2. 启动时用 `nano.LoadContent` 校验全部引用。
3. 从内容创建权威场景和实体。
4. 为怪物安装 AI、掉落等 Driver。
5. 接入 Godot 命令与快照。
6. 用两个客户端验证 AOI、战斗和重连。

## 3. 内容包

一份可直接使用的内容包：

```json
{
  "maps": [
    {
      "id": "field",
      "width": 24,
      "height": 16,
      "aoiRadius": 12,
      "spawn": {"x": 1, "y": 1},
      "blocked": [{"x": 8, "y": 4}]
    },
    {
      "id": "cave",
      "width": 16,
      "height": 12,
      "aoiRadius": 10,
      "spawn": {"x": 1, "y": 1},
      "blocked": []
    }
  ],
  "skills": [
    {
      "id": "slash",
      "damage": 3,
      "range": 1,
      "cooldownMilliseconds": 150,
      "resourceCost": 1,
      "target": "enemy"
    },
    {
      "id": "bite",
      "damage": 2,
      "range": 1,
      "target": "enemy"
    }
  ],
  "player": {
    "maxResource": 20,
    "skills": ["slash"]
  },
  "ais": [
    {
      "id": "slime-ai",
      "aggroRange": 6,
      "attackSkillId": "bite"
    }
  ],
  "dropTables": [
    {
      "id": "slime-drop",
      "entries": [{"itemId": "slime-gel", "weight": 1}]
    }
  ],
  "monsters": [
    {
      "id": "slime",
      "maxHP": 12,
      "spawnX": 4,
      "spawnY": 2,
      "skills": ["bite"],
      "dropTableId": "slime-drop",
      "aiId": "slime-ai"
    }
  ],
  "instances": [
    {
      "id": "cave-run",
      "mapId": "cave",
      "maxPlayers": 4,
      "waves": [
        {"monsterIds": ["slime", "slime"]},
        {"monsterIds": ["slime"]}
      ]
    }
  ]
}
```

内容查询返回副本，修改查询结果不会污染框架持有的内容。

## 4. 创建地图和玩家

最短方式：

```go
content, err := nano.LoadContent(data)
if err != nil {
	return err
}
engine, err := nano.NewGame(content, 50*time.Millisecond)
if err != nil {
	return err
}
player, err := engine.EnterPlayer("field", "hero")
if err != nil {
	return err
}
_ = player
```

`nano.NewGame` 会为内容包中的每张地图创建一个 `world.Scene`，并配置地图边界、阻挡格、出生点和 AOI。

需要自己管理 Zone 或动态副本时，可以直接使用 `world`：

```go
definition, _ := content.Map("field")
scene, err := world.NewSceneFromMapContent(definition, 50*time.Millisecond)
if err != nil {
	return err
}
zone := world.NewZone("game")
zone.AddScene(scene)
gameWorld := world.NewWorld()
gameWorld.AddZone(zone)
```

## 5. 添加怪物和 AI

```go
definition, ok := content.Monster("slime")
if !ok {
	return errors.New("slime content not found")
}
monster, err := world.NewMonsterFromContent(definition)
if err != nil {
	return err
}
if engine.Scene("field").Enter(monster) == nil {
	return errors.New("slime already exists")
}
if err := world.ConfigureMonsterSkillsFromContent(engine.Scene("field"), "slime", definition, content); err != nil {
	return err
}
driver, err := world.NewConfiguredAIDriverForMonster("slime", definition.ID, content)
if err != nil {
	return err
}
engine.Scene("field").AddDriver(driver)
```

AI Driver 只负责选目标和提交技能意图。距离、冷却、资源、存活和伤害仍由权威 Scene 裁定。

## 6. 技能与战斗

Godot 只发送技能 ID 和目标 ID：

```go
err := engine.ApplySkill("field", nano.SkillCommand{
	PlayerID: "hero",
	Sequence: 8,
	TargetID: "slime",
	SkillID:  "slash",
})
```

服务端会从内容包读取伤害、射程、冷却、资源消耗和目标关系。不要从客户端接收 `damage`。

需要自定义职业公式时，扩展 `world.DamageCalculator` 或 `CombatResolver`，不要在网络消息处理函数里直接改生命值。

## 7. 掉落

权威掉落必须由怪物死亡事件产生：

```go
scene.AddDriver(world.NewConfiguredDropDriver(
	content,
	func(totalWeight int) int {
		return rand.Intn(totalWeight)
	},
	func(death world.ActorDiedEvent, drop game.DropEntry) {
		// 生成唯一掉落 ID，保存 death.X/death.Y 和 drop.ItemID。
	},
))
```

不要在“客户端刚刚发送攻击”后直接判断怪物是否死亡并生成掉落。只有 `ActorDiedEvent` 能保证同一只怪物只结算一次。

拾取时至少检查：

- 玩家和掉落位于同一场景。
- 玩家与掉落距离合法。
- 掉落仍存在且玩家有权拾取。
- 成功加入背包后，才从下一份权威快照移除掉落。

## 8. 队伍和副本

创建 2–8 人队伍：

```go
party, err := game.NewParty("party-1", "hero-a", 4)
if err != nil {
	return err
}
_ = party.Add("hero-b")
```

按队伍共享副本：

```go
manager := world.NewInstanceManager(content, 50*time.Millisecond)
run, created, err := manager.Join(ctx, party.ID(), "cave-run", "hero-a")
if err != nil {
	return err
}
_ = created
```

把玩家迁移到副本时使用 `Scene.TransferActorTo`，它会保留生命、资源、技能冷却和命令确认序号：

```go
_, err = field.TransferActorTo(run.Scene(), "hero-a")
```

不要删除旧 Actor 后重新调用 `world.PlayerEntity`，否则切图会错误地变成满血、满资源。

## 9. 自定义场景行为

高频行为实现为 `world.Driver`：

```go
type weatherDriver struct{}

func (weatherDriver) Tick(scene *world.Scene) {
	// 读取场景状态并执行本 Tick 行为。
}
```

Driver 必须快速、非阻塞。不要在 Tick 中访问数据库、调用 HTTP 或等待网络。慢任务放到 Scene 外部，完成后再向场景提交命令。

## 10. 状态应该放在哪里

| 状态 | 放置位置 |
| --- | --- |
| 位置、生命、技能资源、冷却、碰撞 | `world.Scene` / `SceneActor` |
| 地图、怪物、技能、掉落、副本波次 | `game.Content` / JSON |
| 客户端输入、快照、预测、插值 | `godot` |
| WebSocket/TCP 生命周期 | `transport` |
| 背包、邮件、经济、长期角色存档 | 独立服务或可选 `runtime` |

判断标准很简单：每个 Tick 都会改变并影响战斗的状态放 `world`；策划会修改的规则放 JSON；跨场景长期保存的数据放服务层。

## 11. 开发和验收循环

每次实现一个完整能力，例如“毒伤技能”或“共享副本”，按下面顺序：

1. 写内容或失败测试。
2. 实现最小规则。
3. 运行目标包测试。
4. 运行 `make check`。
5. 用两个 Godot 客户端验证真实同步。

不要一次同时改协议、战斗、存档和 UI。先让一条完整玩法链路可运行，再进入下一项。
