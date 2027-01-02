# 部署指南

[项目首页](../README.md) · [系统架构](architecture.md)

## 环境与目录

建议先在隔离环境运行。准备 Linux、Go 1.24.10、C 编译器、Node.js 24.15.0、npm 和 MySQL 8+。
Windows 可使用 WSL 运行后端。以下命令默认从 [GopherAI-v2](../GopherAI-v2) 目录执行。

```bash
export CGO_ENABLED=1
go version
node --version
cp -n config/config.example.toml config/config.toml
```

Go 从工作目录读取配置。使用服务管理器时也要设置这个工作目录。
模板见 [config.example.toml](../GopherAI-v2/config/config.example.toml)。

## 数据库和账号

### 建库与授权

管理员先建库，并通过数据库管理工具创建专用应用用户。以下示例假定应用从本机连接，按实际用户名和连接来源调整授权对象。

```sql
CREATE DATABASE IF NOT EXISTS GopherAI CHARACTER SET utf8mb4;
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES
ON GopherAI.* TO 'gopherai_app'@'localhost';
```

将连接信息填入 `[mysqlConfig]`，按后端实际使用的地址和端口验证登录。
首次启动主服务会建表。已有数据库先备份，在副本上验证自动迁移。

### 配置与首次启动

1. 为 `[jwtConfig].key` 设置独立随机密钥，建议至少 32 字节。`expire_duration` 以小时计。
2. 如果不接收外部消息，将 `[rabbitmqConfig]` 中的 `enabled` 设为 `false`。
3. 在后端进程环境中提供 `DEEPSEEK_API_KEY`。环境变量优先于 `[deepSeekConfig].apiKey`。未提供时无法生成模型回答。
4. 初次体验保留 `rag.mode = "lexical"` 和 `rag.index_enabled = false`。
5. 执行 `go run .`，确认数据库已建表并监听默认地址 `127.0.0.1:9090`。

### 首次登录

目前只提供登录。沿用上游的 MD5 口令摘要机制，仅建议隔离环境使用，不要复用真实口令或直接开放公网。
先启动后端完成建表。以下两种方法任选一种。使用 MySQL 客户端，先用 `mysql_config_editor` 配好有建号权限的 `local-admin` 管理员登录路径。
执行 `mysql --login-path=local-admin --database=GopherAI -e "SELECT @@hostname, @@port, DATABASE(); SHOW CREATE TABLE users;"` 核对实例、库名和用户名唯一索引。若使用其他库名，请同步替换示例中的 `GopherAI`。直接插入遇到重名会失败，不会覆盖已有账号。

登录页要求口令至少 6 个 UTF-16 代码单元。常用汉字通常占 1 个，补充平面字符占 2 个。两种示例都先检查长度，再按原始口令的 UTF-8 字节计算摘要。

#### Linux（Bash）

若尚未配置登录路径，先用 `mysql_config_editor set --login-path=local-admin --host=127.0.0.1 --port=3306 --user=管理员用户名 --password`，按实际连接替换参数，按提示输入数据库口令，再完成上面的核对。

在 UTF-8 终端执行整个代码块。需要 GNU Coreutils、`iconv` 和可用的 `C.UTF-8` 环境。口令输入不回显。

```bash
(
  set +x
  set -eo pipefail
  export LC_ALL=C.UTF-8
  unset secret
  IFS= read -r -p '本地显示账号（1 至 50 字符）: ' name
  [[ -n ${name//[[:space:]]/} && ${#name} -le 50 ]] || { echo '账号长度无效' >&2; exit 1; }
  IFS= read -rs -p '独立演示口令: ' secret
  printf '\n' >&2
  bytes=$(printf '%s' "$secret" | iconv -f UTF-8 -t UTF-16LE | wc -c)
  (( bytes >= 12 )) || { echo '口令不足 6 个 UTF-16 代码单元' >&2; exit 1; }
  encoded=$(printf '%s' "$name" | base64 -w 0)
  hash=$(printf '%s' "$secret" | md5sum)
  unset secret
  mysql --login-path=local-admin --database=GopherAI --default-character-set=utf8mb4 <<SQL
INSERT INTO users (username, password, created_at, updated_at)
VALUES (CONVERT(FROM_BASE64('$encoded') USING utf8mb4), '${hash%% *}', NOW(), NOW());
SQL
)
```

#### Windows（PowerShell）

