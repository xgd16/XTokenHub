import Foundation

/// Codex 专用的管理 API 客户端，只有主 App 编译它；Widget 继续使用轻量 APIClient。
struct CodexAPIClient: Sendable {
    let baseURL: URL
    private let session: URLSession

    init(baseURL: URL) {
        self.baseURL = baseURL
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 20
        config.timeoutIntervalForResource = 40
        config.requestCachePolicy = .reloadIgnoringLocalAndRemoteCacheData
        session = URLSession(configuration: config)
    }

    func enroll(_ input: CodexEnrollRequest) async throws -> CodexApplyPlan {
        try await post("codex/enroll", input)
    }

    /// 本地三方供应商只提交公开模型标识，不发送 Base URL 或 API Key。
    func researchPublic(_ input: CodexResearchRequest) async throws -> CodexResearchJob {
        try await post("codex/research/public", input)
    }

    func researchJob(id: String) async throws -> CodexResearchJob {
        let encoded = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        return try await get("codex/research/\(encoded)")
    }

    private func get<T: Decodable & Sendable>(_ path: String) async throws -> T {
        var request = URLRequest(url: baseURL.appending(path: "api/v1/\(path)"))
        request.httpMethod = "GET"
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        return try await send(request)
    }

    private func post<Input: Encodable & Sendable, T: Decodable & Sendable>(
        _ path: String,
        _ input: Input
    ) async throws -> T {
        var request = URLRequest(url: baseURL.appending(path: "api/v1/\(path)"))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.httpBody = try JSONEncoder().encode(input)
        return try await send(request)
    }

    private func send<T: Decodable & Sendable>(_ request: URLRequest) async throws -> T {
        let (data, response) = try await session.data(for: request)
        if let http = response as? HTTPURLResponse, !(200..<300).contains(http.statusCode) {
            if let envelope = try? JSONDecoder().decode(ErrorEnvelope.self, from: data), !envelope.message.isEmpty {
                throw CodexClientError.remote(envelope.message)
            }
            throw CodexClientError.remote("HTTP \(http.statusCode)")
        }
        let envelope: Envelope<T>
        do {
            envelope = try JSONDecoder().decode(Envelope<T>.self, from: data)
        } catch {
            throw CodexClientError.invalidResponse
        }
        if envelope.code != 0 {
            throw CodexClientError.remote(envelope.message.isEmpty ? "业务错误 code=\(envelope.code)" : envelope.message)
        }
        guard let payload = envelope.data else { throw CodexClientError.invalidResponse }
        return payload
    }
}

private struct ErrorEnvelope: Decodable {
    let message: String
}

enum CodexClientError: LocalizedError {
    case remote(String)
    case invalidResponse

    var errorDescription: String? {
        switch self {
        case .remote(let message): message
        case .invalidResponse: "XTokenHub 返回了无法识别的 Codex 配置响应"
        }
    }
}
