# 04 本地查询 API：设计

当前已实现的接口和验收命令见[单大节空闲教室查询](available-rooms.md)。下文保留完整查询 API 的设计草案。

## 通用响应

路径前缀 `/api/v1`，字段采用 snake_case，UUID 作为 opaque 编号，业务日期为 `YYYY-MM-DD`，时间戳为 RFC3339 带时区（统一输出 UTC）。

已确认业务 API 使用以下 JSON 响应格式，并用 HTTP 状态码表达请求结果。

- 成功返回 `{"data":...,"meta":{"snapshot_id":"...","request_id":"..."}}`。没有已发布数据时可省略 `snapshot_id`。分页字段 `items`、`page`、`page_size`、`total` 放在 `data` 中。
- 失败返回 `{"error":{"code":"...","message":"..."},"meta":{"request_id":"..."}}`。`code` 表达具体业务原因，`message` 提供脱敏说明。

通用响应由 `backend/internal/api` 提供。每次响应生成一个 UUID v4 作为 `request_id`。错误说明取自固定文案，未知错误码和成功数据编码失败统一返回 500，不暴露内部错误。存活与就绪探针继续使用原有格式。

| HTTP | 错误码 | 含义 |
|---|---|---|
| 400 | `invalid_argument` | 参数非法，包括编号格式错误 |
| 404 | `not_found` | 房间或格不存在 |
| 409 | `no_published_data` | 无已发布数据 |
| 410 | `snapshot_expired` | 快照编号格式有效但已过期或不存在，提示刷新 |
| 422 | `date_out_of_coverage` | 日期不在覆盖范围 |
| 422 | `invalid_block` | 块码不适用于该日期 |
| 429 | `rate_limited` | 请求过于频繁 |
| 500 | `internal_error` | 服务内部错误 |
| 503 | `storage_unavailable` | 存储暂不可用 |

没有已发布快照时只有 context 返回 200 且 has_data=false，其他业务端点返回 409。ready 探针不要求已有业务数据。

## 端点

| 方法与路径 | 参数 | data 要点 |
|---|---|---|
| `GET /context` | 无 | `has_data`；已实现 snapshot_id、[synced_at、details_complete、is_stale](context-metadata.md)；term、first_week_monday、sample_week、total_weeks、coverage_start/end、today、timezone 待后续 |
| `GET /catalog` | 必填 snapshot_id、date | 来源校区/楼、该星期适用的 blocks（code、periods、start_time、end_time）、有效筛选项 |
| `GET /rooms/available` | snapshot_id、date、至少一个重复 `block` 参数；可选 campus_id/building_id/q/page/page_size | 已实现日期/节次范围、校区/楼筛选、[房名关键词 q](room-search.md)和[分页](room-pagination.md) |
| `GET /rooms/day` | snapshot_id、date、building_id、upstream_room_id | 已实现最小契约，见[教室全天状态查询](room-day.md)。草案原 `room_id` 未对应数据库标识，改用结果中已有楼栋和上游房间编号组合定位，不新增本地房间编号；详情字段仍未实现 |
| `GET /rooms/details` | snapshot_id、date、building_id、upstream_room_id、block | 已实现最小契约，见[教室占用详情查询](room-details.md)。返回对应格状态、detail_status 和公开投影后的 records；ready 有记录，empty/not_applicable 为空，unavailable 不返回来源错误。草案中的单独 room_id 同全天接口一样改用楼栋与上游房间编号组合 |

`block` 用响应中的原始块 code，例如 `block=0102&block=030405`。最多 12 个去重块；未知块报 422。q 最多 80 字符，按房名进行字面包含，不解释为 SQL 通配符或正则。page 从 1 开始，page_size 默认 20、最大 100；来源筛选互相校验，楼必须属于选中校区目录。

context 返回当前快照编号；其他业务端点 snapshot_id 必填。单条 SQL 可一次获取完整响应；需要多条语句时必须使用只读 REPEATABLE READ 事务，以固定 snapshot_id 验证快照、读取目录/格/详情及 count/items，不能依赖 READ COMMITTED 的多语句一致性。当前指针切换不改变在途目标；MVCC 允许清理前已开始的读事务完成，删除后的新请求得到 410。

## SQL 和数据语义

空闲查询从快照房间和所选日期/块观测交集过滤，要求匹配所选块数且每格 free；不从“没有占用详情”判断空闲。外键及过滤必须同时匹配 snapshot_id，防止 room_id 和 snapshot_id 混用。

日期目录存在但某房间某日缺行时，全天格返回 missing；空闲列表不包含该房间。分页按来源校区编号、楼编号、上游房间编号和本地 room_id 稳定排序，count 和 items 在同一只读事务/语句快照中取值。

可查询覆盖与较旧提示分离；不拿当前日期重新计算已发布快照的周次。上下文的采样周明确为采样值，today 则由服务端北京时间实时生成。实际当前周可由保存起点按连续周假设计算，但不伪装为新的首页采样。

SQL 参数化，按索引检查执行计划；先不加结果缓存，必要时后续依据压测增加按 snapshot_id 命名的缓存，不能因缓存跨版本。

## 限流与测试

公开限流使用成熟库 `golang.org/x/time/rate`，已实现每来源地址默认每分钟 60 次、短时 burst 10，可通过环境变量配置；默认最多保留 10000 个来源桶，空闲 10 分钟清理并在容量满时淘汰最久未访问来源。只信任配置的代理来源，未受信任来源伪造转发头无效；超限返回 `429 rate_limited` 与 `Retry-After`。详见[公开查询限流与受信代理](public-rate-limit.md)。

集成测试验证 SQL 真实结果、分页一致性和切换并发；API schema 示例随此 spec 实现记录，供前端 MSW 使用同一契约。不写第二套内存数据实现代替数据库测试。
