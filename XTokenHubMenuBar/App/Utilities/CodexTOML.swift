import CryptoKit
import Foundation

/// 对 Codex 用户配置做最小、保格式的编辑：只修改本应用登记的顶层选择键和
/// `model_providers.<id>` 表，其余注释、顺序、未知表和值保持原字节不变。
enum CodexTOML {
    static let managedTopKeys = [
        "model", "model_provider", "model_context_window",
        "model_reasoning_effort", "model_reasoning_summary", "model_verbosity",
        "model_catalog_json",
    ]

    /// 显式记录原键是否存在。不能直接使用 `[String: String?]`：Swift 中写 nil
    /// 会删除字典键，导致“原配置没有该字段”在恢复时被误当成“未记录”。
    struct OriginalLine: Codable, Equatable {
        var line: String?
    }

    struct Selection: Equatable {
        var providerID: String
        var providerName: String
        var baseURL: String
        var model: String
        var settings: CodexPlanSettings
        var catalogPath: String? = nil
        /// 优化字段缺失时恢复到这里；nil 表示原配置没有该键。
        var fallbackLines: [String: OriginalLine]
        var force = false
    }

    struct EditResult: Equatable {
        var content: String
        var providerFingerprint: String
        var topFingerprint: String
    }

    enum EditError: LocalizedError, Equatable {
        case reservedProviderID(String)
        case managedConflict(String)

        var errorDescription: String? {
            switch self {
            case .reservedProviderID(let id): "不能接管 Codex 内置 provider：\(id)"
            case .managedConflict(let id): "配置中的 \(id) 已被外部修改，请确认后再覆盖"
            }
        }
    }

    /// 读取顶层模型选择的原始整行，供首次接管前保存并恢复。
    static func originalTopLines(from content: String) -> [String: OriginalLine] {
        var result: [String: OriginalLine] = [:]
        let lines = lines(content)
        for key in managedTopKeys {
            result[key] = OriginalLine(line: findTopLevelLine(key, in: lines)?.line)
        }
        return result
    }

    static func topLevelValue(_ key: String, in content: String) -> String? {
        guard let line = findTopLevelLine(key, in: lines(content))?.line,
              let raw = valueAfterEquals(line) else { return nil }
        let trimmed = raw.trimmingCharacters(in: .whitespaces)
        if trimmed.first == "\"" {
            return parseBasicString(trimmed)
        }
        return trimmed.split(separator: "#", maxSplits: 1).first.map {
            String($0).trimmingCharacters(in: .whitespaces)
        }
    }

    static func providerFingerprint(of content: String, providerID: String) -> String? {
        let section = providerSection(in: content, providerID: providerID)
        guard !section.isEmpty else { return nil }
        return sha256(section.joined(separator: "\n"))
    }

    static func topFingerprint(of content: String) -> String {
        topFingerprint(of: content, keys: managedTopKeys)
    }

    /// 旧版本没有把 model_catalog_json 纳入受管键；首次升级时允许用旧指纹平滑迁移。
    static func legacyTopFingerprint(of content: String) -> String {
        topFingerprint(of: content, keys: managedTopKeys.filter { $0 != "model_catalog_json" })
    }

    private static func topFingerprint(of content: String, keys: [String]) -> String {
        let lines = lines(content)
        let values = keys.map { key in
            "\(key)=\(findTopLevelLine(key, in: lines)?.line ?? "<missing>")"
        }
        return sha256(values.joined(separator: "\n"))
    }

