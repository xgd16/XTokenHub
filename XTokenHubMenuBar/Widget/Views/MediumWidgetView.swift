import SwiftUI
import WidgetKit

/// Medium (358×170，约 326×138 可用) — 今日用量 + 明细。
///
/// 左栏是主视觉（今日 Token + 峰谷 + 24 小时柱列），右栏是一张**读数账本**：
/// 四行今日指标，下面接勾选渠道的余额。两栏之间只隔一条发丝线，没有卡片。
struct MediumWidgetView: View {
    let entry: XTokenHubEntry

    var body: some View {
        if let summary = entry.summary {
            HStack(spacing: 10) {
                heroColumn(summary)
                    .frame(maxWidth: .infinity)

                WidgetHairline(vertical: true)

                ledgerColumn(summary)
                    .frame(width: 132)
            }
            .padding(WD.inset)
        } else {
            NoDataView()
                .padding(WD.inset)
        }
    }

    // MARK: 左栏

    private func heroColumn(_ summary: Summary) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            SourceHeader(
                sourceName: entry.sourceName,
                isConnected: entry.isConnected,
                trailing: entry.snapshot.timestamp.formatted(date: .omitted, time: .shortened)
            )

            Spacer(minLength: 4)

            Text("今日 Token")
                .font(WD.captionFont)
                .foregroundStyle(.tertiary)

            CompactNumber(
                value: summary.totalTokens,
                font: WD.mono(26, weight: .bold),
                unitStyle: WD.mono(11, weight: .medium)
            )
            .foregroundStyle(WD.flow)

            // 峰谷状态：有配置时段价的模型才出现（固定 13pt，柱列仍放得下）
            if let lead = entry.peakLead(at: entry.date) {
                PeakStatusRow(lead: lead, date: entry.date)
                    .padding(.top, 3)
            }

            Spacer(minLength: 4)

            if entry.trend.count > 1 {
                VStack(spacing: 2) {
                    TrendColumns(values: entry.trendValues, gap: 1.5)
                    WidgetHairline()
                }
                .frame(minHeight: 30, maxHeight: .infinity)
            } else {
                Text("趋势数据同步中")
                    .font(WD.captionFont)
                    .foregroundStyle(.tertiary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
        }
    }

    // MARK: 右栏

    private func ledgerColumn(_ summary: Summary) -> some View {
        // 勾选渠道的余额(设置页多选;未设置时=全部):右栏还有富余,最多 3 行也不撑高
        let candidates = entry.balanceCandidates
        let balances = Array(candidates.prefix(3))
        let overflow = candidates.count - balances.count

        return VStack(spacing: 0) {
            StatRow(
                label: "请求数",
                value: "\(summary.totalRequests)"
            )
            .frame(height: 17)
            WidgetHairline()

            StatRow(
                label: "缓存命中",
                value: TokenFormatter.percent(summary.cacheHitRate),
                tint: WD.cache
            )
            .frame(height: 17)
            WidgetHairline()

            StatRow(
                label: "今日花费",
                value: costText,
                tint: entry.costToday == nil ? .secondary : WD.spend
            )
            .frame(height: 17)
            WidgetHairline()

            StatRow(
                label: "平均耗时",
                value: TokenFormatter.duration(Int64(summary.avgDurationMS)),
                tint: WD.latency
            )
            .frame(height: 17)

            Spacer(minLength: 4)

            VStack(alignment: .leading, spacing: 2) {
                ForEach(balances) { balance in
                    BalanceStatRow(balance: balance)
                }
                if overflow > 0 {
                    Text("还有 \(overflow) 个勾选渠道未显示")
                        .font(WD.captionFont)
                        .foregroundStyle(.tertiary)
                        .lineLimit(1)
                }
            }
            Spacer(minLength: 0)
        }
    }

    private var costText: String {
        guard let cost = entry.costToday else { return "—" }
        return MoneyFormatter.format(usd: cost.spentUSD, options: entry.snapshot.moneyOptions)
    }
}

/// 余额行：状态灯 + 渠道名 + 上游原币种金额。
///
/// 宽度分配与 `StatRow` 相反：**渠道名优先**（用户要认出「哪一家」，截断了就没意义），
/// 金额靠 `minimumScaleFactor` 缩字号让位 —— 数字仍完整，最多缩到 0.6 倍。
private struct BalanceStatRow: View {
    let balance: ChannelBalance

    var body: some View {
        HStack(spacing: 5) {
            RoundedRectangle(cornerRadius: 1)
                .fill(balance.ok ? WD.brand : Color.secondary.opacity(0.4))
                .frame(width: 5, height: 5)

            Text(balance.channelName)
                .font(WD.captionFont)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.tail)
                .layoutPriority(1)

            Spacer(minLength: 4)

            Text(WD.balanceText(balance))
                .font(WD.mono(11, weight: .semibold))
                .monospacedDigit()
                .lineLimit(1)
                .minimumScaleFactor(0.6)
        }
        .frame(height: 13)
    }
}

// MARK: - 预览

#Preview("Medium Widget", as: .systemMedium) {
    XTokenHubWidget()
} timeline: {
    XTokenHubEntry.placeholder()
}
