# 08 生产 Compose 基础编排

状态：已实现并验收。

## 服务与网络

`deploy/compose.production.yaml` 定义三个服务：

- `db`：固定 `postgres:18.7`，数据写入独立命名卷 `postgres-data`。
- `backend`：使用 `easy-qfnu-kjs-backend:${IMAGE_TAG}`，只在内部网络暴露 `8080`。
- `web`：使用 `easy-qfnu-kjs-web:${IMAGE_TAG}`，只由该服务映射宿主机入口端口。

默认入口只绑定 `127.0.0.1:${HTTP_PORT:-8080}`。后端与数据库没有 `ports` 映射。项目名、网络名和卷名由 Compose 项目隔离，不复用开发或 legacy 资源。

内部网络子网由 `KJS_SUBNET` 指定，样例为 `172.30.0.0/24`。后端只信任该子网的 `X-Forwarded-For`，与 Web 代理转发配置一致；修改子网时必须同步修改 `PUBLIC_TRUSTED_PROXIES`。

## 健康检查与运行约束

- PostgreSQL：`pg_isready` 使用容器内数据库用户与库名。
- 后端：scratch 镜像没有 shell/curl，使用 `/app/kjs probe http://127.0.0.1:8080/readyz`，同时验证本地 HTTP 与数据库连接。
- Web：镜像内 BusyBox `wget` 检查 `/nginx-health`。
- Web 等待后端健康，后端等待数据库健康。
- 三项服务均 `restart: unless-stopped`；默认上限为 DB 2 CPU/2 GiB、后端 1.5 CPU/1 GiB、Web 0.5 CPU/256 MiB，JSON 日志单文件 10MB、保留 5 份。
- PostgreSQL 使用 512MB `shared_buffers`、1536MB `effective_cache_size`、4GB `max_wal_size` 和 15 分钟检查点；autovacuum 使用 10ms/100 的限速。观测表的插入型 autovacuum 关闭并降低统计采样目标，常规 vacuum 与自动分析保留。
- 后端停止宽限为 30 秒，给正在运行的同步和 HTTP 关闭留出时间。

## 环境样例

`deploy/production.env.example` 仅含占位符，覆盖：

- 项目隔离、镜像标签、入口绑定和内部子网
- PostgreSQL 容器参数及匹配的 `DATABASE_URL`
- 管理员、教务凭据、OCR、同步、频率和保留配置
- 公开接口新鲜度、限流与受信代理

生产使用时复制为 `deploy/.env.production` 并限制文件权限。`ADMIN_COOKIE_SECURE` 默认建议 `true`；仅显式隔离的本机 HTTP 演练可临时设为 `false`。实际秘密不提交到 Git，也不进入镜像。

需要由 Nginx 直接终止 TLS 时，可叠加 `deploy/compose.tls.yaml`，只发布 `HTTPS_PORT` 并使用挂载证书；也可由外层代理终止 TLS。两条路径的配置约束见 `deploy/tls/README.md`。

```sh
cp deploy/production.env.example deploy/.env.production
chmod 600 deploy/.env.production
docker compose -f deploy/compose.production.yaml \
  --env-file deploy/.env.production config --quiet
```

## 探针命令

`kjs probe <http(s)-url>` 不读取应用配置或数据库，使用 3 秒超时发送 GET；只有 2xx 返回成功。它不跟随重定向，不接受 URL 凭据。该命令不启动服务，供 scratch 镜像健康检查使用。

## 已执行验证

- `task compose-config`：通过。Compose 展开后仅 `web` 存在宿主机端口映射，`backend` 与 `db` 只有内部网络。
- 展开结果确认三项服务均带健康检查、资源限制、`json-file` 日志轮转和 `unless-stopped` 重启策略。
- 展开结果确认镜像标签使用同一个 `IMAGE_TAG`，PostgreSQL 数据使用项目隔离的命名卷。
- 环境样例中的占位符可用于语法校验，但没有任何真实秘密。
- `go test ./cmd/kjs` 与新增 `runProbe` 测试通过：2xx 成功、503 失败、非法 URL 拒绝。

本切片未启动完整生产编排；真实容器业务链路、TLS、备份恢复和混合负载由后续任务验证。
