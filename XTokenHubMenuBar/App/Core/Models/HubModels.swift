import Foundation

// MARK: - 通用响应包装

/// 后端统一响应信封 {code, message, data},code == 0 表示成功。
struct Envelope<T: Decodable & Sendable>: Decodable, Sendable {
    let code: Int
    let message: String
    let data: T?
}

/// 分页响应 {items, total, page, per_page}。
struct PageData<T: Decodable & Sendable>: Decodable, Sendable {
    let items: [T]
    let total: Int
    let page: Int
    let perPage: Int

    enum CodingKeys: String, CodingKey {
        case items, total, page
        case perPage = "per_page"
    }
}

/// GET /api/v1/settings/holidays?year=YYYY 的 data 部分:某年标注 + 同步状态。
/// status 仅设置页展示,这里不建模(JSONDecoder 会忽略多余键)。
struct HolidayYear: Decodable, Sendable {
    let year: Int
    let items: [HolidayDateItem]
}

// MARK: - 统计接口模型(与 internal/repository/repository.go 的 json 标签对齐)

/// GET /api/v1/stats/summary — 时间窗内汇总。
struct Summary: Codable, Equatable, Sendable {
    var totalRequests: Int64
    var successRequests: Int64
    var errorRequests: Int64
    var promptTokens: Int64
    var completionTokens: Int64
    var totalTokens: Int64
    var cachedTokens: Int64
    /// 缓存命中率 0~1
    var cacheHitRate: Double
    var avgDurationMS: Double
    /// 原生透传占比 0~1
    var nativeRatio: Double

    enum CodingKeys: String, CodingKey {
        case totalRequests = "total_requests"
        case successRequests = "success_requests"
        case errorRequests = "error_requests"
        case promptTokens = "prompt_tokens"
        case completionTokens = "completion_tokens"
        case totalTokens = "total_tokens"
        case cachedTokens = "cached_tokens"
        case cacheHitRate = "cache_hit_rate"
        case avgDurationMS = "avg_duration_ms"
        case nativeRatio = "native_ratio"
    }
}

/// GET /api/v1/stats/trend — 趋势点;分桶查询时 ts 为桶起点 Unix 秒,按日查询只有 date。
struct TrendPoint: Codable, Equatable, Sendable, Identifiable {
    var date: String
    var ts: Int64
    var requests: Int64
    var totalTokens: Int64
    var errorRequests: Int64

    enum CodingKeys: String, CodingKey {
        case date, ts, requests
        case totalTokens = "total_tokens"
        case errorRequests = "error_requests"
    }

    init(date: String, ts: Int64, requests: Int64, totalTokens: Int64, errorRequests: Int64) {
        self.date = date
        self.ts = ts
        self.requests = requests
        self.totalTokens = totalTokens
        self.errorRequests = errorRequests
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        date = try c.decode(String.self, forKey: .date)
        // Go 端 ts 带 omitempty,按日查询时整键缺失
        ts = try c.decodeIfPresent(Int64.self, forKey: .ts) ?? 0
        requests = try c.decode(Int64.self, forKey: .requests)
        totalTokens = try c.decode(Int64.self, forKey: .totalTokens)
        errorRequests = try c.decode(Int64.self, forKey: .errorRequests)
    }

    var id: String { ts > 0 ? "t\(ts)" : date }

    /// 桶起点时间;按日数据退化为本地零点。
    var pointDate: Date {
        ts > 0 ? Date(timeIntervalSince1970: TimeInterval(ts)) : HubDate.parseDay(date)
    }
}

/// GET /api/v1/stats/by-model 等聚合端点共用。
struct GroupStat: Codable, Equatable, Sendable, Identifiable {
    var name: String
    var requests: Int64
    var totalTokens: Int64
    var cachedTokens: Int64
    var cacheRate: Double
    var avgMS: Double

    enum CodingKeys: String, CodingKey {
        case name, requests
        case totalTokens = "total_tokens"
        case cachedTokens = "cached_tokens"
        case cacheRate = "cache_rate"
        case avgMS = "avg_ms"
    }

    var id: String { name }
}

/// GET /api/v1/stats/lifetime — 全历史累计。
struct Lifetime: Decodable, Equatable, Sendable {
    var totalTokens: Int64
    var peakDayTokens: Int64
    var peakDay: String
    var maxDurationMS: Int64
    var currentStreak: Int
    var maxStreak: Int
    var activeDays: Int

