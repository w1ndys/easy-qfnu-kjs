# 后端同步：运行与验证

本文记录后端采集与本地存储。只读 API 的最新接口和本地样本验收命令见[单大节空闲教室查询](../specs/04-query-api/available-rooms.md)。

## 已实现

- Go `net/http` + CookieJar 直登；JPEG 验证码、encoded、受保护首页验证；首页周次、当前学期与节次模式读取。
- 北京时间采样日期与首页周次倒推第一教学周周一，固定采集当前周至学期末；当前周包含整周七天。跨午夜重新采样，不从周次下拉上限推断学期长度。
- 可按楼名或楼编号限定同步范围。后端自动遍历教务目录并传递上游要求的来源校区 ID。按楼、按单周采集整个矩阵，大节与时间从实际表头解析，不写死五大节。房名和楼名原文保留，便于后续按名称模糊查询。
- 全部矩阵完成后，为有内容的格子按目标周采集详情；空白格不访问借用入口。详情有效空、失败、不适用分开保存；未知状态不解释为空闲。
- 按记录保存教室状态、教室、时间、节次、周次、时间标志、备注、申请人、课程和任课教师等详情字段。考试页的监考人等附加字段也随通过结构验证的记录保存。原始课程周次照样保存，不跨周复用。这些是内部采集数据；当前没有公共详情接口，公开展示字段后续设计。不保存原始 HTML、验证码、账号或会话；字段内容不写日志。
- PostgreSQL 批量写入候选快照；整轮校验后在短事务内切换 `active_snapshot`。失败、取消、中断和失锁均保持上次快照可用。首次失败不会产生伪造空闲数据。
- PostgreSQL 会话级 advisory lock 避免跨进程重叠；持锁连接每秒检查健康和取消标记，失锁取消采集；发布使用同一持锁连接。命令重复触发返回冲突，定时忙时跳过。进程启动仅在取得锁后收敛遗留任务为 interrupted，不续跑。
- 命令行单次同步、状态与取消；可配置北京时间 cron，默认关闭。提供存活/就绪探针、配置校验、带锁及校验值的迁移、结构化日志及运行进度。

## 版本

本轮实际环境为 Go 1.26.10、PostgreSQL 18.7。Go 依赖固定于 `backend/go.mod`/`go.sum`：goquery 1.14.0、pgx 5.13.0、cron/v3 3.0.1。前端尚未初始化，Node.js/前端依赖未锁定。

## 本地启动

