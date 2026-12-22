# PostgreSQL 备份

`backup.sh` 在运行中的同主版本 `db` 容器内执行：

```text
pg_dump -Fc --no-owner --no-privileges
```

备份目录通过 `KJS_BACKUP_DIR` 指定，默认 `/var/backups/easy-qfnu-kjs`。目录权限为 `700`，文件受 `umask 077` 保护。成功备份包含：

- `kjs-<UTC时间>.dump`：PostgreSQL custom 格式归档。
- `<归档>.sha256`：SHA-256 校验文件。
- `<归档>.ok`：成功标记，记录 UTC 时间和校验值。
- `latest-success`：仅在所有文件提交后原子更新的最新成功备份名称。

备份先写同目录临时文件，成功后再原子改名。`pg_dump` 失败、输出为空或提交前中断时，不会更新 `latest-success`，也不会执行旧备份清理。

成功提交后按 `KJS_BACKUP_RETENTION_DAYS`（默认 7 天）删除旧的完整备份三件套；最新成功备份始终保留。清理失败会让脚本返回非零，但不会破坏已提交的新备份。

## 运行

```sh
KJS_ENV_FILE=/opt/easy-qfnu-kjs/deploy/.env.production \
KJS_BACKUP_DIR=/var/backups/easy-qfnu-kjs \
/opt/easy-qfnu-kjs/deploy/backup/backup.sh
```

检查脚本验证标记、文件完整、SHA-256 和新鲜度：

```sh
KJS_BACKUP_DIR=/var/backups/easy-qfnu-kjs \
KJS_BACKUP_MAX_AGE_HOURS=26 \
/opt/easy-qfnu-kjs/deploy/backup/check-freshness.sh
```

成功时返回 0 并输出 `backup fresh ...`；缺失、损坏或超过默认 26 小时返回非零并给出原因，可接入现有监控。

## systemd timer 模板

`easy-qfnu-kjs-backup.service` 与 `easy-qfnu-kjs-backup.timer` 默认假设：

- 仓库位于 `/opt/easy-qfnu-kjs`；
- 环境文件为 `/opt/easy-qfnu-kjs/deploy/.env.production`；
- 运行用户为具有 Docker 访问权限的 `kjs`；
- 备份目录为 `/var/backups/easy-qfnu-kjs`。

部署前按实际路径、用户和 Docker 组修改模板。timer 每天 Asia/Shanghai 04:45 运行并启用 `Persistent=true`。仓库只提供模板，不会自动安装、启用或启动 timer。

备份目录不要与部署秘密文件放在同一位置。恢复流程与隔离恢复演练在后续任务实现。
