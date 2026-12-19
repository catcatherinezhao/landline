import Foundation
import ImageIO
import UIKit
import UniformTypeIdentifiers

enum SharedItemKind: String, Sendable {
    case photo
    case audio
    case video
    case pdf
    case file
    case link
    case text
}

struct SharedAttachment: Identifiable {
    let id = UUID()
    let kind: SharedItemKind
    var fileURL: URL?
    var filename: String
    var mimeType: String
    var sizeBytes: Int64
    var thumbnail: UIImage?
    var urlString: String?
    var textContent: String?
    var title: String?

    var formattedSize: String {
        guard sizeBytes > 0 else { return "" }
        let formatter = ByteCountFormatter()
        formatter.allowedUnits = [.useKB, .useMB]
        formatter.countStyle = .file
        return formatter.string(fromByteCount: sizeBytes)
    }

    var displayHost: String {
        guard let urlString, let url = URL(string: urlString), let host = url.host() else {
            return urlString ?? filename
        }
        return host.hasPrefix("www.") ? String(host.dropFirst(4)) : host
    }
}

struct ShareExtractionResult {
    var items: [SharedAttachment]
    var pageTitle: String?
    var warnings: [String]
    let tempDirectory: URL

    func cleanup() {
        try? FileManager.default.removeItem(at: tempDirectory)
    }
}

enum ShareExtractor {
    static let maxFiles = 10
    static let maxFileBytes: Int64 = 48 * 1024 * 1024

    static func extract(from extensionItems: [NSExtensionItem]) async -> ShareExtractionResult {
        let tempDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("landline-share-\(UUID().uuidString)", isDirectory: true)
        try? FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)

        var collected: [SharedAttachment] = []
        var warnings: [String] = []
        var pageTitle: String?
        var fileCount = 0
        var seenURLs = Set<String>()
        var seenTexts = Set<String>()

        for extItem in extensionItems {
            let itemTitle = extItem.attributedTitle?.string.trimmingCharacters(in: .whitespacesAndNewlines)
            if pageTitle == nil, let t = itemTitle, !t.isEmpty {
                pageTitle = t
            }

            let providers = extItem.attachments ?? []
            if providers.isEmpty, let body = extItem.attributedContentText?.string.trimmingCharacters(in: .whitespacesAndNewlines), !body.isEmpty {
                appendTextOrURL(body, title: itemTitle, to: &collected, seenURLs: &seenURLs, seenTexts: &seenTexts)
                continue
            }

            for provider in providers {
                let isFileProvider = isFileLike(provider)
                if isFileProvider && fileCount >= maxFiles {
                    if !warnings.contains("Only the first 10 files were attached.") {
                        warnings.append("Only the first 10 files were attached.")
                    }
                    continue
                }

                if let item = await loadProvider(provider, title: itemTitle, tempDir: tempDir, index: collected.count, warnings: &warnings) {
                    switch item.kind {
                    case .link:
                        if let u = item.urlString, !seenURLs.contains(u) {
                            seenURLs.insert(u)
                            collected.append(item)
                        }
                    case .text:
                        if let t = item.textContent, !seenTexts.contains(t) {
                            seenTexts.insert(t)
                            collected.append(item)
                        }
                    default:
                        fileCount += 1
                        collected.append(item)
                    }
                }
            }
        }

        // Remove plain text items that merely duplicate an extracted link URL.
        collected.removeAll { item in
            item.kind == .text && item.textContent.map { seenURLs.contains($0) } == true
        }

