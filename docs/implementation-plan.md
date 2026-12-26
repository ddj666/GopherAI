# GopherAI V2 运行、配置与部署说明

## v2.3.4 本地草稿升级

2026-12-26，从 v2.3.3 只需替换 React 静态资源。继续使用配套 Go 服务和原 API 代理。无需调整 MySQL、Qdrant、密钥或模型配置。

1. 在 `GopherAI-v2/react-frontend` 使用锁文件安装依赖。执行下列两条命令，分别留存 `dist` 和 `dist-compat` 的完整资源。兼容包应置于发布制品目录，勿提交到源码仓库。
2. 提醒用户先保留尚未保存的编辑，刷新同站点的其他旧标签页。新前端首次打开自动升级至 V2。若提示阻塞，先关闭其他旧连接。不要清除站点数据。
3. 使用原站点和相同账号核对文字、图片、重选提示、待确认请求与正常聊天。不同域名、端口或浏览器配置不会共享原草稿。
4. 已升级用户需要回退性能优化时，原站点整体替换为兼容包并刷新标签页。该包保留 V2、冲突保护与确认逻辑，恢复按账号扫描计量、逐份读图及保守写图。验证草稿改写、图片和恢复后可切回默认包。只支持 V1 的 v2.3.3 原包仅适用于未升级的浏览器。兼容包不处理数据库本身无法打开的问题，此时保留内存内容，排查站点存储权限和连接。

```powershell
npm.cmd run build
npm.cmd run build -- --mode draft-compat --outDir dist-compat
```

[本次验证](reliability-v234-acceptance.md)限于隔离浏览器的构建切换，不涉及生产部署和整体回退。

## v2.3.3 体验与性能

