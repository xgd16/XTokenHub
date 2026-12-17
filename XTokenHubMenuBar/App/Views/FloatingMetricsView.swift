import AppKit
import SwiftUI

/// 置顶悬浮窗:把一部分指标从菜单栏分流出来,给刘海屏腾出顶部宽度。
///
/// 两种形态共用浮窗指标与窗口位置:
/// - `.card` 两列迷你统计卡(默认);
/// - `.bar` 紧凑摘要条,约 30pt 高,只露两个核心读数与必要的状态微标。
///
/// 窗口本身透明、后面没有第二层系统玻璃,所以两种形态都用 `.regular` 档位保证壁纸上的可读性。
/// 单击切换完整面板(展开/收起),拖动移动位置;右键菜单提供样式切换与设置等操作。
struct FloatingMetricsView: View {
    @Environment(HubStore.self) private var store
    @Environment(AppSettings.self) private var settings

    /// 单击卡片、紧凑条或卡片右上角按钮:打开或收起完整面板。
    let onToggleDashboard: () -> Void
    /// 右键菜单「打开完整面板」:总是打开/置前(不因已打开而收起)。
    let onOpenDashboard: () -> Void
    /// 紧凑条内容宽度随读数/状态微标变化时,请控制器重新量窗口尺寸。
    let onNeedsRefit: () -> Void

    var body: some View {
        if settings.floatingMetrics.contains(.peakStatus) {
            // 峰谷状态随时间翻转,但 Observation 不会因时间流逝刷新:30s 局部重算一次。
            TimelineView(.periodic(from: .now, by: 30)) { context in
                content(now: context.date)
            }
        } else {
            content(now: Date())
        }
    }

    @ViewBuilder
    private func content(now: Date) -> some View {
        let snapshot = SurfaceMetricSnapshot(store: store, settings: settings, now: now)
        switch settings.floatingStyle {
        case .card:
            FloatingCardContent(
                snapshot: snapshot,
                items: SurfaceMetrics.items(snapshot, metrics: settings.floatingMetrics),
                style: settings.floatingStyle,
                onToggleDashboard: onToggleDashboard,
                onOpenDashboard: onOpenDashboard,
                onToggleStyle: toggleStyle,
                onOpenSettings: { AppSettingsWindow.open() },
                onResetPosition: { settings.onResetFloatingPosition?() },
                onHide: { settings.setFloatingWindowVisible(false) }
            )
        case .bar:
            let readings = SurfaceMetrics.barReadings(snapshot, metrics: settings.floatingMetrics)
            FloatingBarContent(
                snapshot: snapshot,
                metrics: settings.floatingMetrics,
                style: settings.floatingStyle,
                onToggleDashboard: onToggleDashboard,
                onOpenDashboard: onOpenDashboard,
                onToggleStyle: toggleStyle,
                onOpenSettings: { AppSettingsWindow.open() },
                onResetPosition: { settings.onResetFloatingPosition?() },
                onHide: { settings.setFloatingWindowVisible(false) }
            )
            // 紧凑条宽度由摘要决定:主/次读数和位数变化、峰谷微标或活跃流出现时重新量窗口。
            .onChange(of: readings) { _, _ in onNeedsRefit() }
            .onChange(of: snapshot.peak) { _, _ in onNeedsRefit() }
            .onChange(of: snapshot.activeStreams) { _, _ in onNeedsRefit() }
        }
    }

    /// 右键菜单:在统计卡与紧凑条之间切换(设置页也有同一个选项)。
    private func toggleStyle() {
        let next: AppSettings.FloatingStyle = settings.floatingStyle == .card ? .bar : .card
        // 菜单还在跟踪时整棵视图树会被替换,旧菜单的锚点跟着消失,macOS 上会留下一个
        // 内容不再重绘的空窗口。等菜单收起后的下一轮 runloop 再切换。
        DispatchQueue.main.async {
            settings.floatingStyle = next
        }
    }
}

/// 统计卡纯内容视图:只依赖快照与闭包,不碰 Store/UserDefaults,
/// 便于离屏 `fittingSize` 验证两列排版预算。
struct FloatingCardContent: View {
    let snapshot: SurfaceMetricSnapshot
    let items: [StatItem]
    let style: AppSettings.FloatingStyle
    let onToggleDashboard: () -> Void
    let onOpenDashboard: () -> Void
    let onToggleStyle: () -> Void
    let onOpenSettings: () -> Void
    let onResetPosition: () -> Void
    let onHide: () -> Void

