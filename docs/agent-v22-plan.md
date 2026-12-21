# GopherAI v2.2 智能体执行与上下文管理

2026-12-21 v2.2.7 已完成复合标题归属、双城天气范围和跨场次费用修复，完成 118 项专项与 7 项真实请求验收。v2.2 系列集中开发至此结束，复杂歧义按实际反馈维护。见[证据与依赖专项](agent-acceptance.md#v227-复合标题与天气指代)。

2026-12-21 固定 v2.2.0 十二阶段交付。第一、二阶段建立基线和预算，第三、四阶段接入网关及恢复，第五至八阶段统一工具决策与并发，第九至十一阶段交付任务、证据、前端与持久化。第十二阶段按最终范围验收并完成本地版本收尾。下文路径相对 GopherAI-v2。

[业务与发布验收](agent-acceptance.md) · [网关设计](model-gateway.md) · [网关验收](model-gateway-acceptance.md) · [EINO 协议与验收对应关系](eino-integration.md) · [复杂任务回归和历史基线](agent-evaluation.md)

## 目标和范围

用户继续在一个 React 输入框中提问。简单问题沿用快速路径。复杂问题可以先查资料、再并行查多个城市、补查缺失事实并说明无法确定的部分。用户可停止、切换会话、刷新和重试。普通与流式共用上下文、任务规划、工具选择、执行、恢复和引用规则。仅在最终回答交付时区分整条与分段输出。工具进度独立于正文。

保留[四层架构](architecture.md)、单智能体、现有 Agent Loop 和五个业务工具 `search_document`、`get_weather`、`search_history`、`expand_turn`、`describe_image`。模型层和数据层并列。Go 进程内沿用 EINO `v0.5.14` 及 OpenAI 组件 `v0.1.4`，模型沿用 `deepseek-flash`。默认使用关键词检索，混合检索沿用百炼 `qwen3.7-text-embedding-flash`、Qdrant 和现有规则重排。保留当前依赖版本、RAG 算法与索引结构。规划只增强现有 Loop，文档召回、重排及按需补查沿用现有工具。工具调度统一由 Go 执行器负责，串行与并行只改变工作协程上限。保留 Vue 目录。不增加外部网关、新数据库、多智能体、分布式调度或跨重启续跑。

## 升级前后的架构对照

v2.1.0 和 v2.2 都采用模块化单体。接入层调用 Go 编排层，编排层按需访问并列的数据层和模型层。天气 MCP 保持独立，模型网关运行在 Go 进程内。

```text
v2.1.0 稳定版
React → Gin HTTP / SSE → Chat 服务 → Agent Runtime / Loop
  编排层按需调用
  ├─ 数据层    文档、历史、记忆 → MySQL / 可选 Qdrant
  ├─ 模型层    ModelProvider 创建 EINO 模型 → DeepSeek
  └─ 天气工具  MCP 客户端 → 天气服务

v2.2 目标架构
React → Gin HTTP / SSE → Chat 服务 → Agent Runtime / Loop
  Go 管理任务、预算、证据和退出条件，Executor 调度工具
  ├─ 数据层    文档、历史、记忆 → MySQL / 可选 Qdrant
  ├─ 模型层    LLM Gateway → EINO 模型与消息协议 → DeepSeek
  └─ 天气工具  MCP 客户端 → 天气服务
```

| 职责 | v2.1.0 稳定版 | v2.2 目标 |
|---|---|---|
| 接入层 | 展示当前进度、工具步骤、引用和正文，支持停止及断线查询 | 复用同一接口，补充任务计划、并行进度和恢复状态。只有最终正文区分普通与流式 |
| 规划 | 模型逐轮提出工具调用，Go 校验并回填结果 | 复杂问题可在已有决策轮提交计划，Go 核对依赖、未完成目标和证据。简单问题保留快速路径 |
| 工具执行 | Loop 逐个执行，同轮已有去重、额度和取消处理 | 一个 Go 执行器处理串行及受限并行，按原调用 ID 合并结果。模型、工具和上游故障分别由责任方有限恢复 |
| 上下文 | 近期历史、摘要、记忆快照与按需回读 | 加入按执行编号共享的 Token 账本，预留最终回答额度。后台摘要独立计量 |
| 模型调用 | 已统一创建模型。普通生成在 `usage.go` 统计，流式生成在 `reply.go` 单独处理 | Gateway 统一准入、预留、限流、恢复、计量和释放。EINO 负责模型接入、消息、工具定义及流协议 |
| 数据和检索 | MySQL 保存业务记录和文档原文。启用混合检索时 Qdrant 提供向量候选 | 检索算法和默认关键词模式不变。Go 隔离并发读取和引用，MySQL 在问答终态补存计划和执行统计 |

网关统一处理预算预留、撤销和结算。

### 一次完整问答

> 比较杭州和上海两份通知的时间、地点与报名费用，再查两地天气。资料缺失时请说明。

1. 校验账号、会话和资料范围，确定 `requestId`、`executionId`，建立请求预算。构建历史、摘要和记忆，核对删除状态与快照后进入 Runtime。
2. 简单问题沿用快速路径。复杂问题在已有工具决策中提交计划，Go 核对目标和前置关系。若首轮已强制检索，规划时直接使用已取得的证据。
3. 优先发起一次跨文件检索。按两份通知分别核对时间、地点、报名费用和出处，只补查未覆盖的字段。
4. 先确认各活动的城市，再并行查询已确认的不同城市。同城可共用天气观测，各自保留地点来源。若上海天气持续失败，保留杭州天气和两份资料的有效事实。
5. Go 检查任务证据和剩余额度，决定继续、补查或收尾。最终回答按请求方式交付，保存正文、引用、任务及统计。流式成功事件在事务提交后发出。

### 依赖边界

- EINO 仅负责模型接入与协议，沿用 `Generate`、`Stream`、`WithTools` 和现有消息结构。不新增 EINO Callback、编排框架或检索组件。
- Go 在现有 Loop 与工具注册处转换协议。新增的 `planner`、`task` 和 `executor` 使用项目自己的任务、调用和结果类型。领域、数据和 HTTP 接口不暴露 EINO 类型。
- 编排层确定预算策略，LLM Gateway 在每次提交前执行准入和预留，结束时统一结算。调用统计沿用 `common/metrics`。模型重试不替代工具级错误处理。
- MySQL 为业务数据和权限依据，Qdrant 仅在启用向量检索时提供候选。检索结果沿用当前 Go 代码的归属检查、融合、重排和引用规则。

## 十二阶段实施顺序

下表列出交付条件，实际执行状态以专项验收记录为准。F01～F12 是已有场景中的协议检查点，与对应的预算、网关和业务用例共用执行记录。

| 阶段 | 工作与主要入口 | 交付条件 | 原人日估算 |
|---|---|---|---:|
| 1 | 基线与题集。`evaluation`、`cmd/ai-eval` | 已完成 B01～B04。关键词基线自动检查 24/30，保留全部失败题 | 已完成 |
| 2 | 上下文预算。`internal/agent/budget`、`prompt`、`loop` | B05～B10 已完成，关联业务项后续复验 | 已完成 |
| 3 | [EINO 模型装饰器](#第三阶段接入模型网关)。由 `internal/app` 注入受管模型 | 关闭新增重试。按原请求模式分别核对 G01～G06、G08～G14、G16、G18、G20～G25、G28～G30 及 F01～F03、F11 | 1～2 |
| 4 | 模型恢复、并发和现有指标接入。`internal/llm`、`common/metrics` | 完成 G01～G30、F10，验证取消、资源释放、限流和重试隔离。G27 在第六阶段用真实执行器复验 | 1.5～2 |
| 5 | [统一业务决策与错误协议](#第五阶段统一决策和工具协议)。`prompt`、`runtime`、`loop`、`tool`、`internal/tools` | A01、A02、A22、A38、F04～F06。相同输入共用决策，临时失败不进缓存 | 1～2 |
| 6 | 抽取 `internal/agent/executor`，先串行接入准备、调用、恢复和合并 | A05～A09、A22、A26、G27。逐笔核对真实尝试和模型回填 | 1.5～2 |
| 7 | 独立工具并行。由同一 Go 执行器限制并发，改造天气 MCP 客户端池、图片和历史依赖返回 | F07～F09、A03、A07～A09、A23～A25、A33。通过顺序、部分失败、取消、额度和竞态检查 | 2～3 |
| 8 | 文档并发与引用。隔离 Search、TurnReader，共享只读快照，按序注册引用 | A04、A10、A24、A29、A31、A40。复验现有 RAG 的召回、权限和降级 | 2～3 |
| 9 | `internal/agent/planner`、`task`。提交计划、校验依赖、调整剩余任务 | A11～A13、A20、A30、A36～A37、F12。保留现有评测入口，报告记录实际配置和提交号，按固定题集验收 | 2～4 |
| 10 | 任务证据与退出判断。`loop`、`citation`、`runtime` | A19、A21、A28～A30、A36～A37。完整复跑 30 题并逐题复核六项原失败，至少 27 题满足预期 | 1.5～2.5 |
| 11 | 问答终态、任务快照、SSE 与 React。`internal/application/chat`、`internal/data/mysql`、`react-frontend/src/features/chat` | A08、A16～A18、A25～A27、A34～A35、A38～A40 浏览器和事务验证 | 2～3 |
| 12 | 综合验收、代码审查、文档、发布与回退 | 按[发布条件](agent-acceptance.md#发布条件)完成本地 v2.2.0 收尾 | 2～4 |

正常请求不因统一管理增加模型调用，在线验收和重试的模型费用按实际用量另计。

## 第一阶段固定题集与基线

已完成 B01～B04。业务代码固定在 `ba14a98`，评测程序来自 `aed6b2e`。使用独立 MySQL、关键词检索和固定天气。30 题自动检查通过 24 题，事实 67/73、来源 32/34、工具 27/30，执行异常 0。模型 87 次、工具 47 次，累计输入 106,505、输出 4,665 Token。首字与总耗时中位数分别为 1,352 ms 和 1,634.5 ms。

保留[原始逐题记录](agent-evaluation.md#2026-12-20-关键词基线-a)、题集指纹、失败项和故障脚本。原 48 题、引用 3 题和 RAG 回归分别统计。基线只衡量当时的自动检查，不能证明新版本的任务完整性。

## 第二阶段调用预算

`b29b730` 已接入按执行编号共享的预算账本。[配置示例](../GopherAI-v2/config/config.example.toml) 使用 `[agent]` 与 `[agent.budget]`，开发默认开启。故障回退时可设置 `budgetEnabled = false`，重启服务后生效。

普通请求默认累计输入 96,000、输出 12,000。单次上下文 32,000，安全余量 1,500。工具判断与图片描述分别最多输出 1,024 和 512。最终与降级回答默认 3,500，问题包含“完整代码”“完整的代码”“长篇”“完整文档”“完整的文档”时默认提高到 6,000。后台摘要独立计量，默认输出上限 3,500。有效计划可提高累计上限，已用额度不清零。

构造提示时为规则、工具及证据暂留 8,000。空间不足时先缩短折叠区，把历史图片替换成回读标记，再按完整轮次移出旧对话。保留当前问题、当前图片和选定记忆。历史资料依赖保守沿用裁剪前的范围。工具循环复用去重与压缩卡片，保护原文展开结果和最近一轮证据。最终按实际消息和工具定义重新检查，无法容纳时提示分步提问。

文本使用现有字符估算加 15% 余量，图片每张暂计 1,500。判断及图片调用为最终回答预留输入和输出。Usage 缺失时保留本次估算输入和输出上限。实际用量可能超过预估，按实结算后收紧后续调用。日志 `agent_budget` 记录阶段、模型、压缩前后估算、工具定义、图片、累计用量和实际输入与估算的比值，未知值用 -1。并发期间累计值包含未结算预留。Embedding 不计入生成预算。验收见 B05 至 B10。

执行时先查 [policy.go](../GopherAI-v2/internal/agent/budget/policy.go) 和 [ledger.go](../GopherAI-v2/internal/agent/budget/ledger.go) 的阶段上限及并发预留，再对 [builder.go](../GopherAI-v2/internal/agent/prompt/builder.go) 和 [tool_result.go](../GopherAI-v2/internal/agent/loop/tool_result.go) 检查裁剪、回读与引用配对。遇到额度不足时，结束新增工具决策并保护末轮。摘要独立记账。

交付物为 B05 构建及竞态结果、B06 分模式请求样本、B07～B09 裁剪与结算记录和 B10 的 30 题报告。按[预算验收步骤](agent-acceptance.md#第二阶段统一上下文预算)保存脱敏样本供 G30 复核。

## 第三阶段接入模型网关

在 `internal/llm` 用 Go 装饰器包装 EINO 的 `model.ToolCallingChatModel`。保留 [ModelProvider](../GopherAI-v2/internal/llm/provider.go) 和[现有 DeepSeek 客户端](../GopherAI-v2/internal/llm/deepseek/client.go)。不新增网络服务。下表中的新文件名为建议位置，可按职责合并。

| 顺序 | 主要位置 | 可交付的改动 |
|---|---|---|
| 1 | `managed_provider.go`、[dependencies.go](../GopherAI-v2/internal/app/dependencies.go) | `ManagedProvider` 包装原提供者。生产和评测走同一装配函数，聊天、图片和摘要均取得受管实例 |
| 2 | `managed_model.go` | `ManagedChatModel` 实现 `Generate`、`Stream`、`WithTools`。绑定工具返回新的受管模型，工具子集和选择方式互不污染 |
| 3 | `stream.go` | 一个消费者读取流，传递正文、工具、结束原因和尾部用量。提前关闭、上游断流、写入失败或停止时取消并回收全部资源 |
| 4 | [usage.go](../GopherAI-v2/internal/llm/usage.go)、[reply.go](../GopherAI-v2/internal/agent/runtime/reply.go) | 删除旧路径的重复预留、模型计时、工具开销和结算。保留用量解析、回答完整性检查、引用清洗、天气确定性输出、缺少电话时的固定答复及空流降级 |

编排层提供预算策略和请求账本，网关通过注入的接口核准调用。五种调用阶段沿用 `ToolDecision`、`FinalAnswer`、`AnswerFallback`、`ImageDescription` 和 `Summary`。规划使用工具决策，已有完整正文或固定答复直接交付。详见[网关设计](model-gateway.md)。

**先迁移，再统一业务决策。** 关闭新增重试，用 B06 的普通样本核对普通路径、流式样本核对流式路径。核对实际请求和每次结算，保留现有快速回答差异供第五阶段处理。

## 第四阶段模型并发和故障恢复

1. 在 `limiter.go` 管理全局、图片和摘要并发。继承 [send.go](../GopherAI-v2/internal/application/chat/send.go) 的整次请求时限。等待许可、模型调用和退避均响应取消。后台摘要使用独立上下文和额度。
2. 通过 `requestId → executionId → callId → attempt` 标识调用。自动补试递增尝试号，重新生成创建新执行与新账本。按阶段和轮次分别记录调用。
3. 获取许可后原子预留，提交前取消须撤销预留。提交后有效 Usage 按实修正，未知保留预留。多次累计 Usage 取最后有效值。`sync.Once` 保证每次只结算和释放一次。
4. 在 `retry.go` 分类明确的可恢复连接、限流和服务错误。提交结果不明、已交付有效内容、余额或权限错误、用户取消时禁止自动重放。先释放许可再退避，重新申请额度时沿用原截止时间。摘要和降级各一次。
5. 扩展 [common/metrics](../GopherAI-v2/common/metrics)，区分逻辑调用和真实提交、排队、模型首段、用户首字、恢复次数、缓存、缺失用量、预算拒绝及取消原因。复用[网关专项验收](model-gateway-acceptance.md)，第六阶段复验跨层恢复。

## 第五阶段统一决策和工具协议

[runner.go](../GopherAI-v2/internal/agent/runtime/runner.go) 和 [loop.go](../GopherAI-v2/internal/agent/loop/loop.go) 共用快速路径和短答复用条件。对照基准为 b29b730。

- 将独立概念的判定、强制首查、是否可直接复用、长答转入最终生成的判断改为只依赖问题、上下文和结果完整性。清除仅针对流式的首轮提示和长度分支。保留合法短答复用，不为输出形式多发模型请求。
- 两个接口复用同一上下文、工具子集、选择方式、证据、恢复和退出规则。规划、决策、图片、摘要及降级用 `Generate`。需生成最终正文时才选择 `Generate` 或 `Stream`。已有完整答复在交付层一次返回或发出正文事件。进度与正文分别传递。
- [工具注册表](../GopherAI-v2/internal/agent/tool/registry.go) 维护唯一一份 `schema.ToolInfo`。统一系统、工具、资料、历史、规划、引用及最终回答规则。保留图文消息和角色，用户文本、历史原文与工具 JSON 不作模板执行。
- 工具结果使用项目类型。`CallID`、`TaskIDs`、`ToolName` 关联来源，`Status`、`Content`、`ErrorCode`、`Retryable` 描述结果，`Attempts`、`Duration` 记录执行，`Evidence`、`DocumentIDs`、`Degraded` 支持证据核验。业务层校验工具权限和实际参数。
- 收紧缓存写入条件。原来 `invocation.Execute` 后直接缓存结果的路径只保留成功和确定性未命中。先用 A22 检查临时错误能否再次调用，再由第六阶段迁移缓存所有权。

按 [A38 配对检查](agent-acceptance.md#普通与流式的配对检查)验证两种请求。协议检查沿用 F04～F06，禁止为统一流程额外发起复杂度分类调用。

## 第六阶段抽取统一工具执行器

[executor.go](../GopherAI-v2/internal/agent/executor/executor.go) 统一实施下列步骤，默认串行。

| 步骤 | 方法 | 职责 |
|---|---|---|
| 串行准备 | prepare | 校验注册、参数、账号、资料范围、历史边界和前置条件。按规范化参数与执行范围合并重复项，再分配逻辑额度 |
| 执行调用 | dispatch、execute、retryHistory | 检查剩余时间和取消状态，创建工具上下文，按类别处理错误。实际派发前原子扣减尝试额度 |
| 串行合并 | Run | 按原序合并成功和失败项，分配引用、记录资料依赖和耗尽状态、更新步骤和任务，返回与调用 ID 配对的结果 |

`executor.go` 负责串联上述步骤。Loop 保留模型决策、调度、退出和协议转换，删除旧的内联调用、计数、缓存、恢复和结果合并。每个原始 `tool_call_id` 均有结果，包括拒绝、未就绪、命中缓存及被合并的调用。上述情况不重复扣逻辑额度，合并后的真实任务只发一次。

### 失败恢复与缓存

| 失败位置 | 唯一恢复方 | 策略 |
|---|---|---|
| DeepSeek 临时连接、限流、可恢复 5xx | Gateway | 最多两次实际尝试，摘要和业务降级各一次。图片工具不得再重试已由模型层处理的故障 |
| 天气 HTTP 上游 | [MCP 服务端](../GopherAI-v2/common/mcp/server/server.go) | 最多两次，保留请求状态、可用等待信息及实际次数。客户端只重建明确失效的连接，发出后结果不明不盲目重放 |
| 文档检索、向量异常 | [RAG](../GopherAI-v2/internal/data/rag/hybrid.go) | 一次主检索，保留线上降级和严格评测的区别。降级未命中不可记为确定无结果 |
| 历史读取临时故障 | Executor | 仅 `storage.ErrTemporary` 等明确临时故障补试一次。图片缺失、越权、鉴权及余额错误直接结束对应调用 |
| 参数错误、证据不足 | Loop / Planner | 允许修正参数、换词、指定文件或相邻段落，使用原请求剩余额度。重复无效动作不算进展 |

结果缓存仅限当前执行。成功和同一有效快照下确定的未命中可复用，临时故障、权限拒绝与取消不写入。失败计数独立保留。同城可共享原始天气数据，每次仍要独立核对地点角色和来源。并发池在应用装配处创建、关闭，评测环境单独实例化。

## 第七阶段独立工具并行

1. 同一执行器通过固定上限的 Go 工作协程、可取消的信号量和等待机制运行独立只读任务。默认串行。先接入多城市天气、独立历史查询及不同图片描述。查询得到城市或图片编号后才可执行依赖动作。
2. 在 [MCP 客户端](../GopherAI-v2/internal/integration/mcp) 增加连接池。启动时创建，结束时归还，明确失效时重建，等待可取消。由 `internal/app` 随应用统一关闭，评测单独创建。
3. 每项只写独立结果槽。历史查询返回资料编号，移除 [agent.go](../GopherAI-v2/internal/application/chat/agent.go) 中并发追加共享切片的路径。图片描述按图片编号合并，保存前由服务层复核归属和版本，再串行写入。
4. 单项业务失败保留其他结果。父请求取消或整体无法继续才停止全批。进度可按发生顺序上报，最终回填按原调用顺序。禁止工作协程直接写共享消息、引用、步骤或 SSE。
5. 通过 A03 的等耗时三任务检查、部分失败、停止、乱序、重复调用、图片预算及竞态检查后再启用通用并行。性能口径见[工具耗时](agent-evaluation.md#性能与恢复检查)。

## 第八阶段文档并行和引用隔离

- 优先用 `coverage` 一次检索多份资料。逐文件核对目标，只对独立缺失字段并行补查。通用并行与文档并行均开启时才并行读取文档。
- 隔离 [Search](../GopherAI-v2/internal/tools/document/search.go) 的快照、清单、已见段落和计数，以及 [TurnReader](../GopherAI-v2/internal/application/document/retrieval.go) 的 `metadata`、`short`。主协程准备只读快照，工作协程只返回候选段落和文件依赖。
- 主协程按原调用顺序去重并登记 D 编号、文件名、行号、原文和天气地点来源。例如第二份资料先返回，第一份的首条有效证据仍先编号。压缩、保存和刷新后引用可追溯。
- 并发上传、删除、索引变更时沿用本轮范围、有效代次、权限及清理规则。下一轮跳过已删除资料，保留历史已存摘录。验证线上降级和严格模式，复跑固定检索题集。

## 第九阶段自主规划和任务状态机

在 `internal/agent/planner` 分离计划解析、校验、依赖排序和重新规划。在 `internal/agent/task` 保存任务类型、状态、证据和进度。`submit_plan` 是原有决策轮的内部动作，五个业务工具保持不变。

**已知城市**。比较杭州和上海两场活动的报名费用，同时查两城天气。四项任务独立，费用缺失不会阻塞天气。

```json
{
  "goal": "比较杭州和上海报名费用并查询天气",
  "tasks": [
    {"id":"T1","name":"杭州费用","tool":"search_document","requiredFacts":["杭州|报名费用"]},
    {"id":"T2","name":"上海费用","tool":"search_document","requiredFacts":["上海|报名费用"]},
    {"id":"T3","name":"杭州天气","tool":"get_weather","requiredFacts":["杭州"]},
    {"id":"T4","name":"上海天气","tool":"get_weather","requiredFacts":["上海"]}
  ]
}
```

**未知城市**。根据两份活动通知分别查举办城市的天气。只核实第一份时，只能派发 T3。实际调用携带对应原文的 sourceRef。

```json
{
  "goal": "根据两份通知查举办城市天气",
  "tasks": [
    {"id":"T1","name":"第一份通知的城市","tool":"search_document","requiredFacts":["#1|举办城市"]},
    {"id":"T2","name":"第二份通知的城市","tool":"search_document","requiredFacts":["#2|举办城市"]},
    {"id":"T3","name":"第一处天气","tool":"get_weather","requiredFacts":["天气"],"dependsOn":["T1"],"inputFrom":{"city":"T1.city"}},
    {"id":"T4","name":"第二处天气","tool":"get_weather","requiredFacts":["天气"],"dependsOn":["T2"],"inputFrom":{"city":"T2.city"}}
  ]
}
```

查询单场时优先核对字段所在句和同摘录的主体声明，再看章节。多主体文件名不能补足缺失主体。即使使用文件序号，仍须核对明确指定的场次。对天气问题分别提取肯定和排除条件，地点引用要能区分举办地、出发地和主备班车。已知城市可以独立查询，不能用其他城市的引用改写目标。

Loop 在并行批次结束后收集本轮有效引用。按任务编号、主体、文件序号与标准字段保存结论，重规划时复查依赖及原引用。只有所有必需字段均为 confirmed 时，资料任务才完成。missing、withdrawn 和 conflict 分别表示依据缺失、已撤销和冲突。仅有部分字段已确认时仍保留其值及来源。

Runtime 读取同一份证据副本。简单结构化问题由 Go 整理，开放问题和多工具问题通过现有预算内的简短字段提示交给模型。不会为核对回答追加模型请求。

多轮或同批费用有多个金额时，先核对主体和明确变更。当前价格冲突时保留未完成状态。取消免费且新金额未定时，开场时间仍可独立完成。任务提示只列已证实的局部字段或缺项。部分简单的单场缺项和调价问题由 Go 根据已授权引用直接整理，普通和流式共用该逻辑，流式可一次发送完整正文。混合和开放问题继续由模型生成。

报名费、报名费用和活动报名费共用费用校验。免费报名和 0 元有效，交通费、住宿费、空值与待定不算报名费。主体用明确名称或文件序号，避免用活动、通知等泛称。

不同对象的同类字段需要不同主体，地点和举办地点按活动地点校验。未知名称使用 `#1|举办城市`、`#2|举办城市`，序号取发送时的资料顺序。文档 ID 是存储标识，D1 是引用编号。一次检索可以为多个任务提供证据，前置任务必须完成，天气使用的城市和引用还要匹配其地点字段。不同字段可按无主体任务从全范围检索。明确给出城市时天气独立查询。

若用户还要求时间和费用，须另外保留这些目标。费用缺失时仍能完成有城市依据的天气查询。

- **入口**。保留独立概念快速路径和单项强制查资料。复杂问题在原有决策中开放内部动作 `submit_plan`，在首次业务派发前提交计划。普通问题不新增复杂度判断请求。任务模式升级只扩展上限，已用轮次、Token、时间和工具次数不归零。
- **协议**。模型提交 `goal` 和 `tasks[]`，任务包含 `id`、`name`、`tool`、`requiredFacts`、`dependsOn`，参数来源可用白名单字段 `inputFrom`。业务调用可关联 `taskIds`。规划动作占模型轮次，不占五个业务工具额度。先验计划再派发依赖调用，未就绪也要回填原因。
- **校验**。检查 JSON、任务上限、唯一编号、依赖存在性，用拓扑排序拒绝环和自依赖。校验工具与来源在当前作用域内，禁止执行任意表达式。模型不得声明完成、伪造证据或用重规划删除用户要求。无效计划有限修正，仍无效时用剩余预算退回普通循环。
- **状态**。由 Go 维护 `pending → ready → running → completed`。临时恢复进入 `retrying`，恢复后再运行。前置事实不足进入 `blocked`，条件补齐后可继续。不可恢复为 `failed`，用户停止将未完成项置为 `canceled`。重新规划保留有效结果，变更依赖后核验下游。

无效或重复计划不增加已完成数。若文档缺字段、工具持续失败、参数无效或新证据改变前提，允许在原预算内调整。普通上限升级为规划上限时最多 8 项任务、8 轮决策和 2 次重新规划，保持历史工具额度 3。规划决策输出上限为 2,048 Token。

## 第十阶段证据检查与退出控制

- **证据**。文档关联本轮真实摘录和字段，天气核对城市、任务角色、观测与来源，历史和图片核对允许读取的记录。一次跨文件检索可覆盖多个任务。`no_match` 即使在页面上显示为成功步骤也不能证明任务完成。开放语义仍需评测，引用存在只证明来源可定位。
- **退出**。新证据、新事实、任务完成或解除阻塞才算有效进展。连续两轮无进展、目标全部解决、剩余任务均阻塞、无可用动作或进入时间和预算预留区时结束工具阶段。保留可回答部分，列出缺失项。取消直接走停止流程。例如两份通知中仅一份有地点时，先补查另一份。仍缺失则只查已证实城市，时间对比仍可完成。
- **复核**。完整运行[固定 30 题](agent-evaluation.md)，逐项复核 AG-11 开场时间、AG-15 变更地点和天气、AG-17 框架与费用、AG-18 历史原话和地铁、AG-19 数据库决定和天气、AG-26 单城失败后恢复。不得用放宽断言或针对题号的业务分支替代通用修复。

## 第十一阶段的页面和数据契约

沿用 [HTTP 路由](../GopherAI-v2/internal/transport/httpapi/router.go)。相对 `/api/v1/AI/chat` 使用 `POST /auto`、`POST /auto/stream`、`GET /requests/:id` 和 `POST /requests/:id/stop`。普通回复轮询同一任务快照，流式通过 SSE 单写入路径发送。`start` 后可发 `plan`、`task_update`、`retry`、`progress`、`step`，只有最终回答通过 `delta` 输出。终态沿用 `done`、`stopped`、`error`。成功提交后才能发 `done`。

1. [Generation](../GopherAI-v2/internal/application/chat/generation.go) 从单个进度扩展为整体进度和活跃任务集合。按账号、requestId、executionId 管理，增加 taskId、planVersion 和单执行递增 sequence。React 的 [流解析](../GopherAI-v2/react-frontend/src/features/chat/api/readChatStream.ts)、[发送及恢复](../GopherAI-v2/react-frontend/src/features/chat/hooks/useChatSend.ts) 与历史合并共享规则。拒绝旧执行、过期序号、终态后的运行事件。仅展示业务步骤，保留简单问题体验。
2. 在 [ChatTurn](../GopherAI-v2/model/chat_turn.go) 新增可空 `task_plan`（MEDIUMTEXT）和 `execution_metrics`（TEXT），都用带 schemaVersion、executionId 的 JSON。前者保存任务、状态、可见证据和耗时，后者保存模型与工具逻辑次数、尝试、重试、排队、首字、用量、压缩、重规划、完成数和停止原因。限制大小，不存内部推理、密钥、原始请求或完整工具响应。
3. 运行中只存内存。扩展 [终态保存](../GopherAI-v2/internal/application/chat/finalize.go)、[事务字段选择](../GopherAI-v2/internal/data/mysql/turn.go)、[历史投影](../GopherAI-v2/internal/data/mysql/history.go) 和 [结果查询](../GopherAI-v2/internal/application/chat/result.go)。成功、失败和停止分别在对应事务写入，保留 processing 和执行编号条件。部分回答可标记问答 completed、计划 partial。停止保留原有正文及引用规则。
4. 旧记录无计划时正常展示。重试在同一事务内更新执行编号并清空旧计划和统计，沿用原记忆快照与当前可用资料边界。断线只能查已保存或仍在内存的状态。单实例重启沿用 [中断标记](../GopherAI-v2/common/mysql/mysql.go)，计划可空，不自动续跑。同步页面意图、停止及恢复流程卡。

### 页面与存储交付

简单问题不显示任务面板。复杂问题在 [TaskPanel](../GopherAI-v2/react-frontend/src/features/chat/components/TaskPanel.tsx) 和 [MessageList](../GopherAI-v2/react-frontend/src/features/chat/components/MessageList.tsx) 展示可折叠清单，显示完成数、正在执行、恢复中和缺失项。保留停止按钮。结束后可展开业务结果与来源，隐藏内部推理和原始工具响应。

[useChatHistory](../GopherAI-v2/react-frontend/src/features/chat/hooks/useChatHistory.ts) 读取历史快照，[chatMessages](../GopherAI-v2/react-frontend/src/features/chat/utils/chatMessages.ts) 与发送及恢复路径使用同一套标识、顺序和去重规则。停止与完成竞争时核对数据库、结果查询、SSE 和刷新后的历史一致。先兼容空字段和旧数据，再接端到端事件。

问答已交付有效的部分答案时，计划快照可以如下。`executionId` 必须与本次问答一致，`execution_metrics` 同样附带版本和执行编号。

```json
{
  "schemaVersion": 1,
  "executionId": "execution-id",
  "planVersion": 1,
  "status": "partial",
  "tasks": [
    {"id":"T1","name":"查询活动地点","status":"completed","sourceIds":["D1"]},
    {"id":"T2","name":"查询天气","status":"failed","attempts":2}
  ]
}
```

## 第十二阶段综合验收与稳定版发布

基于 v2.1.0 审查全部变更，新增 PL01～06 真实规划验证，按问题复测。既有工程、检索和性能结果按原条件引用。见[最终验收](agent-acceptance.md#v220-最终验收范围)。保留回退流程，本轮未演练。

## 配置与回退

[配置示例](../GopherAI-v2/config/config.example.toml) 列出稳定版默认配置。未更改本机配置。天气 MCP 独立读取 GOPHERAI_TOOL_RETRY=1，启用或撤回时与应用工具重试同步调整。

```toml
[agent]
budgetEnabled = true
planningEnabled = false
parallelEnabled = false
documentParallelEnabled = false
toolRetryEnabled = false
maxRounds = 5
maxExecutions = 3
maxHistoryExecutions = 3
maxCallsPerRound = 4
requestTimeoutSeconds = 120
finalReserveSeconds = 20

[agent.budget]
contextTokens = 32000
outputReserve = 3500
safetyReserve = 1500
normalInputTokens = 96000
normalOutputTokens = 12000
longOutputTokens = 6000
summaryOutputTokens = 3500
plannedInputTokens = 160000
plannedOutputTokens = 20000

[agent.model]
retryEnabled = false
maxAttempts = 2
maxConcurrency = 6
imageConcurrency = 2
summaryConcurrency = 1
retryBaseDelayMs = 200
retryMaxDelayMs = 2000
retryJitter = 0.2

[agent.executor]
requestConcurrency = 3
globalConcurrency = 12
weatherPoolSize = 3
documentConcurrency = 2
maxNormalAttempts = 12
maxPlannedAttempts = 22

[agent.planner]
maxTasks = 8
maxRounds = 8
maxExecutions = 8
maxReplans = 2
maxNoProgressRounds = 2
```

启动校验并发数、时间和额度，保证最终回答与安全余量有容纳空间。新增策略在开发期初始关闭。对应阶段通过后开启并核验，发布前记录正式启用值，在该配置下跑完整回归。

逻辑额度按去重后的业务调用计算，自动补试只增加实际尝试。普通和规划任务的执行器尝试上限分别为 12 和 22，每次派发前原子扣减。工具恢复开关由应用与天气服务按同一配置发布，关闭时各层只尝试一次。模型重试单独由 `agent.model.retryEnabled` 控制。模型、工具、天气上游和 Embedding 分层计量。120 秒覆盖整次请求，默认预留最后 20 秒，停止决策、排队、补试和新增工具，按顺序合并已有证据，给最终回答和落库留时间。

### 功能级回退

按故障范围关闭对应功能，重启相关服务并复验 A39。回退后仍使用同一套业务实现。

| 故障 | 设为 `false` 的开关 | 核验 |
|---|---|---|
| 规划或依赖错误 | `agent.planningEnabled` | 普通 Loop 可用，仍能查资料后查询天气 |
| 文档读取或引用异常 | `agent.documentParallelEnabled` | 文档恢复串行，来源不串用 |
| 通用并发异常 | `agent.parallelEnabled` | 所有工具串行，文档开关不能绕过限制 |
| 工具重复恢复 | `agent.toolRetryEnabled` | 应用和天气服务同步关闭补试 |
| 模型重复提交 | `agent.model.retryEnabled` | 一次逻辑模型调用只提交一次，独立降级另计 |
| 预算策略异常 | `agent.budgetEnabled` | 关闭新增检查，保留原有历史及安全边界 |

### 整体回退

暂停接单并排空或停止在途问答，保留 MySQL、图片目录、索引与新增可空列。按[部署与回退说明](implementation-plan.md)恢复 `v2.1.0` 后端、React、天气 MCP 和兼容配置。复核登录、历史、普通与流式回答、文档、图片、引用和停止，再恢复接单。再次升级时拒绝展示执行编号不匹配的快照。
