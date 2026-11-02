# 10 分钟快速开始

本页先让你看到一个可以登录、移动、打怪、掉落、组队和进副本的 Godot 游戏，再说明怎样在自己的 Go 项目中创建 Nano 引擎。

仓库提供两个 Demo：

- `examples/demo/godot`：主 Demo，验证 Godot 协议、预测、AOI 和小型多人游戏流程。
- `examples/demo/webmmo`：浏览器 Demo，使用 HTTP/SSE 验证 Runtime、背包、邮件、经济、技能、任务、成就和副本服务。

## 1. 准备环境

- Go 版本以仓库 `go.mod` 为准。
- Godot 4。
- 首次构建需要网络下载 Go 模块。

在仓库根目录执行：

```bash
go mod download
```

## 2. 启动完整 Demo

先启动 Go 权威服务：

```bash
go run ./examples/demo/godot/server
```

看到下面日志说明服务已经监听：

```text
Godot demo server listening on ws://127.0.0.1:8080/game
```

然后用 Godot 4 打开：

```text
examples/demo/godot/project.godot
```

也可以直接从命令行启动：

```bash
godot --path examples/demo/godot
```

操作方式：

- 方向键：移动。
- 空格：攻击当前怪物。
- `E`：拾取附近掉落。
- `G`：加入演示队伍。
- `I`：进入 `cave-run` 副本。
- `R`：副本完成后返回大地图。

这个 Demo 已覆盖：登录、AOI、权威移动、本地预测、技能、怪物死亡、掉落、背包、组队、副本和断线重连。

### 只想先看 Web 版

Web Demo 不需要安装 Godot：

```bash
go run ./examples/demo/webmmo
```

默认访问：

```text
http://127.0.0.1:8080
```

如果 8080 已被占用，程序会自动选择其他端口，按终端打印的地址打开浏览器。也可以指定端口：

```bash
DEMO_ADDR=:9090 go run ./examples/demo/webmmo
```

Web 版可以体验权威寻路、怪物追击、普攻和技能、背包、邮件、经济、任务、成就、广播、副本失败重置和运行时诊断。详细操作见 [Web MMO Demo 说明](../examples/demo/webmmo/README.md)。

这个 Web Demo 是独立的 HTTP/SSE 示例，不是 Godot WebSocket Demo 的浏览器移植。若要让普通 Web 页面连接 Nano 主 WebSocket 协议，请使用 [TypeScript SDK](../sdk/cocos/README.md)，它只依赖浏览器标准 `WebSocket`。

### 可选能力自检

仓库还提供了两条独立验证链路，全部通过即可确认环境就绪：

```bash
# 集群/分布式：注册中心、场景服务器、网关、服务发现、心跳保活、数据转发
go run ./examples/cluster

# 存储与数据库：SQLite 持久化与事务、Redis 缓存、SQLite+Redis 组合、MySQL 原子乐观写
go run ./examples/storage
```

- `examples/cluster` 在本机同时启动注册中心、场景服务器和网关，模拟客户端验证握手、路由与转发，无需外部依赖。
- `examples/storage` 的 SQLite 链路无需外部服务；Redis 默认连接 `127.0.0.1:6379`（可用 `STORAGE_REDIS_ADDR` 覆盖）；提供 `STORAGE_MYSQL_DSN` 时才验证 MySQL 仓储。
- 各能力的状态与缺口见 [能力缺口与规划方向](./roadmap_and_gaps.md)。

## 3. 启动两个玩家

保持 Go 服务运行，再开两个终端：

```bash
godot --path examples/demo/godot -- --player-id=hero-a
```

```bash
godot --path examples/demo/godot -- --player-id=hero-b
```

两个玩家进入 AOI 范围后，会在彼此客户端中出现。这是以后检查多人同步最直接的方法。

## 4. 在自己的 Go 项目中使用

创建项目并添加依赖：

```bash
mkdir my-game-server
cd my-game-server
go mod init example.com/my-game-server
go get github.com/QTTQ/nano-master
```

创建 `content.json`：

```json
{
  "maps": [
    {
      "id": "field",
      "width": 24,
      "height": 16,
      "aoiRadius": 12,
      "spawn": {"x": 1, "y": 1},
      "blocked": [{"x": 8, "y": 4}]
    }
  ],
  "skills": [
    {
      "id": "slash",
      "damage": 3,
      "range": 1,
      "cooldownMilliseconds": 150,
      "resourceCost": 1,
      "target": "enemy"
    }
  ],
  "player": {
    "maxResource": 20,
    "skills": ["slash"]
  }
}
```

创建 `main.go`：

```go
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	nano "github.com/QTTQ/nano-master"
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

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err := engine.Start(ctx); err != nil {
		log.Fatal(err)
	}
	defer engine.Stop()

	<-ctx.Done()
}
```

运行：

```bash
go run .
```

这里创建的是权威游戏内核。要接入真实 Godot 客户端，还需要按 [Godot 客户端接入](./godot_client.md) 增加 WebSocket 会话和快照发送。

## 5. 根据你的开发目标继续阅读

快速开始到这里已经结束。下面是不同开发目标对应的专题指南，不是框架或文档的未完成项：

- 想制作自己的地图、怪物、技能、AI、掉落和副本：阅读 [使用 Nano 开发游戏](./game_development.md)。
- 想把自己的 Godot 项目连接到 Nano，并实现预测和权威纠偏：阅读 [Godot 客户端接入](./godot_client.md)。
- 新 Godot 项目想直接复用连接层：复制 [Godot SDK](../sdk/godot/README.md)；Cocos Creator 或普通 Web 前端复制 [TypeScript SDK](../sdk/cocos/README.md)。
- 游戏已经需要背包、邮件、经济和持久化存档：阅读 [可选服务与 Runtime](./optional_services.md)。

## 6. 常见问题

### 内容加载失败

`nano.LoadContent` 会拒绝未知 JSON 字段、重复 ID、越界坐标、非法数值和不存在的引用。先根据返回错误修正 `content.json`，不要跳过校验。

### 输入发送后位置没有立即变化

这是正常的。输入先进入权威场景队列，在下一个 Tick 结算。Godot 本地可以先预测显示，最终位置以服务端快照为准。

### 为什么 `nano.NewGame` 没有自动启动 WebSocket

网络地址、登录方式和会话数据属于具体游戏。Nano 提供 `godot` 协议和 `transport` 承载，但不会替你的游戏决定账号、角色和存档结构。完整写法可以直接参考 `examples/demo/godot/server`。
