import SwiftUI
import WidgetKit

/// Small (170×170，约 138×138 可用) — 今日速览。
///
/// 一块主数字 + 一条 24 小时柱列 + 两格读数。垂直预算：
/// 标题 13 + 大数字 44 + 柱列 26 + 峰谷 13 + 读数 26，加弹性间隙约 116～129pt。
/// 底部右格在「缓存命中」与「勾选渠道余额」之间二选一，两者同构，不改变预算。
struct SmallWidgetView: View {
    let entry: XTokenHubEntry

    var body: some View {
        if let summary = entry.summary {
            VStack(alignment: .leading, spacing: 0) {
                SourceHeader(
                    sourceName: entry.sourceName,
                    isConnected: entry.isConnected,
                    trailing: entry.snapshot.timestamp.formatted(date: .omitted, time: .shortened)
                )

                Spacer(minLength: 2)

                Text("今日 Token")
                    .font(WD.captionFont)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)

                CompactNumber(
                    value: summary.totalTokens,
                    font: WD.mono(27, weight: .bold),
                    unitStyle: WD.mono(12, weight: .medium)
                )
                .foregroundStyle(WD.flow)
                .lineLimit(1)

                Spacer(minLength: 2)

                if entry.trend.count > 1 {
                    VStack(spacing: 2) {
                        TrendColumns(values: entry.trendValues, gap: 1.5)
                        WidgetHairline()
                    }
                    .frame(height: 26)
                } else {
                    Text("趋势数据同步中")
                        .font(WD.captionFont)
                        .foregroundStyle(.tertiary)
                        .frame(height: 26, alignment: .leading)
                }

                Spacer(minLength: 2)

                // 峰谷状态：有配置时段价的模型才出现（固定 13pt，见文件头垂直预算）
                if let lead = entry.peakLead(at: entry.date) {
                    PeakStatusRow(lead: lead, date: entry.date)
                    Spacer(minLength: 2)
                }

                HStack(spacing: 6) {
                    ReadingItem(
                        label: "请求",
                        value: "\(summary.totalRequests)"
                    )

                    WidgetVRule(height: 22)

                    // 余额与「缓存命中」共用同一块空间：勾选了有余额的渠道时展示余额
                    // （标签为渠道名），一个都没勾或都查不到时回到缓存命中。
                    if let balance = entry.featuredBalance {
                        ReadingItem(
                            label: balance.channelName,
                            value: WD.balanceText(balance),
                            tint: .primary
                        )
                    } else {
                        ReadingItem(
                            label: "缓存命中",
                            value: TokenFormatter.percent(summary.cacheHitRate),
                            tint: WD.cache
                        )
                    }
                }
            }
            .padding(WD.inset)
        } else {
            NoDataView()
                .padding(WD.inset)
        }
    }
}

// MARK: - 预览

#Preview("Small Widget", as: .systemSmall) {
    XTokenHubWidget()
} timeline: {
    XTokenHubEntry.placeholder()
}
