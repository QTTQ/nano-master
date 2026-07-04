# 快速开始

如果你已经确认要把这个框架正式接进项目，而不只是跑通最小示例，继续阅读：

- [docs/manual/README.md](./manual/README.md)

这份快速开始文档基于当前 MMO 主路径：

- `app.App`：进程生命周期入口
- `runtime.Runtime`：管理 Gateway 和世界状态
- `world.World -> Zone -> Scene`：空间仿真主路径
- `connection.Connection -> player.Context -> world.SceneActor`：玩家在线流转主路径
- `world.Monster + world.Driver`：PvE 刷怪和简单 AI 主路径

下面的示例刻意保持本地、确定性和最小依赖。它使用内存连接，让你先理解运行时模型，再决定如何接入 WebSocket 或 TCP。

## 1. 启动应用运行时

```go
ctx := context.Background()

a := nano.New(nano.Config{})
if err := a.Start(ctx); err != nil {
	log.Fatal(err)
}
defer a.Stop(context.Background())

runtime := a.Runtime()
```

`nano.App` 负责创建运行时并持有启动 / 停止行为。当前版本会直接启动一套干净的 MMO 运行时，因此很适合本地仿真、测试和无头玩法逻辑。

## 2. 建立世界

```go
scene := nano.NewScene("starter-field", 50*time.Millisecond)
if err := scene.Start(ctx); err != nil {
	log.Fatal(err)
}

zone := nano.NewZone("starter-zone")
zone.AddScene(scene)

runtime.World().AddZone(zone)
```

可以把下面这套结构理解成基础骨架：

- `World`：全局世界容器
- `Zone`：一个区域、分片、副本组或世界分区
- `Scene`：真正执行 Tick、持有 Actor 和处理命令的仿真单元

在 MMO 玩法里，移动、战斗、AI、可见性和副本流程通常都围绕 `Scene` 展开。

## 3. 接入玩家

```go
conn := nano.NewMemoryConnection("demo-conn")

actor, err := runtime.ConnectPlayer(conn, "hero-1", "starter-zone", "starter-field")
if err != nil {
	log.Fatal(err)
}
_ = actor
```

这一步内部会发生：

1. Gateway 把在线连接绑定到玩家上下文
2. 玩家上下文记录当前 `Zone/Scene`
3. 玩家以 `SceneActor` 身份进入目标场景

## 4. 挂怪物和 AI Driver

```go
type monsterDriver struct {
	spawned bool
}

func (d *monsterDriver) Tick(scene *nano.Scene) {
	if !d.spawned {
		scene.Enter(nano.NewMonster("slime-1", 6, 2, 40))
		d.spawned = true
		return
	}

	monster := scene.Actor("slime-1")
	if monster == nil || !monster.Alive() {
		return
	}

	target := scene.FindNearestActor("slime-1", nano.ActorKindPlayer, 12)
	if target == nil {
		return
	}

	mx, my := monster.Position()
	tx, ty := target.Position()
	dx, dy := 0, 0
	if tx > mx {
		dx = 1
	} else if tx < mx {
		dx = -1
	}
	if ty > my {
		dy = 1
	} else if ty < my {
		dy = -1
	}
	if dx != 0 || dy != 0 {
		scene.EnqueueCommand("slime-1", nano.MoveCommand{DX: dx, DY: dy})
	}
}

scene.AddDriver(&monsterDriver{})
```

这里的关键点是：

1. `Driver` 运行在场景 Tick 内，适合挂接刷怪、巡逻、追击等逻辑
2. `Scene.Enter(...)` 不再只服务于玩家，怪物也会进入统一事件流
3. `FindNearestActor(...)` 可以作为基础追击判断入口

## 5. 发送玩法命令

```go
if err := runtime.MovePlayer("hero-1", 3, 2); err != nil {
	log.Fatal(err)
}
if err := runtime.AttackActor("hero-1", "slime-1", 15); err != nil {
	log.Fatal(err)
}
if err := runtime.CastSkill("hero-1", "slime-1", "fireball", 21); err != nil {
	log.Fatal(err)
}

time.Sleep(80 * time.Millisecond)
for _, payload := range conn.Outbox() {
	log.Printf("event: %s", payload)
}
```

