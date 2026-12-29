# easy-qfnu-kjs

曲阜师范大学空教室查询项目，正在重写。后端同步链路已实现，支持从本地已发布快照查询指定教学楼、日期和单个大节的空闲教室。

第一阶段方向：定时登录预置账号，将当前周至学期末逐周、逐日、逐大节的教室状态与详情同步到本地，供前端查询，并控制上游请求频率。

- [首个空教室查询页与本地预览](specs/05-public-web/first-query.md)
- [单大节空闲教室 API 与本地验收](specs/04-query-api/available-rooms.md)
- [后端同步运行说明](docs/backend-sync.md)：配置、OCR 协议、维护命令与验证边界。
- [运行与维护手册](docs/operations.md)：入口使用、首次部署、TLS、同步、备份恢复与升级回退。
- [生产交付验收记录](specs/08-production/acceptance.md)：O01–O08 证据、已验收范围与未验证边界。
- [上线待决清单](specs/08-production/go-live-checklist.md)：上线前必须确认、执行和授权的项目；当前不可直接上线。
- [完整 PRD 草案](docs/prd.md)：已确认需求、首版产品规则建议、验收与待确认项。
- [从 0 重构 PRD](docs/rework-2026-12-29/prd.md)：2026-12-29 上游探索后的重构计划（待确认）；[探索过程](docs/rework-2026-12-29/exploration.md)。
- [8 阶段 spec 路线](specs/README.md)：每阶段的需求、设计、任务和退出条件。
- [同步讨论记录](docs/sync-scope.md)：本轮需求与接口核对的来源记录。

## 当前状态

2026-12-07 起，除教务系统上游接口的事实记录外，原有全部设计思路废弃。新的第一阶段已确定同步范围、日期换算规则和本地查询方向，见同步草案。

2026-12-08 已确认[技术选型](docs/tech-stack.md)：Go + PostgreSQL，前端使用 React + TypeScript + Vite、Ant Design、TanStack Query 和 ECharts；通过 Nginx 与 Docker Compose 部署。后端工程、上游客户端及全量同步已实现，包含 PostgreSQL、限速、任务互斥、取消和快照切换。Go 与后端依赖已锁定。运行方法与验证边界见[后端同步说明](docs/backend-sync.md)。

项目基线见 [AGENTS.md](AGENTS.md)。旧 PRD、spec、决策、交接文档、验收清单和范围裁剪草案已删除。

本次重写在全新的 `main` 开发，从无父提交的新根开始。初始化仅保留本文、项目基线及两份上游接口记录；后续需求依据新的讨论记录。

## 保留的上游记录

- [教务请求与响应结构](docs/upstream-api.md)：登录、学期、周历、楼列表、占用矩阵、完全空闲筛选和占用明细。
- [上游接口实测与解析陷阱](docs/pitfalls.md)：会话失效、表格定位、状态符号和范围语义。

这些记录标注了探测时间，并于 2026-12-08 重新验证登录、首页周次、楼列表、节次、矩阵和详情等核心接口。历史样本及未验证边界在文档中单独说明；它们描述上游如何工作，不替代新系统的需求设计。

## 历史备份

- `codex/archive-main-2026-12-07`（`114ce76`）：重写前的旧主线。
- `codex/archive-main-before-reset-2026-12-07`（`cb69c75`）：重建 main 前的状态。

旧实现与旧提交历史不属于新 `main`，不约束本次重写。

[easy-qfnu-kjs-legacy](https://github.com/w1ndys/easy-qfnu-kjs-legacy) 和现有生产环境保持不动。
