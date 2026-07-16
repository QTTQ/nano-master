# Godot 快速接入

## 1. 启动示例

```bash
go run ./examples/demo/godot/server
```

使用 Godot 4 打开 `examples/demo/godot/project.godot`。

## 2. 修改内容

编辑 `examples/demo/godot/server/content.json` 即可替换玩法内容。

地图定义：

```json
{
  "id": "field",
  "width": 24,
  "height": 16,
  "aoiRadius": 12,
  "spawn": {"x": 0, "y": 0},
  "blocked": [{"x": 8, "y": 4}]
}
```

技能与怪物：

```json
{
  "skills": [{
    "id": "slash",
    "damage": 3,
    "range": 1,
    "cooldownMilliseconds": 150,
    "resourceCost": 1,
    "target": "enemy"
  }],
  "player": {"maxResource": 20, "skills": ["slash"]},
  "monsters": [{
    "id": "slime",
    "maxHP": 12,
    "spawnX": 4,
    "spawnY": 0,
    "dropTableId": "slime-drop"
  }]
}
```

副本波次：

```json
{
  "id": "cave-run",
  "mapId": "cave",
  "maxPlayers": 4,
  "waves": [
    {"monsterIds": ["slime", "slime"]},
    {"monsterIds": ["slime-king"]}
  ]
}
```

启动时 `game.Load` 会拒绝重复 ID、非法地图坐标、非正生命/伤害/权重，以及不存在的技能、AI、掉落表、地图或怪物引用。

## 3. Godot 协议

客户端统一发送：

```json
{"type":"input","payload":{"playerId":"hero","sequence":1,"moveX":1,"moveY":0}}
```

服务端返回 `snapshot`，包含：

- `sceneId` 和服务器 Tick。
- `acknowledgedSequence`。
- AOI 范围内的玩家和怪物。
- 当前掉落和背包。
- 当前技能资源。
- 副本波次与完成状态。

Godot 应先本地预测输入，收到快照后回到权威位置，移除已确认输入，再重放未确认输入。参考实现位于 `examples/demo/godot/main.gd`。

## 4. 扩展原则

- 新内容字段放在 `game`，由 JSON 驱动。
- 高频权威状态和 Tick 行为放在 `world`。
- Godot 消息和预测/纠偏放在 `godot`。
- 网络承载放在 `transport`。
- 邮件、经济、拍卖等可选玩法服务直接使用对应独立包，不进入最小引擎主路径。
