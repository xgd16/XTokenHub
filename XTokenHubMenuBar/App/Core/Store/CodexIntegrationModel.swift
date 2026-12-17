import Foundation
import Observation

/// 菜单栏 Codex 集成的状态机：服务端注册、钥匙串、沙盒目录授权、本机三方供应商和研究任务。
@MainActor
@Observable
final class CodexIntegrationModel {
    private enum Keys {
        static let installationID = "codexIntegrationInstallationID"
        static let localProviders = "codexLocalProviders"
    }

    private enum RetryTarget: Equatable {
        case web
        case local(UUID)
    }

    private(set) var directoryGranted = false
    private(set) var directoryLabel = "尚未授权"
    private(set) var applying = false
    private(set) var restoring = false
    private(set) var researchingProviderID: UUID?
    private(set) var lastMessage = ""
    private(set) var conflictMessage = ""
    private(set) var providers: [LocalCodexProvider] = []

    private var retryTarget: RetryTarget?

    init() {
        providers = Self.loadProviders()
        refreshDirectoryState()
    }

    var hasConflict: Bool { !conflictMessage.isEmpty && retryTarget != nil }

    func authorizeDirectory() {
        do {
            let url = try CodexDirectoryGrant.authorize()
            directoryGranted = true
            directoryLabel = displayPath(url)
            clearFeedback()
            lastMessage = "已授权 Codex 配置目录；后续应用默认配置不再弹文件选择器"
        } catch {
            report(error)
        }
    }

    func refreshDirectoryState() {
        guard CodexDirectoryGrant.hasGrant else {
            directoryGranted = false
            directoryLabel = "尚未授权"
            return
        }
        do {
            let path = try CodexDirectoryGrant.withAccess { $0.path }
            directoryGranted = true
            directoryLabel = path.replacingOccurrences(
                of: FileManager.default.homeDirectoryForCurrentUser.path,
                with: "~"
            )
        } catch {
            directoryGranted = false
            directoryLabel = "授权已失效，请重新选择"
        }
    }

    /// 从当前 XTokenHub 数据来源领取 Web 默认配置并写入本机 Codex。
    func applyWebDefault(settings: AppSettings, force: Bool = false) async {
        guard directoryGranted else {
            report(CodexDirectoryGrant.GrantError.denied)
            return
        }
        applying = true
        clearFeedback()
        defer { applying = false }
        do {
            let api = CodexAPIClient(baseURL: settings.httpBaseURL)
            let plan = try await api.enroll(CodexEnrollRequest(
                baseURL: settings.selectedSource.urlString,
                supportedPlanVersions: [1],
                installationID: installationID()
            ))
            guard plan.planVersion == 1 else {
                throw IntegrationError.unsupportedPlan(plan.planVersion)
            }
            guard CodexTOML.validProviderID(plan.providerID) else {
                throw IntegrationError.invalidProviderID
            }
            try CodexDirectoryGrant.withAccess { directory in
                try CodexConfigStore(directory: directory).validate(providerID: plan.providerID, force: force)
            }
            let previousKey = try? CodexKeychain.read(account: plan.providerID)
            try CodexKeychain.save(plan.credential.key, account: plan.providerID)
            let outcome: CodexConfigStore.ApplyOutcome
            do {
                outcome = try CodexDirectoryGrant.withAccess { directory in
                    try CodexConfigStore(directory: directory).apply(
                        providerID: plan.providerID,
                        providerName: plan.providerName,
                        baseURL: plan.baseURL,
                        model: plan.model,
                        settings: plan.settings,
                        catalogModels: plan.models ?? [],
                        force: force
                    )
                }
            } catch {
                if let previousKey = previousKey ?? nil {
                    try? CodexKeychain.save(previousKey, account: plan.providerID)
                } else {
                    CodexKeychain.delete(account: plan.providerID)
                }
                throw error
            }
            retryTarget = nil
            lastMessage = applyMessage(
                prefix: "已应用 Web 默认配置：\(plan.providerName) / \(plan.model)",
                optimized: outcome.optimized,
                catalogModelCount: outcome.catalogModelCount
            )
        } catch {
            handle(error, retry: .web)
        }
    }

