# 运行与维护手册

本文面向部署和维护 easy-qfnu-kjs 的维护者。当前仓库已完成隔离环境部署、备份恢复、负载和浏览器复验，但**尚未切换生产域名、配置生产秘密或停止旧服务**。生产上线前先核对[上线待决清单](../specs/08-production/go-live-checklist.md)。

## 入口与日常使用

部署入口确定后，浏览器使用以下路径：

| 路径 | 用途 |
|---|---|
| `/` | 公开空教室查询：选择校区、教学楼、日期和起止大节，点击结果中的教室查看全天状态与占用详情 |
| `/screen` | 数据大屏：当前快照、状态分布、楼榜、周热力及最近 7 天查询热度 |
| `/admin/login`、`/admin` | 管理端：总览、运行记录、立即同步与取消、运营配置；需要管理员登录 |

管理端账号不是默认账号。登录会话固定 12 小时，过期后重新登录；管理员用户名、密码哈希或 `SESSION_SECRET` 变化会使旧会话失效。生产入口必须使用 HTTPS，生产环境保持 `ADMIN_COOKIE_SECURE=true`。

公开查询和大屏只读本地已发布快照，不直接访问教务。管理端原始错误和内部详情不向匿名用户开放；排障时不要把包含内部信息或凭据的日志粘贴到公开页面或工单。

## 部署前提

- 一台可运行 Docker Engine 与 Compose v2 的 Linux 主机；以下命令在仓库根目录执行，仓库示例路径为 `/opt/easy-qfnu-kjs`。
- 生产 Compose 包含 `db`、`backend`、`web` 三个服务。`backend` 和 `db` 只在内部网络，只有 `web` 发布宿主机入口。
- OCR 由独立的 ddddocr-fastapi 服务提供，生产 Compose **不内置 OCR 容器**。`OCR_BASE_URL` 必须是 `backend` 容器实际能访问的 HTTP(S) Base URL，不能带凭据、查询串或片段；若使用 `http://ocr:8000`，需确保 `ocr` 能从 Compose 网络解析并连通。
- 备份和定时器模板假设仓库在 `/opt/easy-qfnu-kjs`、运行用户为可访问 Docker 的 `kjs`；实际路径或用户不同时先修改模板和脚本环境变量。
- 构建镜像需要 `task`、Docker 和对应构建依赖；不安装 `task` 时可按[后端镜像](../specs/08-production/backend-image.md)和[前端镜像](../specs/08-production/web-image.md)中的 `docker build` 等价命令分别构建，前后端必须使用同一个发布标签。

## 首次部署

### 1. 构建或准备成对镜像

发布标签使用同一 Git 提交生成的同一个 `IMAGE_TAG`，不要覆盖已发布标签：

```sh
IMAGE_TAG="sha-$(git rev-parse --short=12 HEAD)"
IMAGE_TAG="$IMAGE_TAG" task images
```

两个镜像分别使用 `easy-qfnu-kjs-backend:${IMAGE_TAG}` 和 `easy-qfnu-kjs-web:${IMAGE_TAG}`。镜像内的 OCI revision 是完整 Git SHA，启动日志和 `/version.json` 可用于核对。

### 2. 准备生产配置

```sh
cp deploy/production.env.example deploy/.env.production
chmod 600 deploy/.env.production
```

逐项替换 `deploy/.env.production` 中的占位符，至少核对：

- `COMPOSE_PROJECT_NAME`、`IMAGE_TAG`、`BIND_ADDRESS`、`HTTP_PORT`、`KJS_SUBNET`；
- `POSTGRES_USER`、`POSTGRES_PASSWORD`、`POSTGRES_DB`，以及密码一致且主机为 `db` 的 `DATABASE_URL`；
- `ADMIN_USERNAME`、`ADMIN_PASSWORD_HASH`、至少 32 字节随机值的 `SESSION_SECRET`、`ADMIN_COOKIE_SECURE=true`；
- `JW_USERNAME`、`JW_PASSWORD`、`UPSTREAM_URL`、`OCR_BASE_URL`、OCR 与上游超时；
- `SYNC_ENABLED`、`SYNC_CRON`、`SYNC_TIMEOUT`、`SYNC_ALLOW_PARTIAL`、`UPSTREAM_INTERVAL`，以及需要限定时按需添加的 `SYNC_BUILDINGS`；
- `SNAPSHOT_RETENTION`、`ROOM_QUERY_RETENTION`、`PUBLIC_STALE_AFTER`、公开限流、`PUBLIC_TRUSTED_PROXIES`。

