# 07 固定口径汇总

状态：任务 1 已验收；任务 2 已实现，待用户验收。对应 D01–D03 的后端汇总部分。

## 接口

`GET /api/v1/screen?snapshot_id=...&date=...&block=...&campus_id=...`

- `snapshot_id`、`date`、`block` 必填；`campus_id` 可选，省略表示该快照全部来源校区。
- `date` 使用 `YYYY-MM-DD`；`block` 是所选日期当天的单个大节编码。
- 只接受上述参数，每个最多一次；未知参数、重复参数、空必填项、非法 UUID/日期和超长文本返回 `400 invalid_argument`。
- 沿用公开查询限流、`Cache-Control` 与统一响应格式；`meta.snapshot_id` 与 `selection.snapshot_id` 一致。
- 无已发布快照返回 `409 no_published_data`；固定编号不再有效返回 `410 snapshot_expired`；日期超出覆盖返回 `422 date_out_of_coverage`；所选星期无该大节返回 `422 invalid_block`；来源校区不存在返回 `404 not_found`。

当前响应包含 `selection`、`totals`、`buildings` 与 `heatmap`。后续运行概览以新增字段方式补入，不改变现有字段含义。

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

## buildings

`buildings` 返回所选来源范围内每个来源楼一行，字段为：

- `building_id`：与目录和空闲查询相同的来源校区+楼栋编码，只标识该来源楼。
- `campus_id`、`campus_name`、`building_name`
- `rooms_in_scope`
- `free`、`occupied`、`composite`、`unknown`、`missing`
- `details_unavailable`

每行都满足 `free + occupied + composite + unknown + missing = rooms_in_scope`。楼榜按 `free` 降序，空闲数相同时按 `campus_id`、来源楼编号升序稳定排列；零空闲楼仍保留。`campus_id` 过滤同时作用于楼榜，楼内计数和分母不会混入其他校区。

## heatmap

`heatmap` 覆盖所选日期所在教学周（周一至周日）与快照覆盖范围的交集，只生成该日期星期目录中存在的 `date + block` 项：

- `date`、`weekday`
- `block`：`code`、`sections`、`start_time`、`end_time`
- `rooms_in_scope`、`free`、`occupied`、`composite`、`unknown`、`missing`
- `occupancy_rate`

范围外日期不生成零值项，星期目录没有的大节也不生成。占用率固定为：

```text
(occupied + composite) / (free + occupied + composite)
```

`unknown` 和 `missing` 不进入分子或分母；有效分母为 0 时返回 `null`，不伪造 `0`。结果按日期、开始时间和编码排序。`campus_id` 过滤同时作用于周热力的房间总量与各状态计数。

## 数据读取

汇总直接从已发布快照的 `snapshot_rooms`、`snapshot_blocks` 和 `observations` 读取，不扫描 `cell_details`，不新增迁移或跨快照计数器。快照校验、大节校验、总计、楼榜和热力在同一只读、可重复读事务中完成，避免并发发布或清理导致范围、分母和计数不一致。

## 验证与边界

`backend/internal/api/testdata/screen_summary.sql` 提供独立合成快照，包含两校区、三栋楼、8 条来源房间记录、同楼同号跨校区房间，以及覆盖到周四的部分教学周。覆盖 `free`、两种单一占用、`compound`、`unknown`、缺行和 `unavailable` 详情。

`TestScreenSummaryPostgres` 使用测试侧逐房间遍历的独立基准计算对照总计、楼榜和周热力，覆盖全部校区、单校区、全缺失大节、跨来源同号、零有效分母 `null`、覆盖范围外不生成日期项，以及 `details_unavailable` 不进入分母。`TestScreenInvalidArguments` 覆盖参数白名单和边界。

当前不包含 `run_summary`、ECharts 页面与 30 秒轮询，浏览器暂无新增可操作页面。
