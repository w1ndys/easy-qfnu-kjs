# 08 浏览器、移动端与 HTTPS 复验

状态：已实现并完成隔离实测，待用户验收。对应任务 7、O03 及浏览器复验门禁。

## 环境与版本

- 镜像标记 `sha-aa5cdbe`，前后端 OCI revision 均为 `aa5cdbeadec233081fdb3ca848f4e2f81d5ff970`。
- 隔离项目 `kjs-browser-drill`，PostgreSQL 18.7，滚动合成夹具为 2 个校区、5 栋楼、60 间教室、每天 5 个大节。
- 主机为 macOS + OrbStack；浏览器控制使用 Chrome 扩展与 390×844、1366×768、1920×1080 视口。
- Chrome 的系统代理拦截 `.orb.local`，因此多视口交互在相同最终镜像的本机回环 HTTP 预览上执行；真实 TLS 入口另行通过 Nginx 直接 TLS 与 OrbStack 外层 TLS 两种入口验证。

## HTTPS、Cookie 与 CSRF

新增可选 `deploy/compose.tls.yaml`：Web 只发布 HTTPS 端口，Nginx 使用挂载证书终止 TLS；基础 HTTP 编排仍可用于外层代理终止 TLS。两种路径的安装说明见 `deploy/tls/README.md`。

后端 `sameOrigin` 现在同时比较 Host 与协议；只有请求来自 `PUBLIC_TRUSTED_PROXIES` 时才采用 `X-Forwarded-Proto`。Nginx 在两条路径中均保留合法代理协议并传给后端。

| 检查 | Nginx 直接 TLS | 外层 TLS 代理 |
|---|---|---|
| 入口 | `https://localhost:18443`，独立测试 CA | `https://kjs-browser-drill-web-1.orb.local` |
| 登录与 CSRF token | 通过 | 通过 |
| Cookie 属性 | `HttpOnly; Secure; SameSite=Lax` | `HttpOnly; Secure; SameSite=Lax` |
| 注销无 CSRF | 403 `forbidden` | 403 `forbidden` |
| 同 Host 降级 Origin | 403 `forbidden` | 403 `forbidden` |
| 携带有效 CSRF 注销 | 200 | 200 |

- `nginx -t` 通过；明文 HTTP 访问 TLS 端口返回 400。
- 最终镜像 `sha-aa5cdbe` 重新构建后，两条 TLS 路径再次复验，结果一致。
- 浏览器 CDP 检查管理会话 Cookie：`secure=true`、`httpOnly=true`、`sameSite=Lax`、`path=/`。

## 多视口与交互

### 公开查询

- 390×844：页面 `scrollWidth=390`，无横向溢出；选择样本校区查询返回 9 间空闲，按楼分组显示。点击 101 打开全天抽屉，抽屉占满手机宽度；关闭后原结果列表保留。
- 1366×768：`scrollWidth=1366`、页面高度 768，无整页溢出。

### 管理端

- 1366×768：`scrollWidth=1366`、页面高度 768，顶部导航、快照表和运行进度无溢出。
- 390×844：`scrollWidth=390`，导航自动换行，表格纵向滚动但无横向页面溢出，满足移动端临时使用。
- 登录后进入 `/admin`；在数据库将当前会话 `expires_at` 改为过去时间，刷新后自动跳转 `/admin/login`。
- 重新登录成功，携带 CSRF 的退出登录返回登录页。

### 数据大屏

- 390×844：`scrollWidth=390`，6 个图表 Canvas 正常渲染；内容纵向排列，无横向溢出。
- 1366×768 与 1920×1080：`scrollWidth` 等于视口宽度且 `scrollHeight` 等于视口高度，四图保持一屏，Canvas 数量均为 6。
- 断网：显示“离线，已暂停刷新”与“网络已断开，保留 HH:MM:SS 的最后成功数据”，已有数据和 6 个 Canvas 保留；恢复联网后警告消失并恢复自动刷新。
- 真实后端断开：点击刷新后提示“刷新失败，显示 HH:MM:SS 的最后成功数据：服务暂时不可用”，仍保留 59 间/49 空闲及 6 个 Canvas；后端重启后刷新，告警清除。

## 快照切换不混读

构造两个可区分快照：旧快照 60 间、50 间空闲，新快照移除一间空闲教室后为 59 间、49 间空闲。

1. 大屏在旧快照打开，显示 60/50；活动指针切到新快照并重新取得 context 后，标题快照编号变为 `74980120…0010`，运行摘要同步切换，总计变为 59/49。
2. 公开页保留旧快照会话时，重复查询仍返回旧快照的 9 间并包含 101，不混入新快照的 8 间结果。
3. 删除旧快照后再次查询，显示“读取数据失败：数据版本已过期，请刷新后重试”；点击“刷新数据”重建快照视图后重新查询为 8 间，旧的 101 不再出现。
4. 管理总览在切换后显示新快照编号 `74980120-5200-4000-8000-000000000010`。

浏览器控制台最终无错误。

## 实际检查

- 独立 PostgreSQL 上 `go test -race -count=1 ./...`：全部通过，包含新增 `TestAdminHTTPSOriginAndSecureCookie`。
- `task check`、`task compose-config`、`task compose-tls-config`、`npm run build`：通过。
- `nginx -t`、两条 TLS 路径的登录/Cookie/Origin/CSRF 脚本检查、最终镜像回环页面加载：通过。

## 限制与未验证

- 生产域名、真实证书、HSTS 和外层代理部署参数尚未确定；仓库提供两条可安装路径，不在本轮切换真实域名或生产环境。
- Chrome 扩展受系统代理影响，完整多视口交互通过回环 HTTP 预览验证；HTTPS Cookie/CSRF 通过两条真实 TLS 入口和 Go 集成测试验证，而不是完整浏览器 HTTPS 会话。
