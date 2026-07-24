# Godot Demo

完整接入说明见 [Godot 客户端接入](../../../docs/godot_client.md)。第一次运行仓库建议先阅读 [10 分钟快速开始](../../../docs/quick_start.md)。

新项目可以直接复制 [可复用 Godot SDK](../../../sdk/godot/README.md)；本 Demo 保留更完整的 UI 和节点管理代码，方便对照协议与游戏循环。

使用 Godot 4 打开本目录。当前客户端已经包含：

- JSON 统一消息封装
- 输入序号
- 本地移动预测
- 权威快照确认
- 未确认输入重放纠偏
- 渲染位置插值
- 权威掉落集合纠偏，拾取成功前不乐观删除节点
- 应用层心跳和 WebSocket 断线重连

启动服务端：

```bash
go run ./examples/demo/godot/server
```

然后使用 Godot 4 打开本目录。客户端会连接 `ws://127.0.0.1:8080/game`，
登录后即可用方向键进行预测移动和权威纠偏，按空格使用 `slash` 攻击场景中的 slime，靠近黄色掉落后按 `E` 拾取。
按 `G` 加入演示队伍并查看成员列表。
按 `I` 进入由内容配置创建的 `cave-run` 副本场景。
副本完成后按 `R` 返回大地图。

多客户端调试时可以给每个 Godot 进程传入不同玩家 ID：

```bash
godot --path examples/demo/godot -- --player-id=hero-a
godot --path examples/demo/godot -- --player-id=hero-b
```

连接中断后客户端会自动重连；服务端按玩家 ID 恢复所在场景、背包和最后权威确认序号。
客户端会在登录快照后重发仍未确认的移动，服务端会拒绝重复或倒序序号，避免丢确认包造成重复移动。
即使玩家不操作，服务端也会持续推送 AOI 快照，因此其他玩家和怪物状态仍会更新。

提交前可用以下命令检查项目（需要 Godot 4 和 gdlint）：

```bash
gdlint examples/demo/godot/main.gd
godot --headless --path examples/demo/godot -- --test-drop-reconcile
godot --headless --path examples/demo/godot --quit-after 5
```

当前 Go 验收环境未安装 Godot，因此 GDScript 语法和无窗口启动需要在安装 Godot 4 的开发机上执行。