    enum CodingKeys: String, CodingKey {
        case totalTokens = "total_tokens"
        case peakDayTokens = "peak_day_tokens"
        case peakDay = "peak_day"
        case maxDurationMS = "max_duration_ms"
        case currentStreak = "current_streak"
        case maxStreak = "max_streak"
        case activeDays = "active_days"
    }
}

// MARK: - 请求日志(与 internal/model/request_log.go 对齐)

/// GET /api/v1/logs 行数据,同时也是 WS request.started/completed 的载荷。
struct RequestLog: Decodable, Equatable, Identifiable, Sendable {
    /// 落库行主键;WS 实时推送的"进行中"行尚未落库,为 0。
    var logID: Int64
    /// 进程内请求序号,started/completed 事件据此配对。
    var reqID: Int64
    var createdAt: String
    var protocolName: String
    var forwardMode: String
    var channelID: Int64
    var channelName: String
    var keyID: Int64
    var keyName: String
    var model: String
    var stream: Bool
    var promptTokens: Int64
    var completionTokens: Int64
    var totalTokens: Int64
    var cachedTokens: Int64
    var cacheWriteTokens: Int64
    var cacheHitRate: Double
    /// 本请求费用(USD),进行中行为 0;旧后端缺键时为 nil。
    var costUSD: Double?
    /// 计价所用上游 usage 口径(openai | anthropic)。
    var usageStyle: String?
    /// 计价命中的时段(peak | off_peak);模型未配置时段价时为空。
    var pricePeriod: String?
    var durationMS: Int64
    var upstreamStatus: Int
    var clientIP: String
    var userAgent: String
    var sessionID: String
    var requestHeaders: String
    var error: String

    enum CodingKeys: String, CodingKey {
        case logID = "id"
        case reqID = "req_id"
        case createdAt = "created_at"
        case protocolName = "protocol"
        case forwardMode = "forward_mode"
        case channelID = "channel_id"
        case channelName = "channel_name"
        case keyID = "key_id"
        case keyName = "key_name"
        case model, stream
        case promptTokens = "prompt_tokens"
        case completionTokens = "completion_tokens"
        case totalTokens = "total_tokens"
        case cachedTokens = "cached_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case cacheHitRate = "cache_hit_rate"
        case costUSD = "cost_usd"
        case usageStyle = "usage_style"
        case pricePeriod = "price_period"
        case durationMS = "duration_ms"
        case upstreamStatus = "upstream_status"
        case clientIP = "client_ip"
        case userAgent = "user_agent"
        case sessionID = "session_id"
        case requestHeaders = "request_headers"
        case error
    }

    /// 是否仍在进行中(WS 推送、未落库)。
    var isPending: Bool { logID == 0 && reqID > 0 }
    var isError: Bool { !error.isEmpty || (upstreamStatus >= 400) }
    var loggedAt: Date? { HubDate.parseRFC3339(createdAt) }

    /// 实时行按 req_id 配对原位替换,落库行按 id 区分。
    var id: String {
        reqID > 0 ? "req-\(reqID)" : "log-\(logID)-\(createdAt)"
    }
}

// MARK: - 渠道(与 internal/model/channel.go 对齐)

/// GET /api/v1/channels 行数据。
///
/// 后端会返回明文 api_key,这里刻意不声明该字段(JSONDecoder 忽略未知键),
/// 避免密钥进入内存或日志。
struct Channel: Decodable, Equatable, Identifiable, Sendable {
    var id: Int64
    var name: String
    var provider: String
    var baseURL: String
    /// 1 = 启用,0 = 停用。
    var status: Int
    var priority: Int
    var remark: String

    enum CodingKeys: String, CodingKey {
        case id, name, provider, status, priority, remark
        case baseURL = "base_url"
    }

    var isEnabled: Bool { status == 1 }
}

/// 上游账户余额快照(GET /api/v1/channels/balances 内嵌)。
struct BalanceInfo: Codable, Equatable, Sendable {
    var provider: String
    var isAvailable: Bool
    var currency: String
    var total: Double
    /// 赠金。
    var granted: Double
    /// 充值。
    var toppedUp: Double
    var fetchedAt: String

    enum CodingKeys: String, CodingKey {
        case provider, currency, total, granted
        case isAvailable = "is_available"
        case toppedUp = "topped_up"
        case fetchedAt = "fetched_at"
    }
}

