# 回合制战斗接入

`world/turn` 提供回合制战斗状态机。它以 `world.Driver` + `world.CommandObserver` 的形式挂接在既有权威场景上，**不修改场景内部循环，也不要求场景进入"回合模式"**。

同一个场景可以同时挂实时驱动和回合驱动，因此"实时探索 + 遇敌转回合"这类玩法不需要两套场景。

`world/turn` 自带的测试（`battle_test.go`、`concurrency_test.go`）是可直接运行的参考实现。

## 什么时候用它

| 场景 | 建议 |
| --- | --- |
| 回合制战斗、卡牌对战、答题对决 | 用 `world/turn` |
| 实时战斗、弹幕、动作 | 用 `world` 自带的实时驱动（AI Driver） |
| 同一场景里两种都要 | 两者混挂，回合制只在自己触发的战斗窗口内接管 |

回合制不会启动 AOI、碰撞、导航、位置预测和怪物 AI——这些是实时驱动的职责，回合制场景不挂对应 Driver 就没有开销。

## 最小接入

```go
scene := world.NewScene("battle", 20*time.Millisecond)
scene.Enter(world.PlayerEntity("hero"))
scene.Enter(world.NewMonster("slime", 1, 1, 600))

battle, err := turn.NewBattle(scene, turn.Config{
    Participants: []turn.Participant{
        {ActorID: "hero", Side: turn.SidePlayer, Order: 0},
        {ActorID: "slime", Side: turn.SideEnemy, Order: 1},
    },
    MaxRounds:        8,
    AutoAdvanceEnemy: true,
    EnemyPlanner: turn.EnemyPlanFunc(func(_ *turn.Battle, _ string) *world.AttackCommand {
        return &world.AttackCommand{TargetID: "hero", Damage: 40}
    }),
})
if err != nil {
    return err
}

// 结算器依赖回合管理器读取评级，因此必须在战斗创建之后再挂上去。
scene.SetCombatResolver(world.NewDefaultCombatResolver(myCalculator))

if err := scene.Start(ctx); err != nil {
    return err
}
if err := battle.Start(); err != nil {
    return err
}
```

玩家回合由业务显式推进：

```go
// 1. 先提交评级（必须在行动命令入队之前）
if _, err := battle.SubmitRating(effectID); err != nil {
    return err
}
// 2. 再提交行动
if err := battle.SubmitAction(world.AttackCommand{
    TargetID: "slime",
    Kind:     world.CombatActionSkill,
    SkillID:  "skill-a",
}); err != nil {
    return err
}
```

## 评级：框架只认结果，不认来源

`turn.Rating` 有四个标准值，判定阈值、置信度、打分权重全部由业务层决定。

| 评级 | 语义 | 框架行为 |
| --- | --- | --- |
| `RatingPerfect` | 完美表现 | 正常入队结算 |
| `RatingGood` | 合格表现 | 正常入队结算 |
| `RatingFail` | 失败表现 | 正常入队结算（伤害由 `DamageCalculator` 决定，框架不强制为 0） |
| `RatingPending` | 评测置信度不足 | **命令不入队，战斗保持等待** |

`RatingPending` 表示"这次评测没把握，请重试"：不计失败、不耗回合、不消耗额度，玩家可以重新提交。框架在状态机层保证这一点，业务层不需要自己判断"这次要不要算回合"。

评级来源通过 `RatingProvider` 插拔，框架不校验：

```go
// 低风险场景：直接采信客户端上报，评测在端侧完成，零额外请求与等待。
Ratings: turn.ClientTrustedRating{}

// 高风险场景：自定义实现，附加服务端复核、抽样审计或异常检测。
Ratings: turn.RatingFunc(func(actorID, effectID string) (turn.Rating, error) {
    // 校验 effectID 对应的原始素材、抽查云端评测结果、命中异常则降级
    return verifiedRating(actorID, effectID)
})
```

换评级来源不需要改框架。

## 伤害：框架不内置公式

`world.DamageCalculator` 决定最终伤害。框架只保证"评级已就绪"和"行动已入队"，
伤害与评级之间怎么换算完全由业务决定——可以是固定倍率表，也可以是复杂公式。

一个常见的形状是"表现越好收益越高，且高评级要有额外加成"：

```text
Fail    = 0
Good    = Base × M
Perfect = Base × M × 完美倍率 + 额外加成
```

其中 `M` 是业务自己的成长乘数。**值得留意的不变量：完美倍率应当高于 `M` 的上限。**
否则堆满成长就能让"完美表现"不再比"合格表现"划算，评级也就失去了区分意义。
框架不强制这条关系，需要的业务可以在自己的配置校验里锁住它。

```go
calculator := NewMyDamageCalculator(battle, rules, growthSource)
scene.SetCombatResolver(world.NewDefaultCombatResolver(calculator))
```

**评级必须在行动命令入队之前提交好。** `Calculate` 在场景结算时同步读取评级，必须是纯内存操作——不要在 `Calculate` 里发起网络请求或端侧评测这类耗时调用，否则会阻塞整个场景 Tick 循环。

## 敌方回合

| 模式 | 配置 | 行为 |
| --- | --- | --- |
| 自动 | `AutoAdvanceEnemy: true` | 敌方回合在 Tick 中自动推进，由 `EnemyPlanner` 决策 |
| 手动 | `AutoAdvanceEnemy: false` | 业务显式调用 `SubmitEnemyAction` |

`EnemyPlanner` 返回 `nil` 表示敌方本回合放弃行动。`EnemyTurnDelay` 用场景 Tick 而不是墙上时钟实现，因此敌方延迟在测试和回放中可复现。

