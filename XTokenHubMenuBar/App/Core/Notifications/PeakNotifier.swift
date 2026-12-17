import Foundation
import UserNotifications

/// 峰谷切换通知调度器:为配置了时段价的模型预排未来 2 次切换的本地通知。
///
/// - 双向都提醒(转高峰 / 转空闲),正文带生效费率,转空闲附折扣;
/// - 同一时刻切入同一时段的多个模型合并为一条通知(例如同一模型同时配了官方/Go 计划价目),
///   避免到点连续弹多条;
/// - 每次价目刷新后整批重排:先撤销上一轮(已调度标识符清单持久化,跨启动也能撤销),
///   再按「切换时刻 + 目标时段」的固定标识符添加;
/// - 本地通知只能由主 App 发(Widget 无 App Groups,不能代发),主 App 常驻时生效。
@MainActor
final class PeakNotifier {
    /// 通知标识前缀与已调度清单的存储键(系统不提供枚举待发通知,撤销依赖自己的清单)。
    private static let idPrefix = "peak."
    private static let idsKey = "peakNotifyScheduledIDs"

    /// 一条合并后的切换计划:同一时刻切入同一时段的模型共用一条通知。
    struct PlannedSwitch: Equatable, Sendable {
        let at: Date
        let to: PricePeriod
        var prices: [ModelPrice]
    }

    private let center = UNUserNotificationCenter.current()

    /// 请求通知授权;返回错误文案(nil = 成功或此前已授权),设置页展示。
    func requestAuthorizationIfNeeded() async -> String? {
        do {
            let granted = try await center.requestAuthorization(options: [.alert])
            if granted { return nil }
            let status = await center.notificationSettings().authorizationStatus
            if status == .authorized || status == .provisional { return nil }
            return "系统通知已被拒绝,请在 系统设置 → 通知 中开启本应用"
        } catch {
            return error.localizedDescription
        }
    }

    /// 撤销全部峰谷待发通知(开关关闭/价目为空)。
    func cancelAll() async {
        let ids = UserDefaults.standard.stringArray(forKey: Self.idsKey) ?? []
        if !ids.isEmpty {
            center.removePendingNotificationRequests(withIdentifiers: ids)
        }
        UserDefaults.standard.set([String](), forKey: Self.idsKey)
    }

    /// 按价目重排通知(幂等)。开关开启时由 HubStore 在每次价目刷新后调用。
    /// `calendar` 供规则的 `!H` / `W` 记号判定节假日(切换点推算同口径)。
    func reschedule(_ prices: [ModelPrice], calendar: HolidayCalendar) async {
        await cancelAll()
        guard !prices.isEmpty else { return }

        let plans = Self.planSwitches(prices: prices, calendar: calendar, now: Date())
        var ids: [String] = []
        for plan in plans {
            let content = UNMutableNotificationContent()
            let text = Self.notificationContent(
                prices: plan.prices,
                switchingTo: plan.to,
                at: plan.at,
                calendar: calendar
            )
            content.title = text.title
            content.body = text.body
            content.threadIdentifier = Self.idPrefix + plan.to.rawValue

            let id = "\(Self.idPrefix)\(Int(plan.at.timeIntervalSince1970)).\(plan.to.rawValue)"
            let trigger = UNTimeIntervalNotificationTrigger(
                timeInterval: max(1, plan.at.timeIntervalSinceNow),
                repeats: false
            )
            do {
                try await center.add(UNNotificationRequest(identifier: id, content: content, trigger: trigger))
                ids.append(id)
            } catch {
                // 单条失败不阻断其余通知
            }
        }
        UserDefaults.standard.set(ids, forKey: Self.idsKey)
    }

    /// 收集每个模型未来 2 次切换,并按「切换时刻 + 目标时段」合并。
    ///
    /// 未来 2 次切换足以覆盖一个工作日的午休/收盘两跳,重排前不会耗尽。
    /// 多个模型规则相同时(如 `deepseek-flash` 与 `deepseek-v4.1-flash`),
    /// 同一时刻只会产生一条计划,到点只弹一条通知。
    nonisolated static func planSwitches(
        prices: [ModelPrice],
        calendar: HolidayCalendar,
        now: Date
    ) -> [PlannedSwitch] {
        var plans: [PlannedSwitch] = []
        var indexByKey: [String: Int] = [:]
        for price in prices {
            guard let rule = price.peakRule else { continue }
            var cursor = now
            for _ in 0..<2 {
                guard let next = rule.nextSwitch(after: cursor, calendar: calendar) else { break }
                let key = "\(Int(next.at.timeIntervalSince1970))-\(next.to.rawValue)"
                if let index = indexByKey[key] {
                    plans[index].prices.append(price)
                } else {
                    indexByKey[key] = plans.count
                    plans.append(PlannedSwitch(at: next.at, to: next.to, prices: [price]))
                }
                cursor = next.at
            }
        }
        return plans.sorted { $0.at < $1.at }
    }

    /// 通知文案(纯函数,单测覆盖)。费率按切换时刻的生效口径计算(含空闲回退)。
    nonisolated static func notificationContent(price: ModelPrice, switchingTo period: PricePeriod, at date: Date, calendar: HolidayCalendar? = nil) -> (title: String, body: String) {
        notificationContent(prices: [price], switchingTo: period, at: date, calendar: calendar)
    }

    /// 合并通知文案(纯函数,单测覆盖)。
    ///
    /// - 单模型:保持原有格式「`模型` 转入时段」;
    /// - 多模型:标题给数量,正文列出模型名;费率完全一致时只展示一份费率,
    ///   费率不同(或币种不同)时逐模型列出,避免误读。
    nonisolated static func notificationContent(
        prices: [ModelPrice],
        switchingTo period: PricePeriod,
        at date: Date,
        calendar: HolidayCalendar? = nil
    ) -> (title: String, body: String) {
        guard let first = prices.first else { return ("", "") }
        if prices.count == 1 {
            let title = "\(first.model) 转入\(period.label)"
            let body = rateLine(price: first, switchingTo: period, at: date, calendar: calendar)
            return (title, body)
        }

        let title = "\(prices.count) 个模型转入\(period.label)"
        let names = prices.map(\.model).joined(separator: "、")
        let detailedLines = prices.map { price in
            "\(price.model)：" + rateLine(price: price, switchingTo: period, at: date, calendar: calendar)
        }
        let uniqueRates = Set(prices.map { rateLine(price: $0, switchingTo: period, at: date, calendar: calendar) })
        if uniqueRates.count == 1, let shared = uniqueRates.first {
            return (title, "\(names)\n\(shared)")
        }
        return (title, detailedLines.joined(separator: "\n"))
    }

    /// 单个模型在切换时刻的费率文案(输入/输出,转空闲附折扣)。
    nonisolated private static func rateLine(
        price: ModelPrice,
        switchingTo period: PricePeriod,
        at date: Date,
        calendar: HolidayCalendar?
    ) -> String {
        let rates = price.effectiveRates(at: date, calendar: calendar)
        var body = "输入 \(MoneyFormatter.formatPerMillion(perToken: rates.input, currency: price.displayCurrency))/M"
            + " · 输出 \(MoneyFormatter.formatPerMillion(perToken: rates.output, currency: price.displayCurrency))/M"
        if period == .offPeak, let discount = price.offPeakDiscountPercent {
            body += "(省 \(discount)%)"
        }
        return body
    }
}
