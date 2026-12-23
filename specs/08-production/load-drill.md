# 08 混合负载与故障演练

状态：已实现并完成隔离实测，待用户验收。对应任务 6、O06。

## 结论

2026-12-23 在独立项目 `kjs-load-drill` 上完成整套演练，镜像与前后端构建均标记提交 `67fd98b1df5d7714ac145efbe564ef5aa2fc98af`。5 分钟性能基准逐项达标，未出现 429、业务 4xx 或非预期错误；备份、保留清理和故障场景均按预期终止或恢复。

本机不是 PRD 要求的 4 vCPU、8 GiB Linux 主机，而是 macOS + OrbStack 的 10 vCPU、16 GiB 环境；Compose 显式限制 DB 2 CPU/2 GiB、后端 1.5 CPU/1 GiB、Web 0.5 CPU/256 MiB（CPU 上限合计 4 vCPU）。因此本结果是容器限额下的隔离实测，不替代 4 vCPU/8 GiB Linux 裸机复验。延迟为客户端到 Nginx 再经 Go 到 PostgreSQL 的端到端观测值，包含网络和序列化，比仅统计服务端耗时的口径更严格。

## 基准环境与夹具

- 主机：Darwin 27.3.0，arm64，10 逻辑 CPU，32 GiB；Docker/OrbStack VM 10 CPU、16 GiB；可用磁盘 376 GiB。
- 软件：主机工具链 Go 1.26.12、Python 3.12.14、Docker 29.8.2、Compose v5.5.0、PostgreSQL 18.7；后端镜像构建阶段固定 `golang:1.26.10`。
- 夹具：1 个校区、20 栋楼、2,000 间教室、20 周、每周 35 格，共 1,400,000 个矩阵格。
- 初始快照注入 700 行缺失观测、20 个详情不可用格，包含 192 个同格多详情观测；最终观测分布为 `free=1,397,760`、`teaching=140`、`compound=140`、`unknown=1,260`。
- 单快照 `observations` 堆约 146 MB，含索引约 459 MB；`observation_query` 139 MB，唯一索引 126 MB，主键 30 MB，清理索引 9.7 MB 与 9.1 MB。
- 压测来源在演练环境把公开限流设为 1800 次/分钟、突发 100，避免单机固定来源被默认 60 次/分钟误限；生产默认值未改。演练未使用真实教务，`/__stats` 记录 1,653 次合成矩阵请求与 6,314 次合成详情请求。
- `DATABASE_URL` 显式 `pool_max_conns=10`；`max_connections=100`。后端与并发同步 CLI 各自建池，`pg_stat_activity` 按同一 `application_name` 合计观测到最大 11 个连接。

## 5 分钟混合读与批量写

100 个独立 HTTP 客户端按开放模型总计 20rps 持续 300 秒，同时后台执行两轮完整同步并发布新快照。请求比例：context 10%、catalog 10%、available 25%、day 20%、details 15%、screen 20%。

| 项目 | 目标 | 实测 | 结果 |
|---|---:|---:|---|
| 模拟用户 | 100 | 100 个客户端均有请求 | 通过 |
| 总速率 | 20rps × 5 分钟 | 20.000rps，6000/6000 请求 | 通过 |
| 非大屏 API P95 | ≤500ms | 25.228ms | 通过 |
| 大屏 P95 | ≤1000ms | 115.391ms | 通过 |
| 非预期错误率 | <1% | 0%（0/6000） | 通过 |
| 429 | 单独记录 | 0 | 通过 |
| 业务 4xx | 单独记录 | 0 | 通过 |

端点明细（错误样本未剔除，全部请求 200）：

| 端点 | 请求数 | P50 | P95 | P99 | 最大 |
|---|---:|---:|---:|---:|---:|
| context | 600 | 1.295ms | 3.379ms | 5.328ms | 50.592ms |
| catalog | 600 | 3.833ms | 8.923ms | 10.798ms | 33.918ms |
| available | 1500 | 10.048ms | 35.618ms | 45.604ms | 124.992ms |
| day | 1200 | 1.775ms | 4.130ms | 5.868ms | 51.294ms |
| details | 900 | 2.175ms | 4.727ms | 7.536ms | 25.956ms |
| screen | 1200 | 49.937ms | 115.391ms | 256.192ms | 775.216ms |

基准中观测到初始 `d85fbdc9-…`、第一次切换 `64c37581-…`、第二次切换 `489ce12d-…` 共 3 个快照、2 次切换；三个快照下的请求全部为 200，首轮与切换后的查询均纳入统计。各快照下大屏 P95 分别为 259.107ms、115.534ms、76.223ms。