    func restoreOriginal() {
        guard directoryGranted else {
            report(CodexDirectoryGrant.GrantError.denied)
            return
        }
        restoring = true
        clearFeedback()
        defer { restoring = false }
        do {
            let backup = try CodexDirectoryGrant.withAccess { directory in
                try CodexConfigStore(directory: directory).restore()
            }
            retryTarget = nil
            lastMessage = "已恢复首次接管前的 Codex 模型选择"
                + (backup.map { "；写入前备份：\($0.lastPathComponent)" } ?? "")
        } catch {
            report(error)
        }
    }

    func forceManagedOverwrite(settings: AppSettings) async {
        switch retryTarget {
        case .web:
            await applyWebDefault(settings: settings, force: true)
        case .local(let id):
            await applyLocalProvider(id: id, force: true)
        case nil:
            break
        }
    }

    /// 新三方供应商只保存名称、Base URL、模型和钥匙串引用；任何字段都不上传服务端。
    func addProvider(name: String, baseURL: String, apiKey: String, model: String, docsURL: String) throws {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let model = model.trimmingCharacters(in: .whitespacesAndNewlines)
        let key = apiKey.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, !model.isEmpty, !key.isEmpty else {
            throw IntegrationError.invalidProvider("名称、模型和 API Key 都不能为空")
        }
        let normalized = try normalizeBaseURL(baseURL)
        var provider = LocalCodexProvider(name: name, baseURL: normalized, model: model, docsURL: docsURL.trimmingCharacters(in: .whitespacesAndNewlines))
        try CodexKeychain.save(key, account: provider.providerID)
        provider.proposal = nil
        providers.append(provider)
        saveProviders()
        clearFeedback()
        lastMessage = "已添加本机供应商 \(name)；密钥只保存在 macOS 钥匙串"
    }

    /// 使用用户输入但尚未保存的凭据尝试读取 `/v1/models`；不要求成功才能手工填模型。
    func fetchModels(baseURL: String, apiKey: String) async throws -> [String] {
        let base = try normalizeBaseURL(baseURL)
        guard var components = URLComponents(string: base) else { throw IntegrationError.invalidProvider("Base URL 无效") }
        components.path += "/models"
        guard let url = components.url else { throw IntegrationError.invalidProvider("模型清单地址无效") }
        var request = URLRequest(url: url)
        request.timeoutInterval = 15
        request.setValue("Bearer \(apiKey.trimmingCharacters(in: .whitespacesAndNewlines))", forHTTPHeaderField: "Authorization")
        let (data, response) = try await URLSession.shared.data(for: request)
        if let http = response as? HTTPURLResponse, !(200..<300).contains(http.statusCode) {
            throw IntegrationError.remote("模型接口 HTTP \(http.statusCode)")
        }
        struct Payload: Decodable {
            struct Model: Decodable { var id: String }
            var data: [Model]
        }
        let payload = try JSONDecoder().decode(Payload.self, from: data)
        let ids = payload.data.map(\.id).filter { !$0.isEmpty }.sorted()
        guard !ids.isEmpty else { throw IntegrationError.remote("接口没有返回模型") }
        return ids
    }

    func removeProvider(id: UUID) {
        guard let provider = providers.first(where: { $0.id == id }) else { return }
        do {
            guard directoryGranted else {
                throw CodexDirectoryGrant.GrantError.denied
            }
            _ = try CodexDirectoryGrant.withAccess { directory in
                try CodexConfigStore(directory: directory).removeProvider(providerID: provider.providerID)
            }
            CodexKeychain.delete(account: provider.providerID)
            providers.removeAll { $0.id == id }
            saveProviders()
            clearFeedback()
            lastMessage = "已删除 \(provider.name)"
        } catch {
            report(error)
        }
    }

    func applyLocalProvider(id: UUID, force: Bool = false) async {
        guard directoryGranted else {
            report(CodexDirectoryGrant.GrantError.denied)
            return
        }
        guard let provider = providers.first(where: { $0.id == id }) else { return }
        applying = true
        clearFeedback()
        defer { applying = false }
        do {
            let settings = provider.proposal?.planSettings ?? CodexPlanSettings()
            let outcome = try CodexDirectoryGrant.withAccess { directory in
                try CodexConfigStore(directory: directory).apply(
                    providerID: provider.providerID,
                    providerName: provider.name,
                    baseURL: provider.baseURL,
                    model: provider.model,
                    settings: settings,
                    force: force
                )
            }
            retryTarget = nil
            lastMessage = applyMessage(
                prefix: "已切换到本机供应商 \(provider.name) / \(provider.model)",
                optimized: outcome.optimized
            )
        } catch {
            handle(error, retry: .local(id))
        }
    }

