# 隔离负载与故障演练

该目录只用于独立 Compose 项目演练，不连接真实教务、legacy 或生产数据库。

默认入口：

```sh
./deploy/load/drill.sh
```

脚本会：

1. 构建当前提交的成对镜像；可用 `KJS_LOAD_SKIP_BUILD=1` 跳过。
2. 启动项目 `kjs-load-drill`、端口 `127.0.0.1:18091`、内部子网 `172.31.249.0/24`。
3. 通过合成假上游执行全量同步，生成 2,000 间教室、20 周、每周 35 格（140 万格）样本，并加入缺行、缺详情和同格多详情。
4. 用 100 个独立 HTTP 客户端、总计 20rps 持续 5 分钟读取公开接口，同时循环执行同步写入、快照切换、保留清理和在线备份。
5. 依次执行慢上游取消、杀采集进程、坏矩阵、会话失效、详情失败、显式部分发布、数据库短断开，以及读查询恢复验证。
6. 将 JSON、TSV 和 EXPLAIN 结果写入 `.local/load-drill/results/`。非 `KJS_LOAD_KEEP=1` 时退出前执行 `down -v --remove-orphans`。

演练环境将公开接口限流调整为 1800 次/分钟、突发 100，避免单机压测来源被默认 60 次/分钟误限；生产默认值不变。所有秘密均为 `.local/load-drill/load.env` 中的合成值，不提交仓库。

可选变量：

- `KJS_LOAD_DURATION_SECONDS`：读压测时长，默认 `300`。
- `KJS_LOAD_SYNC_CYCLES`：压测期间同步轮数，默认 `2`。
- `KJS_LOAD_SKIP_PERF=1`：跳过 20rps 压测，只跑故障阶段。
- `KJS_LOAD_SKIP_FAULTS=1`：只跑同步与压测。
- `KJS_LOAD_REUSE=1`：复用仍存活的隔离项目，用于故障阶段复测。
- `KJS_LOAD_KEEP=1`：退出后保留隔离容器、卷和网络；手动清理必须显式对该项目执行 `down -v`。

关键文件：

- `fake_upstream.py`：负载假上游与 `/__control` 故障开关。
- `load.py`：开放模型读压测与延迟/错误分类。
- `drill.sh`：环境、同步、备份、清理、故障与数据库采样编排。
