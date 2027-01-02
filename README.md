# SWJTU-CLI

## 本地选课扩展

实时选课与退课由 CLI 直接向教学平台发送 SM2 加密请求（复刻官网前端 `_j` 参数）。请在独立浏览器中只保留一个已登录的教学平台标签页，不需要停留在「选修其他课程」「按优选班选课」或「选课结果查询」页面。提交前会核对学期、账号、已选课程与名额，不会强制同意冲突。执行期间请勿切换窗口或手动操作。结果以已选列表为准。

Windows 版本可双击 Start.cmd。命令行运行 swjtu-cli course login，首次启动独立浏览器，后续优先复用当前窗口。首次或会话失效时手动完成学校统一认证。请保持独立浏览器及其登录终端打开。另开窗口运行 swjtu-cli course serve，访问 http://127.0.0.1:5186 。

运行 swjtu-cli course session 或点击「重新检查」只读取本机窗口状态，不验证学校登录是否过期。「切回登录窗口」不会刷新页面。手动登录完成后点「检查选课状态」验证会话。若关闭了独立浏览器，重新运行 course login 即可，工作台下次查询时会重新连接。登录时勾选「一周内免登录」并信任设备后，ytoken 失效时 CLI 会复用 CAS 会话自动换票续登并重试一次；CAS 会话过期后仍需手动登录。执行中切换窗口或账号会中止本次任务，已停止的提交不会自动重放。

本标签页刷新时会保留候选顺序。服务将未完成任务的班号、时间和待核对班号写入 %APPDATA%\swjtu-cli\course-task.json。服务重启后不自动执行。中断的任务可恢复班号，需重新核对学期和时间并确认。若提交结果未知，必须先在学校页面核实，再手动解除暂停。取消或完成后清除任务记录。日志只保留在内存中。

查询可用 course status、course list --preferred、course list --page 1、course capacity 班号、course my。命令行提交使用 swjtu-cli course grab 班号1,班号2 --at YYYY-MM-DDTHH:MM:SS，省略时间即立即执行。输入班号列表确认后用 course state 查看结果，course cancel 只取消等待中的任务。

退课使用 swjtu-cli course drop 班号，或在工作台查询「我的已选」后点击退课按钮。退课不可撤销，确认后只提交一次、不自动重试，结果以已选课程列表为准。实时选课轮次调用实时退课接口并核实课程已从已选列表移除；预选轮次提交的是退课申请，需等待学校审核。结果未确认时会暂停并要求先在学校平台核对，再在工作台手动解除暂停。

任务使用本机时间，限未来 24 小时。执行时须保持登录与系统唤醒。course status 会显示开放状态和当前轮次。到点重新读取学校配置，未开放、学期缺失或未知模式时停止。预选（2 或 application）仅申请首个班级，按默认权重 0 处理，核对申请标记，不代表中签。实时（1 或 realtime）按顺序检查最多五个候选，满员才递补，提交后核对已选列表。选课任务每组最多写入一次，不重试、不退课、不强制处理冲突；退课须显式使用 course drop。若结果未确认，先去学校平台核对，再在工作台手动解除暂停。本地请求预算每分钟 20 次，提交至少相隔 30 秒，平台限流暂停至少五分钟。学校实际限制未知。

## 课程评价助手

已有独立登录窗口时，双击 Evaluate.cmd 或运行 swjtu-cli eval open。首次使用可运行 swjtu-cli eval login 并完成认证。打开问卷后点击「填写本门」，或在课程评价列表点击「批量填写」。批量范围为当前页可评价的课程。默认选 5 分，两条评语均可修改。请按实际体验核对。助手尊重页面的阅读倒计时，不覆盖已有答案。

默认填完后等待手动提交。勾选自动提交需要在弹窗确认课程范围与分数。出现异常、页面切换或无法确认提交时会停止。swjtu-cli eval status 只读显示当前页面进度，swjtu-cli eval stop 停止后续操作，不撤销已提交的评价。刷新页面后需重新打开助手。

