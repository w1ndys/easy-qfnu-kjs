# 教务系统请求与响应结构（脱敏参考）

- 最近实测：2026-12-08；历史样本：2026-10-23 等
- 来源：教师账号登录与只读 HTTP 请求、当前页面表单和点击详情脚本
- 用途：后续重写、排障、写解析器时查请求参数与响应结构
- 边界：不保存账号、密码、Cookie、Token、验证码、原始完整页面；示例中的 id、会话、楼号、房号均为占位符

> 本文保留上游 HTTP 事实，不继承旧 PRD 或实现方案。2026-12-08 已重新验证登录、首页周次、学期、校区和楼列表、节次初始化、单周矩阵及占用详情；具体证据与未验证范围见第 10 节。新项目基线见 [AGENTS.md](../AGENTS.md)。
> 当前接口说明以 2026-12-08 实测和页面脚本为准；历史补充与未验证项单独标注，不混作当前响应格式。脱敏结构示例以占位符替换房间、楼和模式 id，保留已确认的控件、字段与参数结构。

## 1. 通用约定

- 探测根地址：`http://zhjw.qfnu.edu.cn`。本次 HTTP 可用；浏览器升级到 HTTPS 后出现 502，不能据此认定原 HTTP 服务不可用。
- 编码：页面正文 UTF-8；表单 `application/x-www-form-urlencoded`；明细用 GET 查询串。
- 会话：登录后带 `Cookie: JSESSIONID=<会话>`；本次已遇到业务请求 HTTP 200、正文却为“用户登录”页，表单指向 `/jsxsd/xk/LoginToXkLdap`。这不是有效空结果。
- 客户端请求头（实测可用）：
  - `User-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36`
  - 本次请求同时带 `Referer: http://zhjw.qfnu.edu.cn/`
  - POST 带 `Content-Type: application/x-www-form-urlencoded`
  - GET 同样使用上述请求头和同一 Cookie；是否可以省略这些头未单独测试
- 本次有效数据页和会话失效页均返回 HTTP 200，需检查页面身份。当前失效样本具有 `用户登录` 正文和 `/jsxsd/xk/LoginToXkLdap` 表单；历史另记录过 `非法访问`，本次未重现。
- 上游强制频率上限、会话有效期及本次会话失效的原因尚未验证，见第 10 节；新系统当前频控配置见 [backend-sync.md](backend-sync.md)，不是上游频率保证。

## 2. 登录

### 2.1 打开登录页

```http
GET / HTTP/1.1
Host: zhjw.qfnu.edu.cn
User-Agent: Mozilla/5.0 ...
```

本次响应：HTTP 200，HTML，8,992 字节。大小仅为样本统计，不作解析条件。

- 标题：`登录`
- `JSESSIONID` 用于后续请求的同一会话；Cookie 其他属性不作为本次记录的解析条件。
- 关键结构：

```html
<form id="loginForm" name="loginForm" action="/Logon.do?method=logonLdap" method="post">
  <input id="userAccount" name="userAccount" type="text">
  <input id="userPassword" name="userPassword" type="password">
  <input id="RANDOMCODE" name="RANDOMCODE" type="text">
  <input id="encoded" name="encoded" type="hidden">
  <img id="SafeCodeImg" src="/verifycode.servlet" width="80px" height="40px">
</form>
```

### 2.2 验证码

```http
GET /verifycode.servlet HTTP/1.1
Cookie: JSESSIONID=<会话>
```

响应：

- 200
- **JPEG**，80×40，响应 `Content-Type: image/jpeg;charset=utf-8`（本次重新确认；不要按 PNG 硬编码）
- 必须与后续登录请求共用同一个 Cookie 会话
- 识别结果作为 `RANDOMCODE` 提交。OCR 服务的选择和响应格式不属于本接口。

### 2.3 取登录参数

```http
POST /Logon.do?method=logon&flag=sess HTTP/1.1
Content-Type: application/x-www-form-urlencoded
Cookie: JSESSIONID=<会话>

（空表单）
```

响应正文：

```text
<scode>#<sxh>
```

- `scode` 是插入用的字符池，`sxh` 是每位要插入的长度数字串。
- 正常流程要求取得可按上述结构解析的字符池和长度串；`no` 是历史失败记录，本次未重现，见第 10 节。