    /// 服务端 Agent 使用 Web 已保存的默认模型，但这里只发送公开的供应商名、模型和文档地址。
    func researchProvider(id: UUID, settings: AppSettings) async {
        guard researchingProviderID == nil else { return }
        guard let index = providers.firstIndex(where: { $0.id == id }) else { return }
        let provider = providers[index]
        researchingProviderID = id
        clearFeedback()
        defer { researchingProviderID = nil }
        do {
            let api = CodexAPIClient(baseURL: settings.httpBaseURL)
            var job = try await api.researchPublic(CodexResearchRequest(
                provider: provider.name,
                model: provider.model,
                docsURL: provider.docsURL
            ))
            while job.status == "queued" || job.status == "running" {
                try await Task.sleep(for: .seconds(1.5))
                job = try await api.researchJob(id: job.id)
            }
            guard job.status == "succeeded", let result = job.result else {
                throw IntegrationError.remote(job.error ?? "研究任务未成功")
            }
            guard let current = providers.firstIndex(where: { $0.id == id }) else { return }
            providers[current].proposal = result
            providers[current].researchSummary = job.progress
            saveProviders()
            lastMessage = "已取得 \(provider.model) 的研究建议；检查来源和冲突后可应用于 Codex"
        } catch {
            report(error)
        }
    }

    private func handle(_ error: Error, retry: RetryTarget) {
        if let editError = error as? CodexTOML.EditError,
           case .managedConflict = editError {
            retryTarget = retry
            conflictMessage = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription
        } else {
            report(error)
        }
    }

    private func report(_ error: Error) {
        retryTarget = nil
        conflictMessage = ""
        lastMessage = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription
    }

    private func clearFeedback() {
        lastMessage = ""
        conflictMessage = ""
        retryTarget = nil
    }

    private func applyMessage(prefix: String, optimized: Bool, catalogModelCount: Int = 0) -> String {
        let catalog = catalogModelCount > 0 ? "，已同步 \(catalogModelCount) 个已审核模型到本地目录" : ""
        return "\(prefix)\(catalog)；\(optimized ? "包含已审核优化项" : "仅应用基础配置")。请新建 Codex 会话；如仍显示旧模型，请重启 Codex。"
    }

    private func normalizeBaseURL(_ raw: String) throws -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard var components = URLComponents(string: trimmed),
              let scheme = components.scheme?.lowercased(),
              ["http", "https"].contains(scheme),
              components.host != nil,
              components.query == nil,
              components.fragment == nil else {
            throw IntegrationError.invalidProvider("Base URL 必须是无查询参数的 HTTP(S) 地址")
        }
        var path = components.path
        while path.hasSuffix("/") { path.removeLast() }
        if path.hasSuffix("/responses") {
            path.removeLast("/responses".count)
        }
        if !path.hasSuffix("/v1") { path += "/v1" }
        components.path = path
        guard let value = components.string else { throw IntegrationError.invalidProvider("Base URL 无效") }
        return value
    }

    private func installationID() -> String {
        if let existing = UserDefaults.standard.string(forKey: Keys.installationID) { return existing }
        let created = UUID().uuidString.lowercased()
        UserDefaults.standard.set(created, forKey: Keys.installationID)
        return created
    }

    private func saveProviders() {
        if let data = try? JSONEncoder().encode(providers) {
            UserDefaults.standard.set(data, forKey: Keys.localProviders)
        }
    }

    private static func loadProviders() -> [LocalCodexProvider] {
        guard let data = UserDefaults.standard.data(forKey: Keys.localProviders),
              let providers = try? JSONDecoder().decode([LocalCodexProvider].self, from: data) else {
            return []
        }
        return providers
    }

    private func displayPath(_ url: URL) -> String {
        url.path.replacingOccurrences(of: FileManager.default.homeDirectoryForCurrentUser.path, with: "~")
    }
}

private enum IntegrationError: LocalizedError {
    case unsupportedPlan(Int)
    case invalidProviderID
    case invalidProvider(String)
    case remote(String)

    var errorDescription: String? {
        switch self {
        case .unsupportedPlan(let version): "菜单栏不支持 Codex 配置计划 v\(version)"
        case .invalidProviderID: "服务端返回了无效的 provider ID"
        case .invalidProvider(let message), .remote(let message): message
        }
    }
}
