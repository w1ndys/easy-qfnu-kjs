# 08 PostgreSQL 隔离恢复

状态：已实现并完成隔离验证，待用户验收。对应任务 5、O05 的恢复部分。

## 恢复脚本与目标保护

`deploy/backup/restore.sh` 不自动创建、销毁数据库、Compose 项目或卷；目标数据库必须已存在。调用必须同时提供：

- `--backup FILE`
- `--project PROJECT`
- `--database DATABASE`
- `--confirm PROJECT:DATABASE`

确认串必须与目标完全一致。恢复前要求 `.dump`、`.sha256`、`.ok` 三件套齐全，并重新计算归档 SHA-256，与校验文件和成功标记一致。

默认拒绝默认生产项目名 `easy-qfnu-kjs`；只有额外设置 `KJS_RESTORE_ALLOW_PRODUCTION=YES` 才允许。恢复命令为：

```text
pg_restore --clean --if-exists --no-owner --no-privileges --single-transaction
```

归档校验失败或参数不匹配时不会连接目标数据库。`pg_restore` 失败时单事务回滚并返回非零。

## 隔离恢复演练

演练使用 `kjs-drill` 生成真实备份后立即执行 `down -v`，彻底删除源项目、数据库卷和网络，证明后续查询不依赖源卷。

1. 源项目通过假上游发布快照 `7aaadb47-63d9-4931-b848-e244342e7217`，再生成 SHA-256 为 `21c294a8…479ccd` 的备份并通过新鲜度检查。
2. 启动全新的 `kjs-restore-drill` 空库；确认 `schema_migrations`、`active_snapshot`、`observations` 表均不存在。
3. 保护验证：
   - 目标为默认生产项目名且未设置额外开关：返回 2；
   - 确认串不匹配：返回 2；
   - 篡改归档内容但保留原校验文件：返回 1。
   三种情况后目标库仍为空。
4. 使用正确目标、确认串和原始归档恢复：脚本返回 `restore complete`。
5. 恢复后直接检查目标数据库：
   - `schema_migrations=5`
   - `snapshots=1`
   - `active_snapshot=1`
   - 当前快照编号与源快照完全一致
   - `observations=14`
   - `sync_runs=1`
6. 在恢复库上启动后端和 Web：
   - `/api/v1/context` 返回已发布快照且编号与源一致；
   - `/api/v1/rooms/available` 返回教室 101；
   - 使用与源相同的管理员环境时，源登录会话访问 overview 仍为 200；
   - 新管理员登录返回 200。
7. 演练完成后执行 `kjs-restore-drill` 的 `down -v`，容器、网络、卷和测试备份目录均已清理；未恢复或修改生产库。

## 恢复所需秘密与配置

数据库归档不包含部署秘密。目标环境必须单独提供并核对：

- 目标 PostgreSQL 的用户、密码、库名及对应 `DATABASE_URL`
- `ADMIN_USERNAME`、`ADMIN_PASSWORD_HASH`、`SESSION_SECRET`、`ADMIN_COOKIE_SECURE`
- `JW_USERNAME`、`JW_PASSWORD`、`UPSTREAM_URL`
- `OCR_BASE_URL`、超时、请求间隔及同步开关/范围/时间表
- 公开限流、较旧阈值、受信代理与保留配置
- 成对的后端/Web 镜像标签、Compose 项目名、内部子网与入口绑定
- 宿主备份目录、保留天数、新鲜度阈值及 systemd timer/监控配置

恢复管理员会话要求目标环境中的管理员身份与 `SESSION_SECRET` 和源一致，并且保留归档中的 `admin_sessions`；任一变化都会使旧会话失效，需重新登录。后台同步按目标 `SYNC_ENABLED` 配置恢复，不会因数据库恢复而绕过配置自动启动。

生产恢复必须另行确认、先停止写入服务并准备回退；本演练没有执行生产恢复。
