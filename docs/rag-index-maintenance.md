# Qdrant 本地运行与维护

2026-12-18 更新，切换为百炼 Flash 专用集合，保留已有集合。默认关键词模式且未开启索引任务时不连接向量库。命令从 GopherAI-v2 目录执行。

## 启动

使用 [Compose 配置](../GopherAI-v2/compose.rag.yaml) 固定官方镜像 v1.15.5 和摘要，官方 Go 客户端为 v1.15.2。使用默认端口前确认 6333、6334 空闲。

~~~sh
docker compose -p gopherai-rag -f compose.rag.yaml up -d
~~~

把[模板](../GopherAI-v2/config/config.example.toml)中的 [rag.qdrant] 小节补入本机 config/config.toml，保留已有设置。宿主机使用 127.0.0.1 和 gRPC 6334。同一 Compose 网络内使用 qdrant 和容器端口 6334。管理端口 6333 只用于本机核对。部署仅供可信本地环境，未配置认证或 TLS，不对外发布端口。

~~~sh
go run ./cmd/rag-init
curl --fail http://127.0.0.1:6333/collections/gopherai_document_sections_qwen_flash_v1
~~~

[初始化命令](../GopherAI-v2/cmd/rag-init/main.go)只读配置并访问 Qdrant，不连接模型或 MySQL。应显示 1024 维、Cosine，user_id、document_id、generation 为整数索引，index_version 为关键字索引。重复初始化补建缺失索引，结构冲突时停止。不要直接删除现有集合。新模型或维度应使用独立集合并验证后再切换。

## 百炼客户端

使用[模板](../GopherAI-v2/config/config.example.toml)的 [rag]、[rag.embedding] 和 [rag.qdrant] 配置。已存在的配置节就地更新，避免重复声明。保留 lexical 模式。索引版本为 qwen37-embedding-flash-v1，不能跨模型复用旧向量。初始化命令只需要 Qdrant 配置，运行它不会触发文档向量化。

