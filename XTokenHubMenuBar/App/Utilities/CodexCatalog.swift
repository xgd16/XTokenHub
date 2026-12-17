import Foundation

struct CodexCatalogSyncOutcome: Equatable, Sendable {
    var modelCount: Int
    var catalogURL: URL
    var backupURL: URL?
}

enum CodexCatalogError: LocalizedError, Equatable {
    case invalidCatalog(String)
    case noTemplate

    var errorDescription: String? {
        switch self {
        case .invalidCatalog(let reason):
            "本地 Codex 模型目录格式无法合并：\(reason)"
        case .noTemplate:
            "找不到可复用的 Codex 模型模板；请先让 Codex 生成一次模型缓存"
        }
    }
}

/// 把服务端已审核的 XTokenHub 模型合并进 Codex 的 `model_catalog_json`。
/// 既有的非受管条目与模板字段会保留，避免替换掉用户自己的模型目录。
struct CodexCatalogStore: Sendable {
    static let defaultCatalogName = "model-catalog.local.json"

    let directory: URL
    let backupDirectory: URL

    init(directory: URL) {
        self.directory = directory
        backupDirectory = directory.appending(path: ".xtokenhub-menubar-backups")
    }

    var defaultCatalogURL: URL {
        directory.appending(path: Self.defaultCatalogName)
    }

    func configuredCatalogURL(in config: String) -> URL? {
        guard let raw = CodexTOML.topLevelValue("model_catalog_json", in: config)?
            .trimmingCharacters(in: .whitespacesAndNewlines),
            !raw.isEmpty else {
            return nil
        }
        let expanded = (raw as NSString).expandingTildeInPath
        if expanded.hasPrefix("/") {
            return URL(fileURLWithPath: expanded)
        }
        return directory.appending(path: expanded)
    }

