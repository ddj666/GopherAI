# GopherAI V2 架构

## v2.3.4 草稿与任务恢复

2026-12-26，前端在 v2.3.3 的会话索引上收紧两条状态变更路径。服务端继续负责鉴权、问答持久化、并发限额与资料归属。

1. [草稿状态](../GopherAI-v2/react-frontend/src/features/chat/drafts/store.ts)按站点和账号隔离。保存时比较原版本，冲突副本与原稿使用独立编号。编辑过程中到达的旧事务结果不能覆盖最新输入。正式会话分出的副本先选资料，再允许准备发送。
2. [浏览器事务](../GopherAI-v2/react-frontend/src/features/chat/drafts/database.ts)管理正文、附件、待确认请求和容量。初始化时先读待确认请求，再按更新时间恢复元数据。选中后独立读取图片。附件保留期以所属草稿为准。
3. [发送](../GopherAI-v2/react-frontend/src/features/chat/hooks/useChatSend.ts)与[恢复](../GopherAI-v2/react-frontend/src/features/chat/hooks/useChatRecovery.ts)复用同一个任务对象。轻量进度结束后停止轮询，保留会话占用。完整回答按原问题编号合并，确认失败则显示检查入口。已提交的对应版本可以清除，待确认记录保留到最终状态核实。