/// OpenCode Go 单个用量窗口(percent 相对该窗口自身额度)。
struct QuotaMeter: Codable, Equatable, Sendable {
    var status: String
    var percent: Double
    var resetsAt: String

    enum CodingKeys: String, CodingKey {
        case status, percent
        case resetsAt = "resets_at"
    }

    /// 剩余百分比。
    var remaining: Double { max(0, min(100, 100 - percent)) }
}

/// Go 目录模型(价格单位 USD / 百万 token)。
struct QuotaModel: Codable, Equatable, Sendable {
    var id: String
    var name: String
    var context: Int64
    var inputPerMillion: Double
    var outputPerMillion: Double
    var cacheReadPerMillion: Double
    var monthlyUSD: [String: Double]?

    enum CodingKeys: String, CodingKey {
        case id, name, context
        case inputPerMillion = "input_per_million"
        case outputPerMillion = "output_per_million"
        case cacheReadPerMillion = "cache_read_per_million"
        case monthlyUSD = "monthly_usd"
    }
}

/// 渠道额度快照(provider == "opencode_go")。
struct QuotaInfo: Codable, Equatable, Sendable {
    var plan: String
    var rolling: QuotaMeter
    var weekly: QuotaMeter
    var monthly: QuotaMeter
    var models: [QuotaModel]
    var fetchedAt: String
    var catalogAt: String?
    var catalogError: String?

    enum CodingKeys: String, CodingKey {
        case plan, rolling, weekly, monthly, models
        case fetchedAt = "fetched_at"
        case catalogAt = "catalog_at"
        case catalogError = "catalog_error"
    }
}

/// 额度换算结果:Remaining* 是本月总量,Window* 是当前限流窗口可用量。
struct QuotaEstimate: Codable, Equatable, Sendable {
    var model: String
    var plan: String
    var remainingUSD: Double
    var remainingPercent: Double
    var bindingWindow: String
    var limited: Bool
    var remainingCalls: Int64
    var remainingTokens: Int64
    var windowUSD: Double
    var windowCalls: Int64
    var windowTokens: Int64
    var avgTokensPerCall: Int64
    var avgCostPerCall: Double
    var requestsPerDay: Double
    var remainingDays: Double
    var samples: Int64
    var basis: String
    var confidence: String
    var note: String?

    enum CodingKeys: String, CodingKey {
        case model, plan, limited, samples, basis, confidence, note
        case remainingUSD = "remaining_usd"
        case remainingPercent = "remaining_percent"
        case bindingWindow = "binding_window"
        case remainingCalls = "remaining_calls"
        case remainingTokens = "remaining_tokens"
        case windowUSD = "window_usd"
        case windowCalls = "window_calls"
        case windowTokens = "window_tokens"
        case avgTokensPerCall = "avg_tokens_per_call"
        case avgCostPerCall = "avg_cost_per_call"
        case requestsPerDay = "requests_per_day"
        case remainingDays = "remaining_days"
    }
}

/// 单渠道余额/额度查询结果;supported == false 表示该 BaseURL 无对应接口。
struct ChannelBalance: Codable, Equatable, Identifiable, Sendable {
    var channelID: Int64
    var channelName: String
    var provider: String
    var supported: Bool
    var ok: Bool
    var balance: BalanceInfo?
    var usage: QuotaInfo? = nil
    var estimate: QuotaEstimate? = nil
    var estimates: [QuotaEstimate]? = nil
    var error: String?
    var fetchedAt: String?

    enum CodingKeys: String, CodingKey {
        case provider, supported, ok, balance, usage, estimate, estimates, error
        case channelID = "channel_id"
        case channelName = "channel_name"
        case fetchedAt = "fetched_at"
    }

    var id: Int64 { channelID }

    /// 是否有可展示的余额或额度。
    var hasQuota: Bool { usage != nil }

    /// 是否真正查到了可展示的结果(查询成功且有余额或额度)。
    /// 菜单栏渠道卡只展示这些,「查询失败」/不支持的渠道不再占位。
    var hasQueryResult: Bool {
        ok && (balance != nil || usage != nil)
    }
}

/// GET /api/v1/channels/balances 响应体。
struct ChannelBalanceList: Decodable, Equatable, Sendable {
    var items: [ChannelBalance]
}

// MARK: - 花费(与 internal/service/forecast.go 对齐)

