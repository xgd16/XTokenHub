import SwiftUI
import WidgetKit

/// Widget 设计系统。
///
/// 方向是**抄表器 / 账本**，不是卡片墙：平面色块、发丝分隔线、等宽数字。
/// 颜色只在有含义时出现 —— 每个色相绑定一种量（流量 / 缓存 / 钱 / 耗时 / 错误），
/// 而不是给每个指标换一种装饰色。全文件不使用渐变。
///
/// macOS 上 `.caption` 与 `.caption2` 实际都是 10pt，字号档位比 iOS 稀疏，
/// 所以这里用显式尺寸而不是语义字号，保证 358×358 / 358×170 / 170×170
/// 三种尺寸下的垂直预算都可预算、不溢出。
enum WD {
    // MARK: 间距

    /// 分区间距。
    static let sectionGap: CGFloat = 6
    /// 区块内标签与内容的间距。
    static let labelGap: CGFloat = 3
    /// 内容区统一内边距（Widget 自带约 16pt 系统内边距，这里再留一点呼吸）。
    static let inset: CGFloat = 2

    // MARK: 字号

    /// 分区小标题。
    static let labelFont = Font.system(size: 10, weight: .medium)
    /// 次要说明文字。
    static let captionFont = Font.system(size: 10)
    /// 正文数值（Go 小组件的空状态等仍在用）。
    static let valueFont = Font.system(size: 12, weight: .medium)
    /// 数据小标签（读数上方）。
    static let dataLabelFont = Font.system(size: 9)
    /// 分区标题（读数区、趋势、排行）。
    static let sectionFont = Font.system(size: 9, weight: .semibold)

    /// 等宽数字：读数、金额、时间一律用它，列与列之间才对得齐。
    static func mono(_ size: CGFloat, weight: Font.Weight = .medium) -> Font {
        .system(size: size, weight: weight, design: .monospaced)
    }

    // MARK: 语义色（与 Go 小组件同一套色相，只在有含义处出现）

    /// Token 流量：主数字、趋势、排行第一。
    static let flow = Color(red: 0.13, green: 0.45, blue: 0.86)
    /// 缓存命中：省下来的那部分。
    static let cache = Color(red: 0.05, green: 0.59, blue: 0.62)
    /// 花费。偏琥珀，和流量蓝拉开。
    static let spend = Color(red: 0.72, green: 0.47, blue: 0.10)
    /// 耗时。
    static let latency = Color(red: 0.44, green: 0.28, blue: 0.86)
    /// 错误：只在该出现的时候出现。
    static let alert = Color(red: 0.82, green: 0.25, blue: 0.22)
    /// 品牌绿：连接状态与渠道可用。
    static let brand = Color(red: 0.07, green: 0.72, blue: 0.53)

    /// 结构线。比内容浅，但比分区间隔更明确。
    static let hairline = Color.primary.opacity(0.15)
    /// 未填充的轨道 / 排行里的「其他」。
    static let track = Color.primary.opacity(0.09)

    /// 余额展示文本：按**上游原币种**展示（与面板同口径，不折算汇率），查不到时给占位。
    static func balanceText(_ balance: ChannelBalance) -> String {
        if let usage = balance.usage {
            guard balance.ok else { return "—" }
            return "月剩 \(QuotaFormatter.remaining(usage.monthly))"
        }
        guard let info = balance.balance else { return "—" }
        return MoneyFormatter.formatBalance(info.total, currency: info.currency)
    }
}

// MARK: - 发丝分隔线

struct WidgetHairline: View {
    var vertical = false

    var body: some View {
        Rectangle()
            .fill(WD.hairline)
            .frame(width: vertical ? 0.5 : nil, height: vertical ? nil : 0.5)
    }
}

/// 固定高度的竖线：读数条里分隔同级读数。
struct WidgetVRule: View {
    var height: CGFloat = 22

    var body: some View {
        Rectangle()
            .fill(WD.hairline)
            .frame(width: 0.5, height: height)
    }
}

// MARK: - 连接状态指示器

/// 小方灯而不是圆点：与分段条、方块标记同一套几何。
struct ConnectionIndicator: View {
    let isConnected: Bool

