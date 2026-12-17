import Foundation
import Testing
@testable import XTokenHubMenuBar

struct CodexTOMLTests {
    @Test func updatesAllowlistedFieldsAndPreservesUnknownContent() throws {
        let original = """
        # 用户注释必须保留
        model = "gpt-original"
        model_provider = "openai"
        model_context_window = 128000 # 原始上下文
        approval_policy = "on-request"

        [mcp_servers.context7]
        command = "npx"
        env = { TOKEN = "do-not-touch" }

        [profiles.review]
        model = "review-model"
        """
        let fallback = CodexTOML.originalTopLines(from: original)
        let edit = try CodexTOML.apply(CodexTOML.Selection(
            providerID: "xtokenhub-abc123",
            providerName: "XTokenHub",
            baseURL: "http://127.0.0.1:9192/v1",
            model: "acme-one",
            settings: .init(
                contextWindow: 200000,
                reasoningEffort: "medium",
                reasoningSummary: "concise",
                verbosity: "high"
            ),
            fallbackLines: fallback
        ), to: original)

        #expect(edit.content.contains("# 用户注释必须保留"))
        #expect(edit.content.contains("approval_policy = \"on-request\""))
        #expect(edit.content.contains("[mcp_servers.context7]"))
        #expect(edit.content.contains("env = { TOKEN = \"do-not-touch\" }"))
        #expect(edit.content.contains("[profiles.review]"))
        #expect(CodexTOML.topLevelValue("model", in: edit.content) == "acme-one")
        #expect(CodexTOML.topLevelValue("model_provider", in: edit.content) == "xtokenhub-abc123")
        #expect(CodexTOML.topLevelValue("model_context_window", in: edit.content) == "200000")
        #expect(edit.content.contains("model_context_window = 200000 # 原始上下文"))
        #expect(edit.content.contains("command = \"/usr/bin/security\""))
        #expect(edit.content.contains("find-generic-password"))
        #expect(!edit.content.contains("sk-xt-"))
    }

    @Test func baseApplyRestoresOriginalOptionalFields() throws {
        let original = """
        model = "old"
        model_provider = "openai"
        model_context_window = 128000
        model_reasoning_effort = "low"
        """
        let fallback = CodexTOML.originalTopLines(from: original)
        let optimized = try CodexTOML.apply(CodexTOML.Selection(
            providerID: "xtokenhub-one", providerName: "XTokenHub",
            baseURL: "http://localhost/v1", model: "model-a",
            settings: .init(contextWindow: 400000, reasoningEffort: "high"),
            fallbackLines: fallback
        ), to: original)
        let base = try CodexTOML.apply(CodexTOML.Selection(
            providerID: "xtokenhub-one", providerName: "XTokenHub",
            baseURL: "http://localhost/v1", model: "model-b",
            settings: .init(), fallbackLines: fallback
        ), to: optimized.content)
        #expect(CodexTOML.topLevelValue("model", in: base.content) == "model-b")
        #expect(CodexTOML.topLevelValue("model_context_window", in: base.content) == "128000")
        #expect(CodexTOML.topLevelValue("model_reasoning_effort", in: base.content) == "low")
    }

