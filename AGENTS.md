# GopherAI 项目入口

2026-12-26 稳定版 v2.3.4。复测先看[十二阶段计划](docs/reliability-v234-plan.md)、[专项记录](docs/reliability-v234-acceptance.md)和[兼容回退](docs/implementation-plan.md#v234-本地草稿升级)。新页面使用 gopherai-chat V2。仅在全新的隔离浏览器配置验证升级。禁止删除用户库或在已升级的配置直接部署只支持 V1 的页面。恢复任务先合并完整结果或标为待确认，再释放会话。

2026-12-26 发布稳定版 v2.3.3。见[开发计划](docs/experience-v233-plan.md)、[逐项验收与复测命令](docs/experience-v233-acceptance.md)、[部署与回退](docs/implementation-plan.md#v233-体验与性能)。单会话串行，每账号默认并发 3 轮，所有实例配置一致。新增 `idx_chat_owner_live`。跨版本复测分库，验收草稿使用隔离浏览器，退出会清除本机本账号的草稿。涉及执行和恢复时核对 `requestId` 与 `executionId`，引用必须按账号、文档和段落校验。

### v2.3.2 可靠性基线

2026-12-26 发布基线 v2.3.2。按[开发计划](docs/reliability-v232-plan.md)和[可靠性验收](docs/reliability-acceptance.md)复测。新旧 Go 实例不可共用同一库并行启动。只在备份、排空全部服务并明确授权的维护窗口运行 `go run . recover-legacy-turns`。普通启动只回收过期租约。见[部署与回退](docs/implementation-plan.md#v232-系统可靠性)。

重点看 `internal/application/chat`、`internal/data/mysql/turn_lease.go`、`internal/data/mysql/turn_recovery.go`、`internal/application/externalmessage` 和 `common/rabbitmq`。测试使用专属 MySQL、Qdrant 与 RabbitMQ，完整环境变量和命令见[复测方法](docs/reliability-acceptance.md#复测方法)。前端停止只提交一次，查原请求确认终态。不要把失败待确认当成已停止或重新发送。

2026-12-25 发布稳定版 v2.3.1。对照[真实模型专项](docs/acceptance.md#v231-真实模型专项)和[部署说明](docs/implementation-plan.md#v231-聊天补丁)。复测聊天交付时在 React 目录执行 `node --test tests/*.mts`、lint 和构建。在 V2 执行 `go test -count=1 ./internal/agent/loop ./internal/agent/planner ./internal/agent/runtime ./internal/tools/document ./internal/data/rag ./internal/transport/httpapi/chat ./internal/application/chat`。核对持久化另用独立 MySQL 和 Qdrant。默认开关、数据库结构和索引版本不变。

2026-12-24 v2.3.0 界面及智能体基线。按[前端验收](docs/design/frontend-v23-acceptance.md#交付判定)和[智能体证据专项](docs/agent-consistency-acceptance.md)核对。React 目录执行 `node --test tests/taskGraph.test.mts`、lint、生产构建。V2 目录执行 `go test -count=1 -run ^TestV230 ./internal/agent/... ./internal/domain/location`。默认开关不变，真实规划需在隔离环境启用。

2026-12-21 修正复合标题和复数地点指代，累计 118 项专项，保留 v2.2.7 回退基线。见[版本记录](CHANGELOG.md)、[部署与回退](docs/implementation-plan.md)、[智能体验收](docs/agent-acceptance.md#v227-复合标题与天气指代)和[复杂任务样本](docs/agent-evaluation.md)。从 V2 执行 `go test -count=1 -run '^TestV22[1-7]' ./internal/data/rag ./internal/domain/location ./internal/agent/... ./internal/tools/...`。运行时由 internal/agent/loop 管理决策，planner 校验计划与字段，Loop 在并行调用结束后统一合并本轮证据，Runtime 读取请求级快照，task 管理依赖，executor 执行工具，internal/llm 管理模型调用。默认关键词检索、开启预算，其余五个开关按 [README](README.md) 启用。

当前开发和验收以 [GopherAI-v2](GopherAI-v2) 的 Go 服务和 [React 前端](GopherAI-v2/react-frontend) 为准。下文代码路径均相对 V2。公开版仅包含 Go 和 React，沿用稳定版运行与验收方法。

## 按任务定位

先核对本次需求和对应验收用例。查跨层职责时读[架构说明](docs/architecture.md)。计划、历史对照结果和当前行为有差异时，列出差异，依据已确认需求处理。

- **请求入口**。从 [main.go](GopherAI-v2/main.go) 到 [应用装配](GopherAI-v2/internal/app) 和 [HTTP 接口](GopherAI-v2/internal/transport/httpapi)。应用服务声明所需的数据接口，由 `internal/app` 组装。公共问答类型放在 `internal/domain/chat`。
- **页面和请求**。登录页 `/login`，聊天页 `/ai-chat`。查 [React 功能目录](GopherAI-v2/react-frontend/src/features) 和 [API 客户端](GopherAI-v2/react-frontend/src/shared/api/client.ts)。开发代理将浏览器 `/api` 转发到 `localhost:9090/api/v1`。
- **业务编排**。下表服务名相对 [internal/application](GopherAI-v2/internal/application)。数据访问在 `internal/data/mysql`，模型连接在 `internal/llm`。

| 改动范围 | 实现与验收重点 |
| --- | --- |
| 普通问答和流式响应 | `chat`、`internal/agent`。对照 `/AI/chat/auto` 与 `/AI/chat/auto/stream`。流式正文可分段发送，完成事件在保存成功后发送。改中断或重试时核对刷新后的历史与页面状态 |
| 登录、会话与历史 | `user`、`session`、`history`。核对账号和会话归属、游标分页、定位与搜索。切换会话时检查消息是否出现在正确会话 |
| 文档、引用与图片 | `document`、`internal/data/rag`、`image`。检索和引用以本轮允许的资料为准。检查图片访问权限和历史图片读取 |
| 摘要和记忆 | `memory`、`internal/agent/memory`。按[记忆验收](docs/memory-acceptance.md)核对资料范围变化、旧问题重试的历史边界和记忆快照 |
| 工具和天气 | `internal/tools`、[天气 MCP 独立模块](GopherAI-v2/common/mcp)。验证工具选择、结果归属和取消处理。模型或检索质量变化按 [AI 评测](docs/ai-evaluation.md)区分自动检查与人工评分 |

## 运行与数据边界

- **联调**。先读[验收环境与用例](docs/acceptance.md)和[部署说明](docs/implementation-plan.md)，核对 MySQL、RabbitMQ、端口和容器挂载。在兼容环境从 V2 目录执行 `go run .`，配置按启动目录读取。
- **配置**。`config/config.toml` 仅本机使用，不提交。密钥、密码、测试账号不得写入文件或回复。模型优先读 `DEEPSEEK_API_KEY`，其次读配置的 `[deepSeekConfig]`。图片目录由 `CHAT_IMAGE_DIR` 指定，直接运行默认使用 `uploads/chat-images`。重建容器时保留图片卷。
- **前端**。在 `react-frontend/` 首次安装用 `npm.cmd ci`，开发用 `npm.cmd run dev`（5173），构建后用 `npm.cmd run preview`（4173）。
- **记忆迁移**。`go run ./cmd/memory-migrate --check` 检查当前配置指向的数据库。只有明确授权的维护窗口才执行 `--apply`，之后用 `--verify` 复核。

## 按改动验收

- **Go**。主模块声明 Go 1.24.0、工具链 1.24.10。本机 Windows Go 1.27 与当前 sonic 不兼容。完整构建用 Linux 容器、Go 1.24.10 和 `CGO_ENABLED=1`。在 V2 目录执行 `go build ./...` 和相关包测试，例如 `go test -count=1 ./internal/application/chat`。全量用 `go test -count=1 ./...`。涉及天气服务时在 `common/mcp/` 单独构建和测试。
- **MySQL**。`internal/data/mysql` 集成测试只用独立测试库。显式核对 `GOPHERAI_TEST_DB_HOST`、`GOPHERAI_TEST_DB_PORT`、`GOPHERAI_TEST_DB_USER`、`GOPHERAI_TEST_DB_PASSWORD`、`GOPHERAI_TEST_DB_NAME`。未设置主机时测试会跳过，报告中单列跳过项。
- **React**。修改后在前端目录执行 `npm.cmd run lint` 和 `npm.cmd run build`。交互变化按验收文档选择实际浏览器场景。性能问题另见[性能验收](docs/performance-acceptance.md)。
- **记录**。按相关验收文档查当前结果和未完成项。行为变化同步更新对应说明，注明日期和原因。验收证据脱敏，复验通过的问题转入[已解决问题](docs/resolved-issues.md)。


## 混合检索

2026-12-18 更新，补充 V2.1 运行和验收边界。[检索架构](docs/rag-architecture.md)说明索引、召回、重排和数据归属。[维护指南](docs/rag-index-maintenance.md)列出 Qdrant 和百炼配置。按[专项验收](docs/rag-evaluation.md)复核 R01 至 R40。真实问答对照使用独立评测库和专属集合，见 [AI 评测](docs/ai-evaluation.md#混合问答评测)。