    var body: some View {
        RoundedRectangle(cornerRadius: 1)
            .fill(isConnected ? WD.brand : Color.secondary.opacity(0.45))
            .frame(width: 5, height: 5)
    }
}

// MARK: - 数据来源标题

/// 一行标题：状态灯 + 来源名（可带右侧附着信息）。
struct SourceHeader: View {
    let sourceName: String
    let isConnected: Bool
    var trailing: String?

    var body: some View {
        HStack(spacing: 5) {
            ConnectionIndicator(isConnected: isConnected)

            Text(sourceName)
                .font(WD.labelFont)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)

            Spacer(minLength: 4)

            if let trailing {
                Text(trailing)
                    .font(WD.mono(9))
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
        }
    }
}

// MARK: - 大数字（数量级单位排成次级字号）

/// `1.43亿` 拆成 `1.43` + `亿`，单位用更小字号，避免整串数字抢走视觉重心。
struct CompactNumber: View {
    let value: Int64
    var font: Font
    var unitStyle: Font

    init(value: Int64, font: Font, unitStyle: Font) {
        self.value = value
        self.font = font
        self.unitStyle = unitStyle
    }

    var body: some View {
        let parts = TokenFormatter.splitCompact(value)
        HStack(alignment: .firstTextBaseline, spacing: 1) {
            Text(parts.number)
                .font(font)
                .monospacedDigit()
                .lineLimit(1)
                .minimumScaleFactor(0.6)
            if !parts.unit.isEmpty {
                Text(parts.unit)
                    .font(unitStyle)
                    .foregroundStyle(.secondary)
            }
        }
    }
}

// MARK: - 读数（标签在上、数值在下，无底色）

