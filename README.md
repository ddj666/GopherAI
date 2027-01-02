# GopherAI

**v2.8.2** · Go / React / Eino · [系统架构](docs/architecture.md) · [部署指南](docs/deployment.md) · [GPL-3.0](LICENSE)

GopherAI 把普通聊天、文档查阅、图片问答和工具调用放在同一个对话窗口里。
你可以选择本轮允许访问的资料，查看工具执行过程，再从回答中的引用返回原文。

## 界面预览

### 查看任务进度

开启自主规划后，模型可以将一个问题分成有依赖关系的任务。
例如先从活动资料里核对地点，再查询当地天气。展开任务可以查看各步使用的工具和结果。

![按任务查看资料检索和天气查询进度](docs/assets/v23/tasks.png)

### 从回答回到原文

点击回答中的引用编号，侧栏会显示对应文件、段落及行号。
阅读后可以返回原来的回答位置。

![根据引用查看活动安排中的原文](docs/assets/v233/citation.png)

## 核心功能

| 场景 | 可以做什么 |
| --- | --- |
| 普通聊天 | 直接提问，按需使用工具，查看模型调用和 Token 用量 |
| 复合任务 | 提交计划、调整依赖、在预算内纠正失败操作 |
| 多文件问答 | 选择资料范围，对照多份文档，查看引用和原文 |
| 长对话 | 搜索历史、定位消息、展开原文、管理会话记忆 |
| 图片问答 | 随问题上传图片，保留会话内的图片记录 |
| 多会话 | 切换会话时继续接收其他会话的回答，保留本地草稿 |
| 可靠交付 | 选择普通或 SSE 流式回复，停止生成、复查断线请求、重新生成 |
| 执行详情 | 查看任务、工具步骤、模型用量及可选的费用估算 |

### 一个多文件问题

上传两份资料后，在会话中选中它们，再输入下面的问题。

> 分别列出两份资料里的报名要求和截止时间。每一项注明出处，出现冲突时保留两种说法。

先检查回答中的引用，再展开工具步骤查看实际查阅了哪些资料。
资料范围决定哪些文件可读。要求逐份核对时，请在问题里明确说明。

### 断线后怎么办

- 页面会用原请求编号确认进度，避免重复发送。
- 再次断线时，同一执行已收到的片段保留在当前页面。
- 状态不完整时可以使用检查入口，取得正式结果后替换临时回答。
- 刷新后从服务端恢复请求状态。未保存的正文片段不会写入本地长期存储。

## 技术栈

| 部分 | 主要组件 |
| --- | --- |
| 前端 | React、TypeScript、Vite |
| 接入及应用服务 | Go、Gin、HTTP、SSE |
| 模型 | Eino、LLM Gateway、DeepSeek |
| 会话与资料 | MySQL、GORM、本地图片目录 |
| 可选向量检索 | Qdrant、百炼 Embedding |
| 可选外部消息 | RabbitMQ |
| 天气工具 | 独立 Go MCP 服务 |

## 系统架构

模型理解问题、选择工具、规划任务并组织回答。
Go 负责授权、参数检查、执行预算、证据核验、存储和交付。

![GopherAI 接入、编排、模型和数据层关系](docs/assets/diagrams/architecture.svg)

完整调用关系见[系统架构](docs/architecture.md)。

## 快速启动

以下步骤面向隔离的本地环境。推荐 Linux，使用 Go 1.24.10、C 编译器、Node.js 24.15.0、npm 和 MySQL 8+。
当前账号机制适合本地体验，不建议直接暴露到公网。

### 1. 获取项目

以下命令二选一，克隆后执行 `cd GopherAI/GopherAI-v2`。

- 获取 `main` 的最新源码和文档：`git clone https://github.com/ddj666/GopherAI.git`
- 获取固定版本：`git clone --branch v2.8.2 https://github.com/ddj666/GopherAI.git`

