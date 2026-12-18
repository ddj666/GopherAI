# GopherAI

**基于 Go、React 和 DeepSeek 构建的多工具 AI 智能助手**

**v2.1.0 稳定版 · 2026-12-18**　[版本记录](CHANGELOG.md) · [发布核验](docs/acceptance.md#v210-发布核验) · [升级与回退](docs/implementation-plan.md#15-版本切换和回退)

默认在本地按关键词检索。启用混合检索后，百炼负责向量化，Qdrant 保存向量，Go 融合候选并筛选证据。

## 项目介绍

上传《活动安排》和《交通指南》，问“几点开始，离会场最近的车站是哪一站？”回答中的编号可展开查看原文。接着问“活动城市现在天气如何？”系统从资料确认城市，再调用独立天气服务。整个过程使用同一个聊天输入框。

## 项目演示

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

准备 Linux Go 1.24.10、CGO_ENABLED=1、C 编译器、Node.js 24.15.0、MySQL 8+ 和 RabbitMQ。先按[部署说明](docs/implementation-plan.md)建库、授权。以下命令在 GopherAI-v2 下执行，已有配置请保留。

```sh
cp -n config/config.example.toml config/config.toml
```

填好本机数据库、队列和 JWT 密钥，注入 DEEPSEEK_API_KEY。三个终端分别执行以下三行。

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
