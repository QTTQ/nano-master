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
登录后即可用方向键进行预测移动和权威纠偏，按空格使用 `slash` 攻击场景中的 slime。
