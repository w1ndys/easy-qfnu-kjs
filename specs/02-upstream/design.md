# 02 上游客户端：设计

## 调用与错误边界

单个客户端维护 `http.Client`、CookieJar、频控器、超时、允许路径和 OCR 端口。初始只允许已记录的登录与只读查询路径；URL 固定为配置的教务来源，不能由前端传任意 URL。只跟随同源重定向，不向 OCR 或其他域发送 Cookie。

普通读重试与登录验证码尝试分开计数，采用 PRD 建议值；客户端输出带类别的错误：transport、timeout、session_expired、credentials_rejected、permission_denied、invalid_structure、ocr_unavailable。错误只带路径类别、HTTP 状态和脱敏摘要，无来源响应全文。

不因 `location` 文本认定登录成功；检查 `jsMain.jsp` 的平台文字及 `Frame0`。会话恢复由 03 统一决定，客户端不在每层嵌套自动登录。错误文案除实测类型外不能仅凭未验证关键词猜测账号错误，应保守返回登录失败诊断。

## OCR 适配器

识别器使用 `OCR_BASE_URL` 调用独立 ddddocr-fastapi 服务。通过 `POST /ocr` 提交 `image`（Base64 表单），读取 `code=200` 响应中的字符串 `data`。HTTP 客户端独立于教务会话，使用独立超时和响应大小上限。验证码图像及识别文本不落盘。

## 解析结果

- `CalendarSample`：采样日期、周次、总周数；当前周次来源固定首页 `#li_showWeek`。解析有效性验证后按 PRD 推日期。
- `TermContext`：学期编号、模式编号、校区列表；提取真实控件，校区不硬编码 1/2。
- `Building`：来源校区、dm、dmmc；AJAX 正文 JSON，不能按 text/html 头直接拒绝。
- `Matrix`：请求上下文、隐藏边界、按天排列的块、房间行、每格原文和状态；块含 `code`、小节数组、起止时间。
- `Detail`：目标格身份、记录数组、原始周次、时间标志和允许字段；空标题页返回有效空数组；内部采集保留十种已记录的结构化字段，公开投影后定；不存原始 HTML，不记录字段内容。

`kcsj = weekday数字 + block.code`。参数从当前矩阵隐含字段和表头获得；大小写属性名由 HTML 解析器统一读取。`jsbh` 只取 `tr[jsbh]`，缺失则结构异常，不去猜 input。

一条详情记录以字段组边界识别，拒绝把整页所有嵌套 tr 的聚合文本重复算入记录。多记录手写夹具覆盖重复标签，不能误将未知字段吞为下一课程。

## 验证策略

用 `httptest` 记录真实启动时间测试间隔、退避、取消、恢复约束，并检查最大并发为一；测试请求参数而非仅测试 URL 拼接函数。夹具包含标签隔开的首页周次、select 模式、text/html 头的 JSON、两列和 36 列矩阵、组合符号、标题为空详情、真实结构登录页、多条记录。固定本次事实，不为已推翻格式增加回退测试。