    /// 固定宽度:数字位数变化只会让内容缩放,不会让窗口左右跳。
    static let contentWidth: CGFloat = 252
    /// 玻璃外的透明留白,给镜面边缘一点呼吸空间(窗口本身无色)。
    static let outerPadding: CGFloat = 6

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            header
            if items.isEmpty {
                Text("在设置中选择浮窗指标")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 14)
            } else {
                StatGrid(cells: items, columns: 2, variant: .regular, appliesSurface: false)
            }
        }
        .padding(12)
        .frame(width: Self.contentWidth)
        .panelSurface(cornerRadius: 22, variant: .regular)
        .padding(Self.outerPadding)
        // `NSHostingView` 不会把鼠标事件交给 `isMovableByWindowBackground`,
        // 必须用 SwiftUI 手势显式接管;拖动走 `directWindowDrag` 手动移动窗口,
        // 单击(无位移)则切换完整面板。
        .directWindowDrag()
        .onTapGesture { onToggleDashboard() }
        .contextMenu {
            Button("打开完整面板", systemImage: "rectangle.expand.vertical") { onOpenDashboard() }
            Button(style.switchActionTitle, systemImage: style.switchActionSymbol) { onToggleStyle() }
            Button("设置…", systemImage: "gearshape") { onOpenSettings() }
            Divider()
            Button("恢复浮窗默认位置", systemImage: "arrow.uturn.backward") { onResetPosition() }
            Button("隐藏悬浮窗", systemImage: "eye.slash") { onHide() }
        }
    }

    private var header: some View {
        HStack(spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "line.3.horizontal")
                    .font(.system(size: 8, weight: .bold))
                    .foregroundStyle(.tertiary)
                Circle()
                    .fill(snapshot.isOnline ? Color.green : Color.red)
                    .frame(width: 7, height: 7)
                Text(snapshot.sourceName.isEmpty ? "XTokenHub" : snapshot.sourceName)
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                if snapshot.activeStreams > 0 {
                    Label("\(snapshot.activeStreams)", systemImage: "waveform")
                        .font(.caption2)
                        .foregroundStyle(.orange)
                }
                Spacer(minLength: 0)
            }
            .padding(.vertical, 2)

            Button(action: onToggleDashboard) {
                Image(systemName: "rectangle.expand.vertical")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .help("打开 / 收起完整面板")
        }
    }
}

/// 手动拖动窗口,绕开系统的窗口拖拽。
///
/// `NSWindow.performDrag(with:)` 与 SwiftUI 的 `WindowDragGesture` 都把拖动交给窗口服务器:
/// 窗口被拖到屏幕边缘时,系统会把它当成「贴边分屏 / 全屏 / 切换空间」的意图 —— 对常驻浮窗
/// 来说这些全是误触。这里按鼠标的屏幕位移直接 `setFrameOrigin`,系统窗口管理完全没有机会介入;
/// 松手后再把窗口夹回可见区,避免拖丢。
@MainActor
final class WindowDrag {
    private let window: NSWindow
    private let initialOrigin: NSPoint
    private let initialMouse: NSPoint
    /// 是否已经越过拖动阈值(避免手抖把单击当成拖动)。
    private(set) var didMove = false

    init?(window: NSWindow?) {
        guard let window else { return nil }
        self.window = window
        initialOrigin = window.frame.origin
        initialMouse = NSEvent.mouseLocation
    }

    func update() {
        let mouse = NSEvent.mouseLocation
        let dx = mouse.x - initialMouse.x
        let dy = mouse.y - initialMouse.y
        guard didMove || hypot(dx, dy) >= 1 else { return }
        didMove = true
        window.setFrameOrigin(NSPoint(x: initialOrigin.x + dx, y: initialOrigin.y + dy))
    }

    func finish() {
        guard didMove else { return }
        window.setFrame(
            FloatingPlacement.clampedFrame(
                window.frame,
                visibleFrames: NSScreen.screens.map(\.visibleFrame)
            ),
            display: true
        )
    }
}

/// 卡片/紧凑条表面的拖动:手势只负责跟踪鼠标,位移交给 `WindowDrag`,
/// 不触发系统的贴边分屏/全屏。
///
/// 整个表面只保留这一条手势链路:之前标题区另叠了一层 NSView 拖拽条,
/// 点在其上时 SwiftUI 外层的 `.onTapGesture` 与拖拽条的单击回调会同时触发,
/// 一次点击把完整面板「打开又立刻收起」,表现为闪一下消失。
extension View {
    func directWindowDrag() -> some View {
        modifier(DirectWindowDragModifier())
    }
}

private struct DirectWindowDragModifier: ViewModifier {
    @State private var host = WindowHost()
    @State private var drag: WindowDrag?

    func body(content: Content) -> some View {
        content
            // 零号背景视图只用来拿到宿主窗口(手势本身不接触 NSWindow)。
            .background(WindowHostReader(host: host).allowsHitTesting(false))
            .gesture(
                DragGesture(minimumDistance: 2)
                    .onChanged { _ in
                        if drag == nil { drag = WindowDrag(window: host.window) }
                        drag?.update()
                    }
                    .onEnded { _ in
                        drag?.finish()
                        drag = nil
                    }
            )
    }
}

/// 供 SwiftUI 视图弱引用宿主窗口,窗口替换时跟随。
private final class WindowHost {
    weak var window: NSWindow?
}

private struct WindowHostReader: NSViewRepresentable {
    let host: WindowHost

    func makeNSView(context: Context) -> ReaderView {
        let view = ReaderView()
        view.host = host
        return view
    }

    func updateNSView(_ nsView: ReaderView, context: Context) {
        nsView.host = host
    }

    final class ReaderView: NSView {
        var host: WindowHost?

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            host?.window = window
        }
    }
}
