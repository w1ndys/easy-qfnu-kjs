# 07 数据大屏：设计

## API 与固定统计口径

新增 `GET /api/v1/screen?snapshot_id=...&date=...&block=...&campus_id=...`。snapshot_id、date、block 必填，campus_id 可省略表示当前快照全部来源范围。输入验证及公开限流沿用 04；block 为单个大节，不接受页面任意 SQL 聚合参数。

返回 data：

- `selection`：学期、快照、采集时间、覆盖日期、来源校区、所选日期与块。
- `totals`：快照内来源房间记录数；所选来源范围中房间记录数；所选日期/块的 free、occupied、composite、unknown、missing；details_unavailable。
- `buildings`：各来源楼使用同样的状态计数，按 free 降序、来源校区和楼栋编号稳定排序；所有楼都纳入，前端可只展示前 N 项并标清。
- `heatmap`：所选日期所在教学周内，每个日期/适用大节的观测计数与占用率；范围外日期不生成零值。
- `run_summary`：最近运行编号、状态、阶段、矩阵/详情进度与更新时间，仅此项允许来自更新的运行元数据；不返回触发方式、运行范围、错误码、失败计数或任务明细。
- `query_insights`：最近 7 天成功第一页空教室查询的总次数、热门楼栋和热门时段。该项来自独立查询事件表，不属于固定快照数据，也不随当前 `campus_id/date/block` 筛选变化。

每组状态的分母是所选来源目录中的房间记录数；`free+occupied+composite+unknown+missing = rooms_in_scope`。occupied 只统计单个已知非空闲状态；composite 单列，不重复计入 occupied。详情缺失是附加指标，不能加入状态计数分母。

热力占用率定义为 `(occupied+composite)/(free+occupied+composite)`，分母为零返回 null；unknown/missing 数同时返回，图注说明“已识别观测中的占用比例”。缺失不填 0；不同日期/大节均按各自分母计算。

初始 `/context` 确定编号与默认日期，`/catalog` 确定默认块；screen 不靠服务端隐式当前块补默认。若今天范围外展示可用范围并允许用户选择，不静默显示另一天。

## 查询与缓存

不扫描完整 cell_details 计算数量，从 observations/detail_status 按快照、日期、块聚合。必要汇总可在候选验证阶段同快照生成；一旦采用预聚合，必须按 snapshot_id 存储并在发布前完成，不用跨版本可变全局计数器。

先用真实 SQL 和 EXPLAIN 检查。如果增加进程内缓存，key 必须含全部筛选和 snapshot_id，容量与 TTL 有上限；run_summary 单独短缓存或直读，不缓存成永远 running。首版无 Redis 依赖。

## 前端

`/screen` 懒加载独立布局及 ECharts 模块，内容包括覆盖/新鲜度、规模与状态卡、来源楼榜、周热力和同步概览。布局使用响应式网格，不依赖全页缩放挤小文字；容器 ResizeObserver 驱动图表 resize，组件卸载销毁实例。

同一 screen response 原子更新整屏，不为每张图挂独立可混版请求。新 context 指针出现时切换到新编号；旧 room id 不用于大屏查询，筛选按目录复核。断网标示最后成功时间，不能仅靠刷新动画伪装实时。

## 空教室查询热度

公开 `GET /api/v1/rooms/available` 在读取成功后记录第一页查询事件。事件只保留查询范围、起止大节时间、结果总数、是否带房名筛选及时间；不保存访客标识、IP、User-Agent、搜索原文或完整日志。`building_id` 仅指定单栋楼时存在，全校区查询不归入具体楼栋。

大屏查询最近 7 天事件：楼栋榜仅包含指定楼栋的查询，按时段统计包含全部成功查询。原始事件由每日清理任务和启动清理按 `ROOM_QUERY_RETENTION` 删除，默认 90 天。页面采用 2×2 图表网格增加热门查询楼栋与热门查询时段，并明确与快照口径分离。

## 测试

基准数据包含未知、组合状态、房间某周缺行、有效空详情与抓取失败。用独立 SQL 对照状态和热力分母，含全零、无有效分母、部分覆盖周和多来源相同 jsbh。浏览器检查图表数据、轮询和可见性，不做逐像素截图强绑定。
