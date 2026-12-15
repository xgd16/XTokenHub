import SwiftUI
import WidgetKit

/// OpenCode Go 额度小组件：三窗口进度、剩余美元、可调用次数/token。
struct OpenCodeGoWidget: Widget {
    let kind = WidgetDataProvider.goWidgetKind

    var body: some WidgetConfiguration {
        AppIntentConfiguration(
            kind: kind,
            intent: OpenCodeGoConfigurationIntent.self,
            provider: OpenCodeGoProvider()
        ) { entry in
            OpenCodeGoWidgetEntryView(entry: entry)
                .containerBackground(.fill.tertiary, for: .widget)
        }
        .configurationDisplayName("OpenCode Go 额度")
        .description("OpenCode Go 订阅的 5 小时 / 周 / 月额度，以及按当前用量估算的可调用次数与 token")
        .supportedFamilies([.systemSmall, .systemMedium, .systemLarge])
    }
}

/// Widget Bundle：总览与 Go 额度两个小组件共用同一个扩展。
@main
struct XTokenHubWidgetBundle: WidgetBundle {
    var body: some Widget {
        XTokenHubWidget()
        OpenCodeGoWidget()
    }
}

/// 按尺寸分发。
struct OpenCodeGoWidgetEntryView: View {
    var entry: OpenCodeGoEntry
    @Environment(\.widgetFamily) var family

    var body: some View {
        switch family {
        case .systemSmall:
            GoSmallView(entry: entry)
        case .systemMedium:
            GoMediumView(entry: entry)
        case .systemLarge:
            GoLargeView(entry: entry)
        default:
            GoSmallView(entry: entry)
        }
    }
}

// MARK: - 预览

#Preview("Go Small", as: .systemSmall) {
    OpenCodeGoWidget()
} timeline: {
    OpenCodeGoEntry.sample()
}

#Preview("Go Medium", as: .systemMedium) {
    OpenCodeGoWidget()
} timeline: {
    OpenCodeGoEntry.sample()
}

#Preview("Go Large", as: .systemLarge) {
    OpenCodeGoWidget()
} timeline: {
    OpenCodeGoEntry.sample()
}