标签和对应 Release 源码包中的文档随版本冻结，后续修订请查阅[最新版部署指南](https://github.com/ddj666/GopherAI/blob/main/docs/deployment.md)。使用源码包时，解压后进入 `GopherAI-v2` 目录。

### 2. 初始化数据库

先按[数据库和账号](docs/deployment.md#数据库和账号)创建空库并授权。
首次启动会创建表，随后再准备登录账号。

### 3. 创建本地配置

```bash
cp -n config/config.example.toml config/config.toml
```

编辑 `config/config.toml`，至少完成以下设置。

- 在 `[mysqlConfig]` 填写数据库地址、端口、库名及专用用户凭据。
- 在 `[jwtConfig]` 填写独立生成的随机密钥。
- 不使用外部消息时把 `[rabbitmqConfig]` 下的 `enabled` 改成 `false`。
- 推荐在后端进程中设置环境变量 `DEEPSEEK_API_KEY`。若未设置或去除首尾空白后为空，后端会读取本机 `config/config.toml` 中 `[deepSeekConfig]` 下的 `apiKey`。两者去除首尾空白后均为空时，无法生成模型回答。

密钥和本地配置请勿提交到仓库。模型调用可能产生费用。

### 4. 启动 Go 后端

```bash
export CGO_ENABLED=1
go run .
```

默认监听 `127.0.0.1:9090`。保持后端运行，在空库完成建表后按部署指南设置首个本地账号。

### 5. 启动 React 前端

在另一个终端从 `GopherAI-v2` 目录执行。

```bash
cd react-frontend
npm ci
npm run dev
```

默认打开 [登录页](http://localhost:5173/login)。Vite 启用了 `strictPort: true`，5173 被占用时启动会失败，不会自动换端口。
可释放 5173 后重试，或在 `GopherAI-v2/react-frontend` 目录执行 `npm run dev -- --port 5174`，访问 [5174 登录页](http://localhost:5174/login)。
前端开发代理将 `/api` 请求转发到后端的 `/api/v1`。

### 6. 按需启动天气服务

在新终端从 `GopherAI-v2` 目录执行。

```bash
cd common/mcp
go run . -mode server -http-addr 127.0.0.1:8081
```

仅在使用天气工具时需要这个服务。查询天气会访问外部服务。

## 配置说明

[配置模板](GopherAI-v2/config/config.example.toml)给出了完整参数。

| 功能 | 默认行为 | 开启条件 |
| --- | --- | --- |
| 文档检索 | 关键词检索 | 混合检索需要 Qdrant、Embedding 凭据和可用索引 |
| 自主规划 | 关闭 | 设置 `agent.planningEnabled` |
| 工具并行 | 关闭 | 按并发预算启用 `agent.parallelEnabled` |
| 费用估算 | 关闭 | 配置 `llm.pricing` 和对应模型价格 |
| 外部消息 | 模板启用，首次连接非必需 | 使用时配置 RabbitMQ，否则显式关闭 |

启用向量化前请确认资料允许发送给外部服务。
[部署指南](docs/deployment.md)说明了索引初始化、图片持久化、构建和升级要求。

## 项目结构

```text
GopherAI-v2/
├── main.go             Go 服务入口
├── config/             配置读取与示例
├── internal/           接入、应用、Agent、模型及数据访问
├── common/             公共组件与独立 MCP 模块
├── model/              持久化模型
├── utils/              公共工具
├── cmd/                记忆及索引维护命令
├── compose.rag.yaml    可选 Qdrant 服务
└── react-frontend/     React 应用
```

## 相关文档

- [系统架构](docs/architecture.md)介绍一次请求的执行、证据和恢复边界。
- [部署指南](docs/deployment.md)说明运行环境、账号、可选服务和数据维护。
- [版本发布](https://github.com/ddj666/GopherAI/releases)提供各版本说明与源码包。

## 致谢与开源协议

本项目基于[代码随想录知识星球](https://programmercarl.com/other/kstar.htm)的 [GopherAI](https://github.com/youngyangyang04/GopherAI) 项目进行二次开发。
感谢原作者及社区提供的 Go 服务、账号和会话基础，保留原项目相关版权声明和开源协议。

项目遵循 [GNU GPL v3.0](LICENSE)。
