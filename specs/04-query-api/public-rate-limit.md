# 公开查询限流与受信代理

## 已实现的行为

- 仅对 `/api/v1/` 开头的公开查询路由限流；`/healthz`、`/readyz` 以及 `/api/v1/admin/` 管理路由不消耗公开额度（管理登录有独立限流，见 [管理端第一刀](../06-admin/first-slice.md)）。
- 按来源地址使用令牌桶，默认每来源每分钟 60 次、突发 10 次，可配置：

| 环境变量 | 默认值 | 含义 |
|---|---|---|
| `PUBLIC_RATE_LIMIT_PER_MINUTE` | `60` | 每个来源地址每分钟恢复的请求数，必须为正整数 |
| `PUBLIC_RATE_LIMIT_BURST` | `10` | 每个来源地址的短时突发容量，必须为正整数 |
| `PUBLIC_TRUSTED_PROXIES` | 空 | 逗号分隔的受信代理 IP 或 CIDR；支持 IPv4 与 IPv6 |

- 超限返回 `429 rate_limited`，响应头 `Retry-After` 为正整数秒，提示至少等待时间；业务响应格式不变。
- 默认最多保留 10000 个来源桶；每 10 分钟阈值触发空闲清理，删除超过 10 分钟未访问的来源；容量满时先清理空闲桶，再淘汰最久未访问的来源，避免地址键无限增长。
- 来源地址解析规则：
  - 直接对端不在 `PUBLIC_TRUSTED_PROXIES` 中时，忽略 `X-Forwarded-For` 和 `X-Real-IP`，以直接对端地址限流。
  - 直接对端受信时，优先按 `X-Forwarded-For` 从右向左跳过受信代理，取第一个非受信地址；全部受信时取最左地址；无有效转发头时回退到 `X-Real-IP`，再回退到直接对端。

实现位于 `backend/internal/api/ratelimit.go`，配置校验位于 `backend/internal/config/config.go`，服务入口 `backend/cmd/kjs/main.go` 将限流中间件包在公开路由外层。

## 本地验收

以默认配置启动服务时，同一来源地址前 10 次 `/api/v1/` 请求正常返回，第 11 次在令牌未恢复前返回 `429`：

```sh
for i in $(seq 1 11); do
  curl -s -o /dev/null -w '%{http_code} retry=%header{retry-after}\n' \
    'http://127.0.0.1:18080/api/v1/context'
done
```

前 10 次应出现 `200`；超限行应为 `429 retry=1`（具体秒数取决于令牌恢复时间，至少为 1）。

自动化测试覆盖突发额度、等待后恢复、不同来源互不影响、未受信来源伪造转发头无效、受信代理与多级代理链、`X-Real-IP` 回退、健康探针不限流、空闲清理和容量淘汰：

```sh
cd backend
go test -race -count=1 ./internal/api -run TestPublicRateLimit
go test -count=1 ./internal/config -run TestScheduling
```