`MovePlayer` 不会直接改状态，而是把命令压入场景队列。随后由场景 Tick 消费命令、更新 Actor、发出事件，再由运行时把结果推回玩家连接。

这也是当前框架在下面这些能力上的统一执行模型：

- 移动和寻路
- 技能释放与命中结算
- PvE AI 更新
- PvP 状态变化
- 大规模战斗广播

场景同时还支持：

- 进出场景事件广播
- 玩家和怪物共享同一套场景图
- 攻击事件广播
- 带场景版本号的统一 `state_sync` 输出
- 普攻和技能分离的动作入口
- 可替换战斗解析器和伤害计算器
- 通过 `scene.AddDriver(...)` 扩展 Tick Driver
- 通过 `scene.SetAOIRadius(...)` 做 AOI 过滤
- 基于攻击命令的扣血和死亡事件

如果你要把装备、属性、Buff、抗性接进来，推荐从 `scene.SetCombatResolver(...)` 开始扩展，
把公式和判定留在战斗层，而不是继续写回场景命令分支。

## 6. 使用内建玩家服务

这一节需要区分两类示例：

- **基础可直接跑的服务调用**：适合在最小示例里马上验证
- **扩展示例**：API 本身已经存在，但通常需要你的业务继续补内容、模板或更完整的世界流程

如果你当前目标只是验证框架主路径，先跑第一类就够了，不要一次把所有服务都接进最小示例。

```go
if err := runtime.Inventory().Grant("hero-1", "potion", 3); err != nil {
	log.Fatal(err)
}

welcome := nano.NewMailMessage("Welcome", "Starter rewards")
welcome.Attachments = []nano.ItemStack{
	nano.NewItemStack("gold", 100),
}
if _, err := runtime.Mail().SendToPlayer("hero-1", welcome); err != nil {
	log.Fatal(err)
}

if _, err := runtime.Broadcast().World("system.notice", map[string]string{
	"message": "server live",
}); err != nil {
	log.Fatal(err)
}
```

上面这组调用适合放在最小快速开始里，因为它们不要求你先补太多业务前置。

下面这组是**扩展示例**。它们主要用来说明“服务层已经有这些入口”，不是建议你在第一条最小链路里全部照抄：

```go
// 下面这些调用通常需要你自己继续补物品、装备模板、社交流程、
// 属性初始化、任务配置或副本模板，适合作为第二阶段接入示例。

if err := runtime.Equipment().Equip("hero-1", "weapon", "potion"); err != nil {
	log.Printf("equip skipped in demo: %v", err)
}
if err := runtime.Warehouse().Deposit("hero-1", "potion", 1); err != nil {
	log.Printf("warehouse deposit skipped in demo: %v", err)
}
if _, _, err := runtime.Chat().World("hero-1", "hello world"); err != nil {
	log.Printf("chat skipped in demo: %v", err)
}
if guildInfo, err := runtime.Guild().Create("Starter Guild", "hero-1"); err == nil {
	_, _, _ = runtime.Chat().Guild(guildInfo.ID, "hero-1", "hello guild")
}

if err := runtime.Stats().Set("hero-1", "hp", nano.StatValue{Base: 100, Current: 100}); err != nil {
	log.Fatal(err)
}
if err := runtime.Skills().Learn("hero-1", "fireball", 1); err != nil {
	log.Fatal(err)
}
if err := runtime.Buffs().Add("hero-1", nano.BuffEntry{BuffID: "starter-shield", Stacks: 1}); err != nil {
	log.Fatal(err)
}
if err := runtime.Quests().Accept("hero-1", "main-001", 3); err != nil {
	log.Fatal(err)
}
if _, err := runtime.Achievements().Track("hero-1", "kill-100", 1, 100); err != nil {
	log.Fatal(err)
}
if err := runtime.Economy().ApplyReward("hero-1", nano.Reward{
	Currencies: []nano.CurrencyReward{{CurrencyID: "gold", Amount: 100}},
	Items:      []nano.ItemStack{nano.NewItemStack("potion", 1)},
}); err != nil {
	log.Fatal(err)
}

// CreateInstance 依赖两个前置条件：
// 1. starter-field 已经作为模板场景注册在 starter-zone 下
// 2. hero-1 当前仍然在线，且运行时能找到它的玩家上下文
instance, err := runtime.CreateInstance("starter-zone", "starter-field", []string{"hero-1"})
if err != nil {
	log.Fatal(err)
}
log.Printf("instance ready: %s scene=%s", instance.ID, instance.SceneID)
```

