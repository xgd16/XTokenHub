import Foundation

/// OpenCode Go 额度展示辅助(与 Web 端 utils/quota.ts 同口径)。
enum QuotaFormatter {
    /// 某窗口剩余百分比,保留一位小数(整数时省略)。
    static func remaining(_ meter: QuotaMeter) -> String {
        percentText(meter.remaining)
    }

    static func percentText(_ remaining: Double) -> String {
        remaining < 10 ? String(format: "%.1f%%", remaining) : "\(Int(remaining.rounded()))%"
    }

    /// 三窗口摘要:月 96% · 周 95% · 5h 100%。
    static func windowSummary(_ info: QuotaInfo) -> String {
        "月 \(remaining(info.monthly)) · 周 \(remaining(info.weekly)) · 5h \(remaining(info.rolling))"
    }

    /// 额度摘要的最紧剩余百分比(决定色调)。
    static func tightestRemaining(_ info: QuotaInfo) -> Double {
        min(info.monthly.remaining, min(info.weekly.remaining, info.rolling.remaining))
    }

    /// 主模型剩余可调用次数。
    static func callsText(_ estimate: QuotaEstimate?) -> String {
        guard let estimate, estimate.remainingCalls > 0 else { return "—" }
        return "≈ " + callsValue(estimate) + " 次"
    }

    /// 主模型剩余 token。
    static func tokensText(_ estimate: QuotaEstimate?) -> String {
        guard let estimate, estimate.remainingTokens > 0 else { return "—" }
        return tokensValue(estimate) + " tokens"
    }

    /// 纯数值（磁贴/大数字用，无“次”后缀）。
    static func callsValue(_ estimate: QuotaEstimate?) -> String {
        guard let estimate, estimate.remainingCalls > 0 else { return "—" }
        return TokenFormatter.compact(estimate.remainingCalls)
    }

    static func tokensValue(_ estimate: QuotaEstimate?) -> String {
        guard let estimate, estimate.remainingTokens > 0 else { return "—" }
        return TokenFormatter.compact(estimate.remainingTokens)
    }

    static func usdValue(_ estimate: QuotaEstimate?) -> String {
        guard let estimate else { return "—" }
        return String(format: "$%.2f", estimate.remainingUSD)
    }

    /// 预计可用天数：一年以上不再给具体数字（避免“4491 天”这种无意义读数）。
    static func daysText(_ estimate: QuotaEstimate?) -> String {
        guard let estimate, estimate.remainingDays > 0 else { return "—" }
        if estimate.remainingDays >= 365 { return "1 年+" }
        return String(format: "%.0f 天", estimate.remainingDays)
    }

    /// 窗口重置时间：5h 只显示时刻，周/月显示 MM-dd HH:mm。
    /// 不用 `.formatted(.dateTime…)`：它跟随系统区域，中文界面里会冒出 "Nov 23 at 08:00"。
    static func resetText(_ iso: String, short: Bool = false) -> String {
        guard let date = HubDate.parseRFC3339(iso) else { return "—" }
        let c = Calendar.current.dateComponents([.month, .day, .hour, .minute], from: date)
        guard let hour = c.hour, let minute = c.minute else { return "—" }
        if short {
            return String(format: "%02d:%02d", hour, minute)
        }
        guard let month = c.month, let day = c.day else { return "—" }
        return String(format: "%02d-%02d %02d:%02d", month, day, hour, minute)
    }

    /// 当前最先触发的限流窗口。
    static func bindingLabel(_ window: String?) -> String {
        switch window {
        case "weekly": return "周窗口"
        case "rolling": return "5 小时窗口"
        default: return "本月额度"
        }
    }

    /// 菜单栏渠道行的紧凑文案。
    static func compactText(_ entry: ChannelBalance?) -> String {
        guard let entry else { return "查询中…" }
        guard entry.ok else { return "查询失败" }
        if let info = entry.usage {
            let calls = callsText(entry.estimate)
            return "月剩 \(remaining(info.monthly)) · \(calls)"
        }
        if let info = entry.balance {
            return MoneyFormatter.formatBalance(info.total, currency: info.currency)
        }
        return "—"
    }

    /// 悬浮详情(多行)。
    static func helpText(_ entry: ChannelBalance?) -> String {
        guard let entry else { return "额度查询中…" }
        guard entry.supported else { return "该渠道不支持余额/额度查询" }
        guard entry.ok else { return entry.error ?? "查询失败" }
        if let info = entry.usage {
            var lines = [
                "已用:月 \(Int(info.monthly.percent.rounded()))% · 周 \(Int(info.weekly.percent.rounded()))% · 5h \(Int(info.rolling.percent.rounded()))%",
                "本月重置:\(info.monthly.resetsAt)",
            ]
            if let est = entry.estimate {
                lines.append("主模型:\(est.model)")
                lines.append("本月剩余:$\(String(format: "%.2f", est.remainingUSD)) · \(callsText(est))")
                lines.append("当前窗口可调用:\(est.limited ? "已限流" : TokenFormatter.compact(est.windowCalls) + " 次")")
                if est.samples > 0 {
                    lines.append("估算:近 7 天 \(est.samples) 次调用 · 单次约 \(TokenFormatter.compact(est.avgTokensPerCall)) tokens")
                }
                if let note = est.note, !note.isEmpty { lines.append(note) }
            } else if let note = info.catalogError, !note.isEmpty {
                lines.append("目录拉取失败:\(note)")
            }
            return lines.joined(separator: "\n")
        }
        guard let info = entry.balance else { return "—" }
        var lines = [
            "总额 " + MoneyFormatter.formatBalance(info.total, currency: info.currency),
            "赠金 " + MoneyFormatter.formatBalance(info.granted, currency: info.currency),
            "充值 " + MoneyFormatter.formatBalance(info.toppedUp, currency: info.currency),
        ]
        if !info.isAvailable {
            lines.append("账户当前无可用于 API 调用的余额")
        }
        return lines.joined(separator: "\n")
    }
}

extension QuotaInfo {
    /// 档位展示名（go / go-plus / go-teams）。
    var planLabel: String {
        switch plan {
        case "go-plus": return "Go Plus"
        case "go-teams": return "Go Teams"
        default: return "Go"
        }
    }
}
