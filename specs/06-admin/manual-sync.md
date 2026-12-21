# 管理端手动同步与取消

## 已实现的接口

以下写接口均要求有效管理员会话、同源 `Origin` 校验与 `X-CSRF-Token`；未登录返回 `401 unauthorized`，跨站或缺少/错误令牌返回 `403 forbidden`，响应带 `Cache-Control: no-store`。

| 方法与路径 | 行为 |
|---|---|
| `POST /api/v1/admin/runs` | 校验当前同步配置；配置不完整返回 `422 sync_config_incomplete`；调用现有同步执行器异步创建 `manual` 轮次，返回 `202 Accepted` 与 `data.run_id`；已有运行中的同步（手动、CLI 或定时）返回 `409 sync_in_progress` |
| `POST /api/v1/admin/runs/{id}/cancel` | 对运行中的轮次写入 `cancel_requested=true`，返回 `202 Accepted` 与 `run_id/state/cancel_requested`；重复待取消请求返回相同的 `202` 状态；已终态返回 `409 run_not_active`；不存在返回 `404 run_not_found`；非法 UUID 返回 `400 invalid_argument` |

手动触发复用现有 `syncer.Service` 的 PostgreSQL advisory lock、运行行和取消检查，不创建第二套执行循环。`Service.StartManual` 同步取得执行权并写入运行行后，在后台执行；请求返回后同步继续，取消由数据库标记传达，执行器在下一次检查时中止并保持旧快照可读。配置校验沿用 `ValidateSync`（教务账号、OCR、上游 URL 等），配置不完整时不创建运行记录。

## 管理端交互

- 总览页「立即同步」按钮使用 Ant Design `Popconfirm` 二次确认；成功后显示「已开始同步，运行编号 …」并刷新总览；配置不完整、已有同步或其它错误显示对应固定说明；未登录自动回登录页。
- 总览最近同步卡片与运行详情页在 `state=running` 时显示「取消同步」；确认后显示「已请求取消同步。」；总览会禁用为「已请求取消」，详情页在服务端返回 `cancel_requested=true` 时显示「已请求取消」。
- 总览、运行列表与运行详情在存在 `running` 轮次时每 3 秒轮询刷新，终态后停止；页面在后台时不主动轮询（TanStack Query 默认行为）。

## 本地验收

本地预览未配置真实教务凭据，点击「立即同步」应显示「同步配置不完整，请检查同步配置」，不会创建运行记录。

在独立测试环境或通过合成运行验证取消：

1. 管理员登录后，确认运行中的运行详情/总览出现「取消同步」。
2. 点击后确认，应提示「已请求取消同步。」；数据库 `sync_runs.cancel_requested=true`。
3. 当前运行变为 `cancelled` 后再次取消应返回 `409 run_not_active`；不存在的 UUID 返回 `404 run_not_found`。
4. 已有运行中同步时再次触发立即同步应返回 `409 sync_in_progress`，不会创建第二个并行轮次。

自动化测试覆盖未登录拒绝、CSRF/Origin 拒绝、配置不完整 422、立即同步 202、重复触发 409、取消 202/重复取消 202/终态 409/不存在 404，以及真实 `Service.StartManual` 后台执行与锁冲突。
