# 06 最小管理端：设计

## 预置身份与会话

新增配置 `ADMIN_USERNAME`、`ADMIN_PASSWORD_HASH`；密码哈希采用 `golang.org/x/crypto/bcrypt`，维护命令从终端无回显输入生成，不把明文塞命令参数或样例。实现时固定成本并记录，建议 cost 12，输入限制遵循 bcrypt 72 字节上限。部署期调整管理员身份或哈希后，旧会话必须失效。

新增 `admin_sessions`：随机会话标识的 SHA-256 摘要、CSRF token 摘要、创建/到期时间、管理员配置指纹；不存原始会话 token 或明文密码。浏览器持有至少 256 位随机会话 token；建议固定 12 小时有效期、无自动无限续期。配置指纹用高熵部署 `SESSION_SECRET` 做 HMAC 后生成，不能将低熵密码哈希派生值公开。

Cookie 建议名 `kjs_admin_session`，Path=/、HttpOnly、SameSite=Lax、生产 Secure=true。本地 HTTP 可显式关闭 Secure；生产配置校验拒绝不安全组合。修改/轮换 SESSION_SECRET 或身份配置使现存会话无效。

CSRF token 仅在登录/当前会话响应中提供给同源前端，写请求带 `X-CSRF-Token`，并验证 Origin；无 Origin 的维护调用也必须有会话和有效 token。token 明文首版可在 session 服务内用会话 token 和 SESSION_SECRET 确定性派生，数据库存摘要，对比恒定时间；不需要 GET 时取回数据库明文。

登录节流采用 04 的限流基础，单独策略建议每地址 5 次/分钟 burst 5，用户名与 IP 组合受全局容量上限保护，错误统一“登录失败”。无任何登录默认密码。

## 管理 API

沿用 04 响应与错误规范，meta.snapshot_id 在无当前数据时可省略。`Cache-Control: no-store`；管理原始错误也必须脱敏。

| 方法与路径（均在 `/api/v1/admin`） | 行为 |
|---|---|
| `POST /session` | username/password，校验后置 Cookie，返回 expires_at 和 csrf_token；仅此写端点不要求已有会话/CSRF，仍校验同源与 JSON |
| `GET /session` | 会话状态、到期时间和 CSRF token；失效返回 401 |
| `DELETE /session` | 带 CSRF 注销当前会话、清 Cookie；已失效请求返回 401，前端仍回登录页 |
| `GET /overview` | 当前快照和运行摘要、计划是否开启、下一计划时间及配置有效性 |
| `GET /config` | 返回运营配置的生效值、来源和凭据配置状态 |
| `PATCH /config` | 带 CSRF 校验，验证并事务保存允许运营配置的字段 |
| `GET /runs` | page/page_size，稳定按创建时间及 id 倒序 |
| `GET /runs/{id}` | 范围、阶段、进度、计数、起止时间、结束原因 |
| `GET /runs/{id}/errors` | 分页脱敏任务错误，不输出 HTML |
| `POST /runs` | 创建手动轮次，返回 202 与 run_id；执行中返回 409；配置不全 422 |
| `POST /runs/{id}/cancel` | 请求取消，返回 202 和当前状态；终态 409、不存在 404，重复待取消请求返回同一状态 |

请求体有大小限制；公开参数不允许指定教务 URL、凭据或更大采集范围。只调用配置好的执行器。/config 中配置错误只给字段与原因，不能拼接原始值。

## 页面与部署约束

路由 `/admin/login`、`/admin`、`/admin/runs/:id`、`/admin/config`，懒加载。登录成功获取会话 Query，401 清理管理缓存回登录。登录表单不写密码到 localStorage；退出清除管理数据。写操作先确认反馈状态，失败不乐观标已成功。

进度建议每 3 秒轮询，终态停止，隐藏页暂停。配置页提供编辑、校验和保存反馈。未登录不预加载管理员数据。

## 运营配置的生效方式

将 OCR Base URL、同步范围、定时与频率保存在 PostgreSQL。提交前校验字段与取值范围，生效顺序为 WebUI 已保存值、环境变量兼容默认值、代码默认值。启动时加载持久设置，手动和定时任务从同一来源取值。新同步使用保存后的配置，运行中的同步使用启动时读取的配置。更新定时设置时重载调度计划。

数据库连接、HTTP 监听与管理员初始身份属于启动配置。凭据的写入方案待定。管理 API 仅暴露可编辑运营字段和凭据配置状态。

会话清理批量删除过期记录；启动不调用教务登录。新认证仅作用本重写服务，不与 legacy 会话共享。