生成随机会话秘密和首次管理员密码哈希：

```sh
openssl rand -base64 32
task build
./backend/bin/kjs admin-hash
```

`admin-hash` 无回显读取密码并输出 bcrypt 哈希；也可在已构建的后端镜像中执行 `docker run --rm -it "easy-qfnu-kjs-backend:${IMAGE_TAG}" admin-hash`。不要把明文密码或哈希写入命令历史、提交记录或公开日志。首次部署完成后不要随意轮换 `SESSION_SECRET`，否则现有管理员会话全部失效。

`deploy/production.env.example` 中的 `SYNC_ENABLED=false` 是安全默认值。首次启用定时同步前按任务 8 清单确认采集范围、账号、OCR、调度和详情失败策略；单次人工触发同步不受 `SYNC_ENABLED` 限制。

### 3. 校验配置并启动

校验 Compose 展开配置：

```sh
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production config --quiet
```

使用外层代理终止 TLS 时，保持基础编排并把 `BIND_ADDRESS` 绑定到仅代理可访问的地址：

```sh
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production up -d --wait
```

使用 Nginx 直接终止 TLS 时，叠加 `compose.tls.yaml`，按 [TLS 文档](../deploy/tls/README.md)准备容器可读的完整证书链和私钥，再执行：

```sh
docker compose -f deploy/compose.production.yaml \
  -f deploy/compose.tls.yaml \
  --env-file deploy/.env.production config --quiet
docker compose -f deploy/compose.production.yaml \
  -f deploy/compose.tls.yaml \
  --env-file deploy/.env.production up -d --wait
```

后端启动时自动执行数据库迁移并校验已执行迁移的 checksum；迁移失败则拒绝继续启动。`migrate` 也可单独执行，但**不得修改已经部署过的迁移文件**，新增变更必须追加下一份迁移。

### 4. 首次验证

```sh
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production ps
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/version.json
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production exec backend /app/kjs version
```

端口和绑定地址不同时替换 `127.0.0.1:8080`。TLS 入口把地址替换为实际 HTTPS 域名或测试证书验证地址。预期 `healthz`、`readyz` 为 200，`version.json` 与后端版本的 `revision` 对应同一次构建。

再用浏览器或 `curl` 依次确认：公开查询能看到上下文和教室，管理员能登录、查看总览并退出，存在已发布快照时 `/screen` 显示同一快照。首次空库还没有已发布快照，公开查询显示暂无数据而不是伪造空闲列表；完成一次成功同步并发布后才会出现可查询数据。

## TLS 与反向代理

支持两条路径，详见 [deploy/tls/README.md](../deploy/tls/README.md)：

1. **Nginx 直接终止 TLS**：使用 `compose.tls.yaml`，只发布 HTTPS 端口，容器内继续监听 8080 供健康检查。
2. **外层代理终止 TLS**：基础 Compose 的 HTTP 入口只能绑定回环或代理内网，由外层代理终止 TLS 后转发。

外层代理必须保留原始 `Host`（含非标准端口），发送 `X-Forwarded-Proto: https` 和 `X-Forwarded-For`。`PUBLIC_TRUSTED_PROXIES` 至少包含内部 Compose 子网；使用外层代理时还要包含代理来源网段。后端只信任这些来源提供的转发头。协议、Host 或受信代理不一致会导致管理端写请求返回 403，或 Secure Cookie 无法按预期发送。

生产环境必须保持 `ADMIN_COOKIE_SECURE=true`，公网只提供 HTTPS。当前 Nginx 模板未默认开启 HSTS 或 HTTP→HTTPS 跳转；实际域名和入口方案确定后按上线清单配置并验证。

## 健康检查、日志与监控

- `GET /healthz`：进程存活，不依赖数据库查询；数据库不可用时仍可能返回 200。
- `GET /readyz`：本地服务与数据库就绪；数据库故障返回 503，不使用空列表伪装可用。
- `GET /nginx-health`：只表示 Nginx 存活。
- `/api/v1/context`：返回当前快照、发布时间、覆盖范围、`details_complete` 与 `is_stale`，适合检查数据新鲜度。
- `GET /api/v1/admin/overview` 与运行记录：需要管理员会话，用于查看同步阶段、失败与下一计划。