### 2.4 生成 encoded

```text
code = username + "%%%" + password
encoded = ""
for i in 0..len(code)-1:
    if i < 20:
        encoded += code[i]
        encoded += scode[0 : int(sxh[i])]
        scode = scode[int(sxh[i]) :]
    else:
        encoded += code[i:]
        break
```

- 只对前 20 个字符插 `scode`；剩余原样追加。
- `username`/`password` 的字符按原样处理。

### 2.5 提交登录

```http
POST /Logon.do?method=logonLdap HTTP/1.1
Content-Type: application/x-www-form-urlencoded
Cookie: JSESSIONID=<会话>

userAccount=&userPassword=&RANDOMCODE=<验证码>&encoded=<encoded>
```

- `userAccount`、`userPassword` 留空；凭据在 `encoded` 里。
- 2026-12-09 实测提交成功返回 HTTP 302，同站 `GET /jsxsd/xk/LoginToXk` 再跳到教师首页。客户端只允许在这次登录提交后用 GET 访问中间页，并通过下一节的受保护页面确认会话。不能仅因提交响应含 `location` 或“正在登录”就认定成功，也不对未记录的脚本跳转格式作推测。
- 本次一次识别错误的验证码明确返回 `验证码错误`；换新验证码后登录成功。其余失败文案来自历史记录，列在第 10 节，不作为本次已验证的响应。

### 2.6 验证登录

```http
GET /jsxsd/framework/jsMain.jsp HTTP/1.1
Cookie: JSESSIONID=<会话>
```

- 本次登录成功后，该路径返回 HTTP 200，正文含 `教学一体化服务平台`，并具有 `iframe#Frame0` 指向 `/jsxsd/framework/jsMain_new.jsp?t1=1`。
- 这是本次已验证的登录确认路径；若返回登录表单或缺少预期页面结构，停止把该响应当作已登录页面。

## 3. 学期页

```http
GET /jsxsd/kbxx/jsjy_query HTTP/1.1
Cookie: JSESSIONID=<会话>
```

本次响应：HTTP 200，HTML，48,140 字节。大小仅为样本统计。

- 学期编号读取隐藏字段 `input#xnxqh` 的 `value`，本次为 `2026-2027-1`；不从整页随意匹配一个学期字符串。
- 节次模式控件为 `select#kbjcmsid`，当前只有一个选项“默认节次模式”：

```html
<input type="hidden" id="xnxqh" name="xnxqh" value="2026-2027-1">
<select id="kbjcmsid" name="kbjcmsid">
  <option value="<节次模式 id>">默认节次模式</option>
</select>
```

- `kbjcmsid` 由页面当前选择项取得，同时用于节次初始化、矩阵查询和详情；具体 id 从响应读取。
- 教学楼下拉 `select#jxlbh` 初始只有值为空的 `-请选择-`，楼列表通过 AJAX 填充。
- 校区下拉为 `select#xqbh`；本次有“曲阜校区”“日照校区”“曲阜校区西区”。周次下拉最大值是 30，与首页总周数 18 不同，不能用下拉最大值当作本学期总周数。

## 4. 首页周次与日期换算

登录验证页 `/jsxsd/framework/jsMain.jsp` 内含：

```html
<iframe id="Frame0" src="/jsxsd/framework/jsMain_new.jsp?t1=1"></iframe>
```

首页周次从该内嵌页读取：

```http
GET /jsxsd/framework/jsMain_new.jsp?t1=1 HTTP/1.1
Cookie: JSESSIONID=<会话>
```

2026-12-08 实测及 2026-12-09 教师端浏览器 HAR（第 22 条请求，HTTP 200）的原始响应片段：

```html
<div id="li_showWeek" ...>
  <span class="main_text main_color">第12周</span>/18周
</div>
```

