# 07 数据大屏验证

状态：已执行并验收。对应任务 5 与 D01–D06。

## D01–D06 证据

| 要求 | 验证结果 |
|---|---|
| D01 固定快照与范围 | `TestScreenSummaryPostgres` 与逐房间独立基准对照 selection/totals；`ReadScreenSummary` 在可重复读只读事务中完成快照、日期、大节、校区校验与全部聚合。固定快照编号与 `meta.snapshot_id` 一致。 |
| D02 五态口径 | 合成快照覆盖 free、两类单一占用、compound、unknown、缺失与 unavailable 详情；五态之和等于 `rooms_in_scope`，未知与缺观测未计入空闲或热力分母。 |
| D03 楼榜与热力基准 | 测试侧逐房间遍历独立计算总计、楼级计数、日期/大节计数及占用率，与接口完全一致；跨校区同楼同号分别计数，零有效分母为 `null`，覆盖范围外不生成日期项。 |
| D04 运行概览脱敏 | 合成快照包含一个晚于已发布快照的新运行及随后失败终态；`selection.snapshot_id` 保持不变，`run_summary` 只含 9 个白名单字段，不泄露 trigger、scope、term、error_code、details_failed 或任务明细。 |
| D05 轮询与异常 | 浏览器实测 30 秒轮询提示、断网保留最后成功数据、恢复联网后继续、页面隐藏暂停并恢复；模拟 410 时隐藏旧图表并显示显式刷新入口，恢复请求后整屏重新加载。 |
| D06 布局与分包 | 浏览器实测 1366×768 与 1920×1080 无整页溢出；四图大屏在双向无刷新缩放后始终一屏，390px 无横向滚动。路由销毁时画布数量 6→0，返回后 0→6；控制台无错误。 |

## 路由与按需加载

最终构建产物：

- 公开查询主包：`index-*.js` 约 854 KB。
- 管理端独立包：`AdminApp-*.js` 约 340 KB。
- 大屏独立包：`ScreenApp-*.js` 约 570 KB，含 ECharts 模块化柱图、热力图、Tooltip、VisualMap 与 Canvas 渲染器。

在构建产物中检索 `HeatmapChart / zrender / Apache ECharts / echarts`，公开查询主包命中 0 处，`ScreenApp` 命中 2 处。ECharts 与管理端均不进入公开查询首包。

组件实现使用 `ResizeObserver` 监听容器，卸载时断开监听并调用 `chart.dispose()`。四图大屏浏览器实测 `/screen → / → /screen` 时画布数量 6→0→6，控制台无错误；桌面容器固定视口高度，1366 与 1920 双向缩放不再因 ECharts 画布最小高度撑出滚动条。

## 基础查询基准

`BenchmarkReadScreenSummary` 在隔离 PostgreSQL schema 中生成：

- 10,000 条来源房间记录
- 100 栋来源楼
- 7 天 × 5 个大节，共 35 个日期/大节组合
- 331,577 条观测
- 20,000 条最近 7 天空教室查询事件

基准在灌入数据后执行 `ANALYZE`，模拟真实数据库统计信息，再完整调用生产 `ReadScreenSummary`（含快照校验、总计、楼榜、周热力与运行概览）。

执行命令：

```sh
TEST_DATABASE_URL='postgres://kjs@127.0.0.1:55433/kjs_test?sslmode=disable' \
go test -run '^$' -bench '^BenchmarkReadScreenSummary$' -benchtime=5x -benchmem ./internal/store
```

本机 Apple M5 结果：

```text
BenchmarkReadScreenSummary-10    5    167127200 ns/op    126353 B/op    1211 allocs/op
```

即完整查询约 167.1 ms/次，包含固定快照统计、运行概览和最近 7 天查询热度聚合。该结果是大屏单接口基础基准，不是生产 P95，也不是 08 要求的 100 模拟用户、20rps、5 分钟混合负载；最终负载、Nginx、PostgreSQL 同机部署与错误率仍在 08 验证。

## 尚未覆盖

- 生产环境和大屏并发混合负载留给 08。
- 当前预览只有 60 间合成教室，浏览器图表布局与交互使用该样本验收；较大数据规模由独立基准验证。
- 本任务不新增业务功能，任务 5 在用户验收前保持未勾选。
