# HTTPS 接入

生产域名、证书和终止位置尚未确定，仓库提供两条可选路径，不提交任何私钥或证书。无论选择哪条路径，生产环境都必须设置 `ADMIN_COOKIE_SECURE=true`，且公网只能访问 HTTPS。

## 路径一：Nginx 直接终止 TLS

使用 `deploy/compose.tls.yaml` 覆盖 Web 入口：只发布 HTTPS 端口，容器内部仍监听 8080 供健康检查。

1. 准备完整证书链和私钥，保证容器用户 UID 101 可读。私钥不要提交到 Git。
2. 在未跟踪的 `deploy/.env.production` 设置：

```sh
ADMIN_COOKIE_SECURE=true
BIND_ADDRESS=127.0.0.1
HTTPS_PORT=8443
TLS_CERT_FILE=/absolute/path/to/fullchain.pem
TLS_KEY_FILE=/absolute/path/to/privkey.pem
```

3. 启动：

```sh
docker compose \
  -f deploy/compose.production.yaml \
  -f deploy/compose.tls.yaml \
  --env-file deploy/.env.production \
  up -d --wait
```

4. 配置校验：

```sh
task compose-tls-config
```

Nginx 使用 TLS 1.2/1.3，并把 HTTPS 协议传给后端；`PUBLIC_TRUSTED_PROXIES` 保持为内部 Compose 子网。实际域名启用后，可在入口层按域名增加 HSTS 和 HTTP→HTTPS 跳转。

## 路径二：外层代理终止 TLS

保持基础 `deploy/compose.production.yaml`，把 Web 的 `BIND_ADDRESS` 绑定到本机回环或仅外层代理可达的内网地址，不直接暴露 HTTP。

外层代理必须：

- 终止 TLS 并仅向 Nginx 转发 HTTP；
- 保留原始 `Host`（含非标准端口）；
- 发送 `X-Forwarded-Proto: https` 与客户端 `X-Forwarded-For`；
- 限制只有代理可访问该 HTTP 入口。

此时设置：

```sh
ADMIN_COOKIE_SECURE=true
# 同时包含内部 Compose 子网与外层代理来源网段，以正确识别客户端地址。
PUBLIC_TRUSTED_PROXIES=172.30.0.0/24,198.51.100.0/24
```

Nginx 会保留外层代理传入的合法 `X-Forwarded-Proto`，后端仅当请求来自受信代理时才采用该协议参与 Origin 同源判断。
