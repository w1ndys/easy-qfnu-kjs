# 08 前端静态镜像与 Nginx 运行时

状态：已实现并完成隔离验证，待用户验收。

## 范围

交付前端静态资源镜像与 Nginx 基础运行时配置，不包含 Compose、PostgreSQL、日志轮转、备份或 TLS 证书挂载。

## 构建镜像

`deploy/web.Dockerfile` 使用多阶段构建：

1. 固定 `node:22.24.0-alpine`，按锁文件执行 `npm ci`，再执行 `npm run build`。
2. 构建结果写入 `version.json`，包含 `version`、`revision` 与 `build_time`。
3. 最终阶段固定 `nginxinc/nginx-unprivileged:1.31-alpine`，以 UID/GID `101:101` 非 root 监听 `8080`。
4. OCI 标签写入 title、source、version、revision 与 created。

构建阶段可通过 `NPM_REGISTRY` 覆盖 npm 源，默认 `https://registry.npmmirror.com`；安装内容仍由 `package-lock.json` 的完整性校验约束。

```sh
IMAGE_TAG="sha-$(git rev-parse --short=12 HEAD)" task image-web
```

## Nginx 行为

`deploy/nginx/default.conf`：

- 静态根目录为 `/usr/share/nginx/html`。
- `/assets/` 仅返回真实静态文件，设置一年 immutable 缓存；缺失资源返回 404，不回退首页。
- `/version.json` 与 `index.html` 使用 `no-cache`。
- `/screen` 等 SPA 路径回退 `index.html`。
- `/api/` 使用 `^~` 优先转发到 `backend:8080`，不拦截后端错误，也不回退成首页。
- `/healthz` 与 `/readyz` 转发到后端；`/nginx-health` 只返回 Nginx 本地 `ok`。
- 使用 Docker 内置 DNS `127.0.0.11` 与变量 upstream，使配置检查和无后端容器启动不依赖启动时解析 `backend`。
- 使用 `$http_host` 转发含非标准端口的原始 Host，并转发真实来源地址、X-Forwarded-For 与 X-Forwarded-Proto；后端仍须显式配置受信代理。

## 验收

- `docker build` 成功，OCI revision 与 Git SHA 对应。
- 镜像内 `/version.json` 与构建参数一致。
- `docker inspect` 确认运行用户 `101:101`、监听信息与标签。
- `nginx -t` 通过。
- 容器静态首页、`/screen` 路由、版本文件、缓存头与 `/nginx-health` 可访问。
- 无后端时 `/api/v1/context` 不回退为首页，而是明确返回代理错误。
- 启动临时后端容器后，经 Web 容器访问 `/healthz` 与 `/api/v1/context` 转发正常。

## 已执行验证

- 测试构建镜像约 95 MB，`docker inspect` 确认 `User=101:101`、OCI revision 与构建参数一致。
- `nginx -t` 配置校验通过。
- `/` 与 `/screen` 返回 `200 text/html`，`index.html` 为 `no-cache`。
- `/version.json` 与构建参数一致。
- 构建后的 `/assets/index-*.js` 返回 `Cache-Control: public, max-age=31536000, immutable`；不存在的资源返回 404。
- `/nginx-health` 返回 `ok`；无后端时 `/api/v1/context` 返回 `502 text/html`，没有回退成首页。
- 在临时 Docker 网络启动 PostgreSQL、后端镜像与 Web 镜像后，经 Web 访问 `/healthz`、`/readyz`、`/api/v1/context` 均得到后端 JSON；临时容器与网络已清理。

Compose、日志轮转、TLS 与生产部署未在本切片实施。