        return ShareExtractionResult(items: collected, pageTitle: pageTitle, warnings: warnings, tempDirectory: tempDir)
    }

    private static func isFileLike(_ provider: NSItemProvider) -> Bool {
        provider.hasItemConformingToTypeIdentifier(UTType.movie.identifier) ||
        provider.hasItemConformingToTypeIdentifier(UTType.audio.identifier) ||
        provider.hasItemConformingToTypeIdentifier(UTType.pdf.identifier) ||
        provider.hasItemConformingToTypeIdentifier(UTType.image.identifier) ||
        provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier)
    }

    private static func loadProvider(
        _ provider: NSItemProvider,
        title: String?,
        tempDir: URL,
        index: Int,
        warnings: inout [String]
    ) async -> SharedAttachment? {
        // 1. Video
        if provider.hasItemConformingToTypeIdentifier(UTType.movie.identifier) {
            if let item = await loadFile(provider, typeIdentifier: UTType.movie.identifier, forcedKind: .video, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        // 2. Audio (Voice Memos, music, recordings, WhatsApp/iMessage voice notes)
        if provider.hasItemConformingToTypeIdentifier(UTType.audio.identifier) {
            if let item = await loadFile(provider, typeIdentifier: UTType.audio.identifier, forcedKind: .audio, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        // 3. PDF
        if provider.hasItemConformingToTypeIdentifier(UTType.pdf.identifier) {
            if let item = await loadFile(provider, typeIdentifier: UTType.pdf.identifier, forcedKind: .pdf, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        // 4. Images / Photos
        if provider.hasItemConformingToTypeIdentifier(UTType.image.identifier) {
            if let item = await loadImage(provider, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        // 5. File URL (Files app, Notes attachments, documents, archives, audio files)
        if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
            if let item = await loadFileURL(provider, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        // 6. Web URL
        if provider.hasItemConformingToTypeIdentifier(UTType.url.identifier) {
            if let item = await loadURL(provider, title: title, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        // 7. Plain text
        if provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier) {
            if let item = await loadPlainText(provider, title: title) {
                return item
            }
        }

        // 8. Generic data fallback (any custom document/media type)
        if let firstType = provider.registeredTypeIdentifiers.first,
           provider.hasItemConformingToTypeIdentifier(UTType.data.identifier) {
            if let item = await loadFile(provider, typeIdentifier: firstType, forcedKind: nil, tempDir: tempDir, index: index, warnings: &warnings) {
                return item
            }
        }

        return nil
    }

    private static func loadImage(
        _ provider: NSItemProvider,
        tempDir: URL,
        index: Int,
        warnings: inout [String]
    ) async -> SharedAttachment? {
        // Prefer file representation to preserve HEIC/PNG/JPEG without decoding the full bitmap into memory.
        if let copied = await copyFileRepresentation(provider, typeIdentifier: UTType.image.identifier, tempDir: tempDir, index: index, defaultExt: "jpg") {
            return makeFileAttachment(url: copied, forcedKind: .photo, warnings: &warnings)
        }
        // Fallback: loadItem may yield URL, UIImage, or Data.
        guard let raw = await loadItem(provider, typeIdentifier: UTType.image.identifier) else { return nil }
        if let url = raw as? URL {
            if let copied = copyLocalURL(url, to: tempDir, index: index, fallbackName: provider.suggestedName) {
                return makeFileAttachment(url: copied, forcedKind: .photo, warnings: &warnings)
            }
        } else if let image = raw as? UIImage {
            guard let jpeg = image.jpegData(compressionQuality: 0.88) else { return nil }
            let name = sanitizedName(provider.suggestedName ?? "photo_\(index + 1)", fallbackExt: "jpg")
            let dst = uniqueURL(in: tempDir, name: name)
            try? jpeg.write(to: dst, options: .atomic)
            return makeFileAttachment(url: dst, forcedKind: .photo, warnings: &warnings)
        } else if let data = raw as? Data {
            let name = sanitizedName(provider.suggestedName ?? "photo_\(index + 1)", fallbackExt: "jpg")
            let dst = uniqueURL(in: tempDir, name: name)
            try? data.write(to: dst, options: .atomic)
            return makeFileAttachment(url: dst, forcedKind: .photo, warnings: &warnings)
        }
        return nil
    }

    private static func loadFile(
        _ provider: NSItemProvider,
        typeIdentifier: String,
        forcedKind: SharedItemKind?,
        tempDir: URL,
        index: Int,
        warnings: inout [String]
    ) async -> SharedAttachment? {
        let fallbackExt = UTType(typeIdentifier)?.preferredFilenameExtension ?? "bin"
        if let copied = await copyFileRepresentation(provider, typeIdentifier: typeIdentifier, tempDir: tempDir, index: index, defaultExt: fallbackExt) {
            return makeFileAttachment(url: copied, forcedKind: forcedKind, warnings: &warnings)
        }
        guard let raw = await loadItem(provider, typeIdentifier: typeIdentifier) else { return nil }
        if let url = raw as? URL, url.isFileURL {
            if let copied = copyLocalURL(url, to: tempDir, index: index, fallbackName: provider.suggestedName) {
                return makeFileAttachment(url: copied, forcedKind: forcedKind, warnings: &warnings)
            }
        } else if let data = raw as? Data {
            let name = sanitizedName(provider.suggestedName ?? "shared_\(index + 1)", fallbackExt: fallbackExt)
            let dst = uniqueURL(in: tempDir, name: name)
            try? data.write(to: dst, options: .atomic)
            return makeFileAttachment(url: dst, forcedKind: forcedKind, warnings: &warnings)
        }
        return nil
    }

    private static func loadFileURL(
        _ provider: NSItemProvider,
        tempDir: URL,
        index: Int,
        warnings: inout [String]
    ) async -> SharedAttachment? {
        if let copied = await copyFileRepresentation(provider, typeIdentifier: UTType.fileURL.identifier, tempDir: tempDir, index: index, defaultExt: "bin") {
            return makeFileAttachment(url: copied, forcedKind: nil, warnings: &warnings)
        }
        guard let raw = await loadItem(provider, typeIdentifier: UTType.fileURL.identifier) else { return nil }
        if let url = raw as? URL, url.isFileURL {
            if let copied = copyLocalURL(url, to: tempDir, index: index, fallbackName: provider.suggestedName) {
                return makeFileAttachment(url: copied, forcedKind: nil, warnings: &warnings)
            }
        } else if let data = raw as? Data,
                  let urlStr = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
                  let url = URL(string: urlStr), url.isFileURL {
            if let copied = copyLocalURL(url, to: tempDir, index: index, fallbackName: provider.suggestedName) {
                return makeFileAttachment(url: copied, forcedKind: nil, warnings: &warnings)
            }
        }
        return nil
    }

    private static func loadURL(
        _ provider: NSItemProvider,
        title: String?,
        tempDir: URL,
        index: Int,
        warnings: inout [String]
    ) async -> SharedAttachment? {
        guard let raw = await loadItem(provider, typeIdentifier: UTType.url.identifier) else { return nil }
        var resolvedURL: URL?
        if let u = raw as? URL {
            resolvedURL = u
        } else if let s = raw as? String {
            resolvedURL = URL(string: s.trimmingCharacters(in: .whitespacesAndNewlines))
        } else if let d = raw as? Data, let s = String(data: d, encoding: .utf8) {
            resolvedURL = URL(string: s.trimmingCharacters(in: .whitespacesAndNewlines))
        }
        guard let url = resolvedURL else { return nil }
        if url.isFileURL {
            if let copied = copyLocalURL(url, to: tempDir, index: index, fallbackName: provider.suggestedName) {
                return makeFileAttachment(url: copied, forcedKind: nil, warnings: &warnings)
            }
            return nil
        }
        return SharedAttachment(
            kind: .link,
            fileURL: nil,
            filename: url.host() ?? "link",
            mimeType: "text/uri-list",
            sizeBytes: 0,
            thumbnail: nil,
            urlString: url.absoluteString,
            textContent: nil,
            title: title
        )
    }

    private static func loadPlainText(_ provider: NSItemProvider, title: String?) async -> SharedAttachment? {
        guard let raw = await loadItem(provider, typeIdentifier: UTType.plainText.identifier) else { return nil }
        let text: String?
        if let s = raw as? String {
            text = s
        } else if let d = raw as? Data {
            text = String(data: d, encoding: .utf8)
        } else if let u = raw as? URL {
            text = u.absoluteString
        } else {
            text = nil
        }
        guard let trimmed = text?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else {
            return nil
        }
        if let singleURL = singleWebURL(from: trimmed) {
            return SharedAttachment(
                kind: .link,
                fileURL: nil,
                filename: singleURL.host() ?? "link",
                mimeType: "text/uri-list",
                sizeBytes: 0,
                thumbnail: nil,
                urlString: singleURL.absoluteString,
                textContent: nil,
                title: title
            )
        }
        return SharedAttachment(
            kind: .text,
            fileURL: nil,
            filename: "note.txt",
            mimeType: "text/plain",
            sizeBytes: Int64(trimmed.utf8.count),
            thumbnail: nil,
            urlString: nil,
            textContent: trimmed,
            title: title
        )
    }

    private static func appendTextOrURL(
        _ text: String,
        title: String?,
        to list: inout [SharedAttachment],
        seenURLs: inout Set<String>,
        seenTexts: inout Set<String>
    ) {
        if let singleURL = singleWebURL(from: text) {
            let s = singleURL.absoluteString
            if !seenURLs.contains(s) {
                seenURLs.insert(s)
                list.append(SharedAttachment(
                    kind: .link,
                    fileURL: nil,
                    filename: singleURL.host() ?? "link",
                    mimeType: "text/uri-list",
                    sizeBytes: 0,
                    thumbnail: nil,
                    urlString: s,
                    textContent: nil,
                    title: title
                ))
            }
        } else if !seenTexts.contains(text) {
            seenTexts.insert(text)
            list.append(SharedAttachment(
                kind: .text,
                fileURL: nil,
                filename: "note.txt",
                mimeType: "text/plain",
                sizeBytes: Int64(text.utf8.count),
                thumbnail: nil,
                urlString: nil,
                textContent: text,
                title: title
            ))
        }
    }

    private static func singleWebURL(from text: String) -> URL? {
        guard !text.contains(where: { $0.isWhitespace }),
              let url = URL(string: text),
              let scheme = url.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              url.host() != nil else {
            return nil
        }
        return url
    }

    private static func copyFileRepresentation(
        _ provider: NSItemProvider,
        typeIdentifier: String,
        tempDir: URL,
        index: Int,
        defaultExt: String
    ) async -> URL? {
        let suggestedName = provider.suggestedName
        return await withCheckedContinuation { continuation in
            provider.loadFileRepresentation(forTypeIdentifier: typeIdentifier) { url, _ in
                guard let url else {
                    continuation.resume(returning: nil)
                    return
                }
                let ext = url.pathExtension.isEmpty ? defaultExt : url.pathExtension
                let baseName = url.lastPathComponent.isEmpty
                    ? (suggestedName ?? "shared_\(index + 1)")
                    : url.lastPathComponent
                let name = sanitizedName(baseName, fallbackExt: ext)
                let dst = uniqueURL(in: tempDir, name: name)
                do {
                    try FileManager.default.copyItem(at: url, to: dst)
                    continuation.resume(returning: dst)
                } catch {
                    continuation.resume(returning: nil)
                }
            }
        }
    }

    private static func loadItem(_ provider: NSItemProvider, typeIdentifier: String) async -> NSSecureCoding? {
        await withCheckedContinuation { continuation in
            provider.loadItem(forTypeIdentifier: typeIdentifier, options: nil) { item, _ in
                continuation.resume(returning: item)
            }
        }
    }

    private static func copyLocalURL(_ url: URL, to tempDir: URL, index: Int, fallbackName: String?) -> URL? {
        let accessed = url.startAccessingSecurityScopedResource()
        defer { if accessed { url.stopAccessingSecurityScopedResource() } }
        let ext = url.pathExtension.isEmpty ? "bin" : url.pathExtension
        let base = url.lastPathComponent.isEmpty ? (fallbackName ?? "shared_\(index + 1)") : url.lastPathComponent
        let dst = uniqueURL(in: tempDir, name: sanitizedName(base, fallbackExt: ext))
        do {
            try FileManager.default.copyItem(at: url, to: dst)
            return dst
        } catch {
            return nil
        }
    }

    private static func makeFileAttachment(
        url: URL,
        forcedKind: SharedItemKind?,
        warnings: inout [String]
    ) -> SharedAttachment? {
        let values = try? url.resourceValues(forKeys: [.fileSizeKey, .contentTypeKey])
        let size = Int64(values?.fileSize ?? 0)
        if size > maxFileBytes {
            warnings.append("\(url.lastPathComponent) exceeds the 48 MB limit.")
            try? FileManager.default.removeItem(at: url)
            return nil
        }
        let utType = values?.contentType ?? UTType(filenameExtension: url.pathExtension)
        let mime = utType?.preferredMIMEType ?? mimeForExtension(url.pathExtension)
        let kind = forcedKind ?? classify(utType: utType, ext: url.pathExtension, mime: mime)
        let thumb = kind == .photo ? downsampleImage(at: url, maxPixel: 180) : nil
        return SharedAttachment(
            kind: kind,
            fileURL: url,
            filename: url.lastPathComponent,
            mimeType: mime,
            sizeBytes: size,
            thumbnail: thumb,
            urlString: nil,
            textContent: nil,
            title: nil
        )
    }

    private static func classify(utType: UTType?, ext: String, mime: String) -> SharedItemKind {
        if let utType {
            if utType.conforms(to: .image) { return .photo }
            if utType.conforms(to: .audio) { return .audio }
            if utType.conforms(to: .movie) || utType.conforms(to: .video) { return .video }
            if utType.conforms(to: .pdf) { return .pdf }
        }
        let lowerExt = ext.lowercased()
        let lowerMime = mime.lowercased()
        if lowerMime.hasPrefix("image/") || ["jpg", "jpeg", "png", "heic", "heif", "webp", "gif"].contains(lowerExt) {
            return .photo
        }
        if lowerMime.hasPrefix("audio/") || ["m4a", "mp3", "wav", "aac", "ogg", "opus", "caf", "flac"].contains(lowerExt) {
            return .audio
        }
        if lowerMime.hasPrefix("video/") || ["mp4", "mov", "m4v", "webm"].contains(lowerExt) {
            return .video
        }
        if lowerMime == "application/pdf" || lowerExt == "pdf" {
            return .pdf
        }
        return .file
    }

    private static func mimeForExtension(_ ext: String) -> String {
        switch ext.lowercased() {
        case "jpg", "jpeg": return "image/jpeg"
        case "png": return "image/png"
        case "heic": return "image/heic"
        case "heif": return "image/heif"
        case "gif": return "image/gif"
        case "webp": return "image/webp"
        case "m4a": return "audio/mp4"
        case "mp3": return "audio/mpeg"
        case "wav": return "audio/wav"
        case "aac": return "audio/aac"
        case "caf": return "audio/x-caf"
        case "mp4": return "video/mp4"
        case "mov": return "video/quicktime"
        case "pdf": return "application/pdf"
        case "txt": return "text/plain"
        default: return "application/octet-stream"
        }
    }

    private static func downsampleImage(at url: URL, maxPixel: CGFloat) -> UIImage? {
        let sourceOpts = [kCGImageSourceShouldCache: false] as CFDictionary
        guard let source = CGImageSourceCreateWithURL(url as CFURL, sourceOpts) else { return nil }
        let thumbOpts = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixel,
        ] as CFDictionary
        guard let cg = CGImageSourceCreateThumbnailAtIndex(source, 0, thumbOpts) else { return nil }
        return UIImage(cgImage: cg)
    }

    private static func sanitizedName(_ raw: String, fallbackExt: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "._-"))
        let cleaned = trimmed
            .replacingOccurrences(of: " ", with: "_")
            .unicodeScalars
            .filter { allowed.contains($0) }
            .map(String.init)
            .joined()
        var name = cleaned.isEmpty ? "shared" : cleaned
        if (name as NSString).pathExtension.isEmpty && !fallbackExt.isEmpty {
            name += "." + fallbackExt
        }
        return name
    }

    private static func uniqueURL(in dir: URL, name: String) -> URL {
        var candidate = dir.appendingPathComponent(name)
        var n = 2
        let ext = candidate.pathExtension
        let stem = candidate.deletingPathExtension().lastPathComponent
        while FileManager.default.fileExists(atPath: candidate.path) {
            let next = ext.isEmpty ? "\(stem)_\(n)" : "\(stem)_\(n).\(ext)"
            candidate = dir.appendingPathComponent(next)
            n += 1
        }
        return candidate
    }
}
