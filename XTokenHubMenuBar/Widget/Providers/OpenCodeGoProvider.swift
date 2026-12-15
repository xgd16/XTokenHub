import AppIntents
import Foundation
import WidgetKit

/// OpenCode Go 额度专用 Widget 的配置。
///
/// 渠道自动选择：取 `channelBalances` 里第一个有 usage 且查询成功的 Go 渠道；
/// 都失败时退回第一个 Go 渠道以展示错误原因（Key 过期/网络失败等）。
/// 同一 Key 的多个 Go 渠道（如 /openai 与 /anthropic）额度相同，任取其一即可。
struct OpenCodeGoConfigurationIntent: WidgetConfigurationIntent {
    static let title: LocalizedStringResource = "OpenCode Go 额度"
    static let description = IntentDescription("展示 OpenCode Go 订阅的三窗口额度、剩余金额与可调用量。留空服务地址即跟随主 App。")

    @Parameter(title: "备选服务地址", description: "例如 http://192.168.1.110:9192；留空则只用主 App 的数据")
    var sourceURL: String?

    static var parameterSummary: some ParameterSummary {
        Summary("备选服务地址 \(\.$sourceURL)")
    }
}

/// OpenCode Go 小组件的一次渲染数据。
struct OpenCodeGoEntry: TimelineEntry {
    let date: Date
    let snapshot: WidgetDataProvider.WidgetSnapshot
    let channel: ChannelBalance?

    var usage: QuotaInfo? { channel?.usage }
    var estimate: QuotaEstimate? { channel?.estimate }
    var isOK: Bool { channel?.ok == true }

    var isConnected: Bool {
        switch snapshot.source {
        case .appBridge, .network: return true
        case .cache: return !snapshot.isStale
        case .staleCache, .noData: return false
        }
    }

    /// Go 渠道选择：优先第一个查询成功的，其次第一个带 usage 的（用于展示错误），按 id 稳定排序。
    static func pickChannel(from balances: [ChannelBalance]) -> ChannelBalance? {
        let channels = balances
            .filter { $0.usage != nil }
            .sorted { $0.channelID < $1.channelID }
        return channels.first(where: \.ok) ?? channels.first
    }
}

/// OpenCode Go 时间线提供器。
struct OpenCodeGoProvider: AppIntentTimelineProvider {
    typealias Entry = OpenCodeGoEntry
    typealias Intent = OpenCodeGoConfigurationIntent

    func placeholder(in context: Context) -> OpenCodeGoEntry {
        .sample()
    }

    func snapshot(for configuration: OpenCodeGoConfigurationIntent, in context: Context) async -> OpenCodeGoEntry {
        if context.isPreview { return .sample() }
        return await makeEntry(for: configuration)
    }

    func timeline(for configuration: OpenCodeGoConfigurationIntent, in context: Context) async -> Timeline<OpenCodeGoEntry> {
        let entry = await makeEntry(for: configuration)
        // 主 App 数据变化会 reloadTimelines；15 分钟兜底刷新（主 App 未运行时直连也有数据）。
        let next = Calendar.current.date(byAdding: .minute, value: 15, to: entry.date)
            ?? entry.date.addingTimeInterval(900)
        return Timeline(entries: [entry], policy: .after(next))
    }

    private func makeEntry(for configuration: OpenCodeGoConfigurationIntent) async -> OpenCodeGoEntry {
        let snapshot = await WidgetDataProvider.loadSnapshot(configuredURL: configuration.sourceURL)
        let channel = OpenCodeGoEntry.pickChannel(from: snapshot.channelBalances)
        return OpenCodeGoEntry(date: Date(), snapshot: snapshot, channel: channel)
    }
}

// MARK: - 预览/占位数据

extension OpenCodeGoEntry {
    static func sample() -> OpenCodeGoEntry {
        var snapshot = WidgetSnapshotFactory.sample
        let usage = QuotaInfo(
            plan: "go",
            rolling: QuotaMeter(status: "ok", percent: 0, resetsAt: "2026-11-18T01:52:48Z"),
            weekly: QuotaMeter(status: "ok", percent: 7, resetsAt: "2026-11-23T00:00:00Z"),
            monthly: QuotaMeter(status: "ok", percent: 5, resetsAt: "2026-12-13T12:42:22Z"),
            models: [
                QuotaModel(
                    id: "deepseek-v4.1-flash",
                    name: "DeepSeek V4.1 Flash",
                    context: 1_000_000,
                    inputPerMillion: 0.15,
                    outputPerMillion: 0.6,
                    cacheReadPerMillion: 0.003,
                    monthlyUSD: ["go": 100, "go-plus": 200, "go-teams": 105]
                ),
            ],
            fetchedAt: "2026-11-18T00:30:00Z",
            catalogAt: "2026-11-18T00:30:01Z",
            catalogError: nil
        )
        let estimate = QuotaEstimate(
            model: "deepseek-v4.1-flash",
            plan: "go",
            remainingUSD: 95,
            remainingPercent: 95,
            bindingWindow: "rolling",
            limited: false,
            remainingCalls: 26_775,
            remainingTokens: 5_134_774_680,
            windowUSD: 20,
            windowCalls: 5_636,
            windowTokens: 1_080_000_000,
            avgTokensPerCall: 194_057,
            avgCostPerCall: 0.003_3,
            requestsPerDay: 602,
            remainingDays: 44.5,
            samples: 4_213,
            basis: "7d",
            confidence: "high",
            note: nil
        )
        let channel = ChannelBalance(
            channelID: 7,
            channelName: "OpenCodeGo",
            provider: "opencode_go",
            supported: true,
            ok: true,
            balance: nil,
            usage: usage,
            estimate: estimate,
            estimates: [estimate],
            error: nil,
            fetchedAt: usage.fetchedAt
        )
        snapshot.channelBalances = [channel]
        return OpenCodeGoEntry(date: Date(), snapshot: snapshot, channel: channel)
    }
}
