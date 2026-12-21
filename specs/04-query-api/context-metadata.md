# 上下文数据新鲜度元数据

## 已实现的接口字段

`GET /api/v1/context` 在 `data.has_data=true` 时除 `meta.snapshot_id` 外返回：

| 字段 | 含义 |
|---|---|
| `synced_at` | 当前快照的发布时间 `published_at`，UTC RFC3339 |
| `details_complete` | 当前快照是否完整采集占用详情，来自 `snapshots.details_complete` |
| `is_stale` | 发布时间距现在是否**超过**陈旧阈值 |

没有已发布快照时仍只返回 `{"has_data":false}`，不附带伪造的同步时间或状态字段。

陈旧阈值通过 `PUBLIC_STALE_AFTER` 配置，默认 `168h`（7 天 / 1 周）。只有 `now - published_at > threshold` 才标记 `is_stale=true`，恰好等于 1 周不算旧数据。缺少发布时间时不标记为较旧。

## 本地验收

使用合成样本加载后，`curl -s http://127.0.0.1:18080/api/v1/context` 应包含 `synced_at`、`details_complete=true`、`is_stale=false`。

将样本快照发布时间改为 8 天前且 `details_complete=false` 后，应返回 `details_complete=false`、`is_stale=true`；改为 6 天前且详情完整后应为 `is_stale=false`、`details_complete=true`。自动化测试覆盖恰好 7 天、超过 7 天和空发布时间边界。

```sh
cd backend
TEST_DATABASE_URL='postgres://<test-user>@127.0.0.1:<port>/<test-db>?sslmode=disable' \
  go test -race -count=1 ./internal/api -run 'TestContextMetadata|TestStaleThreshold'
```