/// GET /api/v1/stats/cost/forecast 花费预测。
struct CostForecast: Codable, Equatable, Sendable {
    /// today | month。
    var period: String
    var spentUSD: Double
    /// nil 表示样本不足,不给出预测(见 reason)。
    var projectedUSD: Double?
    var burnPerHourUSD: Double
    /// 近 7 个完整日的日均花费。
    var dailyAvgUSD: Double
    /// run_rate(近 7 日日均) | linear(本周期线性外推)。
    var basis: String
    /// low | medium | high。
    var confidence: String
    var reason: String?
    /// 月度预算(0 = 未设)。
    var budgetUSD: Double
    var projectedExceededDate: String?

    enum CodingKeys: String, CodingKey {
        case period, basis, confidence, reason
        case spentUSD = "spent_usd"
        case projectedUSD = "projected_usd"
        case burnPerHourUSD = "burn_per_hour_usd"
        case dailyAvgUSD = "daily_avg_usd"
        case budgetUSD = "budget_usd"
        case projectedExceededDate = "projected_exceeded_date"
    }
}

/// 计费展示设置(GET /api/v1/settings/billing)。
struct BillingSettings: Decodable, Equatable, Sendable {
    /// USD | CNY。
    var displayCurrency: String
    /// USD -> CNY 汇率,仅在展示币种为 CNY 时生效。
    var usdRate: Double
    var monthlyBudgetUSD: Double

    enum CodingKeys: String, CodingKey {
        case displayCurrency = "display_currency"
        case usdRate = "usd_cny_rate"
        case monthlyBudgetUSD = "monthly_budget_usd"
    }
}

// MARK: - WS 载荷

/// stats.throughput 事件载荷(2Hz 推送)。
struct ThroughputPayload: Codable, Equatable, Sendable {
    var tokensPerSec: Double
    var activeStreams: Int

    enum CodingKeys: String, CodingKey {
        case tokensPerSec = "tokens_per_sec"
        case activeStreams = "active_streams"
    }
}

/// channel.balance_updated 事件载荷:后端拉取成功后推送,面板直接合并。
/// 余额与额度至少有一个(Go 渠道只有 usage/estimate)。
struct ChannelBalancePayload: Decodable, Equatable, Sendable {
    var channelID: Int64
    var channelName: String
    var balance: BalanceInfo?
    var usage: QuotaInfo?
    var estimate: QuotaEstimate?
    var estimates: [QuotaEstimate]?

    enum CodingKeys: String, CodingKey {
        case balance, usage, estimate, estimates
        case channelID = "channel_id"
        case channelName = "channel_name"
    }
}

// MARK: - 价目(与 internal/model/model_price.go 对齐)

/// GET /api/v1/settings/prices?peak_only=1 行数据(峰谷模块用)。
///
/// 只声明峰谷展示所需字段,其余键(长上下文 Above 分档等)自动忽略。
/// 费率为该行币种下的单 token 金额,与公开价格表口径一致;展示时乘回每百万。
struct ModelPrice: Codable, Equatable, Identifiable, Sendable {
    var id: Int64
    var model: String
    /// USD | CNY(空/未知按 USD 处理,与后端 CurrencyOrDefault 一致)。
    var currency: String
    var inputCostPerToken: Double
    var outputCostPerToken: Double
    var cacheReadCostPerToken: Double
    var cacheWriteCostPerToken: Double
    /// 高峰时段规则原文(空 = 未配置;解析失败按未配置处理)。
    var peakWindow: String
    var offPeakInputCostPerToken: Double
    var offPeakOutputCostPerToken: Double
    var offPeakCacheReadCostPerToken: Double
    var offPeakCacheWriteCostPerToken: Double

    enum CodingKeys: String, CodingKey {
        case id, model, currency
        case inputCostPerToken = "input_cost_per_token"
        case outputCostPerToken = "output_cost_per_token"
        case cacheReadCostPerToken = "cache_read_cost_per_token"
        case cacheWriteCostPerToken = "cache_write_cost_per_token"
        case peakWindow = "peak_window"
        case offPeakInputCostPerToken = "off_peak_input_cost_per_token"
        case offPeakOutputCostPerToken = "off_peak_output_cost_per_token"
        case offPeakCacheReadCostPerToken = "off_peak_cache_read_cost_per_token"
        case offPeakCacheWriteCostPerToken = "off_peak_cache_write_cost_per_token"
    }

