# 06 完整授权流程验证

状态：已执行，待用户验收。对应任务 6 与 A01–A07。

## 验证范围

本项不增加密码设置、用户管理或版本管理页面。目标是把已有的 PostgreSQL 持久化、管理员会话、同步执行器和浏览器页面连起来验证，确认授权失败不会触发同步，成功操作使用真实后端路径，并保留此前各项独立测试证据。

## 组合链路

新增 `backend/internal/syncer/admin_flow_integration_test.go` 中的 `TestAdminSyncAuthorizationFlow`。测试放在同步器包内，与其它使用数据库级同步锁的测试串行，避免不同测试包并行时相互制造合法的 `409 sync_in_progress`。测试使用独立 PostgreSQL schema、假教务 HTTP 服务和假验证码端口，经过生产 `upstream.Client`、解析器、`syncer.Service`、管理 API 与真实数据库事务，不访问真实教务。

测试执行以下完整路径：

1. 未登录调用立即同步返回 `401 unauthorized`。
2. 登录取得 Cookie 与 CSRF token；缺少 CSRF 的立即同步返回 `403 forbidden`。
3. 带有效会话和 CSRF 触发 `manual` 运行，后台同步从假教务采集单周、单楼数据并发布快照。
4. 管理 API 轮询运行至 `succeeded`，总览返回同一运行与已发布快照。
5. 公开上下文接口能读取该已发布快照。
6. 注销后旧会话再读管理总览返回 `401 unauthorized`。

假上游只返回固定的 `格物楼 / R1 / 教学楼101` 合成数据，不包含真实学校响应、账号或个人信息。

## A01–A07 证据

| 要求 | 自动化证据 | 浏览器或人工证据 |
|---|---|---|
| A01 管理接口鉴权 | `TestAdminLoginSessionLogout`、`TestAdminRunsAndErrors`、`TestAdminConfigReadUpdateAndValidation`、`TestAdminManualRunAndCancel`、`TestAdminSyncAuthorizationFlow` | 注销后直接打开 `/admin/config` 被重定向到 `/admin/login` |
| A02 会话、Cookie、CSRF、注销 | `TestAdminLoginSessionLogout`、`TestAdminSessionExpiryAndFingerprint`、`TestAdminSecureCookie`、`TestAdminManualRunAndCancel` | 注销回登录页；刷新总览与运行详情仍保持会话 |
| A03 登录节流与通用错误 | `TestAdminLoginThrottle`；错误密码、跨站登录与伪造代理均有断言 | 错误密码只显示「登录失败」，不区分账号或密码原因 |
| A04 运行记录白名单与脱敏错误 | `TestAdminOverview`、`TestAdminRunsAndErrors` 检查字段、分页、404/400 与秘密不出现在响应中 | 运行列表显示 3 条合成记录；部分完成详情显示白名单字段和 2 条脱敏错误 |
| A05 手动同步、冲突、取消 | `TestAdminManualRunAndCancel`、`TestHTTPToPostgres`、`TestAdminSyncAuthorizationFlow` 及同步器锁/取消测试 | 手动触发与取消交互已在 `manual-sync.md` 记录；当前无真实凭据预览只提示配置不完整 |
| A06 运营配置 | `TestServicePriorityPersistenceAndApply`、`TestServiceRejectsInvalidSettingsWithoutSaving`、`TestAdminConfigReadUpdateAndValidation` | `config.md` 记录的保存、来源、字段错误、恢复、刷新和重启路径已验收 |
| A07 刷新恢复与统一状态模型 | 管理 Query 在 401 时清理缓存并回登录；运行中轮询与终态停止由运行记录/详情测试覆盖 | 总览刷新后会话与快照保持；运行中记录刷新后仍为同一编号、状态、阶段与取消入口；终态详情刷新后仍保留统计和错误记录 |

## 实际检查

- `TEST_DATABASE_URL='postgres://kjs@127.0.0.1:55433/kjs_test?sslmode=disable' go test -race -count=1 ./...`：全部通过，组合授权和假上游发布链路实际运行。
- `task check`：Go 测试、`go vet`、构建通过。
- `npm run build`：TypeScript 与 Vite 构建通过。
- 浏览器使用本地预览与合成运行记录验证：退出登录、未登录直达重定向、错误密码通用提示、正确登录、刷新总览、打开部分完成运行、刷新详情；另插入一条临时运行中记录，刷新后仍恢复“运行中 / matrices / 取消同步”，验证后只删除该临时记录；控制台无错误。

## 尚未覆盖

- 不请求真实教务，不验证真实学校验证码、会话或全量耗时。
- 不新增密码修改、管理员增删或版本回滚页面。
- 本地预览没有真实教务凭据，因此浏览器中的立即同步只验证配置不完整提示；成功同步由隔离集成测试中的假上游覆盖。