[实现细节](technical-overview.md#v234-本地事务与交付) · [升级与回退](implementation-plan.md#v234-本地草稿升级)

## v2.3.3 会话与执行

2026-12-26，将页面状态按会话分开，进度、停止及恢复按执行编号校验。复用既有模型、工具、问答租约和文档切分。[接口和调度](technical-overview.md#v233-聊天接口) · [性能对照](performance-acceptance.md#v233-进度与引用)

```mermaid
flowchart TD
  A[会话或本地草稿] --> B[请求与执行编号]
  A <--> D[按账号分区的 IndexedDB]
  B --> C[锁会话后锁账号]
  C --> E{重复或超过额度}
  E -->|是| F[复用结果或回滚并提示]
  E -->|否| G[提交用户问题及有效租约]
  G --> H[事务外执行智能体]
  H --> I[本机步骤与计划快照]
  H --> J[MySQL 终态及历史]
  K[普通进度查询] --> L[按账号读取问答状态]
  L -->|本机有更新| I
  L -->|异实例或快照忙| M[仅更新状态]
  J --> N[按原请求恢复]
  N --> A
```

- [任务登记](../GopherAI-v2/react-frontend/src/features/chat/hooks/useChatTasks.ts)按会话和请求管理进行中的执行，分别持有取消资源。新建由 `draft:<uuid>` 占位，收到正式编号后迁移消息。只有仍选中的占位会话切换焦点。缓存淘汰避开运行中的会话。
- [准备问答](../GopherAI-v2/internal/data/mysql/turn.go)锁定或新建所属会话，再锁账号。READ COMMITTED 事务用一条查询判断重复编号并统计未到期的 processing 问答。新会话被拒时一起回滚。停止请求本身不释放额度，直到终态或租约到期。模型调用期间不持有准入锁。
- [状态读取](../GopherAI-v2/internal/data/mysql/turn_progress.go)只读当前账号的问答投影。步骤、任务计划和停止状态变化时更新本机版本，读取时复制计划及其子结构。查询不等待正在提交的快照锁，跨实例无法连续读取中间步骤。
- [段落上下文](../GopherAI-v2/internal/data/mysql/document_context.go)核对文档、账号、删除标志与段落关系。历史摘录和在线原文分开，内部保留的已删资料不能通过原文接口读取。引用按文档、段落及摘录区分，旧记录兼容行号。

## v2.3.2 执行权与消息交付

2026-12-26 更新。智能体仍在事务外执行，问答终态和外部消息分别由 MySQL 事务确认。[验收记录](reliability-acceptance.md)覆盖双实例退出、停止、网络抖动和重复投递。

```mermaid
flowchart TD
  A[新问题或重试] --> B[锁定会话并写入执行权]
  B --> C[执行工具和模型]
  C --> D[校验租约及停止标志]
  E[任一实例收到停止] --> F[写入当前执行的停止时间]
  F --> D
  D --> G[提交回复或失败状态]
  G --> H[确认终态并返回]
  G -->|提交结果未知| I[回读同一次执行]
  I -->|已有终态| H
  I -->|仍持有执行权且可补写| D
  I -->|无法确认| J[客户端按原请求检查]
  C -->|失联且租约过期| K[加锁复查并回收]
  K --> L[已中断或已停止]
```

1. `requestId` 标识用户的一轮问答。每次重试更换 `executionId`。创建和重试事务同时记录工作实例、随机租约令牌及到期时间。续期、保存与记忆快照写入检查执行归属。普通进度仍在执行进程内，跨实例可取得持久状态。
2. [执行监控](../GopherAI-v2/internal/application/chat/lease.go)为每个活跃执行启动一个协程和计时器，结束时取消并等待退出。每 2 秒查停止意图，约每 10 秒续期，单次维护最多 3 秒。租期 30 秒，到期判定使用 MySQL UTC 时间。单轮检查失败可稍后重查，丢失执行权或持续无法续期会取消生成。
3. [停止](../GopherAI-v2/internal/data/mysql/turn_lease.go)与终态更新在同一问答行上竞争。停止早于事务可见时，在请求时限内按 50、100、200、400 ms 的间隔重查。已确认停止后，执行端取消生成并尽量保存已输出正文。进程硬退出时无法恢复尚未入库的文字。
4. [保存结果](../GopherAI-v2/internal/application/chat/finalize.go)总时限 12 秒，最多三次写入，每次最多 5 秒，回读每次最多 2 秒。写入异常先读问答和执行编号。已提交则返回原结果，失去执行权立即停止补写。临时故障可有限补写，明确的不可恢复保存错误尝试记录失败。整个过程不重调模型。普通请求结果不确定时返回 HTTP 503 和 `result_unconfirmed`。已打开的流中断，客户端检查原请求。
5. [后台回收](../GopherAI-v2/internal/app/reliability.go)启动时和每 10 秒扫描至多 50 条到期问答，先锁会话再核对问答。新问题也能触发本会话回收。未停止的过期问答记作 `failed` 和 `generation_interrupted`，已有停止意图则记作 `stopped`。成功回收同步推进历史版本。资料清理在启动、回收后及约每分钟执行，跳过正被使用的资料。无租约的旧记录走[维护流程](implementation-plan.md#v232-系统可靠性)。

### 外部消息事务

```mermaid
flowchart LR
  Q[Message] --> V[解析及校验编号]
  V --> T[锁会话并校验账号]
  T --> W[凭据与消息和历史版本同事务]
  W -->|成功或确认重复| A[手动 ACK]
  W -->|暂时失败| R[有限补试]
  R -->|可重试| T
  R -->|耗尽| X[投递至 Message.dead]
  V -->|无效| X
  T -->|越权| X
  W -->|编号冲突| X
  X -->|确认并可路由| A
  X -->|结果未知| N[断开并等待重投]
```

[消费者](../GopherAI-v2/common/rabbitmq/consumer.go)负责重连、确认和异常隔离。[应用服务](../GopherAI-v2/internal/application/externalmessage/service.go)检查事件格式。[存储层](../GopherAI-v2/internal/data/mysql/external_message.go)在同一事务中校验归属、写凭据、绑定图片并推进历史。唯一键由来源、账号和事件编号组成。核对解析后载荷的摘要，防止同号异文被误判为重复。无编号的兼容消息不产生凭据。异常队列的发布与原投递确认之间仍有中断窗口，运维处理时应复核事件编号。

## v2.3.1 对比与回复恢复

2026-12-24 更新。检索和日程回答共用[比较意图判断](../GopherAI-v2/internal/domain/document/document.go)。明确核对多份文件时，在[候选融合](../GopherAI-v2/internal/data/rag/hybrid.go)及最终选段时保留不同文件的相同正文。授权、排序、条数上限和检索降级规则不变。

[日程答复](../GopherAI-v2/internal/agent/runtime/fact_reply.go)读取本轮字段快照。明确询问“两份”且范围恰为两份时，只有同一已确认字段的证据覆盖两个文件编号，才给出一致结论。单文件序号限定、冲突、撤销和缺失沿用原字段状态。仅询问签到地点时，[字段提取](../GopherAI-v2/internal/agent/loop/resolve.go)不会把首份签到地点作为已确认的活动地点传给模型。

[一次问答](#一次问答)说明流式事件与错误码兼容。原始记录沿用现有存储结构。

## v2.3.0 前端与任务一致性

2026-12-24 统一任务、天气与回答的证据。检索召回和重排保持原状。Go 先校验文件编号、账号允许范围与原文，按字段和主体重建本轮快照。[日程解析](../GopherAI-v2/internal/agent/planner/schedule.go)保留时间与动作、城市角色及站名，冲突时不给出唯一值。模型生成的文件序号不得替代用户的选择。

- [计划执行](../GopherAI-v2/internal/agent/loop/loop.go)仅在首版日程计划刚获接受、就绪任务全为资料时，限定下一次决策使用原有文档工具。重规划与有独立就绪任务时保留原选择。连续计划校验失败时回到可用工具路径。
- [证据快照](../GopherAI-v2/internal/agent/loop/fact_snapshot.go)按任务、主体、文档序号和字段提供有序副本。天气必须满足前置任务、原始引用、局部城市和本轮目标约束。拒绝参数不代表请求已发到 MCP。
- [结构化日程回答](../GopherAI-v2/internal/agent/runtime/fact_reply.go)与[天气结果](../GopherAI-v2/internal/agent/runtime/weather_reply.go)使用同一条普通和流式输出路径。明确的日程问题直接输出核实项。开放式补充按行检查后再发送。规则覆盖常见中文表达，不保证任意改写的语义验证。


2026-12-24 更新展示层。Go 继续决定任务和工具。React 的 [useChatSend](../GopherAI-v2/react-frontend/src/features/chat/hooks/useChatSend.ts) 处理发送和确认终态，停止已获确认时可结束仍悬挂的传输。结果未知沿用原请求查询。只有正在显示的有效执行启用运行反馈。

[任务面板](../GopherAI-v2/react-frontend/src/features/chat/components/TaskPanel.tsx)按任务 ID、次序和前置关系缓存[图布局](../GopherAI-v2/react-frontend/src/features/chat/utils/taskGraph.ts)。最多 8 项，以最长前置路径分层。同层按计划原序排列。依赖缺失、重复、自引用或循环时只显示列表。非法协议版本不展示计划。任务状态、工具记录和消息终态分别取自现有响应。详见[页面流程](design/agent-tasks.md)。

[聊天页](../GopherAI-v2/react-frontend/src/pages/ChatPage.tsx)组合导航、主列表、历史窗口和输入区。引用目标由渲染实例隔离。阅读位置按消息编号和偏移恢复。侧栏、弹层和动效只维护展示状态。无新增后端接口、定时查询和数据迁移。

2026-12-21 v2.2.7 修复复合标题、分场费用和天气指代。标题分类不依赖问题候选。普通栏目继承上级场次，复合标题直接给出主体，歧义或未知标题停止继承。未显式规划的多场报名费用按主体分别核对。天气先排除禁查目标，优先使用分句内明确城市或指定地点角色，其次才是共享前文和允许的历史追问。文档工具从本轮授权的有序段落恢复章节路径，按文档与段落位置关联。并行候选使用独立映射，有序合并时登记引用。正文声明、当前标题和最近明确的父标题依次优先于文件名。计划任务和直接执行均按主体、字段与条件核对，最终回答与任务状态共用本轮证据快照。Go 先按标点和独立查询动作识别气象意图，资料字段中的城市不能单独授权天气查询。局部正文优先于章节，普通标题可回退到唯一文件主体。任务和回答共用证据来源。Planner 检查任务与指定场次是否相符。只查举办城市天气时，同主体的城市前置任务无需同时取得未被询问的场馆。城市来源由 internal/domain/location 统一判断。计划提交时检查依赖，Loop 核对资料范围、引用登记和前置任务的局部地点事实。实际天气派发在缓存前检查来源和地点角色，无计划和降级也执行。当前资料目标优先于历史追问。排除的城市或角色在派发前拦截，真实引用也须通过目标检查。原始引用保留文件、章节、行号和摘录，任务只登记匹配字段。

更新执行边界。Planner 拒绝歧义字段，Loop 依据发送时的资料顺序、引用登记表和字段原文推进任务。Executor 等已启动的协程退出，按原调用顺序处理共享结果、引用和缓存。工作阶段截止时保留成功项，逐项补齐超时或未执行状态。成功保存的问答可为 completed，计划仍可为 partial，原因为 timeout。停止及请求超时走原取消或失败路径。

2026-12-21 固定 v2.2.0 的调用与恢复边界。Go 的 [Loop](../GopherAI-v2/internal/agent/loop) 在原决策轮接收计划，[planner](../GopherAI-v2/internal/agent/planner) 检查依赖，[task](../GopherAI-v2/internal/agent/task) 推进状态。[executor](../GopherAI-v2/internal/agent/executor) 在派发前合并重复请求，按调用顺序回填结果。模型访问经过 [EINO 网关](model-gateway.md)，天气 HTTP 恢复由独立 MCP 负责。运行进度保存在当前实例，终态与问答一起入库。进程重启后不自动重放工具。

2026-12-15 更新，明确稳定版的数据关系、并发保护和部署边界。

## 架构设计

主服务采用模块化单体。天气 MCP 单独启动，便于独立替换天气来源和执行固定数据评测。

![系统架构](assets/diagrams/architecture.svg)

## 四层如何协作

GopherAI V2 的 Go 后端采用模块化单体架构。**数据层和模型层并列**。编排层决定何时读取历史、调用模型、执行工具和保存回答。天气 MCP 由天气工具调用。

```text
接入层      React · Gin · HTTP / SSE
                       │
编排层      Chat Application → Agent Runtime → Loop
            Planner · Task · Executor → 独立天气 MCP
            Budget · Memory · Citation
            Loop → 请求级证据快照 → 任务状态与 Runtime 回答
                   主体识别 · 字段有效性 · 费用变更 · 引用关联
                    ┌─────────────┴─────────────┐
数据层      MySQL · RAG · Qdrant          模型层  LLM Gateway
            Embedding                           EINO → DeepSeek
```

证据快照只在业务编排层的当前请求中存在。Executor 等待并行工具结束，Loop 校验登记引用和授权文件后汇总候选。每批重新核对场次、费用事件及依赖。Runtime 接收独立副本。没有计划时也执行相同的字段校验。快照不写入长期记忆或新表，已有任务终态和回答仍按原协议保存。

Go 网关装饰 EINO 模型，负责许可、预留和可恢复错误的限次补试。EINO 提供消息、工具协议和流。Go 只并行派发依赖已满足的独立工具。已交付的流不自动重放。数据库保存失败时不提前确认完成，客户端按 requestId 核对状态，避免把落库异常当成模型错误重复生成。

查看聊天历史时，应用服务只需查询数据层。提问涉及文档时，Agent 先请求模型选择工具，文档工具在本轮允许的范围内读取段落并运行 RAG，再将结果交给模型。离线 RAG 评测可直接运行检索算法，无需连接模型。

### 代码入口

| 职责 | 当前代码 | 处理内容 |
| --- | --- | --- |
| 接入 | `react-frontend`、`internal/transport/httpapi` | React 展示消息、进度和引用。Gin 校验身份与请求并返回 JSON 或 SSE。 |
| 应用初始化 | `main.go`、`internal/app` | 加载配置，启动 MySQL、队列消费者和图片清理，组装应用服务和 HTTP 路由。 |
| 问答编排 | `internal/application/chat` | 准备问答事务、构建上下文、保存记忆快照、执行 Agent、落库结果和停止。 |
| 会话与历史 | `internal/application/session`、`internal/application/history` | 会话列表、标题、资料范围；历史分页、定位与搜索。 |
| 资料与图片 | `internal/application/document`、`internal/application/image` | 上传校验、资料库上限、段落缓存与检索读取；历史图片描述。 |
| 记忆与账号 | `internal/application/memory`、`internal/application/user` | 用户维护的事项，删除后唤醒后台快照清理；登录校验与令牌签发。 |
| 上下文与记忆 | `internal/agent/prompt`、`internal/agent/history`、`internal/agent/memory` | 统一构建历史、图片、摘要与记忆，通过传入的读取接口取得数据。 |
| Agent | `internal/agent/runtime`、`internal/agent/loop`、`internal/agent/citation` | 接收模型及本轮工具，执行工具循环，生成答案并校验普通和流式引用。 |
| 工具注册与实现 | `internal/agent/tool`、`internal/tools` | 固定顺序注册文档、天气、历史展开、历史搜索和图片描述。各工具负责参数校验、进度文案和结果摘要。 |
| 公共业务类型 | `internal/domain` | 问答状态、工具步骤、进度、原文引用、资料上限、记忆规则与身份校验；`internal/domain/storage` 定义与数据库无关的公共存储错误。 |
| 数据 | `internal/data/mysql`、`internal/data/rag`、`common/mysql`、`model` | 会话列表、历史分页及搜索、问答事务、资料范围与清理、模型历史查询、摘要与记忆存储、关键词检索、数据库连接和数据表。 |
| 模型 | `internal/llm`、`internal/llm/deepseek` | 唯一的模型创建入口，DeepSeek Flash 客户端只在装配处引用，并记录各生成阶段的 Token。 |
| 外部服务 | `internal/integration/mcp`、`common/mcp`、`common/rabbitmq` | 连接天气 MCP 并向上游查询实时信息；消费外部生产者的 `Message` 队列。 |
| 评测与维护 | `cmd/ai-eval`、`cmd/memory-migrate`、`evaluation` | 固定 AI 用例使用实际聊天入口。离线 RAG 直接调用检索算法。维护命令检查并修复历史记忆的逻辑编号。 |

## 一次问答

1. React 发出请求，Go 验证登录身份，在事务中保存用户问题和本轮资料范围，然后注册生成任务。
2. 问答服务读取较早的可见对话、摘要和记忆，构建模型上下文。摘要不可用时按消息记录回读原文；资料范围变化导致旧摘要失效时，后台按当前允许的历史重建摘要。重试旧问题时，以原问题编号和时间为界。
3. 本轮实际注入的结构化记忆在模型调用之前写入 `chat_turns.memory_snapshot`，写入失败时本轮不调用模型，问答标记失败并允许重试。快照带格式版本：没有注入记忆时写入空列表，尚未建立时记录 `-1`，重新生成先补建快照再回答。版本 0 也是有效版本。恢复已保存快照时，在同一可重复读事务中读取事项状态和会话版本。首次生成和重新生成均在调用模型前锁定会话核对版本，版本变化时剔除失效项。首次保存写入过滤后的快照，重新生成只调整本轮模型输入，历史内容由清理任务处理。
4. Agent 调用模型判断工具。文档工具从允许的资料里取得原文，天气工具使用核对后的城市。工具结果、去重缓存和引用编号只用于当前问答。循环从注册表取得工具，统一处理执行额度、取消和结果回传。新增普通工具时实现并注册一个工具即可。
5. Agent 生成并返回答案、引用和用量，通过事件交付进度、工具结果和流式正文。Go 保存结果并确认完成。普通请求返回完整答案，流式请求逐段发送正文，保存成功后发送完成事件。

2026-12-24 补充流式完成校验与异常恢复。Go 从 1 开始为每个 `delta` 写入 `sequence`，在 `done` 返回 `deltaCount` 和已保存正文的 UTF-8 字节数 `contentBytes`。React 核对请求、会话和执行编号，收到完成事件时再检查片段连续性、数量及字节数。发现缺片后停止拼接并等待终态，异常时按原请求查询已存结果。旧版无序号流仍可读取，但无法做片段计数校验。此机制不提供逐片续传或等长内容校验。

工具失败时将 `errorCode` 随步骤存入历史。天气暂不可用和指定资料失效分别使用 `unavailable`、`empty_scope`。新问答失败码保存在 `chat_turns.error_code`，发送、查询和历史使用同一语义。只有缺少编号的旧图片错误才按已知提示映射 `image_missing`。

Go 启动时创建一个生成任务管理器，发送、停止和进度查询共同使用它。运行中的任务按账号、请求编号和执行编号查找。重新生成沿用原请求编号，客户端为新执行分配新编号。停止意图和终态写入以数据库为准，成功提交后状态固定。正常停止时保存已生成的流式正文和步骤。任务退出时移除内存记录，断线后按请求编号读取 MySQL 中的结果。

2026-12-14 更新，明确历史记忆缺少逻辑编号时的使用范围。普通与流式聊天共用 Agent 记忆选择。只有逻辑编号非空且符合资料范围的有效事项参与排序。空串和纯空白编号的事项保留在数据库和管理列表中，不进入本轮结构化记忆、关联资料或新快照。聊天原文、历史搜索和文档检索独立处理。

问答仓储在创建、重试和保存回复的事务里更新消息、问答状态和会话版本。模型在事务外运行。摘要与结构化记忆共用写入事务，提交前核对会话的记忆版本和摘要版本；资料范围变化、用户手动增删改记忆会提升相应版本，晚到的后台结果会被放弃。记忆以逻辑编号区分同名事项的不同生命周期，删除对整组生效，旧问答快照按编号过滤已删除内容。删除记忆时在同一个事务里写入一条清理任务，后台按游标分批把该事项从历史快照中移除，服务重启后继续处理未完成的任务；历史数据的编号补齐由启动迁移按会话事务完成，维护命令仅在唯一有效记录与旧版本的归属明确时合并冲突编号。同名连续删除保留各自编号。归属不明或改写涉及未完成清理任务时保留原记录并报告 Unresolved。摘要失败只记录失败时间和所属摘要版本，同一版本的失败在 10 分钟内不再请求摘要模型。历史查找、展开和图片追问共用本轮的账号、会话与消息边界。重试与资料切换的具体行为见 [记忆读取和更新](technical-overview.md#结构化记忆)。

[本地启动和接口](implementation-plan.md) · [上下文、RAG 与引用](technical-overview.md) · [验收清单](acceptance.md) · [AI 评测](ai-evaluation.md)

## 依赖如何传入

| 操作 | 依赖与实现 |
| --- | --- |
| 模型 | [唯一入口](../GopherAI-v2/internal/llm/provider.go) 定义 `ModelProvider`。[应用组装](../GopherAI-v2/internal/app/dependencies.go) 用 `llm.ProviderFunc(deepseek.NewChatModel)` 创建一次，再分别交给聊天、摘要器和图片描述器。三种场景都能替换为模拟模型，不需要真实 Key。 |
| 聊天生成 | [应用组装](../GopherAI-v2/internal/app/dependencies.go) 把 `TurnStore`、文档服务、图片服务、任务管理器和上下文构建器传给 [chat.Service](../GopherAI-v2/internal/application/chat/service.go)。[每轮执行](../GopherAI-v2/internal/application/chat/agent.go) 单独创建工具集合和引用记录。 |
| 摘要与上下文 | [上下文构建](../GopherAI-v2/internal/application/chat/context.go) 接收 `ContextStore`（`prompt.Store` + `memory.Store`）。[摘要器](../GopherAI-v2/internal/agent/memory/summarizer.go) 与[图片描述](../GopherAI-v2/internal/tools/image/describe.go) 都通过模型入口在每次调用时创建实例。 |
| 问答与文档 | [问答事务](../GopherAI-v2/internal/data/mysql/turn.go) 在数据层实现，由 `mysql.ChatStore` 提供。[文档服务](../GopherAI-v2/internal/application/document/service.go) 只依赖自己声明的 `Repository`，[数据库实现](../GopherAI-v2/internal/data/mysql/document.go) 负责事务、配额检查与清理，服务自身不再执行 SQL。[检索算法](../GopherAI-v2/internal/data/rag/search.go) 只使用传入的文档快照。 |
| 会话、历史、记忆、账号 | 各自在应用包内声明窄接口（`session.Store`、`history.Store`、`memory.Store`、`user.Repository`），由数据层的 `ChatStore`、`MemoryStore`、`UserStore` 实现；应用层不再持有 GORM 连接。 |
| 数据库错误 | 数据层把 MySQL 驱动错误统一转换为 `internal/domain/storage` 的公共错误：可立即补试的临时故障标记为 `storage.ErrTemporary`，重复的问答请求标记为 `chat.ErrDuplicateTurn`，其余错误保留原始内容。应用层只按业务策略决定是否补试，不再识别数据库类型。[错误转换](../GopherAI-v2/internal/data/mysql/errors.go) |

应用从 `main.go` 接收退出信号。[HTTP 服务](../GopherAI-v2/internal/app/shutdown.go) 最多等待在途请求 135 秒，超时后关闭连接。图片清理任务随应用上下文取消，退出时等待清理任务结束，并释放后台摘要、天气 MCP、RabbitMQ 和 MySQL 资源。评测使用同一个 HTTP 组装入口，独立接入评测数据库与天气服务。

React 的 `pages/ChatPage.tsx` 组合会话侧栏、页头、消息列表、输入区和工具栏。`features/chat/hooks/useChat.ts` 按会话集中保存消息。搜索附近消息使用独立窗口，历史滚动由 `useHistoryScroll` 管理。登录、资料、记忆、搜索、引用和图片分别有自己的功能目录。 [页面意图与操作](acceptance.md#页面意图卡)

## 数据存储关系

图示业务归属，连线不代表物理外键。问答记录关联问题、回复、资料范围与记忆快照，引用保留当时的原文摘录。

```mermaid
erDiagram
    users ||--o{ sessions : owns
    sessions ||--o{ messages : contains
    sessions ||--o{ chat_turns : tracks
    sessions ||--o{ session_documents : selects
    users ||--o{ documents : uploads
    documents ||--o{ session_documents : scopes
    documents ||--o{ document_sections : contains
    users ||--o{ chat_images : uploads
    sessions ||--o{ image_assets : references
    sessions ||--o| session_summaries : summarizes
    sessions ||--o{ session_memories : remembers
    sessions ||--o{ memory_snapshot_cleanup_jobs : schedules
```

## 并发与数据一致性

- 账号和 requestId 标识一次提问，executionId 区分执行尝试。停止和正常完成竞争终态，旧执行不能覆盖新结果。历史按原问题归组，延迟补答仍紧跟原问题。
- 本轮固定文档范围。重试排除已删除文件，读取摘要和历史时再检查依赖。保存快照和重新生成前核对记忆，版本 0 也参与比较。删除与清理任务一并提交，后台按批推进游标，租约过期后允许重新领取。
- 上传图片先等待绑定。问题落库时在事务中绑定图片，清理程序只回收过期待绑定文件。模型失败不撤销已保存的问题。

## 外部依赖

MySQL 保存业务数据，图片文件另存磁盘。RabbitMQ 消费者按配置启动，默认后台连接。DeepSeek 提供模型推理，天气 MCP 访问天气数据源。离线检索只读题集，网络服务和凭证见[运行说明](implementation-plan.md)。

## 架构边界

活动生成任务、段落缓存与前端缓存都有各自的进程边界。清理任务的数据库租约不能保证生成任务跨实例接管。多实例部署还需协调停止路由与共享图片存储。调用模型前的删除检查无法撤回已发出的请求。[核心技术](technical-overview.md) · [记忆验收](memory-acceptance.md)


## 文档向量索引

2026-12-18 更新。可选的[索引执行器](../GopherAI-v2/internal/application/indexing)与聊天检索分别运行。上传在 MySQL 一次事务中写文档、段落、版本状态和任务。执行器领取后释放数据库锁，再按批请求百炼和 Qdrant。每批写入前后检查租约和代次，按 MySQL 快照核对向量数量、段落编号、位置和输入指纹后提交 ready。业务原文和引用仍归 MySQL 管理。

删除在原文事务中撤销写入资格并调度精确删除。过期租约不得提交，旧代次删除不改变新代次状态。迟到写入通过补偿任务和定期对账处理。[运行与回退](rag-index-maintenance.md#异步索引与维护) · [验收结果](rag-evaluation.md#第四阶段-异步索引验收)


## 混合检索职责

2026-12-18 更新，补充 V2.1 混合检索职责。接入层返回文档进度，应用层协调索引任务，领域层定义检索版本、候选与范围，数据层管理 MySQL、Qdrant 和检索算法。百炼适配器位于 internal/llm/bailian。见[数据流](rag-architecture.md)。