    static func apply(_ selection: Selection, to content: String) throws -> EditResult {
        let id = selection.providerID
        if ["openai", "ollama", "lmstudio", "amazon-bedrock", "amazon-bedrock-runtime", "gcp"].contains(id) {
            throw EditError.reservedProviderID(id)
        }
        guard validProviderID(id) else {
            throw EditError.reservedProviderID(id)
        }
        var lines = lines(content)
        // 顶层值先改，随后移除我们自己的完整 provider 段并追加新段。
        setTopLine("model", value: tomlString(selection.model), in: &lines)
        setTopLine("model_provider", value: tomlString(id), in: &lines)
        setOptionalTopLine(
            "model_context_window",
            value: selection.settings.contextWindow.map(String.init),
            fallback: selection.fallbackLines["model_context_window"]?.line,
            in: &lines
        )
        setOptionalTopLine(
            "model_reasoning_effort",
            value: selection.settings.reasoningEffort.isEmpty ? nil : tomlString(selection.settings.reasoningEffort),
            fallback: selection.fallbackLines["model_reasoning_effort"]?.line,
            in: &lines
        )
        setOptionalTopLine(
            "model_reasoning_summary",
            value: selection.settings.reasoningSummary.isEmpty ? nil : tomlString(selection.settings.reasoningSummary),
            fallback: selection.fallbackLines["model_reasoning_summary"]?.line,
            in: &lines
        )
        setOptionalTopLine(
            "model_verbosity",
            value: selection.settings.verbosity.isEmpty ? nil : tomlString(selection.settings.verbosity),
            fallback: selection.fallbackLines["model_verbosity"]?.line,
            in: &lines
        )
        if let catalogPath = selection.catalogPath, !catalogPath.isEmpty {
            setTopLine("model_catalog_json", value: tomlString(catalogPath), in: &lines)
        }
        lines = removingProvider(id, from: lines)
        while lines.last == "" { lines.removeLast() }
        if !lines.isEmpty { lines.append("") }
        lines.append(contentsOf: providerBlock(
            id: id, name: selection.providerName, baseURL: selection.baseURL
        ))
        lines.append("")
        let updated = lines.joined(separator: "\n")
        return EditResult(
            content: updated,
            providerFingerprint: providerFingerprint(of: updated, providerID: id) ?? "",
            topFingerprint: topFingerprint(of: updated)
        )
    }

    /// 恢复首次接管前的顶层行；已登记 provider 段保留，不影响未选中的模型。
    static func restore(originalLines: [String: OriginalLine], on content: String) -> String {
        var lines = lines(content)
        for key in managedTopKeys {
            guard let original = originalLines[key] else { continue }
            if let line = original.line {
                setRawTopLine(key, line: line, in: &lines)
            } else {
                removeTopLine(key, from: &lines)
            }
        }
        return lines.joined(separator: "\n")
    }

    static func removeProvider(_ id: String, from content: String) -> String {
        removingProvider(id, from: lines(content)).joined(separator: "\n")
    }

    private static func lines(_ content: String) -> [String] {
        content.components(separatedBy: "\n")
    }

    private static func firstSectionIndex(in lines: [String]) -> Int {
        lines.firstIndex(where: { isHeader($0) }) ?? lines.count
    }

    private static func isHeader(_ line: String) -> Bool {
        let t = line.trimmingCharacters(in: .whitespaces)
        return t.hasPrefix("[") && t.hasSuffix("]") && !t.hasPrefix("[[")
            || (t.hasPrefix("[[") && t.hasSuffix("]]"))
    }

    private static func headerName(_ line: String) -> String? {
        guard isHeader(line) else { return nil }
        return line.trimmingCharacters(in: .whitespaces)
    }

    private static func findTopLevelLine(_ key: String, in lines: [String]) -> (index: Int, line: String)? {
        let end = firstSectionIndex(in: lines)
        for i in 0..<end {
            let trimmed = lines[i].trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("\(key)") {
                let rest = trimmed.dropFirst(key.count).drop(while: { $0 == " " || $0 == "\t" })
                if rest.first == "=" {
                    return (i, lines[i])
                }
            }
        }
        return nil
    }

    private static func valueAfterEquals(_ line: String) -> String? {
        guard let eq = line.firstIndex(of: "=") else { return nil }
        return String(line[line.index(after: eq)...]).trimmingCharacters(in: .whitespaces)
    }