    func sync(
        models: [CodexCatalogModel],
        defaultModel: String,
        previousManagedSlugs: [String],
        requestedURL: URL? = nil
    ) throws -> CodexCatalogSyncOutcome {
        guard !models.isEmpty else {
            return CodexCatalogSyncOutcome(modelCount: 0, catalogURL: requestedURL ?? defaultCatalogURL, backupURL: nil)
        }
        let catalogURL = requestedURL ?? defaultCatalogURL
        let existingData = try? Data(contentsOf: catalogURL)
        var root = try loadRoot(existingData: existingData)
        var entries = root["models"] as? [[String: Any]] ?? []
        if entries.isEmpty {
            entries = try loadCacheTemplate()
        }
        guard let template = chooseTemplate(entries: entries, models: models, defaultModel: defaultModel) else {
            throw CodexCatalogError.noTemplate
        }

        let incomingSlugs = Set(models.map(\.model))
        let previousManaged = Set(previousManagedSlugs)
        entries.removeAll { entry in
            guard let slug = entry["slug"] as? String else { return false }
            return previousManaged.contains(slug) && !incomingSlugs.contains(slug)
        }

        for (priority, model) in models.enumerated() {
            let entry = makeEntry(model: model, template: template, priority: priority)
            if let index = entries.firstIndex(where: { ($0["slug"] as? String) == model.model }) {
                entries[index] = entry
            } else {
                entries.append(entry)
            }
        }
        root["models"] = entries

        let output = try JSONSerialization.data(withJSONObject: root, options: [.prettyPrinted, .sortedKeys])
        var backupURL: URL?
        if let existingData {
            backupURL = try writeBackup(existingData)
        } else {
            try FileManager.default.createDirectory(
                at: catalogURL.deletingLastPathComponent(),
                withIntermediateDirectories: true
            )
        }
        try output.write(to: catalogURL, options: .atomic)
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: catalogURL.path)
        return CodexCatalogSyncOutcome(
            modelCount: incomingSlugs.count,
            catalogURL: catalogURL,
            backupURL: backupURL
        )
    }

    private func loadRoot(existingData: Data?) throws -> [String: Any] {
        if let existingData {
            guard let object = try JSONSerialization.jsonObject(with: existingData) as? [String: Any] else {
                throw CodexCatalogError.invalidCatalog("顶层必须是对象")
            }
            guard object["models"] == nil || object["models"] is [[String: Any]] else {
                throw CodexCatalogError.invalidCatalog("models 必须是数组")
            }
            return object
        }
        return ["models": []]
    }

    private func loadCacheTemplate() throws -> [[String: Any]] {
        let cacheURL = directory.appending(path: "models_cache.json")
        guard let data = try? Data(contentsOf: cacheURL),
              let root = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              let models = root["models"] as? [[String: Any]],
              !models.isEmpty else {
            throw CodexCatalogError.noTemplate
        }
        return models
    }

    private func chooseTemplate(
        entries: [[String: Any]],
        models: [CodexCatalogModel],
        defaultModel: String
    ) -> [String: Any]? {
        if let entry = entries.first(where: { ($0["slug"] as? String) == defaultModel }) {
            return entry
        }
        for model in models {
            if let entry = entries.first(where: { ($0["slug"] as? String) == model.model }) {
                return entry
            }
        }
        return entries.first
    }

    private func makeEntry(
        model: CodexCatalogModel,
        template: [String: Any],
        priority: Int
    ) -> [String: Any] {
        var entry = template
        entry["slug"] = model.model
        entry["display_name"] = displayName(model)
        entry["description"] = description(model)
        entry["visibility"] = "list"
        entry["supported_in_api"] = true
        entry["priority"] = priority
        if let context = model.contextWindow, context > 0 {
            entry["context_window"] = context
            entry["max_context_window"] = context
        }

        let supported = (model.supportedReasoningLevels ?? [])
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }
            .filter { !$0.isEmpty }
            .reduce(into: [String]()) { result, level in
                if !result.contains(level) { result.append(level) }
            }
        let requestedDefault = model.defaultReasoningLevel?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased() ?? ""
        if !supported.isEmpty {
            entry["supported_reasoning_levels"] = supported.map { level in
                ["effort": level, "description": reasoningDescription(level)]
            }
            entry["default_reasoning_level"] = supported.contains(requestedDefault) ? requestedDefault : supported[0]
        } else if !requestedDefault.isEmpty {
            entry["supported_reasoning_levels"] = [[
                "effort": requestedDefault,
                "description": reasoningDescription(requestedDefault),
            ]]
            entry["default_reasoning_level"] = requestedDefault
        }
        return entry
    }

    private func displayName(_ model: CodexCatalogModel) -> String {
        let base = model.displayName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? model.model
            : model.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        if base.localizedCaseInsensitiveContains("xtokenhub") {
            return base
        }
        return "\(base) (XTokenHub)"
    }

    private func description(_ model: CodexCatalogModel) -> String {
        if let provided = model.description?.trimmingCharacters(in: .whitespacesAndNewlines), !provided.isEmpty {
            return provided
        }
        var parts = ["由 XTokenHub 转发"]
        if let context = model.contextWindow {
            parts.append("上下文窗口 \(context)")
        }
        if let output = model.maxOutputTokens {
            parts.append("最大输出 \(output)")
        }
        return parts.joined(separator: "，") + "。"
    }

    private func reasoningDescription(_ effort: String) -> String {
        switch effort {
        case "none": "No reasoning"
        case "minimal": "Minimal reasoning depth"
        case "low": "Fast responses with lighter reasoning"
        case "medium": "Balances speed and reasoning depth for everyday tasks"
        case "high": "Greater reasoning depth for complex problems"
        case "xhigh": "Extra high reasoning depth for complex problems"
        case "max": "Maximum reasoning depth for the hardest problems"
        case "ultra": "Maximum reasoning with automatic task delegation"
        default: effort
        }
    }

    private func writeBackup(_ data: Data) throws -> URL {
        let fileManager = FileManager.default
        try fileManager.createDirectory(at: backupDirectory, withIntermediateDirectories: true)
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyyMMdd-HHmmss-SSS"
        let filename = "catalog-\(formatter.string(from: Date()))-\(UUID().uuidString.prefix(6)).json"
        let url = backupDirectory.appending(path: filename)
        try data.write(to: url, options: .atomic)
        try? fileManager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        return url
    }
}