- 提取 `#li_showWeek` 的文本后为 `第12周/18周`，**没有“共”字**；当前周为 12，总周数为 18。先提取节点文本，再按 `第\s*(\d+)\s*周\s*/\s*(\d+)\s*周` 解析，不要在包含标签的原始 HTML 上直接匹配整句纯文本。
- 本项目已确定使用首页周次。页面不直接返回开学日期；按当前日期与周次倒推的是**第 1 教学周周一**，不是报到日或首个上课日。
- 按 `Asia/Shanghai`，周一为 1、周日为 7：`第1周周一 = 当前日期 - (星期序号 - 1)天 - (当前周次 - 1) × 7天`。以本次 2026-12-08、第 12 周计算，起点为 2026-09-21；第 18 周为 2027-01-18 至 2027-01-24。日期为本地推算，依赖教学周连续、从周一开始的前提。

2026-12-09 的浏览器 HAR 中，内嵌页收到原始周次 HTML 后，通过 `#kbLoading` 的 jQuery `.load()` 发起第 50 条请求。这条请求加载所选日期的课表并更新 `#li_showWeek`，首次加载和切换日期都调用同一个接口。

```http
POST /jsxsd/framework/main_index_loadkb.jsp HTTP/1.1
Content-Type: application/x-www-form-urlencoded
Cookie: JSESSIONID=<会话>

rq=YYYY-MM-DD
```

- 2026-12-09 浏览器 HAR 首次加载的表单包含 `rq=2026-12-09`、`sjmsValue`，`Referer` 为 `/jsxsd/framework/jsMain_new.jsp?t1=1`。内嵌页脚本从页面的 `#sjms` 读取 `sjmsValue`，切换日期时还会传 `iskhfs`。本次 HAR 仅捕获首次加载，未验证切换日期的响应。
- 两天的 `POST` 样本均返回 HTTP 200，响应脚本包含：

```text
$("#li_showWeek").html("<span class=\"main_text main_color\">第12周</span>/18周");
```

- 浏览器在内嵌页的原始 HTML 中已有 `第12周/18周`，随后在课表响应中收到了同样的值。后端优先读取原始 HTML，仅在内嵌页请求返回 HTTP 404 时读取课表片段内的 DOM 赋值。早先 2026-12-09 后端联调曾观测到 HTTP 404，同日 HAR 的浏览器请求返回 200，差异原因尚未确认。
- 当前记录的调用方法为 POST；GET 的历史记录与其他学期、假期行为见第 10 节。首页缺少有效周次时，本项目不自行猜测。

## 5. 教学楼列表（AJAX）

```http
GET /jsxsd/kbxx/jsjy_processAjax?xqid=1&requestType=jxl HTTP/1.1
Cookie: JSESSIONID=<会话>
```

参数：

- `xqid`：AJAX 的校区参数，区别于主查询表单的 `xqbh`。校区编号和名称从 `select#xqbh option` 读取：`1` 为“曲阜校区”、`2` 为“日照校区”，西区为页面提供的不透明 id，名称为“曲阜校区西区”。
- 本次实测 `requestType=jxl` 返回楼列表。当前页面脚本还使用 `jxq`、`gnq`、`js`、`newjs` 等联动类型，其他类型的完整参数和响应未在本次逐一验证。

响应正文是 JSON，但本次 `Content-Type` 为 `text/html;charset=utf-8`；不能要求它必须声明 `application/json`：

```json
[
  { "dm": "B001", "dmmc": "1号教学楼" },
  { "dm": "B002", "dmmc": "2号教学楼" }
]
```

- `dm` 对应查询参数 `jxlbh`；`dmmc` 是展示名。
- `jxlbh` 是楼编号字段，`jsmc_mh` 是房名关键词字段；不能用楼名替代楼编号。历史集合对照见第 10 节。
- 2026-12-08 三个校区下分别返回 26、11、7 条楼列表记录；是否存在跨校区重复或归属关系未验证，不能直接相加当作去重楼数。

### 5.1 初始化节次下拉

当前查询页脚本调用：

```http
GET /jsxsd/kbxx/initJc?xnxq=YYYY-YYYY-N&kbjcmsid=<节次模式 id> HTTP/1.1
Cookie: JSESSIONID=<会话>
```

本次 JSON 正文为 `{"mtdjs":12,"success":true}`，响应同样声明 `text/html`。页面据此生成 `jc`、`jc2` 的 `01` 至 `12` 选项，表示**小节编号**，不是五个大节的序号。

## 6. 周矩阵

