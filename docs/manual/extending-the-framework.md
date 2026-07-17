# 扩展框架

## 先判断扩展位置

- 新地图、怪物、技能和副本数据：扩展 `game.Content` 与 JSON。
- 高频实时行为：实现 `world.Driver` 或战斗解析器。
- Godot 新消息：扩展 `godot` 协议，并补客户端纠偏逻辑。
- 新网络承载：放在 `transport`，不要耦合玩法。
- 跨场景长期服务：建立独立包，由可选 `runtime` 装配。

## 战斗扩展

优先使用 `CombatResolver`、`DamageCalculator`，以及 Scene 的效果伤害、治疗、护盾和仇恨入口。不要把装备、Buff、职业公式直接堆进 Scene 命令分支。

## AI 与环境扩展

Driver 应保持非阻塞：

```go
type weatherDriver struct{}

func (weatherDriver) Tick(scene *world.Scene) {
	// 读取场景状态并提交本 Tick 行为，不执行数据库或网络等待。
}
```

命令队列满时选择本 Tick 放弃或由上层重试，不要阻塞 Tick。

## 新增服务包

通用服务建议包含：

1. 清晰的数据类型和错误；
2. 默认可用的内存实现；
3. 必要时提供 repository 接口；
4. 独立行为测试；
5. 由 `runtime` 显式装配；
6. 只有高频常用入口才考虑加入根包。

## 兼容性原则

- 不恢复 `component/session/cluster` 模型。
- 不为了单个游戏把业务字段写入通用 Actor。
- 不让可选服务重新占据 `nano.NewGame` 主路径。
- 公开 API 必须有中文职责注释和回归测试。

## 提交前检查

```bash
make check
```

行为修改必须先出现能稳定失败的测试，再写实现。
