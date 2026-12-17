import AppKit
import Foundation

/// 菜单栏 App 保持沙盒。首次使用由用户通过系统面板选择 Codex 用户配置目录，
/// 之后用 app-scope security bookmark 访问；任何文件写入都只在该授权目录内。
@MainActor
enum CodexDirectoryGrant {
    private static let defaultsKey = "codexConfigDirectoryBookmark"

    enum GrantError: LocalizedError {
        case cancelled
        case denied
        case stale

        var errorDescription: String? {
            switch self {
            case .cancelled: "未授权 Codex 配置目录"
            case .denied: "无法访问已授权的 Codex 配置目录，请重新授权"
            case .stale: "Codex 配置目录授权已失效，请重新授权"
            }
        }
    }

    static var hasGrant: Bool {
        UserDefaults.standard.data(forKey: defaultsKey) != nil
    }

    static func authorize() throws -> URL {
        let panel = NSOpenPanel()
        panel.title = "授权 Codex 配置目录"
        panel.message = "请选择 ~/.codex 目录。菜单栏应用只会修改其中的 config.toml 和自有备份/登记文件。"
        panel.prompt = "授权此目录"
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.showsHiddenFiles = true
        panel.directoryURL = FileManager.default.homeDirectoryForCurrentUser
        guard panel.runModal() == .OK, let url = panel.url else { throw GrantError.cancelled }
        let bookmark = try url.bookmarkData(
            options: [.withSecurityScope],
            includingResourceValuesForKeys: nil,
            relativeTo: nil
        )
        UserDefaults.standard.set(bookmark, forKey: defaultsKey)
        return url
    }

    static func withAccess<T>(_ body: (URL) throws -> T) throws -> T {
        guard let data = UserDefaults.standard.data(forKey: defaultsKey) else {
            throw GrantError.denied
        }
        var stale = false
        let url: URL
        do {
            url = try URL(
                resolvingBookmarkData: data,
                options: [.withSecurityScope],
                relativeTo: nil,
                bookmarkDataIsStale: &stale
            )
        } catch {
            throw GrantError.stale
        }
        guard url.startAccessingSecurityScopedResource() else { throw GrantError.denied }
        defer { url.stopAccessingSecurityScopedResource() }
        if stale,
           let refreshed = try? url.bookmarkData(
               options: [.withSecurityScope],
               includingResourceValuesForKeys: nil,
               relativeTo: nil
           ) {
            UserDefaults.standard.set(refreshed, forKey: defaultsKey)
        }
        return try body(url)
    }

    static func forget() {
        UserDefaults.standard.removeObject(forKey: defaultsKey)
    }
}
