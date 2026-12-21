# 教室全天状态查询

## 已实现的接口

`GET /api/v1/rooms/day` 从指定已发布快照读取一间教室在所选日期的全天状态。

| 参数 | 必填 | 含义 |
|---|---|---|
| `snapshot_id` | 是 | 空闲结果所属的快照编号 |
| `date` | 是 | 北京时间日历日期 `YYYY-MM-DD`，必须落在该快照覆盖范围内 |
| `building_id` | 是 | 目录和空闲结果中的楼栋编号，包含来源校区和来源楼两段身份 |
| `upstream_room_id` | 是 | 空闲结果中的上游房间编号。只在所属楼栋内有意义，不按房名或跨楼唯一性推断 |

已有的 `/api/v1/rooms/available` 返回 `building_id` 和 `upstream_room_id`，调用方把这两个值连同同一快照编号和查询日期原样传给本接口即可定位结果对应的教室，无需新增本地房间编号。接口草案中的单独 `room_id` 没有对应的数据库标识，因此没有采用。

响应中的 `data.blocks` 取该日期对应星期的大节目录，按 `start_time`、`code` 排序。目录中每个大节都有一项；该房间在该大节没有观测行时，`state` 为 `missing`，不是空闲。已观测格返回数据库中保存的状态分类：

- `free`：空闲。
- `teaching`、`borrowed`、`locked`、`exam`、`fixed_change`、`temporary_change`、`cross_mode`、`compound`：已识别的占用状态。
- `unknown`：未知。
- `missing`：目录存在但该房间在该日期、大节没有观测行。

本接口只返回全天状态，不返回课程、教师、申请人等占用详情。

成功响应示例：

```json
{
  "data": {
    "building_id": "WyJBIiwiQjEiXQ",
    "campus_name": "样本校区",
    "building_name": "测试教学楼",
    "upstream_room_id": "R1",
    "room_name": "101",
    "date": "2026-12-07",
    "blocks": [
      {"code": "0102", "sections": [1, 2], "start_time": "08:00", "end_time": "09:30", "state": "free"},
      {"code": "0304", "sections": [3, 4], "start_time": "10:00", "end_time": "11:30", "state": "teaching"}
    ]
  },
  "meta": {
    "snapshot_id": "74980120-5200-4000-8000-000000000001",
    "request_id": "cd668c28-23a9-4493-9d98-2b95510bf070"
  }
}
```

重复或未知参数、格式错误的编号或日期返回 `400 invalid_argument`。没有已发布数据返回 `409 no_published_data`；指定版本已清理、不存在或仍为候选返回 `410 snapshot_expired`；日期超出覆盖范围返回 `422 date_out_of_coverage`；指定楼栋内没有该上游房间编号返回 `404 not_found`。请求超时或数据库连接故障返回 `503 storage_unavailable`。

## 本地验收

按[单大节空闲教室查询](available-rooms.md#本地验收)启动临时 PostgreSQL 和 Go 服务，并加载 `backend/internal/api/testdata/available_rooms.sql`。以下命令假设服务监听 `127.0.0.1:18080`。

```sh
KJS_API=http://127.0.0.1:18080/api/v1
KJS_SNAPSHOT=74980120-5200-4000-8000-000000000001
KJS_DAY="$KJS_API/rooms/day?snapshot_id=$KJS_SNAPSHOT&date=2026-12-07"
curl -s "$KJS_DAY&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R1"
curl -s "$KJS_DAY&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R2"
curl -s "$KJS_DAY&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R3"
curl -s "$KJS_DAY&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R4"
curl -s "$KJS_DAY&building_id=WyJCIiwiQjEiXQ&upstream_room_id=R1"
curl -s "$KJS_API/rooms/day?snapshot_id=$KJS_SNAPSHOT&date=2026-12-08&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R1"
curl -i "$KJS_DAY&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R999"
```

| 请求 | 预期结果 |
|---|---|
| 样本校区测试教学楼 `101`，`2026-12-07` | `200`，两个大节：`01-02` 空闲，`03-04` 占用（原状态 `teaching`） |
| 同一楼 `102`，`2026-12-07` | `200`，`01-02` 占用，`03-04` 缺观测 |
| 同一楼 `103`，`2026-12-07` | `200`，`01-02` 未知，`03-04` 缺观测 |
| 同一楼 `104`，`2026-12-07` | `200`，两个大节都为缺观测 |
| 另一校区测试教学楼 `201`，`2026-12-07` | `200`，`room_name` 为 `201`、校区为 `另一校区`；`01-02` 空闲，`03-04` 缺观测。与 `101` 使用同一 `upstream_room_id=R1`，但身份独立 |
| 测试教学楼 `101`，`2026-12-08` | `200`，只返回周二目录的两个大节中的 `01-02`，状态为缺观测 |
| 不存在的房间 `R999` | `404 not_found` |

自动化测试：

```sh
cd backend
TEST_DATABASE_URL='postgres://<test-user>@127.0.0.1:<port>/<test-db>?sslmode=disable' \
  go test -race -count=1 ./internal/api -run TestRoomDay
```

测试同时覆盖无快照、候选版本、已替换但未清理版本、清理后版本、跨校区同号房间、覆盖范围外和非法参数。
