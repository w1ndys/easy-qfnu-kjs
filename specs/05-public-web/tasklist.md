# 05 公开查询页：任务

- [ ] 1. 接入公开 API schema、路由参数和 Query keys。验收：日期/目录/查询依赖正确，所有资源 key 带 snapshot。
- [ ] 2. 实现筛选与分页房间列表。验收：多块交集、来源联动、返回导航和快速改条件不串结果。楼名输入搜索与房名关键词筛选已实现并验收，见 [room-search.md](room-search.md)；结果分页已实现并验收，见 [room-pagination.md](room-pagination.md)。
- [x] 3. 实现全天状态和本地详情 Drawer。验收：四种详情状态与 missing/unknown 区分，无借用或实时教务调用。全天状态抽屉与占用详情展开已实现，见 [room-day-drawer.md](room-day-drawer.md) 和 [room-details.md](room-details.md)。
- [x] 4. 实现无数据、范围外、较旧、部分详情、429、断网和 410 更新路径。验收：旧 room_id 不重放到新快照。无数据、范围外、429 倒计时、断网和 409/410 刷新已实现并验收，见 [error-states.md](error-states.md)；较旧与部分详情提示已实现并验收，见 [data-freshness.md](data-freshness.md)。
- [ ] 5. 完成行为测试、类型/lint/build 和三档真实浏览器验收。退出条件：W01–W06 有证据，手机与键盘路径可用。
