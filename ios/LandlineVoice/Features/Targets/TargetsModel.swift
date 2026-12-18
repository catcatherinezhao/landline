import SwiftUI
import Observation

/// Threads and agents for the target picker and the active threads screen.
/// Loaded when a screen opens and cached for 60 s. Pull to refresh loads again at once.
@MainActor
@Observable
final class TargetsModel {
    private(set) var targets = VoiceTargets()
    private(set) var isLoading = false
    private(set) var loadedAt: Date?

    func isNewer(than date: Date?) -> Bool {
        guard let loadedAt else { return false }
        guard let date else { return true }
        return loadedAt > date
    }

    func load(session: PairedSession, force: Bool = false) async {
        if !force, let loadedAt, Date().timeIntervalSince(loadedAt) < 60 { return }
        guard !isLoading else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            targets = try await session.client.targets()
            loadedAt = Date()
            session.lamp = .connected
        } catch {
            session.handle(error)
        }
    }
}
