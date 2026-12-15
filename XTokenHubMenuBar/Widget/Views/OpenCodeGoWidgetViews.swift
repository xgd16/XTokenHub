import SwiftUI
import WidgetKit

/// Go 额度小组件的设计口径。
///
/// 走「额度仪表」而不是卡片堆叠：平面色块 + 发丝分隔线 + 等宽数字，
/// 三个窗口各有一个固定色（5h 青 / 周 蓝 / 月 紫），品牌绿只用于 GO 标记。
/// 全部纯色，不使用任何渐变；额度低于 50% / 20% 时统一切成橙 / 红。
enum GoTheme {
    /// 品牌绿：只用于 GO 标记。
    static let brand = Color(red: 0.07, green: 0.72, blue: 0.53)
    /// 5 小时窗口。
    static let rolling = Color(red: 0.05, green: 0.59, blue: 0.62)
    /// 本周窗口。
    static let weekly = Color(red: 0.13, green: 0.45, blue: 0.86)
    /// 本月窗口。
    static let monthly = Color(red: 0.44, green: 0.28, blue: 0.86)

    static let ink = Color.primary
    static let rule = Color.primary.opacity(0.12)

    static func tint(_ remaining: Double, base: Color) -> Color {
        if remaining < 20 { return .red }
        if remaining < 50 { return .orange }
        return base
    }
}

// MARK: - Small

/// Small (170×170)：本月剩余 + 两个限流窗口。
struct GoSmallView: View {
    let entry: OpenCodeGoEntry

    var body: some View {
        Group {
            if let usage = entry.usage, entry.isOK {
                VStack(alignment: .leading, spacing: 0) {
                    GoHeader(entry: entry)
                    Spacer(minLength: 3)

                    HStack(alignment: .firstTextBaseline, spacing: 4) {
                        Text(QuotaFormatter.percentText(usage.monthly.remaining))
                            .font(.system(size: 34, weight: .bold, design: .monospaced))
                            .monospacedDigit()
                            .foregroundStyle(GoTheme.tint(usage.monthly.remaining, base: GoTheme.monthly))
                            .lineLimit(1)
                            .minimumScaleFactor(0.7)

                        Spacer(minLength: 4)

                        Text(QuotaFormatter.usdValue(entry.estimate))
                            .font(.system(size: 12, weight: .semibold, design: .monospaced))
                            .foregroundStyle(GoTheme.ink)
                            .lineLimit(1)
                    }

                    Text("本月剩")
                        .font(WD.captionFont)
                        .foregroundStyle(.tertiary)

                    GoBlocks(
                        progress: usage.monthly.remaining / 100,
                        color: GoTheme.tint(usage.monthly.remaining, base: GoTheme.monthly),
                        blocks: 14,
                        height: 5
                    )
                    .padding(.top, 5)

                    Spacer(minLength: 5)

                    HStack(spacing: 10) {
                        GoTinyMeter(label: "5h", meter: usage.rolling, color: GoTheme.rolling)
                        GoTinyMeter(label: "周", meter: usage.weekly, color: GoTheme.weekly)
                    }

                    Spacer(minLength: 5)

                    HStack(spacing: 4) {
                        Text("≈ \(QuotaFormatter.callsValue(entry.estimate)) 次")
                            .foregroundStyle(GoTheme.weekly)
                        Rectangle()
                            .fill(GoTheme.rule)
                            .frame(width: 0.5, height: 10)
                        Text("\(QuotaFormatter.tokensValue(entry.estimate)) tokens")
                            .foregroundStyle(GoTheme.monthly)
                    }
                    .font(WD.captionFont)
                    .lineLimit(1)
                    .minimumScaleFactor(0.6)
                }
            } else {
                GoEmptyView(entry: entry)
            }
        }
        .padding(WD.inset)
    }
}

// MARK: - Medium

/// Medium (358×170)：左侧本月额度，右侧两个限流窗口。
struct GoMediumView: View {
    let entry: OpenCodeGoEntry

