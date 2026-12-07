# easy-qfnu-kjs

曲阜师范大学空教室查询项目，准备重新设计与实现。

## 当前状态

2026-12-07 起，除教务系统上游接口的事实记录外，现有全部设计思路废弃。新的产品范围、技术栈、架构、数据模型、接口、采集策略、部署方式与开发计划尚未确定。

项目基线见 [AGENTS.md](AGENTS.md)。旧 PRD、spec、决策、交接文档、验收清单和范围裁剪草案已删除。

本次重写在 `main` 继续开发，已接入 `codex/rewrite-from-upstream` 的清理结果。旧主线保存在 `codex/archive-main-2026-12-07`（`114ce76`）。

## 保留的上游记录

- [教务请求与响应结构](docs/upstream-api.md)：登录、学期、周历、楼列表、占用矩阵、完全空闲筛选和占用明细。
- [上游接口实测与解析陷阱](docs/pitfalls.md)：会话失效、表格定位、状态符号和范围语义。

这些记录来自历史探测，标注了时间；尚未在本次重写中重新验证。它们说明上游如何工作，不规定新系统如何设计。

## 历史实现

`backend/`、`frontend/`、`deploy/`、`Taskfile.yml` 及其他旧文件暂留作历史实现，不代表新版本继续采用这些方案。旧测试通过也不等于满足新版本需求。

[easy-qfnu-kjs-legacy](https://github.com/w1ndys/easy-qfnu-kjs-legacy) 和现有生产环境保持不动。
