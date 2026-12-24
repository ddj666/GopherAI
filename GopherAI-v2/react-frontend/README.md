# GopherAI React

2026-12-24 更新，补充 v2.3.0 稳定版的验证入口。运行 `node --test tests/taskGraph.test.mts` 核对依赖图、快照兼容和重试排序。浏览器场景与环境见[前端专项](../../docs/design/frontend-v23-acceptance.md)。

使用 .node-version 指定的 Node.js。执行 `npm ci`、`npm run dev`，打开 http://localhost:5173/login 。开发代理依赖 9090 端口的 Go 服务。提交前执行 `npm run lint` 和 `npm run build`。

src/app 管理路由，src/pages 组装页面，src/features/chat 管理会话、历史、发送与恢复，src/shared/api 处理请求和凭证。

[环境和页面流程](../../docs/implementation-plan.md) · [综合验收](../../docs/acceptance.md) · [项目首页](../../README.md)
