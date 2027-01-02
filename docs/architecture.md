# 系统架构

[返回首页](../README.md) · [部署指南](deployment.md)

![请求从 React 进入应用服务、模型与数据层，最终写入历史](assets/diagrams/architecture.svg)

## 一次请求如何执行

1. React 为发送准备请求编号和执行编号。草稿、图片和资料选择与这次发送关联。
2. Gin 接收普通请求或 SSE 请求，应用层核对身份、会话和资料范围，处理重试及执行归属。
3. Agent 根据当前请求建立上下文和可用工具集合。模型可以直接回答，也可以请求工具。
4. Go 检查参数、执行权限和剩余额度，执行工具并登记当前请求的证据。
5. 模型基于可用结果组织回答。交付层按内容类型核对原文、引用和确定性结果。
6. 应用层按执行身份保存终态。流式完成事件在持久化成功后发送。

## 接入与会话

[服务入口](../GopherAI-v2/main.go)调用[装配模块](../GopherAI-v2/internal/app)，负责初始化存储、后台任务和 HTTP 服务。
[HTTP 接入层](../GopherAI-v2/internal/transport/httpapi)处理协议和身份信息。
普通问答使用 `POST /api/v1/AI/chat/auto`，流式问答使用 `POST /api/v1/AI/chat/auto/stream`。

[聊天应用服务](../GopherAI-v2/internal/application/chat)管理请求准备、租约、停止与结果保存。
同一请求的重生成可能对应新的执行编号。旧执行迟到时，不能替新执行提交结果。
历史列表、搜索和指定消息定位按账号与会话限定读取范围。

## 决策和工具循环

模型负责理解、规划、决策、纠正和表达。Go 负责权限、协议、执行、预算、证据核验及交付。

- [Runtime](../GopherAI-v2/internal/agent/runtime/runner.go)准备模型和工具，选择直答或进入循环。需要资料依据时不能使用无来源的直答替代。
- [Loop](../GopherAI-v2/internal/agent/loop/loop.go)组织决策、执行、结果反馈和循环退出。首轮偏好给模型提供选择空间，明确禁令限制可用工具。
- [Planner](../GopherAI-v2/internal/agent/planner)检查任务依赖和输出要求。默认关闭自主规划，开启后也要等计划获准才使用规划预算。
- [Executor](../GopherAI-v2/internal/agent/executor)控制工具并发、重试和执行配额。并发结果按调用顺序合并，纠正和重规划均有上限。
- [工具适配器](../GopherAI-v2/internal/tools)负责各工具的参数和结果。天气请求通过[独立 MCP 服务](../GopherAI-v2/common/mcp)完成。

## 模型和数据访问

[LLM Gateway](../GopherAI-v2/internal/llm)通过 Eino 接入 DeepSeek 对话模型，管理调用预算、并发、错误和用量，分别统计实际提交与最终采用的候选。
[百炼 Embedding 客户端](../GopherAI-v2/internal/llm/bailian)通过独立的 HTTP 请求向量化文档与检索词，分别限制两类请求的并发并设置超时。对话费用估算依赖本地价格配置，不含向量化费用，以服务商账单为准。

[数据层](../GopherAI-v2/internal/data)提供 MySQL 读写、资料检索和向量访问。
[领域类型](../GopherAI-v2/internal/domain)表达聊天、资料范围等共享契约。应用初始化负责连接具体实现。

## 资料检索与索引

默认使用关键词检索。混合模式合并关键词和向量候选，`hybrid-ranked` 还执行重排与证据过滤。
[索引任务](../GopherAI-v2/internal/application/indexing)依据文档和索引版本生成分段向量，向量写入 Qdrant，任务和状态保留在 MySQL。
检索只使用当前授权范围内的有效资料。索引不可用时应结合工具状态判断实际取得的证据。

## 上下文和记忆

[提示构建](../GopherAI-v2/internal/agent/prompt)在输入预算内组织本轮问题、近期消息、摘要和记忆。
[历史读取](../GopherAI-v2/internal/agent/history)支持按需定位与展开，避免每轮传入完整历史。
[记忆模块](../GopherAI-v2/internal/agent/memory)处理摘要和长期上下文。资料范围变化、删除和旧问题重试都需要重新核对可用范围。

## 证据与引用

[证据模块](../GopherAI-v2/internal/agent/evidence)记录事实及派生关系，[引用模块](../GopherAI-v2/internal/agent/citation)管理来源编号和原文位置。
来源失效或计划变更后，依赖旧证据的结果需要重新核对。
[回答处理](../GopherAI-v2/internal/agent/response)按正文、表格单元格和结构化字段检查引用与数值。
相邻单元格的来源不能自动支持另一项陈述。程序检查有明确范围，重要结论仍应回到原始资料核实。

## 流式交付与恢复

普通和 SSE 使用相同的回答校验边界。允许提前发布的已核实片段按顺序发送，需要整体验证的内容先暂存。
正常完成时，已发布正文是最终回答的前缀。

[React 聊天模块](../GopherAI-v2/react-frontend/src/features/chat)按任务归属将进度写回原会话。
网络中断后先查询原请求，服务端仍在处理时接管进度。再次确认失败时保留同一执行的可见片段，停止运行指示。
身份不完整时提供手动检查入口，不自动重发。新执行不能继承旧执行片段。
