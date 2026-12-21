# 06 最小管理端：任务

- [x] 1. 实现预置密码哈希工具、身份配置校验和会话迁移。验收：无默认密码、无凭据日志，哈希与配置变化使旧会话失效。已实现并验收，见 [first-slice.md](first-slice.md)。
- [x] 2. 实现登录/当前会话/注销、Cookie、CSRF、Origin 和登录节流。验收：登录重放、过期、缺 token、错 token、伪造代理及跨站写均被拒绝。已实现并验收，见 [first-slice.md](first-slice.md)。
- [x] 3. 实现 overview/config/runs/errors 的授权读接口。验收：分页稳定、输出白名单，无秘密和来源 HTML。overview 已实现并验收，见 [first-slice.md](first-slice.md)；runs/errors 已实现并验收，见 [runs.md](runs.md)；config 已实现并验收，见 [config.md](config.md)。
- [x] 4. 接通立即同步和取消 API。验收：未登录不能调用，重复触发 409，取消竞态返回与数据库一致的结果。已实现并验收，见 [manual-sync.md](manual-sync.md)。
- [x] 5. 实现管理登录、总览、运行列表/详情和运营配置页及保存接口。验收：保存后重启仍可读，新任务采用保存值，运行中任务继续使用启动时配置。刷新恢复当前运行，注销清理敏感缓存。管理登录、只读总览、运行列表/详情与手动同步/取消交互已实现并验收；手动同步/取消见 [manual-sync.md](manual-sync.md)；运营配置和保存接口已实现并验收，见 [config.md](config.md)。
- [ ] 6. 完成 PostgreSQL、假上游与浏览器的完整授权流程。退出条件：A01–A07 通过，不添加密码设置或旧版版本管理页面。组合集成测试与浏览器授权路径已执行，待用户验收，见 [e2e.md](e2e.md)。
