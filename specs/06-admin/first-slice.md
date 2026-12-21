# 最小管理端第一刀：登录与只读总览

## 已实现范围

- 预置单管理员配置，无默认账号或密码；三项配置必须同时存在：`ADMIN_USERNAME`、`ADMIN_PASSWORD_HASH`（bcrypt）、`SESSION_SECRET`（至少 32 字节）。`ADMIN_COOKIE_SECURE` 默认 `false`，HTTPS 生产部署应设为 `true`。
- 维护命令 `kjs admin-hash`：终端无回显读取密码，或从管道读取，输出 cost 12 的 bcrypt 哈希；不接受明文命令行参数，不写日志。
- 迁移 `backend/internal/store/migrations/002_admin.sql` 创建 `admin_sessions`：仅保存会话 token 的 SHA-256、CSRF token 的 SHA-256 摘要、管理员配置指纹和到期时间；不保存明文 token 或密码。
- 会话固定 12 小时；管理员用户名、密码哈希或 `SESSION_SECRET` 变化使旧会话失效。
- Cookie 名 `kjs_admin_session`，`Path=/`、`HttpOnly`、`SameSite=Lax`，`Secure` 由 `ADMIN_COOKIE_SECURE` 控制；浏览器不将密码写入本地存储。
- 登录写请求校验 JSON 类型、请求体上限 4096 字节、未知字段拒绝及同源 `Origin`（跨域返回 403）；登录使用独立每 IP 每 5 分钟 burst 5 的限流，超限返回 `429` 与 `Retry-After`。
- 注销需要已登录会话和 `X-CSRF-Token`；令牌缺失或错误返回 403；成功后清 Cookie 并删除会话。正常业务响应带 `Cache-Control: no-store`。
- 只读总览展示当前快照（编号、学期、覆盖日期、发布时间、详情完整性）和最近同步（运行编号、触发方式、状态阶段、计数、起止时间、脱敏错误码）以及定时同步开关与下次计划；不返回密码哈希、会话 token、密钥或原始上游内容。

## 已实现的接口

| 方法与路径 | 行为 |
|---|---|
| `POST /api/v1/admin/session` | `{username,password}` 登录，返回 `expires_at` 与 `csrf_token`，并设置会话 Cookie |
| `GET /api/v1/admin/session` | 校验会话，返回 `expires_at` 与 `csrf_token`；未登录或过期返回 `401 unauthorized` |
| `DELETE /api/v1/admin/session` | 校验会话与 `X-CSRF-Token` 后注销并清 Cookie |
| `GET /api/v1/admin/overview` | 校验会话后返回当前快照与最近同步摘要 |

管理路由 `管理端 /api/v1/admin/` 不走公开查询限流中间件，登录端口使用独立登录限流。配置编辑、运行列表/详情、错误分页、手动同步与取消 API 仍留待后续。

## 管理端页面

- `/admin/login`：Ant Design 登录卡片，账号与密码表单、固定通用失败提示；已登录访问会跳转 `/admin`。
- `/admin`：桌面优先的 Ant Design 管理台布局，包含顶部栏、登录有效期、刷新、退出登录、当前快照卡片、最近同步统计与进度条、定时同步卡片；窄屏（如 375px）自动换行和单列排列，兼容临时移动端操作。
- 刷新页面恢复会话；`401` 时清理管理端缓存并跳转登录页；未登录访问 `/admin` 跳转 `/admin/login`；退出后旧页面不可继续读取总览。

## 本地验收

```sh
task build
printf 'your-local-password\n' | ./backend/bin/kjs admin-hash
```

将输出的哈希放入未跟踪环境变量后启动 `kjs serve`，配置示例见 `.env.example`。浏览器打开 `/admin/login`：

1. 未登录直接访问 `/admin` 应跳到 `/admin/login`。
2. 错误密码显示通用「登录失败」；正确账号密码进入 `/admin` 只读总览。
3. 刷新 `/admin` 仍保持登录；点击「退出登录」回到登录页，再访问 `/admin` 再次跳转登录页。
4. 桌面宽度查看 Ant Design 管理台卡片、统计和进度条；375px 下卡片单列、无横向滚动。

自动化测试覆盖凭据失败、Cookie/Secure/HttpOnly/SameSite、CSRF、Origin、会话过期、配置变化失效、登录限流、未授权访问与总览字段。
