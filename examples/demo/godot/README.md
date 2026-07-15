# Godot Demo

使用 Godot 4 打开本目录。当前客户端已经包含：

- JSON 统一消息封装
- 输入序号
- 本地移动预测
- 权威快照确认
- 未确认输入重放纠偏
- 渲染位置插值

启动服务端：

```bash
go run ./examples/demo/godot/server
```

然后使用 Godot 4 打开本目录。客户端会连接 `ws://127.0.0.1:8080/game`，
登录后即可用方向键进行预测移动和权威纠偏，按空格使用 `slash` 攻击场景中的 slime，靠近黄色掉落后按 `E` 拾取。
按 `G` 加入演示队伍并查看成员列表。
按 `I` 进入由内容配置创建的 `cave-run` 副本场景。
副本完成后按 `R` 返回大地图。

连接中断后客户端会自动重连；服务端按玩家 ID 恢复所在场景和背包快照。

提交前可用以下命令检查项目；仓库已使用 Godot 4.7.1 验收通过：

```bash
gdlint examples/demo/godot/main.gd
godot --headless --path examples/demo/godot --editor --quit
godot --headless --path examples/demo/godot --quit-after 5
```
