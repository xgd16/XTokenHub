import Foundation

/// 服务端版本化注册计划。密钥放在独立字段，进入配置存储层后立刻写入钥匙串。
struct CodexApplyPlan: Decodable, Equatable, Sendable {
    var planVersion: Int
    var instanceID: String
    var providerID: String
    var providerName: String
    var baseURL: String
    var model: String
    var optimized: Bool
    var settings: CodexPlanSettings
    var models: [CodexCatalogModel]?
    var credential: CodexCredential

    enum CodingKeys: String, CodingKey {
        case planVersion = "plan_version"
        case instanceID = "instance_id"
        case providerID = "provider_id"
        case providerName = "provider_name"
        case baseURL = "base_url"
        case model, optimized, settings, models, credential
    }
}

/// 服务端下发的已审核模型目录项，菜单栏把它合并进 Codex 的 model_catalog_json。
struct CodexCatalogModel: Decodable, Equatable, Sendable {
    var model: String
    var displayName: String
    var description: String?
    var contextWindow: Int?
    var maxOutputTokens: Int?
    var defaultReasoningLevel: String?
    var supportedReasoningLevels: [String]?

    enum CodingKeys: String, CodingKey {
        case model
        case displayName = "display_name"
        case description
        case contextWindow = "context_window"
        case maxOutputTokens = "max_output_tokens"
        case defaultReasoningLevel = "default_reasoning_level"
        case supportedReasoningLevels = "supported_reasoning_levels"
    }
}

struct CodexPlanSettings: Decodable, Equatable, Sendable {
    var contextWindow: Int?
    var reasoningEffort: String
    var reasoningSummary: String
    var verbosity: String

    enum CodingKeys: String, CodingKey {
        case contextWindow = "context_window"
        case reasoningEffort = "reasoning_effort"
        case reasoningSummary = "reasoning_summary"
        case verbosity
    }

    init(contextWindow: Int? = nil, reasoningEffort: String = "", reasoningSummary: String = "", verbosity: String = "") {
        self.contextWindow = contextWindow
        self.reasoningEffort = reasoningEffort
        self.reasoningSummary = reasoningSummary
        self.verbosity = verbosity
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        contextWindow = try c.decodeIfPresent(Int.self, forKey: .contextWindow)
        reasoningEffort = try c.decodeIfPresent(String.self, forKey: .reasoningEffort) ?? ""
        reasoningSummary = try c.decodeIfPresent(String.self, forKey: .reasoningSummary) ?? ""
        verbosity = try c.decodeIfPresent(String.self, forKey: .verbosity) ?? ""
    }
}

struct CodexCredential: Decodable, Equatable, Sendable {
    var keyID: Int64
    var key: String

    enum CodingKeys: String, CodingKey {
        case keyID = "key_id"
        case key
    }
}

struct CodexEnrollRequest: Encodable, Sendable {
    var baseURL: String
    var supportedPlanVersions: [Int]
    var installationID: String

    enum CodingKeys: String, CodingKey {
        case baseURL = "base_url"
        case supportedPlanVersions = "supported_plan_versions"
        case installationID = "installation_id"
    }
}

struct CodexResearchRequest: Encodable, Sendable {
    var provider: String
    var model: String
    var docsURL: String

    enum CodingKeys: String, CodingKey {
        case provider, model
        case docsURL = "docs_url"
    }
}

struct CodexResearchJob: Decodable, Equatable, Sendable {
    var id: String
    var provider: String
    var model: String
    var status: String
    var progress: String
    var toolCalls: Int
    var result: CodexProposal?
    var error: String?

    enum CodingKeys: String, CodingKey {
        case id, provider, model, status, progress, result, error
        case toolCalls = "tool_calls"
    }
}

/// 服务端白名单模型元数据。未知 JSON 键由 Decoder 忽略，最终仍只取白名单字段。
struct CodexProposal: Codable, Equatable, Sendable {
    var schemaVersion: Int
    var provider: String
    var model: String
    var displayName: String
    var contextWindow: Int?
    var recommendedReasoningEffort: String?
    var recommendedReasoningSummary: String?
    var recommendedVerbosity: String?
    var supportedReasoningEfforts: [String]?
    var compatibility: CodexCompatibility
    var confidence: [String: String]?
    var conflicts: [String]?
    var unknowns: [String]?
    var manualFields: [String]?
    var sources: [CodexSource]?

    enum CodingKeys: String, CodingKey {
        case provider, model, confidence, conflicts, unknowns, sources, compatibility
        case schemaVersion = "schema_version"
        case displayName = "display_name"
        case contextWindow = "context_window"
        case recommendedReasoningEffort = "recommended_reasoning_effort"
        case recommendedReasoningSummary = "recommended_reasoning_summary"
        case recommendedVerbosity = "recommended_verbosity"
        case supportedReasoningEfforts = "supported_reasoning_efforts"
        case manualFields = "manual_fields"
    }

    var planSettings: CodexPlanSettings {
        CodexPlanSettings(
            contextWindow: contextWindow,
            reasoningEffort: recommendedReasoningEffort ?? "",
            reasoningSummary: recommendedReasoningSummary ?? "",
            verbosity: recommendedVerbosity ?? ""
        )
    }
}

struct CodexCompatibility: Codable, Equatable, Sendable {
    var responsesAPI: Bool
    var streaming: Bool
    var toolCalls: Bool
    var confidence: String?

    enum CodingKeys: String, CodingKey {
        case streaming, confidence
        case responsesAPI = "responses_api"
        case toolCalls = "tool_calls"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        responsesAPI = try c.decodeIfPresent(Bool.self, forKey: .responsesAPI) ?? false
        streaming = try c.decodeIfPresent(Bool.self, forKey: .streaming) ?? false
        toolCalls = try c.decodeIfPresent(Bool.self, forKey: .toolCalls) ?? false
        confidence = try c.decodeIfPresent(String.self, forKey: .confidence)
    }

    init(responsesAPI: Bool = false, streaming: Bool = false, toolCalls: Bool = false, confidence: String? = nil) {
        self.responsesAPI = responsesAPI
        self.streaming = streaming
        self.toolCalls = toolCalls
        self.confidence = confidence
    }
}

struct CodexSource: Codable, Equatable, Sendable {
    var title: String
    var url: String
    var accessedAt: String

    enum CodingKeys: String, CodingKey {
        case title, url
        case accessedAt = "accessed_at"
    }
}

/// 菜单栏本地保存的三方供应商；密钥不在 Codable 结构中，单独存钥匙串。
struct LocalCodexProvider: Codable, Identifiable, Equatable, Sendable {
    var id: UUID = UUID()
    var name: String
    var baseURL: String
    var model: String
    var docsURL: String
    var proposal: CodexProposal?
    var researchSummary: String?

    var providerID: String { "xtokenhub-custom-" + id.uuidString.lowercased() }
}
