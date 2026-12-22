# 08 PostgreSQL 备份

状态：已实现并完成隔离验证，待用户验收。对应任务 4、O05 的备份部分。

## 备份流程

`deploy/backup/backup.sh` 在当前 Compose 项目的 `db` 容器内执行同主版本：

```text
pg_dump -Fc --no-owner --no-privileges
```

默认路径与参数：

- `KJS_ENV_FILE=/opt/easy-qfnu-kjs/deploy/.env.production`
- `KJS_BACKUP_DIR=/var/backups/easy-qfnu-kjs`
- `KJS_BACKUP_RETENTION_DAYS=7`

每次成功备份生成：

- `kjs-<UTC时间>.dump`：custom 格式归档
- `<归档>.sha256`：归档 SHA-256
- `<归档>.ok`：包含 UTC 时间和校验值的成功标记
- `latest-success`：最后提交的最新成功备份名称

备份目录使用 `700`，文件受 `umask 077` 限制。归档先写同目录隐藏临时文件，`pg_dump` 成功且归档非空后才生成校验值并原子提交最终文件、校验文件、成功标记和 `latest-success`。

## 失败与保留

只有新备份完整提交后才更新 `latest-success` 并执行保留清理。`pg_dump` 失败、服务未运行、输出为空或提交前中断时：

- 不更新最新成功标记
- 不删除任何旧成功备份
- 清理本次临时文件或未提交文件
- 返回非零退出码

成功提交后，脚本删除超过保留天数的旧 `.dump/.sha256/.ok` 三件套；`latest-success` 指向的文件始终保留。保留清理只针对本目录内符合命名规则的完整成功备份。

## 新鲜度检查

`deploy/backup/check-freshness.sh` 默认要求最新成功备份不超过 26 小时：

- 验证 `latest-success` 格式和文件名不带路径
- 验证归档、校验文件和成功标记均存在
- 重新计算归档 SHA-256，并与校验文件、成功标记一致
- 检查归档年龄

新鲜时返回 0 并输出 `backup fresh ...`；缺失、损坏、校验不符或超期返回非零并说明原因，可接入监控。

## 定时模板

新增：

- `deploy/backup/easy-qfnu-kjs-backup.service`
- `deploy/backup/easy-qfnu-kjs-backup.timer`

模板假设仓库 `/opt/easy-qfnu-kjs`、运行用户 `kjs` 可访问 Docker、备份目录 `/var/backups/easy-qfnu-kjs`，每天 Asia/Shanghai 04:45 执行并启用 `Persistent=true`。仓库只提供模板，不自动安装、启用或启动 timer。运维说明见 [deploy/backup/README.md](../../deploy/backup/README.md)。

## 隔离验证

在独立 Compose 项目 `kjs-drill` 的 PostgreSQL 18.7 空库中创建 `backup_probe` 合成表后执行：

1. 成功备份生成 `.dump/.sha256/.ok` 与 `latest-success`；新鲜度检查返回 0。
2. 对归档执行 `pg_restore --list`，可见 `backup_probe` 表、数据与主键。
3. 创建一份 21 天前的合成旧成功备份；停止数据库使下一次备份失败。脚本返回 1，`latest-success` 内容与校验值不变，旧备份三件套仍在，目录文件数保持不变。
4. 恢复数据库后再次成功备份，7 天保留规则删除 21 天前旧三件套，最新和近期备份保留。
5. 将最新备份时间调整为 27 小时前，新鲜度脚本以 `age_seconds=97248` 返回 1；移除成功标记后返回 1 并报告无成功标记。
6. 测试完成后执行隔离项目 `down -v`，容器、网络和数据卷均已清理。

任务 5 的隔离恢复、应用到新数据库和恢复后业务查询验证尚未执行。