    var body: some View {
        Group {
            if let usage = entry.usage, entry.isOK {
                HStack(alignment: .top, spacing: 12) {
                    VStack(alignment: .leading, spacing: 4) {
                        GoHeader(entry: entry)

                        Text("本月剩余")
                            .font(WD.captionFont)
                            .foregroundStyle(.tertiary)
                            .padding(.top, 2)

                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(QuotaFormatter.percentText(usage.monthly.remaining))
                                .font(.system(size: 32, weight: .bold, design: .monospaced))
                                .monospacedDigit()
                                .foregroundStyle(GoTheme.tint(usage.monthly.remaining, base: GoTheme.monthly))
                                .lineLimit(1)
                                .minimumScaleFactor(0.7)
                            Text(QuotaFormatter.usdValue(entry.estimate))
                                .font(.system(size: 14, weight: .semibold, design: .monospaced))
                                .foregroundStyle(GoTheme.ink)
                                .lineLimit(1)
                        }

                        GoBlocks(
                            progress: usage.monthly.remaining / 100,
                            color: GoTheme.tint(usage.monthly.remaining, base: GoTheme.monthly),
                            blocks: 16,
                            height: 5
                        )

                        Text("重置于 " + QuotaFormatter.resetText(usage.monthly.resetsAt))
                            .font(.system(size: 9))
                            .foregroundStyle(.tertiary)

                        Spacer(minLength: 2)

                        HStack(spacing: 4) {
                            Text("≈ \(QuotaFormatter.callsValue(entry.estimate)) 次")
                                .foregroundStyle(GoTheme.weekly)
                            Rectangle()
                                .fill(GoTheme.rule)
                                .frame(width: 0.5, height: 10)
                            Text("\(QuotaFormatter.tokensValue(entry.estimate)) tokens")
                                .foregroundStyle(GoTheme.monthly)
                        }
                        .font(WD.captionFont)
                        .lineLimit(1)
                        .minimumScaleFactor(0.7)
                    }
                    .frame(width: 156, alignment: .leading)

                    Rectangle()
                        .fill(GoTheme.rule)
                        .frame(width: 0.5)
                        .frame(maxHeight: .infinity)

                    VStack(spacing: 8) {
                        GoWindowRow(label: "5 小时", meter: usage.rolling, color: GoTheme.rolling, shortReset: true)
                        GoWindowRow(label: "本周", meter: usage.weekly, color: GoTheme.weekly)
                        Spacer(minLength: 0)
                        HStack(spacing: 12) {
                            GoMiniStat(
                                label: "单次",
                                value: TokenFormatter.compact(entry.estimate?.avgTokensPerCall ?? 0)
                            )
                            GoMiniStat(label: "可用", value: QuotaFormatter.daysText(entry.estimate))
                            GoMiniStat(
                                label: "样本",
                                value: entry.estimate.map { TokenFormatter.compact($0.samples) } ?? "—"
                            )
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            } else {
                GoEmptyView(entry: entry)
            }
        }
        .padding(WD.inset)
    }
}

// MARK: - Large

/// Large (358×358)：本月额度 + 限流窗口 + 调用画像。
struct GoLargeView: View {
    let entry: OpenCodeGoEntry

    var body: some View {
        Group {
            if let usage = entry.usage, entry.isOK {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 6) {
                        GoHeader(entry: entry, showChannel: true)
                        Spacer(minLength: 4)
                        Text(entry.snapshot.timestamp.formatted(date: .omitted, time: .shortened))
                            .font(.system(size: 9, design: .monospaced))
                            .foregroundStyle(.tertiary)
                    }

                    Spacer(minLength: 8)

                    HStack(alignment: .top, spacing: 12) {
                        VStack(alignment: .leading, spacing: 0) {
                            Text("本月剩余")
                                .font(WD.captionFont)
                                .foregroundStyle(.tertiary)
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Text(QuotaFormatter.percentText(usage.monthly.remaining))
                                    .font(.system(size: 46, weight: .bold, design: .monospaced))
                                    .monospacedDigit()
                                    .foregroundStyle(GoTheme.tint(usage.monthly.remaining, base: GoTheme.monthly))
                                    .lineLimit(1)
                                    .minimumScaleFactor(0.7)
                                Text(QuotaFormatter.usdValue(entry.estimate))
                                    .font(.system(size: 18, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(GoTheme.ink)
                                    .lineLimit(1)
                            }
                        }
                        Spacer(minLength: 4)
                        VStack(alignment: .trailing, spacing: 2) {
                            Text("本月重置")
                                .font(.system(size: 9))
                                .foregroundStyle(.tertiary)
                            Text(QuotaFormatter.resetText(usage.monthly.resetsAt))
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundStyle(.secondary)
                        }
                    }

                    GoBlocks(
                        progress: usage.monthly.remaining / 100,
                        color: GoTheme.tint(usage.monthly.remaining, base: GoTheme.monthly),
                        blocks: 24,
                        height: 8
                    )
                    .padding(.top, 7)

                    HStack(spacing: 6) {
                        Text("≈ \(QuotaFormatter.callsValue(entry.estimate)) 次")
                            .foregroundStyle(GoTheme.weekly)
                        Rectangle()
                            .fill(GoTheme.rule)
                            .frame(width: 0.5, height: 10)
                        Text("\(QuotaFormatter.tokensValue(entry.estimate)) tokens")
                            .foregroundStyle(GoTheme.monthly)
                    }
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .padding(.top, 7)

                    Spacer(minLength: 10)

                    Rectangle().fill(GoTheme.rule).frame(height: 0.5)

                    Spacer(minLength: 8)

                    VStack(spacing: 10) {
                        GoWindowRow(label: "5 小时", meter: usage.rolling, color: GoTheme.rolling, shortReset: true)
                        GoWindowRow(label: "本周", meter: usage.weekly, color: GoTheme.weekly)
                    }

                    Spacer(minLength: 10)

                    Rectangle().fill(GoTheme.rule).frame(height: 0.5)

                    Spacer(minLength: 8)

                    HStack(spacing: 14) {
                        GoMiniStat(
                            label: "单次 tokens",
                            value: TokenFormatter.compact(entry.estimate?.avgTokensPerCall ?? 0)
                        )
                        GoMiniStat(
                            label: "请求/天",
                            value: entry.estimate.map { String(format: "%.0f", $0.requestsPerDay) } ?? "—"
                        )
                        GoMiniStat(label: "可用", value: QuotaFormatter.daysText(entry.estimate))
                        GoMiniStat(
                            label: "样本",
                            value: entry.estimate.map { TokenFormatter.compact($0.samples) } ?? "—"
                        )
                    }

                    Spacer(minLength: 6)

                    HStack(spacing: 5) {
                        Text("主模型")
                            .font(.system(size: 9))
                            .foregroundStyle(.tertiary)
                        Text(modelName)
                            .font(.system(size: 9))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Spacer(minLength: 4)
                        Text("置信度 \(confidenceLabel)")
                            .font(.system(size: 9))
                            .foregroundStyle(.tertiary)
                    }
                }
            } else {
                GoEmptyView(entry: entry)
            }
        }
        .padding(WD.inset)
    }

    private var modelName: String {
        guard let id = entry.estimate?.model else { return "—" }
        return entry.usage?.models.first(where: { $0.id == id })?.name ?? id
    }

    private var confidenceLabel: String {
        switch entry.estimate?.confidence {
        case "high": return "高"
        case "medium": return "中"
        default: return "低"
        }
    }
}

// MARK: - 组件

/// 标题：平面 GO 标记 + 档位（可选渠道名）+ 连接状态。
struct GoHeader: View {
    let entry: OpenCodeGoEntry
    var showChannel = false

