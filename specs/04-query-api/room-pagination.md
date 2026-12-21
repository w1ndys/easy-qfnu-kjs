# 空闲教室分页

## 已实现的参数与响应

`GET /api/v1/rooms/available` 增加可选分页参数：

| 参数 | 默认值 | 含义 |
|---|---|---|
| `page` | `1` | 页码，必须为大于等于 1 的整数 |
| `page_size` | `20` | 每页数量，必须为 1 到 100 的整数 |

成功响应 `data` 包含 `items`、`page`、`page_size`、`total`。`total` 是符合当前日期、节次、地点和房名关键词条件的总数；`items` 是当前页数据，排序仍按楼编号和上游房间编号保持稳定。`count` 与当前页数据在同一只读 `REPEATABLE READ` 事务中查询。请求页码超过末页时返回空 `items` 和真实 `total`。

非法页码、非法每页数量、超长房名关键词、重复参数或未知参数返回 `400 invalid_argument`。

## 本地验收

按[单大节空闲教室查询](available-rooms.md#本地验收)加载固定样本。样本校区 `2026-12-07` 的 `01-02` 共返回 `101` 和 `301` 两间：

```sh
KJS_API=http://127.0.0.1:18080/api/v1
KJS_SNAPSHOT=74980120-5200-4000-8000-000000000001
KJS_PAGE="$KJS_API/rooms/available?snapshot_id=$KJS_SNAPSHOT&campus_id=A&date=2026-12-07&block=0102"
curl -s "$KJS_PAGE"
curl -s "$KJS_PAGE&page_size=1"
curl -s "$KJS_PAGE&page_size=1&page=2"
curl -s "$KJS_PAGE&page_size=1&page=3"
curl -i "$KJS_PAGE&page_size=101"
```

| 请求 | 预期结果 |
|---|---|
| 不传分页参数 | `page=1`、`page_size=20`、`total=2`，`items` 含 `101`、`301` |
| `page_size=1` | `items` 只含 `101`，`page=1`、`total=2` |
| `page_size=1&page=2` | `items` 只含 `301`，`page=2`、`total=2` |
| `page_size=1&page=3` | `items=[]`、`page=3`、`total=2` |
| `page_size=101` | `400 invalid_argument` |

自动化测试覆盖默认分页、指定页大小、跨页顺序、超过末页、关键词与分页组合及非法分页参数：

```sh
cd backend
TEST_DATABASE_URL='postgres://<test-user>@127.0.0.1:<port>/<test-db>?sslmode=disable' \
  go test -race -count=1 ./internal/api -run TestAvailableRooms
```
