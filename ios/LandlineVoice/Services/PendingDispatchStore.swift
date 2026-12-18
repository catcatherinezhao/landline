import Foundation
import Observation

/// A recording that is saved on this device until the server accepts it.
struct PendingDispatch: Codable, Identifiable, Hashable {
    static let idPrefix = "local-"

    enum State: String, Codable { case queued, failed }

    var id: String
    var createdAt: Date
    var durationMs: Int
    var target: TargetSelection
    var previewText: String
    var state: State
    var attempts: Int = 0

    /// The receipt and history rows show a local recording as a dispatch.
    var asDispatch: Dispatch {
        Dispatch(id: id, rawTranscript: nil, transcript: previewText, appliedCorrections: nil, provider: nil,
                 durationMs: durationMs, status: state == .failed ? .failed : .queued, error: nil,
                 target: target.localTarget, latency: nil, source: "ios", createdAt: LLDate.stamp(createdAt), correctedAt: nil)
    }
}

/// Offline queue. Audio files and a small index live in Application Support.
@MainActor
@Observable
final class PendingDispatchStore {
    private(set) var items: [PendingDispatch] = []

    @ObservationIgnored private let directory: URL
    @ObservationIgnored private let indexURL: URL

    init() {
        let base = (try? FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true))
            ?? FileManager.default.temporaryDirectory
        directory = base.appending(path: "PendingDispatches", directoryHint: .isDirectory)
        indexURL = directory.appending(path: "index.json")
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try? FileManager.default.setAttributes(
            [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication],
            ofItemAtPath: directory.path
        )
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        var dir = directory
        try? dir.setResourceValues(values)
        if let data = try? Data(contentsOf: indexURL), let saved = try? JSONDecoder().decode([PendingDispatch].self, from: data) {
            items = saved.filter { FileManager.default.fileExists(atPath: fileURL(for: $0.id).path) }
        }
        removeOrphans()
    }

    /// A new id and the file that the recorder writes to.
    func newRecording() -> (id: String, url: URL) {
        let id = PendingDispatch.idPrefix + UUID().uuidString.lowercased()
        return (id, fileURL(for: id))
    }

    func fileURL(for id: String) -> URL { directory.appending(path: id + ".m4a") }

    @discardableResult
    func add(id: String, durationMs: Int, target: TargetSelection, previewText: String) -> PendingDispatch {
        let item = PendingDispatch(id: id, createdAt: Date(), durationMs: durationMs, target: target, previewText: previewText, state: .queued)
        items.insert(item, at: 0)
        save()
        return item
    }

    func setState(_ state: PendingDispatch.State, for id: String, countAttempt: Bool = false) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].state = state
        if countAttempt { items[index].attempts += 1 }
        save()
    }

    /// Removes the entry and its audio file.
    func remove(_ id: String) {
        items.removeAll { $0.id == id }
        try? FileManager.default.removeItem(at: fileURL(for: id))
        save()
    }

    /// Deletes a recording that was not added to the queue (Cancel, or routed through the stream).
    func discardFile(id: String) {
        guard !items.contains(where: { $0.id == id }) else { return }
        try? FileManager.default.removeItem(at: fileURL(for: id))
    }

    func removeAll() {
        for item in items { try? FileManager.default.removeItem(at: fileURL(for: item.id)) }
        items = []
        save()
    }

    private func save() {
        guard let data = try? JSONEncoder().encode(items) else { return }
        try? data.write(to: indexURL, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    private func removeOrphans() {
        let known = Set(items.map { $0.id + ".m4a" })
        let files = (try? FileManager.default.contentsOfDirectory(atPath: directory.path)) ?? []
        for name in files where name.hasSuffix(".m4a") && !known.contains(name) {
            try? FileManager.default.removeItem(at: directory.appending(path: name))
        }
    }
}
