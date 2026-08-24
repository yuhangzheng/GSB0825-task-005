# Webhook delivery 历史查询与可审计重放 API

在当前 Gitea 仓库中为仓库级 webhook 增加 delivery 历史查询、单条详情和可审计重放 API。

## 接口

- `GET /api/v1/repos/{owner}/{repo}/hooks/{id}/deliveries`
- `GET /api/v1/repos/{owner}/{repo}/hooks/{id}/deliveries/{delivery_id}`
- `POST /api/v1/repos/{owner}/{repo}/hooks/{id}/deliveries/{delivery_id}/attempts`

列表接口沿用现有 `page`、`limit` 分页约定，并支持 `status=pending|success|failure` 与 `event=<event-type>` 组合筛选；返回总数和分页 Link header。非法 status 返回 422。单条 delivery 必须同时属于 URL 中的 repository 和 hook，否则返回 404。

重放只允许以该 hook 下已经完成的 delivery 为来源。它必须创建并入队一个全新的待投递任务，复用来源事件、payload 和 payload version，不修改来源记录；响应为 202，并返回新 delivery。新记录需要永久保存来源 delivery ID 和发起重放的用户 ID，使后续查询可以审计。跨 hook delivery、未完成 delivery 和不存在的 delivery 都返回 404，且不得创建任务。

## 约束

1. 保持 `models/webhook` → `services/webhook` → `routers/api/v1/repo` 的分层：查询和复制规则在 model，入队和 API 转换在 service，参数与 HTTP 状态在 router；router 不得直接访问数据库。
2. API DTO 与 Swagger 定义必须位于现有 `modules/structs`、`routers/api/v1/swagger` 体系；delivery 状态只输出 `pending`、`success`、`failure`。返回请求头时必须大小写不敏感地遮蔽 `Authorization` 与 `Cookie`，且不得修改数据库中的原始记录。
3. 不新增第三方依赖。兼容现有网页端 UUID 重放，并补充快速、确定性的 Go 行为测试；按仓库规范运行 `gofmt`，API 变更应保持路由、结构体和 Swagger 响应定义一致。

## 验证

```bash
go test ./models/webhook ./services/webhook ./routers/api/v1/repo
```
