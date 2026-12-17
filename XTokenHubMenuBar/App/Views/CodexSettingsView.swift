import SwiftUI

/// 菜单栏内的 Codex 模型中心：Web 默认配置、目录授权、本机三方供应商和恢复。
struct CodexSettingsView: View {
    @Environment(AppSettings.self) private var settings
    @State private var model = CodexIntegrationModel()
    @State private var showingAddProvider = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Codex 模型配置")
                        .font(.title2.weight(.semibold))
                    Text("服务端策展模型信息，本机只合并受管配置；密钥始终进入 macOS 钥匙串。")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button("完成") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding(20)
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    directorySection
                    if model.hasConflict {
                        conflictSection
                    }
                    feedback
                    localProvidersSection
                }
                .padding(20)
            }
        }
        .frame(width: 720, height: 720)
        .sheet(isPresented: $showingAddProvider) {
            AddLocalProviderSheet(model: model)
                .environment(settings)
        }
    }

    private var directorySection: some View {
        GroupBox {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 10) {
                    Image(systemName: model.directoryGranted ? "folder.badge.checkmark" : "folder.badge.questionmark")
                        .font(.title2)
                        .foregroundStyle(model.directoryGranted ? .green : .orange)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(model.directoryGranted ? "已授权 Codex 配置目录" : "先授权 Codex 用户配置目录")
                            .font(.headline)
                        Text(model.directoryLabel)
                            .font(.caption.monospaced())
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                    Spacer()
                    Button(model.directoryGranted ? "重新授权…" : "选择 ~/.codex…") {
                        model.authorizeDirectory()
                    }
                }
                Text("菜单栏保留 App Sandbox，只获得你明确选择的目录。应用只修改用户级 config.toml；不会写项目配置。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                HStack {
                    Button {
                        Task { await model.applyWebDefault(settings: settings) }
                    } label: {
                        Label("应用 Web 默认配置", systemImage: "arrow.down.to.line.compact")
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(!model.directoryGranted || model.applying)

                    if model.applying { ProgressView().controlSize(.small) }
                    Spacer()
                    Button("恢复首次接管前选择") {
                        model.restoreOriginal()
                    }
                    .disabled(!model.directoryGranted || model.restoring)
                }
                Text("应用会写入默认连接，并把所有已审核且可调用的模型合并进本地 Codex 模型目录；请完全退出并重启 Codex，模型选择器即可看到这些模型。配置只采用固定白名单字段。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .padding(8)
        } label: {
            Label("Web 默认配置", systemImage: "globe")
        }
    }

    private var conflictSection: some View {
        GroupBox {
            VStack(alignment: .leading, spacing: 10) {
                Label("检测到外部修改", systemImage: "exclamationmark.triangle.fill")
                    .font(.headline)
                    .foregroundStyle(.orange)
                Text(model.conflictMessage)
                    .font(.callout)
                Text("为保护你后来手工编辑的 Codex 配置，本次没有写入。确认可以接管当前受管字段后再覆盖；写入前仍会生成备份。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Button("确认覆盖受管配置") {
                    Task { await model.forceManagedOverwrite(settings: settings) }
                }
                .buttonStyle(.bordered)
            }
            .padding(6)
        }
    }

    @ViewBuilder
    private var feedback: some View {
        if !model.lastMessage.isEmpty {
            Label(model.lastMessage, systemImage: "info.circle")
                .font(.callout)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 4)
                .textSelection(.enabled)
        }
    }

    private var localProvidersSection: some View {
        GroupBox {
            VStack(alignment: .leading, spacing: 12) {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("本机三方供应商")
                            .font(.headline)
                        Text("只接受 OpenAI Responses API + Bearer 认证。Base URL 和 Key 不上传到 XTokenHub。")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button {
                        showingAddProvider = true
                    } label: {
                        Label("添加供应商", systemImage: "plus")
                    }
                }
                if model.providers.isEmpty {
                    ContentUnavailableView {
                        Label("还没有本机供应商", systemImage: "shippingbox")
                    } description: {
                        Text("添加后可用 Web 已保存的默认模型研究公开资料，再作为独立 Codex provider 应用。")
                    }
                    .frame(maxWidth: .infinity, minHeight: 150)
                } else {
                    ForEach(model.providers) { provider in
                        LocalProviderCard(provider: provider, model: model, settings: settings)
                    }
                }
            }
            .padding(8)
        } label: {
            Label("独立 Provider", systemImage: "shippingbox")
        }
    }
}

