# 08 隔离 Compose 容器链路演练

状态：已执行并完成清理，待用户验收。对应任务 3、O04。

## 隔离环境

演练使用独立项目 `kjs-drill`、独立内部子网 `172.31.251.0/24`、独立 PostgreSQL 命名卷和本机入口 `127.0.0.1:18090`。环境文件为未跟踪的 `deploy/.env.drill`，不包含真实教务、域名或生产秘密。

演练通过 `deploy/compose.drill.yaml` 叠加一个仅内部可见的 `fake-upstream`：

- 固定 `python:3.12-slim`；
- 同一端口提供合成学校 HTTP 接口与 `/ocr`；
- 不映射宿主机端口；
- 生产 `compose.production.yaml` 不包含该服务，只有演练显式叠加。

假上游返回一所校区、一栋格物楼、两间教室、单周和一个大节：101 空闲，102 第一天占用并带一条合成详情。详情响应延迟 1.2 秒，用于取消竞态演练。

## 发现并修复

Nginx 最初使用 `$host` 转发 Host，丢失了非标准入口端口 `18090`，后端同源校验将 `http://127.0.0.1:18090` 判为跨站并返回 403。已改为 `$http_host`，保留浏览器请求的原始 Host 和端口；标准 80/443 与非标准入口均可正确通过 Origin 校验。

## 实际链路

1. 空库首次启动：自动执行 5 个迁移，`snapshots=0`、`active_snapshot=0`、`sync_runs=0`。
2. 网络端口：仅 Web 发布 `127.0.0.1:18090 -> 8080`；后端、数据库、假上游都只在内部网络。三项生产服务达到 healthy。
3. 管理登录：经 Web 调用登录接口返回 200，设置 HttpOnly 会话 Cookie 并返回 CSRF token。
4. 手动同步：带 Cookie、Origin 和 CSRF 触发假上游同步；矩阵 `1/1`、详情 `1/1`、失败 0，终态 `succeeded / published`。
5. 公开查询：
   - `/api/v1/context` 返回已发布快照、详情完整且非旧数据；
   - `/api/v1/catalog` 返回校区 1 的格物楼和单周 0102 大节；
   - `/api/v1/rooms/available` 返回空闲教室 101；
   - `/api/v1/rooms/day` 返回教室 102 在 0102 为 `teaching`。
6. 取消：再次触发运行并立即取消，运行终态 `cancelled`、阶段 `details`、取消请求为 true；公开 context 的已发布快照编号保持不变。
7. 整组重启：执行 `down`（不删除卷）后再 `up -d --wait`；快照编号不变，空闲查询仍返回 101，重启前管理员会话访问 overview 仍为 200。
8. 管理注销：无 CSRF 注销返回 403；有效 CSRF 注销返回 200；旧会话访问 overview 返回 401；匿名触发同步返回 401。
9. 清理：执行 `down -v --remove-orphans` 后，`kjs-drill` 的容器、网络和 PostgreSQL 卷均不存在。未操作其他 Compose 项目、legacy 仓库、legacy 容器/卷/网络或生产服务。

## 复现命令

```sh
cp deploy/production.env.example deploy/.env.drill
# 编辑 IMAGE_TAG、合成数据库/管理员/教务凭据、端口和独立 KJS_SUBNET
docker compose \
  -f deploy/compose.production.yaml \
  -f deploy/compose.drill.yaml \
  --env-file deploy/.env.drill \
  up -d --wait

# 执行登录、CSRF、同步、公开查询、取消、重启和注销检查

docker compose \
  -f deploy/compose.production.yaml \
  -f deploy/compose.drill.yaml \
  --env-file deploy/.env.drill \
  down -v --remove-orphans
```

第二次取消演练需要让假上游详情请求保持约 1.2 秒延迟，以稳定观察运行中取消；正常成功同步仍能在该延迟下发布完成。
