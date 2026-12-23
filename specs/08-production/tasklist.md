# 08 生产交付：任务

- [ ] 1. 实现固定版本镜像与构建元数据。验收：镜像内/启动日志可读实际 Git SHA，非 root、时区与 CA 可用，无源码秘密。后端镜像已验收，见 [backend-image.md](backend-image.md)；前端静态镜像已实现，待整体验收，见 [web-image.md](web-image.md)。
- [x] 2. 实现 Compose、Nginx、环境样例、健康与日志轮转。验收：配置和 Nginx 校验通过；仅入口映射端口；API 错误不被 SPA 吞掉。Compose、环境样例、探针、健康与日志轮转已实现并验收，见 [compose.md](compose.md)。
- [x] 3. 建隔离项目完成真实容器链路。验收：从空库迁移、假上游同步、公开查询、管理鉴权/取消和重启通过，无 legacy 资源变更。已执行、清理并验收，见 [container-drill.md](container-drill.md)。
- [x] 4. 实现备份、保留、成功标记、timer 模板与新鲜度检查。验收：备份失败不覆盖成功记录、保留不清空目录，说明实际是否启用定时。已实现、完成隔离验证并验收，见 [backup.md](backup.md)。
- [x] 5. 隔离恢复演练并用应用查询验证。验收：恢复目标保护有效，结果及所需秘密清单有记录，不恢复到生产库。已实现、完成隔离验证并验收，见 [restore.md](restore.md)。
- [x] 6. 跑混合读写负载及故障/清理/备份并发演练。验收：PRD 性能目标逐项出实测报告，未达标列原因及修复，不隐藏限流与错误。已实现、完成隔离实测并验收，见 [load-drill.md](load-drill.md)。
- [x] 7. 完成浏览器手机/管理/大屏与 HTTPS Cookie/CSRF 复验。验收：多个视口、会话过期、断网恢复和切换无混读。已完成隔离复验并验收，见 [browser-https.md](browser-https.md)。
- [ ] 8. 完成运维手册、验收记录和上线待决清单。退出条件：O01–O08 有证据，用户确认事项未完成则不能标“可上线”，不自动切生产或停旧服务。文档已实现并完成核对，待用户验收，见 [operations.md](../../docs/operations.md)、[acceptance.md](acceptance.md) 与 [go-live-checklist.md](go-live-checklist.md)。