    @Test func configStoreBacksUpAndDetectsExternalEdit() throws {
        let directory = try temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let config = directory.appending(path: "config.toml")
        try Data("model = \"original\"\nmodel_provider = \"openai\"\n\n[mcp_servers.x]\ncommand = \"x\"\n".utf8)
            .write(to: config)
        let store = CodexConfigStore(directory: directory)
        let first = try store.apply(
            providerID: "provider-one", providerName: "XTokenHub",
            baseURL: "http://localhost/v1", model: "model-a", settings: .init()
        )
        #expect(first.backupURL != nil)
        #expect(FileManager.default.fileExists(atPath: first.backupURL!.path))

        let current = try String(contentsOf: config, encoding: .utf8)
        let edited = current.replacingOccurrences(of: "model = \"model-a\"", with: "model = \"manual-edit\"")
        try Data(edited.utf8).write(to: config)

        #expect(throws: CodexTOML.EditError.managedConflict("当前模型配置")) {
            try store.apply(
                providerID: "provider-one", providerName: "XTokenHub",
                baseURL: "http://localhost/v1", model: "model-b", settings: .init()
            )
        }
        let forced = try store.apply(
            providerID: "provider-one", providerName: "XTokenHub",
            baseURL: "http://localhost/v1", model: "model-b", settings: .init(), force: true
        )
        #expect(forced.backupURL != nil)
        #expect(try String(contentsOf: config, encoding: .utf8).contains("model = \"model-b\""))
    }

    @Test func supportsMultipleProvidersRestoreAndProtectedDeletion() throws {
        let directory = try temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let config = directory.appending(path: "config.toml")
        try Data("model = \"original\"\nmodel_provider = \"openai\"\n".utf8).write(to: config)
        let store = CodexConfigStore(directory: directory)
        _ = try store.apply(
            providerID: "one", providerName: "One", baseURL: "http://one/v1",
            model: "one-model", settings: .init()
        )
        _ = try store.apply(
            providerID: "two", providerName: "Two", baseURL: "http://two/v1",
            model: "two-model", settings: .init()
        )
        _ = try store.apply(
            providerID: "one", providerName: "One", baseURL: "http://one/v1",
            model: "one-model-2", settings: .init()
        )
        let switched = try String(contentsOf: config, encoding: .utf8)
        #expect(switched.contains("[model_providers.one]"))
        #expect(switched.contains("[model_providers.two]"))
        #expect(CodexTOML.topLevelValue("model", in: switched) == "one-model-2")

        #expect(throws: CodexConfigStore.StoreError.activeProvider) {
            try store.removeProvider(providerID: "one")
        }
        try store.removeProvider(providerID: "two")
        #expect(!CodexTOML.removeProvider("two", from: try String(contentsOf: config, encoding: .utf8))
            .contains("[model_providers.two]"))

        _ = try store.restore()
        let restored = try String(contentsOf: config, encoding: .utf8)
        #expect(CodexTOML.topLevelValue("model", in: restored) == "original")
        #expect(CodexTOML.topLevelValue("model_provider", in: restored) == "openai")
        #expect(CodexTOML.topLevelValue("model_context_window", in: restored) == nil)
        #expect(CodexTOML.topLevelValue("model_reasoning_effort", in: restored) == nil)
    }

    @Test func acceptsLegacyTopFingerprintWhenCatalogKeyWasAdded() throws {
        let directory = try temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let configURL = directory.appending(path: "config.toml")
        let initial = """
        model = "deepseek-flash"
        model_provider = "xtokenhub-old"
        model_catalog_json = "\(directory.appending(path: "model-catalog.local.json").path)"
        """
        try Data(initial.utf8).write(to: configURL)
        let registry: [String: Any] = [
            "providers": [:],
            "originalTopLines": [:],
            "capturedOriginal": false,
            "activeTopFingerprint": CodexTOML.legacyTopFingerprint(of: initial),
        ]
        try JSONSerialization.data(withJSONObject: registry)
            .write(to: directory.appending(path: ".xtokenhub-menubar-registry.json"))

        let store = CodexConfigStore(directory: directory)
        _ = try store.apply(
            providerID: "xtokenhub-old",
            providerName: "XTokenHub",
            baseURL: "http://127.0.0.1:9192/v1",
            model: "hy4-flash",
            settings: .init()
        )
        let updated = try String(contentsOf: configURL, encoding: .utf8)
        #expect(store.loadRegistry().activeTopFingerprint == CodexTOML.topFingerprint(of: updated))
    }

    @Test func rejectsReservedAndInvalidProviderIDs() {
        let selection = CodexTOML.Selection(
            providerID: "openai", providerName: "Fake", baseURL: "http://x/v1",
            model: "m", settings: .init(), fallbackLines: [:]
        )
        #expect(throws: CodexTOML.EditError.reservedProviderID("openai")) {
            try CodexTOML.apply(selection, to: "")
        }
        #expect(!CodexTOML.validProviderID("bad id"))
        #expect(CodexTOML.validProviderID("xtokenhub-custom-123"))
    }

    @Test func decodesPlanWithoutMistakingCredentialForConfig() throws {
        let json = """
        {"plan_version":1,"instance_id":"i","provider_id":"xtokenhub-abc",
        "provider_name":"XTokenHub","base_url":"http://localhost/v1","model":"m",
        "optimized":true,"settings":{"context_window":200000,"reasoning_effort":"medium",
        "reasoning_summary":"concise","verbosity":"high"},
        "models":[{"model":"hy4-flash","display_name":"Hy4 flash",
        "context_window":1048576,"max_output_tokens":65536,
        "supported_reasoning_levels":["none","high"]}],
        "credential":{"key_id":7,"key":"sk-xt-secret"}}
        """
        let plan = try JSONDecoder().decode(CodexApplyPlan.self, from: Data(json.utf8))
        #expect(plan.planVersion == 1)
        #expect(plan.settings.contextWindow == 200000)
        #expect(plan.models?.first?.model == "hy4-flash")
        #expect(plan.models?.first?.maxOutputTokens == 65536)
        #expect(plan.credential.key == "sk-xt-secret")
    }

    private func temporaryDirectory() throws -> URL {
        let url = FileManager.default.temporaryDirectory
            .appending(path: "codex-menu-tests-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        return url
    }
}