数据库采样：

- 230 个活动采样中，锁等待 0、未授予锁 0；后端活跃连接最多 5，连接数最多 11。
- autovacuum 活跃仅 2 个采样点，未再出现持续数十秒的全表分析停顿。
- `xact_commit` 从 2,510 增至 14,644，`xact_rollback` 仅增加 1；死锁 0、临时文件 0。
- 无 timed checkpoint；`shared_buffers=512MB`、`effective_cache_size=1536MB`、`max_wal_size=4GB`、`checkpoint_timeout=15min`。
- 同步期间执行 `EXPLAIN (ANALYZE, BUFFERS)`：available 7.955ms/20 行、day 1.840ms/5 行、details 2.624ms/1 行、screen 周热力图 32.664ms/35 行。

## 并发清理与备份

性能基准使用 24 小时正常保留期，避免把物理清理混入 PRD 的“同步批量写入期间”读数。清理另用 90 秒、2rps、10 客户端探针并发执行：

- 180 个请求全部 200，非大屏 P95 38.717ms、大屏 P95 42.437ms，无 429/业务 4xx/非预期错误。
- 清理前过期快照 `d85fbdc9-…`、`64c37581-…` 最终移除；刚被替换的 `489ce12d-…` 与新发布的 `18d8f190-…` 均可查询。
- `deleting` 状态先使过期快照对查询不可见，再以 2,000 行为一批、批次间让出 10ms 删除；清理超时默认 90 秒，可在中断后继续。

在线备份与同步写入并发执行：

- 备份前同步处于 `running:catalog`，备份完成时处于 `running:matrices`。
- 输出 `kjs-20261223T050147Z.dump`，SHA-256 `eadc8a37…acf25d`，新鲜度检查通过。

## 故障场景

均在同一个隔离项目验证，结果如下：

| 场景 | 实际结果 |
|---|---|
| 慢上游 + 管理端取消 | 运行 `cancelled`，旧快照继续可查 |
| 强杀采集进程后重启后端 | 遗留运行被对账为 `interrupted`，旧快照未变 |
| 矩阵结构损坏 | 新运行 `failed / invalid_structure:matrix`，旧快照未变 |
| 会话失效 | 新运行 `failed / session_expired:page`，旧快照未变 |
| 详情失败且默认不发布 | 新运行 `failed / candidate_incomplete`，旧快照未变 |
| 显式 `SYNC_ALLOW_PARTIAL=true` | 运行 `partial` 并切换，`details_complete=false`，旧快照仍可查 |
| 数据库短断开 | `/readyz` 与公开 context 返回 503；恢复后 `interrupted` 运行被对账，旧快照可查 |

## 实测中发现并修复

1. 删除旧 140 万格快照最初耗时约 73 秒，10 秒清理超时必然失败。为级联外键补 `(snapshot_id,matrix_id)` 与 `(snapshot_id,weekday,block_code)` 索引后，孤立删除降至约 5 秒。
2. 大单事务删除会阻塞在线查询且超时取消后仍影响数据库。改为 `deleting` 状态 + 2,000 行小事务分批 + 10ms 批次间隔，保证快照可见性一致并允许中断续跑。
3. 数据库原 1 CPU/1 GiB 配额下，并发写期间读请求会耗尽连接池；调整为 DB 2 CPU/2 GiB 并配置缓存/WAL 检查点，匹配 4 vCPU 基准上限。
4. 大表每轮插入 140 万行会触发 30–50 秒的插入型 autovacuum/autoanalyze，与在线查询争抢资源。对 `observations` 关闭仅插入触发 vacuum，并降低统计采样目标，同时保留常规 vacuum 与自动分析；修复后压测 0 错误。

## 偏差、限制与复现

- 未在 4 vCPU/8 GiB Linux 裸机复测；当前以 Compose 上限合计 4 vCPU 的 OrbStack 环境替代。
- 旧快照在强制高并发清理时仍会消耗数据库资源，因此上线建议延续北京时间 03:00 的低流量同步窗口；本次独立 2rps 清理探针达标。
- TLS、HTTPS Cookie/CSRF 和浏览器多视口复验属于任务 7，尚未由本演练覆盖。
- 复现：`./deploy/load/drill.sh`。默认自动构建镜像、执行全部阶段，并在退出前清理 `kjs-load-drill`；原始 JSON/TSV/EXPLAIN 输出位于 `.local/load-drill/results/`。
