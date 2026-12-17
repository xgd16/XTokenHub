import AppKit
import SwiftUI

/// 紧凑条状浮窗:状态点 + 最多两个核心读数 + 峰谷/活跃流微标,高度约 30pt。
///
/// 不再把选中的所有指标横着排成第二排菜单栏:
/// Token、花费等高优先级读数优先露出,其余指标放进悬停摘要和完整面板。
/// 整条表面仍可直接拖动,单击打开/收起完整面板。
struct FloatingBarContent: View {
    let snapshot: SurfaceMetricSnapshot
    let metrics: Set<AppSettings.MenuBarMetric>
    let style: AppSettings.FloatingStyle
    let onToggleDashboard: () -> Void
    let onOpenDashboard: () -> Void
    let onToggleStyle: () -> Void
    let onOpenSettings: () -> Void
    let onResetPosition: () -> Void
    let onHide: () -> Void

    /// 玻璃外的透明留白。
    static let outerPadding: CGFloat = 3
    static let cornerRadius: CGFloat = 15

    var body: some View {
        HStack(spacing: 5) {
            Circle()
                .fill(snapshot.isOnline ? Color(red: 0.07, green: 0.72, blue: 0.52) : Color(red: 0.82, green: 0.25, blue: 0.22))
                .frame(width: 6, height: 6)

            HStack(spacing: 6) {
                readingsView
            }
                .opacity(snapshot.isOnline ? 1 : 0.55)

            if let peak = SurfaceMetrics.barPeakBadge(snapshot, metrics: metrics),
               readings.first?.metric != .peakStatus {
                Text(peak)
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(peak == "峰" ? Color.orange : Color(red: 0.07, green: 0.72, blue: 0.52))
                    .opacity(snapshot.isOnline ? 1 : 0.55)
            }

            if snapshot.activeStreams > 0 {
                Rectangle()
                    .fill(Color.primary.opacity(0.11))
                    .frame(width: 0.5, height: 11)
                HStack(spacing: 2) {
                    Image(systemName: "waveform")
                        .font(.system(size: 8.5, weight: .semibold))
                    Text("\(snapshot.activeStreams)")
                        .font(.system(size: 9, weight: .semibold).monospacedDigit())
                        .lineLimit(1)
                        .fixedSize(horizontal: true, vertical: false)
                }
                .foregroundStyle(.orange)
                .fixedSize(horizontal: true, vertical: false)
            }
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 5)
        .panelSurface(cornerRadius: Self.cornerRadius, variant: .regular)
        .padding(Self.outerPadding)
        .contentShape(.rect)
        .directWindowDrag()
        .onTapGesture { onToggleDashboard() }
        .help(SurfaceMetrics.detailedSummary(snapshot, metrics: metrics))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(
            SurfaceMetrics.detailedSummary(snapshot, metrics: metrics)
                .replacingOccurrences(of: "\n", with: ",")
        ))
        .accessibilityAddTraits(.isButton)
        .contextMenu {
            Button("打开完整面板", systemImage: "rectangle.expand.vertical") { onOpenDashboard() }
            Button(style.switchActionTitle, systemImage: style.switchActionSymbol) { onToggleStyle() }
            Button("设置…", systemImage: "gearshape") { onOpenSettings() }
            Divider()
            Button("恢复浮窗默认位置", systemImage: "arrow.uturn.backward") { onResetPosition() }
            Button("隐藏悬浮窗", systemImage: "eye.slash") { onHide() }
        }
    }

    private var readings: [FloatingBarReading] {
        SurfaceMetrics.barReadings(snapshot, metrics: metrics)
    }

    @ViewBuilder
    private var readingsView: some View {
        if readings.isEmpty {
            Text("未选择")
                .font(.system(size: 10, weight: .medium))
                .foregroundStyle(.secondary)
                .lineLimit(1)
        } else {
            ForEach(Array(readings.enumerated()), id: \.element.metric) { index, reading in
                if index > 0 {
                    Rectangle()
                        .fill(Color.primary.opacity(0.11))
                        .frame(width: 0.5, height: 11)
                }
                Text(reading.value)
                    .font(.system(
                        size: index == 0 ? 11.5 : 10.5,
                        weight: index == 0 ? .semibold : .medium
                    ).monospacedDigit())
                    .foregroundStyle(index == 0 ? .primary : .secondary)
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
            }
        }
    }
}
