# 快速开始

本文只介绍当前最短接入路径：

`nano → game → world → godot → transport`

如果游戏需要邮件、经济、仓库、匹配等长期服务，再阅读 [可选 Runtime 与服务层](./manual/optional-runtime.md)。

## 1. 准备内容包

```json
{
  "maps": [{
    "id": "field",
    "width": 24,
    "height": 16,
    "aoiRadius": 12,
    "spawn": {"x": 1, "y": 1},
    "blocked": [{"x": 8, "y": 4}]
  }],
  "skills": [{
    "id": "slash",
    "damage": 3,
    "range": 1,
    "cooldownMilliseconds": 150,
    "resourceCost": 1,
    "target": "enemy"
  }],
  "player": {"maxResource": 20, "skills": ["slash"]}
}
```

`nano.LoadContent` 使用严格 JSON 解码。未知字段、重复 ID、非法数值和错误引用都会在启动前返回错误。

## 2. 创建引擎

```go
package main

import (
	"context"
	"log"
	"os"
	"time"

	nano "github.com/QTTQ/nano-master"
	"github.com/QTTQ/nano-master/world"
)

func main() {
	data, err := os.ReadFile("content.json")
	if err != nil {
		log.Fatal(err)
	}
	content, err := nano.LoadContent(data)
	if err != nil {
		log.Fatal(err)
	}
	engine, err := nano.NewGame(content, 50*time.Millisecond)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := engine.EnterPlayer("field", "hero"); err != nil {
		log.Fatal(err)
	}
	if err := engine.Start(context.Background()); err != nil {
		log.Fatal(err)
	}
	defer engine.Stop()
}
```

`nano.NewGame` 会复制并校验内容包，为每张地图创建权威 `world.Scene`。调用方之后修改原始 `Content` 不会污染已启动规则。

## 3. 提交 Godot 输入

```go
err := engine.ApplyInput("field", nano.InputCommand{
	PlayerID: "hero",
	Sequence: 1,
	MoveX:    1,
	MoveY:    0,
})
if err != nil {
	log.Fatal(err)
}
```

输入只进入场景命令队列。位置、碰撞、阻挡和命令序号由权威 Tick 最终裁定。

## 4. 获取快照

```go
snapshot, err := engine.Snapshot("field", "hero")
if err != nil {
	log.Fatal(err)
}
log.Printf("tick=%d position=(%d,%d)", snapshot.Tick, snapshot.Player.X, snapshot.Player.Y)
```

Godot 客户端应使用：

1. 本地预测输入；
2. 根据 `acknowledgedSequence` 删除已确认输入；
3. 回到权威位置；
4. 重放未确认输入；
5. 对其他 Actor 做插值显示。

## 5. 添加内容怪物

```go
definition, ok := content.Monster("slime")
if !ok {
	log.Fatal("slime content not found")
}
monster, err := world.NewMonsterFromContent(definition)
if err != nil {
	log.Fatal(err)
}
engine.Scene("field").Enter(monster)
```

完整登录、移动、战斗、掉落、组队、副本和重连示例位于 `examples/demo/godot`。

## 6. 质量检查

```bash
make check
```

Godot 验收见 [Godot 快速接入](./godot_quickstart.md)。
