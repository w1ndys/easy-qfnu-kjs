# 07 数据大屏：任务

- [x] 1. 实现固定口径汇总 SQL 和 screen schema。验收：五类状态计数求和等于来源房间数，详情缺失不重复进分母。已实现并验收 selection/totals，见 [summary.md](summary.md)。
- [x] 2. 实现楼榜和周热力。验收：基准 SQL 一致，unknown/missing 不被算作 free；零分母返回 null。已实现并验收，见 [summary.md](summary.md)。
- [x] 3. 接入脱敏运行概览和完整 snapshot 参数。验收：新运行与旧已发布数据身份清楚，不暴露管理员错误或秘密。已实现并验收，见 [summary.md](summary.md)。
- [x] 4. 实现 ECharts 独立页面、筛选、可见性轮询及错误/较旧提示。验收：一次响应整屏更新，过期和断网不伪造实时数据。已实现并验收，见 [page.md](page.md)。
- [x] 5. 验证两个大屏尺寸、容器 resize、组件销毁、路由按需加载及基础查询性能。退出条件：D01–D06 有证据，最终混合负载交给 08。已执行并验收，见 [verification.md](verification.md)。
- [ ] 6. 记录空教室查询热度并在大屏展示最近 7 天热门楼栋与时段。验收：只记录成功第一页查询，无个人标识或搜索原文，90 天清理且聚合口径稳定。已实现，待用户验收，见 [query-insights.md](query-insights.md)。