private struct LocalProviderCard: View {
    let provider: LocalCodexProvider
    let model: CodexIntegrationModel
    let settings: AppSettings

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(provider.name)
                            .font(.headline)
                        Text("本机")
                            .font(.caption2)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(.quaternary, in: Capsule())
                    }
                    Text("\(provider.model) · \(provider.baseURL)")
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
                Spacer()
                if model.researchingProviderID == provider.id {
                    ProgressView().controlSize(.small)
                }
                Button("研究") {
                    Task { await model.researchProvider(id: provider.id, settings: settings) }
                }
                .disabled(model.researchingProviderID != nil)
                Button("应用于 Codex") {
                    Task { await model.applyLocalProvider(id: provider.id) }
                }
                .buttonStyle(.borderedProminent)
                .disabled(!model.directoryGranted || model.applying)
                Button(role: .destructive) {
                    model.removeProvider(id: provider.id)
                } label: {
                    Image(systemName: "trash")
                }
                .help("删除本机供应商与钥匙串密钥")
            }
            if let proposal = provider.proposal {
                Divider()
                if let summary = provider.researchSummary, !summary.isEmpty {
                    Text(summary)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }
                HStack(spacing: 12) {
                    infoPill("上下文", proposal.contextWindow.map { "\($0)" } ?? "未确认")
                    infoPill("推理", proposal.recommendedReasoningEffort ?? "未确认")
                    infoPill("摘要", proposal.recommendedReasoningSummary ?? "未确认")
                    infoPill("详略", proposal.recommendedVerbosity ?? "未确认")
                    infoPill("冲突", "\(proposal.conflicts?.count ?? 0)")
                    infoPill("来源", "\(proposal.sources?.count ?? 0)")
                    Spacer()
                }
                if let conflicts = proposal.conflicts, !conflicts.isEmpty {
                    Label(conflicts.joined(separator: "；"), systemImage: "exclamationmark.triangle")
                        .font(.caption)
                        .foregroundStyle(.orange)
                        .lineLimit(3)
                }
                if let unknowns = proposal.unknowns, !unknowns.isEmpty {
                    Label("未确认：\(unknowns.prefix(3).joined(separator: "；"))", systemImage: "questionmark.circle")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
                if let sources = proposal.sources, !sources.isEmpty {
                    DisclosureGroup("查看研究来源") {
                        VStack(alignment: .leading, spacing: 4) {
                            ForEach(sources, id: \.url) { source in
                                if let url = URL(string: source.url) {
                                    Link(source.title.isEmpty ? source.url : source.title, destination: url)
                                        .font(.caption)
                                }
                            }
                        }
                        .padding(.top, 4)
                    }
                    .font(.caption)
                }
            } else {
                Text("尚未研究：可直接应用基础 provider/model；或让服务端 Agent 用 AnySearch 研究公开资料。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(12)
        .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: 12))
    }

    private func infoPill(_ label: String, _ value: String) -> some View {
        HStack(spacing: 4) {
            Text(label).foregroundStyle(.secondary)
            Text(value).monospacedDigit()
        }
        .font(.caption)
        .padding(.horizontal, 7)
        .padding(.vertical, 3)
        .background(.quaternary, in: Capsule())
    }
}

private struct AddLocalProviderSheet: View {
    @Environment(AppSettings.self) private var settings
    @Environment(\.dismiss) private var dismiss
    let model: CodexIntegrationModel

    @State private var name = ""
    @State private var baseURL = ""
    @State private var apiKey = ""
    @State private var modelID = ""
    @State private var docsURL = ""
    @State private var fetchedModels: [String] = []
    @State private var fetching = false
    @State private var errorMessage = ""

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("添加本机供应商")
                        .font(.title3.weight(.semibold))
                    Text("仅支持 OpenAI Responses API 与 Authorization: Bearer Key。")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
            }
            .padding(20)
            Divider()
            Form {
                Section("公开标识") {
                    TextField("供应商名称", text: $name, prompt: Text("例如 Acme AI"))
                    TextField("模型 ID", text: $modelID, prompt: Text("例如 acme-reasoner-2"))
                    TextField("官方文档地址（可选）", text: $docsURL, prompt: Text("https://docs.example/models/…"))
                }
                Section("连接与凭据（只保存在本机）") {
                    TextField("Base URL", text: $baseURL, prompt: Text("https://api.example.com/v1"))
                    SecureField("API Key", text: $apiKey)
                    HStack {
                        Button {
                            Task { await fetchModels() }
                        } label: {
                            Label("尝试读取 /models", systemImage: "arrow.down.circle")
                        }
                        .disabled(fetching || baseURL.trimmingCharacters(in: .whitespaces).isEmpty || apiKey.isEmpty)
                        if fetching { ProgressView().controlSize(.small) }
                        Spacer()
                    }
                    if !fetchedModels.isEmpty {
                        Picker("从接口选择", selection: $modelID) {
                            ForEach(fetchedModels, id: \.self) { id in
                                Text(id).tag(id)
                            }
                        }
                    }
                }
                if !errorMessage.isEmpty {
                    Section {
                        Label(errorMessage, systemImage: "exclamationmark.triangle")
                            .foregroundStyle(.red)
                    }
                }
            }
            .formStyle(.grouped)
            Divider()
            HStack {
                Text("研究时服务端只收到名称、模型 ID 与官方文档地址。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Spacer()
                Button("取消") { dismiss() }
                Button("添加") { add() }
                    .buttonStyle(.borderedProminent)
                    .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty
                        || baseURL.trimmingCharacters(in: .whitespaces).isEmpty
                        || apiKey.trimmingCharacters(in: .whitespaces).isEmpty
                        || modelID.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(20)
        }
        .frame(width: 560, height: 570)
    }

    private func fetchModels() async {
        fetching = true
        errorMessage = ""
        defer { fetching = false }
        do {
            fetchedModels = try await model.fetchModels(baseURL: baseURL, apiKey: apiKey)
            if let first = fetchedModels.first { modelID = first }
        } catch {
            fetchedModels = []
            errorMessage = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription
        }
    }

    private func add() {
        do {
            try model.addProvider(
                name: name,
                baseURL: baseURL,
                apiKey: apiKey,
                model: modelID,
                docsURL: docsURL
            )
            dismiss()
        } catch {
            errorMessage = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription
        }
    }
}