```http
POST /jsxsd/kbxx/jsjy_query2 HTTP/1.1
Content-Type: application/x-www-form-urlencoded
Cookie: JSESSIONID=<会话>

typewhere=jszq
xnxqh=YYYY-YYYY-N
xqbh=<校区编号>
jxlbh=<楼编号>
jsmc_mh=
zc=<周次>
zc2=<周次>
xq=1
xq2=7
kbjcmsid=<节次模式 id>
```

- 本次按当前表单字段请求，传入 `xqbh`、`kbjcmsid`；未传 `jc`、`jc2`、`jszt`，`jsmc_mh` 留空。`zc=zc2` 限定单周，`xq=1,xq2=7` 覆盖整周。`jsbh` 可再指定单间教室，已实测返回单间。
- 响应（200，HTML，约 170KB/30 间房）包含两张表：

```html
<table id="dataListHeader" ...> ... </table>
<table id="dataList" name="kbDataTable" ...>
  <tr height="60">
    <td></td>
    <td id="jc0" tdvalue="0102" tdKssj="08:00" tdJssj="09:30">01<br>02</td>
    <td tdvalue="030405">03<br>04<br>05</td>
    ...
  </tr>
  <tr jsbh="R0001" onclick="...">
    <td>1号教学楼101(90/0)</td>
    <td ondblclick="clickTd(this)"><font color='black'>◆</font></td>
    <td></td>
    ...
  </tr>
</table>
```

结构要点：

- `dataListHeader` 在 `dataList` 之前；按 id 精确选 `dataList`，不要用前缀匹配。
- **本次未筛选节次、覆盖整周的样本**表头行 36 个 `td`，其中 35 个带 `tdvalue`；第一个房间列不带。筛选星期、节次后列数会变化，不能把 36 列写死为所有响应的合法性条件。
- 本次整周样本的 35 个块格按天重复 5 大节，实际编码读取表头：
  - `0102` → 01、02
  - `030405` → 03、04、05
  - `0607` → 06、07
  - `0809` → 08、09
  - `101112` → 10、11、12
- 本次整周数据行 36 个 `td`：1 个房间列 + 35 个状态格；与对应响应表头对齐。
- 房间编号从数据行 `tr[jsbh]` 读取，本次房间列没有 checkbox。当前接口不采用从 checkbox 或任意 input 回退取房间编号的规则。
- `tdKssj`、`tdJssj` 给出大节起止时间；HTML 属性名经解析器处理后可能变成小写。
- 本次房名包含容量片段，脱敏示例为 `1号教学楼101(90/0)`；`jsbh` 与显示房名是独立字段。历史其他括号形式见第 10 节，房名规范化规则另行设计。
- 状态格：

下表单个符号的名称由当前查询页 `select#jszt` 选项确认；本次矩阵实际出现的组合和空白另在表后说明。

| 原文 | 语义 |
|---|---|
| 空 | 空闲 |
| `◆` | 正常上课 |
| `Ｊ` | 借用（全角 J） |
| `Ｘ` | 锁定（全角 X） |
| `Κ` | 考试（希腊 Kappa） |
| `Ｇ` | 固定调课（全角 G） |
| `Ｌ` | 临时调课（全角 L） |
| `M` | 跨模式占用（ASCII） |
| 多个已知符号 | 复合占用，例如 `◆Ｊ` |
| 其它文本 | 当前记录未覆盖其语义 |

- 本次格子实际出现空白、`◆`、`Ｊ`、`◆Ｊ`，空白表示空闲；“完全空闲”是查询控件中的 `jszt=8` 选项，不是本次格子文本。

### 6.1 星期与节次筛选的实际含义

- `xq=xq2=1` 可限定周一；其他星期使用 1 至 7。
- `jc`、`jc2` 是小节边界。实测在单间教室、单周、周一条件下，`jc=jc2=01` 和 `jc=jc2=02` 都只返回大节 `0102`；`jc=jc2=03` 只返回大节 `030405`。
- 此时响应只有房间列加一个大节列，不是单独的小节状态。因此“起止节次相同”可以限定某小节所在大节，但不能把 `03` 解释为第三大节，也不能据此承诺提供独立小节状态。
- 指定完整大节时可按其表头编码确定所含小节的起止范围；跨大节、不连续节次和其他模式的边界行为尚未逐一验证。

