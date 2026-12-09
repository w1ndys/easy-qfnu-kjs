# 01 工程底座：设计

本轮仅后端已实施，前端目录、主题、测试和依赖仍为后续计划。实际运行契约见 docs/backend-sync.md。

## 目录与依赖

- `backend/cmd/kjs`：配置、连接池、迁移、HTTP 和关闭流程；`backend/internal` 按出现的实际职责建包，不预建多层空接口。
- `backend/internal/store/migrations`：只增不改已执行的 SQL 迁移；记录版本及校验值，迁移锁避免两个进程同时执行。
- `frontend/src`：应用路由、主题、API 基础层、页面和测试；单一 React 工程，按路由懒加载后续页面。
- `deploy/compose.dev.yaml`：仅本地 PostgreSQL 开发服务；生产编排由 08 负责。
- 开发检查采用根 `Taskfile.yml` 与包管理器脚本，具体目标集中维护；前端使用 pnpm，实际版本写入 `packageManager`，提交 pnpm 锁文件。此为本 spec 的新实施选择。

## 配置与启动

已实现基础配置：`HTTP_ADDR`、`DATABASE_URL`；当前结构化日志为默认级别，HTTP 关闭期限为 10 秒，不提供未实现的 LOG_LEVEL/SHUTDOWN_TIMEOUT 配置，应用业务时区固定 `Asia/Shanghai`。配置通过环境变量读取，缺数据库连接则明确拒绝启动，不回退到隐式本机生产库。

启动顺序：配置校验 → 日志 → pgx 连接池 → 迁移 → HTTP。配置错误日志只报键和原因，不输出连接串。SIGTERM 取消业务上下文、停止 HTTP 接入，等待同步终止后关闭连接池；同步已经接线，见 03。

`/healthz` 返回最小 JSON 存活状态；`/readyz` 以短超时探测数据库，并确认迁移状态，返回 200 或 503。两者不含内部地址和版本秘密。

## 数据库与测试隔离

本轮后端一起落地 01–03，首份业务迁移同时建立同步表；迁移管理表由启动器创建，管理员会话由 06 增加。迁移执行独立事务，使用 PostgreSQL 锁保证有序，不用手工拷表。

集成测试每次创建独立临时测试数据库或隔离 schema；只有专用测试连接显式传入时运行，缺少时输出 skip；禁止对任意 DSN 执行 `DROP SCHEMA public`。测试报告区分单元与带库测试，不能把 skip 当成集成通过。

## 前端与质量检查

先配置 React Router、Ant Design 主题、TanStack Query Provider、基础 fetch 客户端、Vitest/Testing Library 与 ESLint。ECharts 后续路由按需加载，不在占位首页初始化图表。

本阶段验证配置非法、数据库就绪失败和退出行为；不写绑定目录名或 CSS 字符串的断言。依赖版本在实现时核对官方兼容性，暂不指定未核实的最新版。
