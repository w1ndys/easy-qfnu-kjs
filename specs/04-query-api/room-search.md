# 空闲查询房名关键词

## 已实现的参数

`GET /api/v1/rooms/available` 增加可选参数 `q`，按来源房名进行字面包含匹配：

- 省略或空字符串表示不按房名过滤。
- 最多 80 个 Unicode 字符；超长、包含 NUL 或重复参数返回 `400 invalid_argument`。
- 大小写不敏感，按字面包含匹配，不把 `%`、`_` 解释为 SQL 通配符，也不按正则解释。
- 与现有 `snapshot_id`、`date`、`building_id`/`campus_id`、节次范围条件共同生效；结果顺序和来源身份字段不变。

实现位于 `backend/internal/api/query.go` 的参数校验与 `backend/internal/store/query.go` 的 SQL 过滤。

## 本地验收

按[单大节空闲教室查询](available-rooms.md#本地验收)加载固定样本。样本校区 `2026-12-07` 的 `01-02` 原本返回测试教学楼 `101` 和测试实验楼 `301`：

```sh
KJS_API=http://127.0.0.1:18080/api/v1
KJS_SNAPSHOT=74980120-5200-4000-8000-000000000001
KJS_SEARCH="$KJS_API/rooms/available?snapshot_id=$KJS_SNAPSHOT&campus_id=A&date=2026-12-07&block=0102"
curl -s "$KJS_SEARCH&q=10"
curl -s "$KJS_SEARCH&q=30"
curl -s "$KJS_SEARCH&q=0"
curl -s "$KJS_SEARCH&q=%25"
curl -s "$KJS_SEARCH&q=_"
```

| 请求 | 预期结果 |
|---|---|
| `q=10` | 只有 `101` |
| `q=30` | 只有 `301` |
| `q=0` | `101` 和 `301` |
| `q=%25` | 空数组，百分号按字面处理 |
| `q=_` | 空数组，下划线按字面处理 |

自动化测试覆盖正常包含、范围条件组合、空关键词、80/81 字符边界、NUL 和重复参数：

```sh
cd backend
TEST_DATABASE_URL='postgres://<test-user>@127.0.0.1:<port>/<test-db>?sslmode=disable' \
  go test -race -count=1 ./internal/api -run TestAvailableRooms
```
