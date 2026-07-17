# Nano 开发与维护手册

正式文档围绕当前游戏引擎主路径组织：

1. [快速开始](../get_started.md)
2. [架构与模块边界](./architecture.md)
3. [公开 API 索引](./api-reference.md)
4. [Godot 快速接入](../godot_quickstart.md)
5. [扩展框架](./extending-the-framework.md)
6. [可选 Runtime 与服务层](./optional-runtime.md)

## 阅读建议

- 只想接 Godot 游戏：阅读快速开始、架构和 Godot 接入。
- 编写地图、战斗、AI 或副本：重点阅读 `game` 与 `world` 边界。
- 需要邮件、背包、经济或匹配：显式接入 `app/runtime` 和对应独立服务包。
- 维护框架：遵守根目录 `AGENTS.md` 的里程碑、TDD、中文注释和全量验收约定。

历史实施计划不属于使用文档。完成的计划会从仓库清理，长期状态统一记录在 [project_loop.md](../project_loop.md)。
