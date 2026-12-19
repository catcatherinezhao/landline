import Foundation

enum ShareTarget: Hashable, Identifiable {
    case inbox(label: String)
    case thread(harness: String, id: String, title: String, meta: String)
    case agent(id: String, name: String)

    var id: String {
        switch self {
        case .inbox: return "inbox"
        case .thread(let harness, let id, _, _): return "thread:\(harness):\(id)"
        case .agent(let id, _): return "agent:\(id)"
        }
    }

    var title: String {
        switch self {
        case .inbox(let label): return label
        case .thread(_, _, let title, _): return title
        case .agent(_, let name): return name
        }
    }

    var subtitle: String? {
        switch self {
        case .inbox: return nil
        case .thread(_, _, _, let meta): return meta.isEmpty ? nil : meta
        case .agent: return "Agent"
        }
    }
}

struct ShareTargetsPayload: Decodable {
    struct InboxInfo: Decodable {
        var id: String
        var name: String
    }
    struct ThreadRow: Decodable {
        var harness: String
        var id: String
        var title: String
        var workspace: String?

        var folder: String {
            (workspace ?? "").split(separator: "/").last.map(String.init) ?? ""
        }

        var harnessLabel: String {
            let lower = harness.lowercased()
            if lower.hasPrefix("antigravity") { return "Antigravity" }
            if lower.hasPrefix("codex") { return "Codex" }
            if lower.hasPrefix("claude") { return "Claude Code" }
            return harness
        }

        var meta: String {
            [folder, harnessLabel].filter { !$0.isEmpty }.joined(separator: " · ")
        }
    }
    struct AgentRow: Decodable {
        var id: String
        var name: String
        var isInbox: Bool?
    }

    var inboxAgent: InboxInfo?
    var threads: [ThreadRow]?
    var agents: [AgentRow]?
}

struct ShareReceipt {
    let dispatchID: String
    let targetTitle: String
    let fileCount: Int
    let audioTranscript: String?
}

enum ShareClientError: LocalizedError {
    case server(String)
    case badResponse

    var errorDescription: String? {
        switch self {
        case .server(let msg): return msg
        case .badResponse: return "Could not reach Landline."
        }
    }
}