查看容器状态与最近日志：

```sh
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production ps
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production logs --tail=200 backend
```

日志为结构化输出，Compose 使用 `json-file` 轮转，单文件 10MB、保留 5 份。仓库没有内置指标或告警平台，也没有向外部发送通知；上线时需要把 `readyz`、备份新鲜度检查和数据较旧状态接入实际监控或巡检流程。

## 定时同步与运营配置

管理员可在 `/admin/config` 设置 OCR Base URL、同步楼栋、定时开关、cron 和上游请求间隔。生效优先级为：WebUI 已保存值、环境变量、代码默认值；`/admin/config` 会显示每个字段的来源。保存值持久化在 PostgreSQL，新任务和后续重启读取新值；运行中的任务继续使用启动时取得的配置。修改配置后刷新页面确认来源和校验结果，不要只改环境文件就假设已覆盖 WebUI 保存值。

定时表达式固定按 Asia/Shanghai 解释，不接受 `TZ=` 或 `CRON_TZ=`；默认 `SYNC_CRON=0 3 * * *`，开关默认关闭，开启后等待下一次计划，不在服务启动时立即全量运行。同一时刻只允许一轮同步，重复触发返回冲突或跳过；失败、取消、中断不会替换当前已发布快照。

维护命令（在容器内执行，读取同一份配置与数据库锁）：

```sh
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production exec backend /app/kjs sync status
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production exec backend /app/kjs sync once
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production exec backend /app/kjs sync cancel <run-id>
```

`sync once` 会等待整轮结束并输出运行编号，通常优先使用管理端“立即同步”并在页面观察进度；取消由数据库标记传达，其他进程通常在下一次一秒检查时响应。不要在已有任务运行时并行启动另一轮。

## 备份、保留与恢复

数据库备份、校验与宿主机 timer 模板的完整参数见 [deploy/backup/README.md](../deploy/backup/README.md)。每日备份模板默认 04:45（Asia/Shanghai）执行，备份目录 `/var/backups/easy-qfnu-kjs`，保留 7 天；模板**不会自动安装或启用**，需要维护者按实际路径和用户安装并首次手动触发验证。

手动备份和新鲜度检查：

```sh
KJS_ENV_FILE=/opt/easy-qfnu-kjs/deploy/.env.production \
KJS_BACKUP_DIR=/var/backups/easy-qfnu-kjs \
/opt/easy-qfnu-kjs/deploy/backup/backup.sh

KJS_BACKUP_DIR=/var/backups/easy-qfnu-kjs \
KJS_BACKUP_MAX_AGE_HOURS=26 \
/opt/easy-qfnu-kjs/deploy/backup/check-freshness.sh
```

备份成功会生成 `kjs-<UTC时间>.dump`、`.sha256`、`.ok` 和 `latest-success`。备份失败、空归档或提交前中断不会更新 `latest-success`，也不会清理旧成功备份；只有新备份完整提交后才按保留天数清理旧三件套。保留策略与部署秘密分开保管，备份目录不要和 `.env.production` 放在同一目录。仓库不提供异地复制或备份加密；如需异地保存，由运维另行实现并验证。

恢复是独立的高影响操作，不随镜像回退自动执行。确需恢复时：

1. 取得用户对目标环境、备份文件和恢复窗口的明确授权；生产恢复先停止写入服务，保留当前状态与回退方案。
2. 确认 `.dump`、`.sha256`、`.ok` 齐全且校验一致；数据库归档不包含部署秘密，目标环境需单独提供数据库连接、管理员、会话、教务、OCR 和代理配置。
3. 仅对已存在的目标数据库执行显式恢复。脚本要求 `--project`、`--database` 和完全匹配的 `--confirm PROJECT:DB`；默认拒绝生产项目名，恢复生产还必须显式设置 `KJS_RESTORE_ALLOW_PRODUCTION=YES`。示例参数见 [deploy/backup/README.md](../deploy/backup/README.md)。
4. 恢复后核对迁移版本、活动快照编号、公开 context 与一次空闲查询，再启动服务并验证管理员重新登录与同步配置。`pg_restore` 成功不等于应用恢复完成。