## 事件

回合事件通过 `scene.Emit` 走统一版本流，因此**断线重连的增量回放和快照纠偏自动支持**。

| 事件 | 触发时机 |
| --- | --- |
| `TurnStartedEvent` | 进入某个行动者的回合 |
| `TurnEndedEvent` | 该行动者的行动已结算 |
| `BattleEndedEvent` | 战斗结束（胜利 / 失败 / 平局 / 中止） |

```go
for event := range scene.Events() {
    switch typed := event.Event.(type) {
    case turn.TurnStartedEvent:
        // 表现层切到该行动者
    case turn.BattleEndedEvent:
        // 表现层收尾
    }
}
```

## 战斗结束

| 结果 | 条件 |
| --- | --- |
| `OutcomeVictory` | 敌方全部阵亡 |
| `OutcomeDefeat` | 玩家方全部阵亡 |
| `OutcomeDraw` | 达到 `MaxRounds` 仍未分出胜负 |
| `OutcomeAborted` | 业务调用 `Abort`（玩家退出、场景销毁等） |

行动被拒绝（目标不存在、冷却中、资源不足）时回合不会推进，玩家可以重新提交——回合制不会空等一个不会到来的行动。

## 边界与注意事项

- **评级不会跨回合复用。** 进入新回合时会清掉上一个行动者遗留的评级。
- **不要在 `Calculate` 里做耗时操作。** 见上文。
- **`SubmitRating` 与 `SubmitAction` 必须成对，且评级在前。** 未提交评级时 `SubmitAction` 返回 `ErrNoRatingSubmitted`。
- **框架不校验评级来源。** 需要防作弊时由业务实现自己的 `RatingProvider`。
- **多人回合**（例如双人同队）目前需要业务在 `Participants` 里排好行动顺序，状态机本身按 `Order` 逐个推进，不含组队协同规则。

## 协议层：回合制消息

`world/turn` 是**进程内状态机**；要让客户端参与，需要通过协议层把命令送进来。
`godot` 协议提供三个回合制消息，与实时命令共用同一套 `Envelope`，
因此 Cocos、Godot 和浏览器客户端不需要为回合制单独实现连接、心跳和重连。

| 类型 | 方向 | 用途 |
| --- | --- | --- |
| `turn_rating` | 客户端 → 服务端 | 为当前行动者提交评级 |
| `turn_action` | 客户端 → 服务端 | 为当前行动者提交行动 |
| `turn_state` | 服务端 → 客户端 | 下发回合战斗权威状态 |

```go
// 服务端：把协议命令转成回合管理器调用
state, err := godot.ApplyTurnRating(battle, godot.TurnRatingCommand{PlayerID: "hero", EffectID: "perfect"})
state, err := godot.ApplyTurnAction(battle, godot.TurnActionCommand{
    PlayerID: "hero", TargetID: "slime", Kind: godot.TurnActionKindSkill, SkillID: "skill-a",
})

// 服务端：生成下发给客户端的权威状态
turnState, err := godot.BuildTurnState(scene, battle, lastDamage)
data, err := godot.Encode(godot.MessageTurnState, turnState)
```

客户端 SDK 已提供对应方法：

| SDK | 方法 |
| --- | --- |
| `sdk/cocos/NanoClient.ts` | `sendTurnRating()` / `sendTurnAction()` / `on("turnState")` / `turnState` / `isMyTurn` / `needsRetry` / `turnParticipant()` |
| `sdk/godot/NanoClient.gd` | `send_turn_rating()` / `send_turn_action()` / `turn_state_received` 信号 / `turn_state` / `is_my_turn()` / `needs_retry()` / `turn_participant()` |

完整可运行示例见 `world/turn` 的测试，它们用真实场景跑完登录开战、待定重试、
零伤害、越权拒绝与战斗结束。

### 三条协议约定

1. **评级必须在行动之前提交。** 服务端在结算伤害时同步读取评级，没有评级就提交行动会被拒绝且不消耗回合。
2. **`pending` 不是失败。** 它表示"这次评测没把握，请重试"：命令不入队、战斗保持等待、不计失败也不耗回合。`turn_state.lastRating` 会保持 `pending`，客户端据此提示重试。
3. **以 `turn_state` 为准，不要依赖事件流推进状态。** 场景事件通道在消费不及时会**丢弃**事件（`droppedEvents`），断线重连后也可能错过中间事件；状态推送保证客户端总能收敛到正确的当前回合。

### 敌方回合期间必须持续推送

敌方回合由场景 Tick 自动推进，业务层没有"敌方行动完成"的回调。
如果只在玩家行动结算后推送一次状态，客户端会**永久停在"敌方回合"界面**——
这是接入时踩到的真实缺陷。

服务端必须在敌方回合期间持续推送 `turn_state`，直到 `currentSide` 回到 `player` 或战斗结束：

```go
// 推送直到轮到玩家或战斗结束
for {
    state, err := session.state()
    if err != nil {
        return err
    }
    if err := writer.sendTurnState(ctx, state); err != nil {
        return err
    }
    if state.Ended || state.CurrentSide == string(turn.SidePlayer) {
        return nil
    }
    // 等待下一个推送周期
}
```

对应地，客户端**不要把单次 `isMyTurn === true` 当成"已经稳定"**：
它可能是敌方回合开始前残留的上一条状态。表现层应当在 `turn_state` 事件里
按 `currentSide` 与 `ended` 驱动界面。