enum ShareClient {
    private static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        return d
    }()

    static func fetchTargets(pairing: Pairing) async -> [ShareTarget] {
        var req = URLRequest(url: pairing.serverURL.appending(path: "v1/voice/targets"))
        req.httpMethod = "GET"
        req.timeoutInterval = 6
        req.setValue("Bearer \(pairing.token)", forHTTPHeaderField: "Authorization")

        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 6
        let session = URLSession(configuration: cfg)
        defer { session.invalidateAndCancel() }

        guard let (data, resp) = try? await session.data(for: req),
              let http = resp as? HTTPURLResponse,
              (200..<300).contains(http.statusCode),
              let payload = try? decoder.decode(ShareTargetsPayload.self, from: data) else {
            return [.inbox(label: "Landline inbox")]
        }

        var targets: [ShareTarget] = [.inbox(label: "Landline inbox")]
        for t in (payload.threads ?? []).prefix(12) {
            let title = t.title.isEmpty ? t.id : t.title
            targets.append(.thread(harness: t.harness, id: t.id, title: title, meta: t.meta))
        }
        for a in (payload.agents ?? []) where a.isInbox != true {
            targets.append(.agent(id: a.id, name: a.name.isEmpty ? a.id : a.name))
        }
        return targets
    }

    static func send(
        pairing: Pairing,
        items: [SharedAttachment],
        pageTitle: String?,
        note: String,
        target: ShareTarget
    ) async throws -> ShareReceipt {
        let urls = items.compactMap { $0.kind == .link ? $0.urlString : nil }
        let texts = items.compactMap { $0.kind == .text ? $0.textContent : nil }
        let files = items.filter { $0.fileURL != nil }
        let joinedText = texts.joined(separator: "\n\n")
        let trimmedNote = note.trimmingCharacters(in: .whitespacesAndNewlines)

        let endpoint = pairing.serverURL.appending(path: "v1/voice/share")
        var req = URLRequest(url: endpoint)
        req.httpMethod = "POST"
        req.timeoutInterval = 120
        req.setValue("Bearer \(pairing.token)", forHTTPHeaderField: "Authorization")

        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 120
        cfg.timeoutIntervalForResource = 180
        let session = URLSession(configuration: cfg)
        defer { session.invalidateAndCancel() }

        let (data, response): (Data, URLResponse)
        if files.isEmpty {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            var body: [String: Any] = ["source": "ios-share"]
            if !trimmedNote.isEmpty { body["note"] = trimmedNote }
            if !joinedText.isEmpty { body["text"] = joinedText }
            if let pageTitle, !pageTitle.isEmpty { body["title"] = pageTitle }
            if !urls.isEmpty { body["urls"] = urls }
            applyTarget(target, to: &body)
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
            (data, response) = try await session.data(for: req)
        } else {
            let boundary = "LandlineShare-\(UUID().uuidString)"
            req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
            let bodyFile = try buildMultipartBodyFile(
                boundary: boundary,
                note: trimmedNote,
                text: joinedText,
                title: pageTitle,
                urls: urls,
                files: files,
                target: target
            )
            defer { try? FileManager.default.removeItem(at: bodyFile) }
            (data, response) = try await session.upload(for: req, fromFile: bodyFile)
        }

        guard let http = response as? HTTPURLResponse else {
            throw ShareClientError.badResponse
        }
        guard (200..<300).contains(http.statusCode) else {
            if let errObj = try? decoder.decode(ShareErrorResponse.self, from: data) {
                let msg = [errObj.error, errObj.fix].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " ")
                throw ShareClientError.server(msg.isEmpty ? "Upload failed (\(http.statusCode))." : msg)
            }
            throw ShareClientError.server("Upload failed (\(http.statusCode)).")
        }

        let ok = try decoder.decode(ShareSuccessResponse.self, from: data)
        let transcript = ok.files?.first(where: { !($0.transcript ?? "").isEmpty })?.transcript
        let targetTitle = ok.dispatch?.target?.title ?? target.title
        return ShareReceipt(
            dispatchID: ok.dispatch?.id ?? "",
            targetTitle: targetTitle.isEmpty ? target.title : targetTitle,
            fileCount: files.count,
            audioTranscript: transcript
        )
    }

    private static func applyTarget(_ target: ShareTarget, to fields: inout [String: Any]) {
        switch target {
        case .inbox:
            fields["mode"] = "inbox"
        case .thread(let harness, let id, _, _):
            fields["target_harness"] = harness
            fields["target_thread_id"] = id
        case .agent(let id, _):
            fields["target_agent_id"] = id
        }
    }

    /// Streams multipart fields and files directly to a temporary file on disk to stay well within iOS Share Extension memory limits.
    private static func buildMultipartBodyFile(
        boundary: String,
        note: String,
        text: String,
        title: String?,
        urls: [String],
        files: [SharedAttachment],
        target: ShareTarget
    ) throws -> URL {
        let bodyURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("landline-upload-\(UUID().uuidString).body")
        FileManager.default.createFile(atPath: bodyURL.path, contents: nil)
        let out = try FileHandle(forWritingTo: bodyURL)
        defer { try? out.close() }

        func writeString(_ s: String) throws {
            if let d = s.data(using: .utf8) {
                try out.write(contentsOf: d)
            }
        }

        func writeField(_ name: String, _ value: String) throws {
            guard !value.isEmpty else { return }
            try writeString("--\(boundary)\r\n")
            try writeString("Content-Disposition: form-data; name=\"\(name)\"\r\n\r\n")
            try writeString("\(value)\r\n")
        }

        try writeField("source", "ios-share")
        try writeField("note", note)
        try writeField("text", text)
        if let title, !title.isEmpty {
            try writeField("title", title)
        }
        for u in urls {
            try writeField("url", u)
        }
        switch target {
        case .inbox:
            try writeField("mode", "inbox")
        case .thread(let harness, let id, _, _):
            try writeField("target_harness", harness)
            try writeField("target_thread_id", id)
        case .agent(let id, _):
            try writeField("target_agent_id", id)
        }

        let chunkSize = 64 * 1024
        for file in files {
            guard let fileURL = file.fileURL else { continue }
            let safeFilename = file.filename.replacingOccurrences(of: "\"", with: "_")
            try writeString("--\(boundary)\r\n")
            try writeString("Content-Disposition: form-data; name=\"files\"; filename=\"\(safeFilename)\"\r\n")
            try writeString("Content-Type: \(file.mimeType)\r\n\r\n")
            let reader = try FileHandle(forReadingFrom: fileURL)
            defer { try? reader.close() }
            while true {
                let chunk = try reader.read(upToCount: chunkSize) ?? Data()
                if chunk.isEmpty { break }
                try out.write(contentsOf: chunk)
            }
            try writeString("\r\n")
        }

        try writeString("--\(boundary)--\r\n")
        return bodyURL
    }
}

private struct ShareErrorResponse: Decodable {
    var error: String?
    var fix: String?
}

private struct ShareSuccessResponse: Decodable {
    struct Target: Decodable {
        var title: String?
    }
    struct DispatchRow: Decodable {
        var id: String?
        var target: Target?
    }
    struct FileRow: Decodable {
        var transcript: String?
    }
    var ok: Bool?
    var dispatch: DispatchRow?
    var files: [FileRow]?
}