### 6.2 双击单元格的两类入口

- 当前页面使用 `ondblclick="clickTd(this)"`，不是单击打开。
- 有内容的格子进入只读占用详情 `/jsxsd/kbxx/jsjy_jszyqk`。
- 空白格在当前教师页面脚本中进入 `/jsxsd/kbxx/jsjy_add_main`，属于教室借用入口。**同步程序不应跟随该入口**；本次未请求该页面或提交借用操作。
- 详情参数从该矩阵响应的隐藏字段与对应表头取得，包括周次、节次范围、星期范围、节次模式和时间；不要用另一份矩阵的参数拼接当前格子。

## 7. 完全空闲筛选（房间列表模式）

本节为 2026-10-23 历史探测，本次未重新验证 `jszt=8`；不作为本轮矩阵同步的必需调用。

```http
POST /jsxsd/kbxx/jsjy_query2 HTTP/1.1
Content-Type: application/x-www-form-urlencoded

typewhere=jszq&xnxqh=YYYY-YYYY-N&jxlbh=<楼编号>&jsmc_mh=&bjfh==
&jszt=8&zc=<周次>&zc2=<周次>&xq=1&xq2=1&jc=01&jc2=02
```

- `jszt=8` 是“完全空闲”筛选：返回所选日期与节次范围内整间教室全空的房间列表。
- 响应是**房间列表**，不是矩阵；`table#dataList` 每行 2 列（房间、状态），没有 35 格。
- 实测：Q10 周一 01–02 节返回 17 间；整周 `xq=1..7` 时 Q10 返回 0 间、Q03 返回 49 间。
- 这是房间级、按范围成立的结论，不是格子状态。不能仅据此保证本地聚合与教务筛选完全一致；上游是否存在其他不可见条件尚未验证。

## 8. 占用明细

```http
GET /jsxsd/kbxx/jsjy_jszyqk?xnxqh=YYYY-YYYY-N&jsbh=R0001&kcsj=10102&xq=1&typewhere=jszq&startZc=12&endZc=12&startJc=&endJc=&startXq=1&endXq=7&kssj=08%3A00&jssj=09%3A30&jszt=&type=add&kbjcmsid=<节次模式 id> HTTP/1.1
Cookie: JSESSIONID=<会话>
```

- `kcsj` 由星期数字与表头 `tdvalue` 拼接：周一的大节 `0102` 得到 `10102`；不是星期数字拼接大节序号。
- `xq` 与 `kcsj` 第一位一致。
- `kbjcmsid` 来自学期页。
- `startZc/endZc` 继承矩阵查询周次，本次传 `12/12` 已返回正常详情；用同一格请求 `17/17` 返回有效的无记录详情页，证明本样本中周次过滤生效。
- 整周、未筛选小节的矩阵会给出空 `startJc/endJc`、`startXq=1/endXq=7`；`kcsj` 与 `xq` 定位双击的大节和星期。筛选过的矩阵应原样继承其非空边界，不能一律留空。
- `kssj/jssj` 来自表头属性；本样本为 `08:00/09:30`，不写死作全校统一时间。
- URL 中 `type=add` 是当前只读详情脚本实际携带的参数；它不等于执行新增操作，需与借用入口路径区分。
- 本次有记录响应为 HTTP 200、HTML、5,971 字节，结构分两部分。下例省略部分字段并脱敏房间及课程名；周次保留实测值：

```html
<center id="alldiv">
  <table id="tab1">
    <tr><td class="toolstitle">教室占用情况</td></tr>
  </table>
</center>

<form id="Form1" ...>
  <table border="1">
    <tr><td>
      <table border="0">
        <tr>
          <td width="173" align="right" bgcolor="#EFEFEF">教室状态：</td>
          <td width="9"></td>
          <td width="560">正常上课</td>
        </tr>
        <tr>
          <td align="right" bgcolor="#EFEFEF">教室：</td>
          <td></td>
          <td>1号教学楼101</td>
        </tr>
        <tr>
          <td align="right" bgcolor="#EFEFEF">周次：</td>
          <td></td>
          <td>1-5,7-16</td>
        </tr>
        <tr>
          <td align="right" bgcolor="#EFEFEF">时间标志：</td>
          <td></td>
          <td>单双周</td>
        </tr>
        <tr>
          <td align="right" bgcolor="#EFEFEF">课程：</td>
          <td></td>
          <td>某课程</td>
        </tr>
        <!-- 本次响应还包含时间、节次、备注、申 请 人、任课教师等行，此处省略 -->
      </table>
    </td></tr>
  </table>
</form>
```

