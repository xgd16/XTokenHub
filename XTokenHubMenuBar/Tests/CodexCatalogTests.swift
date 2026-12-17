import Foundation
import Testing
@testable import XTokenHubMenuBar

struct CodexCatalogTests {
    @Test func catalogSyncMergesApprovedModelsAndPreservesUnmanagedEntries() throws {
        let directory = try temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let catalogURL = directory.appending(path: "model-catalog.local.json")
        let root: [String: Any] = [
            "models": [
                baseEntry(slug: "keep-me", displayName: "Keep Me", priority: 9),
                baseEntry(slug: "old-managed", displayName: "Old Managed", priority: 8),
            ],
        ]
        try JSONSerialization.data(withJSONObject: root, options: [.prettyPrinted, .sortedKeys])
            .write(to: catalogURL)

        let store = CodexCatalogStore(directory: directory)
        let first = try store.sync(
            models: [
                CodexCatalogModel(
                    model: "deepseek-flash",
                    displayName: "DeepSeek-V4.1-Flash",
                    description: "官方模型目录",
                    contextWindow: 1_048_576,
                    maxOutputTokens: 393_216,
                    defaultReasoningLevel: "high",
                    supportedReasoningLevels: ["low", "high", "max"]
                ),
                CodexCatalogModel(
                    model: "hy4-flash",
                    displayName: "Hy4 flash",
                    description: nil,
                    contextWindow: 1_048_576,
                    maxOutputTokens: 65_536,
                    defaultReasoningLevel: nil,
                    supportedReasoningLevels: ["none", "high"]
                ),
            ],
            defaultModel: "deepseek-flash",
            previousManagedSlugs: ["old-managed"],
            requestedURL: catalogURL
        )
        #expect(first.modelCount == 2)
        #expect(first.backupURL != nil)

        let models = try readModels(catalogURL)
        #expect(models.contains { $0["slug"] as? String == "keep-me" })
        #expect(!models.contains { $0["slug"] as? String == "old-managed" })
        let hy4 = try #require(models.first { $0["slug"] as? String == "hy4-flash" })
        #expect(hy4["display_name"] as? String == "Hy4 flash (XTokenHub)")
        #expect(hy4["context_window"] as? Int == 1_048_576)
        #expect(hy4["max_context_window"] as? Int == 1_048_576)
        #expect(hy4["default_reasoning_level"] as? String == "none")
        #expect(hy4["priority"] as? Int == 1)
        let levels = try #require(hy4["supported_reasoning_levels"] as? [[String: Any]])
        #expect(levels.map { $0["effort"] as? String } == ["none", "high"])

        _ = try store.sync(
            models: [
                CodexCatalogModel(
                    model: "deepseek-flash",
                    displayName: "DeepSeek-V4.1-Flash",
                    description: nil,
                    contextWindow: 1_048_576,
                    maxOutputTokens: nil,
                    defaultReasoningLevel: "high",
                    supportedReasoningLevels: ["high"]
                ),
            ],
            defaultModel: "deepseek-flash",
            previousManagedSlugs: ["hy4-flash", "deepseek-flash"],
            requestedURL: catalogURL
        )
        let afterRemoval = try readModels(catalogURL)
        #expect(afterRemoval.contains { $0["slug"] as? String == "keep-me" })
        #expect(!afterRemoval.contains { $0["slug"] as? String == "hy4-flash" })
    }

    @Test func configStoreAddsCatalogPathAndRestoresOriginalSelection() throws {
        let directory = try temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let configURL = directory.appending(path: "config.toml")
        try Data("model = \"original\"\nmodel_provider = \"openai\"\n".utf8).write(to: configURL)
        let cache: [String: Any] = [
            "models": [baseEntry(slug: "template", displayName: "Template", priority: 0)],
        ]
        try JSONSerialization.data(withJSONObject: cache)
            .write(to: directory.appending(path: "models_cache.json"))

        let store = CodexConfigStore(directory: directory)
        let outcome = try store.apply(
            providerID: "xtokenhub-test",
            providerName: "XTokenHub",
            baseURL: "http://127.0.0.1:9192/v1",
            model: "hy4-flash",
            settings: .init(contextWindow: 1_048_576),
            catalogModels: [
                CodexCatalogModel(
                    model: "hy4-flash",
                    displayName: "Hy4 flash",
                    description: nil,
                    contextWindow: 1_048_576,
                    maxOutputTokens: 65_536,
                    defaultReasoningLevel: nil,
                    supportedReasoningLevels: ["none", "high"]
                ),
            ]
        )
        #expect(outcome.catalogModelCount == 1)
        let config = try String(contentsOf: configURL, encoding: .utf8)
        #expect(config.contains("model_catalog_json = \"\(directory.appending(path: "model-catalog.local.json").path)\""))
        let models = try readModels(directory.appending(path: "model-catalog.local.json"))
        #expect(models.contains { $0["slug"] as? String == "hy4-flash" })
        #expect(store.loadRegistry().catalogSlugs == ["hy4-flash"])

        _ = try store.restore()
        let restored = try String(contentsOf: configURL, encoding: .utf8)
        #expect(CodexTOML.topLevelValue("model_catalog_json", in: restored) == nil)
    }

    private func baseEntry(slug: String, displayName: String, priority: Int) -> [String: Any] {
        [
            "slug": slug,
            "display_name": displayName,
            "description": "user model",
            "visibility": "list",
            "supported_in_api": true,
            "priority": priority,
            "context_window": 64_000,
            "max_context_window": 64_000,
            "default_reasoning_level": "medium",
            "supported_reasoning_levels": [
                ["effort": "medium", "description": "Medium"],
            ],
            "model_messages": [
                "instructions_template": "Preserve this template for new catalog entries.",
            ],
        ]
    }

    private func readModels(_ url: URL) throws -> [[String: Any]] {
        let data = try Data(contentsOf: url)
        let root = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
        return try #require(root["models"] as? [[String: Any]])
    }

    private func temporaryDirectory() throws -> URL {
        let url = FileManager.default.temporaryDirectory
            .appending(path: "codex-catalog-tests-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        return url
    }
}
