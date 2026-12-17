import Foundation
import Observation
import WidgetKit

/// 面板核心状态:REST 拉取 + WS 实时事件,全部在主线程。
@MainActor
@Observable
final class HubStore {
    enum ConnectionState: Equatable {
        case connecting
        case connected
        case disconnected(String)

        var isOnline: Bool { self == .connected }
    }

    /// 趋势图时间范围(与 Web 仪表盘切换档位一致)。
    enum TrendRange: String, CaseIterable, Identifiable {
        case live
        case day
        case week
        case month

        var id: String { rawValue }

        var label: String {
            switch self {
            case .live: "实时"
            case .day: "24h"
            case .week: "7天"
            case .month: "30天"
            }
        }
    }

    // MARK: 观察状态

    private(set) var connection: ConnectionState = .connecting
    private(set) var summary: Summary?
    private(set) var lifetime: Lifetime?
    private(set) var trend: [TrendPoint] = []
    private(set) var trendRange: TrendRange = .live
    private(set) var modelTop: [GroupStat] = []
    private(set) var callersTop: [GroupStat] = []
    /// 接入渠道(用于展示启停状态与余额)。
    private(set) var channels: [Channel] = []
    /// 渠道余额,按 channel_id 索引;WS 推送直接合并。
    private(set) var balances: [Int64: ChannelBalance] = [:]
    /// 配置了峰谷时段价的价目行(为空时弹出层/小组件/通知都不出现峰谷模块)。
    private(set) var peakPrices: [ModelPrice] = []
    /// 节假日年历(`!H` / `W` 记号的判定依据):挂载/刷新时拉取本年(年底附近含明年)并缓存。
    private(set) var holidayCalendar = HolidayCalendar()
    /// 今日花费与预测(随快速刷新走)。
    private(set) var costToday: CostForecast?
    /// 本月花费与预测(随慢速刷新走)。
    private(set) var costMonth: CostForecast?
    /// 计费展示设置(币种/汇率/月预算),金额格式化依赖它。
    private(set) var billing: BillingSettings?
    /// 实时请求流:WS started/completed 增量维护,首屏由 /logs 填充。
    private(set) var recentRequests: [RequestLog] = []
    private(set) var tokensPerSec: Double = 0
    private(set) var activeStreams = 0
    private(set) var lastErrorMessage: String?

    var todayTokens: Int64 { summary?.totalTokens ?? 0 }
    var lifetimeTokens: Int64 { lifetime?.totalTokens ?? 0 }

    /// 查询出余额/额度的渠道(菜单栏渠道卡只显示这些,失败/不支持的不占位)。
    /// 保持 `channels` 原有顺序。
    var queryableChannels: [Channel] {
        channels.filter { balances[$0.id]?.hasQueryResult == true }
    }

    // MARK: 内部

    private var api: APIClient?
    private var socket: HubSocket?
    private var settings: AppSettings?
    private var activeBase: URL?
    /// 数据来源代际:切来源时 +1,在途请求返回后据此丢弃旧来源的结果(避免串台)。
    private var apiGeneration = 0
    private var started = false
    private var rebuildTask: Task<Void, Never>?
    private var statsRefreshTask: Task<Void, Never>?
    private var channelsRefreshTask: Task<Void, Never>?
    private var periodicTask: Task<Void, Never>?
    /// 峰谷切换通知调度器(开关开启时随价目刷新重排)。
    private let peakNotifier = PeakNotifier()
    /// 价目低频重拉的轮询计数(每 10 分钟一次)。
    private var peakTick = 0
    /// 年历上次拉取时刻(年历一年一变,轮询里最多一天重拉一次)。
    private var lastHolidayFetch: Date?
    /// 把当前数据交给 Widget 的本机回环端点。
    private let widgetBridge = WidgetBridgeServer()
    private let maxLiveRows = 50

