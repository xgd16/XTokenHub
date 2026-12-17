import CryptoKit
import Foundation

/// 磁盘上的 Codex 用户配置管理器。配置目录由外层沙盒书签授权，纯文件操作便于单测。
struct CodexConfigStore: Sendable {
    struct ProviderRecord: Codable, Equatable, Sendable {
        var providerFingerprint: String
    }

    struct Registry: Codable, Equatable, Sendable {
        var providers: [String: ProviderRecord] = [:]
        var originalTopLines: [String: CodexTOML.OriginalLine] = [:]
        var capturedOriginal = false
        var activeTopFingerprint: String?
        var catalogSlugs: [String]?
    }

    struct ApplyOutcome: Equatable, Sendable {
        var optimized: Bool
        var backupURL: URL?
        var catalogModelCount = 0
        var catalogURL: URL?
    }

    enum StoreError: LocalizedError, Equatable {
        case activeProvider
        case noOriginalSelection
        case configDirectory

        var errorDescription: String? {
            switch self {
            case .activeProvider: "当前正在使用这个 provider，请先切换到其他模型"
            case .noOriginalSelection: "还没有保存可恢复的 Codex 原始选择"
            case .configDirectory: "Codex 配置目录不可用"
            }
        }
    }

    let configURL: URL
    let registryURL: URL
    let backupDirectory: URL

    init(directory: URL) {
        configURL = directory.appending(path: "config.toml")
        registryURL = directory.appending(path: ".xtokenhub-menubar-registry.json")
        backupDirectory = directory.appending(path: ".xtokenhub-menubar-backups")
    }

    func loadRegistry() -> Registry {
        guard let data = try? Data(contentsOf: registryURL),
              let registry = try? JSONDecoder().decode(Registry.self, from: data) else {
            return Registry()
        }
        return registry
    }

    func apply(
        providerID: String,
        providerName: String,
        baseURL: String,
        model: String,
        settings: CodexPlanSettings,
        catalogModels: [CodexCatalogModel] = [],
        force: Bool = false
    ) throws -> ApplyOutcome {
        let config = readConfig()
        var registry = loadRegistry()
        if !registry.capturedOriginal {
            registry.originalTopLines = CodexTOML.originalTopLines(from: config)
            registry.capturedOriginal = true
        } else if registry.originalTopLines["model_catalog_json"] == nil {
            // 旧版登记文件没有记录这个后加的管理键；先记录当前值，恢复时不会误删用户路径。
            let current = CodexTOML.originalTopLines(from: config)["model_catalog_json"]
            registry.originalTopLines["model_catalog_json"] = current ?? CodexTOML.OriginalLine(line: nil)
        }

        try validate(providerID: providerID, config: config, registry: registry, force: force)

        var catalogOutcome: CodexCatalogSyncOutcome?
        var catalogPathForConfig: String?
        if !catalogModels.isEmpty {
            let catalogStore = CodexCatalogStore(directory: configURL.deletingLastPathComponent())
            let existingURL = catalogStore.configuredCatalogURL(in: config)
            let targetURL = existingURL ?? catalogStore.defaultCatalogURL
            catalogOutcome = try catalogStore.sync(
                models: catalogModels,
                defaultModel: model,
                previousManagedSlugs: registry.catalogSlugs ?? [],
                requestedURL: targetURL
            )
            if existingURL != nil {
                catalogPathForConfig = CodexTOML.topLevelValue("model_catalog_json", in: config)
            } else {
                catalogPathForConfig = targetURL.path
            }
        }

        let edit = try CodexTOML.apply(CodexTOML.Selection(
            providerID: providerID,
            providerName: providerName,
            baseURL: baseURL,
            model: model,
            settings: settings,
            catalogPath: catalogPathForConfig,
            fallbackLines: registry.originalTopLines,
            force: force
        ), to: config)
        let backup = try writeConfig(edit.content, previous: config)
        registry.providers[providerID] = .init(providerFingerprint: edit.providerFingerprint)
        registry.activeTopFingerprint = edit.topFingerprint
        if !catalogModels.isEmpty {
            registry.catalogSlugs = catalogModels.map(\.model)
        }
        try saveRegistry(registry)
        return ApplyOutcome(
            optimized: !settings.reasoningEffort.isEmpty || settings.contextWindow != nil,
            backupURL: backup,
            catalogModelCount: catalogOutcome?.modelCount ?? 0,
            catalogURL: catalogOutcome?.catalogURL
        )
    }