上面的 Bash 示例在 UTF-8 环境中按字符计数。下面的 PowerShell 示例用 `$name.Length` 检查用户名，最多允许 50 个 UTF-16 代码单元。49 个常用汉字加 1 个补充平面字符共计 51 个单元，会被该示例拒绝。

```powershell
$name = Read-Host '本地显示账号（1 至 50 个 UTF-16 代码单元）'
if (!$name.Trim() -or $name.Length -gt 50) { throw '账号长度无效' }
$secret = Read-Host '独立演示口令' -AsSecureString
if ($secret.Length -lt 6) { throw '口令不足 6 个 UTF-16 代码单元' }
$encoded = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($name))
$bytes = [Text.Encoding]::UTF8.GetBytes([Net.NetworkCredential]::new('', $secret).Password)
$hash = [BitConverter]::ToString([Security.Cryptography.MD5]::Create().ComputeHash($bytes)).Replace('-','').ToLowerInvariant()
[Array]::Clear($bytes,0,$bytes.Length)
"INSERT INTO users(username,password,created_at,updated_at) VALUES (FROM_BASE64('$encoded'),'$hash',NOW(),NOW());" | mysql.exe --login-path=local-admin --database=GopherAI
Remove-Variable name,secret,encoded,bytes,hash
```

插入成功后，按下节启动前端，在 `/login` 输入刚才的账号和原始口令登录。不要将账号、密钥、日志或配置提交到源码仓库。

## 前端与代理

```bash
cd react-frontend
npm ci
npm run dev
```