    func start(with settings: AppSettings) {
        guard !started else { return }
        started = true
        self.settings = settings
        settings.onChange = { [weak self] in self?.scheduleRebuild() }
        // 小组件余额渠道在设置页切换:立即重推桥接载荷,小组件无需等下一次轮询
        settings.onWidgetBalanceChange = { [weak self] _ in self?.syncWidgetData() }
        // 年历先用本地缓存兜底注入(离线启动也能判对),挂载后再拉新的一份。
        if let cached = loadHolidayCache() {
            holidayCalendar = cached
            HolidaySourceStore.shared.install(cached)
        }
        widgetBridge.start()
        rebuildIfNeeded()
        periodicTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                guard let self, case .connected = self.connection else { continue }
                // 让趋势窗口随时间滑动(无流量时 WS 不产生 stats.updated);慢速数据同步刷新
                await self.refreshQuick()
                await self.fetchCallers()
                // 余额服务端有 5 分钟 TTL,轮询基本命中缓存
                await self.fetchBalances()
                // 价目变更不频繁,10 分钟重拉一次足以覆盖设置页的编辑;年历同批检查(内部一天限一次)
                self.peakTick += 1
                if self.peakTick >= 10 {
                    self.peakTick = 0
                    await self.fetchHolidaysIfNeeded()
                    await self.fetchPeakPrices()
                }
            }
        }
    }

    /// 手动刷新(设置页"立即刷新"按钮)。
    func refreshNow() async {
        await refreshAll()
    }

    /// 切换趋势范围并立即拉取对应数据。
    func setTrendRange(_ range: TrendRange) {
        guard range != trendRange else { return }
        trendRange = range
        trend = []
        Task { await fetchTrend() }
    }

    /// 设置变更防抖:连续输入地址时避免逐字符重连;停顿后真正执行重建。
    private func scheduleRebuild() {
        rebuildTask?.cancel()
        rebuildTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(300))
            guard let self, !Task.isCancelled else { return }
            self.rebuildIfNeeded()
        }
    }

    /// 设置变更:仅当服务地址变化时才重建 API 客户端并重连。
    private func rebuildIfNeeded() {
        guard let settings else { return }
        let base = HubURL.httpBase(settings.selectedSource.urlString)
        guard base != activeBase else { return }
        activeBase = base
        api = APIClient(baseURL: base)
        apiGeneration += 1

        // 切换来源:清空上一个服务的统计数据,避免串台
        summary = nil
        lifetime = nil
        trend = []
        modelTop = []
        callersTop = []
        recentRequests = []
        channels = []
        balances = [:]
        costToday = nil
        costMonth = nil
        billing = nil
        peakPrices = []

        // 数据来源切换：让 Widget 重新取数
        WidgetDataProvider.reloadWidgets()

        socket?.disconnect()
        let generation = apiGeneration
        let sock = HubSocket(url: HubURL.wsBase(base))
        // 旧 socket 在切换后可能还有排队的事件/连接回调,按代际丢弃。
        sock.onEvent = { [weak self] event in
            guard let self, generation == self.apiGeneration else { return }
            self.handleEvent(event)
        }
        sock.onConnected = { [weak self] in
            guard let self, generation == self.apiGeneration else { return }
            self.connection = .connected
            self.lastErrorMessage = nil
            Task { await self.refreshAll() }
        }
        socket = sock

        connection = .connecting
        tokensPerSec = 0
        activeStreams = 0
        sock.connect()
        Task { await refreshAll() }
    }

    // MARK: - WS 事件

    private func handleEvent(_ event: HubEvent) {
        switch event {
        case .throughput(let perSec, let streams):
            tokensPerSec = perSec
            activeStreams = streams
        case .requestStarted(let log):
            upsert(log)
        case .requestCompleted(let log):
            upsert(log)
        case .statsUpdated:
            scheduleStatsRefresh()
        case .channelBalanceUpdated(let payload):
            mergeBalance(payload)
        case .channelUpdated:
            scheduleChannelsRefresh()
        case .ignored:
            break
        }
    }

    /// started 行插入顶部,completed 行按 req_id 原位替换(与前端 Dashboard 逻辑一致)。
    private func upsert(_ log: RequestLog) {
        if log.reqID > 0, let idx = recentRequests.firstIndex(where: { $0.reqID == log.reqID }) {
            recentRequests[idx] = log
        } else {
            recentRequests.insert(log, at: 0)
        }
        if recentRequests.count > maxLiveRows {
            recentRequests.removeLast(recentRequests.count - maxLiveRows)
        }
    }

    /// stats.updated 节流 1s,避免请求风暴时高频拉取。
    private func scheduleStatsRefresh() {
        guard statsRefreshTask == nil else { return }
        statsRefreshTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(1))
            guard let self, !Task.isCancelled else { return }
            self.statsRefreshTask = nil
            await self.refreshQuick()
        }
    }

    /// 渠道启停/探测变化:防抖 1s 后重拉渠道列表(配置型数据,变化不频繁)。
    private func scheduleChannelsRefresh() {
        guard channelsRefreshTask == nil else { return }
        channelsRefreshTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(1))
            guard let self, !Task.isCancelled else { return }
            self.channelsRefreshTask = nil
            await self.fetchChannels()
        }
    }

    /// WS 余额/额度推送:直接合并,避免为了一个渠道重拉整批。
    private func mergeBalance(_ payload: ChannelBalancePayload) {
        var entry = balances[payload.channelID] ?? ChannelBalance(
            channelID: payload.channelID,
            channelName: payload.channelName,
            provider: payload.balance?.provider ?? payload.usage?.plan ?? "opencode_go",
            supported: true,
            ok: true,
            balance: nil,
            usage: nil,
            estimate: nil,
            estimates: nil,
            error: nil,
            fetchedAt: nil
        )
        if let balance = payload.balance {
            entry.balance = balance
            entry.fetchedAt = balance.fetchedAt
        }
        if let usage = payload.usage {
            entry.usage = usage
            entry.fetchedAt = usage.fetchedAt
        }
        if let estimate = payload.estimate { entry.estimate = estimate }
        if let estimates = payload.estimates { entry.estimates = estimates }
        entry.ok = true
        entry.error = nil
        balances[payload.channelID] = entry
    }

    // MARK: - REST

    private func refreshQuick() async {
        guard let api else { return }
        let generation = apiGeneration
        let midnight = Calendar.current.startOfDay(for: Date())
        do {
            async let summaryTask = api.summary(since: midnight)
            async let modelTask = api.modelTop(since: midnight)
            let (s, m) = try await (summaryTask, modelTask)
            guard generation == apiGeneration else { return }
            summary = s
            modelTop = Array(m.prefix(5))
            lastErrorMessage = nil
        } catch {
            guard generation == apiGeneration else { return }
            lastErrorMessage = error.localizedDescription
        }
        // 花费是可选增强:接口缺失(旧后端)时不能拖垮核心汇总
        if let cost = try? await api.costForecast(period: "today") {
            guard generation == apiGeneration else { return }
            costToday = cost
        }
        await fetchTrend()

        // 同步数据到 Widget(来源已切的旧结果不推给小组件)
        guard generation == apiGeneration else { return }
        syncWidgetData()
    }

    /// 按当前选择的范围拉取趋势。
    private func fetchTrend() async {
        guard let api else { return }
        let generation = apiGeneration
        do {
            let points: [TrendPoint]
            switch trendRange {
            case .live: points = try await api.trend(hours: 1, bucket: "minute")
            case .day: points = try await api.trend(hours: 24, bucket: "hour")
            case .week: points = try await api.trend(days: 7)
            case .month: points = try await api.trend(days: 30)
            }
            guard generation == apiGeneration else { return }
            trend = points
        } catch {
            guard generation == apiGeneration else { return }
            lastErrorMessage = error.localizedDescription
        }
    }

    /// 调用方 TOP · 30 天(慢速数据)。
    private func fetchCallers() async {
        guard let api else { return }
        let generation = apiGeneration
        do {
            let top = Array(try await api.keyTop(hours: 720).prefix(5))
            guard generation == apiGeneration else { return }
            callersTop = top
        } catch {
            guard generation == apiGeneration else { return }
            lastErrorMessage = error.localizedDescription
        }
    }

    /// 渠道列表:失败静默(旧后端无此端点时面板显示空态,不打扰其余数据)。
    private func fetchChannels() async {
        guard let api else { return }
        let generation = apiGeneration
        if let list = try? await api.channels() {
            guard generation == apiGeneration else { return }
            channels = list
        }
    }

    /// 渠道余额:失败静默并保留上次已知值,不打扰主列表。
    private func fetchBalances() async {
        guard let api else { return }
        let generation = apiGeneration
        guard let list = try? await api.channelBalances() else { return }
        guard generation == apiGeneration else { return }
        balances = Dictionary(uniqueKeysWithValues: list.items.map { ($0.channelID, $0) })
    }

    /// 计费设置:决定金额展示币种与汇率,失败时回退 USD。
    private func fetchBilling() async {
        guard let api else { return }
        let generation = apiGeneration
        let value = try? await api.billing()
        guard generation == apiGeneration else { return }
        billing = value
    }

    /// 本月花费与预测(慢速数据,随重连/手动刷新走)。
    private func fetchCostMonth() async {
        guard let api else { return }
        let generation = apiGeneration
        let value = try? await api.costForecast(period: "month")
        guard generation == apiGeneration else { return }
        costMonth = value
    }

    /// 峰谷价目:只保留规则可解析的行;失败静默(旧后端无此数据,不拖垮核心统计)。
    private func fetchPeakPrices() async {
        guard let api else { return }
        let generation = apiGeneration
        guard let list = try? await api.peakPrices() else { return }
        guard generation == apiGeneration else { return }
        peakPrices = list.filter { $0.peakRule != nil }
        if settings?.peakNotifyEnabled == true {
            await peakNotifier.reschedule(peakPrices, calendar: holidayCalendar)
        }
    }

    /// 节假日年历(`!H` / `W` 记号的判定依据):拉取本年(年底附近含明年)并缓存。
    ///
    /// 逐年拉取、按年替换合并;某年拉取失败或为空(安排未公布)保留旧标注,
    /// 与后端「保留旧标注等下轮同步」同口径。成功后注入进程内年历(判定缺省值用)
    /// 并持久化到本地,离线重启也能判对。
    private func fetchHolidays() async {
        guard let api else { return }
        let generation = apiGeneration
        var merged = holidayCalendar
        var fetchedAny = false
        for year in HolidayCalendar.years(coveringHorizonDays: HolidayCalendar.horizonDays) {
            guard let items = try? await api.holidays(year: year), !items.isEmpty else { continue }
            // 按年替换:先剔除该年旧标注,再并入新标注,别把另一年的数据冲掉。
            let kept = merged.kinds.filter { !$0.key.hasPrefix("\(year)-") }
            merged = HolidayCalendar(kinds: kept).merging(HolidayCalendar(items: items))
            fetchedAny = true
        }
        guard fetchedAny, generation == apiGeneration else { return }
        holidayCalendar = merged
        HolidaySourceStore.shared.install(merged)
        saveHolidayCache(merged)
        lastHolidayFetch = Date()
        // 年历会改变切换点(假期不切峰、补班照常切):已开峰谷通知时按新年历重排。
        if settings?.peakNotifyEnabled == true {
            await peakNotifier.reschedule(peakPrices, calendar: holidayCalendar)
        }
    }

    /// 轮询用的年历检查:已有一份且 24 小时内拉过就不再拉(年历一年一变)。
    private func fetchHolidaysIfNeeded() async {
        if let last = lastHolidayFetch, Date().timeIntervalSince(last) < 86_400, !holidayCalendar.kinds.isEmpty {
            return
        }
        await fetchHolidays()
    }

    /// 年历本地缓存(日期 → 标注),供离线启动先用旧年历兜底。
    private func loadHolidayCache() -> HolidayCalendar? {
        guard let raw = UserDefaults.standard.dictionary(forKey: Self.holidayCacheKey) as? [String: String] else {
            return nil
        }
        let kinds = raw.compactMapValues { HolidayKind(rawValue: $0) }
        return kinds.isEmpty ? nil : HolidayCalendar(kinds: kinds)
    }

    private func saveHolidayCache(_ calendar: HolidayCalendar) {
        let raw = Dictionary(uniqueKeysWithValues: calendar.kinds.map { ($0.key, $0.value.rawValue) })
        UserDefaults.standard.set(raw, forKey: Self.holidayCacheKey)
    }

    private static let holidayCacheKey = "hubHolidayCalendar"

    /// 设置页「峰谷切换通知」开关翻转:开启时补授权并立即重排,关闭时撤销。
    func handlePeakNotifyChange(_ enabled: Bool) async {
        if enabled {
            settings?.peakNotifyError = await peakNotifier.requestAuthorizationIfNeeded()
            await peakNotifier.reschedule(peakPrices, calendar: holidayCalendar)
        } else {
            await peakNotifier.cancelAll()
        }
    }

    private func refreshAll() async {
        guard let api else { return }
        let generation = apiGeneration
        // 计费设置先行：花费的展示币种/汇率依赖它，也让随后的 Widget 同步带上正确币种
        await fetchBilling()
        // 年历先行：峰谷判定与切换点依赖它
        await fetchHolidays()
        await refreshQuick()
        do {
            async let lifetimeTask = api.lifetime()
            async let logsTask = api.logs(perPage: 30)
            let (lt, lg) = try await (lifetimeTask, logsTask)
            guard generation == apiGeneration else { return }
            lifetime = lt
            recentRequests = lg.items
        } catch {
            guard generation == apiGeneration else { return }
            lastErrorMessage = error.localizedDescription
        }
        await fetchCallers()
        await fetchChannels()
        await fetchCostMonth()
        await fetchBalances()
        await fetchPeakPrices()
        // 慢速数据（余额等）齐了再同步一次，避免 Widget 拿到残缺载荷
        guard generation == apiGeneration else { return }
        syncWidgetData()
    }

    // MARK: - Widget 刷新

    /// 把最新数据交给桥接服务，并通知系统重建 Widget 时间线。
    ///
    /// 每次快速刷新后调用。Widget 会先来这里取数（能拿到当前选中的数据来源），
    /// 拿不到时才退回到自己请求 XTokenHub 接口。
    private func syncWidgetData() {
        guard let settings else { return }

        widgetBridge.update(WidgetBridgePayload(
            baseURL: settings.selectedSource.urlString,
            sourceName: settings.selectedSource.name,
            summary: summary,
            costToday: costToday,
            modelTop: modelTop,
            channelBalances: Array(balances.values),
            balanceChannelIDs: settings.widgetBalanceChannels.map { Array($0).sorted() },
            peakPrices: peakPrices,
            // 节假日年历随载荷带给 Widget：离线也能判对 !H / W（未来 60 天的最小清单）。
            holidays: holidayCalendar.entries(withinDays: HolidayCalendar.horizonDays),
            billingCurrency: billing?.displayCurrency ?? "USD",
            billingRate: billing?.usdRate ?? 0,
            generatedAt: Date()
        ))

        WidgetDataProvider.reloadWidgets()
    }
}