需要 Go、PostgreSQL 和 [Go Task](https://taskfile.dev/installation/)。Docker 可用时用 `task dev-db` 启动独立的本地开发数据库；编排文件内密码仅供本机开发，端口绑定 127.0.0.1。

```sh
cp .env.example .env
# 编辑 .env，填入本地 PostgreSQL 连接；真实凭据只放在未跟踪的配置中。
set -a
. ./.env
set +a
task build
./backend/bin/kjs migrate
./backend/bin/kjs serve
```

程序读取环境变量，不自行加载 dotenv；shell 读取的 `.env` 值应按 shell 语法引用。自动迁移成功后才启动 HTTP。`migrate` 可单独执行，也会校验已执行 SQL 的 checksum；不要修改已经部署执行的迁移，新增下一份迁移。

```sh
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
./backend/bin/kjs sync status
./backend/bin/kjs version
```

`version` 输出构建版本、Git SHA 与 UTC 构建时间，不需要数据库或教务配置。`healthz` 表示进程存活；数据库不可用时 `readyz` 返回 503。HTTP 另提供读取已发布快照的[单大节空闲教室查询](../specs/04-query-api/available-rooms.md)。

`kjs probe http://127.0.0.1:8080/readyz` 对本地 HTTP 探针执行一次 GET，仅 2xx 返回成功；该命令供无 shell 的容器镜像健康检查使用，不读取应用配置。

## 同步配置

完整样例见仓库根 `.env.example`。

| 变量 | 默认值/含义 |
|---|---|
| `DATABASE_URL` | 必填，PostgreSQL 连接；不回退到隐式本机库 |
| `HTTP_ADDR` | `127.0.0.1:8080` |
| `UPSTREAM_URL` | `http://zhjw.qfnu.edu.cn` |
| `JW_USERNAME` / `JW_PASSWORD` | 同步必填，不通过命令行传密码 |
| `OCR_BASE_URL` | 同步必填。填写 ddddocr-fastapi 服务的 Base URL，例如 `http://127.0.0.1:8000` |
| `SYNC_BUILDINGS` | 可选，逗号分隔的精确楼名或楼编号，如 `格物楼`。为空时同步上游目录的全部楼 |
| `UPSTREAM_INTERVAL` | `1s`，单并发，全局请求启动间隔；包括登录、验证码、重试、恢复与重定向 |
| `UPSTREAM_TIMEOUT` | `30s`，单个 HTTP 请求超时 |
| `OCR_TIMEOUT` | `15s`，单次 OCR 调用超时 |
| `SYNC_TIMEOUT` | `24h`，每轮最大运行时长，可调整；不是已测得的全量耗时保证 |
| `SYNC_ENABLED` | `false`；单次维护命令不受此开关限制 |
| `SYNC_CRON` | `0 3 * * *`，Asia/Shanghai；开启后等下一次计划，不在启动时立即全量 |
| `SYNC_ALLOW_PARTIAL` | `false`；详情失败时默认不发布。显式 true 才允许完整矩阵带 unavailable 详情发布 |
| `SNAPSHOT_RETENTION` | `24h`；清理旧快照和失败候选，排除当前快照与活动轮次 |
| `ROOM_QUERY_RETENTION` | `2160h`（90 天）；清理大屏查询热度使用的空教室查询事件 |

`OCR_BASE_URL`、`SYNC_BUILDINGS`、`SYNC_ENABLED`、`SYNC_CRON` 和 `UPSTREAM_INTERVAL` 可由管理员在 WebUI 保存覆盖；优先级为 WebUI 保存值、环境变量、代码默认值。其余启动参数和教务凭据不由 WebUI 编辑。

### 公开查询限流

公开查询路由 `/api/v1/` 默认按来源地址每分钟 60 次、突发 10 次限流，超限返回 `429 rate_limited` 与 `Retry-After` 秒数；`/healthz`、`/readyz` 不限流。默认最多保留 10000 个来源桶，空闲 10 分钟清理，容量满时先清理空闲再淘汰最久未访问来源。只信任 `PUBLIC_TRUSTED_PROXIES` 中的代理来源，未受信任来源的 `X-Forwarded-For`、`X-Real-IP` 无效。详见[公开查询限流与受信代理](../specs/04-query-api/public-rate-limit.md)。

```sh
PUBLIC_RATE_LIMIT_PER_MINUTE=60
PUBLIC_RATE_LIMIT_BURST=10
# 逗号分隔的 IP 或 CIDR，例如 127.0.0.1,10.0.0.0/8
PUBLIC_TRUSTED_PROXIES=
PUBLIC_STALE_AFTER=168h
```

`PUBLIC_STALE_AFTER` 默认 `168h`（1 周）；发布时间距现在超过该阈值时，`/api/v1/context` 返回 `is_stale=true`。Context 同时返回 `synced_at` 与 `details_complete`，见[上下文数据新鲜度元数据](../specs/04-query-api/context-metadata.md)。

### 管理端登录与只读总览

管理端需要同时配置 `ADMIN_USERNAME`、`ADMIN_PASSWORD_HASH` 与 `SESSION_SECRET`（至少 32 字节）；否则登录不可用且没有默认账号。使用 `./backend/bin/kjs admin-hash` 从终端无回显读取密码并生成 cost 12 的 bcrypt 哈希。`ADMIN_COOKIE_SECURE` 默认 `false`，HTTPS 生产部署应设为 `true`。登录页为 `/admin/login`，只读总览为 `/admin`，运行记录为 `/admin/runs`；总览和详情提供受会话与 CSRF 保护的立即同步/取消操作，复用现有同步执行器与锁。详细行为、接口与验收见[最小管理端第一刀](../specs/06-admin/first-slice.md)、[运行记录只读列表与详情](../specs/06-admin/runs.md)和[手动同步与取消](../specs/06-admin/manual-sync.md)。

限定楼不存在或匹配多处时整轮失败，避免误采其他楼。房间使用“来源校区 + 来源楼 + 上游房号”身份，不按名称合并或擅自跨校区去重。保留所有返回房间，不按办公室/实验室名称过滤。遇到尚无实测结构的零房间矩阵时保守失败，不用猜测的空结果清空本地数据。

### 配置独立 OCR 服务

运行 [ddddocr-fastapi](https://github.com/sml2h3/ddddocr-fastapi) 后，将 `OCR_BASE_URL` 设为后端能访问的地址。Go 服务跑在宿主机时可填 `http://127.0.0.1:8000`（端口由 OCR 容器映射）。两个容器在同一 Docker 网络时可填 `http://ocr:8000`，其中 `ocr` 是服务名。后端自动追加 `/ocr`，上传 Base64 图片表单并读取 JSON 的 `data`。OCR 请求只携带验证码图片。

管理端登录后可在 `/admin/config` 配置 OCR Base URL、同步范围、定时和频率。保存值持久化到 PostgreSQL，新任务使用新值，运行中任务保持启动时配置。详见[运营配置](../specs/06-admin/config.md)。

### 维护命令

先配置账号和 `OCR_BASE_URL`。只运行格物楼时，指定 `SYNC_BUILDINGS=格物楼`。

```sh
./backend/bin/kjs sync once
./backend/bin/kjs sync status
./backend/bin/kjs sync cancel <run-id>
```

`once` 输出本轮 UUID，任务结束后退出；`status` 输出当前快照和最近 20 轮的 JSON，含阶段、矩阵/详情进度、错误码、请求/重试/恢复/限速等待统计。计数在矩阵完成及详情批次完成时刷新，终态保存最终统计。取消由数据库标记传达，其他进程的任务通常在下次一秒检查时收到；发布与取消通过行锁串行化。

普通只读传输失败/429/5xx 最多尝试三次，间隔 2、4 秒退避且仍经过全局限速。验证码错误最多三轮；每轮最多三次会话恢复。登录、权限、OCR 或会话恢复耗尽会中止整轮，不能把未采集的尾部详情全部当普通缺失后发布。结构错误不作为网络错误重试。

默认整轮状态与详情均完成才发布；只有明确设置 `SYNC_ALLOW_PARTIAL=true`，单格详情失败才允许标 unavailable 后发布 partial。矩阵错误在两种策略下都不发布。该默认值与 PRD 早先提出的默认允许 partial 建议不同，是本轮实现选择；生产是否开启 partial 留待确认。

旧快照和候选清理由成功同步后触发；当前没有独立清理定时器，没有运行摘要 30 天清理或数据库备份功能。长期没有成功同步时，需要观察候选存储占用。

## 数据契约

SQL 位于 `backend/internal/store/migrations/001_sync.sql`。运行、快照、来源房间、大节、矩阵请求上下文、格子观测、详情记录和脱敏错误分表。矩阵按批 COPY，详情按格事务保存。`active_snapshot` 是后续查询的读取入口；只有同一快照内、所需大节均有观测且全为空闲，才能认为对应范围空闲。缺失和 unknown 不能补零。

当前支持按日期和节次范围查询空闲教室、按[房名关键词](../specs/04-query-api/room-search.md)字面包含过滤空闲教室、按[分页](../specs/04-query-api/room-pagination.md)读取稳定排序结果、按完整楼栋和上游房间身份查询指定日期的[全天状态](../specs/04-query-api/room-day.md)，以及查看已确认公开字段的[占用详情](../specs/04-query-api/room-details.md)。用户原文“前天状态”已按“全天状态”实现，不据此开发两天前历史查询。

## 验证

```sh
task check
task test
# 显式指向可创建/删除隔离测试 schema 的专用测试 PostgreSQL：
TEST_DATABASE_URL='postgres://<test-user>@127.0.0.1:<port>/<test-db>?sslmode=disable' task integration
```

集成测试仅创建随机 `kjs_test_*` schema，完成后删除该 schema；不重置 public、不重建指定数据库。缺少 `TEST_DATABASE_URL` 时明确 skip，不能当作数据库验收通过。

测试覆盖登录参数与 Cookie、会话恢复、全局单并发和间隔、取消限速等待、同源重定向、拒绝借用路径、变长矩阵、状态符号、嵌套/多条详情、有效空与错误页；还覆盖真实 HTTP 客户端 + 模拟教务 + PostgreSQL 完整链路，12–18 周规划、失败隔离、显式 partial、取消、双进程锁、失锁、中断收敛、发布事务回滚、迁移 checksum 与清理保留当前快照。

2026-12-09 已完成小范围真实登录和详情抽样。完整详情同步、定时运行、生产部署和查询压测仍待验证。

### 本轮执行结果（2026-12-08）

- `TEST_DATABASE_URL=<独立临时 PostgreSQL> go test -timeout=40s -race ./...`：通过，数据库集成实际运行。
- `go vet ./...` 和后端构建通过（当时使用 `make build`，现已迁移为 `task build`）。
- 编译后二进制 `migrate`/`sync status`：在空的独立数据库通过，状态为无当前快照、无运行记录。
- 启动服务时 `healthz/readyz` 为 200/200；停止该临时数据库后为 200/503；SIGTERM 正常退出，退出码 0。
- Docker daemon 本轮不可用，使用独立临时 PostgreSQL 18.7 实例验证；未执行 Docker Compose 编排或生产交付验收。测试进程结束后临时数据库已停止并清理。

### 格物楼真实小样（2026-12-09）

- 之前的一轮已取得第 12–18 周的 7 张矩阵，候选数据包含 63 间房、15,435 个状态格。用户将详情验收缩小到几个格子，未完成整楼的 4,574 个详情任务，未切换当前快照。
- 复用已采集矩阵，抽测上课、借用、考试三个不同的格子。Python ddddocr 1.6.1 完成真实登录。上课和借用各解析 1 条记录，考试页补齐附加字段支持后，同一格复验解析 1 条记录。
- 真实样本采集时使用本机独立 PostgreSQL 18.7。OrbStack 镜像就绪后，将测试库复制到容器 `kjs-gewulou-20261209`，复核 63 间房、15,435 个状态格，并用 `sync status` 验证后端可以读取。