默认打开 [登录页](http://localhost:5173/login)。Vite 启用了 `strictPort: true`，5173 被占用时启动会失败，不会自动换端口。
可释放 5173 后重试，或在 `GopherAI-v2/react-frontend` 目录执行 `npm run dev -- --port 5174`，访问 [5174 登录页](http://localhost:5174/login)。
[开发代理](../GopherAI-v2/react-frontend/vite.config.ts)把 `/api` 前缀改写成 `/api/v1`。
部署静态站点时要配置同样的反向代理，保留鉴权请求头，关闭 SSE 响应缓冲，设置足够长的读取超时。
前端路由需要回退到 `index.html`，API 路径单独处理。

## 可选服务

### 天气 MCP

在另一个终端运行独立 Go 模块。

```bash
cd common/mcp
go run . -mode server -http-addr 127.0.0.1:8081
```

后端默认访问 `http://localhost:8081/mcp`。分开部署时用 `MCP_WEATHER_URL` 指向后端可访问的 MCP 地址。
天气查询会访问外部天气服务。仅启动 MCP 不需要提交天气查询。

### RabbitMQ

外部消息消费使用 `[rabbitmqConfig]` 的主机、端口、用户、密码和虚拟主机。
模板启用消费，`required = false` 允许首次连接失败时继续启动。
不需要队列时显式关闭 `enabled`。需要时为消费者配置独立凭据和对应虚拟主机权限。

### Qdrant 与混合检索

[Compose 文件](../GopherAI-v2/compose.rag.yaml)只负责 Qdrant，默认将 6333 和 6334 绑定到回环地址。
开启索引会把资料分段发往百炼，混合查询还会发送检索词。确认有授权并了解费用后再启用。

1. 先让主服务建好表。为服务和相关维护进程设置 `DASHSCOPE_API_KEY` 与 `DASHSCOPE_WORKSPACE_ID`。
2. 当前适配器固定使用北京地域端点（`cn-beijing.maas.aliyuncs.com`）。`[rag.embedding]` 必须使用 `provider = "bailian"`、`model = "qwen3.7-text-embedding-flash"`、`dimension = 1024`，`batch_size` 允许 1 至 20，模板为 16。`[rag.qdrant]` 的 `index_version` 必须为 `"qwen37-embedding-flash-v1"`。核对集合和 gRPC 地址，不能仅改配置切换模型或地域。
3. 启动 Qdrant，初始化集合并检查资料状态。

```bash
docker compose -f compose.rag.yaml up -d qdrant
go run ./cmd/rag-init
go run ./cmd/rag-index --check
```

4. 把 `index_enabled` 改为 `true` 并重启后端。需要补建存量资料时执行 `go run ./cmd/rag-index --apply --user-id <账号数字ID>`，写入必须限定账号。补建和验证命令中的 `<账号数字ID>` 均需连同尖括号替换为同一账号的正整数 ID。
5. 任务完成后，用 `go run ./cmd/rag-index --verify --user-id <账号数字ID>` 验证该账号。`go run ./cmd/rag-index --verify` 检查全库，其他账号的未完成任务也可能导致验证失败。确认所需范围就绪后，把 `mode` 改为 `hybrid` 或 `hybrid-ranked` 并重启。
6. 要停止向量化，切回 `lexical`，同时关闭 `index_enabled` 并重启。保留原索引以便回退。

## 图片与持久化

默认图片目录为工作目录下的 `uploads/chat-images`，可通过 `CHAT_IMAGE_DIR` 指定持久化目录。
确保运行用户可以读写。容器重建和多实例切换时要保留相同内容，数据库备份不能替代图片文件。
Qdrant 使用独立数据卷，备份时一并记录索引版本。

## 构建与升级

```bash
export CGO_ENABLED=1
go build -mod=readonly -o gopherai .
(cd common/mcp && go build -mod=readonly -o weather-mcp .)
(cd react-frontend && npm ci && npm run lint && npm run build)
```

部署前端 `react-frontend/dist`，配套更新 Go 和 MCP。不要把本地配置打包进静态资源。

- 从旧版升级前，停止新请求，等待在途执行完成或安全取消。备份 MySQL、配置、图片和向量数据。
- 逐项比对配置模板，在隔离副本验证建表、登录、消息历史、普通和流式回答、停止和恢复。不要让不兼容实例同时写入同一库。
- 旧记忆编号可先执行 `go run ./cmd/memory-migrate --check`。确认需要修复且已有备份后，在排空的维护窗口执行 `--apply`，再用 `--verify` 复核。写入操作会修改记忆数据。
- 回退时先确认旧程序与当前表结构兼容。必要时恢复匹配备份，并配套还原前后端、配置和图片卷。

### 仅跨级升级时检查旧版无租约问答

新库和从 v2.4.6 正常升级的库默认跳过本节。v2.3.1 的 `chat_turns` 尚无租约字段，v2.3.2 开始引入。常规后台只接管到期租约。

升级前先只读核对 `SELECT @@hostname, @@port, DATABASE();`、`SHOW CREATE TABLE chat_turns;` 和 `SHOW CREATE TABLE sessions;`。任何目标库写入前，必须取得明确授权、验证备份可恢复，在维护窗口停写、排空并停止所有相关实例。

- 若缺少 `lease_until`、`lease_token` 或下列查询所需的其他字段，不要直接运行查询。先在隔离副本验证结构迁移、数据回填和旧问答处理步骤。按验证过的方案在维护窗口完成目标库常规迁移，重新核对表结构。
- 字段齐全后，只读检查未删除会话中仍处于处理状态的无租约记录。

```sql
SELECT t.session_id, t.request_id, t.execution_id
FROM chat_turns AS t
JOIN sessions AS s ON s.id = t.session_id AND s.user_name = t.user_name
WHERE s.deleted_at IS NULL AND t.status = 'processing'
  AND t.lease_until IS NULL AND COALESCE(t.lease_token, '') = '';
```

无匹配记录时跳过恢复。仅在确认匹配记录来自租约引入前且确需恢复时，在上述维护窗口再次核对配置所指实例和库名，从 `GopherAI-v2` 目录执行 `go run . recover-legacy-turns`。命令会先执行常规表结构迁移和数据回填，再分批写入旧问答的终态。

检查退出状态及各批 `legacy turns recovered` 计数，重跑上述查询应为零。按原请求编号复核状态，有停止请求的应为 `stopped`，其余为 `failed`。如有错误或残留，保持停写并排查后再恢复服务。

## 常见问题

| 现象 | 先检查 |
| --- | --- |
| 启动找不到配置 | 工作目录和 `config/config.toml` 是否正确 |
| 建表失败 | 库名大小写、MySQL 版本和应用账号权限 |
| 登录失败 | 核对建表、账号及 JWT 密钥。口令不足 6 个 UTF-16 代码单元时，登录页会阻止提交 |
| 页面能打开但请求失败 | 代理前缀、后端监听地址与跨容器网络 |
| 流式回答一次性出现 | 代理是否缓冲 SSE 或提前超时 |
| 天气不可用 | MCP 进程、地址及外部网络 |
| 混合检索无结果 | 资料授权、集合版本、维度、任务状态与服务凭据 |
