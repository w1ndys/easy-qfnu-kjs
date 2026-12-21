# 教室占用详情查询

## 已实现的接口

`GET /api/v1/rooms/details` 从指定已发布快照读取一间教室在指定日期、大节的本地占用详情。

| 参数 | 必填 | 含义 |
|---|---|---|
| `snapshot_id` | 是 | 空闲结果和全天状态所属的快照编号 |
| `date` | 是 | 北京时间日历日期 `YYYY-MM-DD` |
| `building_id` | 是 | 包含来源校区和来源楼的楼栋编号 |
| `upstream_room_id` | 是 | 所属楼栋内的上游房间编号 |
| `block` | 是 | 当日目录中的大节编码，例如 `0304` |

成功响应的 `data` 包含身份字段和对应格结果：

```json
{
  "data": {
    "building_id": "WyJBIiwiQjEiXQ",
    "campus_name": "样本校区",
    "building_name": "测试教学楼",
    "upstream_room_id": "R1",
    "room_name": "101",
    "date": "2026-12-07",
    "block": "0304",
    "state": "teaching",
    "detail_status": "ready",
    "records": [
      {"course": "合成课程A", "raw_weeks": "1-5,7-16", "time_flag": "单双周"},
      {"course": "合成课程B", "raw_weeks": "2-16", "time_flag": "双周"}
    ]
  },
  "meta": {
    "snapshot_id": "74980120-5200-4000-8000-000000000001",
    "request_id": "5c4bd17b-8a45-4c2a-8e5c-8a3e90f45557"
  }
}
```

`state` 是矩阵格状态，`detail_status` 是该格详情状态：

- `ready`：`records` 返回确认公开的字段。每条记录只包含 `course`（课程）、`raw_weeks`（原始周次）、`time_flag`（时间标志）；缺失字段省略，不返回申请人、任课教师、备注、来源页“时间”或其他内部字段。
- `empty`：上游成功返回了有效空详情，`records` 为空数组。
- `unavailable`：详情采集失败，`records` 为空数组，不返回来源错误。
- `not_applicable`：矩阵格为空闲，无需详情，`records` 为空数组。

没有已发布数据返回 `409 no_published_data`；指定版本已清理、不存在或仍为候选返回 `410 snapshot_expired`；日期超出覆盖范围返回 `422 date_out_of_coverage`；大节不在当日目录返回 `422 invalid_block`；楼栋、房间或该日期该大节的观测不存在返回 `404 not_found`。非法或重复参数返回 `400 invalid_argument`。请求超时或数据库连接故障返回 `503 storage_unavailable`。

## 本地验收

按[单大节空闲教室查询](available-rooms.md#本地验收)加载 `backend/internal/api/testdata/available_rooms.sql`。样本中：

- 样本校区测试教学楼 `101`，`2026-12-07` 的 `01-02` 为空闲（`not_applicable`），`03-04` 为占用且 `ready`，包含两条记录。
- 同一楼 `102` 的 `01-02` 为占用且 `unavailable`。
- 测试实验楼 `301` 的 `03-04` 为占用且 `empty`。
- 测试教学楼 `103` 的 `01-02` 为未知、`empty`；`104` 的 `03-04` 缺观测，返回 `404`。

```sh
KJS_API=http://127.0.0.1:18080/api/v1
KJS_SNAPSHOT=74980120-5200-4000-8000-000000000001
KJS_DETAILS="$KJS_API/rooms/details?snapshot_id=$KJS_SNAPSHOT&date=2026-12-07"
curl -s "$KJS_DETAILS&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R1&block=0304"
curl -s "$KJS_DETAILS&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R2&block=0102"
curl -s "$KJS_DETAILS&building_id=WyJBIiwiQjIiXQ&upstream_room_id=R1&block=0304"
curl -i "$KJS_DETAILS&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R4&block=0304"
curl -i "$KJS_DETAILS&building_id=WyJBIiwiQjEiXQ&upstream_room_id=R1&block=0506"
```

自动化测试同时覆盖重复加载、多记录投影、个人信息不泄露、四种详情状态、缺观测、无效大节、覆盖范围外、候选快照、已替换快照和清理后快照。

```sh
cd backend
TEST_DATABASE_URL='postgres://<test-user>@127.0.0.1:<port>/<test-db>?sslmode=disable' \
  go test -race -count=1 ./internal/api -run TestRoomDetails
```
