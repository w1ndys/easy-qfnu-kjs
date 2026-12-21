# 08 后端固定版本镜像

状态：已实现并完成隔离验证，待用户验收。

## 范围

本切片只交付后端构建元数据与可运行镜像，不包含前端/Nginx 镜像、Compose、PostgreSQL 容器、备份、域名或生产切换。

## 构建元数据

新增 `backend/internal/buildinfo`，提供：

- `Version`：发布版本或开发标识，默认 `dev`。
- `Revision`：构建时显式注入的 Git commit SHA，默认 `unknown`。
- `BuildTime`：UTC RFC3339 构建时间，默认 `unknown`。

`kjs version` 不读取配置或连接数据库，直接输出 JSON：

```json
{"version":"v1.0.0","revision":"<40位SHA>","build_time":"2026-12-21T09:00:00Z"}
```

`serve` 启动日志的 `backend started` 同时包含 `version`、`revision` 与 `build_time`。

本地 `task build` 使用当前 Git HEAD 和 UTC 时间注入；可用 `VERSION`、`REVISION` 环境覆盖。镜像构建通过显式 build args 注入，不依赖构建上下文携带 `.git`。

## 后端镜像

`deploy/backend.Dockerfile` 使用多阶段构建：

1. 固定 `golang:1.26.10-bookworm` 构建静态 Linux 二进制，`-trimpath -buildvcs=false` 并由 ldflags 注入版本信息。
2. 最终阶段使用 `scratch`，只复制静态二进制、构建镜像内的 CA 证书与 `Asia/Shanghai` 时区文件，不携带 shell、包管理器或编译工具。
3. 以 UID/GID `65532:65532` 非 root 运行，应用目录仅该用户可写。
4. 容器默认 `TZ=Asia/Shanghai` 与 `HTTP_ADDR=0.0.0.0:8080`。
5. OCI 标签写入 title、source、version、revision 与 created。

`.dockerignore` 排除 `.git`、环境文件、构建产物、测试文件、依赖目录和本地数据，避免秘密或无关文件进入构建上下文。

构建阶段允许通过 `GOPROXY` build arg 覆盖模块代理，默认 `https://goproxy.cn,direct`，并设置 `GOTOOLCHAIN=local` 防止隐式下载其他 Go 版本；模块内容仍由 `go.sum` 校验。

构建命令：

```sh
IMAGE_TAG=sha-$(git rev-parse --short=12 HEAD) \
VERSION=dev \
task image-backend
```

等价命令为：

```sh
docker build -f deploy/backend.Dockerfile \
  --build-arg VERSION=dev \
  --build-arg REVISION="$(git rev-parse HEAD)" \
  --build-arg BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  -t "easy-qfnu-kjs-backend:sha-$(git rev-parse --short=12 HEAD)" .
```

## 验收

- `kjs version` 输出 JSON 且不需要 `DATABASE_URL` 或教务配置。
- `task build` 注入当前 Git HEAD 和构建时间。
- `docker build` 成功；镜像标签与 OCI revision 对应实际 Git SHA。
- `docker inspect` 确认默认用户为 `65532:65532`，包含构建标签与 Asia/Shanghai 环境。
- 容器内 `kjs version` 与宿主构建输出一致；无数据库配置时仍可输出版本。
- 容器内可读取 `/etc/ssl/certs/ca-certificates.crt` 和 `/usr/share/zoneinfo/Asia/Shanghai`。

## 已执行验证

- `task build` 与显式 `REVISION` / `BUILD_TIME` 覆盖通过；`kjs version` 输出预期 JSON。
- `docker build` 成功；`docker inspect` 确认 `User=65532:65532`、OCI revision 为构建参数中的 Git SHA、`TZ=Asia/Shanghai` 与 `HTTP_ADDR=0.0.0.0:8080`。
- 容器内 `kjs version` 返回与构建参数一致的版本、SHA 与时间。
- 镜像内 CA 证书和 `Asia/Shanghai` 时区文件均可读取。
- 使用临时 PostgreSQL 容器启动后端镜像，日志 `backend started` 包含相同版本、Git SHA 与构建时间，`/healthz` 返回存活；临时容器与网络已清理。

生产部署验证尚未执行，本切片不声明镜像已投入生产。