    /// 写入前检查外部冲突，供调用方在触碰钥匙串之前先做无副作用预检。
    func validate(providerID: String, force: Bool = false) throws {
        try validate(providerID: providerID, config: readConfig(), registry: loadRegistry(), force: force)
    }

    func restore() throws -> URL? {
        let config = readConfig()
        let registry = loadRegistry()
        guard registry.capturedOriginal else { throw StoreError.noOriginalSelection }
        let restored = CodexTOML.restore(originalLines: registry.originalTopLines, on: config)
        let backup = try writeConfig(restored, previous: config)
        var updated = registry
        updated.activeTopFingerprint = CodexTOML.topFingerprint(of: restored)
        try saveRegistry(updated)
        return backup
    }

    func removeProvider(providerID: String) throws {
        let config = readConfig()
        if CodexTOML.topLevelValue("model_provider", in: config) == providerID {
            throw StoreError.activeProvider
        }
        let updated = CodexTOML.removeProvider(providerID, from: config)
        _ = try writeConfig(updated, previous: config)
        var registry = loadRegistry()
        registry.providers.removeValue(forKey: providerID)
        try saveRegistry(registry)
    }

    private func readConfig() -> String {
        (try? String(contentsOf: configURL, encoding: .utf8)) ?? ""
    }

    private func validate(providerID: String, config: String, registry: Registry, force: Bool) throws {
        if force { return }
        let existingTop = CodexTOML.topFingerprint(of: config)
        let existingProvider = CodexTOML.providerFingerprint(of: config, providerID: providerID)
        if let activeTop = registry.activeTopFingerprint, activeTop != existingTop {
            if activeTop != CodexTOML.legacyTopFingerprint(of: config) {
                throw CodexTOML.EditError.managedConflict("当前模型配置")
            }
        }
        if let record = registry.providers[providerID] {
            if record.providerFingerprint != existingProvider {
                throw CodexTOML.EditError.managedConflict(providerID)
            }
        } else if existingProvider != nil {
            // 不是本应用登记的 provider ID 却已存在：不擅自覆盖。
            throw CodexTOML.EditError.managedConflict(providerID)
        }
    }

    private func writeConfig(_ content: String, previous: String) throws -> URL? {
        let fm = FileManager.default
        let directory = configURL.deletingLastPathComponent()
        try fm.createDirectory(at: directory, withIntermediateDirectories: true)
        var backupURL: URL?
        if !previous.isEmpty {
            try fm.createDirectory(at: backupDirectory, withIntermediateDirectories: true)
            let formatter = DateFormatter()
            formatter.locale = Locale(identifier: "en_US_POSIX")
            formatter.dateFormat = "yyyyMMdd-HHmmss-SSS"
            let candidate = backupDirectory.appending(
                path: "config-\(formatter.string(from: Date()))-\(UUID().uuidString.prefix(6)).toml"
            )
            try Data(previous.utf8).write(to: candidate, options: .atomic)
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: candidate.path)
            backupURL = candidate
        }
        let data = Data(content.utf8)
        try data.write(to: configURL, options: .atomic)
        try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: configURL.path)
        return backupURL
    }

    private func saveRegistry(_ registry: Registry) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        let data = try encoder.encode(registry)
        try data.write(to: registryURL, options: .atomic)
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: registryURL.path)
    }
}