    var body: some View {
        HStack(spacing: 6) {
            Text("GO")
                .font(.system(size: 9, weight: .heavy, design: .rounded))
                .foregroundStyle(.white)
                .padding(.horizontal, 6)
                .padding(.vertical, 1.5)
                .background(GoTheme.brand, in: RoundedRectangle(cornerRadius: 3))

            Text(entry.usage?.planLabel ?? "OpenCode Go")
                .font(WD.labelFont)
                .foregroundStyle(.secondary)
                .lineLimit(1)

            if showChannel, let name = entry.channel?.channelName {
                Rectangle()
                    .fill(GoTheme.rule)
                    .frame(width: 0.5, height: 8)

                Text(name)
                    .font(WD.captionFont)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }

            Spacer(minLength: 4)

            ConnectionIndicator(isConnected: entry.isConnected)
        }
    }
}

/// 分段额度条：flat 色块，不用平滑渐变。
struct GoBlocks: View {
    let progress: Double
    let color: Color
    var blocks: Int = 18
    var height: CGFloat = 6

    private var filled: Int {
        Int((max(0, min(1, progress)) * Double(blocks)).rounded(.down))
    }

    var body: some View {
        HStack(spacing: 2) {
            ForEach(0..<blocks, id: \.self) { index in
                RoundedRectangle(cornerRadius: 1)
                    .fill(index < filled ? color : Color.primary.opacity(0.10))
                    .frame(height: height)
            }
        }
    }
}

/// 单窗口行：色点 + 标签 + 分段条 + 剩余百分比；重置时间在下一行。
struct GoWindowRow: View {
    let label: String
    let meter: QuotaMeter
    let color: Color
    var shortReset = false

