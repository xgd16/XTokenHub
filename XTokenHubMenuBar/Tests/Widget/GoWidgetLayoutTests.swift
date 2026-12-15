import AppKit
import SwiftUI
import Testing

/// Go 额度小组件三档尺寸的离屏排版预算验证（macOS 溢出是静默裁切）。
@MainActor
struct GoWidgetLayoutTests {
    private static let smallSize = CGSize(width: 138, height: 138)
    private static let mediumSize = CGSize(width: 326, height: 138)
    private static let largeSize = CGSize(width: 326, height: 326)

    private func idealHeight(_ view: some View, width: CGFloat) -> CGFloat {
        let host = NSHostingView(rootView: view)
        host.setFrameSize(NSSize(width: width, height: 0))
        host.layoutSubtreeIfNeeded()
        return host.fittingSize.height
    }

    private func assertFits(_ entry: OpenCodeGoEntry, _ name: String) {
        let small = idealHeight(GoSmallView(entry: entry), width: Self.smallSize.width)
        #expect(small <= Self.smallSize.height, "\(name) · Small: 内容 \(small)pt 超出 \(Self.smallSize.height)pt")

        let medium = idealHeight(GoMediumView(entry: entry), width: Self.mediumSize.width)
        #expect(medium <= Self.mediumSize.height, "\(name) · Medium: 内容 \(medium)pt 超出 \(Self.mediumSize.height)pt")

        let large = idealHeight(GoLargeView(entry: entry), width: Self.largeSize.width)
        #expect(large <= Self.largeSize.height, "\(name) · Large: 内容 \(large)pt 超出 \(Self.largeSize.height)pt")
    }

    @Test func threeSizesFitWithData() {
        assertFits(OpenCodeGoEntry.sample(), "有额度")
    }

    @Test func threeSizesFitWithLongValues() {
        // 极端量级：可调用次数上亿、token 上千亿、模型名很长，验证缩字号/截断不撑高。
        var entry = OpenCodeGoEntry.sample()
        let estimate = entry.estimate.map { base in
            QuotaEstimate(
                model: "deepseek-v4.1-flash-very-long-model-name",
                plan: base.plan,
                remainingUSD: 9_999.99,
                remainingPercent: 99.9,
                bindingWindow: base.bindingWindow,
                limited: false,
                remainingCalls: 123_456_789,
                remainingTokens: 987_654_321_000,
                windowUSD: base.windowUSD,
                windowCalls: 12_345_678,
                windowTokens: 98_765_432_100,
                avgTokensPerCall: 1_234_567,
                avgCostPerCall: base.avgCostPerCall,
                requestsPerDay: 12_345,
                remainingDays: 9_999,
                samples: 1_234_567,
                basis: "7d",
                confidence: "high",
                note: nil
            )
        }
        if let estimate, let channel = entry.channel, let usage = entry.usage {
            let longChannel = ChannelBalance(
                channelID: channel.channelID,
                channelName: "OpenCodeGo-Workspace-Production-Long-Name",
                provider: channel.provider,
                supported: true,
                ok: true,
                balance: nil,
                usage: usage,
                estimate: estimate,
                estimates: [estimate],
                error: nil,
                fetchedAt: channel.fetchedAt
            )
            entry = OpenCodeGoEntry(date: entry.date, snapshot: entry.snapshot, channel: longChannel)
        }
        assertFits(entry, "极端数值")
    }

    @Test func threeSizesFitWithError() {
        var snapshot = WidgetSnapshotFactory.sample
        let channel = ChannelBalance(
            channelID: 7,
            channelName: "OpenCodeGo",
            provider: "opencode_go",
            supported: true,
            ok: false,
            balance: nil,
            usage: nil,
            estimate: nil,
            estimates: nil,
            error: "OpenCode Go API Key 无效或已过期（HTTP 401）：API Key 已过期，请在 Console 创建新 Key 并更新渠道",
            fetchedAt: nil
        )
        snapshot.channelBalances = [channel]
        let entry = OpenCodeGoEntry(date: Date(), snapshot: snapshot, channel: channel)
        assertFits(entry, "查询失败")
    }

    @Test func threeSizesFitWithoutChannel() {
        var snapshot = WidgetSnapshotFactory.sample
        snapshot.channelBalances = []
        let entry = OpenCodeGoEntry(date: Date(), snapshot: snapshot, channel: nil)
        assertFits(entry, "无 Go 渠道")
    }
}
