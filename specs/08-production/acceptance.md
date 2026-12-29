# 08 生产交付验收记录

日期：2026-12-23。范围：O01–O08 的证据索引与当前结论；证据来自此前已执行并记录的隔离演练及本轮文档整理，本轮没有重新执行整套负载、恢复或真实生产验收。

## 当前结论

O01–O08 均有实现或隔离验证证据，运维手册、验收记录和上线待决清单已形成；但以下事项未被本轮自动解决：

- 任务 1 的勾选状态仍为待整体验收（后端镜像已验收，前端静态镜像待整体确认）；
- 任务 8 尚待用户验收；
- 生产域名、真实证书、生产秘密、真实教务全量、生产 OCR 连通性、生产主机复验、备份 timer 安装和生产切流均未执行或未获授权；
- 因此**当前不能标记“可上线”**，实际域名切换、旧服务停止和生产恢复仍需用户明确授权。详细待决项见[上线待决清单](go-live-checklist.md)。

## O01–O08 证据

| 要求 | 状态 | 证据 | 边界或待办 |
|---|---|---|---|
| O01 固定版本镜像与元数据 | 隔离验证通过；任务 1 验收栏待整体确认 | [backend-image.md](backend-image.md)：`kjs version` 输出 version/revision/build_time，镜像非 root、含 CA 与 Asia/Shanghai 时区，OCI revision 对应 Git SHA；[web-image.md](web-image.md)：固定 Node/Nginx 基础镜像、`/version.json` 与 OCI revision 对应构建参数；[container-drill.md](container-drill.md) 与 [browser-https.md](browser-https.md) 使用成对镜像完成真实容器链路 | 生产环境未构建/部署；任务 1 勾选需用户整体确认 |
| O02 Compose、Nginx、健康与日志轮转 | 已验收 | [compose.md](compose.md)：展开配置仅 `web` 映射宿主机端口，`backend` 与 `db` 内部网络，三项健康检查、资源限制、json-file 轮转、探针与环境样例均核对；[web-image.md](web-image.md) 验证 `/api/` 错误不被 SPA 吞掉 | 生产主机与真实域名参数待确认 |
| O03 HTTPS、受信代理、Cookie 与 CSRF | 已验收 | [browser-https.md](browser-https.md)：Nginx 直接 TLS 与外层 TLS 两条入口均验证登录、CSRF、注销、Origin 降级拒绝与 `HttpOnly; Secure; SameSite=Lax` Cookie；`TestAdminHTTPSOriginAndSecureCookie` 通过；Nginx 配置校验通过 | 真实生产证书、域名、HSTS 与公网切换未执行；完整浏览器多视口交互在回环 HTTP 预览完成，HTTPS Cookie/CSRF 由两条真实 TLS 入口与 Go 集成测试覆盖 |
| O04 隔离容器业务链路 | 已验收 | [container-drill.md](container-drill.md)：独立项目 `kjs-drill` 从空库自动迁移，假上游同步发布、公开查询、CSRF 登录/注销、运行中取消、整组重启保持快照与旧会话、清理隔离资源；未操作 legacy 或生产资源 | 真实教务账号与生产数据未接入 |
| O05 备份、校验与隔离恢复 | 已验收 | [backup.md](backup.md)：成功/失败/保留/新鲜度验证，失败不覆盖 `latest-success`、不清理旧备份；[restore.md](restore.md)：校验不一致和错误目标被拒绝，备份恢复到全新项目 `kjs-restore-drill` 后核对迁移版本、活动快照、观测数，并通过 context、空闲查询与管理登录 | 未在生产库恢复；备份 timer 未安装；无异地复制/备份加密实现；生产恢复需另行授权 |
| O06 混合负载与故障演练 | 已验收（有环境偏差） | [load-drill.md](load-drill.md)：140 万格夹具、100 客户端 20rps 5 分钟；非大屏 P95 25.228ms、大屏 P95 115.391ms、非预期错误 0%、429 和业务 4xx 均为 0；并发清理、在线备份、慢上游取消、杀进程、坏矩阵、会话失效、详情失败、显式 partial、数据库短断均验证 | 实测为 macOS/OrbStack 10 vCPU/32 GiB 主机，Compose 上限合计 4 CPU，不是 PRD 的 4 vCPU/8 GiB Linux 裸机；生产前需在目标主机复验或由用户接受偏差；真实全量耗时未测 |
| O07 成对发布/回退标签与迁移兼容性 | 规则已明确并完成机制验证；未做跨版本回退演练 | `compose.production.yaml` 前后端共用同一个 `IMAGE_TAG`；[backend-image.md](backend-image.md) 与 [web-image.md](web-image.md) 验证 OCI revision；`backend/internal/store/store.go` 启动时执行只向前的迁移并校验 `schema_migrations` checksum，[docs/backend-sync.md](../../docs/backend-sync.md) 与 [docs/operations.md](../../docs/operations.md) 明确没有 down migration、镜像回退前检查 schema 兼容、数据库恢复单独授权 | 尚无旧/新镜像跨 schema 的升级再回退实测；上线前按实际发布变更确认兼容性并保留上一组成对镜像 |
| O08 使用说明、运维手册、验收记录与上线清单 | 文档已实现，待用户验收；上线结论未成立 | [docs/operations.md](../../docs/operations.md)：新系统入口、首次部署、TLS、监控、运营配置、同步、备份恢复、升级回退与故障排查；本文为 O01–O08 证据记录；[go-live-checklist.md](go-live-checklist.md) 列出上线前必须确认、执行和授权的事项 | PRD 第 8 节仍有未逐项确认的产品/运营决策；真实全量、生产配置、生产恢复、监控告警和切流未完成；不能因文档存在判定可上线 |

