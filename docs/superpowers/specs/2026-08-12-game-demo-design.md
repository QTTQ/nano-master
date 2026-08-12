# 英勇之地风格游戏 Demo 设计

## 概述

在 `examples/demo/game/` 下新建一个独立的 Web MMO 游戏 demo，以"英勇之地"风格呈现，
同时完整覆盖 nano 框架的各服务层能力。

## 架构

```
examples/demo/game/
├── main.go          # 入口，启动服务器
├── server.go        # 路由注册、中间件
├── handlers.go      # API 处理器
├── state.go         # 游戏状态类型
├── session.go       # Session 管理（含断线重连）
├── assets.go        # 地图/怪物/物品配置数据
├── static/
│   ├── index.html   # 主页面
│   ├── style.css    # 游戏 UI 样式
│   └── app.js       # Canvas 渲染 + 游戏循环
```

## 后端设计

### 核心状态

```go
type PlayerState struct {
    ID       string
    X, Y     float64
    HP, MaxHP int
    MP, MaxMP int
    Level    int
    Exp      int
    ExpNext  int
    Gold     int
    Attack   int
    Defense  int
    Weapon   string  // 装备物品 ID
    Armor    string
    Accessory string
}

type MonsterState struct {
    ID      string
    Kind    string    // slime / wolf / treant / boss
    X, Y    float64
    HP, MaxHP int
    Attack  int
    Defense int
    ExpReward int
    Alive   bool
    RespawnAt int64   // 重生时间戳
}
```

### 新增 API

| 方法 | 路径 | 用途 |
|------|------|------|
| POST | /api/action/attack | 攻击指定目标 |
| POST | /api/action/skill | 施放技能 |
| POST | /api/action/pickup | 拾取掉落物 |
| POST | /api/action/equip | 装备物品 |
| POST | /api/action/unequip | 卸下装备 |
| POST | /api/action/levelup | 升级加点 |
| GET  | /api/drops | 获取场景掉落物 |
| GET  | /api/state | 全量状态同步 |

### SSE 事件

| 事件 | 用途 |
|------|------|
| state | 全量状态同步 |
| entity_move | 实体移动 |
| entity_damage | 伤害事件（含伤害数值） |
| entity_death | 实体死亡 |
| entity_spawn | 实体刷新 |
| drop_appear | 掉落物出现 |
| drop_pickup | 掉落物被拾取 |
| level_up | 玩家升级 |
| exp_gain | 经验获得 |
| gold_gain | 金币获得 |
| item_acquired | 获得物品 |
| notification | 系统通知 |

## 前端设计

### 渲染层

- 地形：35x20 网格，支持草地/水/森林/石地/墙壁
- 角色：彩色几何图形 + 方向箭头
- 怪物：不同颜色/形状（史莱姆=绿圆，狼=棕三角，树精=绿方，Boss=红大圆）
- 血条：角色头顶，红/绿条
- 伤害数字：浮动上飘，1秒后淡出
- 小地图：右上角，缩略显示全图

### UI 层

- HUD：左上角等级/HP/MP/EXP条/金币
- 技能栏：底部 Q/W/E/R 快捷键 + 自动攻击切换
- 侧面板：背包/装备/邮件/任务/成就（Tab 切换）
- 通知：击杀/升级/获得物品等浮动提示

### 游戏循环

```
requestAnimationFrame 驱动:
  1. 读取输入（WASD + 技能键）
  2. 发送输入到服务器（节流）
  3. 插值平滑移动
  4. 渲染场景
  5. 处理 SSE 事件
```

## 服务层集成

所有服务通过游戏内机制自然呈现：

- **背包**：/api/inventory 掉落自动拾取
- **装备**：/api/equip 背包中装备物品
- **经济**：金币击杀掉落，显示在 HUD
- **邮件**：升级/成就奖励通过邮件发送
- **技能**：Q/W/E/R 快捷键绑定
- **任务**：击杀/收集任务，进度实时更新
- **成就**：等级/击杀里程碑
- **Buff**：装备/技能触发效果
- **副本**：Boss 独立副本场景

## 非目标

- 不需要真实的精灵图/音效
- 不需要物理引擎
- 不需要持久化（纯内存）
- 不需要多场景跨服