[Go 客户端](../GopherAI-v2/internal/llm/bailian)从环境变量读取 DASHSCOPE_API_KEY 和 DASHSCOPE_WORKSPACE_ID。使用北京地域工作空间与对应凭据，不要写入配置文件。每次请求默认超时 700 ms，文档每批 16 条，问题单条请求。按 [DashScope 同步接口](https://help.aliyun.com/zh/model-studio/text-embedding-synchronous-api)区分 document 和 query。接入业务后，所选文本会发送到百炼。默认关闭后台索引，启用步骤见下文。

从 V2 目录运行离线检查。真实接口另设开关，仅发送两条合成文档和一个示例问题，按[模型价格](https://help.aliyun.com/zh/model-studio/qwen3-7-text-embedding-flash)计费。日志 embedding_usage 记录成功响应的 total_tokens，缺失时不折算为零。

~~~powershell
go test -count=1 -v ./internal/llm/bailian
$env:GOPHERAI_TEST_BAILIAN = '1'
try {
    go test -count=1 -v ./internal/llm/bailian -run '^TestLiveEmbedding$'
} finally {
    Remove-Item Env:GOPHERAI_TEST_BAILIAN
}
~~~

## 数据边界

[适配器](../GopherAI-v2/internal/data/qdrant)按账号、文档、段落位置、索引版本、代次生成稳定 UUID。写入和删除均等待完成确认。删除严格指定单个文档代次。检索的账号、索引版本和文档代次对由可信调用方提供。不得将模型或浏览器传入的编号直接当作授权范围。

Payload 仅保存编号、位置、版本、代次和内容指纹。查询结果只作为候选，接入问答时还需用可信段落快照核对指纹并读取原文。已有资料需显式补建。聊天检索仍使用关键词。

## 停止和恢复

~~~sh
docker compose -p gopherai-rag -f compose.rag.yaml down
~~~

保留 gopherai-rag_qdrant_data 卷。再次使用相同项目名启动，然后核对集合、索引和点数。不要对业务项目使用删除卷选项。

## 独立验收

在 PowerShell 中使用独立项目和端口。服务就绪后执行测试。测试会创建随机命名的集合，并仅清理本次创建的集合。测试主机变量未设置时，Go 会跳过集成用例。

~~~powershell
$env:QDRANT_HTTP_PORT = '16333'
$env:QDRANT_GRPC_PORT = '16334'
docker compose -p gopherai-rag-acc -f compose.rag.yaml up -d
$env:GOPHERAI_TEST_QDRANT_HOST = '127.0.0.1'
$env:GOPHERAI_TEST_QDRANT_PORT = '16334'
go test -v -count=1 ./internal/data/qdrant ./cmd/rag-init
docker compose -p gopherai-rag-acc -f compose.rag.yaml down
Remove-Item Env:QDRANT_HTTP_PORT, Env:QDRANT_GRPC_PORT, Env:GOPHERAI_TEST_QDRANT_HOST, Env:GOPHERAI_TEST_QDRANT_PORT
~~~

[验收记录](rag-evaluation.md#第二阶段-qdrant-接入验收)

## 异步索引与维护

2026-12-18 更新，提供后台索引、故障恢复和按账号维护步骤。所有命令从 GopherAI-v2 执行。

1. 先备份数据库。按模板设置 rag、rag.embedding 和 rag.qdrant。保留 mode 为 lexical。正常启动升级后的 Go 服务会迁移 document_vector_indexes、document_vector_jobs。维护命令本身不执行表迁移或问答恢复。
2. 启动 Qdrant 并执行 go run ./cmd/rag-init。核对新集合、维度和索引版本，确保服务进程可读取 DASHSCOPE_API_KEY 和 DASHSCOPE_WORKSPACE_ID。
3. 确认允许将新资料发送到百炼后，将 rag.index_enabled 设为 true 并重启 Go。每个进程一个后台执行器，上传成功只表示文档、段落和任务已在同一事务提交。每批最多 16 段，发送文件名、必要的章节和正文。检索仍可使用关键词。
4. 先只读检查，确认数据库、集合、账号和发送到云端的资料范围。只在明确的维护窗口执行写入命令。下方 PowerShell 的 $owner 需先赋为已确认的正整数账号编号。写操作只调度任务，需等待后台完成后再核对结果。

| 命令 | 作用 |
| --- | --- |
| go run ./cmd/rag-index --check | 只读查看有效资料、段落数、版本、代次、进度及状态 |
| go run ./cmd/rag-index --reconcile | 只读核对当前索引、段落编号、指纹及孤立代次 |
| go run ./cmd/rag-index --verify --user-id $owner | 只读核验，有缺失、未就绪或差异时退出码非零 |
| go run ./cmd/rag-index --apply --user-id $owner | 为有效但未建索引的资料入队，重复执行不重复建任务 |
| go run ./cmd/rag-index --retry-failed --user-id $owner | 修正配置或服务后，重置失败任务的次数和退避 |
| go run ./cmd/rag-index --reconcile --repair --user-id $owner | 补建缺失索引，重建校验失败的 ready 代次，为已确认的过期代次恢复清理任务 |

每次只选一个操作。只读检查可用 --user-id 收窄。核对期间有任务运行时，报告可能反映中间状态，应在任务结束后再次核验。issues 表示本轮发现的差异，不代表修复后剩余数量。

### 恢复与回退

- 租约 120 秒，每 30 秒续租。已过期或被替换的令牌不能提交。暂时故障依次等待 10 秒、30 秒、2 分钟、10 分钟、30 分钟。持久性向量格式和认证错误停止自动重试，排查后再手动重试。
- 删除立即撤销新请求的文档访问权限。清理只依赖账号、版本、文档与代次。历史引用保留原始摘录。每 15 分钟核对当前版本的孤立代次，已删除或被取代的代次可重新调度删除。没有对应 MySQL 记录或代次高于 MySQL 的异常仅报告，需查明库和集合归属，避免误删。
- 设置 index_enabled 为 false 并重启可暂停任务和新上传入队。暂停期间的删除仍写清理任务，恢复后继续执行。暂停期间新增的资料需按范围补建。切换模型前先完成旧版本清理，保留旧集合和原始数据以便复核。


## 混合查询

2026-12-18 更新。分开控制新文档索引与在线向量查询。

- 默认 mode = "lexical"。index_enabled 只控制异步索引工作。先按上文配置模型、数据库和 Qdrant，检查索引代次就绪。
- 需要试用时将 [rag] 下 mode 改为 "hybrid" 并重启 Go。检索词会发送给百炼，需配置与索引相同的百炼环境变量。index_enabled 为 false 时可查询已有就绪代次，后台任务暂停。没有就绪文档时不会发送检索词。
- 恢复 mode = "lexical" 后重启即可停用向量查询。原始 hybrid 保留未过滤近邻，供对照。vector 仅供专项评测。


2026-12-18 更新。需要启用规则重排与证据过滤时使用 mode = "hybrid-ranked" 并重启 Go，其他配置沿用 hybrid。该模式复用查询向量，对就绪的关键词独有候选最多补查一次 Qdrant，不新增百炼请求。证据不足可返回空结果，可能漏掉口语改写。详见[验收记录](rag-evaluation.md#第七阶段-规则重排和证据过滤)。

## 聊天页查看与重建索引

2026-12-18 更新，补充文档库进度和失败恢复方法。

打开聊天页的资料面板可查看段落完成数。存在活动任务时约每 3 秒刷新，关闭面板或任务结束即停止。上传、列表和详情返回 status、indexedSections、totalSections 和 canRetry。默认关闭索引且使用关键词模式时显示仅关键词检索。没有索引记录的历史文档不会因打开面板而上传。索引就绪不改变检索模式，index_enabled 控制后台工作进程，混合模式下工作进程未开启时待处理任务显示暂停。

失败且允许重试时点击重建。POST /api/v1/file/documents/:id/reindex 仅重新排入当前账号有效文档的失败任务，保留已完成批次。202 表示已受理，409 表示当前状态不允许重建，404 表示编号无效或文档不可访问。
