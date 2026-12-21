# 大节范围空闲教室查询

结果中的教室可按 `building_id` 和 `upstream_room_id` 查看[教室全天状态查询](room-day.md)。

可选参数 `q` 支持按来源房名做字面包含过滤，见[空闲查询房名关键词](room-search.md)。

可选参数 `page`、`page_size` 支持分页并返回总数，见[空闲教室分页](room-pagination.md)。

## 已实现的接口

- `GET /api/v1/context` 返回 `data.has_data`，有当前快照时带 `meta.snapshot_id` 以及 [synced_at、details_complete、is_stale](context-metadata.md)。客户端用这个编号发起后续查询。
- `GET /api/v1/catalog?snapshot_id=<编号>` 返回该快照的覆盖日期、教学楼和大节目录。字段与用法见[首个空教室查询页](../05-public-web/first-query.md#数据来源)。
- `GET /api/v1/rooms/available` 必须各传一次 `snapshot_id`、`date`，并在 `building_id`（单栋楼）与 `campus_id`（该校区全部已同步教学楼）中二选一。两个参数都从目录取得。`date` 是北京时间日历日期（`YYYY-MM-DD`），可传 `start_block` 与 `end_block`，值是当天目录里的大节编码，例如 `0102`。两端都包含在查询内。起始留空取当天第一大节，终止留空取当天最后一大节，省略参数等同留空。原有 `block` 仍可查单个大节，使用时省略两个范围参数。`building_id` 是精确的楼身份，由来源校区编号和来源楼编号组成。调用方把它当作一个不透明字符串，格式为这两个字符串组成的 JSON 数组经无填充 Base64URL 编码。接口验收可直接使用样本编号。页面通过目录接口取得可选楼栋的编号。
- 查询使用指定版本。已替换的快照在清理前仍可读取。日期必须落在该版本的覆盖范围。结果仅含选定地点内在所查每个大节都有 `free` 观测的教室，按楼编号和上游房间编号稳定排序。每条结果附带目录中的 `building_id`。占用、未知和缺行均不返回。成功数据包含 `data.items` 当前页数组以及 `data.page`、`data.page_size`、`data.total` 分页信息；`page` 默认 1，`page_size` 默认 20、最大 100。

## 本地验收

在仓库根目录执行。需要 Go、Go Task 和 PostgreSQL 命令行工具（包括 `initdb`、`pg_ctl`）。命令创建独立的临时 PostgreSQL 数据目录，使用本机端口 `55432`，服务使用 `18080`。在同一个终端运行，便于最后清理。

```sh
KJS_QUERY_PG=$(mktemp -d /tmp/kjs-query-pg.XXXXXXXX)
initdb -D "$KJS_QUERY_PG/data" -U kjs -A trust --no-locale -E UTF8
pg_ctl -D "$KJS_QUERY_PG/data" -l "$KJS_QUERY_PG/postgres.log" \
  -o "-h 127.0.0.1 -p 55432 -k $KJS_QUERY_PG" -w start
createdb -h 127.0.0.1 -p 55432 -U kjs kjs_query
export DATABASE_URL='postgres://kjs@127.0.0.1:55432/kjs_query?sslmode=disable'
export HTTP_ADDR=127.0.0.1:18080 SYNC_ENABLED=false

task build
./backend/bin/kjs serve >"$KJS_QUERY_PG/kjs.log" 2>&1 &
KJS_QUERY_PID=$!
```

`curl -i http://127.0.0.1:18080/readyz` 返回 `200` 后，检查空库。第一条应返回 `200`、`data.has_data=false`，`meta` 只有请求编号。第二条应返回 `409`、`error.code=no_published_data`。

```sh
KJS_API=http://127.0.0.1:18080/api/v1
KJS_SNAPSHOT=74980120-5200-4000-8000-000000000001
KJS_BUILDING=WyJBIiwiQjEiXQ
KJS_ROOMS="$KJS_API/rooms/available?snapshot_id=$KJS_SNAPSHOT&building_id=$KJS_BUILDING"

curl -i "$KJS_API/context"
curl -i "$KJS_ROOMS&date=2026-12-07&block=0102"
```

服务运行时加载合成样本。加载命令可重复执行。

```sh
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 --single-transaction \
  --file backend/internal/api/testdata/available_rooms.sql

curl -i "$KJS_API/context"
curl -i "$KJS_ROOMS&date=2026-12-07&block=0102"
curl -i "$KJS_ROOMS&date=2026-12-07&block=0304"
curl -i "$KJS_ROOMS&date=2026-12-08&block=0304"
curl -i "$KJS_ROOMS&date=2026-12-06&block=0102"
```

| 请求 | 预期结果 |
|---|---|
| Context | `200`，`data.has_data=true`，`meta.snapshot_id` 为 `$KJS_SNAPSHOT` |
| 12 月 7 日 `0102` | `200`，只有 `101`。`102` 占用、`103` 未知、`104` 缺观测，另一校区同编号楼的 `201` 也不会出现 |
| 12 月 7 日 `0304` | `200`，`data.items=[]`、`data.total=0`，带 `meta.snapshot_id` |
| 12 月 8 日 `0304` | `422`，`error.code=invalid_block`。该大节仅出现在样本的周一目录 |
| 12 月 6 日 `0102` | `422`，`error.code=date_out_of_coverage` |

12 月 7 日 `0102` 返回示例，每次请求的 `request_id` 不同。

```json
{
  "data": {
    "items": [
      {"upstream_room_id":"R1","room_name":"101","building_id":"WyJBIiwiQjEiXQ","building_name":"测试教学楼","campus_name":"样本校区"}
    ],
    "page": 1,
    "page_size": 20,
    "total": 1
  },
  "meta": {
    "snapshot_id":"74980120-5200-4000-8000-000000000001",
    "request_id":"c1b3c870-3d2c-47be-9230-a7489b274d46"
  }
}
```

非法或重复参数返回 `400 invalid_argument`。所选校区或教学楼在指定快照中不存在时返回 `404 not_found`。有当前快照时，指定版本若已清理、不存在或仍为候选，返回 `410 snapshot_expired`。请求超时或数据库连接故障返回 `503 storage_unavailable`。

查样本校区全部楼栋时传 `campus_id=A`，以下请求返回 `200`，`data.items` 含测试教学楼 `101` 和测试实验楼 `301`。

```sh
curl -i "$KJS_API/rooms/available?snapshot_id=$KJS_SNAPSHOT&campus_id=A&date=2026-12-07&block=0102"
```

查 12 月 9 日的范围时，第一条命令起始留空、终止选 `0304`，返回 `101` 和 `301`。第二条两端省略，查询当天全部大节，只返回 `101`。顺序颠倒时返回 `422 invalid_block_range`。

```sh
KJS_RANGE="$KJS_API/rooms/available?snapshot_id=$KJS_SNAPSHOT&campus_id=A&date=2026-12-09"
curl -i "$KJS_RANGE&start_block=&end_block=0304"
curl -i "$KJS_RANGE"
curl -i "$KJS_RANGE&start_block=0506&end_block=0102"
```

同一个测试库也可运行 `TEST_DATABASE_URL="$DATABASE_URL" task integration`，测试用例使用独立 schema，验收样本保留在原 schema。结束后停止本次启动的进程，再删除临时目录。

```sh
kill "$KJS_QUERY_PID"
wait "$KJS_QUERY_PID"
pg_ctl -D "$KJS_QUERY_PG/data" -m fast -w stop
rm -r "$KJS_QUERY_PG"
```
