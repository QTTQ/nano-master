# M11 简洁引擎入口设计

根包只依赖 `game`、`world` 和 `godot`，不再导入 `app/runtime` 或邮件、经济、公会等可选服务。

`nano.NewGame(content, tickInterval)` 按内容创建地图场景和权威世界；`EnterPlayer` 应用出生点与默认技能；`ApplyInput`、`ApplySkill` 和 `Snapshot` 提供 Godot 最短接入路径；`Start/Stop` 管理场景生命周期。

旧 MMO/Web Demo 显式导入 `app`、`runtime`、`mail`、`inventory` 等可选包，以证明这些能力仍可使用，但不会污染新游戏默认入口。

验收：根包依赖图不包含 runtime 与通用服务，最小测试可从内容创建世界、进入玩家、执行输入并取得权威快照。