结构要点：

- **`table#tab1` 只是标题表**，里面没有字段；字段在后面的嵌套表格里。
- 字段行固定三列“标签 / 空列 / 值”，标签带全角冒号（`教室状态：`、`课程：`、`周次：`、`时间标志：`）。
- 在嵌套明细表中读取三列字段行，不能把外层布局表行当成字段行，也不能只读取标题表。
- 本次有记录响应中的标签依次为 `教室状态：`、`教室：`、`时间：`、`节次：`、`周次：`、`时间标志：`、`备注：`、`申 请 人：`、`课程：`、`任课教师：`。哪些字段存储和展示由新需求决定，不沿用旧版“四字段白名单”。
- 本次有记录样本包含一条占用记录；历史多记录样本未在本次重测，见第 10 节。
- 2026-12-09 格物楼考试样本中还有 `监考人` 等附加字段，采用同样的“标签 / 空列 / 值”三列行。附加字段可出现在有效记录内，字段集合随占用类型变化。复验同一格返回一条记录。
- **按周过滤不改写记录的原始周次**：本次第 12 周请求返回的“周次”为 `1-5,7-16`，“时间标志”为“单双周”，包含两个逗号分隔的区间。
- 本次有效无记录样本（第 17 周）为 HTTP 200、HTML、2,901 字节，**存在 `table#tab1` 标题，没有明细字段记录**，可解析为空列表；这与从周矩阵双击空白格进入借用页是两种请求行为。
- 未出现预期标题时，先检查是否返回登录页；其他不符详情结构的响应作为解析异常，不能当成空记录。页面大小不能用于替代结构判断。
- 该记录原始范围覆盖目标第 12 周以外的周次；它与请求的目标周是两个不同信息。本项目采集当前周至学期末，无需为补齐原始范围而请求已过去的周。

## 9. 关键坑点

- **精确定位 HTML 结构**：`dataListHeader` 在 `dataList` 前，前缀匹配会选错表；明细字段也不在 `tab1` 里。本轮后端使用 goquery 解析，库选择见技术选型文档。
- **验证码是 JPEG**，不是 PNG；`/verifycode.servlet` 要与登录同一 Cookie 会话。
- **登录不是 CAS**：强智直登 `/Logon.do?method=logonLdap`；旧文档的 CAS 描述作废。
- **会话失效**：本次已观察到 200 登录页；失效原因和有效期未确定。历史单会话现象见第 10 节，采集与排障避免并行登录。
- **`kbjcmsid` 来源**：读取当前 `select#kbjcmsid` 的选择值，不猜测或硬编码。
- **`jsbh` 是唯一身份**：房名可重复、带容量；不要用房名做主键。
- **`完全空闲` 不是格子文本**：格子空白就是空闲；`jszt=8` 是房间级筛选。
- **明细标签带冒号**：比较前去掉空白与末尾 `：`/`:`。
- **200 不等于数据页**：当前失效样本为“用户登录”页及其登录表单；不能将缺少矩阵或详情标题的响应直接当成空结果。
- **按当前控件解析、按响应表头读列**：`kbjcmsid` 为 select；矩阵列数随星期和节次过滤变化。
- **不要把空白格双击当成详情**：当前页面会进入借用入口，采集只请求只读详情路径。
- **不要从周次下拉最大值推总周数**：本次下拉到 30，但首页是 18 周。
- **请求频率**：本次核对采用约 1 秒最小请求间隔；这不是上游强制上限，新系统具体参数另行确定。

## 10. 探测记录与验证边界（脱敏）

### 2026-12-08 重新验证