2026-12-26，适用于从 v2.3.2 配套升级 Go 和 React。更早版本先查下方[可靠性升级](#v232-系统可靠性)。沿用现有 MySQL 问答表，新增一个索引。无需重建 Qdrant、修改模型或启动新的服务。

1. 备份 MySQL，保留旧程序、前端资源、配置、队列和图片卷。提醒用户发出或另存未完成输入，避免切换时刷新旧页面。暂停入口、排空请求后停旧服务，禁止旧实例自动拉起。
2. 核对[配置示例](../GopherAI-v2/config/config.example.toml)。不配置时每账号最多并行 3 轮，每会话仍限一轮。若需调整，在 `[chatConcurrency]` 下设置正整数 `maxConcurrentTurnsPerUser`，所有实例一致。显式配置零或负数会导致加载失败。
3. 确认索引变更窗口与权限，先启动一个新实例。已有自动迁移为 `chat_turns` 建立 `idx_chat_owner_live`。用 `SHOW INDEX FROM chat_turns WHERE Key_name = 'idx_chat_owner_live'` 检查顺序为 `user_name, status, lease_until`。大表提前评估建索引耗时。优化器可能在小表选择主键。
4. 确认无迁移错误后启动其余同版实例，切换静态资源。代理保留 SSE，并放行已认证的[进度、段落和当前账号接口](technical-overview.md#v233-聊天接口)。按[专项验收](experience-v233-acceptance.md)核对三会话、第四次限额、单路停止、跨实例查询、引用定位和刷新恢复后开放入口。
5. 观察 409 与 429 的业务错误码、轮询次数、数据库锁等待和草稿保存提示。限额只管理并行问答，工具与模型仍受原有预算约束。

**回退至 v2.3.2** 时先保存尚未发出的本地内容，排空并停止新版，恢复配套的旧 Go 和 React。新增普通索引可保留，旧页面无法恢复 v2.3.3 的 IndexedDB 草稿。不要为此删除业务表、清空浏览器数据或执行旧问答恢复命令。回退后复查登录、历史、发送和停止。本轮未执行生产部署和整体回退。

## v2.3.2 系统可靠性

2026-12-26。此补丁新增数据库字段和消费凭据。Go 与 React 使用同一版本。模型、MCP、资料格式和 Qdrant 索引版本不变。见[架构](architecture.md#v232-执行权与消息交付)、[专项验收](reliability-acceptance.md)。

### 升级已有实例

1. 核对目标库、备份可恢复性、图片卷与队列。保留 v2.3.1 的程序、静态资源和配置。暂停外部生产者和新请求，等待在途请求结束，停止所有旧 Go 进程与旧消费者。切换期间禁止旧进程自动拉起。旧启动逻辑可能误处理新实例的在途请求。
2. 从 `GopherAI-v2` 使用 Go 1.24.10 构建，按下文合并本机配置。检查本次 DDL 所需权限和表锁窗口。新库可直接启动。已有库在维护窗口使用下方命令完成增量迁移并收尾旧问答。命令读取当前目录的 `config/config.toml`，执行应用常规迁移并写入目标数据库，不启动 HTTP 或消费者。
3. 核对迁移。`chat_turns` 增加 `worker_id`、`lease_token`、`lease_until`、`heartbeat_at`、`stop_requested_at`、`error_code` 和 `idx_chat_turn_lease(status, lease_until)`。新增 `external_message_receipts` 和唯一键 `uk_external_event(source, user_name, event_id)`。无需删除旧数据、重建向量集合或执行记忆合并命令。
4. 检查维护命令每批的恢复数量，重复执行应为零。只处理有效会话中未带令牌且无截止时间的旧 processing 记录。普通服务不会自动接管这类记录。如仍有遗留，核对会话归属、令牌及历史状态，暂停上线排查，禁止全表重置。
5. 先启动新版后端检查数据库、图片目录和队列，再替换前端产物。恢复入口前验证普通发送、流式停止、原请求回查、刷新历史、带图及资料请求。有外部队列时使用合成事件检查消息与历史版本，再恢复生产者。多实例要共享 MySQL、签名配置及可读写的图片存储。SSE 代理保持无缓冲。

```sh
# 仅限已经备份并停掉全部应用实例的维护窗口
go run . recover-legacy-turns
```

迁移后只读核对，首条查询在维护完成后应无有效旧问答。第二条用于上线后观察到期积压，连续多轮不下降时核查数据库可用性和回收日志。

```sql
SELECT COUNT(*) AS legacy_pending
FROM chat_turns t JOIN sessions s ON s.id=t.session_id AND s.user_name=t.user_name
WHERE s.deleted_at IS NULL AND t.status='processing'
  AND t.lease_until IS NULL AND COALESCE(t.lease_token,'')='';
SELECT COUNT(*) AS expired_pending FROM chat_turns
WHERE status='processing' AND lease_until <= UTC_TIMESTAMP(3);
```

### 队列与故障处理

在已有 `[rabbitmqConfig]` 段合并下列参数，保留连接字段，勿重复声明同名段。旧配置省略新字段时使用这些默认值。

```toml
[rabbitmqConfig]
enabled = true
required = false
prefetchCount = 10
maxRetries = 3
```

- `enabled = false` 关闭消费，须同时保持 `required = false`。默认首次连接失败时仍提供聊天并后台重连。`required = true` 要求首次连接成功。运行中掉线按约 1 到 30 秒指数退避，另有小幅随机延迟。预取范围 1 至 100，补试次数 0 至 8，默认在同一投递内等 0.5、2、5 秒。重新投递会重新计数。
- 保留现有 `Message` 队列。不存在时声明持久队列。同时声明持久的 `Message.dead`，检查同名队列参数、读写和声明权限。为异常队列配置独立访问权限、容量告警与保留策略，其内容含原始数据。投递异常队列时需确认路由和发布结果。未确认则断开连接，原投递允许重投。
- 新生产者提供 JSON `event_id` 或 AMQP `MessageId`，二者同时提供时须相同。使用非空、首尾无空白的 UTF-8 标识，最长 128 字节，同一账号及来源的不同事件不得复用。失败重投沿用原编号和相同载荷。无编号消息记录 `mq_legacy_without_id`，无法保证去重。避免在可能重投的时间窗内清理消费凭据。
- 观察 `turn_lease_lost`、`turn_persist_unconfirmed`、`turn_recovered`、`mq_connect_failed`、`mq_retried`、`mq_dead_lettered` 和 `mq_quarantine_unconfirmed`。提交结果未知先用原请求查证。若异常投递积压，先恢复队列权限和路由，再核对凭据与原消息。不要直接批量重发。进程硬退出后只能恢复已提交的数据库结果。

### 回退至 v2.3.1

暂停入口和队列生产，排空并停止所有新版实例。确认没有在途生成或未核对的消费结果。保留增量列、索引、凭据表和异常队列，先在副本上核查旧版兼容性。成对恢复旧版 Go、React 和旧配置。旧消费者不识别新凭据，恢复前先隔离待重投的消息并核对是否已入库。旧版会失去跨实例停止与租约保护，避免多实例并行启动。若数据需要恢复，先评估备份时点之后的新增写入，再按维护审批执行。本轮仅在独立库验证升级和旧记录恢复，未执行生产回退。

## v2.3.1 聊天补丁

2026-12-24 更新。基线为 v2.3.0。保留现有配置、业务库、图片卷、MCP、Qdrant 集合和索引代次。普通问答、模型开关和检索模式沿用原配置。

1. 保留 v2.3.0 的程序和静态资源。用 v2.3.1 同一标签构建 Go 和 React。等待在途问答结束，先更新后端，再整体替换前端产物，保持 SSE 代理无缓冲。新页面兼容未编号的旧流，完整片段校验需新后端。
2. 按[专项](acceptance.md#v231-真实模型专项)验证两份同文通知各有出处。再试流式发送、刷新后查询原结果和图片失效提示。确认没有多出用户消息或重复生成。
3. 如需回退，排空在途请求并恢复 v2.3.0 的两个产物。仅更换程序和静态资源，保留数据库、历史和索引。旧版缺少本次流式校验及相同来源保留规则。本轮未执行生产部署或完整回退演练。

公开版 v2.2.7 升级到 v2.3.0 时成对更新 Go 和 React，回退也使用对应的 v2.2.7 标签。若仍在公开版 v2.1.0，请先核对下文 v2.2.0 的数据库迁移要求。公开仓库按稳定版保留独立快照。

## v2.3.0 成对更新

2026-12-24 更新。以 v2.2.7 为基线。构建同一版本的 Go 主服务与 React，保留配置文件、数据库、图片卷、MCP 与现有索引。无需新增数据库迁移、密钥、依赖或重建向量。开关沿用当前环境。旧会话和已有答复不重算。

1. 升级前保留原 Go 程序、完整前端产物与代理配置。排空在途请求，更新 Go 服务，再原子替换包含 index.html 和 assets 的整套静态资源，保留 SPA 回退、API 路径及 SSE 无缓冲转发。
2. 检查登录、历史、普通与流式回答、停止和断线恢复。已启用规划时用[两份样例资料](design/frontend-v23-acceptance.md#样例数据)核对任务依赖、引用与真实天气。未启用规划的环境沿用原开关。
3. 需要回退时排空请求，恢复 v2.2.7 对应的两个构建，重载代理并复核同一组核心操作。不回写用户数据，不清理图片或索引。本轮只做本地验证，没有执行生产部署或整版回退演练。

## 历史升级说明

2026-12-21 v2.2.7 修复复合标题、费用证据与天气指代。从 v2.2.6 升级时保留现有数据库、图片卷、配置和前端，排空在途请求后替换 Go 服务并重启。HTTP、SSE 事件、历史快照和开关不变，无新增依赖或迁移，旧文档无需重传或重建向量索引。回退时排空请求并恢复 v2.2.6 服务，检查历史、普通与流式问答。下列迁移步骤仅适用于从更早版本升级。

2026-12-21 固定 v2.2.0 部署与回退步骤。[完整开关示例](../README.md#启用完整智能体能力)按需合入。默认关键词检索。整体回退本轮未演练。

1. 先备份 MySQL，保留原配置与图片目录。部署前确保迁移账号有权限为问答表增加可空 task_plan 和 execution_metrics。旧数据保持为空，先更新 Go，再更新 React。
2. 按[配置示例](../GopherAI-v2/config/config.example.toml)在本机配置合并 agent 段。预算默认开启。规划、并行、文档并行、工具重试、模型重试分别控制。文档并行还依赖通用并行。启动时检查时限、并发与预算关系。
3. 如需天气上游补试，在独立天气 MCP 进程设置 GOPHERAI_TOOL_RETRY=1，同时开启 Go 的 agent.toolRetryEnabled。撤回时移除该变量并关闭应用开关，重启两个进程。模型重试由 agent.model.retryEnabled 单独控制。
4. 按[功能回退](agent-v22-plan.md#功能级回退)逐项关闭。整体回退先停止接单并排空在途请求，恢复 v2.1.0 对应的服务、页面和配置，保留新增可空列。回退演练和正式配置均待确认。

2026-12-15 更新，提供稳定版从空库启动、登录和复验的步骤，复制模板时保留已有配置。各终端均从 GopherAI-v2 目录开始。

## 1. 环境要求

推荐 Linux Go 1.24.10、CGO_ENABLED=1 和 C 编译器，Node.js 24.15.0、npm、MySQL 8.0 以上。外部消息消费另需 RabbitMQ。会话编号查询使用 ROW_NUMBER 窗口函数。Windows 可在 WSL 或 Linux 容器运行 Go，PowerShell 启动 React。下文 npm 在 Windows 可用 npm.cmd。

## 2. 项目目录

main.go 启动主服务，internal/app 装配依赖，common/mcp 是独立 Go 模块，react-frontend 是前端，evaluation 和 cmd/ai-eval 提供评测。详见[架构](architecture.md)。

## 3. 配置文件

```sh
cp -n config/config.example.toml config/config.toml
```

仅在文件不存在时复制[空白模板](../GopherAI-v2/config/config.example.toml)。填写数据库、队列连接及 JWT 随机密钥，建议用密码管理器生成至少 32 字节随机值。有效期以小时为单位。各服务凭证分开保管，配置文件仅限服务用户读取，不提交。

## 4. MySQL 初始化

管理员执行 `CREATE DATABASE IF NOT EXISTS GopherAI CHARACTER SET utf8mb4;`。为应用建独立数据库用户，仅对该库授予 SELECT、INSERT、UPDATE、DELETE、CREATE、ALTER、INDEX、REFERENCES。用相同主机和端口验证 `SELECT VERSION();`。首次正常启动主服务会自动建表，已有库先备份。

目前只提供登录。空库在第 8 步启动建表后，由管理员在本机一次性设置独立演示身份。以下 PowerShell 使用已配置的 mysql_config_editor 登录路径，输入通过提示读取，SQL 只接收账号编码和摘要。不要复用任何真实密码。

```powershell
$name = Read-Host '本地显示账号（1 至 50 字符）'
if (!$name.Trim() -or $name.Length -gt 50) { throw '账号长度无效' }
$secret = Read-Host '独立演示口令' -AsSecureString
if (!$secret.Length) { throw '口令为空' }
$encoded = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($name))
$bytes = [Text.Encoding]::UTF8.GetBytes([Net.NetworkCredential]::new('', $secret).Password)
$hash = [BitConverter]::ToString([Security.Cryptography.MD5]::Create().ComputeHash($bytes)).Replace('-','').ToLowerInvariant()
[Array]::Clear($bytes,0,$bytes.Length)
"INSERT INTO users(username,password,created_at,updated_at) VALUES (FROM_BASE64('$encoded'),'$hash',NOW(),NOW());" | mysql.exe --login-path=local-admin --database=GopherAI
Remove-Variable name,secret,encoded,bytes,hash
```

按本机登录路径和库名调整。重复账号应报唯一键错误，勿覆盖旧记录。当前兼容原项目的 MD5 校验，仅适合隔离演示。公网运行前需升级口令存储与认证措施。

## 5. RabbitMQ 配置

连接 AMQP 端口 5672。为专用用户授权对应 vhost 的配置、读写权限，核对防火墙与主机名。启用消费时 Go 初始化 Message 消费者。连接策略和异常队列见[队列与故障处理](#队列与故障处理)。聊天正文通过 HTTP 或 SSE 返回。

## 6. DeepSeek 模型配置

优先在进程环境注入 DEEPSEEK_API_KEY，也可填写本地 deepSeekConfig.apiKey。真实问答和在线评测会消耗额度。只上传可提交给外部模型的资料。

## 7. 天气 MCP 启动

```sh
cd common/mcp
go run . -mode server -http-addr 127.0.0.1:8081
```

主服务的 MCP_WEATHER_URL 默认指向本机 8081 的 /mcp。跨容器时指定可达地址，MCP 需能访问外部天气服务。

## 8. 后端启动

新终端执行 `go run .`，确认 MySQL 和队列初始化成功，HTTP 监听 9090。空库按第 4 节准备账号。不要让两个进程共用同一业务库进行启动实验。

## 9. React 前端启动

```sh
cd react-frontend
npm ci
npm run dev
```

访问 http://localhost:5173/login 。Vite 将 /api 转发至 localhost:9090/api/v1。生产构建用 `npm run build`，本地预览用 `npm run preview`，默认端口 4173。静态托管需配置 SPA 回退及同样的 API 路径重写，关闭 SSE 代理缓冲。

### 新建、发送与同步历史

登录成功进入 /ai-chat，在侧栏新建会话，输入问题并发送。首发登记会话，切换后回复仍写回原会话。同步重新读取最新历史，加载更早消息保留阅读位置。断线先核对发送状态，失败后可重试。退出或身份失效返回 /login。

### 会话列表与内存缓存

会话每页 30 个，历史每页 50 条。Ctrl + K 按标题或正文搜索并定位。切换会话复用缓存，刷新后从数据库恢复。

### 使用真实文档

资料面板上传 UTF-8 的 md 或 txt，单文件最多 1 MiB。默认全部，可限定选择。删除唯一选项后重新选择或切回全部。点回答引用核对文件和行号。

## 10. Docker 部署

本机已有的服务可复用。以下为 Linux 下只容器化 Go 的开发示例，依赖运行在宿主机，使用宿主网络。先准备好本地配置和持久卷。天气服务在另一终端运行。

```sh
docker run --rm --network host -v "$PWD:/src:ro" -v gopherai-images:/images -w /src -e CHAT_IMAGE_DIR=/images -e DEEPSEEK_API_KEY -e MCP_WEATHER_URL golang:1.24.10 go run .
```

Docker Desktop 可改用 -p 127.0.0.1:9090:9090 和桥接网络，容器内服务监听 0.0.0.0。连接宿主机用 host.docker.internal，容器间走专用网络的服务名，确保依赖监听对应地址。单独挂载配置只读文件，避免把配置打包进镜像。

### 可选的本地向量库

2026-12-18 更新，新增[Qdrant 独立部署和维护](rag-index-maintenance.md)。2026-12-18 增加[可选异步索引](rag-index-maintenance.md#异步索引与维护)。默认关闭，现有聊天仍使用关键词。启用后新上传资料会发送到百炼向量化。

## 11. 接口速查

表中路径是 React 的浏览器请求路径，转发到 Go 的 `/api/v1`。账号、上传和列表等接口用 `status_code === 1000` 确认成功。自动聊天用 `status` 表示发送状态。HTTP 401 进入登录失效流程。

| 操作 | 方法和路径 | 请求内容 | 前端读取 |
| --- | --- | --- | --- |
| 登录 | `POST /api/user/login` | `username`、`password` | `token` |
| 读会话列表 | `GET /api/AI/chat/sessions` | 可选字符串游标 `before` | 最近最多 30 个会话和 `nextBefore`。每个会话包含 `sessionId`、`name`、`createdAt`、`updatedAt` 和 `number` |
| 读和同步历史 | `GET /api/AI/chat/sessions/:id/messages` | 会话编号和可选的字符串游标 `before` | 最多 50 条消息及 `nextBefore`，包含原有的角色、正文、图片、发送状态和资料来源 |
| 发送并整条显示 | `POST /api/AI/chat/auto` | `question`、`modelType`、`requestId`、`executionId` | 会话编号、发送状态、正文和可选来源 |
| 发送并逐段显示 | `POST /api/AI/chat/auto/stream` | 同整条回复 | `start`、`progress`、`step`、`delta`、`done`、`stopped`、`error` |
| 主动停止 | `POST /api/AI/chat/requests/:id/stop` | 本次执行的 `executionId` | 已保存的发送状态和可选部分正文 |
| 搜索标题和消息 | `GET /api/AI/chat/search` | `q`、可选 `before` 与 `limit` | 分页搜索结果 |
| 查发送状态 | `GET /api/AI/chat/requests/:id` | 发送编号 | 会话编号、发送状态、运行中的工作进度，或已保存的回复、来源和步骤 |
| 列出资料 | `GET /api/file/documents` | 登录身份 | 文件 ID、名称、字节数和上传时间 |
| 上传资料 | `POST /api/file/documents` | `FormData` 的 `file` | 新增的文件信息 |
| 查看、删除资料 | `GET`、`DELETE /api/file/documents/:id` | 文件 ID | 文件原文或删除结果 |
| 读取、保存资料范围 | `GET`、`PUT /api/AI/chat/sessions/:id/document-scope` | 保存时传 `mode` 和 `documentIds` | 已选文件及其可用状态 |
| 会话改名 | `PATCH /api/AI/chat/sessions/:id` | `{"title":"..."}` | 更新后的 `sessionId`、`name`、`createdAt` |
| 上传聊天图片 | `POST /api/AI/chat/images` | `FormData` 的 `image` | `imageId`、`imageWidth` 和 `imageHeight` |
| 读取聊天图片 | `GET /api/AI/chat/images/:imageId` | 图片编号与登录凭证 | 原图 |

完整路径及权限以[路由](../GopherAI-v2/internal/transport/httpapi/router.go)为准。

## 12. 图片及数据持久化

文档和问答在 MySQL。图片文件写入 CHAT_IMAGE_DIR，默认 uploads/chat-images。备份与恢复同时覆盖两者。待绑定图片 24 小时到期，问题入库后随历史保留。容器重建必须复用原卷。

## 13. 测试与验收入口

按[综合验收](acceptance.md)在独立库运行。另见[模型和检索](ai-evaluation.md)、[性能](performance-acceptance.md)、[记忆管理](memory-acceptance.md)。

## 14. 常见启动问题

- 找不到配置时检查进程工作目录。Windows Go 1.27 与当前 sonic 不兼容，改用上述 Linux 工具链。
- 登录 401 时检查 JWT 密钥及有效期，重新登录。代理 502 时核对 9090 监听与前缀重写。
- 天气超时先查 MCP 地址及外网。历史图片丢失先检查挂载路径和读写权限。

## 15. 版本切换和回退

2026-12-18 更新，补充 v2.1.0 升级与回退。先停写，备份 MySQL、配置、图片卷和已有 Qdrant 数据，记录当前提交。从 v2.0.0 升级时保留本机配置，按模板补齐缺少的检索配置。先使用 `mode = "lexical"` 和 `index_enabled = false` 启动，让 Go 迁移表结构。验证历史与关键词问答，再按[维护指南](rag-index-maintenance.md)初始化集合、开启索引并按范围补建，确认就绪后再启用混合查询。

只回退检索时，将 `[rag]` 的 `mode` 设回 `"lexical"` 并重启 Go。若还要停止向量化，另外将 `index_enabled` 设为 false。保留原文、历史、资料范围和索引，恢复时先核对一致性并补齐缺失任务。

对目标版本分别构建 Go、天气 MCP 与前端，在隔离副本核对登录、收发、历史和图片，再整体切换。回退前核对表结构兼容性，必要时恢复匹配备份。仅切换前端不能回退数据库。


## 可选混合检索部署

2026-12-18 更新，补充 V2.1 可选混合检索部署。默认关键词路径不依赖 Qdrant。按[维护指南](rag-index-maintenance.md)配置百炼、初始化本机 Qdrant、单独开启索引并补建历史资料。无需本机 GPU。将模式设为 hybrid-ranked 后重启 Go，确认资料已就绪。
