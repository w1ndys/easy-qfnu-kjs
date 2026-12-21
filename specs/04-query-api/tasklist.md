# 04 本地查询 API：任务

- [x] 1a. 实现通用 JSON 响应。验收：在 `backend` 运行 `go test ./internal/api`，覆盖分页、无快照、请求编号、错误分类与脱敏。
- [x] 1b. 实现参数验证、公开限流和受信代理规则。验收：长度/分页边界、限流及伪造转发头有行为测试。公开限流与受信代理已实现，见 [public-rate-limit.md](public-rate-limit.md)。
- [ ] 2. 实现 context/catalog 与无数据状态。验收：学期/覆盖/模式来自发布数据，today 为北京时间，不误用旧周次。Context 的 synced_at、details_complete、is_stale 与无数据状态已实现并验收，见 [context-metadata.md](context-metadata.md)；学期/覆盖/模式/today 等字段待后续。
- [ ] 3. 实现空闲交集与分页 SQL。验收：选多块、未知、缺格、来源筛选、稳定顺序与字面关键词符合契约，执行计划有索引证据。房名关键词字面过滤已实现并验收，见 [room-search.md](room-search.md)；分页已实现并验收，见 [room-pagination.md](room-pagination.md)；执行计划证据待后续。
- [x] 4. 实现全天及详情 API。验收：四种详情状态正确，返回字段不含个人信息，身份与 snapshot 不匹配不串数据。全天状态查询与占用详情查询已实现，见 [room-day.md](room-day.md) 和 [room-details.md](room-details.md)。
- [ ] 5. 完成原子发布并发、旧快照保留/过期、数据库故障的带库测试。验收：不混版本、不伪造空列表、不调用上游。
- [ ] 6. 记录实际请求/响应 schema 和示例，为前端建立契约夹具。退出条件：Q01–Q07 通过，公开 API 基线可供 05 开发。