    /// 保留受管键行尾注释。`#` 只有位于基础字符串外才视为注释开始。
    private static func trailingComment(in line: String) -> String? {
        guard let eq = line.firstIndex(of: "=") else { return nil }
        var inString = false
        var escaped = false
        var index = line.index(after: eq)
        while index < line.endIndex {
            let ch = line[index]
            if inString {
                if escaped {
                    escaped = false
                } else if ch == "\\" {
                    escaped = true
                } else if ch == "\"" {
                    inString = false
                }
            } else if ch == "\"" {
                inString = true
            } else if ch == "#" {
                return String(line[index...]).trimmingCharacters(in: .whitespaces)
            }
            index = line.index(after: index)
        }
        return nil
    }

    private static func setTopLine(_ key: String, value: String, in lines: inout [String]) {
        setOptionalTopLine(key, value: value, fallback: nil, in: &lines)
    }

    private static func setOptionalTopLine(
        _ key: String,
        value: String?,
        fallback: String?,
        in lines: inout [String]
    ) {
        let desired = value ?? fallback
        guard let desired else {
            removeTopLine(key, from: &lines)
            return
        }
        let line: String
        if let value {
            let existing = findTopLevelLine(key, in: lines)?.line
            let comment = existing.flatMap(trailingComment).map { " \($0)" } ?? ""
            line = "\(key) = \(value)\(comment)"
        } else {
            line = desired
        }
        setRawTopLine(key, line: line, in: &lines)
    }

    private static func setRawTopLine(_ key: String, line: String, in lines: inout [String]) {
        if let existing = findTopLevelLine(key, in: lines) {
            lines[existing.index] = line
        } else {
            let index = firstSectionIndex(in: lines)
            lines.insert(line, at: index)
        }
    }

    private static func removeTopLine(_ key: String, from lines: inout [String]) {
        if let existing = findTopLevelLine(key, in: lines) {
            lines.remove(at: existing.index)
        }
    }

    private static func removingProvider(_ id: String, from lines: [String]) -> [String] {
        var out: [String] = []
        var skipping = false
        for line in lines {
            if let header = headerName(line) {
                skipping = isProviderHeader(header, id: id)
            }
            if !skipping { out.append(line) }
        }
        return out
    }

    private static func providerSection(in content: String, providerID: String) -> [String] {
        var out: [String] = []
        var collecting = false
        for line in lines(content) {
            if let header = headerName(line) {
                if collecting { break }
                collecting = isProviderHeader(header, id: providerID)
            }
            if collecting { out.append(line) }
        }
        return out
    }

    private static func isProviderHeader(_ header: String, id: String) -> Bool {
        let root = "[model_providers.\(id)]"
        let child = "[model_providers.\(id)."
        return header == root || header.hasPrefix(child)
    }

    private static func providerBlock(id: String, name: String, baseURL: String) -> [String] {
        [
            "[model_providers.\(id)]",
            "name = \(tomlString(name))",
            "base_url = \(tomlString(baseURL))",
            "wire_api = \"responses\"",
            "",
            "[model_providers.\(id).auth]",
            "command = \"/usr/bin/security\"",
            "args = [\"find-generic-password\", \"-s\", \(tomlString(CodexKeychain.service)), \"-a\", \(tomlString(id)), \"-w\"]",
            "timeout_ms = 5000",
            "refresh_interval_ms = 0",
        ]
    }

    static func validProviderID(_ id: String) -> Bool {
        !id.isEmpty && id.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == "_") }
    }

    private static func tomlString(_ value: String) -> String {
        let escaped = value
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
            .replacingOccurrences(of: "\n", with: "\\n")
            .replacingOccurrences(of: "\r", with: "\\r")
            .replacingOccurrences(of: "\t", with: "\\t")
        return "\"\(escaped)\""
    }

    private static func parseBasicString(_ value: String) -> String? {
        guard value.first == "\"" else { return nil }
        var escaped = false
        var out = ""
        for ch in value.dropFirst() {
            if escaped {
                switch ch {
                case "n": out.append("\n")
                case "r": out.append("\r")
                case "t": out.append("\t")
                case "\"": out.append("\"")
                case "\\": out.append("\\")
                default: out.append(ch)
                }
                escaped = false
            } else if ch == "\\" {
                escaped = true
            } else if ch == "\"" {
                return out
            } else {
                out.append(ch)
            }
        }
        return nil
    }

    static func sha256(_ value: String) -> String {
        SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
    }
}