/// 读数条的一格。横向用竖线分隔，靠线而不是靠底色划分结构。
struct ReadingItem: View {
    let label: String
    let value: String
    var tint: Color = .primary

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label)
                .font(WD.dataLabelFont)
                .foregroundStyle(.tertiary)
                .lineLimit(1)

            Text(value)
                .font(WD.mono(12, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(tint)
                .lineLimit(1)
                .minimumScaleFactor(0.65)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// 列表用的一行：左标签、右数值。数值按量着色。
struct StatRow: View {
    let label: String
    let value: String
    var tint: Color = .primary

    var body: some View {
        HStack(spacing: 6) {
            Text(label)
                .font(WD.captionFont)
                .foregroundStyle(.secondary)
                .lineLimit(1)

            Spacer(minLength: 4)

            Text(value)
                .font(WD.mono(12, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(tint)
                .lineLimit(1)
                .minimumScaleFactor(0.7)
        }
    }
}

// MARK: - 分区标题

struct SectionLabel: View {
    let text: String

    var body: some View {
        Text(text)
            .font(WD.sectionFont)
            .foregroundStyle(.secondary)
            .lineLimit(1)
    }
}

// MARK: - 24 小时柱列

/// 平顶柱列：每个小时一根，峰值用实色、其余压到 45% 不透明度。
///
/// 不用面积渐变：一是填色趋势图是通用模板，二是这里的粒度就是「一小时一根」，
/// 柱列让 24 个桶各自可见，峰值一眼能定位。
struct TrendColumns: View {
    let values: [Double]
    var tint: Color = WD.flow
    var gap: CGFloat = 2

    var body: some View {
        GeometryReader { geometry in
            let maxValue = max(values.max() ?? 0, 1)
            let peak = TrendPeak.index(values)

            HStack(alignment: .bottom, spacing: gap) {
                ForEach(values.indices, id: \.self) { index in
                    let ratio = max(0, min(1, values[index] / maxValue))
                    RoundedRectangle(cornerRadius: 1)
                        .fill(index == peak ? tint : tint.opacity(0.45))
                        .frame(height: max(1.5, geometry.size.height * ratio))
                        .frame(maxWidth: .infinity)
                }
            }
            .frame(width: geometry.size.width, height: geometry.size.height, alignment: .bottom)
        }
    }
}

/// 趋势峰值：柱列与文字说明共用同一套定位，避免两处算出不同的小时。
enum TrendPeak {
    static func index(_ values: [Double]) -> Int? {
        guard let maxValue = values.max(), maxValue > 0 else { return nil }
        return values.firstIndex(of: maxValue)
    }

    static func hourText(_ point: TrendPoint) -> String {
        let hour = Calendar.current.component(.hour, from: point.pointDate)
        return String(format: "%02d:00", hour)
    }
}

/// 峰值说明：`峰值 12:00 │ 4.2万`。
struct TrendPeakCaption: View {
    let trend: [TrendPoint]

    var body: some View {
        if let peak = trend.max(by: { $0.totalTokens < $1.totalTokens }), peak.totalTokens > 0 {
            HStack(spacing: 5) {
                Text("峰值 \(TrendPeak.hourText(peak))")
                    .foregroundStyle(.tertiary)
                Rectangle()
                    .fill(WD.hairline)
                    .frame(width: 0.5, height: 8)
                Text(TokenFormatter.compact(peak.totalTokens))
                    .foregroundStyle(.secondary)
            }
            .font(WD.mono(9))
            .lineLimit(1)
        }
    }
}

// MARK: - 模型构成

/// 模型排行 = 一条 24 段的构成条 + 三行图例。
///
/// 比三根独立进度条更省高度，也直接回答「今天的请求都被谁吃了」；
/// 第四段之后归到轨道色，不假装只剩三个模型。
struct ModelComposition: View {
    let models: [GroupStat]
    let totalRequests: Int64

    private var shares: [(model: GroupStat, share: Double)] {
        guard totalRequests > 0 else { return [] }
        return models.prefix(3).map {
            ($0, max(0, min(1, Double($0.requests) / Double(totalRequests))))
        }
    }

    var body: some View {
        let shares = self.shares
        VStack(spacing: 6) {
            compositionBar(shares)
                .frame(height: 8)

            if !shares.isEmpty {
                VStack(spacing: 3) {
                    ForEach(Array(shares.enumerated()), id: \.element.model.id) { index, item in
                        legendRow(index: index, item: item)
                    }
                }
            }
        }
    }

    private func compositionBar(_ shares: [(model: GroupStat, share: Double)]) -> some View {
        GeometryReader { geometry in
            let total = min(1, shares.reduce(0) { $0 + $1.share })
            let remainder = max(0, 1 - total)
            let count = shares.count + (remainder > 0.005 ? 1 : 0)
            let gap: CGFloat = 2
            let usable = max(0, geometry.size.width - gap * CGFloat(max(0, count - 1)))

            HStack(spacing: gap) {
                ForEach(Array(shares.enumerated()), id: \.element.model.id) { index, item in
                    RoundedRectangle(cornerRadius: 1)
                        .fill(tint(index))
                        .frame(width: max(1, usable * item.share))
                }
                if remainder > 0.005 {
                    RoundedRectangle(cornerRadius: 1)
                        .fill(WD.track)
                        .frame(width: max(1, usable * remainder))
                }
                Spacer(minLength: 0)
            }
        }
    }

    private func legendRow(index: Int, item: (model: GroupStat, share: Double)) -> some View {
        HStack(spacing: 5) {
            RoundedRectangle(cornerRadius: 1)
                .fill(tint(index))
                .frame(width: 5, height: 5)

            Text(item.model.name)
                .font(WD.captionFont)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)

            Spacer(minLength: 4)

            Text(TokenFormatter.compact(item.model.requests) + " 次")
                .font(WD.mono(9))
                .foregroundStyle(.tertiary)
                .lineLimit(1)

            Text(String(format: "%.0f%%", item.share * 100))
                .font(WD.mono(10, weight: .semibold))
                .foregroundStyle(.secondary)
                .frame(width: 30, alignment: .trailing)
                .lineLimit(1)
        }
        .frame(height: 13)
    }

    /// 排行靠前的段用同一色相的深浅，不引入新的语义色。
    private func tint(_ index: Int) -> Color {
        switch index {
        case 0: return WD.flow
        case 1: return WD.flow.opacity(0.62)
        default: return WD.flow.opacity(0.34)
        }
    }
}

// MARK: - 渠道余额（单行 chip，尽量少占垂直空间）

struct ChannelChip: View {
    let balance: ChannelBalance

    var body: some View {
        HStack(spacing: 4) {
            RoundedRectangle(cornerRadius: 1)
                .fill(balance.ok ? WD.brand : Color.secondary.opacity(0.4))
                .frame(width: 5, height: 5)

            // 渠道名优先：要认出「哪一家」，截断了就没意义；金额靠缩字号让位（见下）
            Text(balance.channelName)
                .font(WD.captionFont)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                // 尾部截断：渠道名多以后缀区分（…-Claude / …-Go），中间截断会只剩前后各三个字母
                .truncationMode(.tail)
                .layoutPriority(1)

            Text(balanceValue)
                .font(WD.mono(10, weight: .semibold))
                .monospacedDigit()
                .lineLimit(1)
                .minimumScaleFactor(0.6)
        }
    }

    /// Go 额度按「本月剩余百分比」展示；其余按上游原币种金额。
    private var balanceValue: String {
        if let usage = balance.usage {
            return balance.ok ? "月剩 \(QuotaFormatter.remaining(usage.monthly))" : "—"
        }
        guard let info = balance.balance else { return "—" }
        return MoneyFormatter.formatBalance(info.total, currency: info.currency)
    }
}

// MARK: - 空状态

/// 连不上服务时的引导。
///
/// Widget 与主 App 无法共享配置容器（ad-hoc 签名下 App Groups 不可用），
/// 正常情况下由主 App 在本机回环端点供数，取不到时才需要手填地址。
struct NoDataView: View {
    var body: some View {
        VStack(spacing: 5) {
            Image(systemName: "antenna.radiowaves.left.and.right.slash")
                .font(.system(size: 18))
                .foregroundStyle(.tertiary)

            Text("无法连接 XTokenHub")
                .font(WD.labelFont)
                .fontWeight(.medium)

            Text("请确认主 App 正在运行")
                .font(WD.captionFont)
                .foregroundStyle(.tertiary)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

// MARK: - 峰谷状态行

/// 峰谷状态单行：状态灯 + 峰/谷 + 生效输入/输出价（每百万）+ 切换倒计时。
/// Small/Medium 省略模型名，Large 展示（多模型附 +N）。
/// 时段与倒计时一律按传入时刻计算（时间线在切换点有条目，到点自动翻状态）。
struct PeakStatusRow: View {
    let lead: XTokenHubEntry.PeakLead
    let date: Date
    var showsModel = false
    var extraCount = 0

    private var tint: Color {
        lead.period == .peak ? .orange : WD.brand
    }

    var body: some View {
        HStack(spacing: 4) {
            RoundedRectangle(cornerRadius: 1)
                .fill(tint)
                .frame(width: 5, height: 5)

            Text(lead.period == .peak ? "峰" : "谷")
                .font(WD.mono(9, weight: .semibold))
                .foregroundStyle(tint)

            if showsModel {
                Text(lead.price.model)
                    .font(WD.captionFont)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                if extraCount > 0 {
                    Text("+\(extraCount)")
                        .font(WD.mono(9))
                        .foregroundStyle(.tertiary)
                }
            }

            Spacer(minLength: 4)

            Text(ratesText)
                .font(WD.mono(11, weight: .semibold))
                .lineLimit(1)
                .minimumScaleFactor(0.7)

            if let next = lead.next {
                Text("\(peakCountdown(from: date, to: next.at))后转\(next.to == .peak ? "峰" : "谷")")
                    .font(WD.mono(9))
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
        }
        .frame(height: 13)
    }

    /// 生效输入/输出价（每百万，行自身币种）。带 `!H` / `W` 记号的规则按主角自带的年历判定。
    private var ratesText: String {
        let rates = lead.price.effectiveRates(at: date, calendar: lead.calendar)
        return MoneyFormatter.formatPerMillion(perToken: rates.input, currency: lead.price.displayCurrency)
            + "/" + MoneyFormatter.formatPerMillion(perToken: rates.output, currency: lead.price.displayCurrency)
    }
}