理解方式建议如下：

- `Inventory / Mail / Broadcast`：适合最小链路直接验证
- `Equipment / Warehouse / Stats / Skills / Buffs`：适合在角色养成和物品模型开始稳定后接入
- `Chat / Guild`：适合在多人在线外壳接入后再跑
- `Economy / CreateInstance`：适合在奖励模型和副本模板准备好后再跑

这一层的定位是：

- 背包负责通用物品堆叠，不直接承载数值策划
- 装备栏负责角色当前穿戴状态，不直接承载完整数值系统
- 邮件负责投递和附件领取，不直接绑定运营规则
- 广播负责统一在线推送出口，不把公告逻辑散落在业务代码里
- 聊天服务负责玩家发言频道，不和系统广播混在一起
- 社交服务负责队伍和关系骨架，不直接硬编码复杂社交规则
- 公会服务负责成员和职位骨架，不直接承载完整公会治理逻辑
- 仓库服务负责长期存放物品，不直接承载分页和权限业务
- 匹配服务负责排队与实例元数据，不直接承载具体副本玩法脚本
- 属性服务负责角色面板数据，不直接承载完整养成公式
- 技能服务负责学习与快捷栏，不直接承载释放判定和冷却系统
- Buff 服务负责状态效果承载，不直接承载 Tick 伤害和控制逻辑
- 任务与成就服务负责状态骨架，不直接承载剧情和奖励脚本
- 经济服务负责货币与奖励结算，不直接承载掉率、税率和拍卖规则

这样业务层可以继续保持简单写法，同时底层结构仍然清晰可替换。

## 7. 在运行时模型上继续扩展

如果要做断线重连恢复，运行时还提供了直接恢复入口：

这个调用适用于：运行时仍然持有这个玩家的上下文、最后位置和场景 Actor，或者这些状态已经先被恢复进运行时。

```go
resumeConn := nano.NewMemoryConnection("resume-conn")
snapshot, err := runtime.ReconnectPlayer(resumeConn, "hero-1")
if err != nil {
	log.Fatal(err)
}
log.Printf("resume version=%d actors=%d", snapshot.Version, len(snapshot.Snapshot.Actors))
```

真实项目里推荐把结构分成几层：

- 传输适配层把 WebSocket / TCP 包翻译成玩法意图
- Gateway 处理鉴权后的玩家接入和重连
- Scene 承担确定性的仿真工作
- Scene 之上的系统协调整个匹配、持久化、背包、公会和世界服务

尽量让你的玩法 API 围绕“运行时统一归属”和“场景命令流”来组织。

## 8. 接入运维挂点

运行时现在还直接提供一组轻量运维挂点：

```go
type memoryLogger struct{}

func (memoryLogger) Log(entry nano.LogEntry) {
	log.Printf("[%s] %s player=%s fields=%v", entry.Level, entry.Event, entry.PlayerID, entry.Fields)
}

runtime.SetLogger(memoryLogger{})
runtime.SetHeartbeatConfig(30*time.Second, 5*time.Second)

metrics := runtime.Metrics().Snapshot()
log.Printf("metrics=%v", metrics)

diagnostics := runtime.Diagnostics()
log.Printf("connections=%d online=%d", diagnostics.ConnectionCount, diagnostics.OnlinePlayerCount)
```

这一层的作用是：

- 不要求你先接 Prometheus 或 ELK 才能观测运行时
- 默认就能统计连接、重连、GM、心跳超时等关键事件
- 排查热点场景时可以直接读取统一诊断快照

如果后续要接外部平台，优先把 `Logger`、`Metrics` 和 `AuditSink` 桥接出去，而不是把运维逻辑散落进玩法代码。

## 示例

可运行示例见 [examples/demo/mmo](../examples/demo/mmo)。