## 升级、回退与迁移兼容性

发布和回退都以**成对镜像标签**为单位：

1. 记录当前 `IMAGE_TAG`、完整 Git revision 和备份状态；升级前先完成一次成功备份并用新鲜度检查确认。
2. 从目标提交构建或取得新的前后端镜像，使用新的唯一 `IMAGE_TAG`，不得覆盖旧标签。
3. 更新 `deploy/.env.production` 中的 `IMAGE_TAG`，执行 `docker compose ... up -d --wait`。后端启动自动运行迁移；检查 `version`、`/readyz`、公开查询、管理端和大屏。
4. 需要回退时，把 `IMAGE_TAG` 改回上一组成对标签并执行 `up -d --wait`，确认服务和数据可读。

数据库迁移是**向前执行**的：仓库没有 down migration，已执行的迁移文件受 checksum 保护，不能通过修改旧 SQL 回退。应用镜像回退前必须确认上一版后端能兼容当前数据库 schema；跨过不兼容迁移的发布不能只靠改镜像标签解决，需要另行评审或恢复备份。数据库恢复是独立高影响操作，不包含在镜像回退流程中，必须按上节单独授权执行。

回退触发条件（出现任一项时停止继续放量，先确认影响范围）：新版本迁移失败或 checksum 不一致；`readyz` 持续非 2xx、关键接口持续 5xx；发布后出现新旧快照混读或数据明显错误；同步无法启动/取消且旧快照不可用；或安全配置导致管理员会话、Cookie、CSRF 行为异常。单纯某一轮上游采集失败或数据较旧，先按“运行失败但旧快照仍可查询”处理，不直接触发应用回退。

## 常见故障

| 现象 | 排查与处理 |
|---|---|
| `/readyz` 返回 503 | 查看 `db` 健康状态、数据库连接配置和 `backend` 日志；数据库不可用时查询接口失败是正确的，不要伪造空数据 |
| 公开查询返回 `429 rate_limited` | 检查来源地址和限流配置；受信代理配置错误可能让所有用户共用代理 IP。按容量评估调整 `PUBLIC_RATE_LIMIT_PER_MINUTE`、`PUBLIC_RATE_LIMIT_BURST` 与 `PUBLIC_TRUSTED_PROXIES` |
| 页面显示数据较旧 | 检查最近一次同步是否成功、OCR 是否可达、账号会话和定时开关；旧快照仍可查询，修好后重新同步 |
| 管理端登录后很快 401 | 会话默认 12 小时到期，或管理员身份/`SESSION_SECRET` 变化使会话失效；重新登录并检查是否误改秘密 |
| 管理操作返回 403 | 检查是否经 HTTPS、Host 是否保留原始端口、`X-Forwarded-Proto` 与 `PUBLIC_TRUSTED_PROXIES` 是否匹配；不要关闭 Secure Cookie 规避问题 |
| 启动报 migration checksum mismatch | 停止发布，不得修改已执行迁移或手工删除 `schema_migrations` 记录；核对镜像/备份并走恢复或修复评审 |
| 同步报冲突或一直运行 | 查看管理端运行详情；等待终态或带 CSRF 执行取消。跨进程锁防止并行，取消在下次检查生效 |
| OCR 或上游失败 | 核对 `OCR_BASE_URL`、网络、凭据和运行错误码；失败轮次不会替换已发布快照，必要时降低频率后重试 |
| 磁盘空间不足 | 检查快照/查询事件保留期、备份目录和容器日志；不要在服务运行时手工删除活动快照或数据库文件 |

## 未自动化事项与边界

- 仓库不自动安装 systemd timer、不发送告警、不做异地备份或证书续期。
- 不自动切换生产域名、路由、证书、生产秘密或停止旧服务；这些动作必须先由用户明确授权。
- 真实教务首次全量、生产 OCR 连续运行和真实生产恢复尚未执行；验收使用合成假上游和隔离 PostgreSQL。
- 运行摘要的长期清理尚未实现，生产需按实际磁盘与合规要求决定保留方式；`SNAPSHOT_RETENTION` 和 `ROOM_QUERY_RETENTION` 只控制对应数据。
