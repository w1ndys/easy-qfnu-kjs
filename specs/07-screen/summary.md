# 07 固定口径汇总

状态：已实现，待用户验收。对应任务 1、D01–D03 的后端汇总部分。

## 接口

`GET /api/v1/screen?snapshot_id=...&date=...&block=...&campus_id=...`

- `snapshot_id`、`date`、`block` 必填；`campus_id` 可选，省略表示该快照全部来源校区。
- `date` 使用 `YYYY-MM-DD`；`block` 是所选日期当天的单个大节编码。
- 只接受上述参数，每个最多一次；未知参数、重复参数、空必填项、非法 UUID/日期和超长文本返回 `400 invalid_argument`。
- 沿用公开查询限流、`Cache-Control` 与统一响应格式；`meta.snapshot_id` 与 `selection.snapshot_id` 一致。
- 无已发布快照返回 `409 no_published_data`；固定编号不再有效返回 `410 snapshot_expired`；日期超出覆盖返回 `422 date_out_of_coverage`；所选星期无该大节返回 `422 invalid_block`；来源校区不存在返回 `404 not_found`。

本切片响应只包含 `selection` 与 `totals`。后续楼榜、周热力和运行概览以新增字段方式补入，不改变现有字段含义。

## selection

`selection` 固定表达本次统计范围：

- `snapshot_id`、`term`、`synced_at`
- `coverage_start`、`coverage_end`
- `details_complete`
- `date`、`weekday`（周一为 1）
- `block`：`code`、`sections`、`start_time`、`end_time`
- `campus_id`、`campus_name`：仅在指定 `campus_id` 时返回；省略表示全部来源校区

接口不隐式选择当前大节。调用方先由 `/context`、`/catalog` 或日期目录确定显式参数。

## totals

- `snapshot_rooms`：该已发布快照中的全部来源房间记录数。
- `rooms_in_scope`：应用 `campus_id` 后的来源房间记录数。
- `free`：明确空闲。
- `occupied`：单一已知占用，包含 `teaching`、`borrowed`、`locked`、`exam`、`fixed_change`、`temporary_change`、`cross_mode`。
- `composite`：数据库中的 `compound`，独立计数，不重复算作 `occupied`。
- `unknown`：存在观测但状态未知。
- `missing`：所选日期、大节的星期目录有该大节，但房间没有观测行。
- `details_unavailable`：范围内 `detail_state='unavailable'` 的观测数，仅作附加指标。

固定不变量为：

```text
free + occupied + composite + unknown + missing = rooms_in_scope
```

`details_unavailable` 不加入状态分母。房间身份始终保留来源校区和来源楼栋；不同校区或楼栋的同号房间分别计数，不跨来源合并。

## 数据读取

汇总直接从已发布快照的 `snapshot_rooms`、`snapshot_blocks` 和 `observations` 读取，不扫描 `cell_details`，不新增迁移或跨快照计数器。快照校验、大节校验和统计在同一只读、可重复读事务中完成，避免并发发布或清理导致范围与计数不一致。

## 验证与边界

`backend/internal/api/testdata/screen_summary.sql` 提供独立合成快照，包含两校区、三栋楼、8 条来源房间记录，以及同楼同号跨校区房间。覆盖 `free`、两种单一占用、`compound`、`unknown`、缺行和 `unavailable` 详情。

`TestScreenSummaryPostgres` 使用测试侧逐房间遍历的独立基准计算对照接口结果，覆盖全部校区、单校区、全缺失大节、跨来源同号、错误范围与 `details_unavailable` 不进入分母。`TestScreenInvalidArguments` 覆盖参数白名单和边界。

本切片不包含 `buildings`、`heatmap`、`run_summary`、ECharts 页面与 30 秒轮询，浏览器暂无新增可操作页面。
