# Nano MMO 框架使用手册

这套手册面向两类读者：

- **框架接入方**：需要把 `nano` 接进具体 MMO 游戏项目，快速搭建运行时、场景、服务层与副本流程。
- **框架维护者**：需要理解当前主路径、内部职责边界、扩展点和排障入口，继续在现有模型上演进。

推荐阅读顺序：

1. [快速接入](../get_started.md)
2. [架构总览](./architecture.md)
3. [接入与启动](./integration.md)
4. [API 参考索引](./api-reference.md)
5. [玩法系统与服务层](./gameplay-systems.md)
6. [持久化、恢复与生命周期](./persistence-and-recovery.md)
7. [运行观测、排障与运维](./operations-and-debugging.md)
8. [扩展框架](./extending-the-framework.md)
9. [常见接入配方与清单](./recipes.md)

## 这套框架当前解决什么问题

`nano` 的定位不是传统“请求处理器 + handler glue”式游戏服务端，而是：

- 以 `Scene` 为核心的状态同步 MMO 运行时
- 以 `Runtime` 为装配中心的统一服务层
- 以 `World -> Zone -> Scene` 组织开放场景、区域迁移和实例副本
- 以 `Connection -> PlayerContext -> SceneActor` 打通接入、在线状态和仿真状态

当前主模型固定为：

- `App -> Runtime -> Gateway -> World -> Zone -> Scene`

这意味着接入和开发时有几个默认判断：

- 需要高频状态变化的内容，优先进入 `Scene`
- 需要跨场景、跨连接稳定存在的内容，优先进入 `player.Context` 或服务层
- 需要全局装配、统一入口和对外暴露的内容，优先进入 `runtime.Runtime`
- 面向业务方的简洁 API，优先从根包 `nano` 暴露

## 与旧模型的关系

当前仓库明确不再回到旧的 `component/session/cluster` 主路径。

如果你是从旧风格游戏框架迁移过来，可以这样理解：

- `Gateway` 代替“会话表 + 在线玩家管理”
- `Scene` 代替“房间 / 地图 / 战斗容器”的主要执行位置
- `Runtime` 代替“流程装配器 + 全局服务协调层”
- 各独立服务包代替“把所有业务状态都塞进 Session”

## 你应该如何使用这套手册

### 按问题查找

如果你不是按顺序通读，而是带着具体问题来找答案，优先这样看：

- 想先把服务启动起来：
  - [接入与启动](./integration.md)
- 想看一条从启动到副本、重连、观测的完整链路：
  - [接入与启动](./integration.md)
- 想知道某个能力该从 `nano`、`app`、`runtime` 还是 `world` 去接：
  - [API 参考索引](./api-reference.md)
- 想理解主路径和职责边界：
  - [架构总览](./architecture.md)
- 想接背包、邮件、匹配、掉落、公会等服务：
  - [玩法系统与服务层](./gameplay-systems.md)
- 想接快照、断线恢复、停服保存：
  - [持久化、恢复与生命周期](./persistence-and-recovery.md)
- 想做日志、指标、诊断和停服排障：
  - [运行观测、排障与运维](./operations-and-debugging.md)
- 想照着清单推进项目接入：
  - [常见接入配方与清单](./recipes.md)
- 想按场景套用现成接法：
  - [常见接入配方与清单](./recipes.md)

### 作为接入方

重点看：

- [接入与启动](./integration.md)
- [API 参考索引](./api-reference.md)
- [玩法系统与服务层](./gameplay-systems.md)
- [持久化、恢复与生命周期](./persistence-and-recovery.md)
- [运行观测、排障与运维](./operations-and-debugging.md)
- [常见接入配方与清单](./recipes.md)

目标是回答这些问题：

- 如何启动运行时并挂接世界
- 如何接玩家上线、断线、重连
- 如何建立地图、副本、怪物与驱动
- 如何接内存服务、仓储、快照和运维钩子

### 作为维护者

重点看：

- [架构总览](./architecture.md)
- [API 参考索引](./api-reference.md)
- [扩展框架](./extending-the-framework.md)
- [运行观测、排障与运维](./operations-and-debugging.md)

目标是回答这些问题：

- 哪些职责应该放在 `runtime`，哪些应该下沉到独立包
- `Scene`、`Gateway`、`player.Context` 的边界在哪里
- 怎样新增玩法能力而不破坏当前主路径
- 现有观测和诊断面能帮助你看什么，缺什么

## 手册与源码的关系

本手册默认以当前代码为准，不额外定义“理想中的框架”。

建议把这套文档理解成四类材料：

- `integration`：告诉你“先怎么接起来”
- `api-reference`：告诉你“该从哪里接”
- `gameplay / persistence / operations`：告诉你“各专题怎么展开”
- `recipes`：告诉你“如何落地和验收”

当文档与实现冲突时，请优先以：

1. `nano.go` 根包导出 API
2. `app/runtime/world/gateway/player/connection/transport` 主路径实现
3. `runtime` 和 `world` 的自动化测试

为最终依据。
