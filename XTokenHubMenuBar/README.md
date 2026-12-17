# XTokenHubMenuBar

XTokenHub 的 macOS 菜单栏伴侣应用 —— 类 iStat Menus 的 token 用量监控,基于 SwiftUI + Liquid Glass(液态玻璃,macOS 26+)。

纯前端实现:**零后端改动**,仅消费 XTokenHub 现有的管理 API(`/api/v1/*`)与 WebSocket 长连接(`/api/v1/ws`)。

## 功能

- **菜单栏实时指标自由组合**:设置中按需勾选 图标 / 今日请求数 / 今日 Token / 缓存命中率 / 今日花费 / 实时速度 / 峰谷状态,如 `482 · 3214.45万 · 96.0% · $1.234 · 12/s`(默认 数量+速度;峰谷状态显示单字 `峰`/`谷`,取最近切换的模型)
- **悬浮窗(适配刘海屏)**:置顶的两列迷你统计卡 / 紧凑摘要条两种形态,菜单栏与浮窗**各选各的指标**,可把指标从顶部菜单栏分流出来,避免刘海屏可用宽度太短导致长文本被系统静默裁掉。悬浮窗默认在屏幕右上角、菜单栏下方(天然避开刘海),可拖动并记住位置;菜单栏项可完全隐藏,此时单击浮窗或右键菜单即可打开完整面板 / 设置 / 恢复默认位置。两个入口至少保留一个(关掉最后一个时自动打开另一个)
- **下拉面板**(内容对齐 Web 仪表盘;**系统 Liquid Glass 为主材质**,分区为独立玻璃模块:
  - 玻璃形状「少而大」:九宫格等小区块合并成一块玻璃 + 内部发丝线分格,不做「每小块各自玻璃 + 密排」
    —— 小玻璃的镜面硬边会在 10pt 窄缝里互相挤压成脏灰边(液态玻璃只适合大面、且要有间隔)
  - 分区间距 16pt > `GlassEffectContainer` spacing 8pt,相邻玻璃不半融合,间隔里透出下层
  - 面板内部不使用投影、不加不透明底色:玻璃的折射与高光自身就是层次
  - 玻璃档位取 `.clear`(文档中更透的一档;`.regular` 是可读性优先档,会主动加底衬、天生偏实)。
    系统设置 → 外观 → Liquid Glass 的「清透 / 着色」会整体调节系统玻璃透明度,同样作用于这里
  - 已知上限:面板自身已是一层系统玻璃,内容再叠一层玻璃 —— 两层各自提亮一次,这是「看着像毛玻璃」的主因,
    也是 `MenuBarExtra` 下透明度的天花板。要更透只能去掉其中一层(内容直接坐在面板玻璃上,不再自建玻璃面)
  - 连接状态 + 实时输出速度 X/s + 活跃流数(WS `stats.throughput`,2Hz)
  - 九宫格统计:请求/错误/Token·今日、缓存命中、平均耗时、透传占比、累计 Token、峰值 Token、连续天数。同一张面内以发丝线分格(而非九个独立玻璃磁贴),大数值的 万/亿 数量级降为次级字号(悬停查看口径)
  - 花费卡:今日花费(+预计今日)、本月累计(+月度预算与超支时点)、本月预计(近 7 日均速/本周期线性 + 置信度),口径同 Web 仪表盘
  - 峰谷价目卡:配置了高峰时段价的模型逐个列出一行 —— 状态点与当前时段(高峰价/空闲价)、生效的输入/输出单价(每百万 token、行自身币种)、切换倒计时;悬停查看双档费率(空闲侧附折扣)与时段规则。**没有任何配置时段价的模型时整卡隐藏**,面板其余内容不受影响
  - 渠道与余额卡:只列出能查询出余额/额度的渠道(启用/停用状态色点、接口风格)与上游账户余额;DeepSeek 按官方接口查询,余额以**上游原币种**展示(如 ¥),OpenCode Go 显示额度;查询失败或不支持的渠道不占位
  - Token 趋势图 + 范围切换:实时(分钟桶)/ 24h / 7天 / 30天(Swift Charts)
  - 模型 TOP · 今日(条形排行)
  - 调用方 TOP · 30 天(`stats/by-key`,同 Web 口径)
  - 实时请求流:`request.started` 插入"生成中"行,`request.completed` 按 `req_id` 原位替换;三行富行常驻展示协议/转发模式/模型/状态码/时间、渠道·调用方·客户端(UA 短名)、入出 Token·缓存命中·输出速度·耗时·花费,错误行红色高亮,悬停查看会话/请求头/IP/计价口径等完整明细
  - 底部操作:打开 Web 控制台 / 设置 / 退出
- **设置**:Hub 服务地址(默认 `http://127.0.0.1:9192`,支持远程部署)、**显示位置(菜单栏项 / 悬浮卡片各可开关)与两套独立指标勾选**、**小组件显示哪些渠道的余额(多选,只有勾选的才显示)**、登录自启(SMAppService)、峰谷切换通知(本地通知,提醒转入高峰/空闲,同一时刻同方向的多个模型合并为一条,默认关闭)
- **桌面小组件**:Small / Medium / Large 三种尺寸(170×170、358×170、358×358),分别做「今日速览」「今日统计」「完整读数」(读数条 + 24h 柱列 + 模型构成条 + 渠道余额);另有独立的 **OpenCode Go 额度**小组件(三窗口进度 + 剩余美元 + 可调用次数/token,详见下文);余额只展示设置里勾选的渠道(未配置 = 默认全部),按渠道 id 排序、各尺寸按空间取前几个:Small 右下角一栏取第一个(有余额时替代「缓存命中」,零高度成本)、Medium 右栏最多 3 行「状态点 + 渠道名 + 原币种金额」(再多加一行「还有 N 个勾选渠道未显示」)、Large 每行 2 个最多 2 行(溢出并进标签「余额+N」);口径与面板同一套(计费币种/汇率、万/亿 单位),主 App 数据变化时主动触发刷新;配置了时段价时各档都会多出一行峰谷状态(时段 + 单价 + 倒计时),时间线在切换时刻预置条目,到点自动翻转状态

## Codex 模型配置

Web 控制台「系统 → Codex 模型」负责策展，菜单栏「设置 → Codex 模型配置」负责把选择安全写入本机 Codex：

- Web 选择默认 XTokenHub API Key 与默认模型，并保存 AnySearch Key；Key 只写不读，页面仅显示末四位。
- 已保存的默认模型同时作为研究 Agent 的模型。Agent 通过 XTokenHub 自己的协议转换和渠道路由调用模型；研究先读取当前渠道的官方模型目录与官网文档，再用 AnySearch 搜索/正文提取补充，最多 8 次工具调用、5 分钟超时。没有任何成功来源时任务会失败，不会覆盖成空档案；结果保留实际访问来源，不能确认的字段留空，冲突必须由管理员审核。
- 官方目录返回的上下文窗口和最大输出 Token 都会进入档案并在 Web 审核；最大输出 Token 仅作模型信息记录，因为当前 Codex 官方没有对应的 `config.toml` 配置项。
- 菜单栏首次使用时通过系统文件选择器授权 `~/.codex`，之后“应用 Web 默认配置”是一键操作。除默认 `model`/`model_provider`、已审核固定白名单参数及 `xtokenhub-*` provider 表外，还会把所有已审核且可调用的 XTokenHub 模型合并进 `model_catalog_json`（缺少路径时创建 `model-catalog.local.json`），让它们在 Codex 模型选择器中可见；已有非受管模型条目保持不变。配置和目录写入前都会备份，外部改动受管区域会要求确认。
- API Key 进入 macOS 钥匙串。Codex provider 使用 `[model_providers.<id>.auth]` 命令式认证调用 `/usr/bin/security` 读取钥匙串，TOML 中不保存明文 Key。
- “本机三方供应商”可保存名称、Base URL、Bearer Key 和模型；模型资料研究只上传公开的供应商名、模型 ID 与可选官方文档地址，不上传 Base URL 或 Key。v1 仅支持 OpenAI Responses API 兼容服务，不支持非同源 Chat Completions 或自定义认证头。
- 菜单栏保存首次接管前的顶层选择并可恢复。应用后请在 Codex 新建会话；若客户端仍显示旧模型，请重启 Codex。

## 悬浮窗(适配刘海屏)

刘海屏 MacBook 的菜单栏被摄像头区域切成两段,右侧可用宽度很短,指标一多就会被系统静默裁掉。悬浮窗把指标分流到桌面上:

- 两种形态,共用同一套浮窗指标与窗口位置(设置 → 显示位置 → 浮窗样式,或在浮窗右键菜单里快速切换):
  - **统计卡**(默认):两列迷你统计卡,固定宽度 252pt(外留 6pt 透明边);勾选几个指标就长高几行,空选择显示占位提示
  - **紧凑条**:约 30pt 高,只露两个核心读数(`● 3214.45万 │ $1.234 峰`),优先级为 Token、花费、请求、速度、缓存;峰谷与活跃流以微标显示,悬停可看全部已选指标
- 菜单栏与浮窗是**两套独立勾选**(设置 → 显示指标);`.icon` 固定显示在卡片/紧凑条左侧作为连接状态
- 默认位置在屏幕可见区右上角、菜单栏下方(用 `visibleFrame` 定位,天然避开刘海);拖动后通过 `NSWindow Frame` 记忆,换显示器时自动夹取回屏幕内
- 窗口层级 `.floating` + `.canJoinAllSpaces` / `.fullScreenAuxiliary`:浮在普通窗口上方,所有桌面与全屏空间可见;`.nonactivatingPanel` 保证点击不激活宿主 App
- 菜单栏项通过 `MenuBarExtra(isInserted:)` 可完全隐藏。隐藏后单击浮窗或右键菜单提供「打开完整面板 / 切换样式 / 设置… / 恢复浮窗默认位置 / 隐藏悬浮窗」;完整面板是自绘 `NSPanel`(popover 材质)承载与菜单栏下拉相同的 `MenuBarContentView`,优先展开在浮窗**左侧**、顶边对齐(浮窗始终完整可见);**单击浮窗任意位置可打开/收起完整面板**,Esc 同样可收起
- 「菜单栏项 + 悬浮窗」至少保留一个:关掉最后一个时自动打开另一个,避免两个入口都没了
- 峰谷状态用 `TimelineView` 每 30s 重算,不用等数据刷新

## 峰谷时段价

数据来自后端价格表里**手工配置**的行(`GET /api/v1/settings/prices?peak_only=1`);公开价格表同步的行没有币种与时段信息,不会出现在这两个模块里。

- 规则形态 `<星期>;<时段>`,如 `1-5;09:00-12:00,14:00-18:00`(工作日 9-12、14-18 为高峰),**按北京时间**判定,窗口为 `[start, end)` 且不跨零点(空闲时段以「列出高峰窗口」表达)
- 判定逻辑在 `Shared/PeakWindow.swift` 中镜像后端 `internal/model/peak_window.go` 的语义,主 App 与小组件共用;单测与原 Go 用例逐条对齐
- 空闲单价缺省(为 0)时回退高峰单价,缓存单价缺省时回退本时段生效的输入单价 —— 与后端计费口径一致
- 通知由常驻的主 App 调度(`UNUserNotificationCenter`,每次价目刷新后整批重排未来 2 次切换);同一时刻切入同一时段的多个模型(如官方与 Go 计划同规则价目)合并为一条通知,不重复打扰;Widget 无法代发(ad-hoc 签名下没有 App Groups)
- 连接保活:文本心跳 25s、65s 静默判死、指数退避自动重连(1s→30s),重连后自动全量补拉

## 环境要求

- macOS 26+(Liquid Glass 为 macOS 26 原生 API,无旧系统兼容分支)
- Apple Silicon(只出 arm64 构建;macOS 26 起 Intel Mac 已退役)
- Xcode 26+
- [XcodeGen](https://github.com/yonaskolb/XcodeGen)(`brew install xcodegen`)

## 构建与运行

```bash
brew install xcodegen     # 首次
make run                  # 生成工程 → 编译 → 启动
make test                 # 单元测试
make gen                  # 仅重新生成 .xcodeproj(修改 project.yml 后)
make icon                 # 重新生成 AppIcon(1024 master + 多尺寸派生)
make package              # 制作 DMG 安装包(Release 构建,输出 XTokenHubMenuBar-<project.yml 版本>.dmg;别名 make dmg)
```

安装:打开 DMG,把 XTokenHubMenuBar.app 拖入 Applications 即可(应用为 ad-hoc 签名;拷入 /Applications 后才能正常注册「登录时自动启动」)。图标由 `Tools/make_icon.swift` 程序化绘制(蓝青渐变玻璃底 + 上升折线),改配色/形状后重跑 `make icon && make package`。

应用为纯菜单栏应用(`LSUIElement`),启动后出现在系统菜单栏右上角。点击图标展开面板;设置面板中可修改 Hub 地址,修改后自动重连。

> 「登录时自动启动」需要先将 `XTokenHubMenuBar.app` 拷入 `/Applications`(系统限制)。

## 桌面小组件

小组件由独立的 Widget Extension 提供,随主 App 一起打包(`XTokenHubMenuBar.app/Contents/PlugIns/XTokenHubWidget.appex`),包含两个:

- **XTokenHub 概览**(Small / Medium / Large):今日 Token 与花费主读数、24 小时柱列、模型构成条、勾选渠道的余额;
- **OpenCode Go 额度**(Small / Medium / Large):5 小时 / 周 / 月三窗口的剩余百分比与重置时间、本月剩余美元、按本网关近 7 天调用画像估算的可调用次数与 token;自动选择第一个查询成功的 Go 渠道,无需配置。

两套小组件共用一套视觉语言:平面色块、发丝分隔线、等宽数字;颜色按**量的语义**分配(流量蓝 / 缓存青 / 花费琥珀 / 耗时紫 / 错误红),低额度与错误时才出现告警色;不使用渐变、不使用卡片堆叠。

添加方式:把 App 拷入 `/Applications` 并启动一次,然后在桌面右键 →「编辑小组件」→ 搜索 XTokenHub,选择对应小组件、按尺寸拖出即可。两个小组件都只有一个设置项「备选服务地址」,留空表示跟随主 App 当前的数据来源。

**余额显示哪些渠道,在主 App 的设置里多选**(设置 → 小组件 · 余额渠道):**只有勾选的渠道才会显示在小组件上**,没勾的一律不显示 —— 勾选集合由主 App 经桥接载荷下发并落小组件本地缓存,主 App 未运行时直连取数沿用上一次的勾选。默认(未配置)= 全部显示(含以后新增的渠道),「清空」= 完全不显示余额。各尺寸按空间取前几个(按渠道 id 排序):Small 右下角一栏取第一个(标签为渠道名)、Medium 右栏最多 3 行(再多加一行「还有 N 个勾选渠道未显示」)、Large 每行 2 个最多 2 行(溢出并进标签「余额+N」);勾选了但查不到余额的渠道显示 `—`,排在有余额的之后,勾选集合里在当前数据来源不存在的渠道直接略过。

两条预算是这条链路的约束,都写进了 `Tests/Widget/WidgetLayoutTests`:

- **垂直**:Small 138pt 里带峰谷只剩 2pt 余量 —— 余额与「缓存命中」同构共用右下角那一栏(`balanceKeepsSmallHeight` 断言两者等高),没有可显示的余额时回到缓存命中;Large 的趋势柱列 `minHeight` 降到 36,勾选渠道多到占两行时由它让出高度
- **水平**:326pt 单行只放得下 2 个长名渠道(3 个理想宽 409pt,第三个会被挤到几个像素、等于看不见 —— macOS 上横向溢出同样是静默裁掉),所以 Large 换行显示;`balanceRowFitsSingleLineBudget` 同时断言「2 个装得下」和反例「3 个必然超预算」,防止断言空转

数据来自主 App 在 `127.0.0.1:9193` 暴露的只读端点 `/snapshot`(只监听回环地址、只响应 GET;LAN 地址访问不通):

- **主 App 未运行时**概览数据拿不到,此时可在小组件设置里填服务地址(如 `http://192.168.1.110:9192`)直连;直连模式也会请求 `/api/v1/channels/balances`,所以 Go 额度小组件不依赖主 App 也能取数,失败时退回上一次的本地缓存
- 没有用 App Groups 共享数据:那是受限 entitlement,需要 provisioning profile;本项目 ad-hoc 签名(无开发者账号),加上会直接构建失败。改走回环 HTTP 后,小组件只需要网络权限,主 App 多一条 `network.server`
- 刷新由主 App 在每次数据落地后调用 `WidgetCenter.reloadTimelines` 主动触发;另有 15 分钟的时间线兜底(系统对小组件刷新有节流)

## 数据来源(与 XTokenHub 对应)

| 用途 | 端点 |
|---|---|
| 今日汇总/缓存命中/耗时 | `GET /api/v1/stats/summary?hours=24&since=<当日零点>` |
| 迷你趋势图 | `GET /api/v1/stats/trend?hours=1&bucket=minute` |
| 模型 TOP | `GET /api/v1/stats/by-model?since=<当日零点>` |
| 累计 Token | `GET /api/v1/stats/lifetime` |
| 实时流首屏 | `GET /api/v1/logs?page=1&per_page=30` |
| 接入渠道 | `GET /api/v1/channels?page=1&per_page=200`(不消费 `api_key`) |
| 渠道余额 | `GET /api/v1/channels/balances`(按 BaseURL 推断厂家,服务端 5 分钟 TTL) |
| 花费预测 | `GET /api/v1/stats/cost/forecast?period=today\|month` |
| 计费设置 | `GET /api/v1/settings/billing`(展示币种/汇率/月预算) |
| 实时推送 | `WS /api/v1/ws`(`request.started/completed`、`stats.updated`、`stats.throughput`、`channel.balance_updated`、`channel.status_changed/probe_result`) |

## 代码结构

```
App/
├── XTokenHubMenuBarApp.swift   # 入口:MenuBarExtra(isInserted:) + Settings 场景 + 浮窗控制器
├── Core/
│   ├── Models/                 # 与 Go 端 json 标签对齐的 Codable + WS 事件解码
│   ├── Networking/
│   │   ├── APIClient.swift     # async/await REST 客户端(信封解包)
│   │   ├── HubSocket.swift     # WebSocket:心跳/判死/退避重连
│   │   └── WidgetBridgeServer.swift  # 127.0.0.1:9193 只读 /snapshot,给小组件供数
│   └── Store/
│       ├── HubStore.swift      # @Observable 主线程状态机(REST + WS 事件汇聚)
│       └── AppSettings.swift   # UserDefaults 持久化设置(含两套指标与入口守卫)
├── Views/
│   ├── SurfaceMetrics.swift    # 菜单栏/浮窗共用的指标快照与纯格式化
│   ├── FloatingMetricsView.swift     # 悬浮窗入口/统计卡 + 拖拽手柄 + 右键菜单
│   ├── FloatingBarContent.swift      # 紧凑摘要条(状态点 + 两级读数 + 微标)
│   ├── FloatingPanelController.swift # NSPanel 置顶/拖拽/位置记忆 + 完整面板窗口
│   └── Components/             # 液态玻璃分区、统计网格、图表、实时请求行
└── Utilities/                  # TokenFormatter / MoneyFormatter / HubDate / HubURL / AppSettingsWindow
Shared/                         # App 与 Widget 共用:桥接载荷契约 + 取数(桥 → 直连 → 缓存)
Widget/                         # Widget Extension:入口 / 配置 Intent / Provider / 三种尺寸视图
Tests/                          # Swift Testing 单元测试(模型解码/格式化/URL/浮窗排版)
Tools/make_icon.swift           # 重新生成占位 AppIcon
```

## 技术要点

- **数字单位与 Web 前端完全一致**:token 数与速度均采用 `compactCN` 规则(≥1亿 → `X亿`、≥1万 → `X万`,≤2 位小数去尾零),只显示数字与单位、不带 "tok" 后缀;耗时用 `duration()` 规则 —— 见 `frontend/src/utils/format.ts`
- **Liquid Glass**:`GlassEffectContainer` 聚合相邻卡片、`.glassEffect(.regular)` 卡片材质、`.glassEffect(.regular.interactive())` 磁贴、`.buttonStyle(.glass)` 操作按钮;深浅色自动适配
- **实时流配对逻辑**与前端 Dashboard 一致:`isPending = id == 0 && req_id > 0`,completed 事件按 `req_id` 查找原位替换
- Swift 6 严格并发:全部可变状态 `@MainActor` 收敛,`@Observable` 驱动 UI
- 零第三方依赖:Charts、URLSessionWebSocketTask 均为系统能力
