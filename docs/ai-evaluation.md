# AI 回答质量验收

2026-12-24 v2.3.0 采用原题与原判据。默认规划关闭、关键词检索、独立测试库、真实 DeepSeek 和固定天气，最终同轮 24/24 加 24/24，引用专项 3/3。早期批次存在工具选择或来源检查波动，详见[复测记录](agent-consistency-acceptance.md#运行记录)。规划开启的真实天气与多场次验证另列。离线 40 题 Recall@5 为 1.000，Precision@5 为 0.282，MRR 为 1.000，NDCG@5 为 0.995，无答案 6/6。

2026-12-15 更新，核对 v2.0.0 资料判断和技术概念，固定发布证据。真实 DeepSeek、独立 MySQL、固定天气 MCP。原题 24/24，新增题 24/24，事实组 78/78，预期来源文件 33/33，工具检查 48/48，引用证据专项 3/3。[脱敏回答](ai-review-48.json)与[专项样本](release-checks.json)保留题目、实际输出和引用。自动检查衡量已标注事实与来源，不能替代语义判断。独立人工评分不在本次范围。

2026-12-18 更新，新增[混合检索 100 题关键词基线](rag-evaluation.md)。原 40 题范围和评分保持不变。

## 发布专项

| 编号 | 操作及预期 | 实测 |
| --- | --- | --- |
| AQ01 | DOC-06 连续三次，旧版信息不能推断冲突或用作当前值。对照 DOC-09、DOC-10。 | 3/3 均列出杭州、上海、旧版 12 月 20 日及当前日期无法确认。全量复测能区分两份不同通知，并识别 12 月 22 日的替代关系。 |
| AQ02 | Q25 连续三次，解释并发单元，不混同 P 和队列，不绝对化系统调用。 | 3/3，未调用工具，均以短段落解释定义与特点。长度是提示目标，并非硬截断。 |

原始错误原文回放和正确否定句通过。确定性检查只覆盖已知表述。可在下方模型命令中使用 `--suite all --case DOC-06` 或 `--suite all --case Q25`，每次指定新输出路径。失败案例与修复见[记录](resolved-issues.md#稳定版回答质量)。

## 运行

从 V2 启动目录执行，让命令从该目录读取模型配置。先准备一个独立 MySQL 数据库，名称必须以 gopherai_eval_ 开头，并给验收账号该库的表迁移及读写权限。每题创建临时身份和独立会话，资料和会话数据写入指定验收库，图片存入本轮临时目录。验收账号密码可以用 GOPHERAI_EVAL_DB_PASSWORD 环境变量提供。

~~~powershell
$evalArgs = @('--database', $env:GOPHERAI_EVAL_DB_NAME, '--db-host', $env:GOPHERAI_EVAL_DB_HOST, '--db-port', $env:GOPHERAI_EVAL_DB_PORT, '--db-user', $env:GOPHERAI_EVAL_DB_USER)
go run ./cmd/ai-eval @evalArgs --suite all --output ai-eval-baseline.json
go run ./cmd/ai-eval @evalArgs --suite all --case DOC-06 --output ai-eval-doc06.json
go run ./cmd/ai-eval @evalArgs --suite all --case Q25 --output ai-eval-q25.json
go run ./cmd/ai-eval @evalArgs --suite evidence --output ai-eval-evidence.json
~~~

all 包括原题与扩展题。original 单跑原 24 题，extended 单跑 Q25–Q48。chat、document、citation、weather、memory 和 image 仍按原套件筛选。省略输出路径时会将 JSON 写入标准输出。每份报告包含回答、工具、引用、评分明细和复核清单。按 HTTP 错误或生成失败退出的题目单独列入运行异常，计算事实和资料比例时使用实际取得回答的题目，并同时报告全量用例数。

长会话题预置 29 轮固定历史，再发送第 30 轮，确保待检索信息在早期。图片题使用生成的示例图，包含蓝色背景和两个黄色圆形。固定天气不访问真实天气服务。DeepSeek 生成会消耗实际额度，命令按需手动运行。

自动评分参考 [Promptfoo 的确定性断言](https://github.com/promptfoo/promptfoo/blob/main/site/docs/configuration/expected-outputs/index.md)。

## RAG 离线检索实测

当前结果见[同义词与多字段排序](#2026-12-15-同义匹配与多字段排序验收)。以下为优化前的对照基线。

2026-12-15 更新，建立扩展题集对照，定位口语问法漏召回。使用 Go 1.24.10 断网执行，直接调用 rag.Search。[40 题逐题报告](rag-baseline-40.json)可在 V2 目录用以下命令对比，输出文件需使用新路径。

```powershell
go run ./cmd/ai-eval --suite rag --baseline ../docs/rag-baseline-40.json --output rag-comparison.json
```

| 题集 | 有答案 | Recall@5 | Precision@5 | 实返精确率 | MRR | NDCG@5 | 无答案误召回 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 原 20 题 | 17 | 1.000 | 0.306 | 0.807 | 1.000 | 0.997 | 0/3 |
| 新增 20 题 | 17 | 0.765 | 0.212 | 0.765 | 0.765 | 0.755 | 0/3 |
| 全部 40 题 | 34 | 0.882 | 0.259 | 0.786 | 0.882 | 0.876 | 0/6 |

原题与 59bda6e 重新生成的基线指纹一致，20 题的返回段落、排名和分数均一致。完整题集平均搜索耗时 0.020 ms，仅代表合成资料。Go 构建、evaluation 与 internal/data/rag 包测试通过。Open Code Review 本地委托覆盖 1 个 Go 文件。基线指纹问题见[已解决问题](resolved-issues.md)。

本表为固定对照组。[同义匹配和排序复测](#2026-12-15-同义匹配与多字段排序验收)列出当前结果。

## RAG 离线检索

2026-12-13 更新，加入固定检索题、四项离线指标和基线对比。用例复用既有资料，并加入重复段落和技术词的固定资料。此命令直接调用 rag.Search，仅评估关键词检索返回的前五段。模型选词、工具补查和最终回答继续由原验收覆盖。

~~~powershell
go run ./cmd/ai-eval --suite rag-original --output rag-original.json
go run ./cmd/ai-eval --suite rag --output rag-baseline.json
go run ./cmd/ai-eval --suite rag --baseline rag-baseline.json --output rag-current.json
~~~

rag-original 保留原 20 题及其资料指纹。rag 合计 40 题，新增口语同义 4 题、相似文件干扰 4 题、多段综合 4 题、通知更新 3 题、无答案 3 题和长文定位 2 题。分别记录 Recall@5、Precision@5、实际返回精确率、MRR、NDCG@5 和无答案误召回率 noAnswerFalseRecallRate。只对相同题集和指纹使用 --baseline，核对原题逐题有无退化。

报告保留每题的排名、文档、行号、分数、耗时及待检查结果。基线对比先核对测试集指纹，再输出总分和变动用例的差值。指纹统一按 LF 计算，旧的 CRLF 指纹报告用相同版本的资料重新生成。耗时只包含 rag.Search 的运行时间，不包含读文件或给资料切段。运行此范围无需数据库、DeepSeek 或天气 MCP。

Recall@5、Precision@5 和 MRR 将 2 分和 3 分视为有效命中。Precision@5 固定除以 5，并另报按实返条数计算的精确率。MRR 使用首个有效段落排名的倒数。NDCG@5 使用 0 至 3 分完整标注，增益为 2 的评分次方减 1，再按排名折减并除以理想值。多份文件有等价原文时，标注为同一条证据并只记一次。四项指标按有答案题求平均。无答案题单列，零返回才算正确未命中。先记录基线，再确定正式达标要求。 [指标设计参考](https://github.com/tilt/data-science-wiki/blob/main/content/12-information-retrieval-and-search/precision-recall-map-mrr-ndcg.md)

首次运行共 20 题，其中 17 题有答案。Recall@5 为 1.000，Precision@5 为 0.306，按实返条数计算的精确率为 0.807，MRR 为 1.000，NDCG@5 为 0.997。3 道无答案题均正确返回零段。合成资料上单次运行的平均检索耗时约 0.021 毫秒。RAG-008 的相关性排序把出发地排在第五，前面夹了两个无关段落。这个小测试集只用于后续改动对照。

## 2026-12-15 同义匹配与多字段排序验收

为验证口语召回和排序，固定 40 题资料、标注、评分和返回上限，以 rag-baseline-40.json 逐题比较。断网运行 Go 构建、检索和评测包测试，再执行 rag-original 和 rag。核对以下结果。

- 原 20 题没有召回和首命中退化，RAG-008 的三个核心段落排在前三。
- RAG-021 至 024 命中标注原文。整体 Recall@5 目标至少 95%，六道无答案题误召回为零。
- 使用题集外表达核对同义匹配和非相关语境，检查同文件多字段排序、原文行号与重复段落处理。记录所有排名变化及六项指标。

两次复测均达到召回及无答案目标。最终[逐题报告](rag-result-40.json)与固定基线指纹一致，40 题仅下述 5 题返回结果变化。

| 范围 | Recall@5 | Precision@5 | 实返精确率 | MRR | NDCG@5 | 无答案误召回 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 原 20 题 | 1.000 | 0.306 | 0.807 | 1.000 | 1.000 | 0/3 |
| 新增 20 题 | 1.000 | 0.259 | 1.000 | 1.000 | 0.990 | 0/3 |
| 全部 40 题 | 1.000 | 0.282 | 0.903 | 1.000 | 0.995 | 0/6 |

RAG-008 前三依次为报名截止日期、举办地点、主班车出发地。第四和第五仍有无关段落。RAG-021 至 024 各返回一条正确原文，依次为杭州活动签到、杭州到达车站、杭州停车位置和杭州活动开场。其余 35 题返回段落和顺序不变。34 道有答案题平均计算质量指标，Precision@5 每题固定除以 5。合成资料平均检索耗时从 0.020 ms 到 0.024 ms，单次采样仅供参考。

Go 1.24.10 断网构建通过，evaluation、internal/data/rag 和 internal/tools/document 测试通过。Open Code Review 本地委托检查三个生产文件，题集外反例及修复见[已解决问题](resolved-issues.md)。本次只评估固定检索词，未评估模型改写、补查及最终回答。


## 混合问答评测

2026-12-18 更新，补充 V2.1 混合问答评测。默认 all 和 evidence 仍走关键词。使用专属空评测库与对应的独立 Qdrant 环境，库名和集合名均以 gopherai_eval_ 开头。按[配置](rag-index-maintenance.md)开启索引并设置 hybrid-ranked，给评测进程设置 GOPHERAI_EVAL_HYBRID=1，再执行本文的 all 和 evidence 命令。程序检查集合并启动后台任务，每次上传后最多等 45 秒，未就绪按运行异常处理。评测资料与问题会发送至百炼，使用后清理专属测试环境。不要让不同数据库共用集合。四组对照命令、指标和性能见[专项报告](rag-evaluation.md)。

## 混合检索修复后全量回归

2026-12-18 更新，验证 88b28cf 对普通流式、工具选择和引用的影响。独立 MySQL 与 Qdrant，真实 DeepSeek 和百炼、固定天气 MCP，启用 hybrid-ranked。依次运行 all 与 evidence，要求 48/48 和 3/3，另核对事实、引用、工具、运行异常、检索模式及降级。抽查 CHAT-03、跨文件日期和流式引用，异常先记录再复验。

### 2026-12-18 运行记录

Linux Go 1.24.10，隔离 MySQL 8.4 和 Qdrant 1.15.5。使用固定题库、百炼 Flash、DeepSeek Flash 和固定天气 MCP，设置 GOPHERAI_EVAL_HYBRID=1，按上文命令分别执行 all 和 evidence。下表每行均为独立在线调用。

| 轮次 | 完整题集 | 事实组 | 预期来源 | 工具 | 引用专项 |
|---|---:|---:|---:|---:|---:|
| 首轮 | 47/48 | 78/78 | 30/33 | 48/48 | 3/3 |
| 修复来源标记后 | 47/48 | 77/78 | 33/33 | 48/48 | 3/3 |
| 修正等价表述后 | 48/48 | 78/78 | 33/33 | 48/48 | 3/3 |

首轮 DOC-06 三份来源漏识别，修复后单题 1/1、来源 3/3。第二轮 CHAT-03 误判，补充一个等价表述后离线重放同一份报告为 48/48，未计作在线结果。最终在线回答用了原规则已认可的“更快”和“减少”。[问题和复验](resolved-issues.md#混合问答引用与评分复验)。

最终原题及扩展题各 24/24，两套运行异常均为零。专项事实组 7/7，预期文件 3/3，工具 3/3。完整题集及专项分别记录 34、3 次 hybrid-ranked 检索，未就绪与降级均为零。额外逐条比对正文引用编号集合、去重、文件行号及对应原文中的摘录，完整题集 24 份回答共 37 条，专项 2 份回答共 4 条，均匹配。预期文件数和引用条数口径不同。

- DOC-06 三份资料分别支持举办城市、出发城市和旧版报名截止日期，现行日期未作推断。Q35 分别引用原定日期和已生效的变更日期。
- EV01 分别引用松涛厅和云杉厅，提示地点冲突。EV02 流式分别引用松涛厅和 65 元，住宿信息缺失。EV03 未编造电话或附加来源。
- CHAT-03 三次首字为 189、344、634 ms，最后一次超过 517 ms。单个样本不能代替[性能对照](performance-acceptance.md)。本轮为自动评分和重点样例核查，未做全量独立人工评分。

Go 主模块构建及 citation、runtime、loop、evaluation、chat 五包竞态测试通过。Open Code Review 本地审查 total_files=3，reviewed_files=3，skipped_files=0，coverage_rate=100%。另行核对测试和文档。