## 已知偏差与未验证项

- **真实全量未执行**：当前同步与查询验证使用假上游和合成样本；真实教务账号、OCR 持续识别、会话恢复、整轮耗时和全量数据规模未测，也不得在未授权情况下访问真实教务。
- **性能环境偏差**：负载结论是容器限额下的隔离实测，不替代目标 Linux 主机上的 4 vCPU/8 GiB 复验。旧快照强制高并发清理仍消耗数据库资源，建议延续北京时间 03:00 低流量同步窗口。
- **TLS 浏览器边界**：真实 TLS 两条入口验证了 Cookie、Origin 和 CSRF；Chrome 扩展受系统代理影响，完整多视口交互使用相同最终镜像的回环 HTTP 预览，不是完整浏览器 HTTPS 会话。
- **生产运维尚未落地**：仓库只提供备份 timer/检查脚本和 TLS 配置，不自动安装、启用、续证或发送告警；生产备份目录、新鲜度监控、日志/磁盘容量和值班责任由部署方确认。
- **部分保留策略未实现**：快照 24h、查询事件 90 天与备份 7 天已有实现/配置；运行摘要 30 天清理尚未实现，需在上线前明确处置。
- **安全与产品确认**：`SYNC_ALLOW_PARTIAL` 默认 `false`，是否在生产开启待确认；公开展示字段与 P05–P07 已由实现/页面验收覆盖，但 PRD 第 8 节的逐项确认仍需上线负责人留痕，不能以文档代替确认。

## 本轮核验

任务 8 只修改文档和文档索引，没有修改应用代码或重新执行整套隔离演练。实际检查：

- `git diff --check`：通过，无空白错误。
- 相对链接与代码围栏检查：7 个改动/新增文档的本地链接目标均存在，代码围栏配对；检查范围包括 [operations.md](../../docs/operations.md)、本文、[go-live-checklist.md](go-live-checklist.md) 及更新的索引文件。
- `task compose-config`：通过，基础生产 Compose 使用样例占位符可展开。
- `task compose-tls-config`：通过，Nginx 直接 TLS 叠加配置可展开。

此前隔离演练的原始命令、环境和结果分别保留在上表链接的报告中；本轮没有重新请求真实教务，也没有操作 legacy 或生产环境。
