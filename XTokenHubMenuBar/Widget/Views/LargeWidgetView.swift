import SwiftUI
import WidgetKit

/// Large (358×358，约 326×326 可用高) — 完整读数。
///
/// 版面是**竖排账本**：成本行 → 读数条 → 趋势 → 模型构成 → 账户余额。
/// 每一类数据由通栏发丝线分隔，同级读数由竖线分隔；没有磁贴、没有底色方块。
///
/// 垂直预算：标题 13 + 主数字 52 + 读数条 28 + 峰谷 13 + 趋势（弹性 36～58）
/// + 模型构成 64 + 余额 13～31，加间隙约 280～300pt，余量给趋势柱列。
/// 余额另有**水平**预算：单行 326pt 只放得下 2 个长名渠道，所以按每行 2 个换行，
/// 溢出的用 `+N` 标注；chip 先截渠道名、金额保完整。
struct LargeWidgetView: View {
    let entry: XTokenHubEntry

    var body: some View {
        if let summary = entry.summary {
            VStack(alignment: .leading, spacing: 0) {
                SourceHeader(
                    sourceName: entry.sourceName,
                    isConnected: entry.isConnected,
                    trailing: entry.snapshot.timestamp.formatted(date: .omitted, time: .shortened)
                )

                gap()

                hero(summary)

                gap()
                WidgetHairline()
                gap(5)

                readingStrip(summary)

                gap(5)
                WidgetHairline()
                gap(5)

                if let lead = entry.peakLead(at: entry.date) {
                    PeakStatusRow(
                        lead: lead,
                        date: entry.date,
                        showsModel: true,
                        extraCount: entry.peakPrices.count - 1
                    )
                    gap()
                }

                trendSection

                gap(8)

                if !entry.modelTop.isEmpty {
                    VStack(alignment: .leading, spacing: WD.labelGap) {
                        SectionLabel(text: "模型排行")
                        ModelComposition(models: entry.modelTop, totalRequests: summary.totalRequests)
                    }
                    gap()
                    WidgetHairline()
                    gap(5)
                }

                // 余额：只显示设置里勾选的渠道，按 id 排序；每行 2 个、最多 2 行，溢出数并进标签
                let (balanceRows, balanceOverflow) = entry.balanceRows()
                if !balanceRows.isEmpty {
                    ForEach(Array(balanceRows.enumerated()), id: \.offset) { index, balances in
                        ChannelBalanceRow(
                            balances: balances,
                            extraCount: index == balanceRows.count - 1 ? balanceOverflow : 0
                        )
                        if index < balanceRows.count - 1 {
                            gap(4)
                        }
                    }
                }

                Spacer(minLength: 0)
            }
            .padding(WD.inset)
        } else {
            NoDataView()
                .padding(WD.inset)
        }
    }

    // MARK: 主数字

    /// 两个主读数并排：Token 走量（左，最大），花费走钱（右）。
    /// 其余六项全部降级到下面的读数条，避免六个一样大的数字互相抢。
    private func hero(_ summary: Summary) -> some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 0) {
                Text("今日 Token")
                    .font(WD.captionFont)
                    .foregroundStyle(.tertiary)
                CompactNumber(
                    value: summary.totalTokens,
                    font: WD.mono(32, weight: .bold),
                    unitStyle: WD.mono(13, weight: .medium)
                )
                .foregroundStyle(WD.flow)
            }

            Spacer(minLength: 6)

            VStack(alignment: .trailing, spacing: 0) {
                Text("今日花费")
                    .font(WD.captionFont)
                    .foregroundStyle(.tertiary)
                Text(costText)
                    .font(WD.mono(22, weight: .bold))
                    .monospacedDigit()
                    .foregroundStyle(entry.costToday == nil ? Color.secondary : WD.spend)
                    .lineLimit(1)
                    .minimumScaleFactor(0.6)
            }
        }
    }

    // MARK: 读数条

    private func readingStrip(_ summary: Summary) -> some View {
        HStack(spacing: 7) {
            ReadingItem(label: "请求", value: "\(summary.totalRequests)")

            WidgetVRule()

            ReadingItem(
                label: "缓存",
                value: TokenFormatter.percent(summary.cacheHitRate),
                tint: WD.cache
            )

            WidgetVRule()

            ReadingItem(
                label: "均耗",
                value: TokenFormatter.duration(Int64(summary.avgDurationMS)),
                tint: WD.latency
            )

            WidgetVRule()

            ReadingItem(
                label: "错误",
                value: "\(summary.errorRequests)",
                tint: summary.errorRequests > 0 ? WD.alert : .primary
            )

            WidgetVRule()

            ReadingItem(
                label: "透传",
                value: TokenFormatter.percent(summary.nativeRatio, digits: 0)
            )
        }
        .frame(height: 26)
    }

    // MARK: 趋势

    private var trendSection: some View {
        VStack(alignment: .leading, spacing: WD.labelGap) {
            HStack(spacing: 6) {
                SectionLabel(text: "24 小时用量")
                Spacer(minLength: 4)
                TrendPeakCaption(trend: entry.trend)
            }

            if entry.trend.count > 1 {
                VStack(spacing: 2) {
                    TrendColumns(values: entry.trendValues)
                    WidgetHairline()
                }
                .frame(minHeight: 36, maxHeight: .infinity)
            } else {
                Text("趋势数据同步中")
                    .font(WD.captionFont)
                    .foregroundStyle(.tertiary)
                    .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
            }
        }
    }

    private var costText: String {
        guard let cost = entry.costToday else { return "—" }
        return MoneyFormatter.format(usd: cost.spentUSD, options: entry.snapshot.moneyOptions)
    }

    private func gap(_ height: CGFloat = WD.sectionGap) -> some View {
        Spacer().frame(height: height)
    }
}

// MARK: - 渠道余额（单行）

/// 余额单行：标签 + 最多几个 chip + 溢出数。
///
/// `internal` 而非 `private`：Tests/Widget 会拿它做**横向不溢出**断言
/// （macOS 上越界是静默裁掉，高度测试发现不了）。
struct ChannelBalanceRow: View {
    /// 已由 `entry.balanceCandidates` 过滤排序：未勾选的渠道不会进来。
    let balances: [ChannelBalance]
    /// 本行之外还有多少个勾选渠道没显示（单行宽度有限），并进标签显示为 `余额+N`。
    var extraCount = 0

    var body: some View {
        if !balances.isEmpty {
            HStack(spacing: 12) {
                Text(extraCount > 0 ? "余额+\(extraCount)" : "余额")
                    .font(WD.dataLabelFont)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
                    .layoutPriority(2)

                ForEach(balances) { balance in
                    ChannelChip(balance: balance)
                }

                Spacer(minLength: 0)
            }
            .frame(height: 13)
        }
    }
}

// MARK: - 预览

#Preview("Large Widget", as: .systemLarge) {
    XTokenHubWidget()
} timeline: {
    XTokenHubEntry.placeholder()
}