    var body: some View {
        let remaining = meter.remaining
        let tint = GoTheme.tint(remaining, base: color)
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Circle()
                    .fill(color)
                    .frame(width: 5, height: 5)

                Text(label)
                    .font(WD.captionFont)
                    .foregroundStyle(.secondary)
                    .frame(width: 48, alignment: .leading)
                    .lineLimit(1)

                GoBlocks(progress: remaining / 100, color: tint, blocks: 18, height: 6)

                Text(QuotaFormatter.remaining(meter))
                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    .monospacedDigit()
                    .foregroundStyle(tint)
                    .frame(width: 40, alignment: .trailing)
            }

            Text("重置于 " + QuotaFormatter.resetText(meter.resetsAt, short: shortReset))
                .font(.system(size: 9))
                .foregroundStyle(.tertiary)
                .lineLimit(1)
                .padding(.leading, 59)
        }
    }
}

/// Small 用的迷你窗口：色点 + 标签 + 百分比 + 分段条。
struct GoTinyMeter: View {
    let label: String
    let meter: QuotaMeter
    let color: Color

    var body: some View {
        let remaining = meter.remaining
        let tint = GoTheme.tint(remaining, base: color)
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 3) {
                Text(label)
                    .font(WD.captionFont)
                    .foregroundStyle(color)
                Spacer(minLength: 2)
                Text(QuotaFormatter.remaining(meter))
                    .font(.system(size: 10, weight: .medium, design: .monospaced))
                    .monospacedDigit()
                    .foregroundStyle(tint)
            }
            GoBlocks(progress: remaining / 100, color: tint, blocks: 12, height: 4)
        }
    }
}

/// 小读数：上方标签、下方数值。
struct GoMiniStat: View {
    let label: String
    let value: String

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label)
                .font(.system(size: 9))
                .foregroundStyle(.tertiary)
                .lineLimit(1)
            Text(value)
                .font(.system(size: 11, weight: .medium, design: .monospaced))
                .monospacedDigit()
                .lineLimit(1)
                .minimumScaleFactor(0.7)
        }
    }
}

/// 无数据 / 查询失败：给出可操作提示，而不是空白。
struct GoEmptyView: View {
    let entry: OpenCodeGoEntry

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            GoHeader(entry: entry)
            Spacer(minLength: 4)

            if let channel = entry.channel, !channel.ok {
                Text("额度查询失败")
                    .font(WD.valueFont)
                    .foregroundStyle(.red)
                Text(channel.error ?? "请检查渠道的 API Key")
                    .font(WD.captionFont)
                    .foregroundStyle(.secondary)
                    .lineLimit(4)
            } else {
                Text(entry.channel == nil ? "未发现 Go 渠道" : "暂无额度数据")
                    .font(WD.valueFont)
                Text("请在主 App 的渠道页接入/启用 OpenCode Go，并保持主 App 运行")
                    .font(WD.captionFont)
                    .foregroundStyle(.secondary)
                    .lineLimit(4)
            }

            Spacer(minLength: 0)
        }
    }
}