适配自 [SWJTU-Auto-Evaluate](https://github.com/1837634311/SWJTU-Auto-Evaluate/tree/fc08fb9)，版权归 Semibyte 所有，MIT 许可见 internal/course/SWJTU-Auto-Evaluate.LICENSE。开发测试使用安装了 Playwright 的 Python 环境，在 Windows 上运行 python internal/course/test_evaluation.py。测试使用本地模拟页面，无需学校账号。正常使用无需 Python。

## 校园信息

西南交通大学校园信息 CLI 工具。在终端中获取校内新闻、通知公告、学术活动、图书馆资源等信息。

## 安装

```bash
go build -o swjtu-cli.exe ./cmd/swjtu-cli/
```

## 使用

### 新闻

```bash
swjtu-cli news                          # 聚合所有站点最新新闻
swjtu-cli news jdyw                     # 交大要闻
swjtu-cli news tzgg                     # 通知公告
swjtu-cli news mtjd                     # 媒体交大
swjtu-cli news xshd                     # 学术活动
```

### 学院 / 部门

```bash
swjtu-cli news civil                    # 土木工程学院
swjtu-cli news civil tzgg               # 土木学院通知公告
swjtu-cli news glxy xwtz/tzgg           # 经管学院通知公告
swjtu-cli news college                  # 聚合所有学院
swjtu-cli news party                    # 聚合党群部门
swjtu-cli news admin                    # 聚合行政部门
```

### 历史数据查询

```bash
swjtu-cli news --page 2                 # 第2页
swjtu-cli news civil tzgg --from 2026-01-01 --to 2026-03-31
swjtu-cli news --from 2026-06-01        # 6月以来所有新闻
swjtu-cli news --max-pages 5            # 最多翻5页
```

### 详情页补日期

部分学院网站列表页不显示日期，用 `--detail-date` 从文章详情页抓取：

```bash
swjtu-cli news civil --detail-date      # 从详情页补全缺失日期
```

### 缓存机制

新闻数据默认缓存5分钟，用 `--nocache` 绕过：

```bash
swjtu-cli news civil                    # 使用缓存（5分钟有效）
swjtu-cli news civil --nocache          # 绕过缓存，强制刷新
```

### 图书馆

```bash
swjtu-cli lib db                        # 数据库导航
swjtu-cli lib news                      # 图书馆新闻
swjtu-cli lib search "人工智能"          # 学术文献检索（全文）
swjtu-cli lib search "水资源" title     # 按题名检索
swjtu-cli lib search "王红瑞" author    # 按作者检索
swjtu-cli lib search --page 2           # 第2页
```

### 阅读文章

```bash
swjtu-cli read <文章URL>                # 查看全文、图片、附件
```

### 下载附件

```bash
swjtu-cli download <文件URL>            # 下载单个文件
swjtu-cli download-all <文章URL>        # 下载文章全部附件(Excel/Word/PDF/图片)
```

### 统一登录与浏览器抓取

对于需要统一身份认证、但没有开放 API 的业务系统，使用独立浏览器会话：

```bash
swjtu-cli auth login https://one.swjtu.edu.cn/       # 浏览器中手动完成登录
swjtu-cli auth fetch https://one.swjtu.edu.cn/ --out page.html --wait 3
swjtu-cli auth profile                               # 查看独立会话目录
```

程序会启动专用的 Chrome/Chromium profile。密码、验证码和二次验证均由用户在浏览器中完成，CLI 不读取日常浏览器 profile，也不保存原始密码。可通过 `SWJTU_CLI_BROWSER` 指定浏览器可执行文件。

### 站点管理

```bash
swjtu-cli sites                         # 列出所有70个二级站点
swjtu-cli sites college                 # 只看学院
swjtu-cli test-all                      # 全量测试
```

## 支持的站点

70个二级单位网站，分为5类；校新闻网另提供3个内容 feed：

| 分类 | 数量 | 命令 |
|------|------|------|
| 教学科研单位 | 31 | `news college` |
| 党群部门 | 11 | `news party` |
| 行政部门 | 20 | `news admin` |
| 直属单位与企业 | 6 | `news unit` |
| 研究院 | 2 | `news institute` |
| 校新闻网内容 feed | 3 | `news jdyw/mtjd/ybdt` |

每个站点都有独立的 `internal/scraper/adapter_<siteid>.go` 注册入口。站点可以共享
`boda.go` 的底层工具，但列表和详情解析都通过各自 adapter 挂载；对于 SPA、登录页或
不可访问站点，adapter 返回可诊断错误，不伪装成成功的空列表。目前这类站点包括：
`sist`, `xg`, `jwc`, `sro`, `fad`, `cwc`, `lib`, `journals`。

## 技术栈

- Go (标准库)
- goquery (HTML解析)
- chromedp (独立 Chrome/Chromium 浏览器控制)
- SM2/SM3 请求加密（复刻扬华学堂前端 `_j` 参数）
- 博达 Visual SiteBuilder 9 CMS 适配（共享底层工具 + 每站独立 adapter）
- 维普智图 API（图书馆学术检索）

## 测试

```bash
go test ./internal/scraper/             # 运行解析器单元测试
swjtu-cli test-all                      # 全量站点测试
```

归档服务提供的实网审计器会输出每个 feed 的列表条数、列表日期和详情字段，并把异常
详情页保存到 `/tmp/audit-raw/`：

```bash
cd ../swjtu-archive
go run ./cmd/audit
go run ./cmd/audit -site ctt
```

### Go SDK

归档服务等 Go 程序可以直接使用 `pkg/sdk`，不需要解析 CLI 的终端输出：

```go
client := sdk.New(sdk.Options{})
feeds := sdk.Feeds()
items, _ := client.ListFeed(ctx, feeds[0], 1)
article, raw, _ := client.FetchArticleSnapshot(ctx, items[0].URL)
resource, _ := client.DownloadResource(ctx, article.Images[0])
defer resource.Body.Close()
```

SDK 保留列表解析、文章正文 HTML、图片/附件 URL 和流式资源下载；现有命令行行为保持不变。

单元测试使用 `testdata/` 下保存的HTML快照，不依赖网络。

## 目录结构

```
swjtu-cli/
├── agent/                  # Agent 指令文件
│   ├── AGENTS.md           # 架构文档
│   └── broken-sites.md     # 不可达站点记录
├── cmd/swjtu-cli/          # CLI 入口
│   └── main.go
├── internal/
│   ├── scraper/            # 爬虫层
│   │   ├── agg.go          # 聚合并发抓取
│   │   ├── boda.go         # 博达CMS通用解析器
│   │   ├── boda_test.go    # 解析器单元测试
│   │   ├── cache.go        # HTTP缓存（5分钟TTL）
│   │   ├── client.go       # HTTP客户端
│   │   ├── adapter_<siteid>.go # 每个网站独立的列表/详情 adapter
│   │   ├── adapter_registry_test.go # 全站 adapter 覆盖检查
│   │   ├── library.go      # 图书馆API客户端
│   │   ├── sites.go        # 站点元数据注册表
│   │   └── testdata/       # 单元测试 HTML 快照
│   ├── browser/             # 独立浏览器会话与渲染页面抓取
│   └── model/
│       └── news.go         # 数据模型
├── go.mod
├── go.sum
├── .gitignore
└── README.md
```
