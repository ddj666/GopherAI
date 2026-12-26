# GopherAI

**v2.3.4 稳定版 · 2026-12-26**　[版本记录](CHANGELOG.md) · [可靠性验收](docs/reliability-v234-acceptance.md) · [升级与回退](docs/implementation-plan.md#v234-本地草稿升级)

[发布说明与源码](https://github.com/ddj666/GopherAI/releases/tag/v2.3.4) · [前端验收](docs/design/frontend-v23-acceptance.md) · [任务与恢复](docs/design/agent-tasks.md)

多标签页同时编辑时，系统保留独立副本。从已有会话分出的副本需要重新选择资料。图片无法恢复时，文字和其他草稿仍可用。断线后可以检查原问题的回答，确认期间其他会话仍能继续使用。

上传日程和交通指南后，可以在一个会话里核对举办城市、签到时间和最近的地铁站，再查当地天气。任务图展示真实依赖。一次检索可以完成三项资料核对，天气只使用已核实的举办城市。若资料只写了出发地，回答保留其他已确认信息，并说明天气无法确认。

GopherAI 是基于 Go、React 和 DeepSeek 的多工具 AI 助手。模型决策与工具执行共用工作截止时间，为最终回答保留时间。

| 能力 | 工作方式 |
|---|---|
| LLM Gateway | Go 装饰器统一管理 EINO 模型调用、排队和结算 |
| Agent Loop | Function Calling 多轮决策，达到额度或无进展时收尾 |
| 自主规划 | 模型提出任务，Go 校验依赖、推进状态并限制重规划 |
| 工具并行与恢复 | 独立任务受限并发，按错误分类恢复，保留部分结果 |
| 上下文预算 | 预留最终回答额度，按轮压缩历史和工具结果 |
| 混合检索 RAG | MySQL 关键词与 Qdrant 向量候选融合、规则重排 |
| 长对话记忆 | 摘要、结构化记忆和按问答保存的快照 |
| SSE 交互 | 分开发送任务进度和正文，支持跨实例停止及断线后查询 |
| 多会话聊天 | 同账号默认允许 3 个会话同时生成，可分别停止和恢复 |
| 原文定位 | 点击引用打开命中段落和上下文，按需查看全文 |
| 草稿恢复 | 文字、图片和新会话选择的资料按账号保存在本机 |
| 故障恢复 | 生成实例退出后回收过期问答，外部消息按稳定事件编号去重 |

例如，先从两份通知找出举办城市，再比较当地天气。两座城市可独立查询，每个结果保留自己的来源。

```mermaid
flowchart LR
  Q[问题与资料范围] --> L[模型决策]
  L --> P[可选计划与依赖检查]
  P --> E[执行就绪工具]
  E --> C[按序合并证据]
  C --> L
  L --> A[整条或流式回答]
  A --> S[保存回答与任务快照]
```

[规划实测](docs/agent-evaluation.md)中，自然复杂请求有 6/8 接受计划，简单问题只调用一次模型。此前综合评测第五轮自动检查通过 48/48 和 30/30，混合检索 100 题实际返回精确率为 93.47%。这些数值来自固定样本。

### 启用完整智能体能力

默认只开启预算。需要完整能力时，把下面的键合入本机 `GopherAI-v2/config/config.toml` 对应段，保留其他参数。独立天气 MCP 进程另设 `GOPHERAI_TOOL_RETRY=1`，重启对应服务。

```toml
[agent]
budgetEnabled = true
planningEnabled = true
parallelEnabled = true
documentParallelEnabled = true
toolRetryEnabled = true

[agent.model]
retryEnabled = true
```

默认在本地按关键词检索。启用混合检索后，百炼负责向量化，Qdrant 保存向量，Go 融合候选并筛选证据。

## 项目介绍

上传《活动安排》和《交通指南》，问“几点开始，离会场最近的车站是哪一站？”回答中的编号可展开查看原文。接着问“活动城市现在天气如何？”系统从资料确认城市，再调用独立天气服务。整个过程使用同一个聊天输入框。

## 项目演示

**v2.3.3 体验与性能 · 2026-12-26**　在一个会话查资料时，可以去另一个会话继续提问。侧栏显示后台进度，停止只影响选中的会话。普通回复等待期间按需查询，固定 30 秒任务的进度请求从 29 次降至 9 次。[测试方法与边界](docs/performance-acceptance.md#v233-进度与引用)

未发送草稿只在当前浏览器保存，每账号上限 30 MiB，7 天过期，下次初始化时清理。存储受限时会显示提示。主动退出会清除当前账号的本地草稿。

**v2.3.2 系统可靠性 · 2026-12-26**　生成进程意外退出后，会话可以在执行权过期后恢复。停止或保存结果不确定时，用原请求编号检查结果。升级已有数据库前请先备份、排空旧服务，按[升级说明](docs/implementation-plan.md#v232-系统可靠性)处理旧问答。无需重建向量索引。

**v2.3.1 聊天修复 · 2026-12-24**　对比两份通知的签到时间时，即使原文相同也能查看两份出处。只有一份提供时间时，回答会说明无法确认两份是否一致。流式回复缺片或收到旧执行的完成事件时，页面通过原请求编号查询保存结果，避免重复发送。天气、资料和图片异常会提供相应的恢复操作。

**v2.3.0 聊天界面 · 2026-12-24**　桌面按任务依赖显示关系图，窄屏显示带前置编号的任务列表。点击回答中的引用可查看原文，再返回原编号。侧栏可开启减少动效。Go 和 React 随版本一同更新，原有账号、会话、资料与协议保留。见[前端验收及限制](docs/design/frontend-v23-acceptance.md#交付判定)。

![桌面聊天页的四项任务与天气依赖](docs/assets/v23/tasks.png)

从回答中的引用打开原文。下面的示例使用两份测试资料，分别核对活动城市和报名费。

![查看引用对应的活动安排段落和行号](docs/assets/v233/citation.png)

[手机布局](docs/assets/v23/mobile.png) · [资料范围](docs/assets/v23/documents.png) · [两份来源和行号](docs/assets/v23/citations.png)

### v2.2.7 历史界面对照

![聊天主页](docs/assets/screenshots/01-chat.png)

![多文件资料与引用](docs/assets/screenshots/02-document.png)

[更多实机截图和三分钟演示](docs/portfolio.md#三分钟现场演示)

## 核心功能

| 功能 | 使用方式 |
| --- | --- |
| 连续问答 | 文字与图片提问，普通或流式回答，查看工具进度，停止、重试和重新生成 |
| 个人资料库 | 多会话复用文件，按会话选范围，查看出处与行号 |
| 工具协作 | 组合文档检索、历史查找与天气查询 |
| 长对话 | 搜索标题或正文并定位，分页阅读，查看、修改或删除会话记忆 |

## 系统架构

Go 主服务采用模块化单体。数据访问与模型调用并列，由应用服务编排。天气 MCP 独立运行。

![四层架构](docs/assets/diagrams/architecture.svg)

## 核心技术实现

- [Agent](docs/technical-overview.md#agent-工具循环) 逐轮校验工具参数和权限，复用同一请求内的结果，有额度上限。
- [文档检索](docs/rag-architecture.md)默认在本机按关键词检索。可选百炼 Embedding Flash 和 Qdrant，通过 RRF 融合与 Go 规则重排返回最多五段。固定 100 题中 Recall@5 从 76.74% 提高至 100%，见[复测结果](docs/rag-evaluation.md#漏召回误召回与首字复验)。该结果限于固定合成题集。
- [上下文](docs/technical-overview.md#长对话上下文) 结合近期八轮、摘要、结构化记忆与原话检索。
- [恢复机制](docs/technical-overview.md#流式与恢复) 按请求编号核对结果，完成事件在保存后发送。

## 性能与质量评测

v2.1.0 在固定 100 题上连续复测五轮，语义与口语命中 20/20，多证据完整 23/23，无答案正确 14/14。独立概念解释 P02 十对样本的首字中位数从 610 降至 334.5 ms。该结果只适用于所测场景。[检索和首字复验](docs/rag-evaluation.md#漏召回误召回与首字复验) · [在线问答和引用](docs/ai-evaluation.md#混合检索修复后全量回归)

v2.0.0 历史性能对照（2026-12-15），每组十个固定场景，各预热一次后正式执行五次。模型调用 110 → 85 次，SQL 1,188 → 860 次，输入 Token 166,648 → 70,194，输出 4,311 → 3,113。数据来自本地样本，首段时间按场景取中位数。

![资源消耗降幅](docs/assets/diagrams/resources.svg)
![首段等待时间](docs/assets/diagrams/latency.svg)

v2.0.0 发布前另抽测五个场景。普通流式和资料接天气首段分别为 470 ms 和 791 ms。增加回答约束后，五个场景输入中位数较上一轮增加约 6% 至 10%。[性能记录](docs/performance-acceptance.md)

| 固定题集 | 实测结果 |
| --- | --- |
| AI 自动评测 | 48/48，事实组 78/78，预期来源 33/33，工具检查 48/48 |
| 引用证据专项 | 3/3。自动规则不代表独立人工评分 |
| 离线检索 40 题 | 34 道有答案题 Recall@5 1.000、Precision@5 0.282、MRR 1.000、NDCG@5 0.995。另 6 题均正确未命中 |

## 技术栈

React 19、TypeScript、Vite、Ant Design X、Go、Gin、GORM、MySQL 8+、RabbitMQ、Eino、DeepSeek、MCP。可选 Qdrant 与百炼 qwen3.7-text-embedding-flash。

## 项目结构

| 目录 | 职责 |
| --- | --- |
| [GopherAI-v2/internal](GopherAI-v2/internal) | HTTP、应用服务、Agent、工具、数据和模型 |
| [react-frontend](GopherAI-v2/react-frontend) | 登录及聊天 |
| [common/mcp](GopherAI-v2/common/mcp) | 独立天气服务 |
| [evaluation](GopherAI-v2/evaluation) | 固定题集、资料和评测规则 |
| [docs](docs) | 架构、运行、验收和展示材料 |

## 快速启动

准备 Linux Go 1.24.10、CGO_ENABLED=1、C 编译器、Node.js 24.15.0、MySQL 8+。外部消息消费使用 RabbitMQ。先按[部署说明](docs/implementation-plan.md)建库、授权。以下命令在 GopherAI-v2 下执行，已有配置请保留。

```sh
cp -n config/config.example.toml config/config.toml
```

填好本机数据库和 JWT 密钥，注入 DEEPSEEK_API_KEY。使用外部消息时配置 RabbitMQ。无需消费时在 `[rabbitmqConfig]` 设置 `enabled = false`。三个终端分别执行以下三行。

```sh
(cd common/mcp && go run . -mode server -http-addr 127.0.0.1:8081)
go run .
(cd react-frontend && npm ci && npm run dev)
```

Go 默认监听 9090。空库启动建表后按[账号初始化](docs/implementation-plan.md#4-mysql-初始化)设置本地身份，访问 [登录页](http://localhost:5173/login)。当前使用原有账号校验方式，仅建议隔离环境本地运行。

## 测试与验收

[综合验收](docs/acceptance.md)列出独立 MySQL 测试配置、Go 构建和 React 验证命令。离线检索在 V2 下执行 `go run ./cmd/ai-eval --suite rag`。运行[在线评测](docs/ai-evaluation.md)需要独立评测库并消耗模型额度。

## 技术文档

[架构与数据关系](docs/architecture.md) · [技术详解](docs/technical-overview.md) · [部署与排错](docs/implementation-plan.md) · [记忆验收](docs/memory-acceptance.md) · [已解决问题](docs/resolved-issues.md) · [版本记录](CHANGELOG.md)

## 项目来源与致谢

本项目基于 [youngyangyang04/GopherAI](https://github.com/youngyangyang04/GopherAI) 二次开发，沿用 GPL-3.0。公开仓库从 v2.0.0 稳定版快照开始，保留 Go 与 React 实现，省略原版 Vue、设计草稿和本地开发历史。修改范围及验证结果见[版本记录](CHANGELOG.md)。感谢原作者和社区提供 Go 服务、账号与会话基础。当前版本的 React 迁移、统一问答、文档检索、记忆管理及验证范围见[项目说明](docs/portfolio.md)。

## 开源协议

沿用仓库 [GNU GPL v3](LICENSE)。


## 启用混合检索

```mermaid
flowchart LR
  A[React 资料库] --> B[Go 切段] --> C[(MySQL 原文与任务)]
  C --> D[后台向量化] --> E[(Qdrant)]
  F[本轮授权资料] --> G[关键词召回]
  F --> H[问题向量化] --> E
  E --> I[RRF 与规则重排]
  G --> I
  I --> J[核对原文与引用]
```

从 V2 目录按[部署步骤](docs/rag-index-maintenance.md)配置百炼环境变量、启动 Qdrant 并执行 `go run ./cmd/rag-init`。开启 `index_enabled` 会把新增资料的分段发送至百炼。确认索引就绪后设置 `mode = "hybrid-ranked"` 并重启，检索词也会发送至百炼。需要完全停止向量化时，切回 `lexical` 并关闭索引任务后重启。