    init(
        id: Int64,
        model: String,
        currency: String = "USD",
        inputCostPerToken: Double,
        outputCostPerToken: Double,
        cacheReadCostPerToken: Double = 0,
        cacheWriteCostPerToken: Double = 0,
        peakWindow: String = "",
        offPeakInputCostPerToken: Double = 0,
        offPeakOutputCostPerToken: Double = 0,
        offPeakCacheReadCostPerToken: Double = 0,
        offPeakCacheWriteCostPerToken: Double = 0
    ) {
        self.id = id
        self.model = model
        self.currency = currency
        self.inputCostPerToken = inputCostPerToken
        self.outputCostPerToken = outputCostPerToken
        self.cacheReadCostPerToken = cacheReadCostPerToken
        self.cacheWriteCostPerToken = cacheWriteCostPerToken
        self.peakWindow = peakWindow
        self.offPeakInputCostPerToken = offPeakInputCostPerToken
        self.offPeakOutputCostPerToken = offPeakOutputCostPerToken
        self.offPeakCacheReadCostPerToken = offPeakCacheReadCostPerToken
        self.offPeakCacheWriteCostPerToken = offPeakCacheWriteCostPerToken
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int64.self, forKey: .id)
        model = try c.decode(String.self, forKey: .model)
        currency = try c.decodeIfPresent(String.self, forKey: .currency) ?? "USD"
        inputCostPerToken = try c.decodeIfPresent(Double.self, forKey: .inputCostPerToken) ?? 0
        outputCostPerToken = try c.decodeIfPresent(Double.self, forKey: .outputCostPerToken) ?? 0
        cacheReadCostPerToken = try c.decodeIfPresent(Double.self, forKey: .cacheReadCostPerToken) ?? 0
        cacheWriteCostPerToken = try c.decodeIfPresent(Double.self, forKey: .cacheWriteCostPerToken) ?? 0
        peakWindow = try c.decodeIfPresent(String.self, forKey: .peakWindow) ?? ""
        offPeakInputCostPerToken = try c.decodeIfPresent(Double.self, forKey: .offPeakInputCostPerToken) ?? 0
        offPeakOutputCostPerToken = try c.decodeIfPresent(Double.self, forKey: .offPeakOutputCostPerToken) ?? 0
        offPeakCacheReadCostPerToken = try c.decodeIfPresent(Double.self, forKey: .offPeakCacheReadCostPerToken) ?? 0
        offPeakCacheWriteCostPerToken = try c.decodeIfPresent(Double.self, forKey: .offPeakCacheWriteCostPerToken) ?? 0
    }

    /// 生效币种。
    var displayCurrency: String { currency == "CNY" ? "CNY" : "USD" }

    /// 解析后的高峰规则;空/非法返回 nil(按未配置处理,展示层直接跳过)。
    var peakRule: PeakWindow? { PeakWindow(peakWindow) }

    /// at 时刻生效费率(原币种/token)。口径镜像后端 Rates 的时段与缓存回退;
    /// 展示场景不含长上下文 Above 分档。带 `!H` / `W` 记号的规则按节假日年历
    /// 判定(`calendar` 缺省取进程内注入的年历,无年历时退化为按星期)。
    func effectiveRates(at date: Date, calendar: HolidayCalendar? = HolidaySourceStore.shared.calendar) -> (input: Double, output: Double, cacheRead: Double, cacheWrite: Double) {
        var input = inputCostPerToken
        var output = outputCostPerToken
        var read = cacheReadCostPerToken
        var write = cacheWriteCostPerToken
        if let rule = peakRule, !rule.isPeak(at: date, calendar: calendar) {
            if offPeakInputCostPerToken > 0 { input = offPeakInputCostPerToken }
            if offPeakOutputCostPerToken > 0 { output = offPeakOutputCostPerToken }
            read = offPeakCacheReadCostPerToken
            write = offPeakCacheWriteCostPerToken
        }
        if read <= 0 { read = input }
        if write <= 0 { write = input }
        return (input, output, read, write)
    }

    /// 空闲相对高峰的输入折扣百分比;无优惠返回 nil。
    var offPeakDiscountPercent: Int? {
        guard inputCostPerToken > 0 else { return nil }
        let off = offPeakInputCostPerToken > 0 ? offPeakInputCostPerToken : inputCostPerToken
        guard off < inputCostPerToken else { return nil }
        return Int(((1 - off / inputCostPerToken) * 100).rounded())
    }
}