| 项目 | 实测结果 |
|---|---|
| 登录 | 教师端直登成功；验证码 JPEG；账号、密码与 Cookie 不落盘 |
| 首页 | `jsMain.jsp` 嵌入 `jsMain_new.jsp?t1=1`，`#li_showWeek` 文本为 `第12周/18周`，没有“共”字 |
| 学期 | `2026-2027-1`；`kbjcmsid` 是 select；周次选项上限 30，不代表学期长度 |
| 节次初始化 | `initJc` 返回 `mtdjs=12, success=true`，控件值为小节编号 |
| 楼列表 | 曲阜 26 条、日照 11 条、西区 7 条；未核对跨校区去重 |
| 第 12 周矩阵 | 某楼 30 间 × 35 格：空白 652、`◆` 324、`Ｊ` 73、`◆Ｊ` 1；约 168KB |
| 单小节筛选 | 01、02 均对应大节 0102，03 对应 030405；单日单大节时仅两列 |
| 学期末样本 | 同一房间第 18 周、周一指定节次的矩阵请求成功，未遍历全部剩余周 |
| 详情周次过滤 | 同一格第 12 周有记录，原始周次 `1-5,7-16`；第 17 周有标题但无记录 |
| 会话失效 | HTTP 200 的登录页确实出现，未当作空结果；失效原因未确定 |

本次用独立会话、约 1 秒最小请求间隔，只进行了少量只读样本核对。未请求借用入口、未执行写操作、未运行全量同步。原始业务 HTML 仅在进程内处理，结束后清除；账号、密码、Cookie、验证码及个人信息不进入文档或 Git。

本次矩阵只采到空白、`◆`、`Ｊ`、`◆Ｊ`；其他符号的名称由当前状态下拉确认，其实际矩阵样本未采集。本次还未验证其他学期、假期与非连续教学周、多条详情、不同节次模式、详情的全部节次边界、`jszt=8` 筛选、跨校区楼和房间去重、上游强制频率上限。

### 历史补充与当前证据不足项

- 历史记录有同账号在别处登录使原会话失效的现象；本次只观察到失效结果，没有验证具体触发原因或固定有效期。
- 历史失败响应包括登录参数接口返回 `no`，登录文案含 `密码错误`、`用户名或密码错误`、`您提供的用户名或者密码有误`、`验证码不正确`，以及业务页出现 `非法访问`。本次仅实测了 `验证码错误` 与“用户登录”页，不将其他文案写成当前已验证的固定格式。
- 历史记录有 GET 携带 `rq` 访问 `main_index_loadkb.jsp`、矩阵行内 input/checkbox 带房间编号、单格多条详情等情形。当前调用说明采用本次已验证的 POST、`tr[jsbh]` 和单记录样本；这些旧变体不作为当前解析回退规则。
- 旧记录中的周次文本样本为“第5周 /16周”“第6周/16周”；没有可核对的带“共”字的原始样本。当前首页以 `第12周/18周` 及其 DOM 结构为准。
- 历史格子原文还记录过 `空闲`，本次矩阵未出现，不当作本次已验证的格子格式。历史房名有方位、校区括号；按楼查询和按楼名关键词查询的集合不相等。学生端 `kbxx_classroom_ifr` 曾只返回有正常课的教室，借用、锁定显示空白且不含 `jsbh`，本次未重测学生接口。
- 其他节次模式、跨大节边界、跨校区去重、非教学期的周次表现和上游限流阈值尚无本次实测结论；不推断默认结果。

### 2026-10-23 等历史样本

- 学期：`2026-2027-1`，历史记录的当前周为 5、总周数为 16；曲阜 26 栋、日照 11 栋。这里是历史数值摘要，不是原始页面文字的逐字引用。
- 登录页约 9KB；验证码 80×40 JPEG；学期页约 43KB；周历页约 5KB。
- Q10 第 5 周矩阵约 169KB、30 行 × 35 格；`◆` 345、`Ｊ` 114、空白 591。
- 26 栋全学期聚合矩阵：空白 36,474、`◆` 2,706、`Ｊ` 974，复合 50+；“完全空闲”0。
- 明细：有课格约 6KB，空格约 3KB；实测解析出 `教室状态=正常上课、课程=某课程、周次=1-16、时间标志=单双周`。
- 旧版 2025-2026-3 四周快照：状态 8（完全空闲）出现 0 次。

> 原始响应含教师姓名、课程、教室安排等，未入库；本文只保留脱敏结构与少量片段。
